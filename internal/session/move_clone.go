package session

import (
	"context"

	"github.com/compozy/compozy/internal/worktree"
)

func (s *MoveService) inspectMissingProject(ctx context.Context, in *MoveTargetCheck) (MoveTargetInspection, error) {
	if err := s.worktrees.ValidateMoveOrigin(in.OriginURL); err != nil {
		return MoveTargetInspection{}, err
	}
	if _, err := s.readMoveKey(ctx, in.Source.ComputerID, in.AccountID, in.SourceSigningKID); err != nil {
		return MoveTargetInspection{}, err
	}
	profile, err := s.env.ResolveProjectProfile(ctx, in.ProfileID)
	if err != nil {
		return MoveTargetInspection{}, &MoveError{Code: moveProfileUnavailableCode, Cause: err}
	}
	name := profile
	if s.env.ProfileName != nil {
		name = s.env.ProfileName(ctx, profile)
	}
	// A project that does not exist yet is cloned with only its repository root;
	// none of the source's extra directories are registered, so every portable
	// add-dir token is unavailable and must be warned about before the clone.
	_, permissionWarnings := resolveTargetMovePermissionPolicy(
		in.Session.PermissionPolicy, "", nil,
	)
	return MoveTargetInspection{
		Target:             MoveTarget{MoveComputer: in.Target, ProfileID: profile},
		ProfileName:        name,
		MissingProject:     true,
		PermissionWarnings: permissionWarnings,
	}, nil
}

func (s *MoveService) AddProject(ctx context.Context, repository, origin, requestedProfile string) (MoveTarget, error) {
	ctx, cancel := context.WithTimeout(ctx, worktree.MoveProjectTimeout)
	defer cancel()
	if err := s.checkTargetAvailable(ctx); err != nil {
		return MoveTarget{}, err
	}
	if err := s.worktrees.ValidateMoveOrigin(origin); err != nil {
		return MoveTarget{}, err
	}
	key, err := s.worktrees.OriginKey(ctx, origin)
	if err == nil && key != repository {
		// The SSH host alias of the source is not in the SSH configuration of this computer.
		origin = worktree.ForgeOrigin(origin, repository)
		key, err = worktree.NormalizeRepoKey(origin)
	}
	if err != nil || key != repository {
		return MoveTarget{}, moveError("invalid_request")
	}
	if s.env.ResolveProjectProfile == nil || s.env.RegisterProject == nil {
		return MoveTarget{}, moveError("move_target_not_admitting")
	}
	ctx, unlock, err := s.targetLock(ctx, "project\x00"+repository)
	if err != nil {
		return MoveTarget{}, err
	}
	defer unlock()
	ws, profile, err := s.env.ResolveTarget(ctx, repository, requestedProfile)
	if MoveErrorCode(err) != "move_project_not_found" {
		return MoveTarget{WorkspaceID: ws.ID, WorkspacePath: ws.Root, ProfileID: profile}, err
	}
	profile, err = s.env.ResolveProjectProfile(ctx, requestedProfile)
	if err != nil {
		return MoveTarget{}, &MoveError{Code: "move_profile_unavailable", Cause: err}
	}
	path, err := s.worktrees.CloneOrigin(ctx, s.env.CloneRoot, origin)
	if err != nil {
		return MoveTarget{}, err
	}
	id, err := s.env.RegisterProject(ctx, path, profile)
	if err != nil {
		return MoveTarget{}, &MoveError{Code: "move_clone_failed", Cause: err}
	}
	return MoveTarget{WorkspaceID: id, WorkspacePath: path, ProfileID: profile}, nil
}
