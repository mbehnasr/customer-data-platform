-- name: GetPlan :one
SELECT * FROM plans WHERE id = $1;

-- name: GetTenantPlanExpiry :one
SELECT plan_expires_at FROM tenants WHERE id = $1;

-- name: CreatePaymentOrder :one
INSERT INTO payment_orders (
    tenant_id, plan_id, period_months, amount_minor, currency, provider_kind, callback_ref
) VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: SetPaymentOrderRef :exec
UPDATE payment_orders SET provider_ref = $2 WHERE id = $1;

-- name: GetPaymentOrderByCallbackRef :one
SELECT * FROM payment_orders WHERE callback_ref = $1;

-- name: MarkPaymentOrderPaid :execrows
UPDATE payment_orders
SET status = 'paid', paid_at = now(), provider_ref = $2
WHERE id = $1 AND status = 'pending';

-- name: MarkPaymentOrderFailed :exec
UPDATE payment_orders SET status = $2 WHERE id = $1 AND status = 'pending';

-- name: ListPaymentOrders :many
SELECT * FROM payment_orders WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT $2;

-- name: ActivateTenantPlan :execrows
UPDATE tenants SET plan_id = $2, plan_expires_at = $3 WHERE id = $1;

-- name: ExpireTenantPlans :execrows
UPDATE tenants
SET plan_id = 'free', plan_expires_at = NULL
WHERE plan_expires_at IS NOT NULL AND plan_expires_at < now() AND plan_id <> 'free';
