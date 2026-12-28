package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// BindChild checks an authorized checkout without changing its files or recorded branch.
// The result reports the current branch or an empty string for a detached HEAD.
// The checkout cannot be removed until the caller accepts the child and calls the returned release function.
func (s *Service) BindChild(ctx context.Context, workspaceID, id string) (_ *Worktree, _ func(), err error) {
	workspace, err := s.resolveWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return nil, nil, err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()

	item, release, err := s.AcquireBindingUsage(ctx, workspace.ID, id)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	if item.ID != id {
		return nil, nil, ErrNotFound
	}
	if item.State == StateMissing || item.Path == "" {
		return nil, nil, ErrMissing
	}
	if item.State != StateReady {
		return nil, nil, ErrNotReady
	}
	info, err := os.Lstat(item.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, ErrMissing
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: inspect child checkout: %w", ErrSafetyCheckFailed, err)
	}
	if !info.IsDir() {
		return nil, nil, ErrAdoptionForeignRepo
	}
	presence, err := s.inspectLinkedCheckout(ctx, commonDir, *item)
	if err != nil {
		return nil, nil, err
	}
	if presence != interruptedCheckoutUsable {
		return nil, nil, ErrAdoptionForeignRepo
	}
	branch, _, err := s.runner.Run(ctx, item.Path, "branch", "--show-current")
	if err != nil {
		return nil, nil, fmt.Errorf("%w: read child checkout branch: %w", ErrStatusUnreadable, err)
	}
	current := *item
	current.Branch = strings.TrimSpace(string(branch))
	return &current, release, nil
}
