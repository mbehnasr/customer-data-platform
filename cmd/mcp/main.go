// Command mcp is the CDP Model Context Protocol server. It connects to the same
// Postgres + ClickHouse as the platform and exposes segments, campaigns, and
// analytics as MCP tools over stdio, scoped to the tenant that owns CDP_MCP_TOKEN.
//
// Example Claude Code .mcp.json:
//
//	{ "mcpServers": { "cdp": {
//	    "command": "cdp-mcp",
//	    "env": { "CDP_MCP_TOKEN": "cdpmcp_…", "DATABASE_URL": "…", "CLICKHOUSE_DSN": "…" }
//	}}}
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mbehnasr/customer-data-platform/internal/license"
	"github.com/mbehnasr/customer-data-platform/internal/mcp"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	// Logs go to stderr; stdout is the MCP protocol channel.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("mcp exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	chDSN := os.Getenv("CLICKHOUSE_DSN")
	token := os.Getenv("CDP_MCP_TOKEN")
	if dsn == "" || chDSN == "" || token == "" {
		return errors.New("DATABASE_URL, CLICKHOUSE_DSN, and CDP_MCP_TOKEN are required")
	}
	ctx := context.Background()

	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	ch, err := storage.NewClickHouse(ctx, chDSN)
	if err != nil {
		return fmt.Errorf("connect clickhouse: %w", err)
	}
	defer func() { _ = ch.Close() }()

	// MCP is a licensed feature.
	pubKey, err := license.PublicKey(envOr("LICENSE_PUBLIC_KEY", license.DefaultPublicKey))
	if err != nil {
		return fmt.Errorf("license public key: %w", err)
	}
	lic, err := license.Load(os.Getenv("LICENSE_FILE"), pubKey)
	if err != nil {
		return fmt.Errorf("load license: %w", err)
	}
	if !lic.Enabled(license.FeatureMCP) {
		return errors.New("the MCP feature is not licensed for this deployment")
	}

	tenantID, err := mcp.ResolveTenant(ctx, pool, token)
	if err != nil {
		return err
	}
	slog.Info("cdp mcp server ready", "tenant", tenantID)

	srv := mcp.New(pool, ch, tenantID).MCPServer()
	return srv.Run(ctx, &mcpsdk.StdioTransport{})
}
