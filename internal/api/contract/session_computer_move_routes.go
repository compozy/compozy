package contract

import "time"

type ComputerMoveSourceInput struct {
	Computer  string `json:"computer"`
	SessionID string `json:"session_id"`
}

type ComputerMoveTargetInput struct {
	Computer string `json:"computer"`
	Profile  string `json:"profile,omitempty"`
}

type ComputerMoveReleaseInput struct {
	WorktreeID    string `json:"worktree_id"`
	PreviewDigest string `json:"preview_digest"`
}

type StartComputerMoveRequest struct {
	Source           ComputerMoveSourceInput   `json:"source"`
	Target           ComputerMoveTargetInput   `json:"target"`
	Message          string                    `json:"message,omitempty"`
	AddProject       bool                      `json:"add_project,omitzero"`
	ReleaseRetained  *ComputerMoveReleaseInput `json:"release_retained,omitempty"`
	ConfirmedWriters []string                  `json:"confirmed_writers,omitempty"`
	RequestID        string                    `json:"request_id,omitempty"`
	IdempotencyKey   string                    `json:"idempotency_key,omitempty"`
}

type StartComputerMoveResponse struct {
	MoveID    string `json:"move_id"`
	Phase     string `json:"phase"`
	StatusURL string `json:"status_url"`
}

type ComputerMoveRefusal struct {
	Code            string                      `json:"code"`
	Message         string                      `json:"message"`
	Computer        string                      `json:"computer,omitempty"`
	Scope           string                      `json:"scope,omitempty"`
	Writers         []ComputerMoveWriterPayload `json:"writers,omitempty"`
	WritersRevision int64                       `json:"writers_revision,omitzero"`
	Status          string                      `json:"status,omitempty"`
	SupersededBy    string                      `json:"superseded_by,omitempty"`
	CanAddProject   bool                        `json:"can_add_project,omitzero"`
	OriginURL       string                      `json:"origin_url,omitempty"`
}

type ComputerMoveMonitor struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	RecreateOnTarget bool   `json:"recreate_on_target"`
}

type ComputerMoveCapture struct {
	Branch                    string   `json:"branch"`
	UnpushedCommits           int      `json:"unpushed_commits"`
	StagedFiles               int      `json:"staged_files"`
	UnstagedFiles             int      `json:"unstaged_files"`
	EstimatedBytes            int64    `json:"estimated_bytes"`
	RunsInWorkspaceRoot       bool     `json:"runs_in_workspace_root"`
	IgnoredEntries            int      `json:"ignored_entries"`
	IgnoredBytes              int64    `json:"ignored_bytes"`
	IgnoredBytesPartial       bool     `json:"ignored_bytes_partial"`
	IgnoredRegenerablePresent []string `json:"ignored_regenerable_present"`
}

type ComputerMoveProject struct {
	Created     *bool  `json:"created,omitempty"`
	WorkspaceID string `json:"workspace_id"`
	Path        string `json:"path"`
}

type ComputerMoveProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ComputerMoveWarning is a non-blocking notice about a permission grant that
// could not be carried to the destination. The move still proceeds without it.
type ComputerMoveWarning struct {
	Code string `json:"code"`
	Path string `json:"path,omitempty"`
}

type ComputerMoveBranch struct {
	Name       string `json:"name"`
	TargetName string `json:"target_name"`
	State      string `json:"state"`
}

type ComputerMoveRuntime struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Fallback bool   `json:"fallback"`
}

type ComputerMovePreflightTarget struct {
	ComputerID     string                  `json:"computer_id"`
	ComputerName   string                  `json:"computer_name"`
	Status         string                  `json:"status"`
	ReleasePreview *ReleaseCheckoutPreview `json:"release_preview,omitempty"`
	Eligible       bool                    `json:"eligible"`
	Project        *ComputerMoveProject    `json:"project,omitempty"`
	Profile        *ComputerMoveProfile    `json:"profile,omitempty"`
	Branch         *ComputerMoveBranch     `json:"branch,omitempty"`
	Runtime        *ComputerMoveRuntime    `json:"runtime,omitempty"`
	Fetch          string                  `json:"fetch,omitempty"`
	SetupTimeout   string                  `json:"setup_timeout,omitempty"`
	Warnings       []ComputerMoveWarning   `json:"warnings,omitempty"`
	Refusal        *ComputerMoveRefusal    `json:"refusal,omitempty"`
}

