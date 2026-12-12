package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	moveBundlePartName         = "bundle"
	moveCheckoutRetained       = "retained"
	movePolicyUnsupportedCode  = "move_policy_unsupported"
	moveUnsupportedVersionCode = "move_unsupported_version"
	moveProfileUnavailableCode = "move_profile_unavailable"
	moveTimeoutCode            = "move_timeout"
	moveDecisionCommit         = "commit"
	moveDecisionAbort          = "abort"
	moveWriterStopFailedCode   = "move_writer_stop_failed"
	moveWritersChangedCode     = "move_writers_changed"
	moveLocalComputerJSON      = "\"local\""
	sessionStateExpired        = "expired"
	moveBranchHeldCode         = "move_branch_held"
)

const maxMoveAttempts = 3

var (
	ErrMoveConflict             = store.ErrSessionMoveConflict
	ErrMoveNotFound             = errors.New("move_not_found")
	ErrMoveCommitted            = errors.New("move_committed")
	ErrMoveAborted              = errors.New("move_aborted")
	ErrMoveSourceKeyUnavailable = errors.New("move_source_key_unavailable")
	ErrMoveSourceKeyInvalid     = errors.New("move_source_key_invalid")
	ErrMovePrepareInterrupted   = errors.New("move_prepare_interrupted")
)

type MoveError struct {
	Code  string
	Cause error
}

func (e *MoveError) Error() string {
	if e.Cause == nil {
		return e.Code
	}
	return e.Code + ": " + e.Cause.Error()
}

func (e *MoveError) Unwrap() error { return e.Cause }

func moveError(code string) error { return &MoveError{Code: code} }

type MoveJournal interface {
	HasPreparedRetainedCheckout(context.Context, string, string) (bool, error)
	LatestSessionMove(context.Context, string) (store.SessionMove, bool, error)
	ListMovedCheckoutMaintenance(context.Context, time.Time) ([]store.SessionMove, error)
	ListRetainedMoveCheckouts(context.Context, string, string, string) ([]store.SessionMove, error)
	HasOtherMoveCheckoutBinding(context.Context, string, string, string) (bool, error)
	SessionMove(context.Context, string) (store.SessionMove, bool, error)
	InsertSessionMove(context.Context, *store.SessionMove) error
	UpdateSessionMove(context.Context, *store.SessionMove, time.Time, bool) error
	ListOpenSessionMoves(context.Context) ([]store.SessionMove, error)
	ListUnsettledMoveEffects(context.Context) ([]store.SessionMove, error)
	DeleteUnverifiedMoveAbort(context.Context, string) error
}

type MoveWorktrees interface {
	RemoveIfMatchesSnapshot(
		context.Context,
		worktree.Worktree,
		worktree.SnapshotExpectation,
	) (worktree.RemoveOutcome, error)
	PreviewRelease(context.Context, worktree.Worktree, worktree.SnapshotExpectation) (worktree.ReleasePreview, error)
	ReleaseMoveCheckout(
		context.Context,
		worktree.Worktree,
		worktree.SnapshotExpectation,
		string,
	) (worktree.ReleasePreview, error)
	DetachRetainedIfPreviewMatches(context.Context, worktree.Worktree, worktree.SnapshotExpectation, string) error
	ReattachRetained(context.Context, worktree.Worktree, string) error
	DropManagedMoveSnapshot(context.Context, worktree.Worktree, worktree.MoveCapture) error
	Get(context.Context, string, string) (*worktree.Worktree, error)
	MoveOrigin(context.Context, string) (string, error)
	ValidateMoveOrigin(string) error
	CloneOrigin(context.Context, string, string) (string, error)
	EstimateMove(context.Context, worktree.Worktree, int64) (worktree.MoveEstimate, error)
	CountMoveIgnored(context.Context, worktree.Worktree, []string) (*worktree.IgnoredMoveInventory, error)
	CaptureForMove(context.Context, worktree.Worktree, worktree.CaptureOptions) (worktree.MoveCapture, error)
	RebundleForMove(context.Context, worktree.Worktree, worktree.MoveCapture, []string) (worktree.MoveCapture, error)
	DropMoveSnapshot(context.Context, worktree.Worktree, worktree.MoveCapture) error
	PlanMoveBranch(context.Context, worktree.Workspace, string, string) (string, error)
	CheckMovePrerequisites(context.Context, worktree.Workspace, []string) (worktree.MovePrerequisites, error)
	ImportMove(context.Context, worktree.Workspace, worktree.ImportInput) (worktree.Worktree, error)
	RollbackMoveImport(context.Context, worktree.Workspace, worktree.MoveBranchUpdate) error
}

var _ MoveWorktrees = (*worktree.Service)(nil)

