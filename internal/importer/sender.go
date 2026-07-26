package importer

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	ingestv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/ingest/v1"
	"github.com/mbehnasr/customer-data-platform/gen/cdp/ingest/v1/ingestv1connect"
	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// connectSender delivers envelopes to a running gateway over the Connect
// IngestService, authenticating with an API key exactly like an SDK. Transient
// gateway pushback (rate limit / unavailable) is retried with backoff so a
// backfill rides out the tenant rate limit rather than aborting.
type connectSender struct {
	client     ingestv1connect.IngestServiceClient
	maxRetries int
}

// NewConnectSender builds a Sender pointed at the gateway base URL, sending the
// API key as a Bearer token on every call.
func NewConnectSender(endpoint, writeKey string, httpClient *http.Client) Sender {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	auth := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if req.Spec().IsClient {
				req.Header().Set("Authorization", "Bearer "+writeKey)
			}
			return next(ctx, req)
		}
	})
	return &connectSender{
		client:     ingestv1connect.NewIngestServiceClient(httpClient, endpoint, connect.WithInterceptors(auth)),
		maxRetries: 5,
	}
}

func (s *connectSender) Batch(ctx context.Context, envs []event.Envelope) (accepted, rejected int, err error) {
	events := make([]*ingestv1.Event, 0, len(envs))
	for _, e := range envs {
		pe, cerr := toProtoEvent(e)
		if cerr != nil {
			return 0, 0, cerr
		}
		events = append(events, pe)
	}
	err = s.withRetry(ctx, func() error {
		resp, rerr := s.client.Batch(ctx, connect.NewRequest(&ingestv1.BatchRequest{Events: events}))
		if rerr != nil {
			return rerr
		}
		accepted = int(resp.Msg.GetAccepted())
		rejected = int(resp.Msg.GetRejected())
		return nil
	})
	return accepted, rejected, err
}

func (s *connectSender) Identify(ctx context.Context, env event.Envelope) error {
	req := &ingestv1.IdentifyRequest{AnonymousId: env.AnonymousID, UserId: env.UserID}
	if env.Properties != nil {
		traits, err := structpb.NewStruct(env.Properties)
		if err != nil {
			return fmt.Errorf("encode traits for user %q: %w", env.UserID, err)
		}
		req.Traits = traits
	}
	return s.withRetry(ctx, func() error {
		_, err := s.client.Identify(ctx, connect.NewRequest(req))
		return err
	})
}

// withRetry retries fn on transient gateway pushback (ResourceExhausted from the
// rate limit or plan quota, or Unavailable) with exponential backoff. Other
// errors — including bad auth (Unauthenticated) — fail fast.
func (s *connectSender) withRetry(ctx context.Context, fn func() error) error {
	backoff := 500 * time.Millisecond
	var err error
	for attempt := 0; attempt <= s.maxRetries; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		switch connect.CodeOf(err) {
		case connect.CodeResourceExhausted, connect.CodeUnavailable:
			// transient — back off and retry
		default:
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}
	return fmt.Errorf("gave up after %d retries: %w", s.maxRetries, err)
}

func toProtoEvent(env event.Envelope) (*ingestv1.Event, error) {
	e := &ingestv1.Event{
		EventId:     env.EventID,
		Name:        env.Name,
		AnonymousId: env.AnonymousID,
		UserId:      env.UserID,
	}
	if env.Properties != nil {
		props, err := structpb.NewStruct(env.Properties)
		if err != nil {
			return nil, fmt.Errorf("encode properties for event %q: %w", env.Name, err)
		}
		e.Properties = props
	}
	if !env.OccurredAt.IsZero() {
		e.OccurredAt = timestamppb.New(env.OccurredAt)
	}
	return e, nil
}
