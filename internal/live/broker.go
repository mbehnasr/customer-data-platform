// Package live streams recently ingested events to console watchers: a tap
// consumes events.raw from the tail (own client, no group, never committing)
// and fans records out to per-tenant SSE subscribers.
package live

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/mbehnasr/customer-data-platform/internal/auth"
)

// Broker fans event payloads out to per-tenant subscribers. Slow subscribers
// drop messages instead of blocking the tap.
type Broker struct {
	mu   sync.Mutex
	subs map[string]map[chan []byte]struct{}
}

// NewBroker builds an empty broker.
func NewBroker() *Broker {
	return &Broker{subs: make(map[string]map[chan []byte]struct{})}
}

// Subscribe registers a watcher for a tenant's events; cancel must be called to
// release it.
func (b *Broker) Subscribe(tenantID string) (<-chan []byte, func()) {
	ch := make(chan []byte, 64)
	b.mu.Lock()
	if b.subs[tenantID] == nil {
		b.subs[tenantID] = make(map[chan []byte]struct{})
	}
	b.subs[tenantID][ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs[tenantID], ch)
		if len(b.subs[tenantID]) == 0 {
			delete(b.subs, tenantID)
		}
		b.mu.Unlock()
	}
}

// Publish delivers payload to the tenant's subscribers, dropping for any whose
// buffer is full.
func (b *Broker) Publish(tenantID string, payload []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs[tenantID] {
		select {
		case ch <- payload:
		default: // slow watcher: drop rather than stall the tap
		}
	}
}

// RunTap consumes topic from the tail and publishes records to the broker until
// ctx is cancelled. Records are keyed by tenant id (see event.Envelope).
func RunTap(ctx context.Context, brokers []string, topic string, b *Broker) error {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()),
	)
	if err != nil {
		return fmt.Errorf("live tap client: %w", err)
	}
	defer cl.Close()
	slog.Info("live event tap started", "topic", topic)
	for {
		if ctx.Err() != nil {
			return nil
		}
		fetches := cl.PollFetches(ctx)
		if fetches.IsClientClosed() {
			return nil
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			for _, e := range errs {
				if errors.Is(e.Err, context.Canceled) {
					return nil
				}
				slog.Error("live tap fetch error", "topic", e.Topic, "err", e.Err)
			}
			continue
		}
		fetches.EachRecord(func(r *kgo.Record) {
			b.Publish(string(r.Key), r.Value)
		})
	}
}

// Handler serves the SSE stream: GET /live/events?tenant_id=<uuid>. Tenant
// users may only subscribe to their own tenant's stream.
func Handler(b *Broker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenantID := r.URL.Query().Get("tenant_id")
		if _, err := uuid.Parse(tenantID); err != nil {
			http.Error(w, "invalid tenant_id", http.StatusBadRequest)
			return
		}
		if p, ok := auth.PrincipalFromContext(r.Context()); ok &&
			p.Kind == auth.KindTenantUser && p.TenantID.String() != tenantID {
			http.Error(w, "forbidden for this workspace", http.StatusForbidden)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		// no-transform stops proxy compression (e.g. the Next.js dev proxy), which
		// would buffer the small frames and stall EventSource clients.
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		// First byte immediately: proxies hold back headers until the body starts,
		// which would delay EventSource onopen until the first event or heartbeat.
		_, _ = fmt.Fprint(w, ": connected\n\n")
		flusher.Flush()

		ch, cancel := b.Subscribe(tenantID)
		defer cancel()
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeat.C:
				if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case payload := <-ch:
				if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})
}
