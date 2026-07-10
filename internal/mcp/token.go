package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// TokenPrefix marks CDP MCP tokens.
const TokenPrefix = "cdpmcp_"

// GenerateToken mints an MCP token and returns the token plus its storage hash.
func GenerateToken() (token string, hash []byte, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("token entropy: %w", err)
	}
	token = TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

// ResolveTenant maps an MCP token to its tenant, updating last-used.
func ResolveTenant(ctx context.Context, pool *pgxpool.Pool, token string) (uuid.UUID, error) {
	if token == "" {
		return uuid.Nil, errors.New("MCP token is required")
	}
	sum := sha256.Sum256([]byte(token))
	q := dbgen.New(pool)
	tenantID, err := q.GetTenantByMcpToken(ctx, sum[:])
	if err != nil {
		return uuid.Nil, errors.New("unknown MCP token")
	}
	_ = q.TouchMcpToken(ctx, sum[:])
	return tenantID, nil
}
