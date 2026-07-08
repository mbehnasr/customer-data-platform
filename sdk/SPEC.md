# CDP SDK Specification

Normative behavior every CDP client SDK implements, derived from the reference
JS SDK (`sdk/js`). The wire contract is the same for all platforms, so a native
SDK is a thin client over HTTP — no code generation required. See
[docs/customer/API.md](../docs/customer/API.md) for the raw HTTP contract.

## Wire contract

All calls are HTTP `POST` with `Content-Type: application/json` and
`Authorization: Bearer <writeKey>` (the full `prefix.secret` API key), to the
ingestion gateway:

| Method | Path | Body |
|---|---|---|
| Track | `/cdp.ingest.v1.IngestService/Track` | `{ "event": <Event> }` |
| Batch | `/cdp.ingest.v1.IngestService/Batch` | `{ "events": [<Event>...] }` |
| Identify | `/cdp.ingest.v1.IngestService/Identify` | `{ "anonymousId", "userId", "traits" }` |

`<Event>` = `{ eventId, name, anonymousId, userId?, properties?, occurredAt }`
where `eventId` is a UUID the client generates and `occurredAt` is RFC 3339.
A `200` response means accepted; the gateway deduplicates by `eventId`.

## Required behavior

1. **Anonymous id** — on first use, generate a UUID and persist it (platform
   key-value store). Reuse it across launches. Every event carries it.
2. **Identify** — `identify(userId, traits?)` persists `userId` locally so all
   subsequent events include it, and sends an Identify call linking
   `anonymousId → userId` with traits.
3. **Batching** — `track` enqueues; the queue flushes when it reaches
   `batchSize` (default 20) or every `flushIntervalMs` (default 5000 ms),
   whichever first. `flush()` sends immediately.
4. **Retry** — on a failed flush, re-queue the batch at the front so it retries
   on the next flush; never drop on transient failure.
5. **Bounded queue** — cap at `maxQueue` (default 1000); drop oldest when full
   so a long offline period cannot exhaust memory.
6. **Flush on background** — flush when the app backgrounds / the page unloads
   (use `keepalive`/background-safe transport) so queued events aren't lost.
7. **Never throw into the host app** — network/serialization errors are handled
   internally; public methods do not surface transport errors to callers.

## Configuration

| Option | Default | Meaning |
|---|---|---|
| `writeKey` | (required) | API key `prefix.secret` |
| `endpoint` | platform default | gateway base URL |
| `flushIntervalMs` | 5000 | periodic flush cadence |
| `batchSize` | 20 | flush when queue reaches this |
| `maxQueue` | 1000 | drop-oldest cap |

## Public surface (per platform idiom)

- `init/configure(options)` — start the client + flush timer.
- `track(name, properties?)`
- `identify(userId, traits?)`
- `flush()` — force send.
- `reset()` — clear `userId` (keep or rotate `anonymousId` on logout).
