package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

// gitAddLockReason is the lock `git worktree add` holds until its checkout
// completes; a killed add leaves it behind.
const gitAddLockReason = "initializing"

// Keep the original cause for errors.Is and errors.As. Only the redacted
// refusal detail can cross the extension boundary.
type rollbackRefusal struct {
	error
	cause error
}

func (e rollbackRefusal) Unwrap() []error { return []error{e.error, e.cause} }

func creationRollbackRefusal(cause error) error {
	return rollbackRefusal{error: refusal(ErrNotReady, cause.Error()), cause: cause}
}

// retryFailedCreateRollback finishes a rollback a failed row records as
// incomplete. The failed row no longer reserves its path or branch, so it
// touches only what Git still attributes to it and never discards work:
//   - Git must still hold the initialization lock on the recorded path and branch.
//     A partial checkout can contain user files. Rollback requires a clean status,
//     including untracked and ignored files.
//   - Rollback deletes a new branch only if it still points at the recorded
//     commit and no checkout holds it.
//
// Anything it cannot attribute is reported, and the row stays marked.
func (s *Service) retryFailedCreateRollback(ctx context.Context, workspace Workspace, item Worktree) error {
	if item.CreateRollbackError == "" {
		return nil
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
	return s.retryFailedCreateRollbackLocked(ctx, workspace, commonDir, item)
}

func (s *Service) retryFailedCreateRollbackLocked(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree,
) error {
	if item.CreateRollbackError == "" {
		return nil
	}
	if err := s.retryCreationArtifacts(ctx, workspace, commonDir, item); err != nil {
		return err
	}
	if err := s.store.CompleteFailedCreateRollback(ctx, item.WorkspaceID, item.ID, s.now().UTC()); err != nil {
		return fmt.Errorf("worktree: record completed creation rollback: %w", err)
	}
	item.CreateRollbackError = ""
	s.logger.InfoContext(ctx, "worktree creation rollback completed on recovery",
		"workspace_id", item.WorkspaceID, "worktree_id", item.ID)
	s.invalidateDiscovery(item.WorkspaceID)
	s.publishCatalogEvent(CatalogEventUpserted, item)
	return nil
}

func (s *Service) retryCreationArtifacts(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree,
) error {
	if item.State == StatePending && item.PendingPhase == PhaseNone {
		// Git mutations start only after the branch phase has been recorded.
		return nil
	}
	if !creationInRepository(item, commonDir) {
		return errCheckoutReplaced
	}
	entries, err := s.readWorktreeList(ctx, workspace.Root, commonDir)
	if err != nil {
		return err
	}
	branchHeld := false
	for _, entry := range entries {
		if filepath.Clean(entry.Path) != filepath.Clean(item.Path) {
			branchHeld = branchHeld || entry.Branch == item.Branch
			continue
		}
		if err := s.retryCheckoutRollback(ctx, workspace, commonDir, item, entry); err != nil {
			return err
		}
	}
	if _, statErr := os.Lstat(item.Path); statErr == nil {
		return fmt.Errorf("worktree: retry creation rollback: Git does not attribute %s to this creation", item.Path)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("worktree: inspect creation rollback path: %w", statErr)
	}
	if item.CreatedBranch && item.CreatedHead != "" {
		if branchHeld {
			return fmt.Errorf("worktree: retry creation rollback: branch %s is checked out elsewhere", item.Branch)
		}
		if err := s.retryCreatedBranchRollback(ctx, workspace.Root, commonDir, item); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) retryCheckoutRollback(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree, entry GitWorktree,
) error {
	if item.PendingPhase == PhaseBranch {
		return errCheckoutReplaced
	}
	if entry.Branch != item.Branch {
		return fmt.Errorf("worktree: retry creation rollback: %s is checked out on another branch", item.Path)
	}
	if !entry.Locked || entry.LockReason != gitAddLockReason {
		return fmt.Errorf(
			"worktree: retry creation rollback: %s is not attributable to the failed creation",
			item.Path,
		)
	}
	if err := s.checkCreationRollback(ctx, commonDir, item); err != nil {
		return err
	}
	return s.removeCreatedCheckout(ctx, workspace.Root, commonDir, item.Path, 2)
}

// The extra force unlocks an interrupted add. It does not grant permission
// to erase a populated submodule or unpublished history after deinitialization.
func (s *Service) checkCreationRollback(ctx context.Context, commonDir string, item Worktree) error {
	gitDir, err := s.cleanCreationGitDir(ctx, commonDir, item)
	if err != nil || gitDir == "" {
		return err
	}
	if _, err := s.checkSubmoduleConsent(ctx, item, RemovalRisk{}); err != nil {
		return err
	}
	repositories, err := retainedModuleRepositories(ctx, gitDir)
	if err != nil {
		return errors.Join(ErrSafetyCheckFailed, err)
	}
	for repository := range repositories {
		if err := s.checkSubmoduleHistory(ctx, item.Path, repository); err != nil {
			return err
		}
	}
	return nil
}

// Git can finish and release its add lock before the daemon records PhaseCopy.
// Only a pending child still reserves the path and branch. Recover it in place.
func (s *Service) recoverCompletedChildCheckout(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree,
) (bool, error) {
	if item.State != StatePending || item.PendingPhase != PhaseCheckout || item.ExtensionOwner == "" ||
		!item.CreatedBranch || item.CreatedHead == "" {
		return false, nil
	}
	if !creationInRepository(item, commonDir) {
		return false, errCheckoutReplaced
	}
	entries, err := s.readWorktreeList(ctx, workspace.Root, commonDir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if filepath.Clean(entry.Path) != filepath.Clean(item.Path) || entry.Locked {
			continue
		}
		if entry.Main || entry.Detached || entry.Prunable ||
			entry.Branch != item.Branch || entry.HeadSHA != item.CreatedHead {
			return false, errCheckoutReplaced
		}
		return true, s.completeChildRegistration(ctx, workspace, commonDir, item)
	}
	return false, nil
}

func (s *Service) completeChildRegistration(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree,
) error {
	if err := s.validateCreatePath(ctx, workspace, item.Path, false, item.ID); err != nil {
		return err
	}
	gitDir, err := s.cleanCreationGitDir(ctx, commonDir, item)
	if err != nil {
		return err
	}
	if gitDir == "" {
		return errCheckoutReplaced
	}
	item.GitDir = gitDir
	_, placementRoot := s.worktreeSettings(workspace)
	if err := s.recordPendingBranchBase(ctx, workspace, &item, placementRoot, false); err != nil {
		return err
	}
	if err := s.setPending(ctx, &item, PhaseCopy); err != nil {
		return err
	}
	return s.completeInterruptedCheckout(ctx, item)
}

// Verify local files as well as the Git registration before adoption or rollback.
// An absent directory has no identity and only permits cleanup of a stale registration.
func (s *Service) cleanCreationGitDir(ctx context.Context, commonDir string, item Worktree) (string, error) {
	info, err := os.Lstat(item.Path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w: inspect incomplete checkout: %w", ErrSafetyCheckFailed, err)
	}
	if !info.IsDir() {
		return "", errCheckoutReplaced
	}
	identity, err := s.validateAdoptionIdentity(ctx, item.Path, commonDir)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSafetyCheckFailed, err)
	}
	if err := s.rejectCoreWorktreeRedirect(ctx, item.Path); err != nil {
		return "", fmt.Errorf("%w: %w", ErrSafetyCheckFailed, err)
	}
	if item.GitDir != "" && item.GitDir != commonDir && identity.adminGitDir != item.GitDir {
		return "", errCheckoutReplaced
	}
	var decoder statusV2Decoder
	stderr, err := s.readGitRecordsWithStderr(ctx, item.Path, decoder.record, "status", "--porcelain=v2", "--branch",
		"--untracked-files=all", "--ignore-submodules=none", "--ignored=matching", "-z")
	if err != nil {
		return "", fmt.Errorf("%w: inspect incomplete checkout: %w", ErrStatusUnreadable, err)
	}
	// Git can succeed with a warning when it cannot inspect a directory.
	if len(bytes.TrimSpace(stderr)) != 0 {
		return "", ErrStatusUnreadable
	}
	status, err := decoder.finish()
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrStatusUnreadable, err)
	}
	if status.Branch != item.Branch || item.CreatedHead == "" || status.HeadSHA != item.CreatedHead {
		return "", errCheckoutReplaced
	}
	// Normal dirty counts exclude ignored files. A rollback would erase them too.
	if status.DirtyFiles != 0 || decoder.ignoredSeen {
		return "", ErrDirtyRequiresForce
	}
	return identity.adminGitDir, nil
}

