package browser

import (
	"context"
	"errors"
	"time"
)

// ErrSessionUnknown means that the session does not exist. Any other error means
// that the answer is not available now, and the caller must change nothing.
var ErrSessionUnknown = errors.New("browser: unknown session")

// SessionDirectory gives the session facts that tabs need.
type SessionDirectory interface {
	// Home returns the topmost ancestor of the anchor in the same workspace and profile.
	Home(ctx context.Context, scope SessionScope, sessionID string) (SessionFact, error)
	// Describe returns current facts for each known ID. Unknown IDs are absent.
	Describe(ctx context.Context, scope SessionScope, ids []string) (map[string]SessionFact, error)
}

// SessionScope uses the Browser workspace id. The daemon adapter maps the empty
// workspace of a User session to "@user" in both directions.
type SessionScope struct{ ProfileID, WorkspaceID string }

type SessionFact struct {
	ID       string
	Name     string
	Finished bool // a settled managed subagent, or a stopped session
	Archived bool
}

// SessionEvents separates session lifecycle changes from display name updates.
type SessionEvents interface {
	SessionChanged(ctx context.Context, scope SessionScope, sessionID string) error
	SessionNamesChanged(ctx context.Context, scope SessionScope, renamed map[string]bool)
}

type TabGroup struct {
	Key   string `json:"key"`   // "operator", "agent:<session>", "extension:<id>", "app:<id>", "loop:<run>"
	Label string `json:"label"` // empty for operator and unknown creators
	Color int    `json:"color"` // 1..8, 0 for operator
	Order int    `json:"order"` // 0 for operator
}

type TabOrigin struct {
	CreatorKind ActorKind `json:"creator_kind"`
	CreatorID   string    `json:"creator_id,omitempty"`
	SessionID   string    `json:"session_id,omitempty"`
	Background  bool      `json:"background"` // Deprecated: removal in v0.10.0.
}

// AgentUse tells who works on a tab now. It is independent of the control owner.
type AgentUse struct {
	Acting  []AgentRef `json:"acting,omitempty"`  // a call other than a control wait is in flight, or ended less than 3 s ago
	Waiting []AgentRef `json:"waiting,omitempty"` // a browser_wait for control is in flight
}
type AgentRef struct {
	SessionID string `json:"session_id"`
	Label     string `json:"label"`
}

type CatalogEvent struct {
	Cursor                CatalogCursor
	EventID               string
	HomeChanged           bool
	Reveal                *RevealEvent
	Kind                  string // "upserted", "removed"
	ProfileID             string
	WorkspaceID           string
	TabID                 string
	HomeSessionID         string
	PreviousHomeSessionID string // only when the home changed
	Reason                CloseReason
}

type RevealEvent struct {
	ProfileID, WorkspaceID, TabID, HomeSessionID string
	TurnAge                                      time.Duration // since the calling turn started
	ExpiresIn                                    time.Duration // 10 s
}

type CatalogCursor struct {
	Epoch string `json:"epoch"`
	Seq   uint64 `json:"seq"`
}

type UpdateTabRequest struct {
	Pinned     *bool   `json:"pinned,omitempty"`
	Muted      *bool   `json:"muted,omitempty"`
	AfterTabID *string `json:"after_tab_id,omitempty"`
}

type TabLife struct {
	TabID string `json:"tab_id"`
	Life  int64  `json:"life"`
}

type BulkCloseRequest struct {
	Mine      bool      `json:"mine,omitempty"`
	Tabs      []TabLife `json:"tabs,omitempty"`
	TabIDs    []string  `json:"tab_ids,omitempty"`
	Group     string    `json:"group,omitempty"`
	SessionID *string   `json:"session_id,omitempty"`
}

type CloseFailure struct {
	TabID   string    `json:"tab_id"`
	Code    ErrorCode `json:"code"`
	Reason  string    `json:"reason,omitempty"`
	Message string    `json:"message"`
}

type BulkCloseResult struct {
	Closed []string       `json:"closed"`
	Failed []CloseFailure `json:"failed"`
}

type ReopenRequest struct {
	SessionID *string `json:"session_id,omitempty"`
}

type LoginListRequest struct {
	SessionID string `json:"session_id"`
}
type PendingLogin struct {
	LoginRequestRecord
	Agent         AgentRef    `json:"agent"`
	HomeSessionID string      `json:"home_session_id"`
	Tab           TabSnapshot `json:"tab"`
}
type LoginPage struct {
	Requests []PendingLogin `json:"requests"`
}
type CatalogRequest struct {
	LastEventID   string `json:"last_event_id,omitempty"`
	WorkspaceID   string `json:"workspace_id,omitempty"`
	AllWorkspaces bool   `json:"all_workspaces,omitempty"`
}
