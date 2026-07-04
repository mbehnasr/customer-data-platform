-- +goose Up

-- Computed traits are tenant-defined rollups over event history (e.g. total_spend
-- = sum(cart_value) over checkout_started). The computer aggregates them in
-- ClickHouse each refresh tick and merges the numeric result into profiles.traits
-- under `name`, so segments can filter on them like any other trait.
CREATE TABLE computed_traits (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text NOT NULL,            -- trait key written onto profiles
    event_name  text NOT NULL,
    aggregation text NOT NULL,            -- count | sum | min | max
    property    text NOT NULL DEFAULT '', -- event property for sum/min/max
    window_days int  NOT NULL DEFAULT 0,  -- 0 = all time
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX idx_computed_traits_tenant ON computed_traits (tenant_id);

-- +goose Down
DROP TABLE IF EXISTS computed_traits;
