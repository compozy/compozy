package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
)

// gitWorktreeAddCommand is the `git worktree` subcommand that writes a checkout.
const gitWorktreeAddCommand = "add"

// errCreationInterrupted names a pending creation the daemon restart cut short.
var errCreationInterrupted = errors.New("creation interrupted by daemon restart")

// Each donor checkout can run four file workers. The default permits eight workers across repositories.
const defaultCheckoutConcurrency = 2

func (s *Service) checkoutPending(
	ctx context.Context,
	workspace Workspace,
	commonDir string,
	item *Worktree,
	options CreateOptions,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.checkoutSlots.TryAcquire(1) {
		if err := s.resumeQueuedCheckout(ctx, workspace, commonDir, *item); err != nil {
			return err
		}
	}
	defer s.checkoutSlots.Release(1)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.validateCheckoutDestination(ctx, workspace, *item, options); err != nil {
		return err
	}
	if err := s.setPending(ctx, item, PhaseCheckout); err != nil {
		return err
	}
	return s.addCheckout(ctx, workspace, *item, options.DonorPath)
}

var (
	errCreationOwnershipLost       = errors.New("worktree: the queued creation no longer owns its checkout")
	errCreationOwnershipUnverified = errors.New("worktree: cannot verify ownership for checkout rollback")
)

// A stale creation cannot modify a replacement row, checkout or branch.
func preserveQueuedCreation(err error) bool {
	return errors.Is(err, errCreationOwnershipLost) || errors.Is(err, errCreationOwnershipUnverified)
}

// A successful return transfers one slot to checkoutPending. Recheck ownership
// even after cancellation because the caller must still roll back its branch.
func (s *Service) resumeQueuedCheckout(
	ctx context.Context,
	workspace Workspace,
	commonDir string,
	item Worktree,
) error {
	start := s.now()
	waitErr := s.locks.waitForCheckout(ctx, commonDir, createOperationKey(item.WorkspaceID, item.ID), s.checkoutSlots)
	if ms := s.now().Sub(start).Milliseconds(); ms > 0 {
		s.logger.InfoContext(ctx, "worktree checkout wait ended",
			logWorktreeIDKey, item.ID, "workspace_id", workspace.ID, "queue_ms", ms)
	}
	checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultGitTimeout)
	defer cancel()
	readErr := s.readQueuedCreation(checkCtx, item)
	var branchErr error
	if !preserveQueuedCreation(readErr) {
		branchErr = s.verifyQueuedBranch(checkCtx, workspace, commonDir, item)
	}
	if waitErr != nil {
		waitErr = fmt.Errorf("worktree: wait for a checkout slot: %w", waitErr)
	} else if readErr != nil || branchErr != nil {
		s.checkoutSlots.Release(1)
	}
	cause := errors.Join(waitErr, readErr, branchErr)
	if branchErr == nil || !item.CreatedBranch {
		return cause
	}
	// The row still matches, but another checkout may own the branch. Keep it for guarded recovery.
	return errors.Join(
		errCreationOwnershipUnverified,
		cause,
		s.recordCreateFailure(context.WithoutCancel(ctx), item, cause, branchErr),
	)
}

func (s *Service) readQueuedCreation(ctx context.Context, item Worktree) error {
	current, err := s.store.Get(ctx, item.WorkspaceID, item.ID)
	var readErr error
	if err != nil {
		// A failed lookup does not prove replacement. Confirm the live reservation by path before rollback.
		readErr = fmt.Errorf("worktree: read queued creation: %w", err)
		current, err = s.store.GetByPath(ctx, item.WorkspaceID, item.Path)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return errors.Join(errCreationOwnershipUnverified, readErr,
				fmt.Errorf("worktree: verify queued creation by path: %w", err))
		}
	}
	if err != nil || !sameQueuedCreation(current, item) {
		return errors.Join(errCreationOwnershipLost, ErrNotPending, readErr, err)
	}
	return readErr
}

func sameQueuedCreation(current *Worktree, item Worktree) bool {
	return samePendingCreation(current, item) && current.WorkspaceID == item.WorkspaceID &&
		current.Path == item.Path && current.GitDir == item.GitDir && current.Branch == item.Branch &&
		current.CreatedBranch == item.CreatedBranch && current.CreatedHead == item.CreatedHead &&
		current.BaseRef == item.BaseRef && current.RunID == item.RunID && current.Origin == item.Origin
}

func (s *Service) verifyQueuedBranch(ctx context.Context, workspace Workspace, commonDir string, item Worktree) error {
	dir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return err
	}
	if dir != commonDir {
		return errCheckoutReplaced
	}
	entries, err := s.readWorktreeList(ctx, workspace.Root, commonDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Branch == item.Branch {
			return refusal(ErrBranchHeld, entry.Path)
		}
		if entry.Path == item.Path {
			return refusal(ErrPathExists, item.Path)
		}
	}
	_, head, err := s.resolveBaseRef(ctx, workspace.Root, "refs/heads/"+item.Branch)
	if err != nil {
		return err
	}
	if head != item.CreatedHead {
		return refusal(ErrBranchHeld, item.Branch)
	}
	return nil
}

func (s *Service) validateCheckoutDestination(
	ctx context.Context, workspace Workspace, item Worktree, options CreateOptions,
) error {
	if _, err := os.Lstat(item.Path); err == nil {
		return refusal(ErrPathExists, item.Path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("worktree: inspect create path: %w", err)
	}
	return s.validateCreatePath(ctx, workspace, item.Path, options.Path != "", item.ID)
}

// addCheckout runs `git worktree add` under worktrees.checkout_timeout rather
// than the runner's short per-command default: checkout time scales with the
// tree. An interruption can leave a locked checkout with files of unknown origin.
func (s *Service) addCheckout(ctx context.Context, workspace Workspace, item Worktree, donor string) error {
	if donor != "" {
		return s.addDonorCheckout(ctx, workspace, item, donor)
	}
	timeout := s.checkoutTimeout(workspace)
	args := []string{worktreeDescriptorName, gitWorktreeAddCommand, item.Path, item.Branch}
	var stderr []byte
	var err error
	if runner, ok := s.runner.(GitTimeoutRunner); ok {
		_, stderr, err = runner.RunWithTimeout(ctx, workspace.Root, timeout, args...)
	} else {
		_, stderr, err = s.runner.Run(ctx, workspace.Root, args...)
	}
	if err == nil {
		return nil
	}
	detail := diagnostics.RedactAndBound(string(stderr), 2048)
	// Only the runner's own budget names the key; a parent deadline keeps the generic error.
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf(
			"worktree: checkout exceeded worktrees.checkout_timeout (%s); raise it for large repositories: %s: %w",
			timeout, detail, err,
		)
	}
	return fmt.Errorf("worktree: add checkout: %s: %w", detail, err)
}

func (s *Service) checkoutTimeout(workspace Workspace) time.Duration {
	settings, _ := s.worktreeSettings(workspace)
	if settings.CheckoutTimeout > 0 {
		return settings.CheckoutTimeout
	}
	return config.DefaultWorktreesConfig().CheckoutTimeout
}
