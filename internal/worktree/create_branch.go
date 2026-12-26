package worktree

import (
	"context"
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
		upstream := "refs/remotes/" + item.BaseRef
		if _, stderr, err := s.runner.Run(
			ctx, workspace.Root, "branch", "--set-upstream-to="+upstream, "--", item.Branch,
		); err != nil {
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

func createBranchArgs(item Worktree) []string {
	base := item.BaseRef
	if item.ExtensionOwner != "" {
		base = item.CreatedHead
	}
	args := []string{"branch", item.Branch, base}
	// Git refuses to push a branch when its upstream has another name, so the base is not an upstream then.
	if !remoteBranchNamed(item.BaseRef, item.Branch) {
		args = append(args, "--no-track")
	}
	return args
}
