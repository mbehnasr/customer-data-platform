package gateway_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/gateway"
)

// Produces a record to Redpanda and consumes it back. Skipped unless
// REDPANDA_BROKERS is set (so CI without a broker passes).
func TestProducerRoundTrip(t *testing.T) {
	brokersEnv := os.Getenv("REDPANDA_BROKERS")
	if brokersEnv == "" {
		t.Skip("REDPANDA_BROKERS not set; skipping redpanda integration test")
	}
	brokers := strings.Split(brokersEnv, ",")
	topic := "events.raw.test"

	p, err := gateway.NewProducer(brokers, topic)
	if err != nil {
		t.Fatalf("new producer: %v", err)
	}
	defer p.Close()

	tenant := uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := p.Produce(ctx, event.Envelope{
		Type:       event.TypeTrack,
		TenantID:   tenant,
		EventID:    uuid.NewString(),
		Name:       "test_event",
		ReceivedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("produce: %v", err)
	}

	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		t.Fatalf("consumer: %v", err)
	}
	defer cl.Close()

	var found bool
	deadline := time.Now().Add(10 * time.Second)
	for !found && time.Now().Before(deadline) {
		fetches := cl.PollFetches(ctx)
		if errs := fetches.Errors(); len(errs) > 0 {
			t.Fatalf("fetch: %v", errs)
		}
		fetches.EachRecord(func(r *kgo.Record) {
			if string(r.Key) == tenant {
				found = true
			}
		})
	}
	if !found {
		t.Error("produced record was not consumed back")
	}
}
