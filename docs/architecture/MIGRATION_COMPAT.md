# Migration compatibility — design & plan

**Goal:** make switching to this CDP a *configuration change* for the customer,
not a re-instrumentation project. A tenant already sending data to WebEngage,
Segment, or a Segment-compatible tool should be able to point that existing
instrumentation at us and have it land in the same pipeline as a native
integration.

This is the single highest-leverage growth feature: re-instrumentation is the
main reason teams stay on a CDP they've outgrown. Removing it removes the
switching cost.

The customer-facing side of this is written in the docs site
(`cdp-docs`, `content/docs/migrate/*`). This document is the **engineering
plan**: the architecture, the exact mappings, and a phased build order with a
concrete first milestone.

## 1. Why this is cheap for us specifically

Our internal event envelope (`internal/event/envelope.go`) already carries the
same primitives every major CDP tracking API uses:

```
Type (track|identify) · UserID · AnonymousID · Name · Properties · OccurredAt · EventID
```

Segment's model is *identical* in spirit (`type`, `userId`, `anonymousId`,
`event`, `properties`/`traits`, `timestamp`, `messageId`). WebEngage's is the
same idea with different field names. So compatibility is **field translation**,
not new pipeline work — and the gateway already produces to `events.raw`, which
means every adapter is just an alternate front door onto machinery that already
exists.

```
vendor request ─▶ [compat adapter: translate + auth] ─▶ event.Envelope ─▶ events.raw ─▶ (unchanged) processor …
```

Nothing downstream — identity resolution, profiles, computed traits, segments,
journeys — needs to know an event arrived via a compatibility endpoint.

## 2. Architecture

### 2.1 Adapters live at the gateway

Add a small `internal/gateway/compat/` package. Each vendor adapter is an
`http.Handler` (not a Connect RPC — these must match the vendor's exact path and
JSON shape) that:

1. **Authenticates** the vendor's credential against our API keys.
2. **Parses** the vendor payload.
3. **Translates** each item to an `event.Envelope`.
4. **Feeds the same path** `Track`/`Batch`/`Identify` already use — reusing the
   deduper, rate limiter, plan-quota meter, and producer. No parallel ingestion
   logic.

Mounted on the existing chi router in `cmd/gateway/main.go`, behind the same
CORS wrapper, alongside `/cdp.js` and the Connect service.

### 2.2 Auth mapping

The clean model: a tenant registers a **source** whose `kind` marks it as a
compatibility source (`segment`, `webengage`, …) and mints an API key for it,
exactly as today. The adapter extracts the vendor's credential from wherever
that vendor puts it and looks it up as one of our keys:

| Vendor | Credential location | Maps to |
|---|---|---|
| Segment | HTTP Basic, write key as username (`Authorization: Basic base64(key:)`) | our API key |
| WebEngage | `Authorization: Bearer <API key>` header, license code in path | our API key (license code → source lookup) |

Reuse `internal/gateway/auth.go`'s key lookup; only the *extraction* differs per
adapter. Because it resolves to a real API key, everything downstream is
tenant-scoped for free.

### 2.3 Translation is the whole job

Each adapter is ~100–200 lines: parse, rename fields, map to envelope, hand off.
The mappings are small and mechanical (§3). Property/trait objects pass through
as-is (`map[string]any`) — no schema work, because we're schemaless at the edge.

### 2.4 Config / gating

- Off by default; enabled per deployment via env
  (`COMPAT_SEGMENT_ENABLED`, `COMPAT_WEBENGAGE_ENABLED`) so it's opt-in.
- Could be a licensed feature later (like SSO/MCP) — the interceptor/gate
  pattern already exists in `internal/license`.

## 3. Field mappings (the normative tables)

### 3.1 Segment → envelope

| Segment | Envelope | Notes |
|---|---|---|
| `type: "track"` | `Type: track` | |
| `type: "identify"` | `Type: identify` | |
| `type: "page"`/`"screen"` | `Type: track`, `Name: "page_viewed"`/`"screen_viewed"` | page name → property |
| `event` | `Name` | track only |
| `userId` | `UserID` | |
| `anonymousId` | `AnonymousID` | |
| `properties` | `Properties` | track |
| `traits` | `Properties` (identify traits) | identify |
| `messageId` | `EventID` | idempotency key |
| `timestamp` | `OccurredAt` | RFC3339 |
| `/v1/batch` `{ batch: [...] }` | N envelopes | each item carries its own `type` |

Endpoints to accept: `POST /v1/track`, `/v1/identify`, `/v1/page`, `/v1/batch`.
Auth: HTTP Basic, write key as the username, empty password.

### 3.2 WebEngage → envelope

Events (`POST /v1/accounts/{licenseCode}/events`):

| WebEngage | Envelope |
|---|---|
| `eventName` | `Name` |
| `userId` | `UserID` |
| `anonymousId` | `AnonymousID` |
| `eventTime` | `OccurredAt` |
| `eventData` | `Properties` |

