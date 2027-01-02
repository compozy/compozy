package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// Subagent error sentinels. API/tool layers map them to deterministic codes.
var (
	ErrSubagentParentNotActive   = errors.New("session: subagent parent turn is not active")
	ErrSubagentInvalidRequest    = errors.New("session: invalid subagent request")
	ErrSubagentTargetUnavailable = errors.New("session: subagent target unavailable")
	ErrSubagentCapabilityDenied  = errors.New("session: subagent capability denied")
	ErrSubagentNotFound          = errors.New("session: subagent not found")
	ErrSubagentNotCancelable     = errors.New("session: subagent not cancelable")
	ErrSubagentNotDeletable      = errors.New("session: subagent not deletable")
	ErrSubagentArchiveFollows    = errors.New("session: subagent archive follows parent")
)

// Subagent modes.
const (
	SubagentIsolationWorktree    = "worktree"
	subagentIsolationShared      = "shared"
	subagentCapabilityDeniedCode = "capability_denied"
	SubagentModeAsync            = "async"
	SubagentModeWait             = "wait"
)

// SubagentCaller identifies the agent tool call that invokes a subagent operation.
type SubagentCaller struct {
	WorkspaceID string
	SessionID   string
	TurnID      string
	ToolCallID  string
	AgentName   string
}

// SubagentActor is the caller of operator-reachable operations (CLI/HTTP/UDS or agent).
const (
	// SubagentActorOperator is an operator-driven lifecycle change.
	SubagentActorOperator = "operator"
	// SubagentActorAgent is a change made by an agent session on its own delegation.
	SubagentActorAgent = "agent"
)

type SubagentActor struct {
	Kind   string // "agent" | "operator"
	ID     string
	Caller *SubagentCaller // set when Kind == "agent"
}

// Subagent runtime policies.
const (
	RuntimePolicyInherit = "inherit"
	RuntimePolicyPinned  = "pinned"
)

// SubagentTarget is the requested (or resolved) runtime of a subagent.
type SubagentTarget struct {
	Agent           string
	Provider        string
	Model           string
	ReasoningEffort string
	Speed           string
	ACPOptions      []acp.SessionConfigOptionSelection
	// RuntimePolicy selects how the target runtime is resolved.
	// Empty and "inherit" keep the caller-inheritance behavior; "pinned"
	// requires the named agent's configured runtime.
	RuntimePolicy string `json:",omitzero"`
}

// SubagentPermissionNarrowing narrows the caller's permission atoms. A nil list
// inherits the caller's list; a non-nil list must be a subset of it.
type SubagentPermissionNarrowing struct {
	Tools          []string
	Skills         []string
	MCPServers     []string
	WorkspacePaths []string
}

// SubagentHandoff carries structured context from a prior subagent round.
type SubagentHandoff struct {
	Objections string   `json:"objections,omitzero"`
	Findings   string   `json:"findings,omitzero"`
	Files      []string `json:"files,omitzero"`
}

// SubagentRequest is one delegation request.
type SubagentRequest struct {
	Place        func(context.Context, *SubagentRequest) error `json:"-"`
	Remote       *RemoteTarget                                 `json:"-"`
	Computer     string                                        `json:",omitzero"`
	Files        []string                                      `json:",omitzero"`
	ReturnFiles  []string                                      `json:",omitzero"`
	fileManifest string
	remotePrior  bool

	SignalKeys []string `json:"-"`
	// Isolation and BaseRef are omitted from the idempotency fingerprint when zero, so a shared
	// delegation keeps the fingerprint it had before isolation existed (subagentFingerprint).
	Isolation       string           `json:",omitzero"`
	BaseRef         string           `json:",omitzero"`
	PriorSubagentID string           `json:",omitzero"`
	Handoff         *SubagentHandoff `json:",omitzero"`
	Caller          SubagentCaller
	Task            string
	Title           string
	Role            string
	Target          SubagentTarget
	Mode            string                       // async|wait
	Timeout         time.Duration                // wait only
	IdempotencyKey  string                       // "" → Caller.ToolCallID
	PermissionMode  compozyconfig.PermissionMode // "" = inherit
	Narrowing       *SubagentPermissionNarrowing // nil = inherit
	// Labels are observe-only metadata echoed in subagent_status and subagent.settled.
	// They are excluded from the idempotency fingerprint so retries with the same key
	// resolve to the same task.
	Labels map[string]string `json:"-"`
}

