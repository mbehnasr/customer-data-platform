package processor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// Consumer reads event envelopes from Redpanda and hands batches to the Pipeline.
// It commits offsets only after a batch is processed successfully, giving
// at-least-once delivery (dedup at the gateway makes the path effectively idempotent).
type Consumer struct {
	client   *kgo.Client
	pipeline *Pipeline
}

// NewConsumer joins the consumer group and subscribes to topic.
func NewConsumer(brokers []string, group, topic string, pipeline *Pipeline) (*Consumer, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka consumer: %w", err)
	}
	return &Consumer{client: cl, pipeline: pipeline}, nil
}

// Run polls and processes until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		fetches := c.client.PollFetches(ctx)
		if fetches.IsClientClosed() {
			return nil
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			for _, e := range errs {
				if errors.Is(e.Err, context.Canceled) {
					return nil
				}
				slog.Error("fetch error", "topic", e.Topic, "err", e.Err)
			}
			continue
		}

		batch := make([]event.Envelope, 0, fetches.NumRecords())
		records := make([]*kgo.Record, 0, fetches.NumRecords())
		fetches.EachRecord(func(r *kgo.Record) {
			var env event.Envelope
			if err := json.Unmarshal(r.Value, &env); err != nil {
				// Malformed record: drop it (a dead-letter topic is a future refinement).
				slog.Error("skip undecodable record", "offset", r.Offset, "err", err)
				return
			}
			batch = append(batch, env)
			records = append(records, r)
		})
		if len(batch) == 0 {
			continue
		}

		if err := c.pipeline.Process(ctx, batch); err != nil {
			// Do not commit: the batch is redelivered and retried.
			slog.Error("process batch failed; not committing", "size", len(batch), "err", err)
			continue
		}
		if err := c.client.CommitRecords(ctx, records...); err != nil {
			slog.Error("commit failed", "err", err)
		}
	}
}

// Close closes the underlying client.
func (c *Consumer) Close() { c.client.Close() }