type ComputerMovePreflightResponse struct {
	Eligible   bool                          `json:"eligible"`
	Title      string                        `json:"title,omitempty"`
	SourceName string                        `json:"source_name,omitempty"`
	Targets    []ComputerMovePreflightTarget `json:"targets"`
	Capture    *ComputerMoveCapture          `json:"capture,omitempty"`
	Writers    []ComputerMoveWriterPayload   `json:"writers"`
	Monitors   []ComputerMoveMonitor         `json:"monitors"`
	Refusal    *ComputerMoveRefusal          `json:"refusal"`
}

type ComputerMoveParty struct {
	ComputerID   string `json:"computer_id"`
	ComputerName string `json:"computer_name"`
	SessionID    string `json:"session_id"`
	Profile      string `json:"profile,omitempty"`
}

type ComputerMoveProgress struct {
	MoveID      string `json:"move_id"`
	Phase       string `json:"phase"`
	Attempt     int64  `json:"attempt"`
	PrepareStep string `json:"prepare_step"`
	BytesDone   int64  `json:"bytes_done"`
	BytesTotal  int64  `json:"bytes_total"`
}

type ComputerMovePhaseEntry struct {
	Phase   string    `json:"phase"`
	Attempt int64     `json:"attempt"`
	At      time.Time `json:"at"`
	Error   string    `json:"error,omitempty"`
}

type ComputerMoveSetup struct {
	State string `json:"state"`
}

type ComputerMoveMonitorResult struct {
	Recreated []string `json:"recreated"`
	Canceled  []string `json:"cancelled"` //nolint:misspell // Preserve the wire field spelling.
}

type ComputerMoveStatusResponse struct {
	MoveID          string                       `json:"move_id"`
	Phase           string                       `json:"phase"`
	Attempt         int64                        `json:"attempt"`
	Source          ComputerMoveParty            `json:"source"`
	Target          ComputerMoveParty            `json:"target"`
	Branch          string                       `json:"branch,omitempty"`
	TargetBranch    string                       `json:"target_branch,omitempty"`
	UnpushedCommits int                          `json:"unpushed_commits"`
	StagedFiles     int                          `json:"staged_files"`
	UnstagedFiles   int                          `json:"unstaged_files"`
	Bytes           int64                        `json:"bytes"`
	Stopped         []ComputerMoveWriterPayload  `json:"stopped"`
	SourceWorktree  *ComputerMoveWorktreePayload `json:"source_worktree,omitempty"`
	RetainedUntil   time.Time                    `json:"retained_until,omitzero"`
	Runtime         *ComputerMoveRuntime         `json:"runtime,omitempty"`
	Monitors        *ComputerMoveMonitorResult   `json:"monitors,omitempty"`
	Setup           *ComputerMoveSetup           `json:"setup,omitempty"`
	Controller      string                       `json:"controller"`
	Progress        ComputerMoveProgress         `json:"progress"`
	PendingReason   string                       `json:"pending_reason,omitempty"`
	Writers         *ComputerMoveWritersPayload  `json:"writers,omitempty"`
	DeadlineAt      time.Time                    `json:"deadline_at,omitzero"`
	PhaseHistory    []ComputerMovePhaseEntry     `json:"phase_history"`
	LastAttemptAt   time.Time                    `json:"last_attempt_at,omitzero"`
	NextAttemptAt   time.Time                    `json:"next_attempt_at,omitzero"`
	Error           *ComputerMoveRefusal         `json:"error,omitempty"`
}

type ComputerMoveListResponse struct {
	Moves []ComputerMoveStatusResponse `json:"moves"`
}

type CancelComputerMoveResponse struct {
	Phase string `json:"phase"`
}

// ComputerMoveLocation is the verified destination for the moved-session banner.
type ComputerMoveLocation struct {
	Location ComputerMoveParty `json:"location"`
	Hops     int               `json:"hops"`
	LastSeen bool              `json:"last_seen"`
}

type ConfirmComputerMoveRequest struct {
	WritersRevision  int64    `json:"writers_revision"`
	ConfirmedWriters []string `json:"confirmed_writers"`
}

type DismissComputerMoveRequest struct {
	Computer  string `json:"computer,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

type DismissComputerMoveResponse struct {
	Status string `json:"status"`
}
