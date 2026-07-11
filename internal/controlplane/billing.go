package controlplane

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	billingv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/billing/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/billing/v1/billingv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/analytics"
	"github.com/mbehnasr/customer-data-platform/internal/auth"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// BillingHandler implements billingv1connect.BillingServiceHandler. Usage
// numbers come from the analytics store (the customer-facing truth); the
// gateway's Redis counter only enforces the cap.
type BillingHandler struct {
	q  *dbgen.Queries
	an *analytics.Service // nil = usage history unavailable
}

var _ billingv1connect.BillingServiceHandler = (*BillingHandler)(nil)

// NewBillingHandler builds the handler over the control-plane pool.
func NewBillingHandler(pool *pgxpool.Pool, an *analytics.Service) *BillingHandler {
	return &BillingHandler{q: dbgen.New(pool), an: an}
}

// ListPlans returns the plan catalog (operator-only: the request carries no
// tenant_id, so the tenant-scope interceptor rejects tenant users).
func (h *BillingHandler) ListPlans(
	ctx context.Context, _ *connect.Request[billingv1.ListPlansRequest],
) (*connect.Response[billingv1.ListPlansResponse], error) {
	rows, err := h.q.ListPlans(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list plans: %w", err))
	}
	out := make([]*billingv1.Plan, len(rows))
	for i, p := range rows {
		out[i] = planPB(p)
	}
	return connect.NewResponse(&billingv1.ListPlansResponse{Plans: out}), nil
}

// GetUsage returns the tenant's plan plus measured monthly event volumes.
func (h *BillingHandler) GetUsage(
	ctx context.Context, req *connect.Request[billingv1.GetUsageRequest],
) (*connect.Response[billingv1.GetUsageResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	plan, err := h.q.GetTenantPlan(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("tenant not found"))
	}
	resp := &billingv1.GetUsageResponse{Plan: planPB(plan)}
	if h.an != nil {
		history, herr := h.an.MonthlyEventCounts(ctx, tenantID.String(), 6)
		if herr != nil {
			return nil, connect.NewError(connect.CodeInternal, herr)
		}
		current := time.Now().UTC().Format("2006-01")
		for _, m := range history {
			resp.History = append(resp.History, &billingv1.MonthUsage{Month: m.Month, Events: m.Events})
			if m.Month == current {
				resp.EventsThisMonth = m.Events
			}
		}
	}
	return connect.NewResponse(resp), nil
}

// SetTenantPlan moves a tenant to another plan. Operator-only: customers must
// not upgrade themselves; the tenant-scope interceptor alone would let a
// tenant owner address their own tenant_id.
func (h *BillingHandler) SetTenantPlan(
	ctx context.Context, req *connect.Request[billingv1.SetTenantPlanRequest],
) (*connect.Response[billingv1.SetTenantPlanResponse], error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || p.Kind != auth.KindOperator {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only operators can change a workspace's plan"))
	}
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if req.Msg.GetPlanId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("plan_id is required"))
	}
	n, err := h.q.SetTenantPlan(ctx, dbgen.SetTenantPlanParams{
		ID:     tenantID,
		PlanID: req.Msg.GetPlanId(),
	})
	if err != nil {
		// Most likely the FK: unknown plan id.
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("set plan: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("tenant not found"))
	}
	return connect.NewResponse(&billingv1.SetTenantPlanResponse{}), nil
}

func planPB(p dbgen.Plan) *billingv1.Plan {
	return &billingv1.Plan{
		Id:                p.ID,
		Name:              p.Name,
		MonthlyEventLimit: p.MonthlyEventLimit,
		PriceUsdCents:     p.PriceUsdCents,
	}
}
