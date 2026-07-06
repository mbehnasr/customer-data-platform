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
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/mbehnasr/customer-data-platform/internal/channels"
	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/secrets"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Engine turns one segment transition into zero or more deliveries.
type Engine struct {
	q          dbgen.Querier
	box        *secrets.Box // decrypts tenant provider configs; nil = providers disabled
	deliveries metric.Int64Counter

	cacheTTL time.Duration
	cache    map[uuid.UUID]campaignEntry
}

type campaignEntry struct {
	campaigns []dbgen.Campaign
	fetchedAt time.Time
}

// NewEngine builds the delivery engine over the control-plane queries. With a
// nil box, messaging channels fall back to log delivery.
func NewEngine(q dbgen.Querier, box *secrets.Box) *Engine {
	deliveries, _ := otel.Meter("cdp/worker").Int64Counter(
		"cdp.campaigns.deliveries",
		metric.WithDescription("Campaign delivery attempts by status"),
	)
	return &Engine{
		q:          q,
		box:        box,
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
		traits := e.loadTraits(ctx, c.TenantID, t.UserID)
		subject, body, err := e.render(c, t, traits)
		if err != nil {
			status, detail = "failed", "render: "+err.Error()
			break
		}
		logLine := body
		if subject != "" {
			logLine = subject + " | " + body
		}
		if err := e.deliver(ctx, c, t, subject, body, traits); err != nil {
			status, detail = "failed", err.Error()
		} else {
			detail = logLine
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

// loadTraits fetches the user's profile traits (empty map when no profile).
func (e *Engine) loadTraits(ctx context.Context, tenantID uuid.UUID, userID string) map[string]any {
	traits := map[string]any{}
	if prof, err := e.q.GetProfile(ctx, dbgen.GetProfileParams{
		TenantID: tenantID,
		UserID:   userID,
	}); err == nil {
		_ = json.Unmarshal(prof.Traits, &traits)
	}
	return traits
}

// render executes the subject and body templates with the user's profile traits.
func (e *Engine) render(
	c dbgen.Campaign, t event.Transition, traits map[string]any,
) (subject, body string, err error) {
	data := templateData{UserID: t.UserID, Segment: t.SegmentName, Traits: traits}
	if c.Subject != "" {
		subject, err = execTemplate("subject", c.Subject, data)
		if err != nil {
			return "", "", err
		}
	}
	body, err = execTemplate("body", c.Body, data)
	if err != nil {
		return "", "", err
	}
	return subject, body, nil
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

// deliver sends over the campaign's channel through the tenant's configured
// provider. Webhook campaigns may carry their own URL (it wins over the default
// provider); messaging channels without a configured provider log-deliver so
// dev environments stay observable end-to-end.
func (e *Engine) deliver(
	ctx context.Context, c dbgen.Campaign, t event.Transition, subject, body string, traits map[string]any,
) error {
	meta := map[string]any{
		"campaign": c.Name,
		"segment":  t.SegmentName,
		"trigger":  t.Type,
		"user_id":  t.UserID,
		"at":       t.At,
	}

	switch c.Channel {
	case "webhook":
		var cfg struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(c.Config, &cfg)
		var provider channels.Provider
		if cfg.URL != "" {
			cfgJSON, _ := json.Marshal(map[string]string{"url": cfg.URL})
			p, err := channels.Build("generic_webhook", cfgJSON)
			if err != nil {
				return err
			}
			provider = p
		} else {
			p, ok, err := e.resolveProvider(ctx, c.TenantID, "webhook")
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("webhook campaign has no url and no default webhook provider")
			}
			provider = p
		}
		return provider.Send(ctx, channels.Message{
			To: t.UserID, Subject: subject, Body: body, Meta: meta,
		})

	case "email", "sms", "telegram":
		provider, ok, err := e.resolveProvider(ctx, c.TenantID, c.Channel)
		if err != nil {
			return err
		}
		if !ok {
			slog.Info("message delivered (log channel — no provider configured)",
				"channel", c.Channel, "user", t.UserID, "message", truncate(body, 200))
			return nil
		}
		trait := channels.RecipientTrait(c.Channel)
		to, _ := traits[trait].(string)
		if to == "" {
			return fmt.Errorf("profile has no %q trait to deliver %s to", trait, c.Channel)
		}
		return provider.Send(ctx, channels.Message{To: to, Subject: subject, Body: body, Meta: meta})

	case "push":
		slog.Info("message delivered (log channel)",
			"channel", c.Channel, "user", t.UserID, "message", truncate(body, 200))
		return nil
	default:
		return fmt.Errorf("unsupported channel %q", c.Channel)
	}
}

// resolveProvider loads, decrypts, and builds the tenant's default provider for
// the channel; ok=false when none is configured (or secrets are disabled).
func (e *Engine) resolveProvider(
	ctx context.Context, tenantID uuid.UUID, channel string,
) (channels.Provider, bool, error) {
	if e.box == nil {
		return nil, false, nil
	}
	row, err := e.q.GetDefaultChannelProvider(ctx, dbgen.GetDefaultChannelProviderParams{
		TenantID: tenantID,
		Channel:  channel,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("load provider: %w", err)
	}
	cfgJSON, err := e.box.Open(row.Config)
	if err != nil {
		return nil, false, fmt.Errorf("provider %q: %w", row.Name, err)
	}
	p, err := channels.Build(row.Kind, cfgJSON)
	if err != nil {
		return nil, false, fmt.Errorf("provider %q: %w", row.Name, err)
	}
	return p, true, nil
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
