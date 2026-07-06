package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"text/template"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	campaignv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/campaign/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/campaign/v1/campaignv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// text column <-> enum mappings.
var (
	triggerToText = map[campaignv1.Trigger]string{
		campaignv1.Trigger_TRIGGER_ON_ENTER: "enter",
		campaignv1.Trigger_TRIGGER_ON_EXIT:  "exit",
	}
	textToTrigger = map[string]campaignv1.Trigger{
		"enter": campaignv1.Trigger_TRIGGER_ON_ENTER,
		"exit":  campaignv1.Trigger_TRIGGER_ON_EXIT,
	}
	channelToText = map[campaignv1.Channel]string{
		campaignv1.Channel_CHANNEL_WEBHOOK:  "webhook",
		campaignv1.Channel_CHANNEL_EMAIL:    "email",
		campaignv1.Channel_CHANNEL_SMS:      "sms",
		campaignv1.Channel_CHANNEL_PUSH:     "push",
		campaignv1.Channel_CHANNEL_TELEGRAM: "telegram",
	}
	textToChannel = map[string]campaignv1.Channel{
		"webhook":  campaignv1.Channel_CHANNEL_WEBHOOK,
		"email":    campaignv1.Channel_CHANNEL_EMAIL,
		"sms":      campaignv1.Channel_CHANNEL_SMS,
		"push":     campaignv1.Channel_CHANNEL_PUSH,
		"telegram": campaignv1.Channel_CHANNEL_TELEGRAM,
	}
	statusToText = map[campaignv1.CampaignStatus]string{
		campaignv1.CampaignStatus_CAMPAIGN_STATUS_ACTIVE: "active",
		campaignv1.CampaignStatus_CAMPAIGN_STATUS_PAUSED: "paused",
	}
	textToStatus = map[string]campaignv1.CampaignStatus{
		"active": campaignv1.CampaignStatus_CAMPAIGN_STATUS_ACTIVE,
		"paused": campaignv1.CampaignStatus_CAMPAIGN_STATUS_PAUSED,
	}
)

// CampaignHandler implements campaignv1connect.CampaignServiceHandler.
type CampaignHandler struct {
	q *dbgen.Queries
}

var _ campaignv1connect.CampaignServiceHandler = (*CampaignHandler)(nil)

// NewCampaignHandler builds the handler over the control-plane pool.
func NewCampaignHandler(pool *pgxpool.Pool) *CampaignHandler {
	return &CampaignHandler{q: dbgen.New(pool)}
}

// CreateCampaign stores a campaign bound to a segment trigger. The body template
// is parsed here so bad templates fail at creation, not at delivery time.
func (h *CampaignHandler) CreateCampaign(
	ctx context.Context, req *connect.Request[campaignv1.CreateCampaignRequest],
) (*connect.Response[campaignv1.CreateCampaignResponse], error) {
	msg := req.Msg
	tenantID, err := uuid.Parse(msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	segmentID, err := uuid.Parse(msg.GetSegmentId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid segment_id: %w", err))
	}
	if msg.GetName() == "" || msg.GetBody() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name and body are required"))
	}
	trigger, ok := triggerToText[msg.GetTrigger()]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("trigger is required"))
	}
	channel, ok := channelToText[msg.GetChannel()]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("channel is required"))
	}
	if _, err := template.New("body").Parse(msg.GetBody()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid body template: %w", err))
	}
	config := msg.GetConfigJson()
	if config == "" {
		config = "{}"
	}
	if !json.Valid([]byte(config)) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("config_json is not valid JSON"))
	}
	if channel == "webhook" {
		var cfg struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(config), &cfg); err != nil || cfg.URL == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				errors.New(`webhook channel needs config_json like {"url": "https://..."}`))
		}
	}
	// Validate the segment belongs to the tenant.
	if _, err := h.q.GetSegment(ctx, dbgen.GetSegmentParams{TenantID: tenantID, ID: segmentID}); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("segment not found: %w", err))
	}
	cooldown := msg.GetCooldownHours()
	if cooldown == 0 {
		cooldown = 24
	}
	if cooldown > math.MaxInt32 {
		cooldown = math.MaxInt32
	}
	row, err := h.q.CreateCampaign(ctx, dbgen.CreateCampaignParams{
		TenantID:      tenantID,
		Name:          msg.GetName(),
		SegmentID:     segmentID,
		Trigger:       trigger,
		Channel:       channel,
		Config:        []byte(config),
		Subject:       msg.GetSubject(),
		Body:          msg.GetBody(),
		CooldownHours: int32(cooldown), //nolint:gosec // clamped to <= MaxInt32 above
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create campaign: %w", err))
	}
	return connect.NewResponse(&campaignv1.CreateCampaignResponse{Campaign: toCampaignPB(row)}), nil
}

