// Package controlplane implements the cdp.admin.v1.AdminService: managing tenants,
// sources, and API keys, and exposing the event schema catalog and ingestion health
// to the ops console. It is backed by the Postgres control-plane schema via sqlc.
package controlplane

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	adminv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1/adminv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/apikey"
	"github.com/mbehnasr/customer-data-platform/internal/auth"
	"github.com/mbehnasr/customer-data-platform/internal/license"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// AdminHandler implements adminv1connect.AdminServiceHandler.
type AdminHandler struct {
	q   *dbgen.Queries
	lic *license.License // gates the MCP token RPCs
}

// compile-time check that AdminHandler satisfies the generated interface.
var _ adminv1connect.AdminServiceHandler = (*AdminHandler)(nil)

// NewAdminHandler builds the handler over a Postgres connection pool.
func NewAdminHandler(pool *pgxpool.Pool, lic *license.License) *AdminHandler {
	return &AdminHandler{q: dbgen.New(pool), lic: lic}
}

// CreateTenant creates a new tenant (workspace).
func (h *AdminHandler) CreateTenant(
	ctx context.Context, req *connect.Request[adminv1.CreateTenantRequest],
) (*connect.Response[adminv1.CreateTenantResponse], error) {
	msg := req.Msg
	if msg.GetName() == "" || msg.GetSlug() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name and slug are required"))
	}
	plan := msg.GetPlan()
	if plan == "" {
		plan = "free"
	}
	t, err := h.q.CreateTenant(ctx, dbgen.CreateTenantParams{
		Name: msg.GetName(),
		Slug: msg.GetSlug(),
		Plan: plan,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create tenant: %w", err))
	}
	return connect.NewResponse(&adminv1.CreateTenantResponse{Tenant: toTenantPB(t)}), nil
}

// ListTenants returns all tenants.
func (h *AdminHandler) ListTenants(
	ctx context.Context, _ *connect.Request[adminv1.ListTenantsRequest],
) (*connect.Response[adminv1.ListTenantsResponse], error) {
	rows, err := h.q.ListTenants(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list tenants: %w", err))
	}
	out := make([]*adminv1.Tenant, len(rows))
	for i, t := range rows {
		out[i] = toTenantPB(t)
	}
	return connect.NewResponse(&adminv1.ListTenantsResponse{Tenants: out}), nil
}

// CreateSource registers a new ingestion source for a tenant.
func (h *AdminHandler) CreateSource(
	ctx context.Context, req *connect.Request[adminv1.CreateSourceRequest],
) (*connect.Response[adminv1.CreateSourceResponse], error) {
	msg := req.Msg
	tenantID, err := uuid.Parse(msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if msg.GetName() == "" || msg.GetKind() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name and kind are required"))
	}
	s, err := h.q.CreateSource(ctx, dbgen.CreateSourceParams{
		TenantID: tenantID,
		Name:     msg.GetName(),
		Kind:     msg.GetKind(),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create source: %w", err))
	}
	return connect.NewResponse(&adminv1.CreateSourceResponse{Source: toSourcePB(s)}), nil
}

// ListSources returns the sources for a tenant.
func (h *AdminHandler) ListSources(
	ctx context.Context, req *connect.Request[adminv1.ListSourcesRequest],
) (*connect.Response[adminv1.ListSourcesResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListSourcesByTenant(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list sources: %w", err))
	}
	out := make([]*adminv1.Source, len(rows))
	for i, s := range rows {
		out[i] = toSourcePB(s)
	}
	return connect.NewResponse(&adminv1.ListSourcesResponse{Sources: out}), nil
}

// CreateApiKey mints an API key for a source; the secret is returned only once.
func (h *AdminHandler) CreateApiKey(
	ctx context.Context, req *connect.Request[adminv1.CreateApiKeyRequest],
) (*connect.Response[adminv1.CreateApiKeyResponse], error) {
	sourceID, err := uuid.Parse(req.Msg.GetSourceId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid source_id: %w", err))
	}
	// Resolve the source to validate it exists and to inherit its tenant.
	src, err := h.q.GetSource(ctx, sourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("source not found: %w", err))
	}
	// CreateApiKeyRequest carries no tenant_id, so the tenant-scope interceptor
	// exempts it; enforce here against the resolved source's tenant instead.
	if p, ok := auth.PrincipalFromContext(ctx); ok && p.Kind == auth.KindTenantUser && src.TenantID != p.TenantID {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("this workspace cannot mint keys for the requested source"))
	}
	gen, err := apikey.Generate()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("generate key: %w", err))
	}
	row, err := h.q.CreateAPIKey(ctx, dbgen.CreateAPIKeyParams{
		TenantID:   src.TenantID,
		SourceID:   sourceID,
		Prefix:     gen.Prefix,
		SecretHash: gen.SecretHash,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("store key: %w", err))
	}
	return connect.NewResponse(&adminv1.CreateApiKeyResponse{
		ApiKey: &adminv1.ApiKey{
			Id:        row.ID.String(),
			SourceId:  row.SourceID.String(),
			Prefix:    row.Prefix,
			Secret:    gen.Full, // the full usable key, returned exactly once
			CreatedAt: tspb(row.CreatedAt),
		},
	}), nil
}

