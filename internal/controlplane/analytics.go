package controlplane

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	analyticsv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/analytics/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/analytics/v1/analyticsv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/analytics"
)

// AnalyticsHandler implements analyticsv1connect.AnalyticsServiceHandler over the
// ClickHouse-backed analytics service; svc may be nil when ClickHouse is not
// configured, making every RPC fail with Unavailable.
type AnalyticsHandler struct {
	svc *analytics.Service
}

var _ analyticsv1connect.AnalyticsServiceHandler = (*AnalyticsHandler)(nil)

// NewAnalyticsHandler builds the handler; svc may be nil.
func NewAnalyticsHandler(svc *analytics.Service) *AnalyticsHandler {
	return &AnalyticsHandler{svc: svc}
}

// Funnel computes ordered step conversion.
func (h *AnalyticsHandler) Funnel(
	ctx context.Context, req *connect.Request[analyticsv1.FunnelRequest],
) (*connect.Response[analyticsv1.FunnelResponse], error) {
	if h.svc == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("analytics needs ClickHouse configured"))
	}
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	steps, err := h.svc.Funnel(ctx, tenantID.String(), req.Msg.GetSteps(),
		req.Msg.GetWindowHours(), req.Msg.GetPeriodDays())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out := make([]*analyticsv1.FunnelStep, len(steps))
	var first uint64
	for i, s := range steps {
		if i == 0 {
			first = s.Users
		}
		conv := 0.0
		if first > 0 {
			conv = float64(s.Users) / float64(first)
		}
		out[i] = &analyticsv1.FunnelStep{EventName: s.EventName, Users: s.Users, Conversion: conv}
	}
	return connect.NewResponse(&analyticsv1.FunnelResponse{Steps: out}), nil
}

// Retention computes daily first-seen cohorts.
func (h *AnalyticsHandler) Retention(
	ctx context.Context, req *connect.Request[analyticsv1.RetentionRequest],
) (*connect.Response[analyticsv1.RetentionResponse], error) {
	if h.svc == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("analytics needs ClickHouse configured"))
	}
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	cohorts, err := h.svc.Retention(ctx, tenantID.String(), req.Msg.GetDays(), req.Msg.GetPeriodDays())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := make([]*analyticsv1.RetentionCohort, len(cohorts))
	for i, c := range cohorts {
		out[i] = &analyticsv1.RetentionCohort{
			CohortDate: timestamppb.New(c.Date),
			Size:       c.Size,
			Retained:   c.Retained,
		}
	}
	return connect.NewResponse(&analyticsv1.RetentionResponse{Cohorts: out}), nil
}

// UserEvents returns one person's recent raw events — the activity timeline
// shown on a user's profile page.
func (h *AnalyticsHandler) UserEvents(
	ctx context.Context, req *connect.Request[analyticsv1.UserEventsRequest],
) (*connect.Response[analyticsv1.UserEventsResponse], error) {
	if h.svc == nil {
		return nil, connect.NewError(connect.CodeUnimplemented,
			errors.New("analytics is not configured (CLICKHOUSE_DSN unset)"))
	}
	if req.Msg.GetUserId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("user_id is required"))
	}
	evs, err := h.svc.UserEvents(ctx, req.Msg.GetTenantId(), req.Msg.GetUserId(), req.Msg.GetLimit())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := make([]*analyticsv1.UserEvent, len(evs))
	for i, e := range evs {
		out[i] = &analyticsv1.UserEvent{
			EventId:        e.EventID,
			Name:           e.Name,
			Type:           e.Type,
			PropertiesJson: e.Properties,
			ReceivedAt:     timestamppb.New(e.ReceivedAt),
		}
	}
	return connect.NewResponse(&analyticsv1.UserEventsResponse{Events: out}), nil
}
