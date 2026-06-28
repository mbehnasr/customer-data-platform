-- +goose Up

-- Tenants are the top-level isolation unit (a customer org / workspace).
-- Hybrid tenancy: dedicated_cluster is NULL for shared infra, or names the
-- dedicated shard/cluster a large tenant has been moved to.
CREATE TABLE tenants (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name              text NOT NULL,
    slug              text NOT NULL UNIQUE,
    plan              text NOT NULL DEFAULT 'free',
    dedicated_cluster text,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

-- A source is an ingestion origin within a tenant (web, ios, android, server).
CREATE TABLE sources (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name       text NOT NULL,
    kind       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX idx_sources_tenant ON sources (tenant_id);

-- API keys authenticate ingestion. The plaintext secret is never stored: we keep
-- a public prefix (for lookup/display) and a SHA-256 hash of the full secret.
CREATE TABLE api_keys (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    source_id    uuid NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
    prefix       text NOT NULL UNIQUE,
    secret_hash  bytea NOT NULL,
    last_used_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz
);

CREATE INDEX idx_api_keys_source ON api_keys (source_id);

-- App-level schema registry: the catalog of event names observed per tenant.
CREATE TABLE event_schemas (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    event_name text NOT NULL,
    seen_count bigint NOT NULL DEFAULT 0,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, event_name)
);

-- Observed properties per event, with inferred type. A changed value_type for an
-- existing property name signals schema drift.
CREATE TABLE event_properties (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_schema_id uuid NOT NULL REFERENCES event_schemas (id) ON DELETE CASCADE,
    name            text NOT NULL,
    value_type      text NOT NULL,
    seen_count      bigint NOT NULL DEFAULT 0,
    first_seen      timestamptz NOT NULL DEFAULT now(),
    last_seen       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (event_schema_id, name)
);

-- Identity graph: deterministic edges linking an anonymous_id to a user_id.
CREATE TABLE identity_edges (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    anonymous_id text NOT NULL,
    user_id      text NOT NULL,
    first_seen   timestamptz NOT NULL DEFAULT now(),
    last_seen    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, anonymous_id, user_id)
);

CREATE INDEX idx_identity_anon ON identity_edges (tenant_id, anonymous_id);
CREATE INDEX idx_identity_user ON identity_edges (tenant_id, user_id);

-- +goose Down
DROP TABLE IF EXISTS identity_edges;
DROP TABLE IF EXISTS event_properties;
DROP TABLE IF EXISTS event_schemas;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS sources;
DROP TABLE IF EXISTS tenants;
