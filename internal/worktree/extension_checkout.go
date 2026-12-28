package worktree

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

var ErrUnmerged = errors.New("worktree_unmerged")

type guardedRemovalStore interface {
	FenceGuardedRemoval(context.Context, string, string, string, time.Time) (bool, error)
}

// LandingWorktreePrefix distinguishes managed checkout IDs from session IDs in the durable removal fence.
const LandingWorktreePrefix = "worktree:"

type landingSessionReader interface {
	LandingSessionWorktree(context.Context, string, string, string) (string, error)
}

// RemoveForExtension applies the guarded removal rules without force or a branch override.
func (s *Service) RemoveForExtension(ctx context.Context, target *Worktree, landedIn string) error {
	_, err := s.remove(ctx, target.WorkspaceID, target.ID, removalMode{
		guarded: true, landedIn: landedIn, extensionTarget: target,
	})
	return err
}

// discardFailedCreate keeps the ownership check, rollback and dismissal under
// the repository lock. A retry can reuse the ID only after this operation ends.
func (s *Service) discardFailedCreate(ctx context.Context, item Worktree, mode removalMode) error {
	workspace, err := s.resolveProfileWorkspace(ctx, item.WorkspaceID, item.ProfileID)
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
	current, err := s.resolveRemovalTarget(ctx, item.WorkspaceID, item.ID, mode)
	if err != nil {
		return err
	}
	if current.State != StateFailed {
		return ErrNotReady
	}
	if err := s.checkGuardedRemoval(ctx, *current, mode); err != nil {
		return err
	}
	if err := s.retryFailedCreateRollbackLocked(ctx, workspace, commonDir, *current); err != nil {
		return creationRollbackRefusal(err)
	}
	return s.dismissUnderUsage(ctx, current.WorkspaceID, current.ID)
}

func (m removalMode) matchesExtensionTarget(item *Worktree) bool {
	target := m.extensionTarget
	return target == nil || (item.ID == target.ID && item.ProfileID == target.ProfileID &&
		item.ExtensionOwner == target.ExtensionOwner && item.CreatedAt.Equal(target.CreatedAt))
}

func (s *Service) fenceRemoval(ctx context.Context, item Worktree, mode removalMode) (bool, error) {
	if mode.forceSubmodules {
		return s.store.FenceSubmoduleRemoval(ctx, item.WorkspaceID, item.ID, s.now().UTC())
	}
	if !mode.guarded {
		return s.store.FenceRemoval(ctx, item.WorkspaceID, item.ID, mode.keepBranch, s.now().UTC())
	}
	db, ok := s.store.(guardedRemovalStore)
	if !ok {
		return false, ErrSafetyCheckFailed
	}
	return db.FenceGuardedRemoval(ctx, item.WorkspaceID, item.ID, mode.landedIn, s.now().UTC())
}

func (s *Service) checkGuardedRemoval(ctx context.Context, item Worktree, mode removalMode) error {
	if !mode.guarded && !mode.preservesBranch() {
		return nil
	}
	if err := s.requireNoActiveSession(ctx, item); err != nil {
		return err
	}
	if err := s.requireNoBoundSession(ctx, item); err != nil {
		return err
	}
	return s.checkLandedRemoval(ctx, item, mode)
}

func (s *Service) checkLandedRemoval(ctx context.Context, item Worktree, mode removalMode) error {
	if mode.landedIn == "" {
		return nil
	}
	path, err := s.landingCheckout(ctx, item, mode.landedIn)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSafetyCheckFailed, err)
	}
	if err := s.verifyLandingRepository(ctx, item.Path, path); err != nil {
		return fmt.Errorf("%w: %w", ErrSafetyCheckFailed, err)
	}
	_, head, err := s.resolveBaseRef(ctx, item.Path, removalHeadRef)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSafetyCheckFailed, err)
	}
	_, _, err = s.runner.Run(ctx, path, "merge-base", "--is-ancestor", head, removalHeadRef)
	switch {
	case err == nil:
		return nil
	case gitExitedWithCode(err, 1):
		return ErrUnmerged
	default:
		return fmt.Errorf("%w: check landing commit: %w", ErrSafetyCheckFailed, err)
	}
}

func (s *Service) verifyLandingRepository(ctx context.Context, source, target string) error {
	from, err := s.commonDir(ctx, source)
	if err != nil {
		return err
	}
	to, err := s.commonDir(ctx, target)
	if err != nil {
		return err
	}
	if from != to || filepath.Clean(source) == filepath.Clean(target) {
		return errors.New("landing must be verified against a different checkout in the same repository")
	}
	return nil
}

func (s *Service) landingCheckout(ctx context.Context, item Worktree, sessionID string) (string, error) {
	id, direct := strings.CutPrefix(sessionID, LandingWorktreePrefix)
	if direct {
		if id == "" {
			return "", ErrNotFound
		}
	} else {
		reader, ok := s.sessions.(landingSessionReader)
		if !ok {
			return "", errors.New("landing session reader is unavailable")
		}
		var err error
		id, err = reader.LandingSessionWorktree(ctx, item.WorkspaceID, item.ProfileID, sessionID)
		if err != nil {
			return "", err
		}
	}
	if id != "" {
		target, err := s.store.Get(ctx, item.WorkspaceID, id)
		if err != nil {
			return "", err
		}
		if target == nil || target.ID != id || target.WorkspaceID != item.WorkspaceID ||
			(direct && target.ExtensionOwner != "") ||
			target.State != StateReady ||
			target.ProfileID != item.ProfileID ||
			filepath.Clean(target.Path) == filepath.Clean(item.Path) {
			return "", errors.New("landing checkout is unavailable")
		}
		return target.Path, nil
	}
	workspace, err := s.resolveProfileWorkspace(ctx, item.WorkspaceID, item.ProfileID)
	return workspace.Root, err
}

// ExtensionFacts reads live checkout status without emitting a workspace invalidation.
func (s *Service) ExtensionFacts(ctx context.Context, item *Worktree) (ahead, changed int, remote bool, err error) {
	if item.State != StateReady {
		return 0, 0, false, ErrNotReady
	}
	if _, err := s.capability.Check(ctx); err != nil {
		return 0, 0, false, err
	}
	status := s.collectStatus(ctx, *item)
	if status.ReadError != "" {
		return 0, 0, false, ErrStatusUnreadable
	}
	branches, _, err := s.runner.Run(ctx, item.Path, "branch", "-r", "--contains", removalHeadRef)
	if err != nil {
		return 0, 0, false, fmt.Errorf("%w: inspect remote containment: %w", ErrSafetyCheckFailed, err)
	}
	return valueOrZero(status.AheadOfBase) + valueOrZero(status.Ahead), valueOrZero(status.DirtyFiles),
		strings.TrimSpace(string(branches)) != "", nil
}
