package transcript

import (
	"context"
	"fmt"
	"time"
)

const (
	// DefaultTraceLimit is the page size a surface uses when the caller names no limit.
	DefaultTraceLimit = 200
	// MaxTraceLimit is the largest page of a trace read.
	MaxTraceLimit = 1000
)

// TraceStatus is the state of one tool call in a session trace.
type TraceStatus string

const (
	TraceStatusRunning    TraceStatus = "running"
	TraceStatusDone       TraceStatus = "done"
	TraceStatusFailed     TraceStatus = "failed"
	TraceStatusStopped    TraceStatus = "stopped"
	TraceStatusBackground TraceStatus = "background"
	TraceStatusUnknown    TraceStatus = "unknown"
)

// TraceStatusValues lists every state that a trace can return.
func TraceStatusValues() []string {
	return []string{
		string(TraceStatusRunning), string(TraceStatusDone), string(TraceStatusFailed),
		string(TraceStatusStopped), string(TraceStatusBackground), string(TraceStatusUnknown),
	}
}

// TraceQuery selects one page of the turns and tool calls of a session.
// Limit counts units: a call, or a turn without a call.
type TraceQuery struct {
	SessionID string
	Limit     int
	// Before is an opaque cursor that selects older units.
	Before string
	// After is an opaque cursor that selects units that changed.
	After string
	// Since and Until bound the start time of a unit: Since <= start < Until.
	Since time.Time
	Until time.Time
}

// TraceInputError names the query field that a caller must correct.
type TraceInputError struct {
	Field   string
	Message string
}

func (e *TraceInputError) Error() string {
	return e.Message
}

// Validate refuses a query that no trace page can answer.
func (q TraceQuery) Validate() error {
	if q.Limit < 1 || q.Limit > MaxTraceLimit {
		return &TraceInputError{
			Field: "limit", Message: fmt.Sprintf("limit must be between 1 and %d", MaxTraceLimit),
		}
	}
	if q.Before != "" && q.After != "" {
		return &TraceInputError{Field: "after", Message: "before and after cannot be used together"}
	}
	if q.Before != "" {
		if _, err := parseTraceBefore(q.Before); err != nil {
			return &TraceInputError{Field: "before", Message: "before is not a valid trace cursor"}
		}
	}
	if q.After != "" {
		if _, err := parseTraceAfter(q.After); err != nil {
			return &TraceInputError{Field: "after", Message: "after is not a valid trace cursor"}
		}
	}
	if !q.Since.IsZero() && !q.Until.IsZero() && q.Since.After(q.Until) {
		return &TraceInputError{Field: "since", Message: "since must not be after until"}
	}
	return nil
}

// TraceCall is one tool call with its times and labels, and without its input and output.
type TraceCall struct {
	ID              string      `json:"id"`
	Sequence        int64       `json:"sequence"`
	ChangedSequence int64       `json:"changed_sequence"`
	Tool            string      `json:"tool"`
	Kind            string      `json:"kind"`
	Target          string      `json:"target,omitempty"`
	Status          TraceStatus `json:"status"`
	StartedAt       time.Time   `json:"started_at"`
	EndedAt         *time.Time  `json:"ended_at,omitzero"`
	Error           string      `json:"error,omitempty"`
}

// TraceTurn is one turn. In a page it has only the calls that belong to that page.
type TraceTurn struct {
	TurnID          string      `json:"turn_id"`
	Sequence        int64       `json:"sequence"`
	ChangedSequence int64       `json:"changed_sequence"`
	StartedAt       time.Time   `json:"started_at"`
	EndedAt         *time.Time  `json:"ended_at,omitzero"`
	EndReason       string      `json:"end_reason,omitempty"`
	Tokens          *int64      `json:"tokens,omitzero"`
	Calls           []TraceCall `json:"calls"`
}

// TracePage is one bounded trace read. Turns and calls are in sequence order.
type TracePage struct {
	SessionID string      `json:"session_id"`
	Turns     []TraceTurn `json:"turns"`
	// NextBefore selects the older page. It is empty when no older unit exists.
	NextBefore string `json:"next_before,omitempty"`
	// NextAfter selects the changes after this page. An older page does not have it.
	NextAfter string `json:"next_after,omitempty"`
	// HasMore reports that more changes exist after NextAfter.
	HasMore bool `json:"has_more"`
	// Reset reports that the cursor belongs to a replaced transcript. The page is the newest one.
	Reset bool `json:"reset,omitzero"`
}

// TraceRequest is a query with the live facts that the event store does not have.
type TraceRequest struct {
	Query TraceQuery
	Epoch int64
	// ActiveTurn returns the turn that runs now. The reader calls it after its snapshot starts,
	// so a turn that ends later still has its terminal event in the next read of changes.
	ActiveTurn func() string
}

// TraceReader reads the trace from the retained events of one session.
type TraceReader interface {
	SessionTrace(context.Context, TraceRequest) (TracePage, error)
}
