package compat

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/gateway"
)

// WebEngageHandler accepts WebEngage's server-side REST API:
//
//	POST /v1/accounts/{licenseCode}/events   — behavioural events
//	POST /v1/accounts/{licenseCode}/users    — user attributes (an identify)
//
// so a tenant migrating off WebEngage can point their existing server
// integration at us. Auth is a Bearer API key (WebEngage's header shape); the
// license code in the path is accepted but not used for auth, because our key
// already scopes the tenant and source. Reserved WebEngage attributes
// (we_email, we_phone, …) have the `we_` prefix stripped so they land as plain
// traits (email, phone, …).
type WebEngageHandler struct {
	keys    gateway.KeyLookup
	ingest  Ingestor
	metrics *counters
}

// NewWebEngage builds the adapter over the gateway's key lookup and ingestion core.
func NewWebEngage(keys gateway.KeyLookup, ingest Ingestor) *WebEngageHandler {
	return &WebEngageHandler{keys: keys, ingest: ingest, metrics: newCounters("webengage")}
}

// weEvent is a WebEngage server event.
type weEvent struct {
	UserID      string         `json:"userId"`      //nolint:tagliatelle // WebEngage field
	AnonymousID string         `json:"anonymousId"` //nolint:tagliatelle // WebEngage field
	EventName   string         `json:"eventName"`   //nolint:tagliatelle // WebEngage field
	EventTime   string         `json:"eventTime"`   //nolint:tagliatelle // WebEngage field
	EventData   map[string]any `json:"eventData"`   //nolint:tagliatelle // WebEngage field
}

// weUser is a WebEngage user upsert → an identify.
type weUser struct {
	UserID      string         `json:"userId"`      //nolint:tagliatelle // WebEngage field
	AnonymousID string         `json:"anonymousId"` //nolint:tagliatelle // WebEngage field
	Attributes  map[string]any `json:"attributes"`  // reserved keys use a we_ prefix
}

// ServeHTTP routes /v1/accounts/{code}/{events|users}. Mount it at /v1/accounts/.
func (h *WebEngageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, weResp(false, "POST only"))
		return
	}
	tenant, source, ok := h.auth(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, weResp(false, "invalid api key"))
		return
	}

	kind := weResource(r.URL.Path) // "events" | "users" | ""
	if kind != "events" && kind != "users" {
		writeJSON(w, http.StatusNotFound, weResp(false, "unknown resource; expected /events or /users"))
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, weResp(false, "unreadable body"))
		return
	}

	var env event.Envelope
	switch kind {
	case "events":
		var e weEvent
		if decode(body, &e) != nil || e.EventName == "" {
			writeJSON(w, http.StatusBadRequest, weResp(false, "invalid event"))
			return
		}
		env = weEventEnvelope(e)
	case "users":
		var u weUser
		if decode(body, &u) != nil || (u.UserID == "" && u.AnonymousID == "") {
			writeJSON(w, http.StatusBadRequest, weResp(false, "invalid user"))
			return
		}
		env = weUserEnvelope(u)
	}

	accepted, limited, ingErr := h.ingest.Accept(r.Context(), tenant, source, []event.Envelope{env})
	switch {
	case limited:
		writeJSON(w, http.StatusTooManyRequests, weResp(false, "rate limit or plan quota exceeded"))
		return
	case ingErr != nil:
		slog.Error("webengage compat ingest failed", "tenant", tenant, "err", ingErr)
		writeJSON(w, http.StatusServiceUnavailable, weResp(false, "ingest unavailable"))
		return
	}
	h.metrics.accepted.Add(r.Context(), int64(accepted))
	writeJSON(w, http.StatusCreated, weResp(true, ""))
}

// weEventEnvelope maps a WebEngage server event to a track envelope. Shared by
// the REST adapter (ServeHTTP) and the historical importer so both translate a
// WebEngage event identically.
func weEventEnvelope(e weEvent) event.Envelope {
	return event.Envelope{
		Type:        event.TypeTrack,
		Name:        e.EventName,
		UserID:      e.UserID,
		AnonymousID: e.AnonymousID,
		Properties:  e.EventData,
		OccurredAt:  parseWebEngageTime(e.EventTime),
	}
}

// weUserEnvelope maps a WebEngage user upsert to an identify envelope, stripping
// reserved we_ attribute prefixes (we_email → email).
func weUserEnvelope(u weUser) event.Envelope {
	return event.Envelope{
		Type:        event.TypeIdentify,
		UserID:      u.UserID,
		AnonymousID: u.AnonymousID,
		Properties:  stripReservedPrefix(u.Attributes),
	}
}

// TranslateWebEngage maps one line of a WebEngage NDJSON export to an envelope,
// auto-detecting an event (has eventName) from a user upsert (has attributes).
// Used by the historical importer (cmd/importer); the REST adapter routes by URL
// instead. It reuses the exact same envelope construction as the adapter.
func TranslateWebEngage(line []byte) (event.Envelope, error) {
	var probe struct {
		EventName  string          `json:"eventName"`  //nolint:tagliatelle // WebEngage field
		Attributes json.RawMessage `json:"attributes"` // present on user upserts
	}
	if err := decode(line, &probe); err != nil {
		return event.Envelope{}, err
	}
	switch {
	case probe.EventName != "":
		var e weEvent
		if err := decode(line, &e); err != nil {
			return event.Envelope{}, err
		}
		return weEventEnvelope(e), nil
	case len(probe.Attributes) > 0:
		var u weUser
		if err := decode(line, &u); err != nil {
			return event.Envelope{}, err
		}
		if u.UserID == "" && u.AnonymousID == "" {
			return event.Envelope{}, errors.New("webengage user without user or anonymous id")
		}
		return weUserEnvelope(u), nil
	default:
		return event.Envelope{}, errors.New("webengage record: neither eventName nor attributes present")
	}
}

func (h *WebEngageHandler) auth(r *http.Request) (tenant, source uuid.UUID, ok bool) {
	raw, found := cutPrefixFold(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		return tenant, source, false
	}
	return authenticate(r.Context(), h.keys, strings.TrimSpace(raw))
}

// weResource returns the trailing resource of /v1/accounts/{code}/{resource}.
func weResource(path string) string {
	path = strings.TrimSuffix(path, "/")
	return path[strings.LastIndex(path, "/")+1:]
}

// stripReservedPrefix maps WebEngage's reserved system attributes (we_email,
// we_phone, we_first_name, …) to plain trait keys (email, phone, first_name).
// A later key without the prefix wins if both are somehow present.
func stripReservedPrefix(attrs map[string]any) map[string]any {
	if attrs == nil {
		return nil
	}
	out := make(map[string]any, len(attrs))
	for k, v := range attrs {
		if plain, ok := strings.CutPrefix(k, "we_"); ok {
			if _, exists := out[plain]; !exists {
				out[plain] = v
			}
			continue
		}
		out[k] = v
	}
	return out
}

// parseWebEngageTime accepts WebEngage's timestamps (RFC3339, and the
// "+0000"-offset variant its docs use). Zero when absent/unparseable; Accept
// then stamps the receive time.
func parseWebEngageTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func weResp(success bool, errMsg string) map[string]any {
	m := map[string]any{"success": success}
	// WebEngage wraps responses in {"response": {"status": "..."}}; keep it
	// simple but recognisable.
	if success {
		m["status"] = "queued"
	} else {
		m["status"] = "error"
		m["message"] = errMsg
	}
	return m
}
