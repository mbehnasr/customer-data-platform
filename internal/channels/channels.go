// Package channels implements messaging provider adapters: tenant-configured
// SMTP/SendGrid email, Twilio/Kavenegar SMS, Telegram bots, and generic
// webhooks. The worker resolves a tenant's default provider per channel and
// delivers through it; the control-plane uses the same adapters for test sends.
package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// Message is one delivery: To is the channel-specific recipient (email address,
// phone number, or chat id), resolved from profile traits by the caller.
type Message struct {
	To      string
	Subject string
	Body    string
	Meta    map[string]any // campaign/segment/user context for webhook payloads
}

// Provider delivers messages over one configured channel backend.
type Provider interface {
	Send(ctx context.Context, msg Message) error
}

// RecipientTrait names the profile trait that holds the recipient per channel.
func RecipientTrait(channel string) string {
	switch channel {
	case "email":
		return "email"
	case "sms":
		return "phone"
	case "telegram":
		return "telegram_chat_id"
	default:
		return ""
	}
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

// Build constructs a provider adapter from its kind and decrypted config JSON.
func Build(kind string, configJSON []byte) (Provider, error) {
	switch kind {
	case "smtp":
		var c smtpProvider
		if err := json.Unmarshal(configJSON, &c); err != nil {
			return nil, fmt.Errorf("smtp config: %w", err)
		}
		if c.Host == "" || c.From == "" {
			return nil, fmt.Errorf("smtp config needs host and from")
		}
		if c.Port == 0 {
			c.Port = 587
		}
		return &c, nil
	case "sendgrid":
		var c sendgridProvider
		if err := json.Unmarshal(configJSON, &c); err != nil {
			return nil, fmt.Errorf("sendgrid config: %w", err)
		}
		if c.APIKey == "" || c.From == "" {
			return nil, fmt.Errorf("sendgrid config needs api_key and from")
		}
		return &c, nil
	case "twilio":
		var c twilioProvider
		if err := json.Unmarshal(configJSON, &c); err != nil {
			return nil, fmt.Errorf("twilio config: %w", err)
		}
		if c.AccountSID == "" || c.AuthToken == "" || c.From == "" {
			return nil, fmt.Errorf("twilio config needs account_sid, auth_token, and from")
		}
		return &c, nil
	case "kavenegar":
		var c kavenegarProvider
		if err := json.Unmarshal(configJSON, &c); err != nil {
			return nil, fmt.Errorf("kavenegar config: %w", err)
		}
		if c.APIKey == "" {
			return nil, fmt.Errorf("kavenegar config needs api_key")
		}
		return &c, nil
	case "telegram_bot":
		var c telegramProvider
		if err := json.Unmarshal(configJSON, &c); err != nil {
			return nil, fmt.Errorf("telegram config: %w", err)
		}
		if c.BotToken == "" {
			return nil, fmt.Errorf("telegram config needs bot_token")
		}
		return &c, nil
	case "generic_webhook":
		var c webhookProvider
		if err := json.Unmarshal(configJSON, &c); err != nil {
			return nil, fmt.Errorf("webhook config: %w", err)
		}
		if c.URL == "" {
			return nil, fmt.Errorf("webhook config needs url")
		}
		return &c, nil
	default:
		return nil, fmt.Errorf("unsupported provider kind %q", kind)
	}
}

// --- smtp ---

type smtpProvider struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
}

func (p *smtpProvider) Send(_ context.Context, msg Message) error {
	addr := fmt.Sprintf("%s:%d", p.Host, p.Port)
	var auth smtp.Auth
	if p.Username != "" {
		auth = smtp.PlainAuth("", p.Username, p.Password, p.Host)
	}
	body := strings.Join([]string{
		"From: " + p.From,
		"To: " + msg.To,
		"Subject: " + msg.Subject,
		"MIME-Version: 1.0",
		`Content-Type: text/plain; charset="utf-8"`,
		"",
		msg.Body,
	}, "\r\n")
	if err := smtp.SendMail(addr, auth, p.From, []string{msg.To}, []byte(body)); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	return nil
}

// --- sendgrid ---

type sendgridProvider struct {
	APIKey string `json:"api_key"`
	From   string `json:"from"`
}

func (p *sendgridProvider) Send(ctx context.Context, msg Message) error {
	payload, _ := json.Marshal(map[string]any{
		"personalizations": []map[string]any{{"to": []map[string]string{{"email": msg.To}}}},
		"from":             map[string]string{"email": p.From},
		"subject":          msg.Subject,
		"content":          []map[string]string{{"type": "text/plain", "value": msg.Body}},
	})
	return postJSON(ctx, "https://api.sendgrid.com/v3/mail/send", payload, map[string]string{
		"Authorization": "Bearer " + p.APIKey,
	})
}

// --- twilio ---

type twilioProvider struct {
	AccountSID string `json:"account_sid"`
	AuthToken  string `json:"auth_token"`
	From       string `json:"from"`
}

func (p *twilioProvider) Send(ctx context.Context, msg Message) error {
	form := url.Values{"To": {msg.To}, "From": {p.From}, "Body": {msg.Body}}
	endpoint := fmt.Sprintf("https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json", p.AccountSID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("twilio request: %w", err)
	}
	req.SetBasicAuth(p.AccountSID, p.AuthToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return doExpect2xx(req, "twilio")
}

// --- kavenegar ---

type kavenegarProvider struct {
	APIKey string `json:"api_key"`
	Sender string `json:"sender"`
}

func (p *kavenegarProvider) Send(ctx context.Context, msg Message) error {
	form := url.Values{"receptor": {msg.To}, "message": {msg.Body}}
	if p.Sender != "" {
		form.Set("sender", p.Sender)
	}
	endpoint := fmt.Sprintf("https://api.kavenegar.com/v1/%s/sms/send.json", p.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("kavenegar request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return doExpect2xx(req, "kavenegar")
}

// --- telegram ---

type telegramProvider struct {
	BotToken string `json:"bot_token"`
}

func (p *telegramProvider) Send(ctx context.Context, msg Message) error {
	payload, _ := json.Marshal(map[string]string{"chat_id": msg.To, "text": msg.Body})
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", p.BotToken)
	return postJSON(ctx, endpoint, payload, nil)
}

// --- generic webhook ---

type webhookProvider struct {
	URL string `json:"url"`
}

func (p *webhookProvider) Send(ctx context.Context, msg Message) error {
	body := map[string]any{"to": msg.To, "subject": msg.Subject, "message": msg.Body}
	for k, v := range msg.Meta {
		body[k] = v
	}
	payload, _ := json.Marshal(body)
	return postJSON(ctx, p.URL, payload, nil)
}

// --- http helpers ---

func postJSON(ctx context.Context, endpoint string, payload []byte, headers map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return doExpect2xx(req, endpoint)
}

func doExpect2xx(req *http.Request, label string) error {
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s: %s: %s", label, resp.Status, string(detail))
	}
	return nil
}
