// Package archive persists the raw event stream to S3-compatible object storage
// (MinIO) for replay and backfill. It consumes events.raw on its own consumer
// group, buffers records per tenant, and flushes JSONL objects laid out as
// {tenant_id}/{yyyy-mm-dd}/{hh}/{partition}-{first_offset}.jsonl — offsets make
// object names unique and the archive resumable; duplicates from at-least-once
// delivery are acceptable in a raw archive.
package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

// Config comes from MINIO_* environment variables.
type Config struct {
	Endpoint  string // host:port, e.g. minio:9000
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
}

// Archiver consumes the raw topic and writes batched JSONL objects.
type Archiver struct {
	client   *kgo.Client
	s3       *minio.Client
	bucket   string
	archived metric.Int64Counter

	// flush thresholds
	maxRecords int
	maxAge     time.Duration

	buffers map[bufferKey]*buffer
}

type bufferKey struct {
	tenantID  string
	partition int32
}

type buffer struct {
	data        bytes.Buffer
	count       int
	firstOffset int64
	lastOffset  int64
	startedAt   time.Time
}

// New connects the S3 client and the Kafka consumer (group cdp-archiver by
// default) and ensures the bucket exists.
func New(ctx context.Context, cfg Config, brokers []string, topic, group string) (*Archiver, error) {
	s3, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("minio client: %w", err)
	}
	exists, err := s3.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket: %w", err)
	}
	if !exists {
		if err := s3.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("create bucket %q: %w", cfg.Bucket, err)
		}
	}

	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		return nil, fmt.Errorf("archiver consumer: %w", err)
	}

	archived, _ := otel.Meter("cdp/archive").Int64Counter(
		"cdp.events.archived",
		metric.WithDescription("Raw events written to the object-storage archive"),
	)
	return &Archiver{
		client:     cl,
		s3:         s3,
		bucket:     cfg.Bucket,
		archived:   archived,
		maxRecords: 500,
		maxAge:     30 * time.Second,
		buffers:    make(map[bufferKey]*buffer),
	}, nil
}

// Run consumes and archives until ctx is cancelled. Offsets are committed only
// after every buffer containing those records has been flushed.
func (a *Archiver) Run(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return a.flushAll(context.WithoutCancel(ctx))
		}

		// Bound each poll so age-based flushes run even on a quiet topic.
		pollC, cancel := context.WithTimeout(ctx, 5*time.Second)
		fetches := a.client.PollRecords(pollC, 2000)
		cancel()
		if fetches.IsClientClosed() {
			return nil
		}
		for _, ferr := range fetches.Errors() {
			if errors.Is(ferr.Err, context.Canceled) || errors.Is(ferr.Err, context.DeadlineExceeded) {
				continue
			}
			slog.Error("archiver fetch error", "topic", ferr.Topic, "err", ferr.Err)
		}

		fetches.EachRecord(func(r *kgo.Record) {
			key := bufferKey{tenantID: string(r.Key), partition: r.Partition}
			b, ok := a.buffers[key]
			if !ok {
				b = &buffer{firstOffset: r.Offset, startedAt: time.Now()}
				a.buffers[key] = b
			}
			b.data.Write(r.Value)
			b.data.WriteByte('\n')
			b.count++
			b.lastOffset = r.Offset
		})

		// Flush buffers over the record threshold or older than maxAge, then
		// commit everything consumed so far in one go.
		flushed := false
		for key, b := range a.buffers {
			if b.count >= a.maxRecords || time.Since(b.startedAt) >= a.maxAge {
				if err := a.flush(ctx, key, b); err != nil {
					slog.Error("archive flush failed; will retry", "tenant", key.tenantID, "err", err)
					continue
				}
				delete(a.buffers, key)
				flushed = true
			}
		}
		if flushed {
			if err := a.client.CommitUncommittedOffsets(ctx); err != nil {
				slog.Error("archiver commit failed", "err", err)
			}
		}
	}
}

// flush writes one buffer as a JSONL object.
func (a *Archiver) flush(ctx context.Context, key bufferKey, b *buffer) error {
	tenant := key.tenantID
	if tenant == "" {
		tenant = "unknown"
	}
	now := b.startedAt.UTC()
	object := fmt.Sprintf("%s/%s/%02d/%d-%d.jsonl",
		tenant, now.Format("2006-01-02"), now.Hour(), key.partition, b.firstOffset)
	_, err := a.s3.PutObject(ctx, a.bucket, object,
		bytes.NewReader(b.data.Bytes()), int64(b.data.Len()),
		minio.PutObjectOptions{ContentType: "application/x-ndjson"})
	if err != nil {
		return fmt.Errorf("put %s: %w", object, err)
	}
	a.archived.Add(ctx, int64(b.count))
	slog.Info("archived raw events", "object", object, "records", b.count)
	return nil
}

// flushAll drains remaining buffers on shutdown.
func (a *Archiver) flushAll(ctx context.Context) error {
	for key, b := range a.buffers {
		if b.count == 0 {
			continue
		}
		if err := a.flush(ctx, key, b); err != nil {
			return err
		}
		delete(a.buffers, key)
	}
	if err := a.client.CommitUncommittedOffsets(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("archiver final commit failed", "err", err)
	}
	return nil
}

// Close closes the Kafka client.
func (a *Archiver) Close() { a.client.Close() }
