-- +goose Up

-- Segments are tenant-scoped audiences defined by a rule tree (trait conditions
-- over profiles + behavioral event conditions over ClickHouse). The definition is
-- the protojson encoding of cdp.segment.v1.SegmentDefinition; membership is
-- recomputed by the evaluator and cached in segment_members.
CREATE TABLE segments (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name              text NOT NULL,
    description       text NOT NULL DEFAULT '',
    definition        jsonb NOT NULL,
    member_count      bigint NOT NULL DEFAULT 0,
    last_evaluated_at timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX idx_segments_tenant ON segments (tenant_id);

-- Materialized membership from the most recent evaluation.
CREATE TABLE segment_members (
    segment_id uuid NOT NULL REFERENCES segments (id) ON DELETE CASCADE,
    tenant_id  uuid NOT NULL,
    user_id    text NOT NULL,
    added_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (segment_id, user_id)
);

CREATE INDEX idx_segment_members_tenant_user ON segment_members (tenant_id, user_id);

-- +goose Down
DROP TABLE IF EXISTS segment_members;
DROP TABLE IF EXISTS segments;
