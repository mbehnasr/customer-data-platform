package event

import "time"

// TopicSegmentTransitions carries segment membership changes; campaign workers
// consume it as their trigger stream.
const TopicSegmentTransitions = "segments.transitions"

// Transition types.
const (
	TransitionEnter = "enter"
	TransitionExit  = "exit"
)

// Transition is one record on segments.transitions: a user entered or left a
// segment. Keyed by TenantID like the event stream.
type Transition struct {
	TenantID    string    `json:"tenant_id"`
	SegmentID   string    `json:"segment_id"`
	SegmentName string    `json:"segment_name"`
	UserID      string    `json:"user_id"`
	Type        string    `json:"type"` // enter | exit
	At          time.Time `json:"at"`
}
