-- name: InsertAuditLog :exec
INSERT INTO audit_log (tenant_id, actor_kind, actor, action, entity, detail)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListAuditLog :many
SELECT * FROM audit_log
WHERE (sqlc.narg('tenant_id')::uuid IS NULL OR tenant_id = sqlc.narg('tenant_id'))
ORDER BY at DESC
LIMIT $1 OFFSET $2;
