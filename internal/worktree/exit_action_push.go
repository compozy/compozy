package worktree

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

func (s *Service) runExitPush(
	ctx context.Context,
	operation ExitOperation,
	action ExitAction,
	item Worktree,
	fork bool,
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
	args, upstream := exitPushTarget(status, item, fork)
	stdout, stderr, err := s.runDeliveryGit(
		ctx, item.Path, s.exitHookOutput(ctx, operation, action, ExitPhasePush), args...,
	)
	if err != nil {
		step.State, step.Output = exitStepFailed, exitCommandOutput(stdout, stderr, err)
		return step, err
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
	if publish {
		args = append(args, "-u")
	}
	if publish || fork {
		// Keep an explicitly tracked parent branch as the PR base.
		args = append(args, originRemote, item.Branch)
	}
	if publish {
		return args, "origin/" + item.Branch
	}
	return args, status.Upstream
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
