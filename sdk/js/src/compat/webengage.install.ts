import { createFacade, type FacadeConfig } from "./webengage";

// Browser entry: installs a webengage-shaped global backed by the CDP SDK.
// Built to dist/webengage.global.js and served by the gateway at /webengage.js.

type Settings = FacadeConfig & {
  flushIntervalMs?: number;
  batchSize?: number;
  maxQueue?: number;
};

/**
 * boot reads config from the <script> tag that loaded this file:
 *
 *   <script src="https://ingest.example.com/webengage.js"
 *           data-write-key="cdp_abc.secret"></script>
 *
 * The endpoint defaults to the script's own origin (the gateway that served it),
 * so a customer usually needs only data-write-key. A pre-existing
 * window.webengageSettings object is merged underneath (lower precedence), and
 * the customer's existing webengage.init('LICENSE_CODE') call keeps working
 * (the license code is accepted and ignored — the API key does the auth).
 */
function boot(): void {
  const w = window as unknown as {
    webengage?: unknown;
    webengageSettings?: Settings;
  };
  const script =
    (document.currentScript as HTMLScriptElement | null) ??
    (document.querySelector('script[src*="webengage.js"]') as HTMLScriptElement | null);

  const settings: Settings = { ...(w.webengageSettings ?? {}) };
  let defaultEndpoint: string | undefined;
  if (script) {
    if (script.dataset.writeKey) settings.writeKey = script.dataset.writeKey;
    if (script.dataset.endpoint) settings.endpoint = script.dataset.endpoint;
    try {
      defaultEndpoint = new URL(script.src, window.location.href).origin;
    } catch {
      defaultEndpoint = undefined;
    }
  }

  const facade = createFacade({ defaultEndpoint, settings });
  w.webengage = facade;
  // Auto-initialise when a key is already present (from data-* or settings) so
  // existing call sites work without touching any application code.
  facade.init();
}

boot();
