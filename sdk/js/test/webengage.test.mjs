import { test } from "node:test";
import assert from "node:assert/strict";

import { createFacade } from "../dist/webengage.esm.js";

function setup() {
  const calls = [];
  const map = new Map();
  globalThis.localStorage = {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
  };
  globalThis.location = { origin: "http://page" };
  globalThis.fetch = async (url, opts) => {
    calls.push({ url, opts });
    return { ok: true, status: 200 };
  };
  return { calls };
}

const tick = () => new Promise((r) => setTimeout(r, 20));
const findLast = (calls, suffix) => calls.filter((c) => c.url.endsWith(suffix)).at(-1);

test("track before init is buffered and replayed once a key is supplied", async () => {
  const { calls } = setup();
  const we = createFacade({ defaultEndpoint: "http://gw" });
  we.track("Product Viewed", { sku: "A" }); // no key yet → buffered
  assert.equal(we._cdp(), null, "no client before a write key exists");

  we.init("cdp_abc.secret"); // supplies the key → client built, buffered call replayed
  const c = we._cdp();
  assert.ok(c, "client exists after init");
  await c.flush();

  const batch = findLast(calls, "/cdp.ingest.v1.IngestService/Batch");
  assert.ok(batch, "expected a POST to /Batch");
  assert.ok(batch.url.startsWith("http://gw/"), "endpoint from defaultEndpoint");
  assert.equal(batch.opts.headers.Authorization, "Bearer cdp_abc.secret");
  assert.equal(JSON.parse(batch.opts.body).events[0].name, "Product Viewed");
  c.stop();
});

test("login sends an identify and later events carry the user id", async () => {
  const { calls } = setup();
  const we = createFacade({ settings: { writeKey: "k.s", endpoint: "http://gw", flushIntervalMs: 1e9 } });

  // Attributes set while anonymous, with we_ reserved prefixes.
  we.user.setAttribute("we_email", "a@b.co");
  we.user.setAttribute({ we_first_name: "Ava", plan: "pro" });
  we.user.login("user-1"); // associates the buffered traits
  await tick();

  const idCall = findLast(calls, "/cdp.ingest.v1.IngestService/Identify");
  assert.ok(idCall, "expected an Identify");
  const b = JSON.parse(idCall.opts.body);
  assert.equal(b.userId, "user-1");
  assert.equal(b.traits.email, "a@b.co", "we_email stripped to email");
  assert.equal(b.traits.first_name, "Ava", "we_first_name stripped to first_name");
  assert.equal(b.traits.plan, "pro");
  assert.equal(globalThis.localStorage.getItem("cdp_user_id"), "user-1");

  we.track("checkout_started");
  await we._cdp().flush();
  const batch = findLast(calls, "/cdp.ingest.v1.IngestService/Batch");
  assert.equal(JSON.parse(batch.opts.body).events[0].userId, "user-1");
  we._cdp().stop();
});

test("setAttribute after login upserts traits immediately", async () => {
  const { calls } = setup();
  const we = createFacade({ settings: { writeKey: "k.s", endpoint: "http://gw", flushIntervalMs: 1e9 } });
  we.user.login("user-2");
  await tick();
  we.user.setAttribute("we_phone", "+100");
  await tick();

  const idCall = findLast(calls, "/cdp.ingest.v1.IngestService/Identify");
  const b = JSON.parse(idCall.opts.body);
  assert.equal(b.userId, "user-2");
  assert.equal(b.traits.phone, "+100", "we_phone stripped to phone, sent right away");
  we._cdp().stop();
});

test("logout makes subsequent events anonymous again", async () => {
  const { calls } = setup();
  const we = createFacade({ settings: { writeKey: "k.s", endpoint: "http://gw", flushIntervalMs: 1e9 } });
  we.user.login("user-9");
  await tick();
  we.user.logout();
  assert.equal(globalThis.localStorage.getItem("cdp_user_id"), null);

  we.track("browsed");
  await we._cdp().flush();
  const batch = findLast(calls, "/cdp.ingest.v1.IngestService/Batch");
  assert.equal(JSON.parse(batch.opts.body).events[0].userId, undefined);
  we._cdp().stop();
});

test("screen maps to a screen_viewed track with the name as a property", async () => {
  const { calls } = setup();
  const we = createFacade({ settings: { writeKey: "k.s", endpoint: "http://gw", flushIntervalMs: 1e9 } });
  we.screen("Home", { section: "hero" });
  await we._cdp().flush();
  const batch = findLast(calls, "/cdp.ingest.v1.IngestService/Batch");
  const ev = JSON.parse(batch.opts.body).events[0];
  assert.equal(ev.name, "screen_viewed");
  assert.equal(ev.properties.name, "Home");
  assert.equal(ev.properties.section, "hero");
  we._cdp().stop();
});

test("notification/survey/options calls are inert, not errors", () => {
  setup();
  const we = createFacade({ settings: { writeKey: "k.s" } });
  assert.doesNotThrow(() => {
    we.notification.render({ id: 1 });
    we.survey.showSurvey("x");
    we.options("webengage.web.disableTrackEvents", false);
  });
  we._cdp()?.stop();
});
