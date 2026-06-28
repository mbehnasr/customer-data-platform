-- name: UpsertIdentityEdge :one
INSERT INTO identity_edges (tenant_id, anonymous_id, user_id, first_seen, last_seen)
VALUES ($1, $2, $3, now(), now())
ON CONFLICT (tenant_id, anonymous_id, user_id)
DO UPDATE SET last_seen = now()
RETURNING *;

-- name: ListUserIDsByAnonymous :many
SELECT user_id FROM identity_edges WHERE tenant_id = $1 AND anonymous_id = $2;

-- name: ListAnonymousByUser :many
SELECT anonymous_id FROM identity_edges WHERE tenant_id = $1 AND user_id = $2;
