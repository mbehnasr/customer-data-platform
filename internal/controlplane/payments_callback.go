package controlplane

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mbehnasr/customer-data-platform/internal/payments"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// PaymentCallbackHandler handles the browser redirect a payment gateway sends
// after a payment. It re-verifies the settlement and, on success, activates the
// tenant's plan for the purchased period and records an audit entry — running
// with system authority (this is why it does not go through the operator-only
// SetTenantPlan RPC). It then redirects the browser back to the console.
//
// Mounted unauthenticated (like the OIDC callback): the unguessable order ref is
// the capability, and settlement is always re-verified against the gateway.
type PaymentCallbackHandler struct {
	pool      *pgxpool.Pool
	provider  payments.Provider
	returnURL string
}

// NewPaymentCallbackHandler builds the callback over the control-plane pool.
func NewPaymentCallbackHandler(pool *pgxpool.Pool, p payments.Provider, returnURL string) *PaymentCallbackHandler {
	return &PaymentCallbackHandler{pool: pool, provider: p, returnURL: returnURL}
}

func (h *PaymentCallbackHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		h.redirect(w, r, "failed")
		return
	}
	q := dbgen.New(h.pool)
	order, err := q.GetPaymentOrderByCallbackRef(ctx, ref)
	if err != nil {
		slog.Warn("payment callback: unknown order ref", "ref", ref)
		h.redirect(w, r, "failed")
		return
	}
	if order.Status == "paid" { // idempotent replay
		h.redirect(w, r, "ok")
		return
	}

	params := map[string]string{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			params[k] = v[0]
		}
	}
	res, err := h.provider.Verify(ctx, payments.VerifyRequest{
		ProviderRef: order.ProviderRef,
		AmountMinor: order.AmountMinor,
		Params:      params,
	})
	if err != nil {
		slog.Error("payment verify failed", "ref", ref, "err", err)
		h.redirect(w, r, "failed")
		return
	}
	if !res.Paid {
		_ = q.MarkPaymentOrderFailed(ctx, dbgen.MarkPaymentOrderFailedParams{ID: order.ID, Status: "failed"})
		h.redirect(w, r, "failed")
		return
	}

	if err := h.activate(ctx, order, res.SettledRef); err != nil {
		slog.Error("payment activation failed", "ref", ref, "err", err)
		h.redirect(w, r, "failed")
		return
	}
	slog.Info("plan purchased", "tenant", order.TenantID, "plan", order.PlanID, "months", order.PeriodMonths)
	h.redirect(w, r, "ok")
}

// activate marks the order paid, sets the tenant's plan + expiry, and audits —
// all in one transaction, guarded so a duplicate callback is a safe no-op.
func (h *PaymentCallbackHandler) activate(ctx context.Context, order dbgen.PaymentOrder, settledRef string) error {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := dbgen.New(h.pool).WithTx(tx)

	n, err := q.MarkPaymentOrderPaid(ctx, dbgen.MarkPaymentOrderPaidParams{ID: order.ID, ProviderRef: settledRef})
	if err != nil {
		return err
	}
	if n == 0 { // a concurrent callback already settled it
		return nil
	}
	expires := time.Now().UTC().AddDate(0, int(order.PeriodMonths), 0)
	if _, err := q.ActivateTenantPlan(ctx, dbgen.ActivateTenantPlanParams{
		ID:            order.TenantID,
		PlanID:        order.PlanID,
		PlanExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
	}); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{
		"order_id": order.ID.String(), "amount_minor": order.AmountMinor,
		"currency": order.Currency, "ref": settledRef,
	})
	if err := q.InsertAuditLog(ctx, dbgen.InsertAuditLogParams{
		TenantID:  pgtype.UUID{Bytes: order.TenantID, Valid: true},
		ActorKind: "system",
		Actor:     "payment:" + order.ProviderKind,
		Action:    "plan.purchase",
		Entity:    order.PlanID,
		Detail:    detail,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h *PaymentCallbackHandler) redirect(w http.ResponseWriter, r *http.Request, status string) {
	sep := "?"
	if strings.Contains(h.returnURL, "?") {
		sep = "&"
	}
	http.Redirect(w, r, h.returnURL+sep+"payment="+status, http.StatusFound)
}
