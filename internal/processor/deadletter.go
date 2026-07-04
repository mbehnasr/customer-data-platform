package processor

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

// TopicEventsDLQ is the default dead-letter topic. Poison records are copied here
// verbatim (same key and value) with the failure reason and source coordinates in
// headers, so they can be inspected and replayed.
const TopicEventsDLQ = "events.dlq"

// errPermanent marks a failure that can never succeed on redelivery.
var errPermanent = errors.New("permanent failure")

// permanent wraps err so isPermanent recognises it.
func permanent(err error) error { return fmt.Errorf("%w: %w", errPermanent, err) }

// isPermanent reports whether retrying err is pointless: failures explicitly marked
// permanent, plus Postgres data (class 22) and integrity (class 23) errors — e.g. a
// foreign-key violation for an event whose tenant has been deleted.
func isPermanent(err error) bool {
	if errors.Is(err, errPermanent) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && len(pgErr.Code) >= 2 {
		class := pgErr.Code[:2]
		return class == "22" || class == "23"
	}
	return false
}

// DeadLetterer republishes poison records to the dead-letter topic.
type DeadLetterer struct {
	client *kgo.Client
	topic  string
	count  metric.Int64Counter
}

// NewDeadLetterer produces to topic over an existing Kafka client.
func NewDeadLetterer(client *kgo.Client, topic string) *DeadLetterer {
	count, _ := otel.Meter("cdp/processor").Int64Counter(
		"cdp.events.deadlettered",
		metric.WithDescription("Events routed to the dead-letter topic"),
	)
	return &DeadLetterer{client: client, topic: topic, count: count}
}

// Send copies the original record to the DLQ, preserving key and value.
func (d *DeadLetterer) Send(ctx context.Context, orig *kgo.Record, reason string) error {
	rec := &kgo.Record{
		Topic: d.topic,
		Key:   orig.Key,
		Value: orig.Value,
		Headers: []kgo.RecordHeader{
			{Key: "dlq-reason", Value: []byte(reason)},
			{Key: "dlq-source-topic", Value: []byte(orig.Topic)},
			{Key: "dlq-source-partition", Value: []byte(strconv.FormatInt(int64(orig.Partition), 10))},
			{Key: "dlq-source-offset", Value: []byte(strconv.FormatInt(orig.Offset, 10))},
		},
	}
	if err := d.client.ProduceSync(ctx, rec).FirstErr(); err != nil {
		return fmt.Errorf("produce dead letter: %w", err)
	}
	d.count.Add(ctx, 1)
	return nil
}
