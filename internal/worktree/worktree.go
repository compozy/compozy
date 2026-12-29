package worktree

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

type State string

const worktreeDescriptorName = "worktree"

const (
	StatePending   State = "pending"
	StateReady     State = "ready"
	StateFailed    State = "failed"
	StateRemoving  State = "removing"
	StateMissing   State = "missing"
	StateRemoved   State = "removed"
	StateDismissed State = "dismissed"
)

type Origin string

const (
	OriginManual  Origin = "manual"
	OriginPerRun  Origin = "per_run"
	OriginAdopted Origin = "adopted"
)

type PendingPhase string

const (
	PhaseNone     PendingPhase = ""
	PhaseBranch   PendingPhase = "branch"
	PhaseCheckout PendingPhase = "checkout"
	PhaseCopy     PendingPhase = "copy"
	PhaseSetup    PendingPhase = "setup"
)

type SetupState string

const (
	SetupNone   SetupState = "none"
	SetupOK     SetupState = "ok"
	SetupFailed SetupState = "failed"
)

type Worktree struct {
	ID              string
	ProfileID       string
	ProfileName     string
	ProfileColor    string
	ProfileIcon     string
	ProfileEmoji    string
	ProfileArchived bool
	WorkspaceID     string
	Name            string
	Branch          string
	Path            string
	// GitDir records the canonical common directory until Git assigns the linked checkout its own admin directory.
	GitDir       string
	State        State
	PendingPhase PendingPhase
	Origin       Origin
	SetupState   SetupState
	SetupError   string
	// CreateError keeps the redacted cause of a failed creation until dismissal.
	CreateError string
	// CreateRollbackError is non-empty while that creation's rollback is
	// incomplete; boot reconciliation retries it until it clears.
	CreateRollbackError string
	BaseRef             string
	ChildBaseMode       ChildBaseMode `json:"-"`
	CreatedBranch       bool
	RunNamespace        string
	CreatedHead         string
	RunID               string
	ExtensionOwner      string
	// RemovalKeepsBranch marks a removing row whose removal keeps its branch, so an
	// interrupted removal finishes in the same mode after a daemon restart.
	RemovalKeepsBranch bool
	// A submodule request keeps the branch, but its approval expires on restart.
	RemovalNeedsConfirmation bool `json:"-"`
	RemovalGuarded           bool
	RemovalLandedIn          string
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// CreateFailure reports a failed creation's cause and, while it is
// incomplete, its rollback error.
func (w Worktree) CreateFailure() string {
	if w.CreateRollbackError == "" {
		return w.CreateError
	}
	return w.CreateError + "; rollback incomplete: " + w.CreateRollbackError
}

type Status struct {
	WorktreeID  string
	Branch      *string
	Detached    *bool
	HeadSHA     *string
	DirtyFiles  *int
	Insertions  *int
	Deletions   *int
	HasUpstream *bool
	Ahead       *int
	AheadOfBase *int
	Behind      *int
	ReadError   string
	RefreshedAt *time.Time
}

// IsStale reports whether the cached Git snapshot is older than the consumer's
// freshness window. A missing timestamp is always unknown and therefore stale.
func (s Status) IsStale(now time.Time, ttl time.Duration) bool {
	return timestampIsStale(s.RefreshedAt, now, ttl)
}

type ForgeChecks struct {
	State                   string
	Passed, Failed, Pending int
	FailedNames             []string
}

// ForgeReview is one submitted review; forge text in it is untrusted.
type ForgeReview struct {
	ID, Author, State, Commit string
	IsBot                     bool
	SubmittedAt               *time.Time
}

// ForgeReviewThread is one unresolved thread and the commit it was opened on.
type ForgeReviewThread struct{ ID, Commit string }

// ForgeReviews is optional provider review activity; it is never cached, so only a
// live Refresh carries it.
type ForgeReviews struct {
	Items             []ForgeReview
	Threads           []ForgeReviewThread
	UnresolvedThreads int
	Truncated         bool
}

type ForgeStatus struct {
	// The origin-only lookup verified this rename when it accepted the PR facts.
	CanonicalOrigin string `json:"-"`
	Title           string
	Checks          *ForgeChecks
	Reviews         *ForgeReviews
	// ReviewsUnavailable reports a failed review read, as opposed to a provider without reviews.
	ReviewsUnavailable bool
	ReviewDecision     string
	Mergeable          string
	UpdatedAt          *time.Time
	Selection          string
	WorktreeID         string
	Provider           string
	PRNumber           *int
	PRState            *string
	PRURL              string
	Head               string
	Base               string
	HeadSHA            string
	Draft              *bool
	Merged             *bool
	FetchedAt          *time.Time
}

// IsStale reports whether the cached forge snapshot is older than the
// consumer's freshness window. It never performs network I/O.
func (s ForgeStatus) IsStale(now time.Time, ttl time.Duration) bool {
	return timestampIsStale(s.FetchedAt, now, ttl)
}

func timestampIsStale(observedAt *time.Time, now time.Time, ttl time.Duration) bool {
	if observedAt == nil || ttl <= 0 {
		return true
	}
	return !now.Before(observedAt.Add(ttl))
}

type ExitOperation struct {
	RunID       string
	ID          string
	ProfileID   string
	WorkspaceID string
	WorktreeID  string
	Action      string
	State       string
	StartedAt   time.Time
	FinishedAt  *time.Time
}

type PendingUpdate struct {
	Phase         PendingPhase
	Branch        string
	GitDir        string
	BaseRef       string
	CreatedBranch bool
	RunNamespace  string
	CreatedHead   string
}

// Store owns workspace-predicated persistence for the worktree domain.
type Store interface {
	RemoveMissing(context.Context, string, string, time.Time) (bool, error)
	Insert(context.Context, Worktree) error
	Get(context.Context, string, string) (*Worktree, error)
	GetByPath(context.Context, string, string) (*Worktree, error)
	// PathOwnedByAnyWorkspace reports whether a live record in any workspace owns the path.
	PathOwnedByAnyWorkspace(context.Context, string) (bool, error)
	List(context.Context, string) ([]Worktree, error)
	// ListUnremoved is List without the tombstones of removed worktrees, which only accumulate.
	ListUnremoved(context.Context, string) ([]Worktree, error)
	ListRecoverable(context.Context) ([]Worktree, error)
	DeletePending(context.Context, string, string) error
	DeleteRunMaterialization(context.Context, string, string, string) error
	UpdatePending(context.Context, string, string, PendingUpdate) error
	CompleteCreate(context.Context, string, string, SetupState, string, time.Time) error
	// FailCreate moves a pending row to failed and records the creation cause
	// and, when its rollback is incomplete, the rollback error.
	FailCreate(context.Context, string, string, string, string, time.Time) error
	// RestartChildCreation atomically reserves the original base for another attempt.
	RestartChildCreation(context.Context, Worktree, time.Time) error
	// CompleteFailedCreateRollback clears a failed row's incomplete rollback.
	CompleteFailedCreateRollback(context.Context, string, string, time.Time) error
	CompareAndSwapState(context.Context, string, string, State, State, time.Time) (bool, error)
	// FenceRemoval moves a ready row to removing with its removal mode, unless an
	// exit action is running on it; it reports whether the fence was taken.
	FenceRemoval(ctx context.Context, workspaceID, id string, keepBranch bool, updatedAt time.Time) (bool, error)
	FenceSubmoduleRemoval(ctx context.Context, workspaceID, id string, updatedAt time.Time) (bool, error)
	SetState(context.Context, string, string, State, time.Time) error
	SaveStatus(context.Context, string, string, Status) error
	GetStatus(context.Context, string, string) (*Status, error)
	// ListStatuses returns the cached statuses of a workspace by worktree ID.
	ListStatuses(ctx context.Context, workspaceID string, includeRemoved bool) (map[string]Status, error)
	InsertExitOperation(context.Context, ExitOperation) error
	FinishExitOperation(context.Context, string, string, string, string, time.Time) (bool, error)
	ListRunningExitOperations(context.Context) ([]ExitOperation, error)
	FailRunningExitOperations(context.Context, time.Time) error
}

var (
	ErrGitUnavailable         = errors.New("worktree_git_unavailable")
	ErrGitVersionUnsupported  = errors.New("worktree_git_version_unsupported")
	ErrWorkspaceNotGitBacked  = errors.New("workspace_not_git_backed")
	ErrNameTaken              = errors.New("worktree_name_taken")
	ErrPathExists             = errors.New("worktree_path_exists")
	ErrBranchHeld             = errors.New("branch_held_by_worktree")
	ErrBranchCheckedOutAtRoot = errors.New("branch_checked_out_at_root")
	ErrBaseRefNotFound        = errors.New("base_ref_not_found")
	ErrRepoHasNoCommits       = errors.New("repo_has_no_commits")
	ErrNotFound               = errors.New("worktree_not_found")
	ErrNotReady               = errors.New("worktree_not_ready")
	ErrPending                = errors.New("worktree_pending")
	ErrMissing                = errors.New("worktree_missing")
	ErrRefInvalid             = errors.New("worktree_ref_invalid")
	ErrAdoptionMainCheckout   = errors.New("adoption_main_checkout")
	ErrAdoptionForeignRepo    = errors.New("adoption_foreign_repository")
	ErrAdoptionUnreadable     = errors.New("adoption_unreadable")
	ErrDiscoveredRegistered   = errors.New("worktree_registered")
	ErrDiscoveredChanged      = errors.New("worktree_discovered_changed")
	ErrOperationInProgress    = errors.New("worktree_operation_in_progress")
	ErrSessionActive          = errors.New("worktree_session_active")
	ErrSessionBound           = errors.New("worktree_session_bound")
	ErrStatusUnreadable       = errors.New("worktree_status_unreadable")
	ErrDirtyRequiresForce     = errors.New("worktree_dirty_requires_force")
	ErrUnpushedRequiresForce  = errors.New("worktree_unpushed_requires_force")
	ErrSafetyCheckFailed      = errors.New("worktree_safety_check_failed")
	ErrRemovalFailed          = errors.New("worktree_removal_failed")
	// ErrCheckoutOrphaned names a checkout directory whose .git link is gone
	// while Git still registers it, usually after an interrupted removal.
	ErrCheckoutOrphaned      = errors.New("worktree_checkout_orphaned")
	ErrPerRunMaterialization = errors.New("per_run_materialization_failed")
	ErrConfigInvalid         = errors.New("worktree_config_invalid")
	ErrDeniedByHook          = errors.New("worktree_denied_by_hook")
	ErrNotPending            = errors.New("worktree_not_pending")
	ErrForgeUnavailable      = errors.New("forge_unavailable")
	ErrForge                 = errors.New("forge_error")
	ErrExitActionInvalid     = errors.New("worktree_exit_action_invalid")

	ErrSubmodulesRequireConfirmation = errors.New("worktree_submodules_require_confirmation")
)

type RefusalError struct {
	Cause  error
	Detail string
}

func (e *RefusalError) Error() string {
	if e == nil || e.Cause == nil {
		return "worktree operation refused"
	}
	if e.Detail == "" {
		return e.Cause.Error()
	}
	return fmt.Sprintf("%s: %s", e.Cause, e.Detail)
}

func (e *RefusalError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func refusal(cause error, detail string) error {
	return &RefusalError{Cause: cause, Detail: redact.String(detail)}
}
