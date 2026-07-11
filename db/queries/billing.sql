-- name: ListPlans :many
SELECT * FROM plans ORDER BY position;

-- name: GetTenantPlan :one
SELECT p.* FROM plans p
JOIN tenants t ON t.plan_id = p.id
WHERE t.id = $1;

-- name: SetTenantPlan :execrows
UPDATE tenants SET plan_id = $2 WHERE id = $1;
