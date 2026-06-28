// Package event defines the message envelope written to the events.raw topic and
// shared between the gateway (producer) and the processor (consumer).
package event

import "time"

// Type distinguishes the kind of ingested record.
type Type string

const (
	// TypeTrack is a behavioral event.
	TypeTrack Type = "track"
	// TypeIdentify associates traits with a user and links ids.
	TypeIdentify Type = "identify"
)

// Envelope is one record on the events.raw topic. It is keyed by TenantID so all of a
// tenant's events land on the same partitions (ordering + locality).
type Envelope struct {
	Type        Type           `json:"type"`
	TenantID    string         `json:"tenant_id"`
	SourceID    string         `json:"source_id"`
	EventID     string         `json:"event_id"`
	Name        string         `json:"name,omitempty"`
	AnonymousID string         `json:"anonymous_id,omitempty"`
	UserID      string         `json:"user_id,omitempty"`
	Properties  map[string]any `json:"properties,omitempty"`
	OccurredAt  time.Time      `json:"occurred_at,omitempty"`
	ReceivedAt  time.Time      `json:"received_at"`
}