// ListEventSchemas returns the event catalog (schemas + properties) for a tenant.
func (h *AdminHandler) ListEventSchemas(
	ctx context.Context, req *connect.Request[adminv1.ListEventSchemasRequest],
) (*connect.Response[adminv1.ListEventSchemasResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	schemas, err := h.q.ListEventSchemas(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list event schemas: %w", err))
	}
	out := make([]*adminv1.EventSchema, len(schemas))
	for i, s := range schemas {
		props, err := h.q.ListEventProperties(ctx, s.ID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list event properties: %w", err))
		}
		pbProps := make([]*adminv1.PropertySchema, len(props))
		for j, p := range props {
			pbProps[j] = &adminv1.PropertySchema{Name: p.Name, Type: p.ValueType}
		}
		out[i] = &adminv1.EventSchema{
			EventName:  s.EventName,
			Properties: pbProps,
			SeenCount:  safeUint64(s.SeenCount),
			FirstSeen:  tspb(s.FirstSeen),
			LastSeen:   tspb(s.LastSeen),
		}
	}
	return connect.NewResponse(&adminv1.ListEventSchemasResponse{Schemas: out}), nil
}

// ListProfiles pages through a tenant's unified profiles, most recently active first.
func (h *AdminHandler) ListProfiles(
	ctx context.Context, req *connect.Request[adminv1.ListProfilesRequest],
) (*connect.Response[adminv1.ListProfilesResponse], error) {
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
	// A search matches the user id or any trait value, so an operator can find
	// someone by id, email, or plan without knowing which field holds it. Both
	// branches stay tenant-scoped.
	var rows []dbgen.Profile
	var total int64
	if search := strings.TrimSpace(req.Msg.GetSearch()); search != "" {
		rows, err = h.q.SearchProfiles(ctx, dbgen.SearchProfilesParams{
			TenantID: tenantID,
			Search:   search,
			Limit:    int32(limit),  //nolint:gosec // clamped to <= 200 above
			Offset:   int32(offset), //nolint:gosec // clamped to <= MaxInt32 above
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("search profiles: %w", err))
		}
		total, err = h.q.CountSearchProfiles(ctx, dbgen.CountSearchProfilesParams{
			TenantID: tenantID,
			Search:   search,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("count profiles: %w", err))
		}
	} else {
		rows, err = h.q.ListProfiles(ctx, dbgen.ListProfilesParams{
			TenantID: tenantID,
			Limit:    int32(limit),  //nolint:gosec // clamped to <= 200 above
			Offset:   int32(offset), //nolint:gosec // clamped to <= MaxInt32 above
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list profiles: %w", err))
		}
		total, err = h.q.CountProfiles(ctx, tenantID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("count profiles: %w", err))
		}
	}
	out := make([]*adminv1.Profile, len(rows))
	for i, p := range rows {
		out[i] = toProfilePB(p)
	}
	return connect.NewResponse(&adminv1.ListProfilesResponse{Profiles: out, Total: safeUint64(total)}), nil
}

// GetProfile returns one profile plus the anonymous ids linked to it in the
// identity graph.
func (h *AdminHandler) GetProfile(
	ctx context.Context, req *connect.Request[adminv1.GetProfileRequest],
) (*connect.Response[adminv1.GetProfileResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if req.Msg.GetUserId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("user_id is required"))
	}
	row, err := h.q.GetProfile(ctx, dbgen.GetProfileParams{
		TenantID: tenantID,
		UserID:   req.Msg.GetUserId(),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("profile not found: %w", err))
	}
	pb := toProfilePB(row)
	anons, err := h.q.ListAnonymousByUser(ctx, dbgen.ListAnonymousByUserParams{
		TenantID: tenantID,
		UserID:   row.UserID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list linked anonymous ids: %w", err))
	}
	pb.AnonymousIds = anons
	return connect.NewResponse(&adminv1.GetProfileResponse{Profile: pb}), nil
}

// GetIngestionHealth currently returns an empty snapshot. Real metrics arrive with the
// processor + ClickHouse in M1.4 (events/rejects per hour, consumer lag).
func (h *AdminHandler) GetIngestionHealth(
	_ context.Context, req *connect.Request[adminv1.GetIngestionHealthRequest],
) (*connect.Response[adminv1.GetIngestionHealthResponse], error) {
	if _, err := uuid.Parse(req.Msg.GetTenantId()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	return connect.NewResponse(&adminv1.GetIngestionHealthResponse{}), nil
}

// ListAuditLog returns recent mutating actions, newest first. Tenant users are
// scoped to their own tenant by the tenant-scope interceptor; operators may pass
// an empty tenant_id to see every tenant's actions.
func (h *AdminHandler) ListAuditLog(
	ctx context.Context, req *connect.Request[adminv1.ListAuditLogRequest],
) (*connect.Response[adminv1.ListAuditLogResponse], error) {
	var tenantID pgtype.UUID
	if raw := req.Msg.GetTenantId(); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
		}
		tenantID = pgtype.UUID{Bytes: id, Valid: true}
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
	rows, err := h.q.ListAuditLog(ctx, dbgen.ListAuditLogParams{
		TenantID: tenantID,
		Limit:    int32(limit),  //nolint:gosec // clamped to <= 200 above
		Offset:   int32(offset), //nolint:gosec // clamped to <= MaxInt32 above
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list audit log: %w", err))
	}
	out := make([]*adminv1.AuditEntry, len(rows))
	for i, r := range rows {
		out[i] = &adminv1.AuditEntry{
			ActorKind: r.ActorKind,
			Actor:     r.Actor,
			Action:    r.Action,
			Entity:    r.Entity,
			At:        tspb(r.At),
		}
	}
	return connect.NewResponse(&adminv1.ListAuditLogResponse{Entries: out}), nil
}

// --- conversions ---

func toTenantPB(t dbgen.Tenant) *adminv1.Tenant {
	dedicated := ""
	if t.DedicatedCluster != nil {
		dedicated = *t.DedicatedCluster
	}
	return &adminv1.Tenant{
		Id:               t.ID.String(),
		Name:             t.Name,
		Slug:             t.Slug,
		Plan:             t.Plan,
		DedicatedCluster: dedicated,
		CreatedAt:        tspb(t.CreatedAt),
	}
}

func toSourcePB(s dbgen.Source) *adminv1.Source {
	return &adminv1.Source{
		Id:        s.ID.String(),
		TenantId:  s.TenantID.String(),
		Name:      s.Name,
		Kind:      s.Kind,
		CreatedAt: tspb(s.CreatedAt),
	}
}

func toProfilePB(p dbgen.Profile) *adminv1.Profile {
	traits := "{}"
	if len(p.Traits) > 0 {
		traits = string(p.Traits)
	}
	return &adminv1.Profile{
		Id:         p.ID.String(),
		TenantId:   p.TenantID.String(),
		UserId:     p.UserID,
		TraitsJson: traits,
		EventCount: safeUint64(p.EventCount),
		FirstSeen:  tspb(p.FirstSeen),
		LastSeen:   tspb(p.LastSeen),
	}
}

func tspb(t pgtype.Timestamptz) *timestamppb.Timestamp {
	if !t.Valid {
		return nil
	}
	return timestamppb.New(t.Time)
}

// safeUint64 converts a non-negative DB count to uint64.
func safeUint64(n int64) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}
