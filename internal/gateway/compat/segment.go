package compat

import (
	"encoding/base64"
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

// maxBody caps a single compat request; a Segment batch is at most ~500KB.
const maxBody = 4 << 20 // 4 MiB

// SegmentHandler accepts the Segment tracking API — /v1/track, /v1/identify,
// /v1/page, /v1/screen, and /v1/batch — so instrumentation already speaking
// Segment (analytics.js, RudderStack, Jitsu, or a hand-rolled pipeline) can
// migrate by changing only its base URL. The write key travels as the HTTP
// Basic username (Segment's convention); a Bearer key is also accepted.
type SegmentHandler struct {
	keys    gateway.KeyLookup
	ingest  Ingestor
	metrics *counters
}

// NewSegment builds the adapter over the gateway's key lookup and ingestion core.
func NewSegment(keys gateway.KeyLookup, ingest Ingestor) *SegmentHandler {
	return &SegmentHandler{keys: keys, ingest: ingest, metrics: newCounters("segment")}
}

// segmentMsg is one Segment call. A single-type endpoint (e.g. /v1/track) omits
// `type`; the batch endpoint carries it per item.
type segmentMsg struct {
	Type        string         `json:"type"`
	Event       string         `json:"event"`       // track
	Name        string         `json:"name"`        // page/screen
	UserID      string         `json:"userId"`      //nolint:tagliatelle // Segment's field name
	AnonymousID string         `json:"anonymousId"` //nolint:tagliatelle // Segment's field name
	Properties  map[string]any `json:"properties"`  // track/page/screen
	Traits      map[string]any `json:"traits"`      // identify
	MessageID   string         `json:"messageId"`   //nolint:tagliatelle // idempotency key
	Timestamp   string         `json:"timestamp"`   // ISO8601
}

type segmentBatch struct {
	Batch []segmentMsg `json:"batch"`
}

// ServeHTTP routes the Segment endpoints. Mount it at /v1/.
func (h *SegmentHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"success": false, "error": "POST only"})
		return
	}
	tenant, source, ok := h.authFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "invalid write key"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "unreadable body"})
		return
	}

	// The endpoint path implies the type for single calls; /v1/batch carries a
	// list, each item with its own type.
	path := strings.TrimSuffix(r.URL.Path, "/")
	kind := path[strings.LastIndex(path, "/")+1:]

	var msgs []segmentMsg
	if kind == "batch" {
		var b segmentBatch
		if jsonErr := decode(body, &b); jsonErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
			return
		}
		msgs = b.Batch
	} else {
		var m segmentMsg
		if jsonErr := decode(body, &m); jsonErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
			return
		}
		if m.Type == "" {
			m.Type = kind // /v1/track -> "track"
		}
		msgs = []segmentMsg{m}
	}

	envs := make([]event.Envelope, 0, len(msgs))
	skipped := 0
	for _, m := range msgs {
		env, mapErr := toEnvelope(m)
		if mapErr != nil {
			skipped++ // unsupported type (group/alias) or empty track name
			continue
		}
		envs = append(envs, env)
	}

	if len(envs) == 0 {
		h.metrics.skipped.Add(r.Context(), int64(skipped))
		// Nothing to do, but a well-formed empty/ignored request is still a 200
		// so a migrating client's batch of only unsupported types doesn't error.
		writeJSON(w, http.StatusOK, map[string]any{"success": true})
		return
	}

	accepted, limited, ingErr := h.ingest.Accept(r.Context(), tenant, source, envs)
	switch {
	case limited:
		writeJSON(w, http.StatusTooManyRequests,
			map[string]any{"success": false, "error": "rate limit or plan quota exceeded"})
		return
	case ingErr != nil:
		slog.Error("segment compat ingest failed", "tenant", tenant, "err", ingErr)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "ingest unavailable"})
		return
	}
	h.metrics.accepted.Add(r.Context(), int64(accepted))
	h.metrics.skipped.Add(r.Context(), int64(skipped))
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

// authFromRequest extracts the write key: HTTP Basic username (Segment's
// convention), or an Authorization: Bearer key as a convenience.
func (h *SegmentHandler) authFromRequest(r *http.Request) (tenant, source uuid.UUID, ok bool) {
	raw, found := segmentKey(r.Header.Get("Authorization"))
	if !found {
		return tenant, source, false
	}
	return authenticate(r.Context(), h.keys, raw)
}

// segmentKey reads the raw API key from an Authorization header. Segment sends
// `Basic base64(writeKey:)`; we also accept `Bearer <key>`.
func segmentKey(header string) (string, bool) {
	if header == "" {
		return "", false
	}
	if v, ok := cutPrefixFold(header, "Basic "); ok {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
		if err != nil {
			return "", false
		}
		// "writeKey:" — the key is the username, password empty.
		user, _, _ := strings.Cut(string(decoded), ":")
		if user == "" {
			return "", false
		}
		return user, true
	}
	if v, ok := cutPrefixFold(header, "Bearer "); ok {
		v = strings.TrimSpace(v)
		return v, v != ""
	}
	return "", false
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}

// TranslateSegment maps one line of a Segment NDJSON export (or replay) to an
// envelope, reusing the exact translation the /v1 adapter applies. Used by the
// historical importer (cmd/importer). Each line is a Segment message object
// carrying its own `type`; unsupported types and nameless tracks return an error
// the caller skips.
func TranslateSegment(line []byte) (event.Envelope, error) {
	var m segmentMsg
	if err := decode(line, &m); err != nil {
		return event.Envelope{}, err
	}
	return toEnvelope(m)
}

// toEnvelope maps one Segment message to an event envelope. It returns an error
// for messages that don't translate to an ingestable event (unsupported types
// like group/alias, or a track with no event name), which the caller skips.
func toEnvelope(m segmentMsg) (event.Envelope, error) {
	env := event.Envelope{
		EventID:     m.MessageID, // Accept fills a UUID when empty
		UserID:      m.UserID,
		AnonymousID: m.AnonymousID,
	}
	if ts := parseSegmentTime(m.Timestamp); !ts.IsZero() {
		env.OccurredAt = ts
	}
	switch strings.ToLower(m.Type) {
	case "track":
		if m.Event == "" {
			return env, errors.New("track without event name")
		}
		env.Type = event.TypeTrack
		env.Name = m.Event
		env.Properties = m.Properties
	case "page", "screen":
		env.Type = event.TypeTrack
		env.Name = "page_viewed"
		if m.Type == "screen" {
			env.Name = "screen_viewed"
		}
		env.Properties = m.Properties
		if m.Name != "" {
			if env.Properties == nil {
				env.Properties = map[string]any{}
			}
			env.Properties["name"] = m.Name
		}
	case "identify":
		if m.UserID == "" && m.AnonymousID == "" {
			return env, errors.New("identify without user or anonymous id")
		}
		env.Type = event.TypeIdentify
		env.Properties = m.Traits
	default:
		return env, errors.New("unsupported segment type: " + m.Type)
	}
	return env, nil
}

// parseSegmentTime accepts the RFC3339 timestamps Segment emits, tolerating the
// millisecond and plain-Z variants. A missing/unparseable value returns zero,
// and Accept stamps the receive time.
func parseSegmentTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
