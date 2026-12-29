package contract

import (
	"time"

	apicontract "github.com/compozy/compozy/internal/api/contract"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

// HostAPIMethod identifies one extension -> Compozy Host API request.
type HostAPIMethod = extensionprotocol.HostAPIMethod

// HostAPIRateLimitedCode is the JSON-RPC error code for Host API backpressure.
const HostAPIRateLimitedCode = -32002

// NamedType links a generated TypeScript export name to a Go type.
type NamedType struct {
	Name  string
	Value any
}

// HostAPIMethodSpec describes one Host API request/response contract.
type HostAPIMethodSpec struct {
	Method          HostAPIMethod
	Params          NamedType
	Result          NamedType
	AlternateResult NamedType
	OptionalParams  bool
}

// EmptyResult is the empty JSON-RPC result for methods without payloads.
type EmptyResult struct{}

// LoopsUsageParams identifies one loop run and whether to include direct child runs.
type LoopsUsageParams struct {
	WorkspaceID     string `json:"workspace_id"`
	RunID           string `json:"run_id"`
	IncludeChildren bool   `json:"include_children"`
}

// LoopRunUsage is the measured token usage of one loop run.
type LoopRunUsage struct {
	RunID      string `json:"run_id"`
	LoopName   string `json:"loop_name,omitempty"`
	TokensUsed int64  `json:"tokens_used"`
}

// LoopsUsageResult reports measured usage for a run and its direct child runs.
type LoopsUsageResult struct {
	RunID       string         `json:"run_id"`
	LoopName    string         `json:"loop_name,omitempty"`
	TokensUsed  int64          `json:"tokens_used"`
	Children    []LoopRunUsage `json:"children"`
	TotalTokens int64          `json:"total_tokens"`
	Scope       string         `json:"scope"`
	Complete    bool           `json:"complete"`
	Missing     []string       `json:"missing"`
}

// SessionsListParams filters visible sessions.
type SessionsListParams struct {
	Workspace  string                   `json:"workspace,omitempty"`
	Archive    string                   `json:"archive,omitempty"`
	Annotation *SessionAnnotationFilter `json:"annotation,omitempty"`
	Cursor     string                   `json:"cursor,omitempty"`
	Limit      int                      `json:"limit,omitempty"`
}

// SessionsCreateParams starts a new session.
type SessionsCreateParams struct {
	Agent     string `json:"agent"`
	Workspace string `json:"workspace,omitempty"`
}

// SessionsVerdictParams runs one isolated verdict turn.
type SessionsVerdictParams struct {
	Workspace string                                     `json:"workspace,omitempty"`
	Agent     string                                     `json:"agent"`
	Prompt    string                                     `json:"prompt"`
	Contract  string                                     `json:"contract,omitempty"`
	Runtime   *apicontract.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	TimeoutMS int64                                      `json:"timeout_ms,omitempty"`
	MaxTokens int64                                      `json:"max_tokens,omitempty"`
	// InvocationID is optional. When set it must belong to an active invocation of
	// the calling extension and its session becomes the verdict's provenance;
	// when omitted the extension itself is the provenance.
	InvocationID string `json:"invocation_id,omitempty"`
}

// SessionsPromptParams submits one prompt to an existing session.
type SessionsPromptParams struct {
	// RequireSenderReservation prevents a background retry from creating a new admission without the original sender.
	RequireSenderReservation bool `json:"require_sender_reservation,omitempty"`
	// ExtensionNotice attributes generated content to the host-bound extension even when a tool call triggered it.
	ExtensionNotice   bool                                       `json:"extension_notice,omitempty"`
	WorkspaceID       string                                     `json:"workspace_id"`
	SessionID         string                                     `json:"session_id"`
	Message           string                                     `json:"message"`
	MessageID         string                                     `json:"message_id"`
	IdempotencyKey    string                                     `json:"idempotency_key"`
	Mode              apicontract.PromptMode                     `json:"mode,omitempty"`
	ExpectedTurnID    string                                     `json:"expected_turn_id,omitempty"`
	Runtime           *apicontract.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	InvocationID      string                                     `json:"invocation_id,omitempty"`
	Wait              PromptWait                                 `json:"wait,omitempty"`
	RefuseIfStoppedBy []string                                   `json:"refuse_if_stopped_by,omitempty"`
	WhenBusy          PromptWhenBusy                             `json:"when_busy,omitempty"`
}

type PromptWait string

const (
	PromptWaitTurn      PromptWait = "turn"
	PromptWaitAdmission PromptWait = "admission"
)

type PromptWhenBusy string

const PromptWhenBusyQueue PromptWhenBusy = "queue"

// SessionPromptStatusParams identifies one durable prompt admission.
type SessionPromptStatusParams struct {
	WorkspaceID    string `json:"workspace_id"`
	SessionID      string `json:"session_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

// SessionPromptStatusResult reports the state of the prompt identified by the admission.
type SessionPromptStatusResult struct {
	// ReceiptMissing distinguishes an absent key from an admission that can still commit.
	ReceiptMissing bool `json:"receipt_missing,omitempty"`
	// ReservationRetryable permits the same request to reclaim a reservation before dispatch.
	ReservationRetryable bool                         `json:"reservation_retryable,omitempty"`
	State                session.PromptAdmissionState `json:"state"`
	TurnID               string                       `json:"turn_id,omitempty"`
	QueueEntryID         string                       `json:"queue_entry_id,omitempty"`
}

// SessionRuntimeSetParams durably selects the default runtime for future prompts.
type SessionRuntimeSetParams struct {
	WorkspaceID      string                         `json:"workspace_id"`
	SessionID        string                         `json:"session_id"`
	Runtime          SessionRuntimeSelectionPayload `json:"runtime"`
	ExpectedRevision *int64                         `json:"expected_revision"`
}

// SessionRuntimeSelectionPayload is the extension-owned wire shape for a durable runtime choice.
type SessionRuntimeSelectionPayload struct {
	Provider        string                                `json:"provider"`
	Model           string                                `json:"model,omitempty"`
	ReasoningEffort modelcatalog.ReasoningEffort          `json:"reasoning_effort,omitempty"`
	Speed           speedpkg.Speed                        `json:"speed,omitempty"`
	ACPOptions      []apicontract.AgentACPOptionSelection `json:"acp_options,omitempty"`
}

// SessionRuntimeClearParams clears the durable runtime selection.
type SessionRuntimeClearParams struct {
	WorkspaceID      string `json:"workspace_id"`
	SessionID        string `json:"session_id"`
	ExpectedRevision *int64 `json:"expected_revision"`
}

// SessionInputsListParams identifies the pending inputs for one session.
type SessionInputsListParams = SessionTargetParams

// SessionInputTargetParams identifies one durable pending input.
type SessionInputTargetParams struct {
	WorkspaceID  string `json:"workspace_id"`
	SessionID    string `json:"session_id"`
	QueueEntryID string `json:"queue_entry_id"`
}

// SessionInputReplaceParams atomically replaces one queued input and its durable identity.
type SessionInputReplaceParams struct {
	WorkspaceID    string `json:"workspace_id"`
	SessionID      string `json:"session_id"`
	QueueEntryID   string `json:"queue_entry_id"`
	Text           string `json:"text"`
	MessageID      string `json:"message_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

// SessionInputPromoteParams atomically promotes one queued input to fenced steering.
type SessionInputPromoteParams struct {
	WorkspaceID    string `json:"workspace_id"`
	SessionID      string `json:"session_id"`
	QueueEntryID   string `json:"queue_entry_id"`
	Text           string `json:"text"`
	MessageID      string `json:"message_id"`
	IdempotencyKey string `json:"idempotency_key"`
	ExpectedTurnID string `json:"expected_turn_id"`
}

// SessionTargetParams identifies an existing session.
type SessionTargetParams struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
}

// SessionArchiveParams archives a stopped session and optionally terminates its owned processes.
type SessionArchiveParams struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
	Processes   string `json:"processes,omitempty"`
}

