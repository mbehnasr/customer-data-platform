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
	"github.com/mbehnasr/customer-data-platform/internal/payments"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// BillingHandler implements billingv1connect.BillingServiceHandler. Usage
// numbers come from the analytics store (the customer-facing truth); the
// gateway's Redis counter only enforces the cap.
type BillingHandler struct {
	q  *dbgen.Queries
	an *analytics.Service // nil = usage history unavailable

	// Payments (nil = disabled): a tenant owner can buy a paid plan through a
	// regional gateway. The callback (payments_callback.go) activates the plan.
	payments    payments.Provider
	callbackURL string // full URL of /billing/pay/callback the gateway returns to
}

var _ billingv1connect.BillingServiceHandler = (*BillingHandler)(nil)

// NewBillingHandler builds the handler over the control-plane pool.
func NewBillingHandler(pool *pgxpool.Pool, an *analytics.Service) *BillingHandler {
	return &BillingHandler{q: dbgen.New(pool), an: an}
}

// WithPayments enables self-serve checkout through the given gateway. callbackURL
// is the public URL of the callback endpoint the gateway redirects back to.
func (h *BillingHandler) WithPayments(p payments.Provider, callbackURL string) *BillingHandler {
	h.payments = p
	h.callbackURL = callbackURL
	return h
}

// ListPlans returns the plan catalog. It is public pricing: operators and tenant
// users (for the self-serve upgrade UI) may both read it — see the exemption in
// TenantScopeInterceptor.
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
	if expiry, eerr := h.q.GetTenantPlanExpiry(ctx, tenantID); eerr == nil && expiry.Valid {
		resp.PlanExpiresAt = expiry.Time.UTC().Format(time.RFC3339)
	}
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
		PriceMinor:        p.PriceMinor,
		Currency:          p.Currency,
	}
}

// CreateCheckout starts a payment to move the tenant onto a paid plan for a
// prepaid period. It is a tenant-owner (or operator) action; the tenant-scope
// interceptor already pins a tenant user to their own workspace. The plan is
// activated only when the gateway calls back (payments_callback.go).
func (h *BillingHandler) CreateCheckout(
	ctx context.Context, req *connect.Request[billingv1.CreateCheckoutRequest],
) (*connect.Response[billingv1.CreateCheckoutResponse], error) {
	if h.payments == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("payments are not enabled"))
	}
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	}
	if p.Kind == auth.KindTenantUser && p.Role != "owner" {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only the workspace owner can purchase a plan"))
	}
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	plan, err := h.q.GetPlan(ctx, req.Msg.GetPlanId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown plan"))
	}
	if plan.PriceMinor <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			errors.New("this plan is not purchasable self-serve"))
	}
	period := req.Msg.GetPeriodMonths()
	if period <= 0 {
		period = 1
	}
	amount := plan.PriceMinor * int64(period)

	callbackRef := uuid.NewString()
	order, err := h.q.CreatePaymentOrder(ctx, dbgen.CreatePaymentOrderParams{
		TenantID:     tenantID,
		PlanID:       plan.ID,
		PeriodMonths: period,
		AmountMinor:  amount,
		Currency:     plan.Currency,
		ProviderKind: h.payments.Kind(),
		CallbackRef:  callbackRef,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create order: %w", err))
	}

	start, err := h.payments.StartPayment(ctx, payments.StartRequest{
		OrderID:     order.ID.String(),
		AmountMinor: amount,
		Currency:    plan.Currency,
		Description: fmt.Sprintf("%s plan — %d month(s)", plan.Name, period),
		CallbackURL: h.callbackURL + "?ref=" + callbackRef,
	})
	if err != nil {
		_ = h.q.MarkPaymentOrderFailed(ctx, dbgen.MarkPaymentOrderFailedParams{ID: order.ID, Status: "failed"})
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("start payment: %w", err))
	}
	if err := h.q.SetPaymentOrderRef(ctx, dbgen.SetPaymentOrderRefParams{
		ID: order.ID, ProviderRef: start.ProviderRef,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("save order ref: %w", err))
	}
	return connect.NewResponse(&billingv1.CreateCheckoutResponse{
		RedirectUrl: start.RedirectURL,
		OrderId:     order.ID.String(),
	}), nil
}

// ListPayments returns the tenant's checkout history (newest first).
func (h *BillingHandler) ListPayments(
	ctx context.Context, req *connect.Request[billingv1.ListPaymentsRequest],
) (*connect.Response[billingv1.ListPaymentsResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListPaymentOrders(ctx, dbgen.ListPaymentOrdersParams{TenantID: tenantID, Limit: 50})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list payments: %w", err))
	}
	out := make([]*billingv1.PaymentOrder, len(rows))
	for i, o := range rows {
		out[i] = paymentOrderPB(o)
	}
	return connect.NewResponse(&billingv1.ListPaymentsResponse{Orders: out}), nil
}

func paymentOrderPB(o dbgen.PaymentOrder) *billingv1.PaymentOrder {
	pb := &billingv1.PaymentOrder{
		Id:           o.ID.String(),
		PlanId:       o.PlanID,
		PeriodMonths: o.PeriodMonths,
		AmountMinor:  o.AmountMinor,
		Currency:     o.Currency,
		Status:       o.Status,
	}
	if o.CreatedAt.Valid {
		pb.CreatedAt = o.CreatedAt.Time.UTC().Format(time.RFC3339)
	}
	if o.PaidAt.Valid {
		pb.PaidAt = o.PaidAt.Time.UTC().Format(time.RFC3339)
	}
	return pb
}
