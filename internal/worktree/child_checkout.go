package worktree

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

const CallerHeadBase = "caller_head"

// ChildBaseMode records the source of a reserved child's base before session acceptance.
// An empty mode requires an exact ref match because the source is unknown.
type ChildBaseMode string

const (
	ChildBaseExplicit   ChildBaseMode = "explicit"
	ChildBaseCallerHead ChildBaseMode = CallerHeadBase
)

func (options CreateOptions) childBaseMode() ChildBaseMode {
	if options.BaseFromCallerHead {
		return ChildBaseCallerHead
	}
	return ChildBaseExplicit
}

// ChildCheckoutBase takes one snapshot of the caller's tracked and untracked changes.
// An explicit ref is resolved from the workspace root by the create path.
func (s *Service) ChildCheckoutBase(ctx context.Context, path, base string) (string, int, error) {
	if _, err := s.commonDir(ctx, path); err != nil {
		return "", 0, err
	}
	status, stderr, err := s.readCheckoutStatus(ctx, path, nil)
	if err != nil {
		return "", 0, fmt.Errorf("worktree: read caller status: %s: %w",
			diagnostics.RedactAndBound(string(stderr), setupDiagnosticLimit), err)
	}
	if base == CallerHeadBase {
		base = status.HeadSHA
		if base == "" {
			return "", 0, ErrRepoHasNoCommits
		}
	}
	return base, status.DirtyFiles, nil
}

// CreateOrAdoptChild checks and materializes a caller-assigned worktree ID under the repository lock.
func (s *Service) CreateOrAdoptChild(
	ctx context.Context, workspaceID string, options CreateOptions,
) (*Worktree, bool, error) {
	if _, err := s.capability.Check(ctx); err != nil {
		return nil, false, err
	}
	if strings.HasPrefix(options.Branch, "-") || strings.HasPrefix(options.BaseRef, "-") {
		return nil, false, refusal(ErrRefInvalid, "worktree branch and base cannot start with a hyphen")
	}
	workspace, err := s.resolveWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, false, err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return nil, false, err
	}
	release, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return nil, false, err
	}
	defer release()

	existing, err := s.store.Get(ctx, workspace.ID, options.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, false, err
	}
	if existing != nil {
		return s.adoptChildUnderLock(ctx, workspace, commonDir, *existing, options)
	}
	return s.createChildUnderLock(ctx, workspace, commonDir, options)
}

func (s *Service) createChildUnderLock(
	ctx context.Context, workspace Workspace, commonDir string, options CreateOptions,
) (*Worktree, bool, error) {
	if _, stderr, err := s.runner.Run(
		ctx,
		workspace.Root,
		"check-ref-format",
		"refs/heads/"+options.Branch,
	); err != nil {
		return nil, false, refusal(ErrRefInvalid, diagnostics.RedactAndBound(string(stderr), setupDiagnosticLimit))
	}
	item, err := s.prepareCreate(ctx, workspace, options)
	if err != nil {
		return nil, false, err
	}
	item.ChildBaseMode = options.childBaseMode()
	options.skipBootstrapCopy = true
	created, err := s.createUnderLock(ctx, workspace, commonDir, item, options)
	return created, err == nil, err
}

func (s *Service) adoptChildUnderLock(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree, options CreateOptions,
) (*Worktree, bool, error) {
	if !childCheckoutMatches(item, options) {
		return nil, false, refusal(ErrNameTaken, "worktree id belongs to a different creation")
	}
	// caller_head can move between attempts. The assigned ID pins the first base.
	options.BaseRef = item.BaseRef
	if item.State == StateReady {
		presence, err := s.inspectInterruptedCheckout(ctx, workspace, item)
		if err != nil {
			return nil, false, err
		}
		if presence != interruptedCheckoutUsable {
			return nil, false, errCheckoutReplaced
		}
		return &item, false, nil
	}
	if item.State == StateRemoving || s.getCreateOperation(workspace.ID, item.ID) != nil ||
		s.locks.checkoutQueued(commonDir, item) {
		return nil, false, refusal(ErrOperationInProgress, "worktree is not available for adoption")
	}
	if item.State == StateFailed {
		if err := s.retryFailedCreateRollbackLocked(ctx, workspace, commonDir, item); err != nil {
			return nil, false, creationRollbackRefusal(err)
		}
		return s.restartChildUnderLock(ctx, workspace, commonDir, item, options)
	}
	if item.State != StatePending {
		return nil, false, ErrNotReady
	}
	return s.adoptPendingChild(ctx, workspace, commonDir, item, options)
}

