-- name: CreateJourney :one
INSERT INTO journeys (tenant_id, name, segment_id, trigger, exit_on_segment_exit, definition)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListJourneys :many
SELECT * FROM journeys WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: GetJourney :one
SELECT * FROM journeys WHERE tenant_id = $1 AND id = $2;

-- name: GetJourneyByID :one
SELECT * FROM journeys WHERE id = $1;

-- name: ListActiveJourneysBySegment :many
SELECT * FROM journeys WHERE segment_id = $1 AND status = 'active';

-- name: SetJourneyStatus :execrows
UPDATE journeys SET status = $3, updated_at = now()
WHERE tenant_id = $1 AND id = $2;

-- name: DeleteJourney :execrows
DELETE FROM journeys WHERE tenant_id = $1 AND id = $2;

-- name: CreateJourneyRun :one
INSERT INTO journey_runs (tenant_id, journey_id, user_id, node_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (journey_id, user_id) WHERE state IN ('running', 'waiting') DO NOTHING
RETURNING *;

-- name: UpdateJourneyRun :exec
UPDATE journey_runs SET node_id = $2, state = $3, wake_at = $4, detail = $5, updated_at = now()
WHERE id = $1;

-- name: ClaimDueJourneyRuns :many
UPDATE journey_runs SET state = 'running', wake_at = NULL, updated_at = now()
WHERE id IN (
    SELECT id FROM journey_runs
    WHERE state = 'waiting' AND wake_at <= now()
    ORDER BY wake_at
    LIMIT $1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: ExitLiveJourneyRuns :execrows
UPDATE journey_runs SET state = 'exited', detail = 'left trigger segment', updated_at = now()
WHERE journey_id = $1 AND user_id = $2 AND state IN ('running', 'waiting');

-- name: ListJourneyRuns :many
SELECT * FROM journey_runs
WHERE tenant_id = $1 AND journey_id = $2
ORDER BY entered_at DESC
LIMIT $3;

-- name: JourneyRunCounts :many
SELECT journey_id, state, count(*) AS n
FROM journey_runs
WHERE tenant_id = $1
GROUP BY journey_id, state;
