# CDP Android SDK (Kotlin)

Thin ingestion client implementing [sdk/SPEC.md](../SPEC.md) over the CDP HTTP
API. No third-party dependencies — platform `HttpURLConnection` + `org.json`.

> **Status:** written to spec; not yet compiled in this repo's CI (no Android
> toolchain here). Build with Gradle in an Android environment before release.

## Usage

```kotlin
val cdp = Cdp.init(
    context = applicationContext,
    writeKey = "cdp_prefix.secret",
    endpoint = "https://ingest.yourco.com",
)

cdp.track("checkout_started", mapOf("cartValue" to 99.5))
cdp.identify("user-42", mapOf("email" to "u42@example.com", "plan" to "pro"))
cdp.flush() // e.g. from Activity.onStop()
```

Call `cdp.flush()` in `onStop()`/`onPause()` so queued events survive
backgrounding. `cdp.reset()` clears the identified user on logout.