type MoveComputer struct {
	ComputerID string `json:"computer_id"`
	Name       string `json:"computer_name,omitempty"`
}

type MoveIdentity struct {
	MoveComputer
	SessionID string `json:"session_id,omitempty"`
}

type MoveGrant struct {
	Local     bool                `json:"local,omitempty"`
	DeviceID  string              `json:"device_id,omitempty"`
	AccountID string              `json:"account_id,omitempty"`
	Scopes    []remoteproto.Scope `json:"scopes,omitempty"`
}

type MoveWriter struct {
	PID       int       `json:"pid,omitempty"`
	StartedAt time.Time `json:"started_at,omitzero"`
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Command   string    `json:"command,omitempty"`
}

// ApprovalID binds a reviewed writer to the process incarnation that was listed.
func (w MoveWriter) ApprovalID() string {
	if w.PID == 0 {
		return w.ID
	}
	return fmt.Sprintf("%s:%d:%d", w.ID, w.PID, w.StartedAt.UnixNano())
}

type MoveMonitor struct {
	Branch      string `json:"branch,omitempty"`
	Undelivered bool   `json:"undelivered,omitempty"`
	ID          string `json:"id,omitempty"`
	Kind        string `json:"kind"`
	Repository  string `json:"repository,omitempty"`
	Number      int    `json:"number,omitempty"`
	Summary     string `json:"summary,omitempty"`
}

