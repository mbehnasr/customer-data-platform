-- name: CreateTenantUser :one
INSERT INTO tenant_users (tenant_id, email, password_hash, role)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetTenantUserByEmail :one
SELECT * FROM tenant_users WHERE email = $1;

-- name: ListTenantUsers :many
SELECT * FROM tenant_users WHERE tenant_id = $1 ORDER BY created_at;

-- name: CreateTenantSession :exec
INSERT INTO tenant_sessions (token_hash, tenant_user_id, expires_at)
VALUES ($1, $2, $3);

-- name: GetTenantSessionUser :one
SELECT u.* FROM tenant_sessions s
JOIN tenant_users u ON u.id = s.tenant_user_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: DeleteTenantSession :exec
DELETE FROM tenant_sessions WHERE token_hash = $1;

-- name: DeleteExpiredTenantSessions :exec
DELETE FROM tenant_sessions WHERE expires_at <= now();
