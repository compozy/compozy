package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

type RemoveOutcome struct {
	Removed, Retained bool
	Reason            string
}

func (s *Service) RemoveIfMatchesSnapshot(
	ctx context.Context, wt Worktree, expect SnapshotExpectation,
) (RemoveOutcome, error) {
	if wt.ID == "" {
		return RemoveOutcome{Retained: true, Reason: "workspace_root"}, nil
	}
	var outcome RemoveOutcome
	err := s.withRetainedCheckout(
		ctx,
		wt,
		true,
		func(git moveGit, ws Workspace, item Worktree, commonDir string) error {
			if item.State == StateRemoved {
				outcome.Removed = true
				return nil
			}
			if err := s.checkMoveCheckoutInUse(ctx, item, expect); err != nil {
				return err
			}
			if err := s.preRemoveMoveCheckout(ctx, ws, item); err != nil {
				return err
			}
			var same bool
			err := git.withTemporarySnapshot(ctx, true, func(_ moveGit, snapshot moveSnapshot) error {
				same = snapshot.agreesWith(expect)
				return nil
			})
			if errors.Is(err, ErrMoveCaptureUnstable) || isDirtyMoveNestedRepo(err) || (err == nil && !same) {
				outcome = RemoveOutcome{Retained: true, Reason: "changed_after_move"}
				return nil
			}
			if err != nil {
				return err
			}
			if err := s.removeMoveCheckout(ctx, ws, item, commonDir); err != nil {
				return err
			}
			outcome.Removed = true
			return nil
		},
	)
	if errors.Is(err, ErrMoveCheckoutInUse) {
		return RemoveOutcome{Retained: true, Reason: "checkout_in_use"}, nil
	}
	return outcome, err
}

func (s *Service) ReleaseMoveCheckout(
	ctx context.Context, wt Worktree, expect SnapshotExpectation, digest string,
) (ReleasePreview, error) {
	var preview ReleasePreview
	err := s.withRetainedCheckout(
		ctx,
		wt,
		true,
		func(git moveGit, ws Workspace, item Worktree, commonDir string) error {
			if item.State == StateRemoved {
				return nil
			}
			if err := s.checkMoveCheckoutInUse(ctx, item, expect); err != nil {
				return err
			}
			var err error
			preview, err = git.checkReleasePreview(ctx, item, expect, digest)
			if err != nil {
				return err
			}
			if s.hooks != nil {
				if err := s.preRemoveMoveCheckout(ctx, ws, item); err != nil {
					return err
				}
				preview, err = git.checkReleasePreview(ctx, item, expect, digest)
				if err != nil {
					return err
				}
			}
			return s.removeMoveCheckout(ctx, ws, item, commonDir)
		},
	)
	return preview, err
}

func (s *Service) checkMoveCheckoutInUse(ctx context.Context, item Worktree, expect SnapshotExpectation) error {
	if err := s.requireNoActiveSession(ctx, item); err != nil {
		if errors.Is(err, ErrSessionActive) {
			return errors.Join(ErrMoveCheckoutInUse, err)
		}
		return err
	}
	if expect.OtherSessionsBound != nil {
		bound, err := expect.OtherSessionsBound(ctx, item)
		if err != nil {
			return err
		}
		if bound {
			return ErrMoveCheckoutInUse
		}
		return nil
	}
	if err := s.requireNoBoundSession(ctx, item); err != nil {
		if errors.Is(err, ErrSessionBound) {
			return errors.Join(ErrMoveCheckoutInUse, err)
		}
		return err
	}
	return nil
}

func isDirtyMoveNestedRepo(err error) bool {
	_, ok := errors.AsType[*ErrMoveNestedRepoDirty](err)
	return ok
}

func (s *Service) preRemoveMoveCheckout(ctx context.Context, ws Workspace, item Worktree) error {
	if s.hooks == nil {
		return nil
	}
	risk, err := s.removalRisk(ctx, item)
	if err != nil {
		return err
	}
	return s.dispatchGate(ctx, EventPreRemove, HookPreRemovePayload{
		Worktree: eventPayloadFromWorktree(item, ws.Root), Force: true, Risk: risk,
	})
}

func (s *Service) removeMoveCheckout(ctx context.Context, ws Workspace, item Worktree, commonDir string) error {
	// The move journal owns retries, so ordinary keep-branch recovery must never replay this deletion.
	completion := context.WithoutCancel(ctx)
	_, refused, err := s.runFencedRemoval(completion, ws.Root, item, commonDir, removalMode{force: true})
	if err != nil {
		return err
	}
	if refused != nil {
		return ErrRemovalFailed
	}
	return s.finishRemoval(completion, ws, item, removalMode{keepBranch: true})
}

