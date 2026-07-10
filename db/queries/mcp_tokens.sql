-- name: CreateMcpToken :one
INSERT INTO mcp_tokens (tenant_id, name, token_hash)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetTenantByMcpToken :one
SELECT tenant_id FROM mcp_tokens WHERE token_hash = $1;

-- name: TouchMcpToken :exec
UPDATE mcp_tokens SET last_used_at = now() WHERE token_hash = $1;

-- name: ListMcpTokens :many
SELECT id, name, created_at, last_used_at FROM mcp_tokens
WHERE tenant_id = $1 ORDER BY created_at;

-- name: DeleteMcpToken :execrows
DELETE FROM mcp_tokens WHERE tenant_id = $1 AND id = $2;
