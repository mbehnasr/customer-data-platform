-- name: CreateSegment :one
INSERT INTO segments (tenant_id, name, description, definition)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListSegments :many
SELECT * FROM segments WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: GetSegment :one
SELECT * FROM segments WHERE tenant_id = $1 AND id = $2;

-- name: ListAllSegments :many
SELECT * FROM segments ORDER BY created_at;

-- name: DeleteSegment :execrows
DELETE FROM segments WHERE tenant_id = $1 AND id = $2;

-- name: SetSegmentEvaluated :exec
UPDATE segments
SET member_count = $2, last_evaluated_at = now(), updated_at = now()
WHERE id = $1;

-- name: DeleteSegmentMembers :exec
DELETE FROM segment_members WHERE segment_id = $1;

-- name: InsertSegmentMembers :copyfrom
INSERT INTO segment_members (segment_id, tenant_id, user_id) VALUES ($1, $2, $3);

-- name: ListSegmentMemberIDs :many
SELECT user_id FROM segment_members WHERE segment_id = $1;

-- name: AddSegmentMember :execrows
INSERT INTO segment_members (segment_id, tenant_id, user_id)
VALUES ($1, $2, $3)
ON CONFLICT (segment_id, user_id) DO NOTHING;

-- name: RemoveSegmentMember :execrows
DELETE FROM segment_members WHERE segment_id = $1 AND user_id = $2;

-- name: BumpSegmentMemberCount :exec
UPDATE segments
SET member_count = greatest(0, member_count + sqlc.arg(delta)::bigint), updated_at = now()
WHERE id = $1;

-- name: ListSegmentMembers :many
SELECT user_id, added_at FROM segment_members
WHERE segment_id = $1
ORDER BY user_id
LIMIT $2 OFFSET $3;
