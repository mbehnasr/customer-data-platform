-- +goose Up

-- A/B testing: a campaign may carry message variants; the worker assigns each
-- user deterministically (hash of campaign+user over the weights) so a user
-- always sees the same variant. Deliveries record which variant went out, and
-- goal_event names the conversion event measured per variant.
ALTER TABLE campaigns ADD COLUMN variants jsonb NOT NULL DEFAULT '[]';
-- [{"name": "A", "subject": "...", "body": "...", "weight": 50}, ...]
ALTER TABLE campaigns ADD COLUMN goal_event text NOT NULL DEFAULT '';
ALTER TABLE deliveries ADD COLUMN variant text NOT NULL DEFAULT '';

CREATE INDEX idx_deliveries_variant ON deliveries (campaign_id, variant, status);

-- +goose Down
DROP INDEX IF EXISTS idx_deliveries_variant;
ALTER TABLE deliveries DROP COLUMN IF EXISTS variant;
ALTER TABLE campaigns DROP COLUMN IF EXISTS goal_event;
ALTER TABLE campaigns DROP COLUMN IF EXISTS variants;
