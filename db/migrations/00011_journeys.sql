-- +goose Up

-- Journeys are multi-step, per-user flows: a segment transition admits a user,
-- who then advances through a node graph of send / wait / branch steps. The
-- graph lives in definition (validated by internal/journey); the trigger is
-- broken out into columns so the worker can look journeys up by segment.
CREATE TABLE journeys (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id            uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name                 text NOT NULL,
    segment_id           uuid NOT NULL REFERENCES segments (id) ON DELETE CASCADE,
    trigger              text NOT NULL,                  -- enter | exit
    exit_on_segment_exit boolean NOT NULL DEFAULT false, -- leaving the segment ends live runs
    definition           jsonb NOT NULL,                 -- {"start": "...", "nodes": {...}}
    status               text NOT NULL DEFAULT 'active', -- active | paused (paused = no new entries)
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX idx_journeys_segment ON journeys (segment_id);

-- One row per user per passage. node_id is the node the run is parked at
-- (waiting) or the last node executed (terminal states).
CREATE TABLE journey_runs (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL,
    journey_id uuid NOT NULL REFERENCES journeys (id) ON DELETE CASCADE,
    user_id    text NOT NULL,
    node_id    text NOT NULL DEFAULT '',
    state      text NOT NULL DEFAULT 'running', -- running | waiting | done | exited | failed
    wake_at    timestamptz,                     -- set while waiting
    detail     text NOT NULL DEFAULT '',
    entered_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- A user has at most one live run per journey (re-entry allowed once terminal).
CREATE UNIQUE INDEX idx_journey_runs_live ON journey_runs (journey_id, user_id)
    WHERE state IN ('running', 'waiting');
-- The wake loop scans due timers.
CREATE INDEX idx_journey_runs_due ON journey_runs (wake_at) WHERE state = 'waiting';
CREATE INDEX idx_journey_runs_journey ON journey_runs (journey_id, entered_at DESC);

-- Journey sends share the delivery log with campaigns: exactly one of
-- campaign_id / journey_id is set per row.
ALTER TABLE deliveries ALTER COLUMN campaign_id DROP NOT NULL;
ALTER TABLE deliveries ADD COLUMN journey_id uuid REFERENCES journeys (id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE deliveries DROP COLUMN IF EXISTS journey_id;
DELETE FROM deliveries WHERE campaign_id IS NULL;
ALTER TABLE deliveries ALTER COLUMN campaign_id SET NOT NULL;
DROP TABLE IF EXISTS journey_runs;
DROP TABLE IF EXISTS journeys;
