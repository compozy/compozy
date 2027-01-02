package terminal

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type ID string
type Mode string
type Signal string
type ActorKind string

// OperatorActorID is the stable human identity used across transports.
const OperatorActorID = "operator"

type EventKind string
type InputRequestID string

const (
	ModePTY  Mode = "pty"
	ModePipe Mode = "pipe"

	terminalAccessRead   = "read"
	terminalAccessWrite  = "write"
	terminalStateRunning = "running"
	terminalStateExited  = "exited"
	terminalViewScreen   = "screen"
	terminalViewTail     = "tail"
	terminalWaitExit     = "exit"
	terminalWaitIdle     = "idle"
	terminalWaitMatch    = "match"

	terminalWaitStillRunning = "still_running"

	SignalINT  Signal = "INT"
	SignalTERM Signal = "TERM"
	SignalKILL Signal = "KILL"
	SignalHUP  Signal = "HUP"

	ActorKindHuman       ActorKind = "human"
	ActorKindAgent       ActorKind = "agent"
	ActorKindRemoteAgent ActorKind = "remote_agent"
	ActorKindSystem      ActorKind = "system"
)

// ActorSource identifies the local run when its terminal is in another scope.
type ActorSource struct {
	WorkspaceID string
	ProfileID   string
}

type RemoteOwner struct {
	ComputerID   string `json:"computer_id,omitempty"`
	ComputerName string `json:"computer_name,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Title        string `json:"title,omitempty"`
}

type Actor struct {
	relaunch       bool
	RemoteVerified bool         `json:"-"`
	TerminalRun    int          `json:"-"`
	Source         *ActorSource `json:"-"`
	SenderKey      string       `json:"-"`
	TurnID         string       `json:"-"`
	Remote         *RemoteOwner `json:"-"`
	Kind           ActorKind    `json:"kind"`
	ID             string       `json:"id"`
	ProfileID      string       `json:"profile_id"`
	SessionID      string       `json:"session_id,omitempty"`
	RunID          string       `json:"run_id,omitempty"`
	Generation     int64        `json:"generation,omitzero"`
}

type Capabilities struct {
	Interactive bool `json:"interactive"`
}

type OpenRequest struct {
	previous *Record
	WS       string
	Worktree string
	Cwd      string
	Shell    string
	Title    string
	Cols     uint16
	Rows     uint16
	Actor    Actor
	// SessionID binds an operator terminal to the session it was opened from. An agent uses its own session.
	SessionID    string
	Capabilities Capabilities
}

type ExecRequest struct {
	automatic      bool
	approvedDigest string
	Restartable    bool
	Ready          *ReadyCheck
	previous       *Record
	Credentials    []credential.FieldBinding
	Worktree       string
	WS             string
	Command        string
	Args           []string
	Cwd            string
	Env            map[string]string
	YieldMs        int
	Visible        bool
	Output         OutputShape
	Approval       string
	Actor          Actor
	Capabilities   Capabilities
}

type OutputShape struct {
	MaxBytes int    `json:"max_bytes,omitzero"`
	Strategy string `json:"strategy,omitempty"`
	Grep     string `json:"grep,omitempty"`
}

type ExecResult struct {
	started *session
	// A fast command can exit before the caller looks up the published run.
	relaunched                 *Info
	BackgroundCleanupFailed    bool      `json:"background_cleanup_failed,omitzero"`
	BackgroundProcessesStopped bool      `json:"background_processes_stopped,omitzero"`
	ExitCode                   *int      `json:"exit_code"`
	Signal                     *string   `json:"signal"`
	Output                     string    `json:"output"`
	Truncated                  bool      `json:"truncated"`
	Untrusted                  bool      `json:"untrusted"`
	Spill                      *SpillRef `json:"spill,omitzero"`
	DurationMs                 int64     `json:"duration_ms"`
	CommandID                  string    `json:"command_id"`
	StillRunning               bool      `json:"still_running,omitzero"`
	InputPending               bool      `json:"input_pending,omitzero"`
	TerminalID                 *ID       `json:"terminal_id"`
}

type SpillRef struct {
	ArtifactID string `json:"artifact_id"`
	Path       string `json:"-"`
	ProfileID  string `json:"-"`
	Bytes      int64  `json:"bytes"`
}

type PromptRunRef struct {
	SessionID  string `json:"session_id"`
	RunID      string `json:"run_id"`
	Generation int64  `json:"generation"`
}

// Owner names the session that opened a terminal. It outlives the run.
type Owner struct {
	senderKey string
	Remote    *RemoteOwner `json:"remote,omitempty"`
	SessionID string       `json:"session_id"`
	// HomeSessionID is the topmost parent session. It equals SessionID when there is no parent.
	HomeSessionID string    `json:"home_session_id"`
	OpenedBy      ActorKind `json:"opened_by"`
}

// Foreground is the program that holds the terminal. It is absent at an idle prompt and after exit.
type Foreground struct {
	Command   string    `json:"command"`
	StartedAt time.Time `json:"started_at"`
}

type Exit struct {
	BackgroundCleanupFailed    bool      `json:"background_cleanup_failed,omitzero"`
	BackgroundProcessesStopped bool      `json:"background_processes_stopped,omitzero"`
	Cause                      string    `json:"cause"`
	Code                       *int      `json:"code,omitzero"`
	Signal                     *string   `json:"signal,omitzero"`
	At                         time.Time `json:"at"`
}

type Info struct {
	LastOperatorInputAt time.Time     `json:"-"`
	Run                 int           `json:"run"`
	Relaunch            *RelaunchInfo `json:"relaunch,omitzero"`
	RestartableSet      bool          `json:"-"`
	Restartable         bool          `json:"restartable"`
	Ended               *Ended        `json:"ended,omitzero"`
	ID                  ID            `json:"id"`
	WS                  string        `json:"workspace_id"`
	ProfileID           string        `json:"profile_id"`
	Title               string        `json:"title"`
	Shell               string        `json:"shell"`
	Cwd                 string        `json:"cwd"`
	Mode                Mode          `json:"mode"`
	State               string        `json:"state"`
	Viewers             int           `json:"viewers"`
	BoundRun            *PromptRunRef `json:"bound_run,omitzero"`
	Owner               *Owner        `json:"owner,omitzero"`
	Foreground          *Foreground   `json:"foreground,omitzero"`
	Capabilities        Capabilities  `json:"capabilities"`
	CreatedAt           time.Time     `json:"created_at"`
	Exit                *Exit         `json:"exit,omitzero"`
}

type AttachOptions struct {
	Mode     string
	Flow     string
	AfterSeq uint64
	Cols     uint16
	Rows     uint16
	Actor    Actor
}

// AttachTicketBinding is the complete immutable scope of one attach grant.
type AttachTicketBinding struct {
	WorkspaceID string
	ProfileID   string
	TerminalID  ID
	Mode        string
}

// AttachTicket is a short-lived, single-use grant minted by the terminal domain.
type AttachTicket struct {
	Token     string
	Binding   AttachTicketBinding
	Actor     Actor
	ExpiresAt time.Time
}

type ReadOptions struct {
	Run          int
	IncludeModes bool
	View         string
	MaxBytes     int
	SinceSeq     uint64
	FromLine     int
	ToLine       int
	Grep         string
}

type ReadResult struct {
	Run          int             `json:"run"`
	Ended        bool            `json:"ended,omitzero"`
	ModePreamble string          `json:"mode_preamble,omitempty"`
	Content      string          `json:"content"`
	Segments     []OutputSegment `json:"segments,omitempty"`
	Seq          uint64          `json:"seq"`
	Truncated    bool            `json:"truncated"`
	Busy         bool            `json:"busy"`
	Untrusted    bool            `json:"untrusted"`
	Spill        *SpillRef       `json:"spill,omitzero"`
	InputPending bool            `json:"input_pending,omitzero"`
}

type WaitCondition struct {
	Until     string
	Pattern   string
	TimeoutMs int
	// ReturnOnInput ends the wait when the daemon asks the operator for input. The result has the
	// reason still_running and InputPending. One request ends only one wait.
	ReturnOnInput bool
}

type WaitResult struct {
	BackgroundCleanupFailed    bool   `json:"background_cleanup_failed,omitzero"`
	BackgroundProcessesStopped bool   `json:"background_processes_stopped,omitzero"`
	Reason                     string `json:"reason"`
	ExitCode                   *int   `json:"exit_code,omitzero"`
	Screen                     string `json:"screen"`
	Untrusted                  bool   `json:"untrusted"`
	InputPending               bool   `json:"input_pending,omitzero"`
}

type InputRequest struct {
	Reason        string
	PromptExcerpt string
	Redact        bool
}

type InputOutcome struct {
	Outcome        InputResolutionOutcome `json:"outcome"`
	Redacted       bool                   `json:"redacted"`
	Length         int                    `json:"length"`
	DeliveredBytes int                    `json:"-"`
}

// InputActorProjection identifies an input requester or resolver without exposing run authority.
type InputActorProjection struct {
	Kind ActorKind `json:"kind"`
	ID   string    `json:"id"`
}

// InputSource names what raised an input request.
type InputSource string

const (
	// InputSourceAgent is a request that an agent made with the request-input tool.
	InputSourceAgent InputSource = "agent"
	// InputSourceDetected is a request that the daemon raised for a prompt it found.
	InputSourceDetected InputSource = "detected"
)

type InputAnswer struct {
	Credential *credential.Ref
	Input      []byte
}

// PendingInputRequest is the profile-scoped public projection of one unresolved prompt.
type PendingInputRequest struct {
	ID            InputRequestID       `json:"id"`
	TerminalID    ID                   `json:"terminal_id"`
	WorkspaceID   string               `json:"workspace_id,omitempty"`
	ProfileID     string               `json:"profile_id"`
	ProfileName   string               `json:"profile_name"`
	Reason        string               `json:"reason"`
	PromptExcerpt string               `json:"prompt_excerpt"`
	Redacted      bool                 `json:"redacted"`
	RequestedAt   time.Time            `json:"requested_at"`
	Requester     InputActorProjection `json:"requester"`
	Source        InputSource          `json:"source,omitempty"`
	ExpiresAt     *time.Time           `json:"expires_at,omitzero"`
	SessionID     string               `json:"session_id,omitempty"`
	HomeSessionID string               `json:"home_session_id,omitempty"`
}

// ResolvedInputRequest is the bounded, secret-free outcome projection of an input request.
type ResolvedInputRequest struct {
	ID          InputRequestID         `json:"id"`
	TerminalID  ID                     `json:"terminal_id"`
	WorkspaceID string                 `json:"workspace_id,omitempty"`
	ProfileID   string                 `json:"profile_id"`
	ProfileName string                 `json:"profile_name"`
	Requester   InputActorProjection   `json:"requester"`
	Outcome     InputResolutionOutcome `json:"outcome"`
	ResolvedBy  InputActorProjection   `json:"resolved_by"`
	Reason      string                 `json:"reason,omitempty"`
	Redacted    bool                   `json:"redacted"`
	Length      int                    `json:"length"`
	RequestedAt time.Time              `json:"requested_at"`
	ResolvedAt  time.Time              `json:"resolved_at"`
}

type RecordingRef struct {
	ID         string     `json:"id"`
	State      string     `json:"state,omitempty"`
	TerminalID ID         `json:"terminal_id"`
	ProfileID  string     `json:"profile_id"`
	Digest     string     `json:"digest"`
	Path       string     `json:"-"`
	StartedAt  time.Time  `json:"started_at"`
	StoppedAt  *time.Time `json:"stopped_at,omitempty"`
	Bytes      int64      `json:"bytes"`
	ExpiresAt  time.Time  `json:"expires_at"`
}

type Frame = terminalwire.Frame

type CommandRow struct {
	ID          string          `json:"command_id"`
	TerminalID  *ID             `json:"terminal_id"`
	ProfileID   string          `json:"profile_id"`
	ProfileName string          `json:"profile_name"`
	Actor       Actor           `json:"actor"`
	Command     string          `json:"command"`
	ArgvDigest  *string         `json:"argv_digest,omitzero"`
	Cwd         string          `json:"cwd"`
	StartedAt   time.Time       `json:"started_at"`
	DurationMs  *int64          `json:"duration_ms"`
	ExitCode    *int            `json:"exit_code"`
	ExitSignal  *string         `json:"signal"`
	ExitCause   string          `json:"exit_cause"`
	DetectedBy  string          `json:"detected_by"`
	Approval    string          `json:"approval"`
	OutputBytes int64           `json:"output_bytes"`
	Truncated   bool            `json:"truncated"`
	RecordingID *string         `json:"recording,omitzero"`
	OutputTail  []OutputSegment `json:"output_tail"`
}

type Query struct {
	CommandID string
	Actor     string
	Since     string
	Terminal  string
	Failed    bool
	Limit     int
	Cursor    string
}

type Page struct {
	Entries []CommandRow `json:"entries"`
	Next    string       `json:"next,omitempty"`
}

type FilterResult struct {
	DisplayBytes []byte
	MarkerFacts  []MarkerFacts
}

type MarkerFacts struct {
	Kind    string
	Command string
	Cwd     string
	Exit    *int
}

type OutputSegmentKind string

const (
	OutputSegmentBytes         OutputSegmentKind = "output"
	OutputSegmentRedactedInput OutputSegmentKind = "redacted_input"
)

type OutputSegment struct {
	Kind       OutputSegmentKind `json:"kind"`
	Text       string            `json:"text,omitempty"`
	Characters int               `json:"characters,omitzero"`
}

type Manager interface {
	Open(ctx context.Context, request OpenRequest) (Handle, error)
	Exec(ctx context.Context, request ExecRequest) (*ExecResult, error)
	Handle(ctx context.Context, workspaceID, profileID string, id ID) (Handle, error)
	Get(ctx context.Context, workspaceID, profileID string, id ID) (*Info, error)
	List(ctx context.Context, workspaceID string, scope store.ReadScope) ([]Info, error)
	Activity(ctx context.Context, workspaceID, profileID string, id ID) (Activity, error)
	CloseIfIdle(
		ctx context.Context, workspaceID string, id ID, actor Actor, signal Signal, revision string,
	) (*Exit, error)
	ActiveRecordings(ctx context.Context, workspaceID string, scope store.ReadScope) ([]RecordingRef, error)
	Close(ctx context.Context, workspaceID string, id ID, actor Actor, signal Signal) (*Exit, error)
	Capabilities(ctx context.Context, workspaceID string) (Capabilities, error)
	MintAttachTicket(ctx context.Context, binding AttachTicketBinding, actor Actor) (AttachTicket, error)
	AttachWithTicket(
		ctx context.Context,
		token string,
		workspaceID string,
		terminalID ID,
		mode string,
		options AttachOptions,
	) (Handle, Subscription, AttachTicket, error)
	RunEnded(ctx context.Context, workspaceID string, actor Actor) int
	SessionRunEnded(ctx context.Context, workspaceID, profileID, sessionID, runID string, generation int64) int
	RuntimeRecovered(ctx context.Context, workspaceID string, previous, current Actor) int
	InputRequests(
		ctx context.Context,
		workspaceID string,
		scope store.ReadScope,
		terminalID ID,
	) ([]PendingInputRequest, error)
	ResolvedInputRequests(
		ctx context.Context,
		workspaceID string,
		scope store.ReadScope,
		terminalID ID,
	) ([]ResolvedInputRequest, error)
	Journal() Journal
	Shutdown(ctx context.Context) error
	Observe(fn func(context.Context, Event))
	ArchiveProfile(ctx context.Context, profileID string) error
	ArchiveWorkspace(ctx context.Context, workspaceID string) error
	PrepareWorkspaceRemoval(
		ctx context.Context,
		workspaceID string,
	) (workspacepkg.UnregisterPreparation, error)
}

type ProfileGuard interface {
	EnsureAvailableID(ctx context.Context, profileID string) error
}
