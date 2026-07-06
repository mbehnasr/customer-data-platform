-- +goose Up

-- Per-tenant messaging provider configuration. config is AES-GCM-sealed JSON
-- (internal/secrets): credentials are never stored in plaintext. One default
-- provider per (tenant, channel) is what campaigns resolve at delivery time.
CREATE TABLE channel_providers (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    channel    text NOT NULL, -- email | sms | telegram | webhook
    kind       text NOT NULL, -- smtp | sendgrid | twilio | kavenegar | telegram_bot | generic_webhook
    name       text NOT NULL,
    config     bytea NOT NULL, -- sealed JSON credentials/settings
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX idx_channel_providers_tenant ON channel_providers (tenant_id, channel);

-- At most one default provider per tenant+channel.
CREATE UNIQUE INDEX idx_channel_providers_default
    ON channel_providers (tenant_id, channel) WHERE is_default;

-- +goose Down
DROP TABLE IF EXISTS channel_providers;
