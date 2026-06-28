package gateway

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// TopicEventsRaw is the topic raw ingested events are produced to.
const TopicEventsRaw = "events.raw"

// Producer publishes event envelopes to Redpanda/Kafka.
type Producer struct {
	client *kgo.Client
	topic  string
}

// NewProducer connects to the given brokers and produces to topic.
func NewProducer(brokers []string, topic string) (*Producer, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka client: %w", err)
	}
	return &Producer{client: cl, topic: topic}, nil
}

// Produce synchronously writes one envelope, keyed by tenant id.
func (p *Producer) Produce(ctx context.Context, env event.Envelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	rec := &kgo.Record{
		Topic: p.topic,
		Key:   []byte(env.TenantID),
		Value: payload,
	}
	if err := p.client.ProduceSync(ctx, rec).FirstErr(); err != nil {
		return fmt.Errorf("produce: %w", err)
	}
	return nil
}

// Close flushes and closes the underlying client.
func (p *Producer) Close() { p.client.Close() }
