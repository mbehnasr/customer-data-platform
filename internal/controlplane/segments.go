package controlplane

import (
	"context"
	"errors"
	"fmt"
	"math"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protojson"

	segmentv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1/segmentv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// SegmentEvaluator recomputes a segment's membership and returns the new count.
// Implemented by internal/segment.Evaluator.
type SegmentEvaluator interface {
	Evaluate(ctx context.Context, seg dbgen.Segment) (int64, error)
	// Preview counts matches for an unsaved definition without side effects.
	Preview(ctx context.Context, tenantID uuid.UUID, def *segmentv1.SegmentDefinition) (int64, error)
}

// SegmentHandler implements segmentv1connect.SegmentServiceHandler.
type SegmentHandler struct {
	q    *dbgen.Queries
	eval SegmentEvaluator
}

var _ segmentv1connect.SegmentServiceHandler = (*SegmentHandler)(nil)

// NewSegmentHandler builds the handler; eval may be nil, disabling evaluation.
func NewSegmentHandler(pool *pgxpool.Pool, eval SegmentEvaluator) *SegmentHandler {
	return &SegmentHandler{q: dbgen.New(pool), eval: eval}
}

// CreateSegment stores a new segment definition. Membership is empty until the
// segment is evaluated.
func (h *SegmentHandler) CreateSegment(
	ctx context.Context, req *connect.Request[segmentv1.CreateSegmentRequest],
) (*connect.Response[segmentv1.CreateSegmentResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if req.Msg.GetName() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	def := req.Msg.GetDefinition()
	if err := validateDefinition(def); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	defJSON, err := protojson.Marshal(def)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("encode definition: %w", err))
	}
	row, err := h.q.CreateSegment(ctx, dbgen.CreateSegmentParams{
		TenantID:    tenantID,
		Name:        req.Msg.GetName(),
		Description: req.Msg.GetDescription(),
		Definition:  defJSON,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create segment: %w", err))
	}
	return connect.NewResponse(&segmentv1.CreateSegmentResponse{Segment: toSegmentPB(row)}), nil
}

// ListSegments returns a tenant's segments, newest first.
func (h *SegmentHandler) ListSegments(
	ctx context.Context, req *connect.Request[segmentv1.ListSegmentsRequest],
) (*connect.Response[segmentv1.ListSegmentsResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListSegments(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list segments: %w", err))
	}
	out := make([]*segmentv1.Segment, len(rows))
	for i, s := range rows {
		out[i] = toSegmentPB(s)
	}
	return connect.NewResponse(&segmentv1.ListSegmentsResponse{Segments: out}), nil
}

// GetSegment returns one segment.
func (h *SegmentHandler) GetSegment(
	ctx context.Context, req *connect.Request[segmentv1.GetSegmentRequest],
) (*connect.Response[segmentv1.GetSegmentResponse], error) {
	seg, err := h.getSegment(ctx, req.Msg.GetTenantId(), req.Msg.GetSegmentId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&segmentv1.GetSegmentResponse{Segment: toSegmentPB(seg)}), nil
}

// DeleteSegment removes a segment and its materialized membership.
func (h *SegmentHandler) DeleteSegment(
	ctx context.Context, req *connect.Request[segmentv1.DeleteSegmentRequest],
) (*connect.Response[segmentv1.DeleteSegmentResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	segmentID, err := uuid.Parse(req.Msg.GetSegmentId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid segment_id: %w", err))
	}
	n, err := h.q.DeleteSegment(ctx, dbgen.DeleteSegmentParams{TenantID: tenantID, ID: segmentID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete segment: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("segment not found"))
	}
	return connect.NewResponse(&segmentv1.DeleteSegmentResponse{}), nil
}

// EvaluateSegment recomputes membership now and returns the new count.
func (h *SegmentHandler) EvaluateSegment(
	ctx context.Context, req *connect.Request[segmentv1.EvaluateSegmentRequest],
) (*connect.Response[segmentv1.EvaluateSegmentResponse], error) {
	if h.eval == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("segment evaluation is not configured"))
	}
	seg, err := h.getSegment(ctx, req.Msg.GetTenantId(), req.Msg.GetSegmentId())
	if err != nil {
		return nil, err
	}
	count, err := h.eval.Evaluate(ctx, seg)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("evaluate segment: %w", err))
	}
	return connect.NewResponse(&segmentv1.EvaluateSegmentResponse{MemberCount: safeUint64(count)}), nil
}