// ListCampaigns returns a tenant's campaigns, newest first.
func (h *CampaignHandler) ListCampaigns(
	ctx context.Context, req *connect.Request[campaignv1.ListCampaignsRequest],
) (*connect.Response[campaignv1.ListCampaignsResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListCampaigns(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list campaigns: %w", err))
	}
	out := make([]*campaignv1.Campaign, len(rows))
	for i, c := range rows {
		out[i] = toCampaignPB(c)
	}
	return connect.NewResponse(&campaignv1.ListCampaignsResponse{Campaigns: out}), nil
}

// SetCampaignStatus pauses or resumes a campaign.
func (h *CampaignHandler) SetCampaignStatus(
	ctx context.Context, req *connect.Request[campaignv1.SetCampaignStatusRequest],
) (*connect.Response[campaignv1.SetCampaignStatusResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	campaignID, err := uuid.Parse(req.Msg.GetCampaignId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid campaign_id: %w", err))
	}
	status, ok := statusToText[req.Msg.GetStatus()]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("status is required"))
	}
	n, err := h.q.SetCampaignStatus(ctx, dbgen.SetCampaignStatusParams{
		TenantID: tenantID,
		ID:       campaignID,
		Status:   status,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("set campaign status: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("campaign not found"))
	}
	return connect.NewResponse(&campaignv1.SetCampaignStatusResponse{}), nil
}

// DeleteCampaign removes a campaign and its delivery log.
func (h *CampaignHandler) DeleteCampaign(
	ctx context.Context, req *connect.Request[campaignv1.DeleteCampaignRequest],
) (*connect.Response[campaignv1.DeleteCampaignResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	campaignID, err := uuid.Parse(req.Msg.GetCampaignId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid campaign_id: %w", err))
	}
	n, err := h.q.DeleteCampaign(ctx, dbgen.DeleteCampaignParams{TenantID: tenantID, ID: campaignID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete campaign: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("campaign not found"))
	}
	return connect.NewResponse(&campaignv1.DeleteCampaignResponse{}), nil
}

// ListDeliveries pages through a tenant's delivery log, newest first.
func (h *CampaignHandler) ListDeliveries(
	ctx context.Context, req *connect.Request[campaignv1.ListDeliveriesRequest],
) (*connect.Response[campaignv1.ListDeliveriesResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	limit := req.Msg.GetLimit()
	if limit == 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := req.Msg.GetOffset()
	if offset > math.MaxInt32 {
		offset = math.MaxInt32
	}
	rows, err := h.q.ListDeliveriesByTenant(ctx, dbgen.ListDeliveriesByTenantParams{
		TenantID: tenantID,
		Limit:    int32(limit),  //nolint:gosec // clamped to <= 200 above
		Offset:   int32(offset), //nolint:gosec // clamped to <= MaxInt32 above
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list deliveries: %w", err))
	}
	out := make([]*campaignv1.Delivery, len(rows))
	for i, d := range rows {
		out[i] = &campaignv1.Delivery{
			Id:           d.ID.String(),
			CampaignId:   d.CampaignID.String(),
			CampaignName: d.CampaignName,
			UserId:       d.UserID,
			Channel:      textToChannel[d.Channel],
			Status:       d.Status,
			Detail:       d.Detail,
			CreatedAt:    tspb(d.CreatedAt),
		}
	}
	return connect.NewResponse(&campaignv1.ListDeliveriesResponse{Deliveries: out}), nil
}

func toCampaignPB(c dbgen.Campaign) *campaignv1.Campaign {
	return &campaignv1.Campaign{
		Id:            c.ID.String(),
		TenantId:      c.TenantID.String(),
		Name:          c.Name,
		SegmentId:     c.SegmentID.String(),
		Trigger:       textToTrigger[c.Trigger],
		Channel:       textToChannel[c.Channel],
		ConfigJson:    string(c.Config),
		Subject:       c.Subject,
		Body:          c.Body,
		Status:        textToStatus[c.Status],
		CooldownHours: safeUint32(c.CooldownHours),
		CreatedAt:     tspb(c.CreatedAt),
	}
}
