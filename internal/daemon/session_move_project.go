package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (d *Daemon) bindSessionMoveProject(state *bootState, env *session.MoveEnvironment) {
	env.CloneRoot = state.cfg.Session.Move.ResolveCloneRoot(d.homePaths)
	env.ResolveProjectProfile = func(ctx context.Context, requested string) (string, error) {
		if state.profiles == nil {
			return resolveSessionMoveProfile(ctx, nil, "", requested)
		}
		input := profile.ResolveInput{Lens: profile.Lens{Kind: profile.SelectionLensGlobal}}
		if requested != "" {
			if _, err := state.profiles.ProfileName(ctx, requested); err == nil {
				input.SessionProfileID = requested
			} else if errors.Is(err, profile.ErrNotFound) {
				input.Flag = requested
			} else {
				return "", err
			}
		}
		resolved, err := state.profiles.Resolve(ctx, input)
		return resolved.Profile.ID, err
	}
	env.RegisterProject = func(ctx context.Context, path, profileID string) (string, error) {
		project, err := state.workspaceResolver.Register(ctx, workspacepkg.RegisterOptions{RootDir: path})
		if err != nil || state.profiles == nil {
			return project.ID, err
		}
		return project.ID, state.profiles.PutSelection(ctx, profile.Selection{
			Lens: profile.SelectionLensWorkspace, WorkspaceID: project.ID, ProfileID: profileID,
		})
	}
}
