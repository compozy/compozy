package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
)

// Branch outcome reasons explain why an opted-in local branch deletion kept the branch.
const (
	BranchKeptNoBranch            = "no_branch"
	BranchKeptAbsent              = "branch_absent"
	BranchKeptCheckoutPresent     = "checkout_present"
	BranchKeptRootCheckout        = "root_checkout_branch"
	BranchKeptDefaultBranch       = "default_branch"
	BranchKeptRegistrationPresent = "registration_present"
	BranchKeptCheckedOutElsewhere = "checked_out_elsewhere"
	BranchKeptNotFullyMerged      = "not_fully_merged"
	BranchKeptDeleteFailed        = "delete_failed"
)

// BranchOutcome reports an opt-in local branch deletion that followed a cleanup.
// Kept branches carry a stable Reason; Detail holds bounded Git diagnostics.
type BranchOutcome struct {
	Name    string
	Deleted bool
	Reason  string
	Detail  string
}

// DeleteLocalBranch deletes the recorded local branch of a removed or dismissed
// worktree. It refuses the root checkout's HEAD and default branches, never
// touches a path that reappeared, and uses Git's merged-only delete unless force
// is set. Refusals are outcomes; errors are reserved for unreadable state, and
// errors after the record is read still return the outcome with its branch name.
func (s *Service) DeleteLocalBranch(
	ctx context.Context,
	workspaceID string,
	id string,
	force bool,
) (BranchOutcome, error) {
	item, err := s.store.Get(ctx, workspaceID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && item == nil) {
		return BranchOutcome{}, ErrNotFound
	}
	if err != nil {
		return BranchOutcome{}, fmt.Errorf("worktree: read branch deletion target: %w", err)
	}
	if item.State != StateRemoved && item.State != StateDismissed {
		return BranchOutcome{}, ErrNotReady
	}
	// Once the record is read, failures still name the branch they concern.
	branch := strings.TrimSpace(item.Branch)
	outcome := BranchOutcome{Name: branch}
	release, acquired := s.usage.tryAcquireExclusive(worktreeUsageKey(item.WorkspaceID, item.ID))
	if !acquired {
		return outcome, ErrOperationInProgress
	}
	defer release()

	if branch == "" {
		outcome.Reason = BranchKeptNoBranch
		return outcome, nil
	}
	workspace, err := s.resolveWorkspace(ctx, item.WorkspaceID)
	if err != nil {
		return outcome, err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return outcome, err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return outcome, err
	}
	defer unlock()

	outcome.Reason, outcome.Detail, err = s.branchDeletionRefusal(ctx, workspace.Root, commonDir, *item, force)
	if err != nil || outcome.Reason != "" {
		return outcome, err
	}
	args := []string{"branch", "-D", branch}
	if !force {
		args = append(s.remoteBaseConfig(ctx, workspace.Root, *item, branch), "branch", "-d", branch)
	}
	if _, stderr, err := s.runner.Run(ctx, workspace.Root, args...); err != nil {
		outcome.Reason = BranchKeptDeleteFailed
		outcome.Detail = diagnostics.RedactAndBound(strings.TrimSpace(string(stderr)), 2048)
		return outcome, nil
	}
	outcome.Deleted = true
	s.logger.InfoContext(ctx, "worktree local branch deleted", "worktree_id", item.ID, "force", force)
	return outcome, nil
}

// branchDeletionRefusal runs every keep-the-branch check under the repository
// lock, releasing the record's stale registration on the way. An empty reason
// means Git may now delete the branch.
func (s *Service) branchDeletionRefusal(
	ctx context.Context,
	root, commonDir string,
	item Worktree,
	force bool,
) (string, string, error) {
	if _, err := os.Lstat(item.Path); err == nil {
		return BranchKeptCheckoutPresent, "", nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("worktree: inspect branch deletion path: %w", err)
	}
	branch := strings.TrimSpace(item.Branch)
	if reason, err := s.protectedBranchReason(ctx, root, branch); err != nil || reason != "" {
		return reason, "", err
	}
	ref := "refs/heads/" + branch
	if _, _, err := s.runner.Run(ctx, root, "show-ref", "--verify", "--quiet", ref); err != nil {
		if gitExitedWithCode(err, 1) {
			return BranchKeptAbsent, "", nil
		}
		return "", "", fmt.Errorf("worktree: verify local branch: %w", err)
	}
	reason, detail, err := s.releaseStaleRegistration(ctx, root, commonDir, item, branch)
	if err != nil || reason != "" {
		return reason, detail, err
	}
	if !force && !s.branchMerged(ctx, root, branch) && len(s.remoteBaseConfig(ctx, root, item, branch)) == 0 {
		return BranchKeptNotFullyMerged, "", nil
	}
	return "", "", nil
}

