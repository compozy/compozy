package worktree

import (
	"context"
	"fmt"
)

func (s *Service) RunDeferredSetup(ctx context.Context, workspaceID, worktreeID string) (SetupState, string, error) {
	item, err := s.Resolve(ctx, workspaceID, worktreeID)
	if err != nil {
		return SetupNone, "", err
	}
	workspace, err := s.resolveProfileWorkspace(ctx, item.WorkspaceID, item.ProfileID)
	if err != nil {
		return SetupNone, "", err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return SetupNone, "", err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return SetupNone, "", err
	}
	defer unlock()
	item, err = s.Resolve(ctx, workspaceID, item.ID)
	if err != nil {
		return SetupNone, "", err
	}
	err = s.runDeferredSetup(ctx, workspace, commonDir, item)
	return item.SetupState, item.SetupError, err
}

func (s *Service) runDeferredSetup(ctx context.Context, workspace Workspace, commonDir string, item *Worktree) error {
	if item.State == StateReady {
		return nil
	}
	if item.State != StatePending || item.PendingPhase != PhaseCopy {
		return ErrNotPending
	}
	presence, _, err := s.validateRemovalIdentity(ctx, *item, commonDir)
	if err != nil {
		return err
	}
	if presence != checkoutLive {
		return ErrMissing
	}
	if err := s.setPending(ctx, item, PhaseSetup); err != nil {
		return err
	}
	var pack *FilePack
	if opts, ok := ctx.Value(delegationSetupKey{}).(delegationSetup); ok {
		pack = opts.pack
	}
	if err := s.completeBootstrap(ctx, workspace, item, true, true, pack); err != nil {
		return err
	}
	s.invalidateDiscovery(workspace.ID)
	s.emit(ctx, EventCreated, *item)
	return nil
}

func (s *Service) completeBootstrap(
	ctx context.Context, workspace Workspace, item *Worktree, explicitPath, copyFiles bool, pack *FilePack,
) error {
	if copyFiles {
		if err := s.copyBootstrapFiles(ctx, workspace, *item, explicitPath, pack); err != nil {
			return err
		}
	}
	if item.PendingPhase != PhaseSetup {
		if err := s.setPending(ctx, item, PhaseSetup); err != nil {
			return err
		}
	}
	setupState, setupError := s.runSetup(ctx, workspace, *item, explicitPath)
	completedAt := s.now().UTC()
	if err := s.store.CompleteCreate(ctx, item.WorkspaceID, item.ID, setupState, setupError, completedAt); err != nil {
		return fmt.Errorf("worktree: complete creation: %w", err)
	}
	item.State, item.PendingPhase = StateReady, PhaseNone
	item.SetupState, item.SetupError = setupState, setupError
	item.UpdatedAt = completedAt
	if setupState == SetupFailed {
		s.emit(ctx, EventSetupFailed, *item)
	}
	return nil
}
