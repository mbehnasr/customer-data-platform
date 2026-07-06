package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	channelv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/channel/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/channel/v1/channelv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/channels"
	"github.com/mbehnasr/customer-data-platform/internal/secrets"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

var (
	validChannels = []string{"email", "sms", "telegram", "webhook"}
	validKinds    = map[string][]string{
		"email":    {"smtp", "sendgrid"},
		"sms":      {"twilio", "kavenegar"},
		"telegram": {"telegram_bot"},
		"webhook":  {"generic_webhook"},
	}
)

// ChannelHandler implements channelv1connect.ChannelServiceHandler. Credentials
// are sealed with the secrets box on write and never leave the server.
type ChannelHandler struct {
	pool *pgxpool.Pool
	q    *dbgen.Queries
	box  *secrets.Box // nil = providers disabled (SECRETS_KEY unset)
}

var _ channelv1connect.ChannelServiceHandler = (*ChannelHandler)(nil)

// NewChannelHandler builds the handler; box may be nil, disabling all RPCs.
func NewChannelHandler(pool *pgxpool.Pool, box *secrets.Box) *ChannelHandler {
	return &ChannelHandler{pool: pool, q: dbgen.New(pool), box: box}
}

func (h *ChannelHandler) requireBox() error {
	if h.box == nil {
		return connect.NewError(connect.CodeUnavailable,
			errors.New("channel providers need SECRETS_KEY configured on the control-plane"))
	}
	return nil
}

// CreateProvider validates, seals, and stores a provider configuration.
func (h *ChannelHandler) CreateProvider(
	ctx context.Context, req *connect.Request[channelv1.CreateProviderRequest],
) (*connect.Response[channelv1.CreateProviderResponse], error) {
	if err := h.requireBox(); err != nil {
		return nil, err
	}
	msg := req.Msg
	tenantID, err := uuid.Parse(msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if msg.GetName() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	channel, kind := msg.GetChannel(), msg.GetKind()
	if !slices.Contains(validChannels, channel) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown channel %q", channel))
	}
	if !slices.Contains(validKinds[channel], kind) {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("kind %q is not valid for channel %q (want one of %v)", kind, channel, validKinds[channel]))
	}
	cfg := msg.GetConfigJson()
	if cfg == "" || !json.Valid([]byte(cfg)) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("config_json must be a JSON object"))
	}
	// Building the adapter up front rejects malformed configs at save time.
	if _, err := channels.Build(kind, []byte(cfg)); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	sealed, err := h.box.Seal([]byte(cfg))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("seal config: %w", err))
	}

	// Default handling is transactional: demote the old default, then insert.
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := h.q.WithTx(tx)
	if msg.GetIsDefault() {
		if err := qtx.ClearDefaultChannelProvider(ctx, dbgen.ClearDefaultChannelProviderParams{
			TenantID: tenantID,
			Channel:  channel,
		}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("clear default: %w", err))
		}
	}
	row, err := qtx.CreateChannelProvider(ctx, dbgen.CreateChannelProviderParams{
		TenantID:  tenantID,
		Channel:   channel,
		Kind:      kind,
		Name:      msg.GetName(),
		Config:    sealed,
		IsDefault: msg.GetIsDefault(),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create provider: %w", err))
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&channelv1.CreateProviderResponse{Provider: toProviderPB(row)}), nil
}

// ListProviders returns the tenant's providers without credentials.
func (h *ChannelHandler) ListProviders(
	ctx context.Context, req *connect.Request[channelv1.ListProvidersRequest],
) (*connect.Response[channelv1.ListProvidersResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListChannelProviders(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list providers: %w", err))
	}
	out := make([]*channelv1.Provider, len(rows))
	for i, r := range rows {
		out[i] = toProviderPB(r)
	}
	return connect.NewResponse(&channelv1.ListProvidersResponse{Providers: out}), nil
}

// DeleteProvider removes a provider configuration.
func (h *ChannelHandler) DeleteProvider(
	ctx context.Context, req *connect.Request[channelv1.DeleteProviderRequest],
) (*connect.Response[channelv1.DeleteProviderResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	providerID, err := uuid.Parse(req.Msg.GetProviderId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid provider_id: %w", err))
	}
	n, err := h.q.DeleteChannelProvider(ctx, dbgen.DeleteChannelProviderParams{TenantID: tenantID, ID: providerID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete provider: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("provider not found"))
	}
	return connect.NewResponse(&channelv1.DeleteProviderResponse{}), nil
}

// TestProvider sends a test message through the stored configuration; failures
// come back in-band so the console can show them next to the provider.
func (h *ChannelHandler) TestProvider(
	ctx context.Context, req *connect.Request[channelv1.TestProviderRequest],
) (*connect.Response[channelv1.TestProviderResponse], error) {
	if err := h.requireBox(); err != nil {
		return nil, err
	}
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	providerID, err := uuid.Parse(req.Msg.GetProviderId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid provider_id: %w", err))
	}
	row, err := h.q.GetChannelProvider(ctx, dbgen.GetChannelProviderParams{TenantID: tenantID, ID: providerID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("provider not found: %w", err))
	}
	cfgJSON, err := h.box.Open(row.Config)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	provider, err := channels.Build(row.Kind, cfgJSON)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	sendErr := provider.Send(ctx, channels.Message{
		To:      req.Msg.GetTo(),
		Subject: "CDP test message",
		Body:    fmt.Sprintf("Test message from provider %q — if you can read this, it works.", row.Name),
		Meta:    map[string]any{"test": true},
	})
	if sendErr != nil {
		return connect.NewResponse(&channelv1.TestProviderResponse{Ok: false, Detail: sendErr.Error()}), nil
	}
	return connect.NewResponse(&channelv1.TestProviderResponse{Ok: true}), nil
}

func toProviderPB(p dbgen.ChannelProvider) *channelv1.Provider {
	return &channelv1.Provider{
		Id:        p.ID.String(),
		TenantId:  p.TenantID.String(),
		Channel:   p.Channel,
		Kind:      p.Kind,
		Name:      p.Name,
		IsDefault: p.IsDefault,
		CreatedAt: tspb(p.CreatedAt),
	}
}