func (s *Service) adoptPendingChild(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree, options CreateOptions,
) (*Worktree, bool, error) {
	completed, err := s.recoverCompletedChildCheckout(ctx, workspace, commonDir, item)
	if err != nil {
		return nil, false, creationRollbackRefusal(err)
	}
	if completed {
		ready, err := s.Get(ctx, workspace.ID, item.ID)
		return ready, false, err
	}
	if item.PendingPhase == PhaseCopy || item.PendingPhase == PhaseSetup {
		presence, err := s.inspectInterruptedCheckout(ctx, workspace, item)
		if err != nil {
			return nil, false, err
		}
		switch presence {
		case interruptedCheckoutForeign:
			return nil, false, errCheckoutReplaced
		case interruptedCheckoutUsable:
			if err := s.completeInterruptedCheckout(ctx, item); err != nil {
				return nil, false, err
			}
			ready, err := s.Get(ctx, workspace.ID, item.ID)
			return ready, false, err
		case interruptedCheckoutGone:
			// The branch can remain after Git removed the checkout.
		}
	}
	if err := s.retryCreationArtifacts(ctx, workspace, commonDir, item); err != nil {
		return nil, false, creationRollbackRefusal(err)
	}
	return s.restartChildUnderLock(ctx, workspace, commonDir, item, options)
}

func restartedChild(item Worktree, at time.Time) Worktree {
	item.State, item.PendingPhase, item.GitDir = StatePending, PhaseNone, ""
	item.SetupState, item.SetupError = SetupNone, ""
	item.CreateError, item.CreateRollbackError = "", ""
	item.CreatedAt, item.UpdatedAt = at, at
	return item
}

func (s *Service) restartChildUnderLock(
	ctx context.Context, workspace Workspace, commonDir string, previous Worktree, options CreateOptions,
) (*Worktree, bool, error) {
	if previous.CreatedHead == "" || options.ExistingBranch != "" {
		return nil, false, ErrNotReady
	}
	at := s.now().UTC()
	if !at.After(previous.CreatedAt) {
		at = previous.CreatedAt.Add(time.Nanosecond)
	}
	item := restartedChild(previous, at)
	if err := s.validateCreateDestination(ctx, workspace, commonDir, item, options); err != nil {
		return nil, false, err
	}
	if err := s.dispatchGate(ctx, EventPreCreate, eventPayloadFromWorktree(item, workspace.Root)); err != nil {
		return nil, false, err
	}
	// Keep the previous row through validation and the gate. One conditional
	// update commits the new attempt without releasing its ID or original base.
	if err := s.store.RestartChildCreation(ctx, previous, at); err != nil {
		return nil, false, err
	}
	s.publishCatalogEvent(CatalogEventUpserted, item)
	options.skipBootstrapCopy = true
	created, err := s.finishPendingUnderLock(ctx, workspace, commonDir, item, options)
	return created, err == nil, err
}

