-- name: UpsertProfileTraits :one
INSERT INTO profiles (tenant_id, user_id, traits, event_count, first_seen, last_seen)
VALUES ($1, $2, $3, 1, now(), now())
ON CONFLICT (tenant_id, user_id)
DO UPDATE SET traits      = profiles.traits || excluded.traits,
              event_count = profiles.event_count + 1,
              last_seen   = now()
RETURNING *;

-- name: TouchProfile :one
INSERT INTO profiles (tenant_id, user_id, event_count, first_seen, last_seen)
VALUES ($1, $2, 1, now(), now())
ON CONFLICT (tenant_id, user_id)
DO UPDATE SET event_count = profiles.event_count + 1,
              last_seen   = now()
RETURNING *;

-- name: GetProfile :one
SELECT * FROM profiles WHERE tenant_id = $1 AND user_id = $2;

-- name: ListProfiles :many
SELECT * FROM profiles
WHERE tenant_id = $1
ORDER BY last_seen DESC
LIMIT $2 OFFSET $3;

-- name: CountProfiles :one
SELECT count(*) FROM profiles WHERE tenant_id = $1;

-- name: SearchProfiles :many
-- Substring match on user_id or any trait value, so an operator can find a
-- person by id, email, or plan without knowing which field holds it.
SELECT * FROM profiles
WHERE tenant_id = $1
  AND (user_id ILIKE '%' || @search::text || '%' OR traits::text ILIKE '%' || @search::text || '%')
ORDER BY last_seen DESC
LIMIT $2 OFFSET $3;

-- name: CountSearchProfiles :one
SELECT count(*) FROM profiles
WHERE tenant_id = $1
  AND (user_id ILIKE '%' || @search::text || '%' OR traits::text ILIKE '%' || @search::text || '%');
