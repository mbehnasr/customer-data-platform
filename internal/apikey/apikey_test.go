package apikey

import "testing"

func TestGenerateParseVerify(t *testing.T) {
	k, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if k.Full != k.Prefix+"."+k.Secret {
		t.Errorf("Full = %q, want prefix.secret", k.Full)
	}

	prefix, secret, err := Parse(k.Full)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if prefix != k.Prefix || secret != k.Secret {
		t.Errorf("Parse = (%q, %q), want (%q, %q)", prefix, secret, k.Prefix, k.Secret)
	}

	if !Verify(secret, k.SecretHash) {
		t.Error("Verify failed for the correct secret")
	}
	if Verify("wrong-secret", k.SecretHash) {
		t.Error("Verify succeeded for a wrong secret")
	}
}

func TestGenerateUniquePrefix(t *testing.T) {
	seen := make(map[string]bool)
	for range 100 {
		k, err := Generate()
		if err != nil {
			t.Fatal(err)
		}
		if seen[k.Prefix] {
			t.Fatalf("duplicate prefix generated: %s", k.Prefix)
		}
		seen[k.Prefix] = true
	}
}

func TestParseMalformed(t *testing.T) {
	for _, in := range []string{"", "noseparator", ".", "prefix.", ".secret"} {
		if _, _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = nil error, want error", in)
		}
	}
}
