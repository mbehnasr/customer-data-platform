package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// zarinpalProvider implements Zarinpal's Payment Gateway v4: request a payment
// (get an authority), redirect the buyer to StartPay/{authority}, then verify
// the callback. Docs: https://docs.zarinpal.com. Amounts are integers in the
// merchant account's currency (Rial by default).
type zarinpalProvider struct {
	merchantID string
	apiBase    string // request/verify base
	payBase    string // StartPay redirect base
}

func newZarinpal(cfg Config) *zarinpalProvider {
	apiBase, payBase := "https://api.zarinpal.com", "https://www.zarinpal.com"
	if cfg.Sandbox {
		apiBase, payBase = "https://sandbox.zarinpal.com", "https://sandbox.zarinpal.com"
	}
	if cfg.BaseURL != "" { // tests / self-host: one base stands in for both
		apiBase, payBase = cfg.BaseURL, cfg.BaseURL
	}
	return &zarinpalProvider{merchantID: cfg.MerchantID, apiBase: apiBase, payBase: payBase}
}

func (*zarinpalProvider) Kind() string { return "zarinpal" }

// zarinpal wraps every v4 response as {data:{...}, errors:[...]}; data.code 100
// (or 101 "already verified") means success.
type zpResponse struct {
	Data struct {
		Code      int    `json:"code"`
		Authority string `json:"authority"`
		RefID     int64  `json:"ref_id"` //nolint:tagliatelle // Zarinpal field
	} `json:"data"`
}

func (z *zarinpalProvider) StartPayment(ctx context.Context, req StartRequest) (StartResult, error) {
	body := map[string]any{
		"merchant_id":  z.merchantID,
		"amount":       req.AmountMinor,
		"currency":     req.Currency,
		"description":  req.Description,
		"callback_url": req.CallbackURL,
	}
	var resp zpResponse
	if err := z.post(ctx, "/pg/v4/payment/request.json", body, &resp); err != nil {
		return StartResult{}, err
	}
	if resp.Data.Code != 100 || resp.Data.Authority == "" {
		return StartResult{}, fmt.Errorf("zarinpal request failed: code %d", resp.Data.Code)
	}
	return StartResult{
		RedirectURL: z.payBase + "/pg/StartPay/" + resp.Data.Authority,
		ProviderRef: resp.Data.Authority,
	}, nil
}

func (z *zarinpalProvider) Verify(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	// The gateway signals cancellation before we spend a verify call.
	if status := req.Params["Status"]; status != "" && status != "OK" {
		return VerifyResult{Paid: false}, nil
	}
	body := map[string]any{
		"merchant_id": z.merchantID,
		"amount":      req.AmountMinor,
		"authority":   req.ProviderRef,
	}
	var resp zpResponse
	if err := z.post(ctx, "/pg/v4/payment/verify.json", body, &resp); err != nil {
		return VerifyResult{}, err
	}
	// 100 = verified now, 101 = already verified (idempotent replay).
	if resp.Data.Code != 100 && resp.Data.Code != 101 {
		return VerifyResult{Paid: false}, nil
	}
	return VerifyResult{Paid: true, SettledRef: strconv.FormatInt(resp.Data.RefID, 10)}, nil
}

func (z *zarinpalProvider) post(ctx context.Context, path string, body any, out *zpResponse) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("zarinpal marshal: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, z.apiBase+path, bytes.NewReader(buf))
	if err != nil {
		return fmt.Errorf("zarinpal request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	res, err := httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("zarinpal call %s: %w", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("zarinpal %s: http %d: %s", path, res.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("zarinpal decode %s: %w", path, err)
	}
	return nil
}
