package worktree

import (
	"context"
	"fmt"
	"strings"
)

const (
	originRemote     = "origin"
	remoteRefsPrefix = "refs/remotes/"
)

// RemoteBranch is a branch of a remote as this repository read it last.
type RemoteBranch struct {
	Remote string
	Branch string
}

// Name returns the short name, for example origin/main. Git accepts it as a revision.
func (b RemoteBranch) Name() string { return b.Remote + "/" + b.Branch }

// Ref returns the full name of the remote-tracking reference.
func (b RemoteBranch) Ref() string { return remoteRefsPrefix + b.Name() }

// GitReadFunc runs one Git command in a repository and returns its output.
type GitReadFunc func(ctx context.Context, args ...string) ([]byte, error)

// ReadGitWith reads the repository at dir with runner.
func ReadGitWith(runner GitRunner, dir string) GitReadFunc {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		stdout, _, err := runner.Run(ctx, dir, args...)
		return stdout, err
	}
}

// RemoteDefaultBranch returns the default branch of origin. When origin has none and the repository has only one
// remote, that remote answers. The result is false when no local reference records a default branch. The function
// does not contact a remote.
func RemoteDefaultBranch(ctx context.Context, read GitReadFunc) (RemoteBranch, bool, error) {
	branch, known, err := remoteHeadBranch(ctx, read, originRemote)
	if err != nil || known {
		return branch, known, err
	}
	stdout, err := read(ctx, "remote")
	if err != nil {
		return RemoteBranch{}, false, fmt.Errorf("worktree: list remotes: %w", err)
	}
	remotes := strings.Fields(string(stdout))
	if len(remotes) != 1 || remotes[0] == originRemote {
		return RemoteBranch{}, false, nil
	}
	return remoteHeadBranch(ctx, read, remotes[0])
}

func remoteHeadBranch(ctx context.Context, read GitReadFunc, remote string) (RemoteBranch, bool, error) {
	prefix := remoteRefsPrefix + remote + "/"
	stdout, err := read(ctx, "symbolic-ref", "--quiet", prefix+"HEAD")
	if gitExitedWithCode(err, 1) {
		return RemoteBranch{}, false, nil
	}
	if err != nil {
		return RemoteBranch{}, false, fmt.Errorf("worktree: read the default branch of remote %q: %w", remote, err)
	}
	branch, found := strings.CutPrefix(strings.TrimSpace(string(stdout)), prefix)
	if !found || branch == "" {
		return RemoteBranch{}, false, nil
	}
	return RemoteBranch{Remote: remote, Branch: branch}, true, nil
}
