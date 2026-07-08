// Package license gates optional features for on-prem installs. A license is a
// JSON claims document signed with ed25519; the public key is baked into the
// binaries, so a customer cannot forge or extend one. With no license the
// platform runs in OSS-core mode (ingestion + profiles + segments); campaigns,
// analytics, SSO, and MCP are licensed features.
package license

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Feature names that can be gated. OSS-core (ingest/profiles/segments) is always on.
const (
	FeatureCampaigns = "campaigns"
	FeatureAnalytics = "analytics"
	FeatureSSO       = "sso"
	FeatureMCP       = "mcp"
)

// Claims are the signed contents of a license.
type Claims struct {
	Customer        string    `json:"customer"`
	Expiry          time.Time `json:"expiry"`
	Features        []string  `json:"features"`
	MaxEventsPerDay int64     `json:"max_events_per_day,omitempty"` // 0 = unlimited
}

// signed is the on-disk envelope: base64(claims JSON) + base64(ed25519 signature).
type signed struct {
	Claims    string `json:"claims"`
	Signature string `json:"signature"`
}

// License is a verified, in-memory entitlement set.
type License struct {
	claims   Claims
	features map[string]bool
}

// OSSCore is the entitlement set with no license file: core features only.
func OSSCore() *License {
	return &License{claims: Claims{Customer: "OSS"}, features: map[string]bool{}}
}

// Enabled reports whether a licensed feature is available.
func (l *License) Enabled(feature string) bool { return l.features[feature] }

// Customer returns the licensed customer name (or "OSS").
func (l *License) Customer() string { return l.claims.Customer }

// Sign produces the on-disk license bytes for claims using priv (used by the
// license generator, not the services).
func Sign(claims Claims, priv ed25519.PrivateKey) ([]byte, error) {
	body, err := json.Marshal(claims)
	if err != nil {
		return nil, fmt.Errorf("marshal claims: %w", err)
	}
	sig := ed25519.Sign(priv, body)
	return json.MarshalIndent(signed{
		Claims:    base64.StdEncoding.EncodeToString(body),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}, "", "  ")
}

// Verify parses and validates a license against pub, checking the signature and
// expiry. Returns an entitlement set.
func Verify(data []byte, pub ed25519.PublicKey) (*License, error) {
	var env signed
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("parse license: %w", err)
	}
	body, err := base64.StdEncoding.DecodeString(env.Claims)
	if err != nil {
		return nil, fmt.Errorf("decode claims: %w", err)
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}
	if !ed25519.Verify(pub, body, sig) {
		return nil, errors.New("license signature is invalid")
	}
	var claims Claims
	if err := json.Unmarshal(body, &claims); err != nil {
		return nil, fmt.Errorf("parse claims: %w", err)
	}
	if !claims.Expiry.IsZero() && time.Now().After(claims.Expiry) {
		return nil, fmt.Errorf("license expired on %s", claims.Expiry.Format(time.DateOnly))
	}
	features := make(map[string]bool, len(claims.Features))
	for _, f := range claims.Features {
		features[f] = true
	}
	return &License{claims: claims, features: features}, nil
}

// Load reads and verifies the license at path. An empty path returns OSS-core.
func Load(path string, pub ed25519.PublicKey) (*License, error) {
	if path == "" {
		return OSSCore(), nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // operator-provided license path, read-only
	if err != nil {
		return nil, fmt.Errorf("read license %q: %w", path, err)
	}
	return Verify(data, pub)
}

// PublicKey decodes a base64 ed25519 public key (the one baked into builds).
func PublicKey(b64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be %d bytes, got %d", ed25519.PublicKeySize, len(raw))
	}
	return ed25519.PublicKey(raw), nil
}
