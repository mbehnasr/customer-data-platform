-- +goose Up

-- Campaigns bind a segment trigger (enter/exit) to a channel action. The worker
-- consumes segments.transitions, matches active campaigns, renders the message
-- template with profile traits, delivers, and records the outcome.
CREATE TABLE campaigns (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name           text NOT NULL,
    segment_id     uuid NOT NULL REFERENCES segments (id) ON DELETE CASCADE,
    trigger        text NOT NULL,                -- enter | exit
    channel        text NOT NULL,                -- webhook | email | sms | push
    config         jsonb NOT NULL DEFAULT '{}',  -- channel settings, e.g. {"url": ...}
    subject        text NOT NULL DEFAULT '',
    body           text NOT NULL,                -- Go template over {{.UserID}}/{{.Traits.x}}
    status         text NOT NULL DEFAULT 'active', -- active | paused
    cooldown_hours int  NOT NULL DEFAULT 24,     -- min gap between sends per user
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX idx_campaigns_segment ON campaigns (segment_id);

-- Delivery log: one row per matched trigger (sent, failed, or skipped by capping).
CREATE TABLE deliveries (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL,
    campaign_id uuid NOT NULL REFERENCES campaigns (id) ON DELETE CASCADE,
    user_id     text NOT NULL,
    channel     text NOT NULL,
    status      text NOT NULL, -- sent | failed | skipped
    detail      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_deliveries_campaign ON deliveries (campaign_id, created_at DESC);
CREATE INDEX idx_deliveries_cap ON deliveries (campaign_id, user_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS deliveries;
DROP TABLE IF EXISTS campaigns;
