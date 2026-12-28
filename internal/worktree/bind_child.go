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
func (s *Service) BindChild(ctx context.Context, workspaceID, id string) (*Worktree, error) {
	workspace, err := s.resolveWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return nil, err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	item, release, err := s.AcquireBindingUsage(ctx, workspace.ID, id)
	if err != nil {
		return nil, err
	}
	defer release()
	if item.ID != id {
		return nil, ErrNotFound
	}
	if item.State == StateMissing || item.Path == "" {
		return nil, ErrMissing
	}
	if item.State != StateReady {
		return nil, ErrNotReady
	}
	info, err := os.Lstat(item.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, fmt.Errorf("%w: inspect child checkout: %w", ErrSafetyCheckFailed, err)
	}
	if !info.IsDir() {
		return nil, ErrAdoptionForeignRepo
	}
	presence, err := s.inspectLinkedCheckout(ctx, commonDir, *item)
	if err != nil {
		return nil, err
	}
	if presence != interruptedCheckoutUsable {
		return nil, ErrAdoptionForeignRepo
	}
	branch, _, err := s.runner.Run(ctx, item.Path, "branch", "--show-current")
	if err != nil {
		return nil, fmt.Errorf("%w: read child checkout branch: %w", ErrStatusUnreadable, err)
	}
	current := *item
	current.Branch = strings.TrimSpace(string(branch))
	return &current, nil
}
