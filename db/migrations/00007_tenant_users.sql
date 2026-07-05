-- +goose Up

-- Tenant users are customers' own logins (self-serve workspaces), distinct from
-- operators (the platform team). Email is globally unique for now so login does
-- not need a workspace picker; multi-workspace membership can relax this later.
CREATE TABLE tenant_users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL, -- bcrypt
    role          text NOT NULL DEFAULT 'owner', -- owner | admin | analyst
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_tenant_users_tenant ON tenant_users (tenant_id);

-- Same hashed-token session shape as operator sessions.
CREATE TABLE tenant_sessions (
    token_hash     bytea PRIMARY KEY,
    tenant_user_id uuid NOT NULL REFERENCES tenant_users (id) ON DELETE CASCADE,
    expires_at     timestamptz NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_tenant_sessions_expiry ON tenant_sessions (expires_at);

-- How the tenant came to exist: operator-created vs self-serve signup.
ALTER TABLE tenants ADD COLUMN signup_source text NOT NULL DEFAULT 'operator';

-- +goose Down
ALTER TABLE tenants DROP COLUMN IF EXISTS signup_source;
DROP TABLE IF EXISTS tenant_sessions;
DROP TABLE IF EXISTS tenant_users;