// protectedBranchReason keeps branches whose deletion would strand the repository:
// the root checkout's HEAD and the remote default (or the conventional default).
func (s *Service) protectedBranchReason(ctx context.Context, root, branch string) (string, error) {
	stdout, _, err := s.runner.Run(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && strings.TrimSpace(string(stdout)) == branch {
		return BranchKeptRootCheckout, nil
	}
	if err != nil && !gitExitedWithCode(err, 1) {
		return "", fmt.Errorf("worktree: inspect root branch: %w", err)
	}
	remote, known, err := RemoteDefaultBranch(ctx, ReadGitWith(s.runner, root))
	if err != nil {
		return "", fmt.Errorf("worktree: inspect remote default branch: %w", err)
	}
	if !known {
		remotes, _, remoteErr := s.runner.Run(ctx, root, "remote")
		if remoteErr != nil {
			return "", fmt.Errorf("worktree: inspect remotes: %w", remoteErr)
		}
		if strings.TrimSpace(string(remotes)) != "" {
			return "", errors.New(
				"worktree: remote default branch is unknown; run git remote set-head <remote> --auto, " +
					"then delete the local branch",
			)
		}
		remote.Branch = defaultBaseBranch
	}
	if branch == remote.Branch {
		return BranchKeptDefaultBranch, nil
	}
	return "", nil
}

// gitExitStatus reads the exit status of a Git command. It is -1 for a command that a signal stopped.
func gitExitStatus(err error) (int, bool) {
	exit, ok := errors.AsType[interface {
		error
		ExitCode() int
	}](err)
	if !ok {
		return 0, false
	}
	return exit.ExitCode(), true
}

func gitExitedWithCode(err error, code int) bool {
	status, exited := gitExitStatus(err)
	return exited && status == code
}

// gitAnswered reports that Git ran to its end and exited with a failure status. A deadline, a cancellation, a
// signal and a failed start give no answer.
func gitAnswered(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	status, exited := gitExitStatus(err)
	return exited && status > 0
}

// releaseStaleRegistration clears Git's administrative entry for this record's
// absent checkout so the branch is no longer reported as in use. Only the entry
// at the recorded path is touched; other prunable worktrees stay registered. A
// non-empty reason keeps the branch: its entry is locked or could not be
// released, or another checkout still has the branch.
func (s *Service) releaseStaleRegistration(
	ctx context.Context,
	root, commonDir string,
	item Worktree,
	branch string,
) (string, string, error) {
	entries, err := s.readWorktreeList(ctx, root, commonDir)
	if err != nil {
		return "", "", err
	}
	target, err := fileutil.CanonicalPathWithExistingPrefix(item.Path)
	if err != nil {
		return "", "", fmt.Errorf("worktree: canonicalize branch deletion path: %w", err)
	}
	var stale *GitWorktree
	for index := range entries {
		entry := &entries[index]
		candidate, err := fileutil.CanonicalPathWithExistingPrefix(entry.Path)
		if err == nil && candidate == target {
			stale = entry
			continue
		}
		if entry.Branch == branch {
			return BranchKeptCheckedOutElsewhere, "", nil
		}
	}
	if stale == nil {
		return "", "", nil
	}
	if stale.Locked {
		return BranchKeptRegistrationPresent, "the worktree registration is locked", nil
	}
	if stale.Branch != branch {
		return BranchKeptRegistrationPresent, "the worktree path belongs to another branch", nil
	}
	admin, err := validateAdoptionAdminPath(item.GitDir, commonDir)
	if err != nil {
		return BranchKeptRegistrationPresent, "the saved Git identity cannot be confirmed", nil
	}
	backlink, err := os.ReadFile(filepath.Join(admin, "gitdir"))
	if err != nil {
		return "", "", fmt.Errorf("worktree: read saved registration backlink: %w", err)
	}
	backlinkPath := strings.TrimSpace(string(backlink))
	if !filepath.IsAbs(backlinkPath) {
		backlinkPath = filepath.Join(admin, backlinkPath)
	}
	registeredPath, err := fileutil.CanonicalPathWithExistingPrefix(backlinkPath)
	if err != nil || registeredPath != filepath.Join(target, ".git") {
		return BranchKeptRegistrationPresent, "the worktree registration no longer matches the saved Git identity", nil
	}
	_, stderr, err := s.runner.Run(
		ctx, root, "--git-dir", commonDir, worktreeDescriptorName, exitRemoveAction, stale.Path,
	)
	if err != nil {
		return BranchKeptRegistrationPresent, diagnostics.RedactAndBound(strings.TrimSpace(string(stderr)), 2048), nil
	}
	return "", "", nil
}

// branchMerged mirrors Git's merged-only rule: the branch must be contained in
// its upstream when one is set, otherwise in the root checkout's HEAD.
func (s *Service) branchMerged(ctx context.Context, root, branch string) bool {
	target := "HEAD"
	stdout, _, err := s.runner.Run(
		ctx, root, "rev-parse", "--verify", "--quiet", "--symbolic-full-name", branch+"@{upstream}",
	)
	if upstream := strings.TrimSpace(string(stdout)); err == nil && upstream != "" {
		target = upstream
	}
	_, _, err = s.runner.Run(ctx, root, "merge-base", "--is-ancestor", "refs/heads/"+branch, target)
	return err == nil
}

// remoteBaseConfig returns the options that make `git branch -d` compare branch with the remote branch that it
// started from. A new branch does not track that base, and the HEAD of the root checkout can be older than it.
// The result is empty when branch has an upstream, or when the remote base does not contain it.
func (s *Service) remoteBaseConfig(ctx context.Context, root string, item Worktree, branch string) []string {
	remote, name, found := strings.Cut(item.BaseRef, "/")
	if !found {
		return nil
	}
	key := "branch." + branch
	if _, _, err := s.runner.Run(ctx, root, "config", "--get", key+".merge"); !gitExitedWithCode(err, 1) {
		return nil
	}
	if _, _, err := s.runner.Run(
		ctx, root, "merge-base", "--is-ancestor", "refs/heads/"+branch, remoteRefsPrefix+item.BaseRef,
	); err != nil {
		return nil
	}
	return []string{"-c", key + ".remote=" + remote, "-c", key + ".merge=refs/heads/" + name}
}

// reclaimLandedExtensionBranch runs under the repository lock after guarded
// removal verified landing. The merged-only Git delete also checks the current tip.
func (s *Service) reclaimLandedExtensionBranch(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	landingSession string,
) {
	branch := strings.TrimSpace(item.Branch)
	if branch == "" {
		return
	}
	if reason, err := s.protectedBranchReason(ctx, workspace.Root, branch); err != nil || reason != "" {
		return
	}
	landing, err := s.landingCheckout(ctx, item, landingSession)
	if err != nil {
		return
	}
	// Git consults an upstream when present. Also verify the current tip
	// against the actual landing checkout before asking Git to delete it.
	if _, _, err := s.runner.Run(
		ctx,
		landing,
		"merge-base",
		"--is-ancestor",
		"refs/heads/"+branch,
		removalHeadRef,
	); err != nil {
		return
	}
	if _, _, err := s.runner.Run(ctx, landing, "branch", "-d", "--", branch); err != nil {
		s.logger.WarnContext(ctx, "Kept landed extension checkout branch", "worktree_id", item.ID,
			"error", diagnostics.RedactAndBound(err.Error(), 2048))
	}
}
