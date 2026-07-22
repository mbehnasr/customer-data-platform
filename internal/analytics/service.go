// Package analytics answers behavioral questions — funnels and retention —
// directly over the ClickHouse events table.
package analytics

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// Service runs analytics queries over ClickHouse.
type Service struct {
	ch driver.Conn
}

// New builds the service over an open ClickHouse connection.
func New(ch driver.Conn) *Service {
	return &Service{ch: ch}
}

// FunnelStep is one step's result.
type FunnelStep struct {
	EventName string
	Users     uint64
}

// Funnel computes ordered step conversion using windowFunnel: users counted at
// step i performed steps 1..i in order within the window.
func (s *Service) Funnel(
	ctx context.Context, tenantID string, steps []string, windowHours, periodDays uint32,
) ([]FunnelStep, error) {
	if len(steps) < 2 || len(steps) > 8 {
		return nil, fmt.Errorf("funnel needs 2–8 steps, got %d", len(steps))
	}
	if windowHours == 0 {
		windowHours = 24
	}
	if windowHours > 24*90 {
		windowHours = 24 * 90
	}
	if periodDays == 0 {
		periodDays = 30
	}
	if periodDays > 365 {
		periodDays = 365
	}

	conds := make([]string, len(steps))
	args := make([]any, 0, 2*len(steps)+1)
	for i := range steps {
		conds[i] = "name = ?"
		args = append(args, steps[i])
	}
	args = append(args, tenantID)
	in := make([]string, len(steps))
	for i := range steps {
		in[i] = "?"
		args = append(args, steps[i])
	}

	// Window and period are validated integers; ClickHouse cannot parameterize
	// inside the windowFunnel parens or interval literals.
	q := fmt.Sprintf(`SELECT level, count() AS users FROM (
			SELECT user_id, windowFunnel(%d)(toDateTime(received_at), %s) AS level
			FROM events
			WHERE tenant_id = ? AND user_id != ''
			  AND received_at >= now() - toIntervalDay(%d)
			  AND name IN (%s)
			GROUP BY user_id
		)
		WHERE level > 0
		GROUP BY level`,
		int(windowHours)*3600, strings.Join(conds, ", "), periodDays, strings.Join(in, ", "))

	rows, err := s.ch.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("funnel query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byLevel := make(map[uint8]uint64)
	for rows.Next() {
		var level uint8
		var users uint64
		if err := rows.Scan(&level, &users); err != nil {
			return nil, fmt.Errorf("scan funnel: %w", err)
		}
		byLevel[level] = users
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Users at step i = users whose max level is >= i.
	out := make([]FunnelStep, len(steps))
	for i := range steps {
		var total uint64
		for level, users := range byLevel {
			if int(level) >= i+1 {
				total += users
			}
		}
		out[i] = FunnelStep{EventName: steps[i], Users: total}
	}
	return out, nil
}

// Cohort is one retention row: users first seen on Date, and how many of them
// were active on day 0, 1, 2, ...
type Cohort struct {
	Date     time.Time
	Size     uint64
	Retained []uint64
}

// Retention computes daily first-seen cohorts over the lookback period.
func (s *Service) Retention(
	ctx context.Context, tenantID string, days, periodDays uint32,
) ([]Cohort, error) {
	if days == 0 {
		days = 14
	}
	if days > 60 {
		days = 60
	}
	if periodDays == 0 {
		periodDays = 14
	}
	if periodDays > 180 {
		periodDays = 180
	}

	q := fmt.Sprintf(`WITH firsts AS (
			SELECT user_id, min(toDate(received_at)) AS cohort
			FROM events
			WHERE tenant_id = ? AND user_id != ''
			GROUP BY user_id
			HAVING cohort >= today() - %d
		)
		SELECT f.cohort AS cohort, dateDiff('day', f.cohort, toDate(e.received_at)) AS day_n,
		       uniqExact(e.user_id) AS users
		FROM events e
		INNER JOIN firsts f ON e.user_id = f.user_id
		WHERE e.tenant_id = ? AND e.user_id != ''
		GROUP BY cohort, day_n
		HAVING day_n >= 0 AND day_n < %d
		ORDER BY cohort, day_n`, periodDays, days)

	rows, err := s.ch.Query(ctx, q, tenantID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("retention query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byDate := make(map[time.Time]*Cohort)
	var order []time.Time
	for rows.Next() {
		var cohort time.Time
		var dayN int64
		var users uint64
		if err := rows.Scan(&cohort, &dayN, &users); err != nil {
			return nil, fmt.Errorf("scan retention: %w", err)
		}
		c, ok := byDate[cohort]
		if !ok {
			c = &Cohort{Date: cohort, Retained: make([]uint64, days)}
			byDate[cohort] = c
			order = append(order, cohort)
		}
		if dayN >= 0 && dayN < int64(days) {
			c.Retained[dayN] = users
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]Cohort, len(order))
	for i, d := range order {
		c := byDate[d]
		c.Size = c.Retained[0]
		out[i] = *c
	}
	return out, nil
}

// GoalConversions counts how many of the given users emitted the goal event
// at or after since. Used for per-variant campaign stats; the user list is
// capped by the caller.
func (s *Service) GoalConversions(
	ctx context.Context, tenantID, goalEvent string, users []string, since time.Time,
) (uint64, error) {
	if len(users) == 0 || goalEvent == "" {
		return 0, nil
	}
	var out uint64
	err := s.ch.QueryRow(
		ctx, `
		SELECT uniqExact(user_id) FROM events
		WHERE tenant_id = ? AND name = ? AND user_id IN (?) AND received_at >= ?`,
		tenantID, goalEvent, users, since,
	).Scan(&out)
	if err != nil {
		return 0, fmt.Errorf("goal conversions: %w", err)
	}
	return out, nil
}

// MonthUsage is one calendar month's ingested event count.
type MonthUsage struct {
	Month  string // "2026-07"
	Events uint64
}

// MonthlyEventCounts returns per-month event totals for the tenant, oldest
// first, covering the last months calendar months including the current one.
func (s *Service) MonthlyEventCounts(
	ctx context.Context, tenantID string, months int,
) ([]MonthUsage, error) {
	if months <= 0 || months > 24 {
		months = 6
	}
	rows, err := s.ch.Query(ctx, `
		SELECT formatDateTime(toStartOfMonth(received_at), '%Y-%m') AS m, count() AS n
		FROM events
		WHERE tenant_id = ? AND received_at >= subtractMonths(toStartOfMonth(now()), ?)
		GROUP BY m ORDER BY m`,
		tenantID, months-1)
	if err != nil {
		return nil, fmt.Errorf("monthly event counts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []MonthUsage
	for rows.Next() {
		var u MonthUsage
		if err := rows.Scan(&u.Month, &u.Events); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserEvent is one raw event as received, for a single user's timeline.
type UserEvent struct {
	EventID    string
	Name       string
	Type       string
	Properties string
	ReceivedAt time.Time
}

// UserEvents returns a user's most recent events, newest first. This is the
// activity timeline behind a profile — the raw record of what someone did,
// as opposed to the aggregated traits stored on the profile.
func (s *Service) UserEvents(
	ctx context.Context, tenantID, userID string, limit uint32,
) ([]UserEvent, error) {
	if limit == 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.ch.Query(ctx, `
		-- properties is already a JSON String column; toJSONString() would
		-- encode it a second time and the client would parse a string
		-- literal instead of an object.
		SELECT event_id, name, type, properties AS props, received_at
		FROM events
		WHERE tenant_id = ? AND user_id = ?
		ORDER BY received_at DESC
		LIMIT ?`, tenantID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("user events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []UserEvent
	for rows.Next() {
		var e UserEvent
		if err := rows.Scan(&e.EventID, &e.Name, &e.Type, &e.Properties, &e.ReceivedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