Users (`POST /v1/accounts/{licenseCode}/users`) → an identify:

| WebEngage | Envelope |
|---|---|
| `userId` | `UserID` |
| `attributes` | `Properties` (traits) |
| reserved `we_email`/`we_phone`/… | strip the `we_` prefix → `email`/`phone`/… |

## 4. Client-side (pixel / JS) compatibility

Two levers, in order of effort:

1. **Point the existing SDK at us.** `analytics.js` (Segment) lets you override
   the API host; with the Segment-compat endpoint live, the existing snippet
   ships unchanged. This is the cheapest path and needs no code from us.
2. **A drop-in shim** ✅ **DELIVERED** for WebEngage: a `webengage`-shaped facade
   backed by our web SDK, served from the gateway at `/webengage.js` like
   `/cdp.js`. A customer with thousands of `webengage.track(...)`,
   `webengage.user.login(...)`, and `webengage.user.setAttribute(...)` call
   sites swaps one script tag and keeps every call site. High-value for
   WebEngage specifically — its SDK API has no host-override escape hatch like
   analytics.js does. The facade translates each call to the native Cdp client
   (which posts to `Track`/`Identify`/`Batch`), so it needs **no** server-side
   compat flag — only a valid API key. `we_`-prefixed attributes are stripped to
   plain traits client-side, exactly as the REST adapter does server-side, so a
   trait lands identically whichever door it comes through. See Phase 3.

## 5. Historical backfill

Compatibility handles *live* traffic; correct segments need *history* too.

- **v1 (now):** document replaying vendor exports through our `Batch` API with
  `occurredAt` preserved and a stable `eventId` for idempotency — this is
  already written in the docs site (`migrate/historical-data`).
- **v2 (tooling):** ✅ **DELIVERED** as `cmd/importer` — reads a vendor NDJSON
  export, maps via the same §3 tables (the exported `compat.TranslateSegment` /
  `compat.TranslateWebEngage`), and streams to the ingestion API with pacing and
  a resume cursor. Track events batch to `Batch`; identifies go to `Identify`
  (the batch API carries only events). See Phase 4.

## 6. Verification (how we prove a migration worked)

The migration isn't done when events flow — it's done when the *numbers agree*.
A parity check, runnable per tenant:

- event counts per name over a window: old tool vs us
- profile count and spot-checked traits
- segment sizes for the customer's key segments
- one funnel over the backfilled window

This is the same shape as `scripts/restore-drill.sh`. **Delivered** as
`scripts/migration-parity.py`: it takes an expected manifest (events per name,
profile count, spot-check traits, segment sizes) and a tenant, queries the
platform, and exits non-zero on drift — verified to pass on a true dataset and
fail (with the drift %) on a tampered one. Run it before every cutover.

## 7. Phased plan

Ordered by ROI. Each phase is independently shippable and verifiable on k3d.

### Phase 1 — Segment-compatible ingestion ✅ DELIVERED

Highest leverage: the Segment `/v1` API is a de-facto standard spoken by
Segment, RudderStack, Jitsu, and countless in-house pipelines, and it maps
almost 1:1 to us. Smallest code, widest reach.

- `internal/gateway/compat/segment.go`: `/v1/track`, `/v1/identify`, `/v1/page`,
  `/v1/batch`; Basic-auth key extraction; §3.1 translation; reuse producer +
  deduper + limiter + meter.
- Wire into `cmd/gateway/main.go` behind `COMPAT_SEGMENT_ENABLED`.
- Unit tests on the translation (table-driven, both directions of edge cases:
  missing `messageId`, `page` without name, batch with mixed types).
- e2e on k3d: send a real Segment-shaped `/v1/batch`, assert the events appear
  in the catalog and a profile is created — the same proof used for native
  ingestion.
- Parity script (§6) as the acceptance test.

**Definition of done:** a stock `analytics.js` snippet with its host pointed at
our gateway produces profiles and events indistinguishable from the native SDK.

**Status:** shipped in `internal/gateway/compat/segment.go`, behind
`COMPAT_SEGMENT_ENABLED`, feeding the shared `IngestHandler.Accept` core. The
translation is table-tested; verified end to end on k3d — a real Segment
`/v1/batch` with Basic auth produced a profile (identify traits merged), the
event catalog (`Order Completed` kept, `page` → `page_viewed`), and correct
skipping of unsupported types, with a bad key rejected 401 and resends
idempotent.

### Phase 2 — WebEngage-compatible REST ingestion ✅ DELIVERED

- `internal/gateway/compat/webengage.go`: `/v1/accounts/{code}/events` and
  `/v1/accounts/{code}/users`, Bearer-key auth (license code accepted in the
  path, not used for auth — the key already scopes tenant+source), §3.2
  translation with `we_`-prefix stripping. Behind `COMPAT_WEBENGAGE_ENABLED`,
  mounted at the more specific `/v1/accounts/` so it wins over Segment's `/v1/`.