func childCheckoutMatches(item Worktree, options CreateOptions) bool {
	if item.ChildBaseMode != "" && item.ChildBaseMode != options.childBaseMode() {
		return false
	}
	sameBase := item.BaseRef == strings.TrimSpace(options.BaseRef) ||
		(item.ChildBaseMode == ChildBaseCallerHead && item.CreatedHead != "" && item.BaseRef == item.CreatedHead)
	return item.ID == options.ID && item.ProfileID == options.ProfileID && item.Origin == OriginManual &&
		item.ExtensionOwner == options.ExtensionOwner &&
		item.Name == DeriveNames(options.Name).Directory && item.Branch == options.Branch &&
		item.CreatedBranch && sameBase
}

// UndoChildCreation releases the exact creation that a failed session accept owns.
func (s *Service) UndoChildCreation(ctx context.Context, created *Worktree) error {
	releaseUsage, acquired := s.usage.tryAcquireExclusive(worktreeUsageKey(created.WorkspaceID, created.ID))
	if !acquired {
		return ErrOperationInProgress
	}
	defer releaseUsage()
	workspace, err := s.resolveWorkspace(ctx, created.WorkspaceID)
	if err != nil {
		return err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return err
	}
	release, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return err
	}
	defer release()
	current, err := s.Get(ctx, workspace.ID, created.ID)
	if err != nil {
		return err
	}
	if err := s.undoChildUnderLock(ctx, workspace, commonDir, current, created); err != nil {
		s.logger.WarnContext(ctx, "Child checkout rollback did not complete",
			"worktree_id", current.ID, "path", diagnostics.RedactAndBound(current.Path, setupDiagnosticLimit),
			logErrorKey, diagnostics.RedactAndBound(err.Error(), setupDiagnosticLimit))
		return err
	}
	return nil
}

func (s *Service) undoChildUnderLock(
	ctx context.Context, workspace Workspace, commonDir string, current, created *Worktree,
) error {
	if current.State != StateReady || current.ID != created.ID || current.GitDir != created.GitDir ||
		!current.CreatedAt.Equal(created.CreatedAt) {
		return ErrOperationInProgress
	}
	if err := s.requireNoActiveSession(ctx, *current); err != nil {
		return err
	}
	if err := s.requireNoBoundSession(ctx, *current); err != nil {
		return err
	}
	presence, err := s.inspectInterruptedCheckout(ctx, workspace, *current)
	if err != nil {
		return err
	}
	if presence != interruptedCheckoutUsable {
		return errCheckoutReplaced
	}
	head, dirty, err := s.ChildCheckoutBase(ctx, current.Path, CallerHeadBase)
	if err != nil {
		return errors.Join(ErrStatusUnreadable, err)
	}
	if dirty != 0 {
		return ErrDirtyRequiresForce
	}
	if head != current.CreatedHead {
		return ErrUnpushedRequiresForce
	}
	targets, err := s.creationRollbackTargets(ctx, workspace.Root, commonDir, *current)
	if err != nil {
		return err
	}
	if targets.checkout == nil {
		return errCheckoutReplaced
	}
	// Keep the ready record until Git accepts the removal. A refusal must never
	// put a populated checkout on the interrupted-create rollback path.
	if err := s.removeCreatedCheckout(ctx, workspace.Root, commonDir, current.Path, 0); err != nil {
		return err
	}
	if err := s.rollbackCreatedBranch(ctx, workspace.Root, commonDir, targets.ref, current.CreatedHead); err != nil {
		return err
	}
	changed, err := s.store.CompareAndSwapState(ctx, current.WorkspaceID, current.ID,
		StateReady, StatePending, s.now().UTC())
	if err != nil {
		return err
	}
	if !changed {
		return ErrOperationInProgress
	}
	if err := s.store.DeletePending(ctx, current.WorkspaceID, current.ID); err != nil {
		return err
	}
	s.invalidateDiscovery(current.WorkspaceID)
	s.emit(ctx, EventCreationCanceled, *current)
	return nil
}

// ValidateChildWorktreeID rejects ambiguous refs and names before a lookup by ID.
func ValidateChildWorktreeID(id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
		return refusal(ErrRefInvalid, "worktree id must be a single identifier")
	}
	return nil
}
