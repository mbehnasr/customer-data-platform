-- +goose Up

-- MCP tokens let a marketing team connect an AI assistant (Claude) to one
-- workspace. Like API keys, only a SHA-256 of the token is stored; every MCP
-- tool derives the tenant from the token, never from a parameter.
CREATE TABLE mcp_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX idx_mcp_tokens_tenant ON mcp_tokens (tenant_id);

-- +goose Down
DROP TABLE IF EXISTS mcp_tokens;
