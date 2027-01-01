package worktree

import (
	"context"
	"errors"
)

// PlacementBase pins the remote default before asynchronous worktree creation.
func (s *Service) PlacementBase(ctx context.Context, workspaceID, profileID string) (string, bool, error) {
	ws, err := s.resolveProfileWorkspace(ctx, workspaceID, profileID)
	if err != nil {
		return "", false, err
	}
	answer, err := s.CheckMovePrerequisites(ctx, ws, nil)
	if err != nil {
		return "", false, err
	}
	remote, known, err := RemoteDefaultBranch(ctx, ReadGitWith(s.runner, ws.Root))
	if err != nil {
		return "", false, err
	}
	if known && remote.Remote != originRemote {
		return "", false, ErrBaseRefNotFound
	}
	// A repository with a manually added origin can lack origin/HEAD.
	// Use only remote-tracking refs, even when a local branch is ahead.
	for _, name := range defaultBranchNames(repoFact{value: remote.Branch}) {
		ref := RemoteBranch{Remote: originRemote, Branch: name}
		sha, err := s.ResolveCommit(ctx, ws.Root, ref.Ref())
		if !errors.Is(err, ErrBaseRefNotFound) {
			return sha, answer.Fetch == "failed", err
		}
	}
	return "", false, ErrBaseRefNotFound
}