// ListSegmentMembers pages through the materialized membership.
func (h *SegmentHandler) ListSegmentMembers(
	ctx context.Context, req *connect.Request[segmentv1.ListSegmentMembersRequest],
) (*connect.Response[segmentv1.ListSegmentMembersResponse], error) {
	seg, err := h.getSegment(ctx, req.Msg.GetTenantId(), req.Msg.GetSegmentId())
	if err != nil {
		return nil, err
	}
	limit := req.Msg.GetLimit()
	if limit == 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := req.Msg.GetOffset()
	if offset > math.MaxInt32 {
		offset = math.MaxInt32
	}
	rows, err := h.q.ListSegmentMembers(ctx, dbgen.ListSegmentMembersParams{
		SegmentID: seg.ID,
		Limit:     int32(limit),  //nolint:gosec // clamped to <= 200 above
		Offset:    int32(offset), //nolint:gosec // clamped to <= MaxInt32 above
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list segment members: %w", err))
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.UserID
	}
	return connect.NewResponse(&segmentv1.ListSegmentMembersResponse{UserIds: ids}), nil
}

// getSegment parses ids and loads the segment scoped to the tenant.
func (h *SegmentHandler) getSegment(ctx context.Context, tenantIDStr, segmentIDStr string) (dbgen.Segment, error) {
	tenantID, err := uuid.Parse(tenantIDStr)
	if err != nil {
		return dbgen.Segment{}, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	segmentID, err := uuid.Parse(segmentIDStr)
	if err != nil {
		return dbgen.Segment{}, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid segment_id: %w", err))
	}
	seg, err := h.q.GetSegment(ctx, dbgen.GetSegmentParams{TenantID: tenantID, ID: segmentID})
	if err != nil {
		return dbgen.Segment{}, connect.NewError(connect.CodeNotFound, fmt.Errorf("segment not found: %w", err))
	}
	return seg, nil
}

// validateDefinition rejects empty or malformed rule trees at the API boundary.
func validateDefinition(def *segmentv1.SegmentDefinition) error {
	if def == nil || (len(def.GetTraitConditions()) == 0 && len(def.GetEventConditions()) == 0) {
		return errors.New("definition needs at least one condition")
	}
	for _, tc := range def.GetTraitConditions() {
		if tc.GetTrait() == "" {
			return errors.New("trait condition: trait key is required")
		}
		if tc.GetOp() == segmentv1.TraitOp_TRAIT_OP_UNSPECIFIED {
			return errors.New("trait condition: op is required")
		}
		if tc.GetOp() != segmentv1.TraitOp_TRAIT_OP_EXISTS && tc.GetValue() == "" {
			return fmt.Errorf("trait condition %q: value is required", tc.GetTrait())
		}
	}
	for _, ec := range def.GetEventConditions() {
		if ec.GetEventName() == "" {
			return errors.New("event condition: event_name is required")
		}
	}
	return nil
}

func toSegmentPB(s dbgen.Segment) *segmentv1.Segment {
	def := &segmentv1.SegmentDefinition{}
	// Stored definitions were validated on write; a decode failure leaves an
	// empty definition rather than failing the whole listing.
	_ = protojson.Unmarshal(s.Definition, def)
	return &segmentv1.Segment{
		Id:              s.ID.String(),
		TenantId:        s.TenantID.String(),
		Name:            s.Name,
		Description:     s.Description,
		Definition:      def,
		MemberCount:     safeUint64(s.MemberCount),
		LastEvaluatedAt: tspb(s.LastEvaluatedAt),
		CreatedAt:       tspb(s.CreatedAt),
	}
}

// PreviewSegment reports how many users a definition would match right now.
// It never writes membership or publishes transitions: the console calls this
// on every keystroke while a rule is being edited.
func (h *SegmentHandler) PreviewSegment(
	ctx context.Context, req *connect.Request[segmentv1.PreviewSegmentRequest],
) (*connect.Response[segmentv1.PreviewSegmentResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if h.eval == nil {
		return nil, connect.NewError(connect.CodeUnimplemented,
			errors.New("segment evaluation is not configured (CLICKHOUSE_DSN unset)"))
	}
	def := req.Msg.GetDefinition()
	if len(def.GetTraitConditions()) == 0 && len(def.GetEventConditions()) == 0 {
		// An empty rule set matches everyone; returning 0 is friendlier than a
		// whole-tenant scan on the first keystroke.
		return connect.NewResponse(&segmentv1.PreviewSegmentResponse{}), nil
	}
	n, err := h.eval.Preview(ctx, tenantID, def)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("preview segment: %w", err))
	}
	return connect.NewResponse(&segmentv1.PreviewSegmentResponse{
		MatchingUsers: uint64(n), //nolint:gosec // match counts are non-negative
	}), nil
}
