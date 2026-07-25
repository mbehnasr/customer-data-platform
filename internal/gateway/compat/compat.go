// Package compat holds ingestion adapters that accept other vendors' event
// formats (Segment, WebEngage, …) and translate them to the platform's internal
// event envelope. Each adapter is an http.Handler that authenticates the
// vendor's credential against our API keys and then hands envelopes to the
// shared ingestion core (gateway.IngestHandler.Accept) — so identity
// resolution, profiles, segments, and everything downstream work identically no
// matter which front door an event arrived through.
//
// See docs/architecture/MIGRATION_COMPAT.md for the design and the per-vendor
// field mappings.
package compat

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/mbehnasr/customer-data-platform/internal/apikey"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/gateway"
)

// Ingestor is the shared ingestion core an adapter feeds. *gateway.IngestHandler
// satisfies it via Accept, which applies the tenant rate limit and plan quota,
// dedups, and produces. The interface keeps this package testable without a
// live producer.
type Ingestor interface {
	Accept(ctx context.Context, tenant, source uuid.UUID, envs []event.Envelope) (accepted int, limited bool, err error)
}

// authenticate resolves a raw API key (`prefix.secret`) to its tenant and
// source, mirroring the native gateway auth interceptor. Adapters extract the
// raw key from wherever their vendor puts it (Basic auth, a header, a path) and
// call this.
func authenticate(ctx context.Context, keys gateway.KeyLookup, raw string) (tenant, source uuid.UUID, ok bool) {
	prefix, secret, err := apikey.Parse(raw)
	if err != nil {
		return uuid.Nil, uuid.Nil, false
	}
	key, err := keys.GetAPIKeyByPrefix(ctx, prefix)
	if err != nil || !apikey.Verify(secret, key.SecretHash) {
		return uuid.Nil, uuid.Nil, false
	}
	return key.TenantID, key.SourceID, true
}

// writeJSON writes a small JSON body with the given status.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// decode unmarshals JSON, tolerating unknown fields (vendors add their own).
func decode(body []byte, v any) error {
	return json.Unmarshal(body, v)
}

// counters are per-adapter OTel metrics: events translated + accepted, and
// events skipped (unsupported types or invalid items). One set per vendor.
type counters struct {
	accepted metric.Int64Counter
	skipped  metric.Int64Counter
}

func newCounters(vendor string) *counters {
	m := otel.Meter("cdp/gateway/compat")
	acc, _ := m.Int64Counter("cdp.compat."+vendor+".accepted",
		metric.WithDescription("Compat events accepted from "+vendor))
	skip, _ := m.Int64Counter("cdp.compat."+vendor+".skipped",
		metric.WithDescription("Compat events skipped from "+vendor))
	return &counters{accepted: acc, skipped: skip}
}
