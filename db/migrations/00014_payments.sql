-- +goose Up

-- Prepaid plan periods. A payment activates a plan until plan_expires_at; at
-- expiry the tenant reverts to free and is prompted to renew. Regional gateways
-- (Zarinpal and peers) do one-time redirect payments, not recurring
-- subscriptions, so there is no stored card — renewal is a fresh payment.

-- Local charge amount for the payment gateway. Defaults mirror the USD catalog
-- price (price_minor = price_usd_cents, currency = usd); an operator using a
-- regional gateway sets currency + price_minor to their gateway's currency
-- (e.g. 'irr') and real amounts.
ALTER TABLE plans ADD COLUMN price_minor bigint NOT NULL DEFAULT 0;
ALTER TABLE plans ADD COLUMN currency    text   NOT NULL DEFAULT 'usd';
UPDATE plans SET price_minor = price_usd_cents;

-- A paid plan is valid until this instant; NULL = free / no expiry.
ALTER TABLE tenants ADD COLUMN plan_expires_at timestamptz;

-- One row per checkout attempt and its verification outcome, scoped by tenant.
CREATE TABLE payment_orders (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    plan_id       text NOT NULL REFERENCES plans (id),
    period_months int  NOT NULL DEFAULT 1,
    amount_minor  bigint NOT NULL,
    currency      text NOT NULL,
    status        text NOT NULL DEFAULT 'pending', -- pending | paid | failed | canceled
    provider_kind text NOT NULL,
    provider_ref  text NOT NULL DEFAULT '',        -- gateway authority / settled ref
    callback_ref  text NOT NULL UNIQUE,            -- our nonce, looked up on callback
    created_at    timestamptz NOT NULL DEFAULT now(),
    paid_at       timestamptz
);

CREATE INDEX idx_payment_orders_tenant ON payment_orders (tenant_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS payment_orders;
ALTER TABLE tenants DROP COLUMN IF EXISTS plan_expires_at;
ALTER TABLE plans DROP COLUMN IF EXISTS currency;
ALTER TABLE plans DROP COLUMN IF EXISTS price_minor;
