package controlplane

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	adminv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/admin/v1"
	"github.com/mbehnasr/customer-data-platform/internal/license"
	"github.com/mbehnasr/customer-data-platform/internal/mcp"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// requireMCP gates the token RPCs on the mcp license feature: without it the
// cdp-mcp binary refuses to start anyway, so minting tokens would only confuse.
func (h *AdminHandler) requireMCP() error {
	if h.lic == nil || !h.lic.Enabled(license.FeatureMCP) {
		return connect.NewError(connect.CodeUnimplemented,
			errors.New(`the "mcp" feature is not licensed for this deployment`))
	}
	return nil
}

// CreateMcpToken mints a workspace-scoped MCP token; the token is returned once.
func (h *AdminHandler) CreateMcpToken(
	ctx context.Context, req *connect.Request[adminv1.CreateMcpTokenRequest],
) (*connect.Response[adminv1.CreateMcpTokenResponse], error) {
	if err := h.requireMCP(); err != nil {
		return nil, err
	}
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	if req.Msg.GetName() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	token, hash, err := mcp.GenerateToken()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("generate token: %w", err))
	}
	row, err := h.q.CreateMcpToken(ctx, dbgen.CreateMcpTokenParams{
		TenantID:  tenantID,
		Name:      req.Msg.GetName(),
		TokenHash: hash,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("store token: %w", err))
	}
	return connect.NewResponse(&adminv1.CreateMcpTokenResponse{
		TokenInfo: &adminv1.McpToken{
			Id:        row.ID.String(),
			Name:      row.Name,
			CreatedAt: tspb(row.CreatedAt),
		},
		Token: token, // shown exactly once
	}), nil
}

// ListMcpTokens returns the workspace's tokens without credentials.
func (h *AdminHandler) ListMcpTokens(
	ctx context.Context, req *connect.Request[adminv1.ListMcpTokensRequest],
) (*connect.Response[adminv1.ListMcpTokensResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	rows, err := h.q.ListMcpTokens(ctx, tenantID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list tokens: %w", err))
	}
	out := make([]*adminv1.McpToken, len(rows))
	for i, r := range rows {
		out[i] = &adminv1.McpToken{
			Id:         r.ID.String(),
			Name:       r.Name,
			CreatedAt:  tspb(r.CreatedAt),
			LastUsedAt: tspb(r.LastUsedAt),
		}
	}
	return connect.NewResponse(&adminv1.ListMcpTokensResponse{Tokens: out}), nil
}

// DeleteMcpToken revokes a token immediately.
func (h *AdminHandler) DeleteMcpToken(
	ctx context.Context, req *connect.Request[adminv1.DeleteMcpTokenRequest],
) (*connect.Response[adminv1.DeleteMcpTokenResponse], error) {
	tenantID, err := uuid.Parse(req.Msg.GetTenantId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid tenant_id: %w", err))
	}
	tokenID, err := uuid.Parse(req.Msg.GetTokenId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid token_id: %w", err))
	}
	n, err := h.q.DeleteMcpToken(ctx, dbgen.DeleteMcpTokenParams{TenantID: tenantID, ID: tokenID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete token: %w", err))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("token not found"))
	}
	return connect.NewResponse(&adminv1.DeleteMcpTokenResponse{}), nil
}
