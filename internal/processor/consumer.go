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
// Poison messages — undecodable records or events that fail permanently — are
// republished to the dead-letter topic instead of blocking the partition.
type Consumer struct {
	client   *kgo.Client
	pipeline *Pipeline
	dlq      *DeadLetterer
}

// poisonRecord pairs an unprocessable record with why it failed.
type poisonRecord struct {
	rec    *kgo.Record
	reason string
}

// NewConsumer joins the consumer group and subscribes to topic; poison messages are
// produced to dlqTopic over the same connection.
func NewConsumer(brokers []string, group, topic, dlqTopic string, pipeline *Pipeline) (*Consumer, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		kgo.AllowAutoTopicCreation(), // for the dead-letter topic
	)
	if err != nil {
		return nil, fmt.Errorf("kafka consumer: %w", err)
	}
	return &Consumer{client: cl, pipeline: pipeline, dlq: NewDeadLetterer(cl, dlqTopic)}, nil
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

		var (
			batch   []event.Envelope // decoded envelopes; batch[i] came from records[i]
			records []*kgo.Record
			all     []*kgo.Record // every fetched record, for the offset commit
			poison  []poisonRecord
		)
		fetches.EachRecord(func(r *kgo.Record) {
			all = append(all, r)
			var env event.Envelope
			if err := json.Unmarshal(r.Value, &env); err != nil {
				poison = append(poison, poisonRecord{rec: r, reason: "undecodable envelope: " + err.Error()})
				return
			}
			batch = append(batch, env)
			records = append(records, r)
		})
		if len(all) == 0 {
			continue
		}

		if len(batch) > 0 {
			dead, err := c.pipeline.Process(ctx, batch)
			if err != nil {
				// Transient failure: do not commit, the batch is redelivered and retried.
				slog.Error("process batch failed; not committing", "size", len(batch), "err", err)
				continue
			}
			for _, d := range dead {
				poison = append(poison, poisonRecord{rec: records[d.Index], reason: d.Reason})
			}
		}
		if !c.deadLetter(ctx, poison) {
			continue // DLQ unavailable: retry the whole batch rather than lose records
		}
		if err := c.client.CommitRecords(ctx, all...); err != nil {
			slog.Error("commit failed", "err", err)
		}
	}
}

// deadLetter republishes poison records; false means a publish failed and offsets
// must not be committed.
func (c *Consumer) deadLetter(ctx context.Context, poison []poisonRecord) bool {
	for _, p := range poison {
		if err := c.dlq.Send(ctx, p.rec, p.reason); err != nil {
			slog.Error("dead-letter publish failed; not committing",
				"partition", p.rec.Partition, "offset", p.rec.Offset, "err", err)
			return false
		}
		slog.Warn("event dead-lettered",
			"partition", p.rec.Partition, "offset", p.rec.Offset, "reason", p.reason)
	}
	return true
}

// Close closes the underlying client.
func (c *Consumer) Close() { c.client.Close() }
