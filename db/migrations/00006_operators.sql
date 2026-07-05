-- +goose Up

-- Operators are console users (the platform team). Ingestion API keys are a
-- separate mechanism (api_keys); operators authenticate the admin surfaces.
CREATE TABLE operators (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL, -- bcrypt
    role          text NOT NULL DEFAULT 'admin',
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Server-side sessions: only the SHA-256 of the bearer token is stored, so a DB
-- leak does not leak usable sessions.
CREATE TABLE sessions (
    token_hash  bytea PRIMARY KEY,
    operator_id uuid NOT NULL REFERENCES operators (id) ON DELETE CASCADE,
    expires_at  timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_sessions_expiry ON sessions (expires_at);

-- +goose Down
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS operators;
