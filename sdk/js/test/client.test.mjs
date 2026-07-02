import { test } from "node:test";
import assert from "node:assert/strict";

import { init } from "../dist/cdp.esm.js";

function setup() {
  const calls = [];
  const map = new Map();
  globalThis.localStorage = {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
  };
  globalThis.location = { origin: "http://localhost:8080" };
  globalThis.fetch = async (url, opts) => {
    calls.push({ url, opts });
    return { ok: true, status: 200 };
  };
  return { calls };
}

test("track batches and flushes to the Batch endpoint with auth", async () => {
  const { calls } = setup();
  const cdp = init({ writeKey: "cdp_abc.secret", flushIntervalMs: 1_000_000, batchSize: 2 });
  cdp.track("product_viewed", { sku: "A" });
  cdp.track("add_to_cart", { sku: "A" }); // reaching batchSize triggers a flush
  await new Promise((r) => setTimeout(r, 50));

  const batch = calls.find((c) => c.url.endsWith("/cdp.ingest.v1.IngestService/Batch"));
  assert.ok(batch, "expected a POST to /Batch");
  assert.equal(batch.opts.headers.Authorization, "Bearer cdp_abc.secret");
  const body = JSON.parse(batch.opts.body);
  assert.equal(body.events.length, 2);
  assert.equal(body.events[0].name, "product_viewed");
  assert.ok(body.events[0].eventId, "event should carry a client-generated id");
  assert.ok(body.events[0].anonymousId, "event should carry an anonymous id");
  cdp.stop();
});

test("identify posts to Identify and persists the user id onto later events", async () => {
  const { calls } = setup();
  const cdp = init({ writeKey: "k.s", flushIntervalMs: 1_000_000 });
  await cdp.identify("user-1", { plan: "pro" });

  const idCall = calls.find((c) => c.url.endsWith("/cdp.ingest.v1.IngestService/Identify"));
  assert.ok(idCall);
  assert.equal(JSON.parse(idCall.opts.body).userId, "user-1");
  assert.equal(globalThis.localStorage.getItem("cdp_user_id"), "user-1");

  cdp.track("checkout_started");
  await cdp.flush();
  const batch = calls.find((c) => c.url.endsWith("/cdp.ingest.v1.IngestService/Batch"));
  assert.equal(JSON.parse(batch.opts.body).events[0].userId, "user-1");
  cdp.stop();
});

test("a failed flush re-queues events for the next attempt", async () => {
  const map = new Map();
  globalThis.localStorage = {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
  };
  globalThis.location = { origin: "http://x" };
  let shouldFail = true;
  const urls = [];
  globalThis.fetch = async (url) => {
    urls.push(url);
    if (shouldFail) throw new Error("network down");
    return { ok: true, status: 200 };
  };

  const cdp = init({ writeKey: "k.s", flushIntervalMs: 1_000_000 });
  cdp.track("e1");
  await assert.rejects(() => cdp.flush());
  shouldFail = false;
  await cdp.flush(); // the re-queued event is retried

  const batchCalls = urls.filter((u) => u.endsWith("/Batch"));
  assert.equal(batchCalls.length, 2);
  cdp.stop();
});
