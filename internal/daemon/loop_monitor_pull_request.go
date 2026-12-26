package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

// monitorWaitChecksGrace is how long a commit must stay without checks before the wait accepts that
// it has none. The forge creates the checks of a pushed commit some seconds after the push.
const monitorWaitChecksGrace = 90 * time.Second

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
	since time.Time,
) (worktree.PullRequestEntry, error) {
	source := l.source()
	if source == nil {
		return worktree.PullRequestEntry{}, errMonitorPullRequestsUnavailable
	}
	workspace, err := source.reader.resolver.ResolveWorktreeWorkspace(ctx, workspaceID, profileID)
	if err != nil {
		return worktree.PullRequestEntry{}, fmt.Errorf("daemon: resolve monitor wait workspace: %w", err)
	}
	repo, err := source.reader.service.WorkspaceRepoKey(ctx, workspaceID, workspace.Root)
	if err != nil {
		return worktree.PullRequestEntry{}, fmt.Errorf("daemon: read monitor wait repository: %w", err)
	}
	return source.reader.service.RefreshPolled(ctx, worktree.PullRequestKey{
		WorkspaceID: workspaceID, RepoKey: repo, Branch: branch,
	}, since)
}

// pullRequestSettleGate accepts an observation only when it describes the commit that the wait is
// about. After a push the forge can still report the result of the commit before it, or a new
// commit that has no checks yet.
type pullRequestSettleGate struct {
	until string
	// head is the declared commit id, complete or abbreviated. An empty head accepts each commit.
	head  string
	since time.Time

	seenHead string
	seenAt   time.Time
}

func (g *pullRequestSettleGate) settled(
	observedAt time.Time,
	payload *contract.SessionPullRequestPayload,
) bool {
	if observedAt.Before(g.since) {
		return false
	}
	if g.seenAt.IsZero() || payload.HeadSHA != g.seenHead {
		g.seenHead, g.seenAt = payload.HeadSHA, observedAt
	}
	if !strings.HasPrefix(strings.ToLower(payload.HeadSHA), strings.ToLower(g.head)) {
		return false
	}
	if !monitorPullRequestSettled(g.until, payload) {
		return false
	}
	switch g.until {
	case dsl.MonitorPRChecksSettled, dsl.MonitorPRReadyToMerge:
		return payload.Checks.State != session.ChecksNone ||
			observedAt.Sub(g.seenAt) >= monitorWaitChecksGrace
	default:
		return true
	}
}