func (s *Service) withRetainedCheckout(
	ctx context.Context, wt Worktree, exclusive bool, use func(moveGit, Workspace, Worktree, string) error,
) error {
	if wt.ID == "" {
		return ErrNotFound
	}
	if exclusive {
		releaseCheckout, err := s.enterCheckout(ctx, wt.Path)
		if err != nil {
			return err
		}
		defer releaseCheckout()
		release, acquired := s.usage.tryAcquireExclusive(worktreeUsageKey(wt.WorkspaceID, wt.ID))
		if !acquired {
			return ErrMoveCheckoutInUse
		}
		defer release()
	}
	ws, err := s.resolveProfileWorkspace(ctx, wt.WorkspaceID, wt.ProfileID)
	if err != nil {
		return err
	}
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return err
	}
	defer unlock()
	item, err := s.Resolve(ctx, wt.WorkspaceID, wt.ID)
	if err != nil {
		return err
	}
	if item.ID != wt.ID || item.Path != wt.Path || item.ProfileID != wt.ProfileID ||
		filepath.Clean(item.Path) == filepath.Clean(ws.Root) {
		return ErrSafetyCheckFailed
	}
	if err := s.verifyRetainedCheckout(ctx, ws, item, commonDir, exclusive); err != nil {
		return err
	}
	git, err := s.moveGit(item.Path)
	if err != nil {
		return err
	}
	return use(git, ws, *item, commonDir)
}

func (s *Service) verifyRetainedCheckout(
	ctx context.Context, ws Workspace, item *Worktree, commonDir string, exclusive bool,
) error {
	if item.State != StateReady && (!exclusive || item.State != StateRemoved && item.State != StateMissing) {
		return ErrNotReady
	}
	if item.State == StateReady || item.State == StateMissing {
		presence, _, err := s.validateRemovalIdentity(ctx, *item, commonDir)
		if err != nil {
			return err
		}
		if presence == checkoutAbsent && exclusive && item.GitDir != "" {
			// Git may finish deleting the checkout before the daemon can persist
			// its tombstone. Only settle an already absent checkout and admin dir.
			if _, err := os.Lstat(item.GitDir); errors.Is(err, os.ErrNotExist) {
				if err := s.finishRemoval(ctx, ws, *item, removalMode{keepBranch: true}); err != nil {
					return err
				}
				item.State = StateRemoved
			}
		}
		if presence != checkoutLive && item.State != StateRemoved {
			return ErrMissing
		}
	}
	return nil
}

func (s *Service) DetachRetained(ctx context.Context, wt Worktree) error {
	return s.detachRetained(ctx, wt, SnapshotExpectation{}, "")
}

func (s *Service) DetachRetainedIfPreviewMatches(
	ctx context.Context, wt Worktree, expect SnapshotExpectation, digest string,
) error {
	if digest == "" {
		return ErrMoveReleasePreviewStale
	}
	return s.detachRetained(ctx, wt, expect, digest)
}

func (s *Service) detachRetained(ctx context.Context, wt Worktree, expect SnapshotExpectation, digest string) error {
	return s.withRetainedCheckout(ctx, wt, true, func(git moveGit, _ Workspace, item Worktree, _ string) error {
		if item.State != StateReady {
			return ErrNotReady
		}
		if err := s.checkMoveCheckoutInUse(ctx, item, expect); err != nil {
			return err
		}
		if digest != "" {
			if _, err := git.checkReleasePreview(ctx, item, expect, digest); err != nil {
				return err
			}
		}
		branch, err := git.moveHeadBranch(ctx)
		if gitExitedWithCode(err, 1) {
			return nil
		}
		if err != nil {
			return err
		}
		if branch != moveHeadsPrefix+item.Branch {
			return ErrMoveBranchRace
		}
		head, err := git.resolveMoveRef(ctx, "HEAD")
		if err != nil {
			return err
		}
		return git.command(ctx, "update-ref", "--no-deref", "HEAD", head, head)
	})
}

func (s *Service) ReattachRetained(ctx context.Context, wt Worktree, branch string) error {
	return s.withRetainedCheckout(
		ctx,
		wt,
		true,
		func(git moveGit, ws Workspace, item Worktree, commonDir string) error {
			if item.State != StateReady || item.Branch != branch {
				return ErrNotReady
			}
			ref := moveHeadsPrefix + branch
			current, err := git.moveHeadBranch(ctx)
			if err == nil && current == ref {
				return nil
			}
			if !gitExitedWithCode(err, 1) {
				return errors.Join(ErrMoveBranchRace, err)
			}
			target, err := s.planMoveBranch(ctx, git, ws, commonDir, branch, item.ID)
			if err != nil {
				return err
			}
			if target != branch {
				return ErrBranchCheckedOutAtRoot
			}
			head, err := git.resolveMoveRef(ctx, "HEAD")
			if err != nil {
				return err
			}
			branchHead, err := git.value(ctx, "show-ref", "--verify", "--hash", ref)
			if err != nil || head != branchHead {
				return errors.Join(ErrMoveBranchRace, err)
			}
			// HEAD and the branch resolve to the same tree, so switch without touching the index or files.
			return git.command(ctx, "symbolic-ref", "HEAD", ref)
		},
	)
}
