import { anonymousId, getUserId, setUserId } from "./storage";

export interface CdpOptions {
  /** API key minted in the console (the full "prefix.secret" value). */
  writeKey: string;
  /** Ingestion gateway base URL. Defaults to the current origin. */
  endpoint?: string;
  /** How often to flush queued events, in ms (default 5000). */
  flushIntervalMs?: number;
  /** Flush immediately once this many events are queued (default 20). */
  batchSize?: number;
  /** Cap on buffered events; oldest are dropped past this (default 1000). */
  maxQueue?: number;
}

interface QueuedEvent {
  eventId: string;
  name: string;
  anonymousId: string;
  userId?: string;
  properties?: Record<string, unknown>;
  occurredAt: string;
}

/** Cdp is the ingestion client: it queues events and flushes them in batches. */
export class Cdp {
  private readonly writeKey: string;
  private readonly endpoint: string;
  private readonly flushIntervalMs: number;
  private readonly batchSize: number;
  private readonly maxQueue: number;
  private queue: QueuedEvent[] = [];
  private timer: ReturnType<typeof setInterval> | null = null;
  private flushing = false;

  constructor(opts: CdpOptions) {
    if (!opts.writeKey) {
      throw new Error("cdp: writeKey is required");
    }
    this.writeKey = opts.writeKey;
    this.endpoint = (opts.endpoint ?? globalThis.location?.origin ?? "").replace(/\/+$/, "");
    this.flushIntervalMs = opts.flushIntervalMs ?? 5000;
    this.batchSize = opts.batchSize ?? 20;
    this.maxQueue = opts.maxQueue ?? 1000;
    this.start();
  }

  /** Record a behavioral event. */
  track(name: string, properties?: Record<string, unknown>): void {
    if (!name) return;
    const userId = getUserId() ?? undefined;
    this.enqueue({
      eventId: globalThis.crypto.randomUUID(),
      name,
      anonymousId: anonymousId(),
      userId,
      properties,
      occurredAt: new Date().toISOString(),
    });
  }

  /** Associate the current visitor with a known user id. Sent immediately. */
  async identify(userId: string, traits?: Record<string, unknown>): Promise<void> {
    if (!userId) return;
    setUserId(userId);
    await this.post("Identify", { anonymousId: anonymousId(), userId, traits });
  }

  /** Send all queued events now. Pass keepalive on page unload. */
  async flush(opts: { keepalive?: boolean } = {}): Promise<void> {
    if (this.flushing || this.queue.length === 0) return;
    this.flushing = true;
    const batch = this.queue;
    this.queue = [];
    try {
      await this.post("Batch", { events: batch }, opts.keepalive);
    } catch (err) {
      // Re-queue at the front so events are retried on the next flush.
      this.queue = batch.concat(this.queue);
      if (this.queue.length > this.maxQueue) {
        this.queue = this.queue.slice(-this.maxQueue);
      }
      throw err;
    } finally {
      this.flushing = false;
    }
  }

  /** Stop the flush timer (mainly for tests). */
  stop(): void {
    if (this.timer) {
      clearInterval(this.timer);
      this.timer = null;
    }
  }

  private enqueue(e: QueuedEvent): void {
    this.queue.push(e);
    if (this.queue.length > this.maxQueue) {
      this.queue = this.queue.slice(-this.maxQueue);
    }
    if (this.queue.length >= this.batchSize) {
      void this.flush().catch(() => {});
    }
  }

  private async post(method: string, body: unknown, keepalive = false): Promise<void> {
    const res = await globalThis.fetch(`${this.endpoint}/cdp.ingest.v1.IngestService/${method}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Connect-Protocol-Version": "1",
        Authorization: `Bearer ${this.writeKey}`,
      },
      body: JSON.stringify(body),
      keepalive,
    });
    if (!res.ok) {
      throw new Error(`cdp: ${method} failed with ${res.status}`);
    }
  }

  private start(): void {
    if (typeof setInterval === "function") {
      this.timer = setInterval(() => {
        void this.flush().catch(() => {});
      }, this.flushIntervalMs);
    }
    // Flush with keepalive when the page is hidden/unloaded so buffered events survive.
    if (typeof globalThis.addEventListener === "function") {
      const onHide = () => void this.flush({ keepalive: true }).catch(() => {});
      globalThis.addEventListener("pagehide", onHide);
      globalThis.addEventListener("visibilitychange", () => {
        if (globalThis.document?.visibilityState === "hidden") onHide();
      });
    }
  }
}
