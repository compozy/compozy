package worktree

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

// PlacementBase pins the remote default before asynchronous worktree creation.
func (s *Service) PlacementBase(ctx context.Context, workspaceID, profileID string) (string, bool, error) {
	ws, err := s.resolveProfileWorkspace(ctx, workspaceID, profileID)
	if err != nil {
		return "", false, err
	}
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return "", false, err
	}
	fetch, args, origin, err := s.originFetch(ctx, git)
	if err != nil {
		return "", false, err
	}
	// Use the effective URL from this fetch. The checkout can change origins between requests.
	key, err := NormalizeRepoKey(origin)
	if err != nil {
		// A local checkout can have an origin that no other computer can match.
		key = origin
	}
	cachedHead := fmt.Sprintf("refs/compozy/placement/%x", sha256.Sum256([]byte(key)))
	args = append([]string{"-c", "remote.origin.followRemoteHEAD=never"}, args...)
	args = append(
		args,
		"--no-tags",
		"--no-prune",
		"--no-write-fetch-head",
		"--refmap=",
		originRemote,
		"+HEAD:"+cachedHead,
	)
	fetchErr := fetch.command(ctx, args...)
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	sha, err := s.ResolveCommit(ctx, ws.Root, cachedHead)
	if fetchErr == nil || !errors.Is(err, ErrBaseRefNotFound) {
		return sha, fetchErr != nil, err
	}
	// Before the first successful Auto fetch, use the existing remote-tracking refs.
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
			return sha, true, err
		}
	}
	return "", false, ErrBaseRefNotFound
}
