// k6 ingestion load test for the CDP gateway.
//
//   Usage:
//     GATEWAY=http://localhost:18080 API_KEY=cdp_xxx.yyy \
//       k6 run --vus 50 --duration 60s load/k6-ingest.js
//
// Ramps virtual users against the Track endpoint and reports throughput and
// latency. Thresholds fail the run if p95 latency or the error rate regress,
// so this doubles as a CI performance gate.

import http from "k6/http";
import { check } from "k6";
import { Counter } from "k6/metrics";

const GATEWAY = __ENV.GATEWAY || "http://localhost:18080";
const API_KEY = __ENV.API_KEY;

const accepted = new Counter("events_accepted");

export const options = {
  scenarios: {
    ingest: {
      executor: "ramping-vus",
      startVUs: 0,
      stages: [
        { duration: "15s", target: 50 },
        { duration: "60s", target: 50 },
        { duration: "5s", target: 0 },
      ],
      gracefulRampDown: "5s",
    },
  },
  thresholds: {
    http_req_duration: ["p(95)<250"], // gateway is a thin produce-to-Kafka hop
    http_req_failed: ["rate<0.01"],
  },
};

const EVENTS = ["page_viewed", "product_viewed", "add_to_cart", "checkout_started", "purchase"];

export default function () {
  const body = JSON.stringify({
    event: {
      name: EVENTS[Math.floor(Math.random() * EVENTS.length)],
      user_id: `user-${Math.floor(Math.random() * 100000)}`,
      properties: { value: Math.floor(Math.random() * 500), source: "k6" },
    },
  });
  const res = http.post(`${GATEWAY}/cdp.ingest.v1.IngestService/Track`, body, {
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${API_KEY}` },
  });
  const ok = check(res, { "status 200": (r) => r.status === 200 });
  if (ok) accepted.add(1);
}