// retryCreatedBranchRollback deletes the minted branch only while it still
// points at the recorded head. A missing ref is already rolled back.
func (s *Service) retryCreatedBranchRollback(ctx context.Context, root, commonDir string, item Worktree) error {
	ref := "refs/heads/" + item.Branch
	head, stderr, err := s.runner.Run(ctx, root, gitDirFlag, commonDir, "for-each-ref", "--format=%(objectname)", ref)
	if err != nil {
		return fmt.Errorf(
			"worktree: read branch for creation rollback: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048), err,
		)
	}
	switch strings.TrimSpace(string(head)) {
	case "":
		return nil
	case item.CreatedHead:
	default:
		return fmt.Errorf("worktree: retry creation rollback: branch %s moved past its recorded head", item.Branch)
	}
	if _, stderr, err := s.runner.Run(
		ctx,
		root,
		gitDirFlag,
		commonDir,
		"update-ref",
		"-d",
		ref,
		item.CreatedHead,
	); err != nil {
		return fmt.Errorf(
			"worktree: retry branch rollback: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048), err,
		)
	}
	return nil
}

type interruptedCheckout int

const (
	interruptedCheckoutUsable interruptedCheckout = iota
	interruptedCheckoutGone
	interruptedCheckoutForeign
)

// errCheckoutReplaced names a recorded checkout path that now holds something
// other than this creation's linked worktree; recovery leaves it in place.
var errCheckoutReplaced = errors.New("the checkout path no longer holds this creation's linked worktree; left in place")

