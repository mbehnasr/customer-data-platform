package compat

import (
	"testing"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// TestTranslateSegment covers the exported line-oriented translator the importer
// uses: it decodes one NDJSON record and reuses toEnvelope.
func TestTranslateSegment(t *testing.T) {
	track := `{"type":"track","event":"Order Completed","userId":"u1","messageId":"m1","properties":{"revenue":49.0},"timestamp":"2026-03-02T09:12:00.000Z"}`
	env, err := TranslateSegment([]byte(track))
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	if env.Type != event.TypeTrack || env.Name != "Order Completed" || env.EventID != "m1" {
		t.Errorf("bad track envelope: %+v", env)
	}
	if env.OccurredAt.Year() != 2026 || env.Properties["revenue"] != 49.0 {
		t.Errorf("time/props not carried: %+v", env)
	}

	id := `{"type":"identify","userId":"u1","traits":{"email":"a@b.co"}}`
	env, err = TranslateSegment([]byte(id))
	if err != nil {
		t.Fatalf("identify: %v", err)
	}
	if env.Type != event.TypeIdentify || env.Properties["email"] != "a@b.co" {
		t.Errorf("bad identify envelope: %+v", env)
	}

	if _, err := TranslateSegment([]byte(`{"type":"group","userId":"u1"}`)); err == nil {
		t.Errorf("group should be skipped (error)")
	}
	if _, err := TranslateSegment([]byte(`{"type":"track"}`)); err == nil {
		t.Errorf("nameless track should be skipped (error)")
	}
	if _, err := TranslateSegment([]byte(`not json`)); err == nil {
		t.Errorf("malformed JSON should error")
	}
}

// TestTranslateWebEngage covers auto-detection of event vs user upsert and the
// we_ prefix stripping the importer relies on.
func TestTranslateWebEngage(t *testing.T) {
	ev := `{"userId":"u1","eventName":"Order Placed","eventTime":"2026-05-01T10:00:00+0000","eventData":{"amount":49.0}}`
	env, err := TranslateWebEngage([]byte(ev))
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	if env.Type != event.TypeTrack || env.Name != "Order Placed" || env.OccurredAt.Year() != 2026 {
		t.Errorf("bad we event envelope: %+v", env)
	}
	if env.Properties["amount"] != 49.0 {
		t.Errorf("eventData not carried: %+v", env)
	}

	user := `{"userId":"u1","attributes":{"we_email":"u1@ex.co","plan":"pro"}}`
	env, err = TranslateWebEngage([]byte(user))
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	if env.Type != event.TypeIdentify || env.Properties["email"] != "u1@ex.co" || env.Properties["plan"] != "pro" {
		t.Errorf("we_ strip / traits wrong: %+v", env)
	}
	if _, still := env.Properties["we_email"]; still {
		t.Errorf("we_ prefix should be gone: %+v", env.Properties)
	}

	if _, err := TranslateWebEngage([]byte(`{"foo":"bar"}`)); err == nil {
		t.Errorf("record with neither eventName nor attributes should error")
	}
	if _, err := TranslateWebEngage([]byte(`{"attributes":{}}`)); err == nil {
		t.Errorf("user upsert without any id should error")
	}
}
