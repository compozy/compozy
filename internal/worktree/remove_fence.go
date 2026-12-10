package worktree

import (
	"context"
	"errors"
	"fmt"
)

func (s *Service) resolveRemovalTarget(
	ctx context.Context, workspaceID, ref string, mode removalMode,
) (*Worktree, error) {
	item, err := s.Resolve(ctx, workspaceID, ref)
	if err != nil {
		return nil, err
	}
	if !mode.matchesExtensionTarget(item) {
		return nil, ErrNotFound
	}
	return item, nil
}

func (s *Service) readFencedRemovalTarget(ctx context.Context, item Worktree) (Worktree, error) {
	current, err := s.Resolve(ctx, item.WorkspaceID, item.ID)
	if err != nil {
		return Worktree{}, err
	}
	if current.State != StateRemoving {
		return Worktree{}, ErrNotReady
	}
	return *current, nil
}

func (s *Service) requireFencedRemovalTarget(
	ctx context.Context,
	item Worktree,
	final bool,
) (Worktree, error) {
	current, err := s.readFencedRemovalTarget(ctx, item)
	if err == nil {
		return current, nil
	}
	if final {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotReady) {
			return Worktree{}, ErrNotReady
		}
		return Worktree{}, fmt.Errorf("worktree: final removal target read: %w", err)
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotReady) {
		return Worktree{}, err
	}
	return Worktree{}, fmt.Errorf("worktree: reread fenced removal target: %w", err)
}