- Table-tested; verified end to end on k3d — a user upsert became an identify
  with `we_email`/`we_first_name` stripped to `email`/`first_name`, events
  became track events, bad key rejected 401, and the parity script passed.

### Phase 3 — client shim(s) ✅ DELIVERED

- The `webengage`-facade JS module (§4.2), shipped from the gateway at
  `/webengage.js` like `/cdp.js`. Segment users are already covered by Phase 1 +
  host override, so this targets WebEngage, whose SDK has no host override.
- `sdk/js/src/compat/webengage.ts` (`createFacade`, DOM-free + unit tested) +
  `webengage.install.ts` (the `<script>` install that reads `data-write-key` and
  defaults the endpoint to the serving origin). Built to
  `dist/webengage.global.js`, committed into `internal/gateway/sdkasset` and
  served by the gateway router. Reuses the existing `Cdp` client — no new
  transport.
- Mapping: `webengage.track(name, data)` → track; `webengage.screen(name, data)`
  → `screen_viewed` (name as a property); `webengage.user.login(id)` → identify;
  `webengage.user.setAttribute(...)` → identify traits, with `we_` prefixes
  stripped (mirrors §3.2) and anonymous attributes buffered until login;
  `webengage.user.logout()` clears the user id; `notification`/`survey`
  namespaces are inert no-ops (those are WebEngage's rendering features, replaced
  by our campaigns/journeys). `options`/`onReady`/`init('LICENSE')` all accepted.
- Verified: 6 table-driven unit tests (buffer-and-replay, login/identify,
  `we_`-strip, logout, `screen`, inert namespaces) plus a live k3d e2e that runs
  the **served** bundle in V8 with real network — a migrating app's
  `setAttribute`/`login`/`track`/`screen` calls produced `screen_viewed` +
  `Shim Order Placed` in the catalog and a profile carrying `email`/`first_name`
  stripped from `we_email`/`we_first_name`.

### Phase 4 — importer tooling ✅ DELIVERED

- `cmd/importer` + `internal/importer` for historical backfill (§5 v2). Reads a
  vendor NDJSON export and reuses the compat translation *literally* — the
  adapters and the importer now share one envelope-construction path
  (`compat.TranslateSegment`, `compat.TranslateWebEngage`, and the extracted
  `weEventEnvelope`/`weUserEnvelope` the REST adapter also calls).
- Routes by envelope type: track events batch to `Batch`; identifies go to
  `Identify` (the batch API carries only events). An identify without a user id
  is skipped (the RPC is user-id keyed).
- **Pacing** (`-rate` events/sec) keeps a large backfill under the tenant rate
  limit; transient `ResourceExhausted`/`Unavailable` is retried with backoff.
  **Resume**: a checkpoint file records committed progress so an interrupted or
  re-run import skips what's done rather than re-sending — reinforced by
  per-event idempotency (a Segment `messageId`/preserved event id dedups tracks
  at the gateway). **`-dry-run`** translates and counts without sending (and
  writes no checkpoint).
- Verified: unit tests (batching, identify routing + track-flush-first, resume,
  checkpoint mismatch, dry-run, skip counts) plus a live k3d e2e — a Segment and
  a WebEngage NDJSON export backfilled into a real tenant produced the expected
  event catalog and profiles (with `we_` attributes stripped), **`occurred_at`
  preserved as the historical 2024 dates in ClickHouse** (so funnels/retention
  over the backfilled window are correct), and a re-run resumed and sent nothing.

### Phase 5 — the long tail ⬜ BACKLOG (demand-driven)

- mParticle, Amplitude, and Google Analytics 4 Measurement Protocol as
  additional adapters, each a new file against the same seam (an `http.Handler`
  translating to `event.Envelope`, plus a `compat.Translate*` for the importer).
- **Deferred by design:** Phases 1–4 already cover the Segment `/v1` de-facto
  standard (Segment, RudderStack, Jitsu, in-house pipelines) and WebEngage end
  to end. The remaining vendors are additive, not blocking, so build each one
  only when a real customer needs it rather than for completeness.

## 8. Risks & non-goals

- **Not** re-implementing vendor *management* APIs (their segment/campaign
  CRUD). We accept their *ingestion*; orchestration is rebuilt in our console
  during migration (the concepts line up, and it's a one-time step).
- **Semantic drift:** vendors occasionally attach behaviour to reserved event
  names. We translate faithfully and document any reserved-name handling per
  adapter rather than guessing.
- **Quota:** backfills are large and count toward plan quota (fail-open, so
  never dropped) — surface this in the migration guide and offer a temporary
  lift.
- **Auth-shape edge cases** (Basic vs Bearer, license code in path) are the
  fiddly part; they're isolated to each adapter's extraction function and
  covered by tests.

## 9. First commit to make

Start Phase 1: `internal/gateway/compat/segment.go` + its translation tests, a
`COMPAT_SEGMENT_ENABLED` flag in `cmd/gateway`, and the k3d e2e proof. That one
adapter already covers the largest slice of the market and validates the whole
pattern for every adapter after it.