// SubagentAgentOption is one delegable agent in the capabilities payload.
type SubagentAgentOption struct {
	Name            string
	Provider        string
	Model           string
	ReasoningEffort string
	Speed           string
	CanDelegate     bool
	Constraints     []string
}

// SubagentModelOption advertises model-specific runtime choices.
type SubagentModelOption struct {
	ID               string
	Label            string
	ReasoningEfforts []string
	Speeds           []string
}

// SubagentError preserves a public failure code and message across transport boundaries.
type SubagentError struct {
	Code    string
	Message string
	Err     error
}

var _ error = (*SubagentError)(nil)

func (e *SubagentError) Error() string { return e.Message }
func (e *SubagentError) Unwrap() error { return e.Err }

// SubagentProviderOption is one delegable provider in the capabilities payload.
type SubagentProviderOption struct {
	Provider        string
	DisplayName     string
	Models          []SubagentModelOption
	ModelsTotal     int
	ModelsTruncated bool
	CanDelegate     bool
	Constraints     []string
}

// SubagentPermissionLimit is the broadest mode one delegation may request.
type SubagentPermissionLimit struct {
	Mode compozyconfig.PermissionMode
	// ChildOwnsLevel is set in an instance lineage, where the child's own configured level sets the
	// limit and an unset mode resolves from that level instead of the caller's.
	ChildOwnsLevel bool
}

type SubagentCapacity struct {
	Name      string `json:"name"`
	FreeSlots int    `json:"free_slots"`
}

// SubagentCapabilities answers compozy__subagent_capabilities.
type SubagentCapabilities struct {
	DistributionEnabled bool
	Computers           []SubagentCapacity
	ParentSessionID     string
	Inherited           SubagentTarget
	PermissionMode      compozyconfig.PermissionMode
	Depth               int
	Live                int
	Agents              []SubagentAgentOption
	Providers           []SubagentProviderOption
}

// Subagent is a store row plus call-scoped presentation fields.
type Subagent struct {
	store.SessionSubagent
	store.SubagentChildFields
	WaitTimedOut    bool       // mode=wait only
	WaitingForQuota bool       // true while child session is waiting for provider quota
	QuotaWaitUntil  *time.Time // pool reopen / retry timestamp while waiting for quota
	Hint            string     // set when ResultTruncated
	ResultPreview   string     // first line of Result, ≤ 280
}

// SubagentCancelOutcome reports a cancel request.
type SubagentCancelOutcome struct {
	ID     string
	Status string // cancel_requested | <terminal status>
}

// NativeSubagentEvent is a provider-native (Claude Agent/Task) tool event observed
// on a parent session.
type NativeSubagentEvent struct {
	// sequence comes only from the persisted parent event, never the provider payload.
	sequence           int64
	WorkspaceID        string
	ParentTurnID       string
	ProviderToolCallID string
	ToolName           string // Agent | Task
	Title              string
	Model              string
	SubagentType       string // the call's `subagent_type`; empty until its input arrives
	Status             string // ACP tool-call status: pending|in_progress|completed|failed
	// Background reports a call the provider runs in the background: its
	// completed tool result is a launch receipt, not the subagent's outcome.
	Background bool
	Result     string
	Error      string
	// Progress is a nested (child tool-call or thought) event's line: the
	// native subagent's heartbeat. Empty on the Agent/Task call itself.
	Progress string
	// Task is a provider task lifecycle observation for the row of the
	// Agent/Task call ProviderToolCallID; nil on tool and nested events.
	Task *NativeSubagentTask
	At   time.Time
}