type MoveRuntime struct {
	Provider        string      `json:"provider"`
	Model           string      `json:"model"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	Speed           speed.Speed `json:"speed,omitempty"`
	Fallback        bool        `json:"fallback,omitempty"`
	RequestedModel  string      `json:"requested_model,omitempty"`
}

type MoveTarget struct {
	MoveComputer
	WorkspaceID   string `json:"workspace_id"`
	WorkspacePath string `json:"workspace_path"`
	ProfileID     string `json:"profile_id"`
}

type MoveReleaseRetained struct {
	WorktreeID    string `json:"worktree_id"`
	PreviewDigest string `json:"preview_digest"`
}

type MoveAdmission struct {
	Protocol           string               `json:"protocol"`
	ContinuationPrompt string               `json:"continuation_prompt"`
	PromptOrigin       string               `json:"prompt_origin"`
	RequestID          string               `json:"request_id,omitempty"`
	Target             MoveTarget           `json:"target"`
	AddProject         bool                 `json:"add_project,omitempty"`
	ReleaseRetained    *MoveReleaseRetained `json:"release_retained,omitempty"`
	ConfirmedWriters   []MoveWriter         `json:"confirmed_writers"`
	KnownCommits       []string             `json:"known_commits"`
	TargetBranch       string               `json:"target_branch"`
	Runtime            MoveRuntime          `json:"runtime"`
	PolicyDigest       string               `json:"policy_digest"`
	SetupAllowanceMS   int64                `json:"setup_allowance_ms"`
	// TargetAddDirTokensSupported records that the coordinating build confirmed the
	// target advertises session_move/2 and can resolve add-dir tokens. An older
	// coordinator omits it; the source then fails closed for token-bearing policies so
	// the move cannot reach a target that would misread the tokens.
	TargetAddDirTokensSupported bool `json:"target_add_dir_tokens_supported,omitempty"`
}

type MoveAdmitInput struct {
	MoveID, AccountID, ControllerID string
	Source                          MoveIdentity
	Admission                       MoveAdmission
	Grant                           MoveGrant
}

// MoveEnvironment supplies the daemon-owned boundaries behind the session state machine.
type MoveEnvironment struct {
	Attachments           attachments.Store
	SourceKeyID           func(context.Context, MoveIdentity, string) (string, error)
	AccountComputer       func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error)
	ProposalComputer      func(context.Context, string) (name, status string)
	SourceWorkspace       func(context.Context, *Info) (string, error)
	HasActiveExecution    func(context.Context, string) (bool, error)
	HasActiveGoal         func(context.Context, *Info) (bool, error)
	MoveGrantChecker      func(context.Context, MoveGrant) bool
	ListWriters           func(context.Context, *Info) ([]MoveWriter, error)
	StopWriter            func(context.Context, *Info, MoveWriter) error
	ListMonitors          func(context.Context, string) ([]MoveMonitor, error)
	CancelMonitors        func(string)
	RecreatePRMonitor     func(context.Context, string, string, MoveMonitor) error
	ResolveTarget         func(context.Context, string, string) (worktree.Workspace, string, error)
	CloneRoot             string
	ResolveProjectProfile func(context.Context, string) (string, error)
	RegisterProject       func(context.Context, string, string) (string, error)
	TargetAvailable       func(context.Context) error
	ProfileName           func(context.Context, string) string
	ResolveRuntime        func(
		context.Context, MoveTarget, string, store.SessionPermissionPolicy, MoveRuntime,
	) (MoveRuntime, error)
}

type MoveService struct {
	manager       *Manager
	journal       MoveJournal
	worktrees     MoveWorktrees
	options       config.SessionMoveConfig
	env           MoveEnvironment
	keyRetirement sync.RWMutex
}

func NewMoveService(
	manager *Manager,
	journal MoveJournal,
	worktrees MoveWorktrees,
	options config.SessionMoveConfig,
	env MoveEnvironment,
) *MoveService {
	service := &MoveService{manager: manager, journal: journal, worktrees: worktrees, options: options, env: env}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	manager.moveService = service
	manager.pendingMoveStop = func(ctx context.Context, row store.SessionMove) error {
		_, err := service.decideSource(ctx, &row, MoveDecisionInput{Decision: moveDecisionAbort}, true)
		return err
	}
	return service
}

func (s *MoveService) Journal(ctx context.Context, id string) (store.SessionMove, error) {
	row, found, err := s.lookupMoveJournal(ctx, id)
	if err != nil {
		return row, err
	}
	if !found {
		return row, ErrMoveNotFound
	}
	return row, nil
}

func (s *MoveService) lookupMoveJournal(ctx context.Context, id string) (store.SessionMove, bool, error) {
	row, found, err := s.journal.SessionMove(ctx, id)
	if err != nil || !found {
		return row, found, err
	}
	if _, err := remoteproto.MoveProtocol(row.Protocol); err != nil {
		return row, found, fmt.Errorf("session move %s: %w", id, err)
	}
	return row, found, nil
}

func (s *MoveService) ListOpen(ctx context.Context) ([]store.SessionMove, error) {
	return s.journal.ListOpenSessionMoves(ctx)
}

func (s *MoveService) update(ctx context.Context, row *store.SessionMove, seal bool) error {
	previous := row.UpdatedAt
	row.UpdatedAt = s.manager.now()
	if !row.UpdatedAt.After(previous) {
		row.UpdatedAt = previous.Add(time.Nanosecond)
	}
	if err := s.journal.UpdateSessionMove(ctx, row, previous, seal); err != nil {
		row.UpdatedAt = previous
		return err
	}
	return nil
}

func (s *MoveService) sourceLock(ctx context.Context, id string) (context.Context, store.SessionMove, func(), error) {
	row, err := s.Journal(ctx, id)
	if err != nil {
		return ctx, row, nil, err
	}
	if row.Role != store.MoveRoleSource {
		return ctx, row, nil, ErrMoveConflict
	}
	ctx, unlock, err := s.manager.lockMoveAdmission(ctx, row.SessionID, false)
	if err != nil {
		return ctx, row, nil, err
	}
	row, err = s.Journal(ctx, id)
	if err != nil {
		unlock()
	}
	return ctx, row, unlock, err
}

func (s *MoveService) targetLock(ctx context.Context, id string) (context.Context, func(), error) {
	return s.manager.lockMoveAdmission(ctx, "\x00target\x00"+id, false)
}

func (s *MoveService) touchMoveController(ctx context.Context, row *store.SessionMove, controller string) error {
	if controller == "" {
		return nil
	}
	setMoveController(row, controller, s.manager.now())
	return s.update(ctx, row, false)
}

func setMoveController(row *store.SessionMove, id string, now time.Time) {
	if id != "" {
		row.ControllerComputerID, row.ControllerSeenAt = id, now
	}
}

func moveJSON(value any) ([]byte, string, error) {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return nil, "", err
	}
	canonical := jsontext.Value(data)
	if err := canonical.Canonicalize(); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:]), nil
}

func moveJSONText(value any) (string, error) {
	data, _, err := moveJSON(value)
	return string(data), err
}

func validMoveID(id string) bool {
	if len(id) != 29 || id[:3] != "mv_" {
		return false
	}
	for _, ch := range id[3:] {
		switch {
		case ch >= '0' && ch <= '9', ch >= 'A' && ch <= 'Z', ch >= 'a' && ch <= 'z':
			continue
		default:
			return false
		}
	}
	return true
}

func ResolveMoveContinuation(dialog, proposal, source string) (prompt, origin string) {
	switch {
	case dialog != "":
		return dialog, "dialog"
	case proposal != "":
		return proposal, "card"
	default:
		return fmt.Sprintf("Continue where you left off on %s. Check the moved changes first.", source), "default"
	}
}

func (s *MoveService) SourceSigningKeyID(ctx context.Context, source MoveIdentity, account string) (string, error) {
	return s.env.SourceKeyID(ctx, source, account)
}

func MoveContentDigest(value any) (string, error) {
	_, digest, err := moveJSON(value)
	return digest, err
}

func MovePolicyDigest(session MoveSessionSummary) (string, error) {
	if session.PermissionMode == "" {
		return MoveContentDigest(session.PermissionPolicy)
	}
	if err := session.PermissionMode.Validate("session permission mode"); err != nil {
		return "", &MoveError{Code: movePolicyUnsupportedCode, Cause: err}
	}
	return MoveContentDigest(struct {
		Mode   config.PermissionMode         `json:"mode"`
		Policy store.SessionPermissionPolicy `json:"policy"`
	}{Mode: session.PermissionMode, Policy: session.PermissionPolicy})
}

const moveWorkspaceRoot = "."

// moveAdditionalDirTokenPrefix marks a portable extra workspace grant. The value
// after the prefix is the source directory's base name; the target resolves it
// against its own registered additional dirs. It is never an absolute path, so a
// policy carrying tokens passes the preflight "no absolute paths" guard.
const moveAdditionalDirTokenPrefix = "add-dir:"

func moveAdditionalDirToken(base string) string {
	return moveAdditionalDirTokenPrefix + base
}

func parseMoveAdditionalDirToken(path string) (string, bool) {
	base, ok := strings.CutPrefix(path, moveAdditionalDirTokenPrefix)
	return base, ok && base != ""
}

// MovePolicyHasAdditionalDirTokens reports whether a portable move policy carries
// add-dir tokens. A coordinator uses this to gate the move on a target that
// advertises the token-resolution capability.
func MovePolicyHasAdditionalDirTokens(policy store.SessionPermissionPolicy) bool {
	return slices.ContainsFunc(policy.WorkspacePaths, func(path string) bool {
		_, ok := parseMoveAdditionalDirToken(path)
		return ok
	})
}

func sourceMovePermissionPolicy(info *Info, workspaceRoot string) store.SessionPermissionPolicy {
	policy := store.NormalizeSessionLineage(info.ID, info.Lineage).PermissionPolicy
	// The workspace root is generated when a normal session starts. Its equivalent on the
	// destination is the matched workspace root. Other absolute grants are extra registered
	// directories (add_dirs): they cannot be represented by their source-machine path, so
	// encode their base name as a portable token. The target either resolves the token against
	// its own additional dirs or drops the grant with a warning; never refuse the whole move.
	root := filepath.Clean(workspaceRoot)
	for i, path := range policy.WorkspacePaths {
		if !filepath.IsAbs(path) {
			continue
		}
		clean := filepath.Clean(path)
		if clean == root {
			policy.WorkspacePaths[i] = moveWorkspaceRoot
			continue
		}
		policy.WorkspacePaths[i] = moveAdditionalDirToken(filepath.Base(clean))
	}
	return store.NormalizeSessionPermissionPolicy(policy)
}

// MovePermissionWarning describes a non-blocking permission grant that could not
// be represented on the destination. The move continues without that grant.
type MovePermissionWarning struct {
	Code string `json:"code"`
	Path string `json:"path"`
}

const moveAdditionalDirUnavailableCode = "move_additional_dir_unavailable"

// targetMovePermissionPolicy resolves the portable source policy onto the
// destination workspace. The root marker becomes the destination root. An
// additional-dir token is matched against the destination's registered
// additional dirs by base name; exactly one match is rewritten to that absolute
// path. A missing or ambiguous match is dropped and reported as a warning rather
// than refusing the move, so an unmatched grant is never authorized.
func resolveTargetMovePermissionPolicy(
	policy store.SessionPermissionPolicy,
	workspaceRoot string,
	additionalDirs []string,
) (store.SessionPermissionPolicy, []MovePermissionWarning) {
	byBase := make(map[string][]string)
	for _, dir := range additionalDirs {
		if dir = strings.TrimSpace(dir); dir == "" {
			continue
		}
		clean := filepath.Clean(dir)
		byBase[filepath.Base(clean)] = append(byBase[filepath.Base(clean)], clean)
	}

	paths := slices.Clone(policy.WorkspacePaths)
	resolved := make([]string, 0, len(paths))
	var warnings []MovePermissionWarning
	for _, path := range paths {
		if path == moveWorkspaceRoot {
			resolved = append(resolved, workspaceRoot)
			continue
		}
		if base, ok := parseMoveAdditionalDirToken(path); ok {
			matches := byBase[base]
			if len(matches) == 1 {
				resolved = append(resolved, matches[0])
				continue
			}
			warnings = append(warnings, MovePermissionWarning{
				Code: moveAdditionalDirUnavailableCode,
				Path: base,
			})
			continue
		}
		resolved = append(resolved, path)
	}
	policy.WorkspacePaths = resolved
	return policy, warnings
}
