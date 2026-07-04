package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// Consumer reads segment transitions and hands them to the Engine. It starts at
// the topic tail on first run (historical transitions should not fire campaigns)
// and commits after handling.
type Consumer struct {
	client *kgo.Client
	engine *Engine
}

// NewConsumer joins the worker group on the transitions topic.
func NewConsumer(brokers []string, group, topic string, engine *Engine) (*Consumer, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()),
		kgo.DisableAutoCommit(),
		kgo.AllowAutoTopicCreation(), // the topic may not exist before first transition
	)
	if err != nil {
		return nil, fmt.Errorf("worker consumer: %w", err)
	}
	return &Consumer{client: cl, engine: engine}, nil
}

// Run polls and handles transitions until ctx is cancelled.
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
				slog.Error("worker fetch error", "topic", e.Topic, "err", e.Err)
			}
			continue
		}
		var records []*kgo.Record
		fetches.EachRecord(func(r *kgo.Record) {
			records = append(records, r)
			var t event.Transition
			if err := json.Unmarshal(r.Value, &t); err != nil {
				slog.Error("skip undecodable transition", "offset", r.Offset, "err", err)
				return
			}
			c.engine.Handle(ctx, t)
		})
		if len(records) == 0 {
			continue
		}
		if err := c.client.CommitRecords(ctx, records...); err != nil {
			slog.Error("worker commit failed", "err", err)
		}
	}
}

// Close closes the underlying client.
func (c *Consumer) Close() { c.client.Close() }
