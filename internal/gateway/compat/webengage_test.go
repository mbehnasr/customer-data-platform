package compat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mbehnasr/customer-data-platform/internal/apikey"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// stubKeys authenticates exactly one real generated key (matching prefix +
// verifying secret), so adapter HTTP tests exercise the true auth path.
type stubKeys struct {
	prefix string
	key    dbgen.ApiKey
}

func newStubKeys(t *testing.T) (stubKeys, string) {
	t.Helper()
	g, err := apikey.Generate()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return stubKeys{
		prefix: g.Prefix,
		key:    dbgen.ApiKey{TenantID: uuid.New(), SourceID: uuid.New(), SecretHash: g.SecretHash},
	}, g.Full
}

func (s stubKeys) GetAPIKeyByPrefix(_ context.Context, prefix string) (dbgen.ApiKey, error) {
	if prefix != s.prefix {
		return dbgen.ApiKey{}, errNoKey
	}
	return s.key, nil
}

var errNoKey = &noKeyErr{}

type noKeyErr struct{}

func (*noKeyErr) Error() string { return "no such key" }

func TestWebEngageResource(t *testing.T) {
	cases := map[string]string{
		"/v1/accounts/abc/events":  "events",
		"/v1/accounts/abc/users":   "users",
		"/v1/accounts/abc/users/":  "users",
		"/v1/accounts/abc/unknown": "unknown",
	}
	for path, want := range cases {
		if got := weResource(path); got != want {
			t.Errorf("weResource(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestStripReservedPrefix(t *testing.T) {
	in := map[string]any{"we_email": "a@b.co", "we_first_name": "Ava", "plan": "pro"}
	out := stripReservedPrefix(in)
	if out["email"] != "a@b.co" || out["first_name"] != "Ava" || out["plan"] != "pro" {
		t.Fatalf("reserved prefixes not stripped: %+v", out)
	}
	if _, still := out["we_email"]; still {
		t.Errorf("we_ prefix should be gone: %+v", out)
	}
	if stripReservedPrefix(nil) != nil {
		t.Errorf("nil in -> nil out")
	}
}

func TestParseWebEngageTime(t *testing.T) {
	for _, s := range []string{"2026-05-01T10:00:00Z", "2026-05-01T10:00:00+0000", "2026-05-01T10:00:00.000Z"} {
		if parseWebEngageTime(s).Year() != 2026 {
			t.Errorf("failed to parse %q", s)
		}
	}
	if !parseWebEngageTime("").IsZero() || !parseWebEngageTime("garbage").IsZero() {
		t.Errorf("empty/garbage should be zero time")
	}
}

func TestWebEngage_EventEndpoint(t *testing.T) {
	keys, full := newStubKeys(t)
	ing := &fakeIngestor{}
	h := NewWebEngage(keys, ing)

	body := `{"userId":"u1","eventName":"Order Placed","eventTime":"2026-05-01T10:00:00+0000","eventData":{"amount":49.0}}`
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/accounts/LIC123/events", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+full)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("events: got %d want 201 (%s)", w.Code, w.Body.String())
	}
	if len(ing.got) != 1 {
		t.Fatalf("want 1 envelope, got %d", len(ing.got))
	}
	e := ing.got[0]
	if e.Type != event.TypeTrack || e.Name != "Order Placed" || e.UserID != "u1" {
		t.Errorf("bad translation: %+v", e)
	}
	if e.Properties["amount"] != 49.0 || e.OccurredAt.Year() != 2026 {
		t.Errorf("event data/time not carried: %+v", e)
	}
}

func TestWebEngage_UserEndpoint(t *testing.T) {
	keys, full := newStubKeys(t)
	ing := &fakeIngestor{}
	h := NewWebEngage(keys, ing)

	body := `{"userId":"u1","attributes":{"we_email":"u1@ex.co","plan":"pro"}}`
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/accounts/LIC123/users", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+full)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("users: got %d want 201 (%s)", w.Code, w.Body.String())
	}
	e := ing.got[0]
	if e.Type != event.TypeIdentify {
		t.Errorf("user upsert should be identify, got %q", e.Type)
	}
	if e.Properties["email"] != "u1@ex.co" || e.Properties["plan"] != "pro" {
		t.Errorf("we_ prefix strip / traits wrong: %+v", e.Properties)
	}
}

func TestWebEngage_RejectsBadAuthAndMethod(t *testing.T) {
	h := NewWebEngage(rejectingKeys{}, &fakeIngestor{})

	get := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/accounts/x/events", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, get)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: got %d want 405", w.Code)
	}

	noauth := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/accounts/x/events", strings.NewReader(`{}`))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, noauth)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("no auth: got %d want 401", w.Code)
	}
}
