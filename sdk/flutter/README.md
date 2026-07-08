# CDP Flutter SDK (Dart)

Thin ingestion client implementing [sdk/SPEC.md](../SPEC.md) over the CDP HTTP
API. Works on iOS, Android, and web.

> **Status:** written to spec; not yet compiled in this repo's CI (no Dart/
> Flutter toolchain here). Run `flutter pub get` + `flutter analyze` before release.

## Usage

```dart
final cdp = await Cdp.init(
  writeKey: 'cdp_prefix.secret',
  endpoint: 'https://ingest.yourco.com',
);

cdp.track('checkout_started', {'cartValue': 99.5});
await cdp.identify('user-42', {'email': 'u42@example.com', 'plan': 'pro'});
await cdp.flush(); // e.g. on AppLifecycleState.paused
```

Call `flush()` when the app backgrounds so queued events aren't lost.
`reset()` clears the identified user on logout.
