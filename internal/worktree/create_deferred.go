package worktree

import "context"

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
	if err := s.completeBootstrap(ctx, workspace, item, true, true); err != nil {
		return err
	}
	s.invalidateDiscovery(workspace.ID)
	s.emit(ctx, EventCreated, *item)
	return nil
}
