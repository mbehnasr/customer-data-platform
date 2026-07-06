-- name: CreateChannelProvider :one
INSERT INTO channel_providers (tenant_id, channel, kind, name, config, is_default)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListChannelProviders :many
SELECT * FROM channel_providers WHERE tenant_id = $1 ORDER BY channel, created_at;

-- name: GetChannelProvider :one
SELECT * FROM channel_providers WHERE tenant_id = $1 AND id = $2;

-- name: GetDefaultChannelProvider :one
SELECT * FROM channel_providers
WHERE tenant_id = $1 AND channel = $2 AND is_default
LIMIT 1;

-- name: ClearDefaultChannelProvider :exec
UPDATE channel_providers SET is_default = false
WHERE tenant_id = $1 AND channel = $2 AND is_default;

-- name: DeleteChannelProvider :execrows
DELETE FROM channel_providers WHERE tenant_id = $1 AND id = $2;