// NativeSubagentTask is one provider task observation joined to a native row.
type NativeSubagentTask struct {
	Kind   acp.NativeTaskKind
	Status string // provider status: pending|running|paused|completed|failed|killed|stopped
	RunID  string
	// Summary is nil when the provider supplied none.
	Summary *string
	// SummaryTruncated records that Summary was cut before it was stored.
	SummaryTruncated bool
	Error            string
	// Progress is the observation's one-line status (summary, description, or last tool).
	Progress string
	// Background is nil unless the observation reports the task's backgrounding.
	Background *bool
	// Usage is the provider's reported figure for the run; nil when absent.
	Usage *acp.NativeTaskUsage
}

// SubagentDeleteOptions controls the child session deletion.
type SubagentDeleteOptions struct {
	WithChildren bool
	// BeforeDelete runs after a session stops and before its history is removed.
	BeforeDelete func(context.Context, *Info) error
	// ContinueCleanup runs for sessions whose accepted stop outlived the request.
	ContinueCleanup func(string, error)
}

// SubagentService owns subagent records, delivery, and lifecycle. Transition
// owners are called from the session manager call sites listed in the spec.
type SubagentService interface {
	PermissionLimit(context.Context, *Info, SubagentTarget) (SubagentPermissionLimit, error)
	Capabilities(ctx context.Context, caller SubagentCaller) (SubagentCapabilities, error)
	Delegate(ctx context.Context, req SubagentRequest) (Subagent, error)
	Status(ctx context.Context, caller SubagentCaller, id string) (Subagent, error)
	Cancel(ctx context.Context, actor SubagentActor, id, reason string) (SubagentCancelOutcome, error)
	// Delete permanently removes a delegated subagent and its child session history.
	// Provider-native rows are refused with ErrSubagentNotDeletable. An agent actor may
	// only delete a subagent delegated by its own session.
	Delete(ctx context.Context, actor SubagentActor, workspaceID, id string, opts SubagentDeleteOptions) error
	SetArchived(ctx context.Context, actor SubagentActor, workspaceID, id string, archived bool) (Subagent, error)
	Rename(ctx context.Context, actor SubagentActor, workspaceID, id, title string) (Subagent, error)
	Get(ctx context.Context, workspaceID, id string) (Subagent, error)
	List(ctx context.Context, q store.SubagentListQuery) (store.SubagentPage, error)
	Summaries(ctx context.Context, parentIDs []string) (map[string]store.SubagentSummary, error)

	OnChildActivity(ctx context.Context, childSessionID string, progress string)
	OnChildSettled(ctx context.Context, childSessionID string) error
	OnWakeDispatched(ctx context.Context, parentID, wakeMessageID string) error
	OnWakeTurnSettled(ctx context.Context, parentID, wakeMessageID string, canceled bool) error
	OnWakeCanceled(ctx context.Context, parentID, wakeMessageID string) error
	OnWakeFailed(ctx context.Context, parentID, wakeMessageID string) error
	OnSteerOutcome(ctx context.Context, parentID, wakeMessageID string, injected bool) error
	OnParentTurnSettled(ctx context.Context, parentID, turnID string) error
	OnParentResumed(ctx context.Context, parentID string) error
	OnParentTurnInterrupted(ctx context.Context, parentID, turnID string) error
	OnParentStopped(ctx context.Context, parentID string) error
	UpgradeWakePolicy(ctx context.Context, id string) error
	OnNativeToolEvent(ctx context.Context, parentID string, ev NativeSubagentEvent) error
	OnNativeTurnDone(ctx context.Context, parentID, turnID string, at time.Time) error
	Recover(ctx context.Context) error
}

// SubagentUpdate is published after every committed change to a subagent row.
// The session stream forwards it as `subagent_updated` on the parent's stream.
// A deleted row publishes Removed instead, forwarded as `subagent_removed`, and
// then carries only the removed row's identity in Subagent.
type SubagentUpdate struct {
	ParentSessionID string
	Subagent        Subagent
	Removed         bool
}

// SubagentUpdateSubscriber streams committed subagent row changes for one parent session.
// Roster presentation reads belong to the roster subscription.
// The returned cancel func releases the subscription; the channel closes after cancel.
type SubagentUpdateSubscriber interface {
	SubscribeSubagentUpdates(ctx context.Context, parentSessionID string) (<-chan SubagentUpdate, func(), error)
}
