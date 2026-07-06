package secrets_test

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/mbehnasr/customer-data-platform/internal/secrets"
)

func TestSealOpenRoundTrip(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	box, err := secrets.New(key)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	plain := []byte(`{"api_key":"very-secret"}`)
	sealed, err := box.Seal(plain)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if bytes.Contains(sealed, []byte("very-secret")) {
		t.Fatal("sealed payload leaks plaintext")
	}
	got, err := box.Open(sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open: got %q err %v", got, err)
	}

	// A different key must fail to open, not return garbage.
	other, err := secrets.New(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	if err != nil {
		t.Fatalf("new other: %v", err)
	}
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("open with wrong key succeeded")
	}

	// Nonces are random: sealing twice never repeats ciphertext.
	sealed2, _ := box.Seal(plain)
	if bytes.Equal(sealed, sealed2) {
		t.Fatal("two seals produced identical ciphertext")
	}

	if _, err := secrets.New("dG9vLXNob3J0"); err == nil {
		t.Fatal("short key accepted")
	}
}
