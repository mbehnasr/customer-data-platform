-- name: UpsertEventSchema :one
INSERT INTO event_schemas (tenant_id, event_name, seen_count, first_seen, last_seen)
VALUES ($1, $2, 1, now(), now())
ON CONFLICT (tenant_id, event_name)
DO UPDATE SET seen_count = event_schemas.seen_count + 1, last_seen = now()
RETURNING *;

-- name: UpsertEventProperty :one
INSERT INTO event_properties (event_schema_id, name, value_type, seen_count, first_seen, last_seen)
VALUES ($1, $2, $3, 1, now(), now())
ON CONFLICT (event_schema_id, name)
DO UPDATE SET seen_count = event_properties.seen_count + 1, last_seen = now()
RETURNING *;

-- name: ListEventSchemas :many
SELECT * FROM event_schemas WHERE tenant_id = $1 ORDER BY last_seen DESC;

-- name: ListEventProperties :many
SELECT * FROM event_properties WHERE event_schema_id = $1 ORDER BY name;
