package dsl

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Monitor wait kinds accepted by params.monitor.kind.
const (
	MonitorKindTerminal    = "terminal"
	MonitorKindTimer       = "timer"
	MonitorKindPullRequest = "pull_request"
	MonitorKindSession     = "session"
)

// Terminal monitor wait conditions.
const (
	MonitorUntilExit  = "exit"
	MonitorUntilMatch = "match"
)

// Pull request monitor wait conditions.
const (
	MonitorPRChecksSettled = "checks_settled"
	MonitorPRReviewSettled = "review_settled"
	MonitorPRReadyToMerge  = "ready_to_merge"
	MonitorPRMerged        = "merged"
	MonitorPRClosed        = "closed"
)

// Session monitor wait conditions.
const (
	MonitorUntilAny = "any"
	MonitorUntilAll = "all"
)

// MonitorWait declares the native external observation a wait parks on. Exactly one
// monitor kind is selected, and the kind owns which remaining fields are meaningful.
type MonitorWait struct {
	Kind       string         `json:"kind"                  yaml:"kind"`
	TerminalID string         `json:"terminal_id,omitempty" yaml:"terminal_id,omitempty"`
	Until      string         `json:"until,omitempty"       yaml:"until,omitempty"`
	Pattern    string         `json:"pattern,omitempty"     yaml:"pattern,omitempty"`
	Delay      string         `json:"delay,omitempty"       yaml:"delay,omitempty"`
	Branch     string         `json:"branch,omitempty"      yaml:"branch,omitempty"`
	Head       string         `json:"head,omitempty"        yaml:"head,omitempty"`
	Targets    MonitorTargets `json:"targets,omitempty"     yaml:"targets,omitempty"`
	States     []string       `json:"states,omitempty"      yaml:"states,omitempty"`
}

// MonitorTargets accepts either a list of session ids or one templated expression
// that renders to a list, keeping the uniform monitor authoring shape.
type MonitorTargets []string

// UnmarshalYAML decodes a scalar template or a sequence of session ids.
func (t *MonitorTargets) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		var single string
		if err := value.Decode(&single); err != nil {
			return fmt.Errorf("decode monitor target: %w", err)
		}
		*t = MonitorTargets{single}
		return nil
	case yaml.SequenceNode:
		var items []string
		if err := value.Decode(&items); err != nil {
			return fmt.Errorf("decode monitor targets: %w", err)
		}
		*t = MonitorTargets(items)
		return nil
	default:
		return fmt.Errorf("monitor targets must be a session id list or template")
	}
}

// IsKnownMonitorKind reports whether kind belongs to the closed monitor vocabulary.
func IsKnownMonitorKind(kind string) bool {
	switch kind {
	case MonitorKindTerminal, MonitorKindTimer, MonitorKindPullRequest, MonitorKindSession:
		return true
	default:
		return false
	}
}

// IsKnownPullRequestUntil reports whether until belongs to the closed pull request vocabulary.
func IsKnownPullRequestUntil(until string) bool {
	switch until {
	case MonitorPRChecksSettled, MonitorPRReviewSettled, MonitorPRReadyToMerge,
		MonitorPRMerged, MonitorPRClosed:
		return true
	default:
		return false
	}
}

// IsKnownSessionUntil reports whether until belongs to the closed session vocabulary.
func IsKnownSessionUntil(until string) bool {
	return until == MonitorUntilAny || until == MonitorUntilAll
}

// IsKnownMonitorTargetState reports whether state is selectable by a session monitor wait.
func IsKnownMonitorTargetState(state string) bool {
	switch state {
	case "idle", "waiting-for-input", "waiting-for-auth", "needs-attention", "hung",
		"stopped", "failed":
		return true
	default:
		return false
	}
}

// WaitAheadArrival controls how an event observed before entry is handled.
type WaitAheadArrival string

const (
	// WaitAheadConsumeOnEntry consumes the matching event when the cell enters the wait.
	WaitAheadConsumeOnEntry WaitAheadArrival = "consume_on_entry"
	// WaitAheadReject rejects events that arrived before the cell entered the wait.
	WaitAheadReject WaitAheadArrival = "reject"
)

// IsKnownWaitAheadArrival reports whether value belongs to the closed wait vocabulary.
func IsKnownWaitAheadArrival(value WaitAheadArrival) bool {
	switch value {
	case WaitAheadConsumeOnEntry, WaitAheadReject:
		return true
	default:
		return false
	}
}

// WaitParams declares exactly one timer, timestamp, event, or monitor wait.
type WaitParams struct {
	For          string             `json:"for,omitempty"           yaml:"for,omitempty"`
	Until        string             `json:"until,omitempty"         yaml:"until,omitempty"`
	Event        *EventSubscription `json:"event,omitzero"          yaml:"event,omitempty"`
	Monitor      *MonitorWait       `json:"monitor,omitzero"        yaml:"monitor,omitempty"`
	Expect       Schema             `json:"expect,omitempty"        yaml:"expect,omitempty"`
	AheadArrival WaitAheadArrival   `json:"ahead_arrival,omitempty" yaml:"ahead_arrival,omitempty"`
	Expires      *WaitExpiry        `json:"expires,omitzero"        yaml:"expires,omitempty"`
	Extra        map[string]any     `json:"-"                       yaml:",inline"`
}

// WaitExpiry describes an optional expiry path for waits and human gates.
type WaitExpiry struct {
	After    string         `json:"after"              yaml:"after"`
	Escalate []EffectSpec   `json:"escalate,omitempty" yaml:"escalate,omitempty"`
	Route    NodeID         `json:"route,omitempty"    yaml:"route,omitempty"`
	Extra    map[string]any `json:"-"                  yaml:",inline"`
}
