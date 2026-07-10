package controlplane

import (
	"context"
	"errors"
	"fmt"
	"text/template"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	journeyv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/journey/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/journey/v1/journeyv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/journey"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

var (
	journeyTriggerToText = map[journeyv1.Trigger]string{
		journeyv1.Trigger_TRIGGER_ON_ENTER: "enter",
		journeyv1.Trigger_TRIGGER_ON_EXIT:  "exit",
	}
	textToJourneyTrigger = map[string]journeyv1.Trigger{
		"enter": journeyv1.Trigger_TRIGGER_ON_ENTER,
		"exit":  journeyv1.Trigger_TRIGGER_ON_EXIT,
	}
	journeyStatusToText = map[journeyv1.JourneyStatus]string{
		journeyv1.JourneyStatus_JOURNEY_STATUS_ACTIVE: "active",
		journeyv1.JourneyStatus_JOURNEY_STATUS_PAUSED: "paused",
	}
	textToJourneyStatus = map[string]journeyv1.JourneyStatus{
		"active": journeyv1.JourneyStatus_JOURNEY_STATUS_ACTIVE,
		"paused": journeyv1.JourneyStatus_JOURNEY_STATUS_PAUSED,
	}
)

// JourneyHandler implements journeyv1connect.JourneyServiceHandler.
type JourneyHandler struct {
	q *dbgen.Queries
}

var _ journeyv1connect.JourneyServiceHandler = (*JourneyHandler)(nil)

// NewJourneyHandler builds the handler over the control-plane pool.
func NewJourneyHandler(pool *pgxpool.Pool) *JourneyHandler {
	return &JourneyHandler{q: dbgen.New(pool)}
}

// CreateJourney validates and stores a journey. The node graph and every send
// node's templates are checked here so bad journeys fail at creation, not at
// run time.
func (h *JourneyHandler) CreateJourney(
	ctx context.Context, req *connect.Request[journeyv1.CreateJourneyRequest],
) (*connect.Response[journeyv1.CreateJourneyResponse], error) {
	msg := req.Msg
	tenantID, err := uuid.Parse(msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	segmentID, err := uuid.Parse(msg.GetSegmentId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid segment_id: %w", err))
	}
	if msg.GetName() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	trigger, ok := journeyTriggerToText[msg.GetTrigger()]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("trigger is required"))
	}
	def, err := journey.Parse([]byte(msg.GetDefinitionJson()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	for id, n := range def.Nodes {
		if n.Type != journey.NodeSend {
			continue
		}
		if _, terr := template.New("body").Parse(n.Body); terr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				fmt.Errorf("node %q: invalid body template: %w", id, terr))
		}
		if _, terr := template.New("subject").Parse(n.Subject); terr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				fmt.Errorf("node %q: invalid subject template: %w", id, terr))
		}
	}
	// Validate the segment belongs to the tenant.
	if _, err := h.q.GetSegment(ctx, dbgen.GetSegmentParams{TenantID: tenantID, ID: segmentID}); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("segment not found: %w", err))
	}
	row, err := h.q.CreateJourney(ctx, dbgen.CreateJourneyParams{
		TenantID:          tenantID,
		Name:              msg.GetName(),
		SegmentID:         segmentID,
		Trigger:           trigger,
		ExitOnSegmentExit: msg.GetExitOnSegmentExit(),
		Definition:        []byte(msg.GetDefinitionJson()),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create journey: %w", err))
	}
	return connect.NewResponse(&journeyv1.CreateJourneyResponse{Journey: toJourneyPB(row, nil)}), nil
}

// ListJourneys returns a tenant's journeys, newest first, with run counts by state.
func (h *JourneyHandler) ListJourneys(
	ctx context.Context, req *connect.Request[journeyv1.ListJourneysRequest],
) (*connect.Response[journeyv1.ListJourneysResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListJourneys(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list journeys: %w", err))
	}
	counts, err := h.q.JourneyRunCounts(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("journey run counts: %w", err))
	}
	byJourney := map[uuid.UUID]map[string]uint32{}
	for _, c := range counts {
		if byJourney[c.JourneyID] == nil {
			byJourney[c.JourneyID] = map[string]uint32{}
		}
		byJourney[c.JourneyID][c.State] = uint32(min(c.N, int64(1)<<31)) //nolint:gosec // clamped
	}
	out := make([]*journeyv1.Journey, len(rows))
	for i, j := range rows {
		out[i] = toJourneyPB(j, byJourney[j.ID])
	}
	return connect.NewResponse(&journeyv1.ListJourneysResponse{Journeys: out}), nil
}

