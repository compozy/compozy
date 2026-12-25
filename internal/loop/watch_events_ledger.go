package loop

import (
	"context"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
)

// WatchEventsLedger reads durable replay streams for watch-events evaluation.
type WatchEventsLedger interface {
	ReadMatches(ctx context.Context, q WatchEventsQuery) ([]WatchEvent, error)
}

// WatchEventsCursorReader reads per-stream cursor maxima for initial parking.
type WatchEventsCursorReader interface {
	ReadCursors(ctx context.Context, q WatchEventsQuery) (map[string]int64, error)
}

// WatchEventsQuery selects replay rows strictly after each stream cursor.
type WatchEventsQuery struct {
	WorkspaceID string
	ReadScope   store.ReadScope
	Streams     map[string]int64
	Kinds       []string
	Limit       int
	// Since excludes older rows from ReadMatches. A zero value reads the complete stream.
	Since time.Time
}

// ParkedWatchEventSubscription is one dormant watch-events node recovered from
// persisted loop generation output state.
type ParkedWatchEventSubscription struct {
	WorkspaceID   string
	ProfileID     string
	LoopRunID     string
	LoopName      string
	NodeID        string
	Generation    int
	Inputs        map[string]any
	Subscriptions []watchpkg.EventSubscriptionRef
	Cursors       map[string]int64
	Contracts     map[hooks.HookEvent]WatchEventsContract
	Wait          *ParkedNodeWaitEvent
	// Broken is the reason that the stored row cannot be read. Only the identity fields are set then,
	// so one broken run does not hide the subscriptions of other runs.
	Broken error
}

// ParkedNodeWaitEvent addresses one event-backed wait through the shared watch-events index.
type ParkedNodeWaitEvent struct {
	ItemIndex         int
	IssuedEpoch       int64
	AdmissionAttempts int
}

// ParkedWatchEventScanCursor resumes a deterministic parked-subscription scan.
type ParkedWatchEventScanCursor struct {
	WorkspaceID string
	LoopRunID   string
	NodeID      string
}

// WatchEvent is the normalized loop-facing event envelope produced from a
// durable replay row.
type WatchEvent struct {
	Kind        string         `json:"kind"`
	Seq         int64          `json:"seq"`
	Stream      string         `json:"stream"`
	At          string         `json:"at"`
	WorkspaceID string         `json:"workspace_id"`
	ProfileID   string         `json:"profile_id,omitempty"`
	ExecutionID string         `json:"execution_id,omitempty"`
	RunID       string         `json:"run_id,omitempty"`
	LoopRunID   string         `json:"loop_run_id,omitempty"`
	LoopName    string         `json:"loop_name,omitempty"`
	SessionID   string         `json:"session_id,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
	LedgerKind  string         `json:"-"`
}

// EventMap returns the CEL-facing event namespace used by watch-events filters.
func (e WatchEvent) EventMap() map[string]any {
	event := map[string]any{
		actionKindMetaKey:       strings.TrimSpace(e.Kind),
		"seq":                   e.Seq,
		"stream":                strings.TrimSpace(e.Stream),
		"at":                    strings.TrimSpace(e.At),
		"workspace_id":          strings.TrimSpace(e.WorkspaceID),
		"execution_id":          strings.TrimSpace(e.ExecutionID),
		"run_id":                strings.TrimSpace(e.RunID),
		"loop_run_id":           strings.TrimSpace(e.LoopRunID),
		"loop_name":             strings.TrimSpace(e.LoopName),
		"session_id":            strings.TrimSpace(e.SessionID),
		watchEventsFieldPayload: cloneAnyMap(e.Payload),
	}
	return event
}

func (e WatchEvent) eventMap() map[string]any {
	return e.EventMap()
}

func (e WatchEvent) ledgerKind() string {
	if strings.TrimSpace(e.LedgerKind) != "" {
		return strings.TrimSpace(e.LedgerKind)
	}
	return strings.TrimSpace(e.Kind)
}