// SessionReadParams identifies one session within the extension's workspace.
type SessionReadParams struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"session_id"`
}

// SessionReadResult is a bounded projection of one session's retained conversation.
type SessionReadResult struct {
	SessionID    string               `json:"session_id"`
	Title        string               `json:"title"`
	StartedAt    time.Time            `json:"started_at"`
	UpdatedAt    time.Time            `json:"updated_at"`
	MessageCount int                  `json:"message_count"`
	Messages     []SessionReadMessage `json:"messages"`
	HasOlder     bool                 `json:"has_older"`
}

// SessionReadMessage contains visible text from a user or assistant message.
type SessionReadMessage struct {
	Origin *SessionInputOrigin `json:"origin,omitempty"`
	Role   string              `json:"role"`
	Text   string              `json:"text"`
}

// SessionEventsParams selects up to 200 events by default. Set Forward to start with the oldest match.
type SessionEventsParams struct {
	WorkspaceID  string    `json:"workspace_id"`
	SessionID    string    `json:"session_id"`
	Type         string    `json:"type,omitempty"`
	Types        []string  `json:"types,omitempty"`
	AgentName    string    `json:"agent_name,omitempty"`
	TurnID       string    `json:"turn_id,omitempty"`
	Limit        int       `json:"limit,omitempty"`
	Offset       int64     `json:"offset,omitempty"`
	Forward      bool      `json:"forward,omitempty"`
	TopLevelOnly bool      `json:"top_level_only,omitempty"`
	Since        time.Time `json:"since,omitzero"`
}

// SessionSoulRefreshParams refreshes one session's Soul snapshot through managed CAS.
type SessionSoulRefreshParams struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
	apicontract.SessionSoulRefreshRequest
}

// SessionHealthGetParams identifies one session health row.
type SessionHealthGetParams = SessionTargetParams

// SessionStatusGetParams identifies one authored-context session status row.
type SessionStatusGetParams = SessionTargetParams

// ListLogsParams filters one page of the workspace runtime logs. The default limit is 200 rows. A limit
// above 1,000 reads 1,000 rows. A full page can have more matching rows: send its lowest sequence as
// before_seq to read older rows, or its highest sequence as after_seq to read newer rows.
type ListLogsParams struct {
	WorkspaceID    string    `json:"workspace_id"`
	SessionID      string    `json:"session_id,omitempty"`
	AgentName      string    `json:"agent_name,omitempty"`
	Type           string    `json:"type,omitempty"`
	RunID          string    `json:"run,omitempty"`
	ActorKind      string    `json:"actor_kind,omitempty"`
	ActorID        string    `json:"actor_id,omitempty"`
	Provider       string    `json:"provider,omitempty"`
	Outcome        string    `json:"outcome,omitempty"`
	Component      string    `json:"component,omitempty"`
	ErrorOnly      bool      `json:"error_only,omitempty"`
	AfterSequence  int64     `json:"after_seq,omitempty"`
	BeforeSequence int64     `json:"before_seq,omitempty"`
	Since          time.Time `json:"since,omitzero"`
	Limit          int       `json:"limit,omitempty"`
}

// SkillsListParams filters skills by workspace scope.
type SkillsListParams struct {
	Workspace string `json:"workspace,omitempty"`
	ForAgent  string `json:"for_agent,omitempty"`
}

// ModelsListParams filters daemon-owned model catalog projections.
type ModelsListParams struct {
	ProviderID   string `json:"provider_id,omitempty"`
	SourceID     string `json:"source_id,omitempty"`
	Refresh      bool   `json:"refresh,omitempty"`
	IncludeStale bool   `json:"include_stale,omitempty"`
}

// ModelsRefreshParams requests a daemon-owned model catalog refresh.
type ModelsRefreshParams struct {
	ProviderID string `json:"provider_id,omitempty"`
	SourceID   string `json:"source_id,omitempty"`
	Force      bool   `json:"force,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
}

// ModelsStatusParams filters daemon-owned model catalog source status rows.
type ModelsStatusParams struct {
	ProviderID string `json:"provider_id,omitempty"`
}