// inspectInterruptedCheckout classifies an interrupted copy/setup row's
// checkout. Errors that do not prove a replacement are returned so the row
// stays pending for the next boot instead of being rolled back.
func (s *Service) inspectInterruptedCheckout(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
) (interruptedCheckout, error) {
	info, err := os.Lstat(item.Path)
	if errors.Is(err, os.ErrNotExist) {
		return interruptedCheckoutGone, nil
	}
	if err != nil {
		return 0, fmt.Errorf("worktree: inspect interrupted checkout: %w", err)
	}
	if !info.IsDir() {
		return interruptedCheckoutForeign, nil
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return 0, err
	}
	presence, err := s.inspectLinkedCheckout(ctx, commonDir, item)
	if err != nil || presence != interruptedCheckoutUsable {
		return presence, err
	}
	// The row records its branch; a checkout switched elsewhere (or detached,
	// which reads as HEAD) holds other files and is not this creation's.
	head, stderr, err := s.runner.Run(ctx, item.Path, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return 0, fmt.Errorf(
			"worktree: read interrupted checkout branch: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048), err,
		)
	}
	if strings.TrimSpace(string(head)) != item.Branch {
		return interruptedCheckoutForeign, nil
	}
	return interruptedCheckoutUsable, nil
}

// inspectLinkedCheckout checks the recorded Git identity independently of the current branch.
func (s *Service) inspectLinkedCheckout(
	ctx context.Context, commonDir string, item Worktree,
) (interruptedCheckout, error) {
	// Git records canonical paths, so compare against the resolved checkout.
	canonical, err := filepath.EvalSymlinks(item.Path)
	if err != nil {
		return 0, fmt.Errorf("worktree: resolve interrupted checkout: %w", err)
	}
	identity, err := s.validateAdoptionIdentity(ctx, canonical, commonDir)
	if err != nil || filepath.Clean(identity.adminGitDir) != filepath.Clean(item.GitDir) {
		return interruptedCheckoutForeign, nil
	}
	if err := s.rejectCoreWorktreeRedirect(ctx, item.Path); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrSafetyCheckFailed, err)
	}
	return interruptedCheckoutUsable, nil
}
