import { Cdp, type CdpOptions } from "../client";
import { clearUserId, getUserId } from "../storage";

// A webengage-shaped facade backed by the CDP browser SDK. A customer migrating
// off WebEngage swaps one script tag; their existing webengage.track(...),
// webengage.user.login(...), webengage.user.setAttribute(...) call sites keep
// working. The facade translates each call to the native Cdp client, which posts
// to the gateway's Track/Identify/Batch endpoints — so this needs no server-side
// compat flag, only a valid API key. See docs/architecture/MIGRATION_COMPAT.md §4.

/** A plain attribute/property bag. */
type Attributes = Record<string, unknown>;

/** Config the facade needs to reach the gateway. */
export interface FacadeConfig {
  /** Our API key ("prefix.secret"). Required before any event is sent. */
  writeKey?: string;
  /** Ingestion gateway base URL. Defaults to where webengage.js was served from. */
  endpoint?: string;
  /** WebEngage license code — accepted for call-site compatibility, not used. */
  licenseCode?: string;
}

/** The subset of Cdp options a caller may tune through the facade. */
type Tunables = Pick<CdpOptions, "flushIntervalMs" | "batchSize" | "maxQueue">;

/** WebEngageFacade mirrors the shape of WebEngage's web SDK global. */
export interface WebEngageFacade {
  init(arg?: string | (FacadeConfig & Tunables)): void;
  track(eventName: string, eventData?: Attributes): void;
  screen(screenName: string, data?: Attributes): void;
  user: {
    login(userId: string): void;
    logout(): void;
    setAttribute(name: string | Attributes, value?: unknown): void;
  };
  onReady(cb: () => void): void;
  options(...args: unknown[]): void;
  /** Inert in the CDP — WebEngage's on-site/push rendering is not our job. */
  notification: Record<string, (...a: unknown[]) => void>;
  survey: Record<string, (...a: unknown[]) => void>;
  /** Escape hatch: the underlying CDP client once initialised (else null). */
  _cdp(): Cdp | null;
}

const RESERVED_PREFIX = "we_";

/**
 * stripReserved maps WebEngage reserved attributes (we_email, we_first_name, …)
 * to plain trait keys (email, first_name), mirroring the server adapter's
 * stripReservedPrefix (internal/gateway/compat/webengage.go) so a trait lands
 * the same whether it arrived via the shim or the REST endpoint.
 */
function stripReserved(attrs: Attributes): Attributes {
  const out: Attributes = {};
  for (const [k, v] of Object.entries(attrs)) {
    const plain = k.startsWith(RESERVED_PREFIX) ? k.slice(RESERVED_PREFIX.length) : k;
    if (!(plain in out)) out[plain] = v;
  }
  return out;
}

/**
 * noopNamespace answers any property access with a no-op function, so existing
 * webengage.notification.* / survey.* call sites don't throw. Those are
 * WebEngage's message *rendering* features; in the CDP they're replaced by
 * server-side campaigns and journeys, so the client-side calls are inert.
 */
function noopNamespace(): Record<string, (...a: unknown[]) => void> {
  const noop = (): void => {};
  return new Proxy({}, { get: () => noop }) as Record<string, (...a: unknown[]) => void>;
}

export interface CreateOptions {
  /** Endpoint used when config specifies none (the serving script's origin). */
  defaultEndpoint?: string;
  /** Pre-resolved config (script data-* attributes or a settings global). */
  settings?: FacadeConfig & Tunables;
}

/**
 * createFacade builds a WebEngage-shaped facade over the CDP client. It is
 * DOM-free (the <script> install lives in webengage.install.ts) so it can be
 * unit tested. The Cdp client is created lazily on the first call that needs it,
 * or on init(); calls made before a writeKey is known are buffered and replayed.
 */
export function createFacade(opts: CreateOptions = {}): WebEngageFacade {
  const config: FacadeConfig & Tunables = { ...opts.settings };
  let client: Cdp | null = null;
  const pending: Array<(c: Cdp) => void> = [];
  const readyCbs: Array<() => void> = [];
  // Traits set while the visitor is still anonymous, associated on login.
  let pendingTraits: Attributes = {};

  function ensureClient(): Cdp | null {
    if (client) return client;
    if (!config.writeKey) return null;
    const cdpOpts: CdpOptions = { writeKey: config.writeKey };
    const endpoint = config.endpoint ?? opts.defaultEndpoint;
    if (endpoint) cdpOpts.endpoint = endpoint;
    if (config.flushIntervalMs != null) cdpOpts.flushIntervalMs = config.flushIntervalMs;
    if (config.batchSize != null) cdpOpts.batchSize = config.batchSize;
    if (config.maxQueue != null) cdpOpts.maxQueue = config.maxQueue;
    client = new Cdp(cdpOpts);
    for (const fn of pending.splice(0)) fn(client);
    for (const cb of readyCbs.splice(0)) cb();
    return client;
  }

  /** Run fn now if the client exists, else buffer it until init supplies a key. */
  function run(fn: (c: Cdp) => void): void {
    const c = ensureClient();
    if (c) fn(c);
    else pending.push(fn);
  }

  return {
    init(arg) {
      if (typeof arg === "string") {
        // A "prefix.secret" API key vs a bare WebEngage license code.
        if (arg.includes(".")) config.writeKey = arg;
        else config.licenseCode = arg;
      } else if (arg && typeof arg === "object") {
        Object.assign(config, arg);
      }
      ensureClient();
    },
    track(eventName, eventData) {
      if (!eventName) return;
      run((c) => c.track(eventName, eventData));
    },
    screen(screenName, data) {
      run((c) => c.track("screen_viewed", { name: screenName, ...(data ?? {}) }));
    },
    user: {
      login(userId) {
        if (!userId) return;
        const traits = pendingTraits;
        pendingTraits = {};
        run((c) => void c.identify(userId, Object.keys(traits).length ? traits : undefined));
      },
      logout() {
        clearUserId();
        pendingTraits = {};
      },
      setAttribute(name, value) {
        const delta =
          typeof name === "object" && name !== null
            ? stripReserved(name)
            : stripReserved({ [String(name)]: value });
        const uid = getUserId();
        if (uid) run((c) => void c.identify(uid, delta));
        else Object.assign(pendingTraits, delta);
      },
    },
    onReady(cb) {
      if (client) cb();
      else readyCbs.push(cb);
    },
    options() {
      // WebEngage config toggles have no CDP equivalent; accepted, ignored.
    },
    notification: noopNamespace(),
    survey: noopNamespace(),
    _cdp() {
      return client;
    },
  };
}
