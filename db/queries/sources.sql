-- name: CreateSource :one
INSERT INTO sources (tenant_id, name, kind)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetSource :one
SELECT * FROM sources WHERE id = $1;

-- name: ListSourcesByTenant :many
SELECT * FROM sources WHERE tenant_id = $1 ORDER BY created_at DESC;
