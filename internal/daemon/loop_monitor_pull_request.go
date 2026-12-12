package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/worktree"
)

// loopMonitorPullRequests reads pull requests for Loop monitor waits through the
// same cache and resolver the session surface uses, so one branch shares one read
// per interval and the daemon credential never reaches the Loop.
type loopMonitorPullRequests struct {
	source func() *sessionMonitorPullRequests
}

func (l loopMonitorPullRequests) Branch(
	ctx context.Context,
	workspaceID string,
	profileID string,
) (string, error) {
	source := l.source()
	if source == nil {
		return "", errMonitorPullRequestsUnavailable
	}
	workspace, err := source.reader.resolver.ResolveWorktreeWorkspace(ctx, workspaceID, profileID)
	if err != nil {
		return "", fmt.Errorf("daemon: resolve monitor wait workspace: %w", err)
	}
	if source.reader.runner == nil {
		return "", errMonitorPullRequestsUnavailable
	}
	branch, err := (sessionBranchAdapter{runner: source.reader.runner}).CurrentBranch(ctx, workspace.Root)
	if err != nil {
		return "", fmt.Errorf("daemon: read monitor wait branch: %w", err)
	}
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return "", errors.New("daemon: monitor wait workspace has no feature branch")
	}
	if source.reader.service.IsDefaultBranch(ctx, workspace.Root, branch) {
		return "", errors.New("daemon: monitor wait branch is a default branch")
	}
	return branch, nil
}

func (l loopMonitorPullRequests) Read(
	ctx context.Context,
	workspaceID string,
	profileID string,
	branch string,
) (worktree.PullRequestEntry, error) {
	source := l.source()
	if source == nil {
		return worktree.PullRequestEntry{}, errMonitorPullRequestsUnavailable
	}
	workspace, err := source.reader.resolver.ResolveWorktreeWorkspace(ctx, workspaceID, profileID)
	if err != nil {
		return worktree.PullRequestEntry{}, fmt.Errorf("daemon: resolve monitor wait workspace: %w", err)
	}
	repo, err := source.reader.service.RepoKey(ctx, workspace.Root)
	if err != nil {
		return worktree.PullRequestEntry{}, fmt.Errorf("daemon: read monitor wait repository: %w", err)
	}
	return source.reader.service.RefreshPolled(ctx, worktree.PullRequestKey{
		WorkspaceID: workspaceID, RepoKey: repo, Branch: branch,
	})
}
