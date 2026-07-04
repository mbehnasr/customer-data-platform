package controlplane

import (
	"context"
	"errors"
	"fmt"
	"math"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	adminv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// aggregation enum <-> text column mapping.
var (
	aggToText = map[adminv1.TraitAggregation]string{
		adminv1.TraitAggregation_TRAIT_AGGREGATION_COUNT: "count",
		adminv1.TraitAggregation_TRAIT_AGGREGATION_SUM:   "sum",
		adminv1.TraitAggregation_TRAIT_AGGREGATION_MIN:   "min",
		adminv1.TraitAggregation_TRAIT_AGGREGATION_MAX:   "max",
	}
	textToAgg = map[string]adminv1.TraitAggregation{
		"count": adminv1.TraitAggregation_TRAIT_AGGREGATION_COUNT,
		"sum":   adminv1.TraitAggregation_TRAIT_AGGREGATION_SUM,
		"min":   adminv1.TraitAggregation_TRAIT_AGGREGATION_MIN,
		"max":   adminv1.TraitAggregation_TRAIT_AGGREGATION_MAX,
	}
)

// CreateComputedTrait defines a per-user event rollup merged into profile traits
// on every refresh tick.
func (h *AdminHandler) CreateComputedTrait(
	ctx context.Context, req *connect.Request[adminv1.CreateComputedTraitRequest],
) (*connect.Response[adminv1.CreateComputedTraitResponse], error) {
	msg := req.Msg
	tenantID, err := uuid.Parse(msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if msg.GetName() == "" || msg.GetEventName() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name and event_name are required"))
	}
	agg, ok := aggToText[msg.GetAggregation()]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("aggregation is required"))
	}
	if agg != "count" && msg.GetProperty() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("aggregation %q needs a numeric event property", agg))
	}
	days := msg.GetWindowDays()
	if days > math.MaxInt32 {
		days = math.MaxInt32
	}
	row, err := h.q.CreateComputedTrait(ctx, dbgen.CreateComputedTraitParams{
		TenantID:    tenantID,
		Name:        msg.GetName(),
		EventName:   msg.GetEventName(),
		Aggregation: agg,
		Property:    msg.GetProperty(),
		WindowDays:  int32(days), //nolint:gosec // clamped to <= MaxInt32 above
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create computed trait: %w", err))
	}
	return connect.NewResponse(&adminv1.CreateComputedTraitResponse{ComputedTrait: toComputedTraitPB(row)}), nil
}

// ListComputedTraits returns a tenant's computed trait definitions.
func (h *AdminHandler) ListComputedTraits(
	ctx context.Context, req *connect.Request[adminv1.ListComputedTraitsRequest],
) (*connect.Response[adminv1.ListComputedTraitsResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListComputedTraits(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list computed traits: %w", err))
	}
	out := make([]*adminv1.ComputedTrait, len(rows))
	for i, r := range rows {
		out[i] = toComputedTraitPB(r)
	}
	return connect.NewResponse(&adminv1.ListComputedTraitsResponse{ComputedTraits: out}), nil
}

// DeleteComputedTrait removes a definition; already-written trait values remain on
// profiles until overwritten.
func (h *AdminHandler) DeleteComputedTrait(
	ctx context.Context, req *connect.Request[adminv1.DeleteComputedTraitRequest],
) (*connect.Response[adminv1.DeleteComputedTraitResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	id, err := uuid.Parse(req.Msg.GetComputedTraitId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid computed_trait_id: %w", err))
	}
	n, err := h.q.DeleteComputedTrait(ctx, dbgen.DeleteComputedTraitParams{TenantID: tenantID, ID: id})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete computed trait: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("computed trait not found"))
	}
	return connect.NewResponse(&adminv1.DeleteComputedTraitResponse{}), nil
}

func toComputedTraitPB(t dbgen.ComputedTrait) *adminv1.ComputedTrait {
	return &adminv1.ComputedTrait{
		Id:          t.ID.String(),
		TenantId:    t.TenantID.String(),
		Name:        t.Name,
		EventName:   t.EventName,
		Aggregation: textToAgg[t.Aggregation],
		Property:    t.Property,
		WindowDays:  safeUint32(t.WindowDays),
		CreatedAt:   tspb(t.CreatedAt),
	}
}

// safeUint32 converts a non-negative DB int to uint32.
func safeUint32(n int32) uint32 {
	if n < 0 {
		return 0
	}
	return uint32(n)
}
