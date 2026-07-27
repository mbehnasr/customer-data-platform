package payments

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuild(t *testing.T) {
	if _, err := Build(Config{Kind: "zarinpal"}); err == nil {
		t.Error("zarinpal without a merchant id should fail")
	}
	p, err := Build(Config{Kind: "zarinpal", MerchantID: "m"})
	if err != nil || p.Kind() != "zarinpal" {
		t.Errorf("zarinpal build: %v kind=%v", err, p)
	}
	for _, k := range []string{"mock", ""} {
		p, err := Build(Config{Kind: k})
		if err != nil || p.Kind() != "mock" {
			t.Errorf("build %q: %v", k, err)
		}
	}
	if _, err := Build(Config{Kind: "paypal"}); err == nil {
		t.Error("unknown provider should fail")
	}
}

func TestMock(t *testing.T) {
	m := newMock()
	start, err := m.StartPayment(context.Background(), StartRequest{OrderID: "o1", CallbackURL: "https://cp/billing/pay/callback?ref=abc"})
	if err != nil || start.RedirectURL != "https://cp/billing/pay/callback?ref=abc" {
		t.Fatalf("mock start: %v %+v", err, start)
	}
	if got, _ := m.Verify(context.Background(), VerifyRequest{ProviderRef: "mock-o1"}); !got.Paid {
		t.Error("mock verify should approve by default")
	}
	if got, _ := m.Verify(context.Background(), VerifyRequest{Params: map[string]string{"mock_status": "fail"}}); got.Paid {
		t.Error("mock verify should fail when mock_status=fail")
	}
}

func TestZarinpal_RequestAndVerify(t *testing.T) {
	var gotReqBody, gotVerifyBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/pg/v4/payment/request.json":
			_ = json.Unmarshal(body, &gotReqBody)
			_, _ = w.Write([]byte(`{"data":{"code":100,"authority":"A00000000000000000000000000012345"},"errors":[]}`))
		case "/pg/v4/payment/verify.json":
			_ = json.Unmarshal(body, &gotVerifyBody)
			_, _ = w.Write([]byte(`{"data":{"code":100,"ref_id":9876},"errors":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	z := newZarinpal(Config{MerchantID: "merch-1", BaseURL: srv.URL})

	start, err := z.StartPayment(context.Background(), StartRequest{
		AmountMinor: 99000, Currency: "IRR", Description: "Growth", CallbackURL: "https://cp/billing/pay/callback?ref=r1",
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !strings.HasSuffix(start.RedirectURL, "/pg/StartPay/A00000000000000000000000000012345") {
		t.Errorf("redirect url wrong: %s", start.RedirectURL)
	}
	if start.ProviderRef != "A00000000000000000000000000012345" {
		t.Errorf("authority not returned: %s", start.ProviderRef)
	}
	if gotReqBody["merchant_id"] != "merch-1" || gotReqBody["amount"].(float64) != 99000 ||
		gotReqBody["callback_url"] != "https://cp/billing/pay/callback?ref=r1" {
		t.Errorf("request body wrong: %+v", gotReqBody)
	}

	res, err := z.Verify(context.Background(), VerifyRequest{
		ProviderRef: start.ProviderRef, AmountMinor: 99000, Params: map[string]string{"Status": "OK"},
	})
	if err != nil || !res.Paid || res.SettledRef != "9876" {
		t.Fatalf("verify: %v %+v", err, res)
	}
	if gotVerifyBody["authority"] != start.ProviderRef || gotVerifyBody["amount"].(float64) != 99000 {
		t.Errorf("verify body wrong: %+v", gotVerifyBody)
	}
}

func TestZarinpal_CanceledAndFailed(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"data":{"code":-51},"errors":[]}`)) // not a success code
	}))
	defer srv.Close()
	z := newZarinpal(Config{MerchantID: "m", BaseURL: srv.URL})

	// A canceled callback (Status != OK) must not spend a verify call.
	res, err := z.Verify(context.Background(), VerifyRequest{ProviderRef: "A1", Params: map[string]string{"Status": "NOK"}})
	if err != nil || res.Paid {
		t.Errorf("canceled should be unpaid: %v %+v", err, res)
	}
	if calls != 0 {
		t.Errorf("canceled callback should not call the gateway, got %d calls", calls)
	}

	// A non-success verify code is unpaid, not an error.
	res, err = z.Verify(context.Background(), VerifyRequest{ProviderRef: "A1", Params: map[string]string{"Status": "OK"}})
	if err != nil || res.Paid {
		t.Errorf("non-100 code should be unpaid: %v %+v", err, res)
	}
}
