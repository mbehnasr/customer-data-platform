// Package traits recomputes computed traits: per-user rollups over event history
// (count/sum/min/max of a numeric property) aggregated in ClickHouse and merged
// into profiles.traits, where segments can filter on them like any other trait.
package traits

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Computer recomputes computed-trait values.
type Computer struct {
	pool     *pgxpool.Pool
	ch       driver.Conn
	computed metric.Int64Counter
}

// New builds a computer over the control-plane pool and a ClickHouse connection.
func New(pool *pgxpool.Pool, ch driver.Conn) *Computer {
	computed, _ := otel.Meter("cdp/traits").Int64Counter(
		"cdp.traits.computed",
		metric.WithDescription("Computed-trait refresh runs"),
	)
	return &Computer{pool: pool, ch: ch, computed: computed}
}

// ComputeAll refreshes every definition, logging failures without stopping the sweep.
func (c *Computer) ComputeAll(ctx context.Context) {
	defs, err := dbgen.New(c.pool).ListAllComputedTraits(ctx)
	if err != nil {
		slog.Error("list computed traits", "err", err)
		return
	}
	for _, def := range defs {
		users, err := c.Compute(ctx, def)
		if err != nil {
			slog.Error("compute trait", "trait", def.Name, "tenant", def.TenantID, "err", err)
			continue
		}
		slog.Info("computed trait refreshed", "trait", def.Name, "tenant", def.TenantID, "users", users)
	}
}

// Compute aggregates one definition in ClickHouse and merges the values into
// profiles.traits, returning how many profiles were updated. Users with no
// matching events keep their previous value (stale until their next match).
func (c *Computer) Compute(ctx context.Context, def dbgen.ComputedTrait) (int64, error) {
	agg, err := aggExpr(def)
	if err != nil {
		return 0, err
	}
	q := "SELECT user_id, " + agg + ` AS val FROM events
		WHERE tenant_id = ? AND name = ? AND user_id != ''`
	args := []any{def.TenantID.String(), def.EventName}
	if def.WindowDays > 0 {
		q += " AND received_at >= now() - toIntervalDay(?)"
		args = append(args, def.WindowDays)
	}
	q += " GROUP BY user_id"

	rows, err := c.ch.Query(ctx, q, args...)
	if err != nil {
		return 0, fmt.Errorf("aggregate %q: %w", def.Name, err)
	}
	defer func() { _ = rows.Close() }()

	var users []string
	var values []float64
	for rows.Next() {
		var u string
		var v float64
		if err := rows.Scan(&u, &v); err != nil {
			return 0, fmt.Errorf("scan aggregate: %w", err)
		}
		users = append(users, u)
		values = append(values, v)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(users) == 0 {
		return 0, nil
	}

	// Merge values into profile traits in one statement via unnested arrays.
	tag, err := c.pool.Exec(
		ctx, `
		UPDATE profiles p
		SET traits = p.traits || jsonb_build_object($1::text, v.val)
		FROM (SELECT unnest($2::text[]) AS user_id, unnest($3::float8[]) AS val) v
		WHERE p.tenant_id = $4 AND p.user_id = v.user_id`,
		def.Name, users, values, def.TenantID,
	)
	if err != nil {
		return 0, fmt.Errorf("merge trait %q into profiles: %w", def.Name, err)
	}
	c.computed.Add(ctx, 1)
	return tag.RowsAffected(), nil
}

// aggExpr maps a definition to a ClickHouse aggregate over the JSON properties
// column. The property name is embedded as a quoted SQL string literal because
// ClickHouse cannot parameterize inside JSONExtract* here; quoteCH prevents
// breaking out of the literal.
func aggExpr(def dbgen.ComputedTrait) (string, error) {
	prop := "JSONExtractFloat(properties, '" + quoteCH(def.Property) + "')"
	switch def.Aggregation {
	case "count":
		return "toFloat64(count())", nil
	case "sum":
		return "sum(" + prop + ")", nil
	case "min":
		return "min(" + prop + ")", nil
	case "max":
		return "max(" + prop + ")", nil
	default:
		return "", fmt.Errorf("trait %q: unsupported aggregation %q", def.Name, def.Aggregation)
	}
}

// quoteCH escapes a string for embedding in a single-quoted ClickHouse literal.
func quoteCH(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '\'' || r == '\\' {
			out = append(out, '\\')
		}
		out = append(out, r)
	}
	return string(out)
}
