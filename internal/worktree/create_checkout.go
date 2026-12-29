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
	item *Worktree,
	options CreateOptions,
) error {
	// Cancellation in the queue must undo only the branch. No checkout exists yet.
	start := s.now()
	if err := s.checkoutSlots.Acquire(ctx, 1); err != nil {
		return fmt.Errorf("worktree: wait for a checkout slot: %w", err)
	}
	defer s.checkoutSlots.Release(1)
	if ms := s.now().Sub(start).Milliseconds(); ms > 0 {
		s.logger.InfoContext(ctx, "worktree checkout wait ended",
			logWorktreeIDKey, item.ID, "workspace_id", workspace.ID, "queue_ms", ms)
	}
	if err := s.validateCheckoutDestination(ctx, workspace, *item, options); err != nil {
		return err
	}
	if err := s.setPending(ctx, item, PhaseCheckout); err != nil {
		return err
	}
	return s.addCheckout(ctx, workspace, *item, options.DonorPath)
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
