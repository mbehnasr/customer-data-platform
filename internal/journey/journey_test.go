package journey

import (
	"strings"
	"testing"
)

func TestParseValid(t *testing.T) {
	def := `{
		"start": "n1",
		"nodes": {
			"n1": {"type": "send", "channel": "email", "subject": "hi", "body": "welcome", "next": "n2"},
			"n2": {"type": "wait", "minutes": 60, "next": "n3"},
			"n3": {"type": "branch", "trait": "total_spend", "op": "gte", "value": 100, "then": "n4", "else": "n5"},
			"n4": {"type": "send", "channel": "email", "body": "vip"},
			"n5": {"type": "send", "channel": "sms", "body": "come back"}
		}
	}`
	d, err := Parse([]byte(def))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if d.Start != "n1" || len(d.Nodes) != 5 {
		t.Fatalf("unexpected definition: %+v", d)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]struct {
		def  string
		want string
	}{
		"no nodes":      {`{"start":"a","nodes":{}}`, "no nodes"},
		"missing start": {`{"nodes":{"a":{"type":"wait","minutes":1}}}`, "no start"},
		"bad start ref": {`{"start":"x","nodes":{"a":{"type":"wait","minutes":1}}}`, "not found"},
		"bad type":      {`{"start":"a","nodes":{"a":{"type":"emailblast"}}}`, "unknown type"},
		"bad channel":   {`{"start":"a","nodes":{"a":{"type":"send","channel":"fax","body":"x"}}}`, "unsupported channel"},
		"empty body":    {`{"start":"a","nodes":{"a":{"type":"send","channel":"email"}}}`, "no body"},
		"zero wait":     {`{"start":"a","nodes":{"a":{"type":"wait","minutes":0}}}`, "at least 1 minute"},
		"bad op":        {`{"start":"a","nodes":{"a":{"type":"branch","trait":"t","op":"~="}}}`, "unsupported op"},
		"missing ref":   {`{"start":"a","nodes":{"a":{"type":"wait","minutes":1,"next":"ghost"}}}`, "missing node"},
		"cycle": {`{"start":"a","nodes":{
			"a":{"type":"wait","minutes":1,"next":"b"},
			"b":{"type":"wait","minutes":1,"next":"a"}}}`, "cycle"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.def)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestEvalCondition(t *testing.T) {
	traits := map[string]any{
		"total_spend": 150.0,
		"plan":        "pro",
		"city":        "Berlin, DE",
	}
	cases := []struct {
		trait, op string
		value     any
		want      bool
	}{
		{"total_spend", "gte", 100, true},
		{"total_spend", "gte", "100", true}, // numeric coercion from string
		{"total_spend", "lt", 100, false},
		{"plan", "eq", "pro", true},
		{"plan", "neq", "free", true},
		{"city", "contains", "Berlin", true},
		{"city", "contains", "Paris", false},
		{"plan", "exists", nil, true},
		{"missing", "exists", nil, false},
		{"missing", "not_exists", nil, true},
		{"missing", "gte", 1, false},
		{"plan", "gte", 1, false}, // non-numeric trait never passes numeric ops
	}
	for _, tc := range cases {
		if got := EvalCondition(traits, tc.trait, tc.op, tc.value); got != tc.want {
			t.Errorf("EvalCondition(%q %s %v) = %v, want %v", tc.trait, tc.op, tc.value, got, tc.want)
		}
	}
}
