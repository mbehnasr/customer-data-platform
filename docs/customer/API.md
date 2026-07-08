# CDP Ingestion HTTP API

The normative HTTP contract for sending events to the CDP gateway. Any language
or platform can integrate against this directly; the official SDKs
([`sdk/`](../../sdk/)) are thin clients over it.

## Base URL & auth

- **Base URL:** your gateway, e.g. `https://ingest.yourco.com`.
- **Auth:** `Authorization: Bearer <API_KEY>`, where `<API_KEY>` is the full
  `prefix.secret` value minted in the console (shown once). Keys are scoped to a
  source within a tenant.
- **Content-Type:** `application/json` on every request.

Responses are JSON. `200` = accepted. Errors use Connect error framing:
`{ "code": "...", "message": "..." }` (e.g. `unauthenticated`,
`resource_exhausted` when rate-limited, `invalid_argument`).

## Endpoints

### Track — one behavioral event

`POST /cdp.ingest.v1.IngestService/Track`

```json
{
  "event": {
    "eventId": "b3f1c2a4-...",           // client-generated UUID (idempotency key)
    "name": "checkout_started",
    "anonymousId": "a1b2c3d4-...",
    "userId": "user-42",                  // optional until identified
    "properties": { "cartValue": 99.5 }, // optional, arbitrary JSON object
    "occurredAt": "2026-07-08T12:00:00Z"  // RFC 3339; server time if omitted
  }
}
```

Response: `{ "eventId": "...", "accepted": true }`. Re-sending the same
`eventId` is idempotent (deduplicated within the dedup window).

### Batch — many events in one request

`POST /cdp.ingest.v1.IngestService/Batch`

```json
{ "events": [ { "eventId": "...", "name": "...", "anonymousId": "...", "occurredAt": "..." } ] }
```

Response: `{ "accepted": N, "rejected": M, "errors": [ ... ] }`. Prefer Batch for
throughput; the SDKs batch automatically.

### Identify — link a user and set traits

`POST /cdp.ingest.v1.IngestService/Identify`

```json
{
  "anonymousId": "a1b2c3d4-...",
  "userId": "user-42",
  "traits": { "email": "u42@example.com", "plan": "pro" }
}
```

Links the anonymous id to the user id and merges `traits` into the user's
profile. Response: `{ "accepted": true }`.

## Semantics & limits

- **Idempotency:** set a stable `eventId` per event and safely retry on network
  failure — duplicates are dropped.
- **Rate limiting:** enforced per tenant (default 6,000 events/min, configurable).
  A `resource_exhausted` error means back off and retry.
- **Identity:** send `anonymousId` before login and both ids after
  `Identify`; the platform unifies them into one profile.
- **Properties/traits:** any JSON object; the schema registry auto-registers
  shapes and flags type drift — no pre-registration needed.

## curl example

```bash
curl -X POST https://ingest.yourco.com/cdp.ingest.v1.IngestService/Track \
  -H "Authorization: Bearer $CDP_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"event":{"eventId":"'"$(uuidgen)"'","name":"page_viewed",
       "anonymousId":"anon-1","occurredAt":"'"$(date -u +%FT%TZ)"'"}}'
```
