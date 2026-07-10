// Package mcp exposes the CDP as Model Context Protocol tools so a marketing
// team can drive segments, campaigns, and analytics from an AI assistant. The
// tenant is fixed by the connecting MCP token — it is never a tool argument, so
// a session can only ever touch its own workspace.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/encoding/protojson"

	segmentv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1"
	"github.com/mbehnasr/customer-data-platform/internal/analytics"
	"github.com/mbehnasr/customer-data-platform/internal/segment"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Server wires the CDP packages behind MCP tools for one tenant.
type Server struct {
	q         *dbgen.Queries
	eval      *segment.Evaluator
	analytics *analytics.Service
	tenantID  uuid.UUID
}

// New builds an MCP server scoped to tenantID.
func New(pool *pgxpool.Pool, ch driver.Conn, tenantID uuid.UUID) *Server {
	return &Server{
		q:         dbgen.New(pool),
		eval:      segment.New(pool, ch),
		analytics: analytics.New(ch),
		tenantID:  tenantID,
	}
}

// MCPServer builds the registered MCP server ready to Run on a transport.
func (s *Server) MCPServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "cdp", Version: "0.1.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_segments",
		Description: "List this workspace's segments with member counts.",
	}, s.listSegments)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "create_segment",
		Description: "Create an audience. trait_conditions match profile traits (op: eq/neq/contains/gt/lt/exists). event_conditions match behavior: did (or did_not) an event at least min_count times within within_days (0 = ever).",
	}, s.createSegment)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "evaluate_segment",
		Description: "Recompute a segment's membership now and return the member count.",
	}, s.evaluateSegment)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_profiles",
		Description: "List recent unified customer profiles (traits + activity).",
	}, s.listProfiles)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_campaigns",
		Description: "List this workspace's campaigns and their status.",
	}, s.listCampaigns)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "create_campaign",
		Description: "Create a campaign that fires when a user enters (or exits) a segment. channel: email/sms/telegram/webhook. body is a Go template over {{.UserID}}, {{.Segment}}, {{.Traits.x}}.",
	}, s.createCampaign)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pause_campaign",
		Description: "Pause an active campaign so it stops firing.",
	}, s.pauseCampaign)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "campaign_deliveries",
		Description: "List recent campaign deliveries (sent/failed/skipped).",
	}, s.deliveries)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "funnel",
		Description: "Ordered conversion funnel over the given event steps (2-8).",
	}, s.funnel)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "retention",
		Description: "Daily first-seen cohort retention.",
	}, s.retention)

	return srv
}

// --- tool inputs/outputs ---

type empty struct{}

type segmentSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MemberCount uint64 `json:"member_count"`
}

type segmentsOut struct {
	Segments []segmentSummary `json:"segments"`
}

func (s *Server) listSegments(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, segmentsOut, error) {
	rows, err := s.q.ListSegments(ctx, s.tenantID)
	if err != nil {
		return nil, segmentsOut{}, err
	}
	out := make([]segmentSummary, len(rows))
	for i, r := range rows {
		out[i] = segmentSummary{r.ID.String(), r.Name, r.Description, safeU64(r.MemberCount)}
	}
	return nil, segmentsOut{out}, nil
}

type traitCond struct {
	Trait string `json:"trait"`
	Op    string `json:"op"`              // eq|neq|contains|gt|lt|exists
	Value string `json:"value,omitempty"` // omit for exists
}

type eventCond struct {
	EventName  string `json:"event_name"`
	MinCount   uint32 `json:"min_count,omitempty"`
	WithinDays uint32 `json:"within_days,omitempty"` // 0 = ever
	DidNot     bool   `json:"did_not,omitempty"`
}

type createSegmentIn struct {
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	TraitConditions []traitCond `json:"trait_conditions,omitempty"`
	EventConditions []eventCond `json:"event_conditions,omitempty"`
}

var traitOps = map[string]segmentv1.TraitOp{
	"eq": segmentv1.TraitOp_TRAIT_OP_EQ, "neq": segmentv1.TraitOp_TRAIT_OP_NEQ,
	"contains": segmentv1.TraitOp_TRAIT_OP_CONTAINS, "gt": segmentv1.TraitOp_TRAIT_OP_GT,
	"lt": segmentv1.TraitOp_TRAIT_OP_LT, "exists": segmentv1.TraitOp_TRAIT_OP_EXISTS,
}

