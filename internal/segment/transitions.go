package segment

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// TransitionPublisher receives segment enter/exit records as membership changes.
type TransitionPublisher interface {
	PublishTransition(ctx context.Context, t event.Transition) error
}

// KafkaTransitions publishes transitions to Redpanda, keyed by tenant id.
type KafkaTransitions struct {
	client *kgo.Client
	topic  string
}

// NewKafkaTransitions connects its own producer client to brokers.
func NewKafkaTransitions(brokers []string, topic string) (*KafkaTransitions, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		return nil, fmt.Errorf("transitions producer: %w", err)
	}
	return &KafkaTransitions{client: cl, topic: topic}, nil
}

// PublishTransition synchronously writes one transition record.
func (k *KafkaTransitions) PublishTransition(ctx context.Context, t event.Transition) error {
	payload, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("marshal transition: %w", err)
	}
	rec := &kgo.Record{Topic: k.topic, Key: []byte(t.TenantID), Value: payload}
	if err := k.client.ProduceSync(ctx, rec).FirstErr(); err != nil {
		return fmt.Errorf("produce transition: %w", err)
	}
	return nil
}

// Close flushes and closes the producer.
func (k *KafkaTransitions) Close() { k.client.Close() }
