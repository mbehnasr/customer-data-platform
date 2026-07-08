# Load testing

Ingestion load test for the gateway, used to produce the **measured** capacity
numbers in [docs/customer/SOLUTION_DESIGN.md](../docs/customer/SOLUTION_DESIGN.md)
§13. Numbers are never invented — this is how they are obtained.

## Running (k6)

```bash
# Port-forward the gateway from the cluster:
kubectl port-forward svc/gateway 18080:8080 &

# Mint an API key for a source (via the console or CreateApiKey), then:
GATEWAY=http://localhost:18080 API_KEY=cdp_xxx.yyy \
  k6 run --vus 50 --duration 60s load/k6-ingest.js
```

The run reports `http_reqs` (throughput), `http_req_duration` p95/p99, and the
`events_accepted` counter. Thresholds fail the run on p95 > 250 ms or > 1 % errors,
so it can gate CI as well.

## Recording results

When you run it, record: date, cluster shape (nodes, gateway replicas + resource
limits), sustained events/sec, and p95/p99. Put the table in SOLUTION_DESIGN.md §13
with the run date and hardware, so the capacity claims stay honest and reproducible.
