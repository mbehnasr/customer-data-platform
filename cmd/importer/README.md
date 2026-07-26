# importer — historical backfill

`importer` streams a vendor's historical export into the platform through the
ingestion API, reusing the **same field translation** as the live compatibility
adapters (`internal/gateway/compat`). Migration compatibility handles *live*
traffic; the importer brings the *history* so segments, funnels, and retention
are right on day one.

See [docs/architecture/MIGRATION_COMPAT.md](../../docs/architecture/MIGRATION_COMPAT.md) §5.

## Input

One JSON record per line (NDJSON):

- **`-source segment`** — Segment tracking-API messages
  (`{"type":"track","event":...,"messageId":...,"timestamp":...}`), including
  `identify`, `page`, `screen`. Unsupported types (`group`/`alias`) are skipped.
- **`-source webengage`** — WebEngage events (`{"eventName":...,"eventData":...}`)
  and user upserts (`{"attributes":{"we_email":...}}`), auto-detected per line.
  `we_` reserved attributes are stripped to plain traits.

Track events are batched to `Batch`; identifies go to `Identify`. `occurredAt`
(Segment `timestamp` / WebEngage `eventTime`) is preserved, and a stable event id
(Segment `messageId`) makes track events idempotent at the gateway.

## Usage

```bash
go build -o bin/importer ./cmd/importer

# Preview an export — translate and count, send nothing, write no checkpoint.
bin/importer -source segment -input events.ndjson -dry-run

# Backfill against a gateway at 500 events/sec, resumable.
bin/importer -source webengage -input export.ndjson \
  -endpoint https://ingest.yourco.com -key "$CDP_WRITE_KEY" \
  -rate 500 -checkpoint export.cursor
```

| Flag | Default | Purpose |
|------|---------|---------|
| `-source` | *(required)* | `segment` or `webengage` |
| `-input` | `-` | NDJSON path, or `-` for stdin |
| `-endpoint` | `$GATEWAY_URL` or `http://localhost:8080` | ingestion gateway base URL |
| `-key` | `$CDP_WRITE_KEY` | API key (required unless `-dry-run`) |
| `-batch` | `100` | track events per `Batch` call |
| `-rate` | `0` | max events/sec (`0` = unlimited) |
| `-checkpoint` | `<input>.cursor` for a file | resume progress file |
| `-dry-run` | `false` | translate + count only |

## Resume & safety

Progress is checkpointed after each committed batch/identify. If the import is
interrupted (or you simply re-run the same command), it **resumes** from the
checkpoint rather than re-sending. Backfills count toward the plan's monthly
quota (fail-open — never dropped); pace with `-rate` and consider a temporary
quota lift for the initial load.

After cutover, confirm the numbers agree with
[`scripts/migration-parity.py`](../../scripts/migration-parity.py) before
retiring the source tool.
