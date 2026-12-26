package worktree

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

const originRefPrefix = "refs/remotes/origin/"

// resolveExitBase names the branch that a pull request targets.
func (s *Service) resolveExitBase(
	ctx context.Context, item Worktree, status *Status, forge *ForgeCapabilities, parent string,
) string {
	stdout, _, err := s.runner.Run(ctx, item.Path, "config", "--get", "branch."+item.Branch+".gh-merge-base")
	if err == nil {
		if base := s.recordedBaseBranch(ctx, item.Path, string(stdout)); base != "" {
			return base
		}
		if name := strings.TrimSpace(string(stdout)); parent != "" && name != "" {
			ref := parentBranchRef(parent, name)
			if _, _, err := s.runner.Run(ctx, item.Path, "show-ref", "--verify", "--quiet", ref); err == nil {
				return name
			}
		}
	}
	if status.HasUpstream != nil && *status.HasUpstream {
		stdout, _, err = s.runner.Run(ctx, item.Path, "rev-parse", "--abbrev-ref", "@{upstream}")
		if err == nil {
			upstream := strings.TrimSpace(string(stdout))
			if branch := trackedBaseBranch(upstream, item.Branch, parent); branch != "" {
				return branch
			}
		}
	}
	if forge != nil && strings.TrimSpace(forge.DefaultBranch) != "" {
		return strings.TrimSpace(forge.DefaultBranch)
	}
	if base := s.recordedBaseBranch(ctx, item.Path, item.BaseRef); base != "" {
		return base
	}
	stdout, _, err = s.runner.Run(ctx, item.Path, "symbolic-ref", "--quiet", "--short", originRefPrefix+"HEAD")
	if err == nil {
		if base := strings.TrimPrefix(strings.TrimSpace(string(stdout)), "origin/"); base != "" {
			return base
		}
	}
	return defaultBaseBranch
}

func trackedBaseBranch(upstream, head, parent string) string {
	_, branch, found := strings.Cut(upstream, "/")
	if parent != "" {
		branch, found = strings.CutPrefix(upstream, parent+"/")
	}
	if !found || branch == head {
		return ""
	}
	return branch
}

func parentBranchRef(remote, branch string) string {
	return "refs/remotes/" + remote + "/" + branch
}

// recordedBaseBranch keeps the recorded name when Git cannot read the refs.
func (s *Service) recordedBaseBranch(ctx context.Context, path, recorded string) string {
	base, err := s.baseBranchName(ctx, path, recorded)
	if err != nil {
		return strings.TrimPrefix(strings.TrimSpace(recorded), "origin/")
	}
	return base
}

// pullRequestBase gives the branch name for a base that the caller named. A name that this repository cannot
// resolve stays as it is, because the branch can exist only on the remote.
func (s *Service) pullRequestBase(ctx context.Context, path, requested string) string {
	if base := s.recordedBaseBranch(ctx, path, requested); base != "" {
		return base
	}
	return strings.TrimSpace(requested)
}

// remoteBranchNamed reports whether ref, for example origin/topic, is the branch of a remote with that name.
func remoteBranchNamed(ref, branch string) bool {
	_, name, found := strings.Cut(ref, "/")
	return found && name == branch
}

// baseBranchName turns a recorded base into a branch name that a forge accepts. The base is also the start point
// of the checkout, so it can be a remote-tracking branch, and it can be a commit, a tag or HEAD. Only a branch
// has a name here.
func (s *Service) baseBranchName(ctx context.Context, path, recorded string) (string, error) {
	name := strings.TrimSpace(recorded)
	if name == "" || name == removalHeadRef {
		return "", nil
	}
	local, tracking, origin := "refs/heads/"+name, "refs/remotes/"+name, originRefPrefix+name
	stdout, stderr, err := s.runner.Run(
		ctx, path, "for-each-ref", "--format=%(refname) %(symref)", local, tracking, origin,
	)
	if err != nil {
		return "", fmt.Errorf(
			"worktree: read base branch: %s: %w", diagnostics.RedactAndBound(string(stderr), 2048), err,
		)
	}
	// Git also lists the refs below each pattern, so only exact names count. A symbolic ref gives its target.
	targets := make(map[string]string)
	for line := range strings.Lines(string(stdout)) {
		ref, target, symbolic := strings.Cut(strings.TrimSpace(line), " ")
		if !symbolic {
			target = ref
		}
		targets[ref] = target
	}
	if targets[local] != "" {
		return name, nil
	}
	// The first part of a remote-tracking name is the remote.
	target := strings.TrimPrefix(targets[tracking], "refs/remotes/")
	if _, branch, found := strings.Cut(target, "/"); found {
		return branch, nil
	}
	if targets[origin] != "" {
		return name, nil
	}
	return "", nil
}

var fullCommitID = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)

// baseRevision names the commit to compare a pull request with. The forge uses the branch of the remote, and the
// local branch with the same name can be old. The start point stands in for a base that this repository never read.
func (s *Service) baseRevision(ctx context.Context, item Worktree, base, parent string) string {
	if parent != "" {
		// A local or origin branch with the same name can point at a different commit.
		ref := parentBranchRef(parent, base)
		output, _, err := s.runner.Run(ctx, item.Path, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if oid := strings.TrimSpace(string(output)); err == nil && fullCommitID.MatchString(oid) {
			return oid
		}
		return ""
	}
	for _, revision := range []string{originRefPrefix + base, base, item.BaseRef} {
		if revision == "" {
			continue
		}
		output, _, err := s.runner.Run(ctx, item.Path, "rev-parse", "--verify", "--quiet", revision+"^{commit}")
		if err == nil {
			if oid := strings.TrimSpace(string(output)); fullCommitID.MatchString(oid) {
				return oid
			}
			return revision
		}
	}
	return base
}

// deliveryBaseHead reads the commit of the base, which can exist only on the remote.
func (s *Service) deliveryBaseHead(ctx context.Context, item Worktree, base string) (string, error) {
	head, err := s.deliveryGitValue(ctx, item, "rev-parse", "--verify", base+"^{commit}")
	if err == nil || !errors.Is(err, ErrSafetyCheckFailed) {
		return head, err
	}
	remote, remoteErr := s.deliveryGitValue(ctx, item, "rev-parse", "--verify", originRefPrefix+base+"^{commit}")
	if remoteErr == nil || !errors.Is(remoteErr, ErrSafetyCheckFailed) {
		return remote, remoteErr
	}
	return "", err
}

// A failed comparison does not establish that the branch has no commits.
const exitBaseUnavailable = -1

func (s *Service) countCommitsAhead(ctx context.Context, path, base string) int {
	if strings.TrimSpace(base) == "" {
		return exitBaseUnavailable
	}
	stdout, _, err := s.runner.Run(ctx, path, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return exitBaseUnavailable
	}
	count, err := strconv.Atoi(strings.TrimSpace(string(stdout)))
	if err != nil || count < 0 {
		return exitBaseUnavailable
	}
	return count
}
