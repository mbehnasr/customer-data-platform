# CDP iOS SDK (Swift)

Thin ingestion client implementing [sdk/SPEC.md](../SPEC.md) over the CDP HTTP
API. No dependencies — `URLSession` + `Foundation`.

> **Status:** written to spec; not yet compiled in this repo's CI (no Xcode/SPM
> here). Build with SPM before release.

## Usage

```swift
let cdp = Cdp(writeKey: "cdp_prefix.secret", endpoint: "https://ingest.yourco.com")

cdp.track("checkout_started", properties: ["cartValue": 99.5])
cdp.identify("user-42", traits: ["email": "u42@example.com", "plan": "pro"])
cdp.flush() // e.g. on scenePhase .background
```

Call `flush()` when the app backgrounds so queued events aren't lost.
`reset()` clears the identified user on logout.