func (s *Server) createSegment(ctx context.Context, _ *mcp.CallToolRequest, in createSegmentIn) (*mcp.CallToolResult, segmentSummary, error) {
	if in.Name == "" || (len(in.TraitConditions) == 0 && len(in.EventConditions) == 0) {
		return nil, segmentSummary{}, fmt.Errorf("name and at least one condition are required")
	}
	def := &segmentv1.SegmentDefinition{}
	for _, tc := range in.TraitConditions {
		op, ok := traitOps[tc.Op]
		if !ok {
			return nil, segmentSummary{}, fmt.Errorf("unknown trait op %q", tc.Op)
		}
		def.TraitConditions = append(def.TraitConditions, &segmentv1.TraitCondition{
			Trait: tc.Trait, Op: op, Value: tc.Value,
		})
	}
	for _, ec := range in.EventConditions {
		def.EventConditions = append(def.EventConditions, &segmentv1.EventCondition{
			EventName: ec.EventName, MinCount: ec.MinCount, WithinDays: ec.WithinDays, Negate: ec.DidNot,
		})
	}
	defJSON, err := protojson.Marshal(def)
	if err != nil {
		return nil, segmentSummary{}, err
	}
	row, err := s.q.CreateSegment(ctx, dbgen.CreateSegmentParams{
		TenantID: s.tenantID, Name: in.Name, Description: in.Description, Definition: defJSON,
	})
	if err != nil {
		return nil, segmentSummary{}, err
	}
	return nil, segmentSummary{row.ID.String(), row.Name, row.Description, 0}, nil
}

type segmentIDIn struct {
	SegmentID string `json:"segment_id"`
}
type countOut struct {
	MemberCount int64 `json:"member_count"`
}

func (s *Server) evaluateSegment(ctx context.Context, _ *mcp.CallToolRequest, in segmentIDIn) (*mcp.CallToolResult, countOut, error) {
	segID, err := uuid.Parse(in.SegmentID)
	if err != nil {
		return nil, countOut{}, fmt.Errorf("invalid segment_id: %w", err)
	}
	seg, err := s.q.GetSegment(ctx, dbgen.GetSegmentParams{TenantID: s.tenantID, ID: segID})
	if err != nil {
		return nil, countOut{}, fmt.Errorf("segment not found")
	}
	n, err := s.eval.Evaluate(ctx, seg)
	if err != nil {
		return nil, countOut{}, err
	}
	return nil, countOut{n}, nil
}

type limitIn struct {
	Limit int32 `json:"limit,omitempty"`
}
type profileSummary struct {
	UserID     string          `json:"user_id"`
	Traits     json.RawMessage `json:"traits"`
	EventCount int64           `json:"event_count"`
}

type profilesOut struct {
	Profiles []profileSummary `json:"profiles"`
}

func (s *Server) listProfiles(ctx context.Context, _ *mcp.CallToolRequest, in limitIn) (*mcp.CallToolResult, profilesOut, error) {
	rows, err := s.q.ListProfiles(ctx, dbgen.ListProfilesParams{
		TenantID: s.tenantID, Limit: clampLimit(in.Limit), Offset: 0,
	})
	if err != nil {
		return nil, profilesOut{}, err
	}
	out := make([]profileSummary, len(rows))
	for i, r := range rows {
		out[i] = profileSummary{r.UserID, r.Traits, r.EventCount}
	}
	return nil, profilesOut{out}, nil
}

type campaignSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Channel string `json:"channel"`
	Trigger string `json:"trigger"`
}

type campaignsOut struct {
	Campaigns []campaignSummary `json:"campaigns"`
}

func (s *Server) listCampaigns(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, campaignsOut, error) {
	rows, err := s.q.ListCampaigns(ctx, s.tenantID)
	if err != nil {
		return nil, campaignsOut{}, err
	}
	out := make([]campaignSummary, len(rows))
	for i, c := range rows {
		out[i] = campaignSummary{c.ID.String(), c.Name, c.Status, c.Channel, c.Trigger}
	}
	return nil, campaignsOut{out}, nil
}

type createCampaignIn struct {
	Name          string `json:"name"`
	SegmentID     string `json:"segment_id"`
	Trigger       string `json:"trigger"` // enter|exit
	Channel       string `json:"channel"` // email|sms|telegram|webhook
	Subject       string `json:"subject,omitempty"`
	Body          string `json:"body"`
	CooldownHours int32  `json:"cooldown_hours,omitempty"`
}

