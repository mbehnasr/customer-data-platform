// Package apikey generates and verifies ingestion API keys.
//
// A key has two parts joined by a dot: a public prefix (stored and shown in the UI,
// used to look up the key) and a secret (shown to the customer exactly once). Only a
// SHA-256 hash of the secret is persisted, so a database leak does not expose usable
// keys. The secret is high-entropy random, so a fast hash (SHA-256) is appropriate.
package apikey

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	label       = "cdp"
	prefixBytes = 6  // -> 12 hex chars
	secretBytes = 24 // -> 32 base64url chars
	separator   = "."
)

// Generated is a freshly minted API key.
type Generated struct {
	Prefix     string // public, e.g. "cdp_a1b2c3d4e5f6"; stored and displayed
	Secret     string // shown to the customer once
	Full       string // Prefix + "." + Secret; the value the customer sends
	SecretHash []byte // SHA-256 of Secret; the only secret material persisted
}

// Generate creates a new API key with a unique prefix and a random secret.
func Generate() (Generated, error) {
	pb := make([]byte, prefixBytes)
	if _, err := rand.Read(pb); err != nil {
		return Generated{}, fmt.Errorf("read random prefix: %w", err)
	}
	sb := make([]byte, secretBytes)
	if _, err := rand.Read(sb); err != nil {
		return Generated{}, fmt.Errorf("read random secret: %w", err)
	}
	prefix := label + "_" + hex.EncodeToString(pb)
	secret := base64.RawURLEncoding.EncodeToString(sb)
	hash := sha256.Sum256([]byte(secret))
	return Generated{
		Prefix:     prefix,
		Secret:     secret,
		Full:       prefix + separator + secret,
		SecretHash: hash[:],
	}, nil
}

// ErrMalformed indicates a key that is not of the form "<prefix>.<secret>".
var ErrMalformed = errors.New("apikey: malformed key")

// Parse splits a full key into its prefix and secret.
func Parse(full string) (prefix, secret string, err error) {
	p, s, ok := strings.Cut(full, separator)
	if !ok || p == "" || s == "" {
		return "", "", ErrMalformed
	}
	return p, s, nil
}

// HashSecret returns the SHA-256 hash of a secret, for storage or comparison.
func HashSecret(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

// Verify reports whether secret matches the stored hash, in constant time.
func Verify(secret string, hash []byte) bool {
	got := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(got[:], hash) == 1
}
