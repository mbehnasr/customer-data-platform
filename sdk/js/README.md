# @cdp/sdk — CDP browser SDK

A lightweight (~a few KB) tracker that sends events to the CDP ingestion gateway. No
external CDP dependency — it talks directly to your gateway's `Track`/`Identify`/`Batch`
Connect endpoints using the API keys minted in the console.

## Script tag

```html
<script src="https://your-cdn/cdp.global.js"></script>
<script>
  const cdp = CDP.init({
    writeKey: "cdp_abc123.secret",
    endpoint: "https://ingest.yourcdp.com",
  });
  cdp.track("product_viewed", { sku: "ABC-123", price: 42 });
  cdp.identify("user-42", { plan: "pro" });
</script>
```

## ESM / bundlers

```ts
import { init } from "@cdp/sdk";

const cdp = init({ writeKey: import.meta.env.CDP_WRITE_KEY });
cdp.track("signed_up");
```

## API

| Method | Purpose |
|--------|---------|
| `init(opts)` | Create and start the client. Returns a `Cdp`. |
| `cdp.track(name, properties?)` | Queue a behavioral event. |
| `cdp.identify(userId, traits?)` | Link the anonymous visitor to a user id (sent immediately). |
| `cdp.flush()` | Force-send queued events. |

**Options:** `writeKey` (required), `endpoint` (default: current origin),
`flushIntervalMs` (5000), `batchSize` (20), `maxQueue` (1000).

## Behavior

- Persists an anonymous id in `localStorage`; `identify()` links it to a user id, which
  then rides along on subsequent events.
- Batches events and flushes on size, on an interval, and on page hide (`keepalive`) so
  buffered events survive navigation.
- Failed flushes re-queue events and retry on the next tick.

## Develop

```bash
task sdk:install   # or: pnpm --dir sdk/js install
task sdk:test      # build + unit tests
task sdk:build     # dist/cdp.esm.js, dist/cdp.global.js, *.d.ts
```

Try it live: build, then serve this folder and open `example/index.html`, paste a write
key from the console, and click the buttons — events flow to the gateway and appear in
the console's event schema catalog.
