// Package payments holds the payment-gateway seam for self-serve plan upgrades.
// Regional gateways (Zarinpal and peers) do one-time redirect payments — request
// a payment, redirect the buyer to the gateway, then verify the callback — so
// the platform sells prepaid plan periods rather than recurring subscriptions.
//
// Each gateway is one Provider (mirroring internal/channels): the control plane
// calls StartPayment to get a redirect URL, and Verify when the gateway calls
// back. Build selects the adapter from env-configured Config. A mock provider
// lets the whole flow be exercised without a real merchant account.
package payments

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// StartRequest is a checkout to register at the gateway.
type StartRequest struct {
	OrderID     string // our order id (reference/description)
	AmountMinor int64  // charge amount in Currency's minor units
	Currency    string
	Description string
	CallbackURL string // where the gateway returns the browser (carries our ref)
}

// StartResult says what to do next: send the browser to RedirectURL.
type StartResult struct {
	RedirectURL string
	ProviderRef string // gateway authority/token, stored on the order for Verify
}

// VerifyRequest confirms a gateway callback.
type VerifyRequest struct {
	ProviderRef string            // authority stored on the order at StartPayment
	AmountMinor int64             // expected amount, re-checked at verification
	Params      map[string]string // raw callback query params (Status, Authority, …)
}

// VerifyResult is the settled outcome of a callback.
type VerifyResult struct {
	Paid       bool
	SettledRef string // gateway transaction/ref id
}

// Provider is one payment gateway.
type Provider interface {
	Kind() string
	// StartPayment registers a payment and returns the redirect URL + a ref to
	// store on the order for later verification.
	StartPayment(ctx context.Context, req StartRequest) (StartResult, error)
	// Verify confirms a callback settled and returns whether it is paid.
	Verify(ctx context.Context, req VerifyRequest) (VerifyResult, error)
}

// Config configures a provider (from env in cmd/controlplane).
type Config struct {
	Kind       string // "zarinpal" | "mock"
	MerchantID string
	Sandbox    bool
	// BaseURL overrides the gateway base (tests / self-host). Empty derives it
	// from Sandbox for the concrete adapter.
	BaseURL string
}

// httpClient is shared by HTTP-backed providers.
var httpClient = &http.Client{Timeout: 15 * time.Second}

// Build constructs the configured provider.
func Build(cfg Config) (Provider, error) {
	switch cfg.Kind {
	case "zarinpal":
		if cfg.MerchantID == "" {
			return nil, fmt.Errorf("zarinpal: merchant id is required")
		}
		return newZarinpal(cfg), nil
	case "mock", "":
		return newMock(), nil
	default:
		return nil, fmt.Errorf("unknown payment provider %q", cfg.Kind)
	}
}
