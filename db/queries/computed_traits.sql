-- name: CreateComputedTrait :one
INSERT INTO computed_traits (tenant_id, name, event_name, aggregation, property, window_days)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListComputedTraits :many
SELECT * FROM computed_traits WHERE tenant_id = $1 ORDER BY created_at;

-- name: ListAllComputedTraits :many
SELECT * FROM computed_traits ORDER BY created_at;

-- name: DeleteComputedTrait :execrows
DELETE FROM computed_traits WHERE tenant_id = $1 AND id = $2;
