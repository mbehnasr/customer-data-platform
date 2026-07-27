package payments

import "context"

// mockProvider simulates a redirect gateway for local/dev and e2e: StartPayment
// sends the browser straight back to our own callback URL, and Verify approves
// the payment (unless the callback carries mock_status=fail). It lets the full
// checkout → callback → activate loop run without a real merchant account. Only
// selected when PAYMENT_PROVIDER=mock, so it never runs in production by default.
type mockProvider struct{}

func newMock() *mockProvider { return &mockProvider{} }

func (*mockProvider) Kind() string { return "mock" }

func (*mockProvider) StartPayment(_ context.Context, req StartRequest) (StartResult, error) {
	// Straight back to our callback; the order ref is already in CallbackURL.
	return StartResult{RedirectURL: req.CallbackURL, ProviderRef: "mock-" + req.OrderID}, nil
}

func (*mockProvider) Verify(_ context.Context, req VerifyRequest) (VerifyResult, error) {
	if req.Params["mock_status"] == "fail" {
		return VerifyResult{Paid: false}, nil
	}
	return VerifyResult{Paid: true, SettledRef: "mock-ref-" + req.ProviderRef}, nil
}
