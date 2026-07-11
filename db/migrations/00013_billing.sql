-- +goose Up

-- Plans cap monthly ingested events; the gateway enforces the cap through a
-- Redis counter (fail-open). Payment collection is external — the plan is the
-- entitlement record billing attaches to.
CREATE TABLE plans (
    id                  text PRIMARY KEY, -- free | growth | scale | enterprise
    name                text NOT NULL,
    monthly_event_limit bigint NOT NULL DEFAULT 0, -- 0 = unlimited
    price_usd_cents     bigint NOT NULL DEFAULT 0,
    position            int NOT NULL DEFAULT 0
);

INSERT INTO plans (id, name, monthly_event_limit, price_usd_cents, position) VALUES
    ('free',       'Free',       100000,   0,     1),
    ('growth',     'Growth',     2000000,  9900,  2),
    ('scale',      'Scale',      20000000, 49900, 3),
    ('enterprise', 'Enterprise', 0,        0,     4);

ALTER TABLE tenants ADD COLUMN plan_id text NOT NULL DEFAULT 'free' REFERENCES plans (id);

-- +goose Down
ALTER TABLE tenants DROP COLUMN IF EXISTS plan_id;
DROP TABLE IF EXISTS plans;