func (s *Server) createCampaign(ctx context.Context, _ *mcp.CallToolRequest, in createCampaignIn) (*mcp.CallToolResult, campaignSummary, error) {
	segID, err := uuid.Parse(in.SegmentID)
	if err != nil {
		return nil, campaignSummary{}, fmt.Errorf("invalid segment_id: %w", err)
	}
	if in.Name == "" || in.Body == "" {
		return nil, campaignSummary{}, fmt.Errorf("name and body are required")
	}
	trigger := in.Trigger
	if trigger != "enter" && trigger != "exit" {
		return nil, campaignSummary{}, fmt.Errorf("trigger must be enter or exit")
	}
	cooldown := in.CooldownHours
	if cooldown == 0 {
		cooldown = 24
	}
	row, err := s.q.CreateCampaign(ctx, dbgen.CreateCampaignParams{
		TenantID: s.tenantID, Name: in.Name, SegmentID: segID, Trigger: trigger,
		Channel: in.Channel, Config: []byte("{}"), Subject: in.Subject, Body: in.Body,
		CooldownHours: cooldown, Variants: []byte("[]"),
	})
	if err != nil {
		return nil, campaignSummary{}, err
	}
	return nil, campaignSummary{row.ID.String(), row.Name, row.Status, row.Channel, row.Trigger}, nil
}

type campaignIDIn struct {
	CampaignID string `json:"campaign_id"`
}
type okOut struct {
	OK bool `json:"ok"`
}

func (s *Server) pauseCampaign(ctx context.Context, _ *mcp.CallToolRequest, in campaignIDIn) (*mcp.CallToolResult, okOut, error) {
	campID, err := uuid.Parse(in.CampaignID)
	if err != nil {
		return nil, okOut{}, fmt.Errorf("invalid campaign_id: %w", err)
	}
	n, err := s.q.SetCampaignStatus(ctx, dbgen.SetCampaignStatusParams{
		TenantID: s.tenantID, ID: campID, Status: "paused",
	})
	if err != nil {
		return nil, okOut{}, err
	}
	return nil, okOut{n > 0}, nil
}

type deliverySummary struct {
	Campaign string `json:"campaign"`
	UserID   string `json:"user_id"`
	Status   string `json:"status"`
	Detail   string `json:"detail"`
}

type deliveriesOut struct {
	Deliveries []deliverySummary `json:"deliveries"`
}

func (s *Server) deliveries(ctx context.Context, _ *mcp.CallToolRequest, in limitIn) (*mcp.CallToolResult, deliveriesOut, error) {
	rows, err := s.q.ListDeliveriesByTenant(ctx, dbgen.ListDeliveriesByTenantParams{
		TenantID: s.tenantID, Limit: clampLimit(in.Limit), Offset: 0,
	})
	if err != nil {
		return nil, deliveriesOut{}, err
	}
	out := make([]deliverySummary, len(rows))
	for i, d := range rows {
		out[i] = deliverySummary{d.CampaignName, d.UserID, d.Status, d.Detail}
	}
	return nil, deliveriesOut{out}, nil
}

type funnelIn struct {
	Steps []string `json:"steps"`
}
type funnelStepOut struct {
	EventName  string  `json:"event_name"`
	Users      uint64  `json:"users"`
	Conversion float64 `json:"conversion"`
}

type funnelOut struct {
	Steps []funnelStepOut `json:"steps"`
}

func (s *Server) funnel(ctx context.Context, _ *mcp.CallToolRequest, in funnelIn) (*mcp.CallToolResult, funnelOut, error) {
	steps, err := s.analytics.Funnel(ctx, s.tenantID.String(), in.Steps, 0, 0)
	if err != nil {
		return nil, funnelOut{}, err
	}
	var first uint64
	out := make([]funnelStepOut, len(steps))
	for i, st := range steps {
		if i == 0 {
			first = st.Users
		}
		conv := 0.0
		if first > 0 {
			conv = float64(st.Users) / float64(first)
		}
		out[i] = funnelStepOut{st.EventName, st.Users, conv}
	}
	return nil, funnelOut{out}, nil
}

type cohortOut struct {
	Date     string   `json:"date"`
	Size     uint64   `json:"size"`
	Retained []uint64 `json:"retained"`
}

type retentionOut struct {
	Cohorts []cohortOut `json:"cohorts"`
}

func (s *Server) retention(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, retentionOut, error) {
	cohorts, err := s.analytics.Retention(ctx, s.tenantID.String(), 0, 0)
	if err != nil {
		return nil, retentionOut{}, err
	}
	out := make([]cohortOut, len(cohorts))
	for i, c := range cohorts {
		out[i] = cohortOut{c.Date.Format("2006-01-02"), c.Size, c.Retained}
	}
	return nil, retentionOut{out}, nil
}

func clampLimit(n int32) int32 {
	if n <= 0 {
		return 25
	}
	if n > 200 {
		return 200
	}
	return n
}

func safeU64(n int64) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}
