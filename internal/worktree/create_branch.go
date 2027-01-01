package worktree

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

func (s *Service) resolvePendingBranch(
	ctx context.Context,
	workspaceRoot string,
	item *Worktree,
	options CreateOptions,
) error {
	item.CreatedBranch = options.ExistingBranch == ""
	if item.CreatedBranch {
		baseRef, baseHead, err := s.resolveBaseRef(ctx, workspaceRoot, item.BaseRef)
		if err != nil {
			return err
		}
		item.BaseRef, item.CreatedHead = baseRef, baseHead
		return nil
	}
	head, stderr, err := s.runner.Run(ctx, workspaceRoot, "rev-parse", "--verify", item.Branch+"^{commit}")
	if err != nil {
		return refusal(ErrBaseRefNotFound, diagnostics.RedactAndBound(string(stderr), 2048))
	}
	item.CreatedHead = strings.TrimSpace(string(head))
	return nil
}

// The reservation records intent. A command that never starts cannot create a branch.
func (s *Service) startPendingBranch(
	ctx context.Context, workspace Workspace, commonDir string, item *Worktree, placementRoot string, explicitPath bool,
) error {
	item.GitDir = commonDir
	if err := s.setPending(ctx, item, PhaseBranch); err != nil {
		item.CreatedBranch = false
		return err
	}
	if err := s.ensurePlacementParent(ctx, workspace, *item, placementRoot, explicitPath); err != nil {
		item.CreatedBranch = false
		return err
	}
	if !item.CreatedBranch {
		return nil
	}
	if err := s.revalidateMutationPath(ctx, workspace, *item, placementRoot, explicitPath); err != nil {
		item.CreatedBranch = false
		return err
	}
	if err := ctx.Err(); err != nil {
		item.CreatedBranch = false
		return err
	}
	base := item.BaseRef
	if item.ExtensionOwner != "" {
		base = item.CreatedHead
	}
	// Git can report the same error for a duplicate branch and an ambiguous upstream after creation.
	_, stderr, err := s.runner.Run(ctx, workspace.Root, "branch", item.Branch, base, "--no-track")
	if err != nil {
		status, exited := gitExitStatus(err)
		item.CreatedBranch = !errors.Is(err, errGitStart) &&
			(errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || (exited && status < 0))
		return refusal(ErrBaseRefNotFound, diagnostics.RedactAndBound(string(stderr), 2048))
	}
	// Extension children track their pinned base after checkout.
	if item.ExtensionOwner != "" || !remoteBranchNamed(item.BaseRef, item.Branch) {
		return nil
	}
	return s.autoTrackPendingBranch(ctx, workspace.Root, *item)
}

func (s *Service) autoTrackPendingBranch(ctx context.Context, root string, item Worktree) error {
	mode, stderr, err := s.runner.Run(ctx, root, "config", "--get", "--default=true", "branch.autoSetupMerge")
	if err != nil {
		return s.autoTrackFailure(ctx, item.ID, stderr, err)
	}
	// An explicit upstream overrides Git's policy. A remote-tracking branch has no upstream to inherit.
	switch strings.ToLower(strings.TrimSpace(string(mode))) {
	case "", "false", "no", "off", "0", "inherit":
		return nil
	}
	// A local branch such as release/topic can also match the name of the new branch, topic.
	base, err := s.baseBranchName(ctx, root, item.BaseRef)
	if err != nil || base != item.Branch {
		return err
	}
	if stderr, err := s.setPendingUpstream(ctx, root, item); err != nil {
		return s.autoTrackFailure(ctx, item.ID, stderr, err)
	}
	return nil
}

// A fetched ref can exist outside the remote's fetch refspec. Git can still use it as a base.
func (s *Service) autoTrackFailure(ctx context.Context, id string, stderr []byte, err error) error {
	if errors.Is(err, errGitStart) || !gitAnswered(err) {
		return fmt.Errorf("worktree: configure branch upstream: %w", err)
	}
	s.logger.WarnContext(ctx, "worktree: Git refused automatic upstream tracking",
		logWorktreeIDKey, id, "stderr", diagnostics.RedactAndBound(string(stderr), 2048))
	return nil
}

func (s *Service) setPendingUpstream(ctx context.Context, root string, item Worktree) ([]byte, error) {
	upstream := "refs/remotes/" + item.BaseRef
	_, stderr, err := s.runner.Run(ctx, root, "branch", "--set-upstream-to="+upstream, "--", item.Branch)
	return stderr, err
}

func (s *Service) recordPendingBranchBase(
	ctx context.Context,
	workspace Workspace,
	item *Worktree,
	placementRoot string,
	explicitPath bool,
) error {
	if !item.CreatedBranch {
		return nil
	}
	base, err := s.baseBranchName(ctx, workspace.Root, item.BaseRef)
	if err != nil {
		return fmt.Errorf("worktree: record branch base: %w", err)
	}
	// The key names the target of a pull request, so a commit or a tag must not be in it. Readers use the
	// default branch when the key is absent.
	if base == "" {
		return nil
	}
	if err := s.revalidateMutationPath(ctx, workspace, *item, placementRoot, explicitPath); err != nil {
		return err
	}
	// Starting at the pinned commit prevents Git from inferring the remote upstream.
	if item.ExtensionOwner != "" && base == item.Branch && remoteBranchNamed(item.BaseRef, item.Branch) {
		if stderr, err := s.setPendingUpstream(ctx, workspace.Root, *item); err != nil {
			return fmt.Errorf(
				"worktree: track branch base: %s: %w",
				diagnostics.RedactAndBound(string(stderr), 2048),
				err,
			)
		}
	}
	key := "branch." + item.Branch + ".gh-merge-base"
	if _, stderr, err := s.runner.Run(ctx, workspace.Root, "config", key, base); err != nil {
		return fmt.Errorf(
			"worktree: record branch base: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048),
			err,
		)
	}
	return nil
}
