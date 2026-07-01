-- ClickHouse schema for the CDP event store.
-- Applied automatically by the processor on startup (CREATE TABLE IF NOT EXISTS);
-- kept here as the source-of-truth reference for ops.

CREATE TABLE IF NOT EXISTS events (
    tenant_id     UUID,
    event_id      UUID,
    source_id     UUID,
    type          LowCardinality(String),
    name          String,
    anonymous_id  String,
    user_id       String,
    properties    String,               -- raw JSON; query with JSONExtract*
    occurred_at   DateTime64(3),
    received_at   DateTime64(3),
    ingested_at   DateTime64(3) DEFAULT now64(3)
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(received_at)
ORDER BY (tenant_id, name, received_at, event_id);
