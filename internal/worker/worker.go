// Package worker delivers campaigns: it consumes segment enter/exit transitions,
// matches active campaigns for the segment, renders the message template with
// profile traits, delivers over the campaign's channel, and records the outcome.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Engine turns one segment transition into zero or more deliveries.
type Engine struct {
	q          dbgen.Querier
	httpClient *http.Client
	deliveries metric.Int64Counter

	cacheTTL time.Duration
	cache    map[uuid.UUID]campaignEntry
}

type campaignEntry struct {
	campaigns []dbgen.Campaign
	fetchedAt time.Time
}

// NewEngine builds the delivery engine over the control-plane queries.
func NewEngine(q dbgen.Querier) *Engine {
	deliveries, _ := otel.Meter("cdp/worker").Int64Counter(
		"cdp.campaigns.deliveries",
		metric.WithDescription("Campaign delivery attempts by status"),
	)
	return &Engine{
		q:          q,
		httpClient: &http.Client{Timeout: 5 * time.Second},
		deliveries: deliveries,
		cacheTTL:   30 * time.Second,
		cache:      make(map[uuid.UUID]campaignEntry),
	}
}

// Handle processes one transition: every active campaign on the segment whose
// trigger matches fires a delivery attempt. Errors are per-campaign and logged;
// the transition is considered handled either way (at-most-once per campaign,
// capped by cooldown).
func (e *Engine) Handle(ctx context.Context, t event.Transition) {
	segmentID, err := uuid.Parse(t.SegmentID)
	if err != nil {
		slog.Error("transition with bad segment id", "segment_id", t.SegmentID, "err", err)
		return
	}
	campaigns, err := e.activeCampaigns(ctx, segmentID)
	if err != nil {
		slog.Error("load campaigns", "segment", t.SegmentName, "err", err)
		return
	}
	for _, c := range campaigns {
		if c.Trigger != t.Type {
			continue
		}
		e.fire(ctx, c, t)
	}
}

// fire runs one campaign for one user: cooldown check, render, deliver, record.
func (e *Engine) fire(ctx context.Context, c dbgen.Campaign, t event.Transition) {
	status, detail := "sent", ""
	switch skip, err := e.inCooldown(ctx, c, t.UserID); {
	case err != nil:
		status, detail = "failed", "cooldown check: "+err.Error()
	case skip:
		status, detail = "skipped", fmt.Sprintf("cooldown: sent within the last %dh", c.CooldownHours)
	default:
		rendered, err := e.render(ctx, c, t)
		if err != nil {
			status, detail = "failed", "render: "+err.Error()
			break
		}
		if err := e.deliver(ctx, c, t, rendered); err != nil {
			status, detail = "failed", err.Error()
		} else {
			detail = rendered
		}
	}

	if _, err := e.q.CreateDelivery(ctx, dbgen.CreateDeliveryParams{
		TenantID:   c.TenantID,
		CampaignID: c.ID,
		UserID:     t.UserID,
		Channel:    c.Channel,
		Status:     status,
		Detail:     truncate(detail, 1000),
	}); err != nil {
		slog.Error("record delivery", "campaign", c.Name, "user", t.UserID, "err", err)
	}
	e.deliveries.Add(ctx, 1, metric.WithAttributes(attribute.String("status", status)))
	slog.Info("campaign fired",
		"campaign", c.Name, "user", t.UserID, "trigger", t.Type, "channel", c.Channel, "status", status)
}

// inCooldown reports whether the user got this campaign within the cooldown window.
func (e *Engine) inCooldown(ctx context.Context, c dbgen.Campaign, userID string) (bool, error) {
	last, err := e.q.LastSentDelivery(ctx, dbgen.LastSentDeliveryParams{
		CampaignID: c.ID,
		UserID:     userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return time.Since(last.Time) < time.Duration(c.CooldownHours)*time.Hour, nil
}

// templateData is what campaign templates can reference.
type templateData struct {
	UserID  string
	Segment string
	Traits  map[string]any
}

// render executes the subject and body templates with the user's profile traits.
func (e *Engine) render(ctx context.Context, c dbgen.Campaign, t event.Transition) (string, error) {
	data := templateData{UserID: t.UserID, Segment: t.SegmentName, Traits: map[string]any{}}
	if prof, err := e.q.GetProfile(ctx, dbgen.GetProfileParams{
		TenantID: c.TenantID,
		UserID:   t.UserID,
	}); err == nil {
		_ = json.Unmarshal(prof.Traits, &data.Traits)
	}

	var out strings.Builder
	if c.Subject != "" {
		s, err := execTemplate("subject", c.Subject, data)
		if err != nil {
			return "", err
		}
		out.WriteString(s)
		out.WriteString(" | ")
	}
	b, err := execTemplate("body", c.Body, data)
	if err != nil {
		return "", err
	}
	out.WriteString(b)
	return out.String(), nil
}

func execTemplate(name, text string, data templateData) (string, error) {
	tpl, err := template.New(name).Option("missingkey=zero").Parse(text)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute %s: %w", name, err)
	}
	return buf.String(), nil
}

// deliver sends over the campaign's channel. Webhook posts JSON to the configured
// URL; the messaging channels log-deliver until a real provider is plugged in.
func (e *Engine) deliver(ctx context.Context, c dbgen.Campaign, t event.Transition, rendered string) error {
	switch c.Channel {
	case "webhook":
		var cfg struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(c.Config, &cfg); err != nil || cfg.URL == "" {
			return errors.New("webhook config missing url")
		}
		payload, _ := json.Marshal(map[string]any{
			"campaign": c.Name,
			"segment":  t.SegmentName,
			"trigger":  t.Type,
			"user_id":  t.UserID,
			"subject":  c.Subject,
			"message":  rendered,
			"at":       t.At,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("webhook request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := e.httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("webhook post: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("webhook post: %s", resp.Status)
		}
		return nil
	case "email", "sms", "push":
		// Provider integrations are pluggable later; log delivery keeps the full
		// pipeline observable end-to-end.
		slog.Info("message delivered (log channel)",
			"channel", c.Channel, "user", t.UserID, "message", truncate(rendered, 200))
		return nil
	default:
		return fmt.Errorf("unsupported channel %q", c.Channel)
	}
}

// activeCampaigns returns the segment's active campaigns through a small TTL cache.
func (e *Engine) activeCampaigns(ctx context.Context, segmentID uuid.UUID) ([]dbgen.Campaign, error) {
	if entry, ok := e.cache[segmentID]; ok && time.Since(entry.fetchedAt) < e.cacheTTL {
		return entry.campaigns, nil
	}
	campaigns, err := e.q.ListActiveCampaignsBySegment(ctx, segmentID)
	if err != nil {
		return nil, err
	}
	e.cache[segmentID] = campaignEntry{campaigns: campaigns, fetchedAt: time.Now()}
	return campaigns, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
