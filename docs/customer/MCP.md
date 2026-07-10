# Connect Claude to your CDP (MCP)

The CDP ships a [Model Context Protocol](https://modelcontextprotocol.io) server
so your marketing team can drive the platform from an AI assistant with zero
custom integration. Ask Claude things like:

> *"Create a win-back campaign: users who haven't visited in 30 days get an email
> offering 10% off, max once a week."*

…and Claude uses the CDP tools to create the segment, attach the campaign, and
report back — scoped to your workspace only.

## Requirements

- A deployment licensed for the `mcp` feature (see [INSTALL.md](INSTALL.md) §3).
- Network access from the machine running the assistant to your Postgres and
  ClickHouse (the MCP server talks to them directly), or run it next to the
  platform and expose it via your MCP-capable gateway.
- An **MCP token** for your workspace, minted in the console under
  **Settings → AI assistant access (MCP)** (shown once; revoke there any time).
  Tokens are per-tenant: every tool call is automatically scoped to the workspace
  that owns the token — the tenant is never a tool argument, so a session cannot
  touch another workspace.

## Setup (Claude Code / Claude Desktop)

Add the server to `.mcp.json` (Claude Code) or your Claude Desktop MCP config:

```json
{
  "mcpServers": {
    "cdp": {
      "command": "cdp-mcp",
      "env": {
        "CDP_MCP_TOKEN": "cdpmcp_…",
        "DATABASE_URL": "postgres://…/cdp",
        "CLICKHOUSE_DSN": "clickhouse://…/cdp",
        "LICENSE_FILE": "/etc/cdp/license/license.json"
      }
    }
  }
}
```

`cdp-mcp` is the `cmd/mcp` binary from the release images. Logs go to stderr;
stdout carries the protocol.

## Available tools

| Tool | What it does |
|---|---|
| `list_segments` | Segments with member counts |
| `create_segment` | New audience from trait + behavior conditions |
| `evaluate_segment` | Recompute membership now, return the count |
| `list_profiles` | Recent unified profiles (traits + activity) |
| `list_campaigns` | Campaigns and their status |
| `create_campaign` | Campaign on segment enter/exit (email/SMS/Telegram/webhook, templated body, cooldown) |
| `pause_campaign` | Stop a campaign from firing |
| `campaign_deliveries` | Recent sends (sent/failed/skipped) |
| `funnel` | Ordered conversion funnel over event steps |
| `retention` | Daily first-seen cohort retention |

## Example prompts for the marketing team

- "Which of our segments is biggest right now?"
- "Build a segment of pro-plan users who added to cart but didn't purchase in 7
  days, then create an email campaign nudging them, once per 48 hours."
- "Show the funnel from `page_viewed` to `purchase` and tell me where we lose people."
- "Pause the Big spender webhook campaign."
- "How is retention trending for users who signed up this week?"

## Security notes

- The token is stored hashed (SHA-256) server-side; treat the plaintext like a
  password and rotate by minting a new token.
- Campaign messages still go through your configured channel providers and the
  per-user cooldowns — the assistant cannot bypass frequency caps.
- All mutations made via MCP land in the audit log like any console action.
