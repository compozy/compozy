package worktree

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

const (
	reasonForkDestination = "Set one push URL for origin that points to the planned repository fork."
	reasonForkReceipt     = "Git did not confirm the push destination. Check the branch in the repository fork."
)

func (s *Service) runExitPush(
	ctx context.Context,
	operation ExitOperation,
	action ExitAction,
	item Worktree,
	plan *ExitPlan,
) (ExitStepResult, error) {
	step := ExitStepResult{Phase: ExitPhasePush, State: exitStepCompleted}
	status, err := s.readCurrentGitStatus(ctx, item.Path)
	if err != nil {
		step.State, step.Output = exitStepFailed, err.Error()
		return step, err
	}
	// Porcelain reports the current symbolic HEAD in branch.head. The user
	// can switch branches after the plan and before this push.
	if status.Detached || status.Branch == "" || status.Branch != item.Branch {
		step.State, step.Output = exitStepFailed, reasonBranchMismatch
		return step, refusal(ErrExitActionInvalid, reasonBranchMismatch)
	}
	current := status.HasUpstream && valueOrZero(status.Ahead) == 0
	fork := plan.baseRemote != ""
	if fork {
		origin, err := s.forkPushStatus(ctx, item)
		if err != nil {
			step.State, step.Output = exitStepFailed, err.Error()
			return step, err
		}
		current = origin.HasUpstream && valueOrZero(origin.Ahead) == 0
	}
	if action != ExitActionCommitPush && current {
		step.State, step.Reason = exitStepSkipped, "already up to date"
		return step, nil
	}
	// A commit hook can change the route after the plan was built.
	var repository string
	if fork {
		repository = s.forkPushRepository(ctx, item.Path, plan)
		if repository == "" {
			step.State, step.Output = exitStepFailed, reasonForkDestination
			return step, refusal(ErrSafetyCheckFailed, step.Output)
		}
	}
	args, upstream := exitPushTarget(status, item, fork)
	stdout, stderr, err := s.runDeliveryGit(
		ctx, item.Path, s.exitHookOutput(ctx, operation, action, ExitPhasePush), args...,
	)
	if err != nil {
		step.State, step.Output = exitStepFailed, exitCommandOutput(stdout, stderr, err)
		return step, err
	}
	if fork && !s.forkPushConfirmed(ctx, stdout, repository, item.Branch) {
		step.State, step.Output = exitStepFailed, reasonForkReceipt
		return step, refusal(ErrSafetyCheckFailed, step.Output)
	}
	step.Upstream = upstream
	sha, shaStderr, shaErr := s.runner.Run(ctx, item.Path, "rev-parse", "HEAD")
	if shaErr != nil {
		step.State = exitStepFailed
		step.Output = exitCommandOutput(sha, shaStderr, shaErr)
		return step, fmt.Errorf("worktree: read pushed HEAD: %w", shaErr)
	}
	if strings.TrimSpace(string(sha)) != status.HeadSHA {
		step.State, step.Output = exitStepFailed, "HEAD changed during the push. Check the remote branch."
		return step, refusal(ErrExitActionInvalid, step.Output)
	}
	step.SHA = status.HeadSHA
	return step, nil
}

func exitPushTarget(status GitStatus, item Worktree, fork bool) ([]string, string) {
	// An older branch can track its base. Publish it under its own name.
	publish := !status.HasUpstream ||
		(!fork && status.Upstream == item.BaseRef && !remoteBranchNamed(status.Upstream, item.Branch))
	args := []string{string(ExitPhasePush)}
	if fork {
		args = append(args, "--porcelain")
	}
	if publish {
		args = append(args, "-u")
	}
	if fork {
		// Name one branch and keep the tracking relationship with the parent.
		ref := "refs/heads/" + item.Branch
		args = append(args, originRemote, ref+":"+ref)
	} else if publish {
		args = append(args, originRemote, item.Branch)
	}
	if publish {
		return args, "origin/" + item.Branch
	}
	return args, status.Upstream
}

func (s *Service) guardForkPushActions(ctx context.Context, path string, plan *ExitPlan) {
	if plan.baseRemote == "" {
		return
	}
	for index := range plan.Actions {
		row := &plan.Actions[index]
		if row.Enabled && (row.Action == ExitActionCommitPush || row.Action == ExitActionPush) &&
			s.forkPushRepository(ctx, path, plan) == "" {
			row.Enabled, row.BlockedReason = false, reasonForkDestination
		}
	}
}

// Git expands pushInsteadOf and pushurl here. Each configured push URL would
// receive a write. Never include the raw URL in a plan or an error.
func (s *Service) forkPushRepository(ctx context.Context, path string, plan *ExitPlan) string {
	if len(plan.RemoteURLs) == 0 || plan.Forge == nil {
		return ""
	}
	expected, err := NormalizeRepoKey(s.hosts.remote(ctx, plan.RemoteURLs[0]))
	if err != nil || !strings.HasPrefix(expected, gitHubHost+"/"+strings.ToLower(plan.Forge.HeadOwner)+"/") {
		return ""
	}
	raw, _, err := s.runner.Run(ctx, path, "remote", "get-url", "--push", "--all", originRemote)
	target := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if err != nil || target == "" || strings.ContainsAny(target, " \t\r\n\x00") {
		return ""
	}
	actual, err := NormalizeRepoKey(s.hosts.remote(ctx, target))
	if err != nil || actual != expected {
		return ""
	}
	return expected
}

// Confirm the destination and branch from Git's porcelain report. A successful
// command and the local HEAD alone do not identify the receiving repository.
func (s *Service) forkPushConfirmed(ctx context.Context, report []byte, repository, branch string) bool {
	ref := "refs/heads/" + branch
	destination, published := false, false
	for line := range strings.Lines(string(report)) {
		if remote, found := strings.CutPrefix(line, "To "); found {
			actual, err := NormalizeRepoKey(s.hosts.remote(ctx, strings.TrimSpace(remote)))
			if destination || err != nil || actual != repository {
				return false
			}
			destination = true
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) == 3 && fields[1] == ref+":"+ref {
			published = fields[0] == "*" || fields[0] == " " || fields[0] == "="
		}
	}
	return destination && published
}

// A fork can track a parent branch for comparison. Publication always uses
// the fork branch on origin, independently of that tracking configuration.
func (s *Service) forkPushStatus(ctx context.Context, item Worktree) (GitStatus, error) {
	ref := originRefPrefix + item.Branch
	_, _, err := s.runner.Run(ctx, item.Path, "show-ref", "--verify", "--quiet", ref)
	if gitExitedWithCode(err, 1) {
		return GitStatus{}, nil
	}
	if err != nil {
		return GitStatus{}, fmt.Errorf("%w: read fork branch: %w", ErrStatusUnreadable, err)
	}
	raw, _, err := s.runner.Run(ctx, item.Path, "rev-list", "--left-right", "--count", "HEAD..."+ref)
	if err != nil {
		return GitStatus{}, fmt.Errorf("%w: compare fork branch: %w", ErrStatusUnreadable, err)
	}
	counts := strings.Fields(string(raw))
	if len(counts) != 2 {
		return GitStatus{}, ErrStatusUnreadable
	}
	ahead, aheadErr := strconv.Atoi(counts[0])
	behind, behindErr := strconv.Atoi(counts[1])
	if aheadErr != nil || behindErr != nil || ahead < 0 || behind < 0 {
		return GitStatus{}, ErrStatusUnreadable
	}
	return GitStatus{HasUpstream: true, Ahead: &ahead, Behind: &behind}, nil
}
