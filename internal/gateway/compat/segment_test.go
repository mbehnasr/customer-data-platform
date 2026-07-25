package compat

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

func TestToEnvelope(t *testing.T) {
	cases := map[string]struct {
		in       segmentMsg
		wantErr  bool
		wantType event.Type
		wantName string
		checkEnv func(t *testing.T, e event.Envelope)
	}{
		"track": {
			in:       segmentMsg{Type: "track", Event: "Order Completed", UserID: "u1", MessageID: "m1", Properties: map[string]any{"revenue": 49.0}},
			wantType: event.TypeTrack, wantName: "Order Completed",
			checkEnv: func(t *testing.T, e event.Envelope) {
				if e.EventID != "m1" {
					t.Errorf("messageId should map to EventID, got %q", e.EventID)
				}
				if e.UserID != "u1" || e.Properties["revenue"] != 49.0 {
					t.Errorf("fields not carried: %+v", e)
				}
			},
		},
		"track without name is skipped": {
			in: segmentMsg{Type: "track", UserID: "u1"}, wantErr: true,
		},
		"identify maps traits to properties": {
			in:       segmentMsg{Type: "identify", UserID: "u1", Traits: map[string]any{"email": "a@b.co"}},
			wantType: event.TypeIdentify,
			checkEnv: func(t *testing.T, e event.Envelope) {
				if e.Properties["email"] != "a@b.co" {
					t.Errorf("traits should become properties: %+v", e.Properties)
				}
			},
		},
		"identify without any id is skipped": {
			in: segmentMsg{Type: "identify", Traits: map[string]any{"x": 1}}, wantErr: true,
		},
		"page becomes page_viewed with name property": {
			in:       segmentMsg{Type: "page", Name: "Home", AnonymousID: "a1"},
			wantType: event.TypeTrack, wantName: "page_viewed",
			checkEnv: func(t *testing.T, e event.Envelope) {
				if e.Properties["name"] != "Home" {
					t.Errorf("page name should be a property, got %+v", e.Properties)
				}
			},
		},
		"screen becomes screen_viewed": {
			in:       segmentMsg{Type: "screen", Name: "Cart", UserID: "u1"},
			wantType: event.TypeTrack, wantName: "screen_viewed",
		},
		"timestamp maps to occurredAt": {
			in:       segmentMsg{Type: "track", Event: "x", UserID: "u", Timestamp: "2026-03-02T09:12:00.000Z"},
			wantType: event.TypeTrack, wantName: "x",
			checkEnv: func(t *testing.T, e event.Envelope) {
				if e.OccurredAt.IsZero() || e.OccurredAt.Year() != 2026 {
					t.Errorf("timestamp not parsed: %v", e.OccurredAt)
				}
			},
		},
		"group is unsupported": {in: segmentMsg{Type: "group", UserID: "u"}, wantErr: true},
		"alias is unsupported": {in: segmentMsg{Type: "alias", UserID: "u"}, wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env, err := toEnvelope(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got envelope %+v", env)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if env.Type != tc.wantType {
				t.Errorf("type: got %q want %q", env.Type, tc.wantType)
			}
			if tc.wantName != "" && env.Name != tc.wantName {
				t.Errorf("name: got %q want %q", env.Name, tc.wantName)
			}
			if tc.checkEnv != nil {
				tc.checkEnv(t, env)
			}
		})
	}
}

func TestSegmentKeyExtraction(t *testing.T) {
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("cdp_abc.secret:"))
	cases := map[string]struct {
		header  string
		wantKey string
		wantOK  bool
	}{
		"segment basic (key as username)": {basic, "cdp_abc.secret", true},
		"bearer convenience":              {"Bearer cdp_abc.secret", "cdp_abc.secret", true},
		"empty":                           {"", "", false},
		"basic with no username":          {"Basic " + base64.StdEncoding.EncodeToString([]byte(":x")), "", false},
		"garbage basic":                   {"Basic !!!notbase64", "", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			key, ok := segmentKey(tc.header)
			if ok != tc.wantOK || key != tc.wantKey {
				t.Errorf("got (%q, %v), want (%q, %v)", key, ok, tc.wantKey, tc.wantOK)
			}
		})
	}
}

// fakeIngestor records what Accept received and can simulate rate limiting.
type fakeIngestor struct {
	got     []event.Envelope
	limited bool
}

func (f *fakeIngestor) Accept(_ context.Context, _, _ uuid.UUID, envs []event.Envelope) (int, bool, error) {
	if f.limited {
		return 0, true, nil
	}
	f.got = append(f.got, envs...)
	return len(envs), false, nil
}

// rejectingKeys authenticates nothing (satisfies gateway.KeyLookup).
type rejectingKeys struct{}

func (rejectingKeys) GetAPIKeyByPrefix(_ context.Context, _ string) (dbgen.ApiKey, error) {
	return dbgen.ApiKey{}, errors.New("no such key")
}

// TestServeHTTP_MethodAndAuth confirms non-POST and unauthenticated requests are
// rejected before any ingestion happens.
func TestServeHTTP_MethodAndAuth(t *testing.T) {
	ing := &fakeIngestor{}
	h := NewSegment(rejectingKeys{}, ing)

	get := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/track", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, get)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: got %d want 405", w.Code)
	}

	// Valid-looking Basic auth, but the key store rejects it → 401.
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("cdp_x.y:"))
	post := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/track", strings.NewReader(`{"event":"x","userId":"u"}`))
	post.Header.Set("Authorization", basic)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, post)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("bad key: got %d want 401", w.Code)
	}
	if len(ing.got) != 0 {
		t.Errorf("rejected request must not ingest, got %d envelopes", len(ing.got))
	}
}

// TestBatchParsing exercises the batch shape + per-item translation the handler
// runs after auth: mixed supported/unsupported types, correct skip count.
func TestBatchParsing(t *testing.T) {
	body := `{"batch":[
		{"type":"track","event":"A","userId":"u1"},
		{"type":"identify","userId":"u1","traits":{"plan":"pro"}},
		{"type":"group","userId":"u1"}
	]}`
	var b segmentBatch
	if err := decode([]byte(body), &b); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var envs []event.Envelope
	skipped := 0
	for _, m := range b.Batch {
		e, err := toEnvelope(m)
		if err != nil {
			skipped++
			continue
		}
		envs = append(envs, e)
	}
	if len(envs) != 2 || skipped != 1 {
		t.Fatalf("want 2 envelopes + 1 skipped, got %d + %d", len(envs), skipped)
	}
	if envs[0].Type != event.TypeTrack || envs[1].Type != event.TypeIdentify {
		t.Errorf("wrong types: %+v", envs)
	}
}
