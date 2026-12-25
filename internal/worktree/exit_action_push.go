package worktree

import (
	"context"
	"fmt"
	"strings"
)

func (s *Service) runExitPush(
	ctx context.Context,
	operation ExitOperation,
	action ExitAction,
	item Worktree,
) (ExitStepResult, error) {
	step := ExitStepResult{Phase: ExitPhasePush, State: exitStepCompleted}
	status, err := s.readCurrentGitStatus(ctx, item.Path)
	if err != nil {
		step.State, step.Output = exitStepFailed, err.Error()
		return step, err
	}
	afterCommit := action == ExitActionCommitPush
	if !afterCommit && status.HasUpstream && valueOrZero(status.Ahead) == 0 {
		step.State, step.Reason = exitStepSkipped, "already up to date"
		return step, nil
	}
	// Older branches can track the base that they started from. Such an upstream is not a place to push to, unless it
	// is the remote branch with the same name.
	publish := !status.HasUpstream ||
		(status.Upstream == item.BaseRef && !remoteBranchNamed(status.Upstream, item.Branch))
	args := []string{string(ExitPhasePush)}
	if publish {
		args = append(args, "-u", "origin", item.Branch)
	}
	stdout, stderr, err := s.runDeliveryGit(
		ctx, item.Path, s.exitHookOutput(ctx, operation, action, ExitPhasePush), args...,
	)
	if err != nil {
		step.State, step.Output = exitStepFailed, exitCommandOutput(stdout, stderr, err)
		return step, err
	}
	step.Upstream = status.Upstream
	if publish {
		step.Upstream = "origin/" + item.Branch
	}
	sha, shaStderr, shaErr := s.runner.Run(ctx, item.Path, "rev-parse", "HEAD")
	if shaErr != nil {
		step.State = exitStepFailed
		step.Output = exitCommandOutput(sha, shaStderr, shaErr)
		return step, fmt.Errorf("worktree: read pushed HEAD: %w", shaErr)
	}
	step.SHA = strings.TrimSpace(string(sha))
	return step, nil
}