// SetJourneyStatus pauses or resumes a journey. Pausing stops new entries;
// runs already in flight continue.
func (h *JourneyHandler) SetJourneyStatus(
	ctx context.Context, req *connect.Request[journeyv1.SetJourneyStatusRequest],
) (*connect.Response[journeyv1.SetJourneyStatusResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	journeyID, err := uuid.Parse(req.Msg.GetJourneyId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid journey_id: %w", err))
	}
	status, ok := journeyStatusToText[req.Msg.GetStatus()]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("status is required"))
	}
	n, err := h.q.SetJourneyStatus(ctx, dbgen.SetJourneyStatusParams{
		TenantID: tenantID,
		ID:       journeyID,
		Status:   status,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("set journey status: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("journey not found"))
	}
	return connect.NewResponse(&journeyv1.SetJourneyStatusResponse{}), nil
}

// DeleteJourney removes a journey, its runs, and its delivery log.
func (h *JourneyHandler) DeleteJourney(
	ctx context.Context, req *connect.Request[journeyv1.DeleteJourneyRequest],
) (*connect.Response[journeyv1.DeleteJourneyResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	journeyID, err := uuid.Parse(req.Msg.GetJourneyId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid journey_id: %w", err))
	}
	n, err := h.q.DeleteJourney(ctx, dbgen.DeleteJourneyParams{TenantID: tenantID, ID: journeyID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete journey: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("journey not found"))
	}
	return connect.NewResponse(&journeyv1.DeleteJourneyResponse{}), nil
}

// ListJourneyRuns returns a journey's recent runs, newest first.
func (h *JourneyHandler) ListJourneyRuns(
	ctx context.Context, req *connect.Request[journeyv1.ListJourneyRunsRequest],
) (*connect.Response[journeyv1.ListJourneyRunsResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	journeyID, err := uuid.Parse(req.Msg.GetJourneyId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid journey_id: %w", err))
	}
	limit := req.Msg.GetLimit()
	if limit == 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := h.q.ListJourneyRuns(ctx, dbgen.ListJourneyRunsParams{
		TenantID:  tenantID,
		JourneyID: journeyID,
		Limit:     int32(limit), //nolint:gosec // clamped to <= 200 above
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list journey runs: %w", err))
	}
	out := make([]*journeyv1.JourneyRun, len(rows))
	for i, r := range rows {
		run := &journeyv1.JourneyRun{
			Id:        r.ID.String(),
			JourneyId: r.JourneyID.String(),
			UserId:    r.UserID,
			NodeId:    r.NodeID,
			State:     r.State,
			Detail:    r.Detail,
			EnteredAt: tspb(r.EnteredAt),
			UpdatedAt: tspb(r.UpdatedAt),
		}
		if r.WakeAt.Valid {
			run.WakeAt = tspb(r.WakeAt)
		}
		out[i] = run
	}
	return connect.NewResponse(&journeyv1.ListJourneyRunsResponse{Runs: out}), nil
}

func toJourneyPB(j dbgen.Journey, runCounts map[string]uint32) *journeyv1.Journey {
	return &journeyv1.Journey{
		Id:                j.ID.String(),
		TenantId:          j.TenantID.String(),
		Name:              j.Name,
		SegmentId:         j.SegmentID.String(),
		Trigger:           textToJourneyTrigger[j.Trigger],
		ExitOnSegmentExit: j.ExitOnSegmentExit,
		DefinitionJson:    string(j.Definition),
		Status:            textToJourneyStatus[j.Status],
		CreatedAt:         tspb(j.CreatedAt),
		RunCounts:         runCounts,
	}
}
