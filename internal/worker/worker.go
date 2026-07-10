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
	"hash/fnv"
	"log/slog"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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
	jcache   map[uuid.UUID]journeyEntry
}

type campaignEntry struct {
	campaigns []dbgen.Campaign
	fetchedAt time.Time
}

type journeyEntry struct {
	journeys  []dbgen.Journey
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
		jcache:     make(map[uuid.UUID]journeyEntry),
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
	e.handleJourneys(ctx, segmentID, t)
}

// fire runs one campaign for one user: cooldown check, variant assignment,
// render, deliver, record.
func (e *Engine) fire(ctx context.Context, c dbgen.Campaign, t event.Transition) {
	status, detail := "sent", ""
	subjectTpl, bodyTpl, variantName := c.Subject, c.Body, ""
	if len(c.Variants) > 0 {
		var variants []variantDef
		_ = json.Unmarshal(c.Variants, &variants)
		if len(variants) > 0 {
			v := pickVariant(c.ID, t.UserID, variants)
			subjectTpl, bodyTpl, variantName = v.Subject, v.Body, v.Name
		}
	}
	switch skip, err := e.inCooldown(ctx, c, t.UserID); {
	case err != nil:
		status, detail = "failed", "cooldown check: "+err.Error()
	case skip:
		status, detail = "skipped", fmt.Sprintf("cooldown: sent within the last %dh", c.CooldownHours)
	default:
		traits := e.loadTraits(ctx, c.TenantID, t.UserID)
		data := templateData{UserID: t.UserID, Segment: t.SegmentName, Traits: traits}
		subject, body, err := renderPair(subjectTpl, bodyTpl, data)
		if err != nil {
			status, detail = "failed", "render: "+err.Error()
			break
		}
		logLine := body
		if subject != "" {
			logLine = subject + " | " + body
		}
		meta := map[string]any{
			"campaign": c.Name,
			"segment":  t.SegmentName,
			"trigger":  t.Type,
			"user_id":  t.UserID,
			"at":       t.At,
		}
		if err := e.deliverMessage(ctx, c.TenantID, c.Channel, c.Config, t.UserID, subject, body, traits, meta); err != nil {
			status, detail = "failed", err.Error()
		} else {
			detail = logLine
		}
	}

	if _, err := e.q.CreateDelivery(ctx, dbgen.CreateDeliveryParams{
		TenantID:   c.TenantID,
		CampaignID: pgtype.UUID{Bytes: c.ID, Valid: true},
		UserID:     t.UserID,
		Channel:    c.Channel,
		Status:     status,
		Detail:     truncate(detail, 1000),
		Variant:    variantName,
	}); err != nil {
		slog.Error("record delivery", "campaign", c.Name, "user", t.UserID, "err", err)
	}
	e.deliveries.Add(ctx, 1, metric.WithAttributes(attribute.String("status", status)))
	slog.Info("campaign fired", "campaign", c.Name, "user", t.UserID,
		"trigger", t.Type, "channel", c.Channel, "status", status, "variant", variantName)
}

// variantDef mirrors the campaigns.variants JSON entries.
type variantDef struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Weight  int    `json:"weight"`
}

// pickVariant deterministically assigns a user to a variant: the hash of
// campaign+user lands in the weight distribution, so the same user always
// gets the same arm and traffic splits by relative weight.
func pickVariant(campaignID uuid.UUID, userID string, variants []variantDef) variantDef {
	weights := make([]int, len(variants))
	total := 0
	for i, v := range variants {
		w := max(v.Weight, 0)
		weights[i] = w
		total += w
	}
	if total == 0 {
		for i := range weights {
			weights[i] = 1
		}
		total = len(weights)
	}
	h := fnv.New32a()
	_, _ = h.Write(campaignID[:])
	_, _ = h.Write([]byte(userID))
	n := int(h.Sum32() % uint32(total)) //nolint:gosec // total is a small positive int
	for i, w := range weights {
		if n < w {
			return variants[i]
		}
		n -= w
	}
	return variants[len(variants)-1]
}

// inCooldown reports whether the user got this campaign within the cooldown window.
func (e *Engine) inCooldown(ctx context.Context, c dbgen.Campaign, userID string) (bool, error) {
	last, err := e.q.LastSentDelivery(ctx, dbgen.LastSentDeliveryParams{
		CampaignID: pgtype.UUID{Bytes: c.ID, Valid: true},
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

// templateData is what campaign and journey templates can reference.
type templateData struct {
	UserID  string
	Segment string
	Journey string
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

// renderPair executes the subject and body templates with the template data.
func renderPair(subjectTpl, bodyTpl string, data templateData) (subject, body string, err error) {
	if subjectTpl != "" {
		subject, err = execTemplate("subject", subjectTpl, data)
		if err != nil {
			return "", "", err
		}
	}
	body, err = execTemplate("body", bodyTpl, data)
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

// deliverMessage sends one message over a channel through the tenant's
// configured provider — shared by campaign fires and journey send nodes.
// Webhook sends may carry their own URL in cfg (it wins over the default
// provider); messaging channels without a configured provider log-deliver so
// dev environments stay observable end-to-end.
func (e *Engine) deliverMessage(
	ctx context.Context, tenantID uuid.UUID, channel string, cfg []byte,
	userID, subject, body string, traits, meta map[string]any,
) error {
	switch channel {
	case "webhook":
		var c struct {
			URL string `json:"url"`
		}
		if len(cfg) > 0 {
			_ = json.Unmarshal(cfg, &c)
		}
		var provider channels.Provider
		if c.URL != "" {
			cfgJSON, _ := json.Marshal(map[string]string{"url": c.URL})
			p, err := channels.Build("generic_webhook", cfgJSON)
			if err != nil {
				return err
			}
			provider = p
		} else {
			p, ok, err := e.resolveProvider(ctx, tenantID, "webhook")
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("webhook send has no url and no default webhook provider")
			}
			provider = p
		}
		return provider.Send(ctx, channels.Message{
			To: userID, Subject: subject, Body: body, Meta: meta,
		})

	case "email", "sms", "telegram":
		provider, ok, err := e.resolveProvider(ctx, tenantID, channel)
		if err != nil {
			return err
		}
		if !ok {
			slog.Info("message delivered (log channel — no provider configured)",
				"channel", channel, "user", userID, "message", truncate(body, 200))
			return nil
		}
		trait := channels.RecipientTrait(channel)
		to, _ := traits[trait].(string)
		if to == "" {
			return fmt.Errorf("profile has no %q trait to deliver %s to", trait, channel)
		}
		return provider.Send(ctx, channels.Message{To: to, Subject: subject, Body: body, Meta: meta})

	case "push":
		slog.Info("message delivered (log channel)",
			"channel", channel, "user", userID, "message", truncate(body, 200))
		return nil
	default:
		return fmt.Errorf("unsupported channel %q", channel)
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
