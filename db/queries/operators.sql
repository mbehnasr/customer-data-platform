-- name: CreateOperator :one
INSERT INTO operators (email, password_hash, role)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetOperatorByEmail :one
SELECT * FROM operators WHERE email = $1;

-- name: CountOperators :one
SELECT count(*) FROM operators;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, operator_id, expires_at)
VALUES ($1, $2, $3);

-- name: GetSessionOperator :one
SELECT o.* FROM sessions s
JOIN operators o ON o.id = s.operator_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= now();
