# Demo apps — manually test the SDKs against a running CDP

Everything here assumes the platform is up (see [../docs/SETUP.md](../docs/SETUP.md))
with the gateway reachable at `http://localhost:8080` and the console at
`http://localhost:3000`.

## Web SDK — Ghost blog (`demo/ghost/`)

[Ghost](https://ghost.org) is a popular open-source publishing platform. One
container, no fork: the CDP snippet goes into Ghost's *code injection* header,
so every page of a real application emits events — exactly how a customer
would integrate.

```bash
# 1. In the console: Sources & keys → create a source → copy the API key.
# 2. Boot Ghost + inject the snippet:
WRITE_KEY=cdp_xxx.yyy demo/ghost/setup.sh
# 3. Browse http://localhost:2368 and watch the console's Live tab.
```

What the injected snippet does (see `demo/ghost/setup.sh`):

| Action in Ghost | Event in the CDP |
|---|---|
| Open any page | `page_viewed` (path, title) |
| Click any link | `link_clicked` (href, text) |
| Subscribe / sign in as a member | `identify` with the member's email + name |

Manual test tour:

1. **Live tab** — browse a few pages; events stream in within a second.
2. **Event catalog** — `page_viewed` / `link_clicked` auto-register with their
   property schemas.
3. **Profiles** — subscribe to the blog (Ghost's *Portal* button); the member's
   `email` lands as a profile trait via `identify`.
4. **Segments → Campaigns/Journeys** — build a segment on `email exists` or a
   `link_clicked` behavioral rule; with a mailhog SMTP provider configured
   (Settings tab), a campaign or journey delivers real email you can open in
   mailhog.

The Ghost admin lives at `http://localhost:2368/ghost`
(`demo@cdp.local` / `Terracotta-Demo-42` by default). Add a few posts to have
more pages to browse. `docker compose -f demo/ghost/docker-compose.yml down -v`
resets everything.

## Mobile SDKs — manual testing (`sdk/kotlin`, `sdk/swift`, `sdk/flutter`)

The mobile SDKs are thin HTTP clients over the same ingestion API
([sdk/SPEC.md](../sdk/SPEC.md), [docs/customer/API.md](../docs/customer/API.md)).
They are written to spec but not compiled in this repo (no mobile toolchains
here) — manual testing happens in your normal mobile dev environment:

1. Get a write key from the console (Sources & keys; use a separate `mobile`
   source so the catalog attributes events correctly).
2. Point the SDK at the gateway. From a device/emulator, `localhost` is the
   device itself — use your machine's LAN IP (or `10.0.2.2` on the Android
   emulator):

   ```kotlin
   // Android (sdk/kotlin)
   val cdp = Cdp.init(context, writeKey = "cdp_xxx.yyy", endpoint = "http://10.0.2.2:8080")
   cdp.track("app_opened")
   cdp.identify("user-42", mapOf("email" to "u42@example.com"))
   ```

   ```dart
   // Flutter (sdk/flutter)
   final cdp = await Cdp.init(writeKey: 'cdp_xxx.yyy', endpoint: 'http://10.0.2.2:8080');
   cdp.track('app_opened');
   ```

3. Watch the console's **Live** tab; then check the event catalog and the
   device user's profile, exactly as in the web tour above.
4. Test the spec behaviors: background the app (`flush()` on pause — events
   must not be lost), relaunch (same anonymous id), `identify` then relaunch
   (user id persisted), airplane mode (queued events retry on reconnect).

Each SDK's README documents its full API; the shared behavioral contract is
[sdk/SPEC.md](../sdk/SPEC.md).
