// Package journey defines the journey node graph: parsing, validation, and
// branch-condition evaluation. A journey is a per-user flow started by a
// segment transition; nodes are send (deliver a message), wait (park the run
// on a timer), or branch (fork on a profile trait). The runtime that advances
// runs lives in internal/worker; the control plane validates definitions here
// on create.
package journey

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Node types.
const (
	NodeSend   = "send"
	NodeWait   = "wait"
	NodeBranch = "branch"
)

// MaxNodes caps definition size; the runtime separately caps steps per advance.
const MaxNodes = 50

var sendChannels = map[string]bool{
	"webhook": true, "email": true, "sms": true, "telegram": true, "push": true,
}

// Ops accepted by branch nodes (a subset of the segment rule operators).
var validOps = map[string]bool{
	"exists": true, "not_exists": true,
	"eq": true, "neq": true,
	"gt": true, "gte": true, "lt": true, "lte": true,
	"contains": true,
}

// Definition is the stored node graph: {"start": "n1", "nodes": {"n1": {...}}}.
type Definition struct {
	Start string          `json:"start"`
	Nodes map[string]Node `json:"nodes"`
}

// Node is one step. Which fields apply depends on Type; an empty next
// reference ends the run.
type Node struct {
	Type string `json:"type"` // send | wait | branch

	// send: message over a channel, templated like campaign bodies.
	Channel string `json:"channel,omitempty"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body,omitempty"`

	// wait: park the run and resume after this many minutes.
	Minutes int `json:"minutes,omitempty"`

	// branch: test a profile trait and follow then/else.
	Trait string `json:"trait,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`
	Then  string `json:"then,omitempty"`
	Else  string `json:"else,omitempty"`

	// next node after send/wait.
	Next string `json:"next,omitempty"`
}

// nextRefs returns the node ids this node can hand off to (may include "").
func (n Node) nextRefs() []string {
	if n.Type == NodeBranch {
		return []string{n.Then, n.Else}
	}
	return []string{n.Next}
}

// Parse unmarshals and validates a definition.
func Parse(data []byte) (*Definition, error) {
	var d Definition
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("parse definition: %w", err)
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return &d, nil
}

// Validate checks the graph is well-formed: a valid start, every node of a
// known type with its required fields, all references resolvable, and no cycles.
func (d *Definition) Validate() error {
	if len(d.Nodes) == 0 {
		return errors.New("journey has no nodes")
	}
	if len(d.Nodes) > MaxNodes {
		return fmt.Errorf("journey has %d nodes; max is %d", len(d.Nodes), MaxNodes)
	}
	if d.Start == "" {
		return errors.New("journey has no start node")
	}
	if _, ok := d.Nodes[d.Start]; !ok {
		return fmt.Errorf("start node %q not found", d.Start)
	}
	for id, n := range d.Nodes {
		switch n.Type {
		case NodeSend:
			if !sendChannels[n.Channel] {
				return fmt.Errorf("node %q: unsupported channel %q", id, n.Channel)
			}
			if n.Body == "" {
				return fmt.Errorf("node %q: send node has no body", id)
			}
		case NodeWait:
			if n.Minutes <= 0 {
				return fmt.Errorf("node %q: wait must be at least 1 minute", id)
			}
		case NodeBranch:
			if n.Trait == "" {
				return fmt.Errorf("node %q: branch has no trait", id)
			}
			if !validOps[n.Op] {
				return fmt.Errorf("node %q: unsupported op %q", id, n.Op)
			}
		default:
			return fmt.Errorf("node %q: unknown type %q", id, n.Type)
		}
		for _, ref := range n.nextRefs() {
			if ref == "" {
				continue
			}
			if _, ok := d.Nodes[ref]; !ok {
				return fmt.Errorf("node %q references missing node %q", id, ref)
			}
		}
	}
	return d.checkAcyclic()
}

// checkAcyclic rejects graphs where a run could revisit a node.
func (d *Definition) checkAcyclic() error {
	const (
		inStack = 1
		done    = 2
	)
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		if id == "" {
			return nil
		}
		switch state[id] {
		case inStack:
			return fmt.Errorf("journey graph has a cycle through node %q", id)
		case done:
			return nil
		}
		state[id] = inStack
		for _, ref := range d.Nodes[id].nextRefs() {
			if err := visit(ref); err != nil {
				return err
			}
		}
		state[id] = done
		return nil
	}
	return visit(d.Start)
}

// EvalCondition tests a branch condition against a user's profile traits.
// Missing traits fail every op except not_exists; numeric comparison coerces
// both sides through float64, everything else compares as strings.
func EvalCondition(traits map[string]any, trait, op string, want any) bool {
	got, ok := traits[trait]
	switch op {
	case "exists":
		return ok
	case "not_exists":
		return !ok
	}
	if !ok {
		return false
	}
	switch op {
	case "eq":
		return looseEqual(got, want)
	case "neq":
		return !looseEqual(got, want)
	case "contains":
		gs, ok1 := got.(string)
		ws, ok2 := want.(string)
		return ok1 && ok2 && strings.Contains(gs, ws)
	case "gt", "gte", "lt", "lte":
		g, ok1 := toFloat(got)
		w, ok2 := toFloat(want)
		if !ok1 || !ok2 {
			return false
		}
		switch op {
		case "gt":
			return g > w
		case "gte":
			return g >= w
		case "lt":
			return g < w
		default:
			return g <= w
		}
	}
	return false
}

func looseEqual(a, b any) bool {
	if af, ok := toFloat(a); ok {
		if bf, ok2 := toFloat(b); ok2 {
			return af == bf
		}
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}
