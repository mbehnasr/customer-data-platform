-- +goose Up

-- Unified customer profiles: one row per identified user per tenant. Traits are
-- accumulated from identify calls (shallow JSONB merge, newest value wins);
-- last_seen/event_count are advanced by every event carrying the user_id.
-- Anonymous-only activity stays in identity_edges until the user is identified.
CREATE TABLE profiles (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id     text NOT NULL,
    traits      jsonb NOT NULL DEFAULT '{}'::jsonb,
    event_count bigint NOT NULL DEFAULT 0,
    first_seen  timestamptz NOT NULL DEFAULT now(),
    last_seen   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, user_id)
);

CREATE INDEX idx_profiles_tenant_last_seen ON profiles (tenant_id, last_seen DESC);

-- +goose Down
DROP TABLE IF EXISTS profiles;
