package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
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

func (s *MoveService) ProjectOrigin(ctx context.Context, root string) (string, error) {
	return s.worktrees.ProjectOrigin(ctx, root)
}

func (s *MoveService) AddProject(
	ctx context.Context,
	repository, origin, requestedProfile string,
) (MoveTarget, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, worktree.MoveProjectTimeout)
	defer cancel()
	stop := context.AfterFunc(s.manager.lifecycleCtx, cancel)
	defer stop()
	if err := s.checkTargetAvailable(ctx); err != nil {
		return MoveTarget{}, false, err
	}
	if err := s.worktrees.ValidateMoveOrigin(origin); err != nil {
		return MoveTarget{}, false, err
	}
	if key, err := worktree.NormalizeRepoKey(origin); err != nil || key != repository {
		return MoveTarget{}, false, moveError("invalid_request")
	}
	if s.env.ResolveProjectProfile == nil || s.env.RegisterProject == nil {
		return MoveTarget{}, false, moveError("move_target_not_admitting")
	}
	ctx, unlock, err := s.targetLock(ctx, projectLockPrefix+repository)
	if err != nil {
		return MoveTarget{}, false, err
	}
	defer unlock()
	ws, profile, err := s.env.ResolveTarget(ctx, repository, requestedProfile)
	if err == nil {
		project := MoveTarget{WorkspaceID: ws.ID, WorkspacePath: ws.Root, ProfileID: profile}
		return project, false, s.finishRegisteredClone(ctx, repository, ws.Root)
	}
	if MoveErrorCode(err) != moveProjectMissing {
		return MoveTarget{}, false, err
	}
	profile, err = s.env.ResolveProjectProfile(ctx, requestedProfile)
	if err != nil {
		return MoveTarget{}, false, &MoveError{Code: moveProfileUnavailableCode, Cause: err}
	}
	project, err := s.resumeProjectClone(ctx, repository)
	if err != nil || project.WorkspaceID != "" {
		project.ProfileID = profile
		return project, false, err
	}
	row, err := s.stageProjectClone(ctx, repository, origin)
	if err != nil {
		if MoveErrorCode(err) != "" {
			return MoveTarget{}, false, err
		}
		return MoveTarget{}, false, &MoveError{Code: cloneFailed, Cause: err}
	}
	project, err = s.publishProjectClone(ctx, row)
	project.ProfileID = profile
	return project, err == nil, err
}

const (
	projectLockPrefix  = "project\x00"
	moveProjectMissing = "move_project_not_found"
	cloneFailed        = "move_clone_failed"
)

func (s *MoveService) recoverProjectClones(ctx context.Context) error {
	if s.env.ResolveTarget == nil || s.env.RegisterProject == nil {
		return nil
	}
	keys, err := s.journal.ListProjectCloneKeys(ctx)
	if err != nil {
		return err
	}
	var result error
	for _, key := range keys {
		result = errors.Join(result, s.recoverProjectClone(ctx, key))
	}
	return result
}

func (s *MoveService) recoverProjectClone(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ctx, unlock, err := s.targetLock(ctx, projectLockPrefix+key)
	if err != nil {
		return err
	}
	defer unlock()
	ws, _, err := s.env.ResolveTarget(ctx, key, "")
	if err == nil {
		return s.finishRegisteredClone(ctx, key, ws.Root)
	}
	if MoveErrorCode(err) != moveProjectMissing {
		return err
	}
	_, err = s.resumeProjectClone(ctx, key)
	return err
}

func (s *MoveService) finishRegisteredClone(ctx context.Context, key, path string) error {
	row, found, err := s.journal.ProjectClone(ctx, key)
	if err != nil || !found {
		return err
	}
	if row.FinalPath != "" && row.FinalPath != path {
		return nil
	}
	return s.discardCloneStage(ctx, row)
}

func (s *MoveService) resumeProjectClone(ctx context.Context, key string) (MoveTarget, error) {
	row, found, err := s.journal.ProjectClone(ctx, key)
	if err != nil || !found {
		return MoveTarget{}, err
	}
	if row.State == projectCloneComplete {
		project, err := s.publishProjectClone(ctx, row)
		if !errors.Is(err, errCloneProof) {
			return project, err
		}
		return MoveTarget{}, s.discardCloneStage(ctx, row)
	}
	return MoveTarget{}, s.discardCloneStage(ctx, row)
}

func (s *MoveService) discardCloneStage(ctx context.Context, row store.ProjectClone) error {
	if err := removeCloneStage(row); err != nil {
		return err
	}
	return s.journal.ForgetProjectClone(ctx, row)
}
