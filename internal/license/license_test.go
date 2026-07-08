package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"
)

func TestSignVerifyRoundTrip(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)

	data, err := Sign(Claims{
		Customer: "Acme",
		Expiry:   time.Now().AddDate(0, 0, 30),
		Features: []string{FeatureCampaigns, FeatureAnalytics},
	}, priv)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	lic, err := Verify(data, pub)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if lic.Customer() != "Acme" {
		t.Errorf("customer = %q, want Acme", lic.Customer())
	}
	if !lic.Enabled(FeatureCampaigns) || !lic.Enabled(FeatureAnalytics) {
		t.Error("licensed features should be enabled")
	}
	if lic.Enabled(FeatureSSO) || lic.Enabled(FeatureMCP) {
		t.Error("unlicensed features must stay disabled")
	}
}

func TestVerifyRejectsTampering(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	data, _ := Sign(Claims{Customer: "Acme", Features: []string{FeatureCampaigns}}, priv)

	// A different key must not validate the signature.
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Verify(data, otherPub); err == nil {
		t.Error("verify with wrong key succeeded, want error")
	}
	_ = pub
}

func TestVerifyRejectsExpired(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	data, _ := Sign(Claims{
		Customer: "Acme",
		Expiry:   time.Now().AddDate(0, 0, -1), // yesterday
		Features: []string{FeatureCampaigns},
	}, priv)
	if _, err := Verify(data, pub); err == nil {
		t.Error("expired license verified, want error")
	}
}

func TestOSSCoreGatesEverything(t *testing.T) {
	l := OSSCore()
	for _, f := range []string{FeatureCampaigns, FeatureAnalytics, FeatureSSO, FeatureMCP} {
		if l.Enabled(f) {
			t.Errorf("OSS-core should gate %q", f)
		}
	}
}
