package changes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/worktree"
	"golang.org/x/sync/singleflight"
)

type GitEngine struct {
	summaries singleflight.Group
	runner    worktree.StreamingGitRunner
	reader    projectfiles.Reader
	now       func() time.Time
}

var _ Engine = (*GitEngine)(nil)

type Option func(*GitEngine)

func WithGitRunner(runner worktree.StreamingGitRunner) Option {
	return func(e *GitEngine) { e.runner = runner }
}
func WithReader(reader projectfiles.Reader) Option { return func(e *GitEngine) { e.reader = reader } }
func NewEngine(opts ...Option) *GitEngine {
	e := &GitEngine{now: time.Now}
	for _, opt := range opts {
		opt(e)
	}
	if e.runner == nil {
		runner, err := worktree.NewRealGitRunner(10 * time.Second)
		if err == nil {
			e.runner = runner
		}
	}
	if e.reader == nil {
		e.reader = projectfiles.NewReader(projectfiles.WithGitRunner(e.runner))
	}
	return e
}

func (e *GitEngine) stream(
	ctx context.Context,
	root projectfiles.Root,
	fn worktree.GitOutputHandler,
	command string,
	args ...string,
) error {
	if e.runner == nil {
		return ErrUnavailable
	}
	argv, err := projectfiles.GitReadArgs(ctx, e.runner, root.AbsPath, command, args...)
	if err != nil {
		return &gitReadError{command: command, err: err}
	}
	argv = append([]string{"--literal-pathspecs"}, argv...)
	_, _, err = e.runner.RunStreaming(ctx, root.AbsPath, fn, argv...)
	if err != nil {
		return &gitReadError{command: command, err: err}
	}
	return nil
}

func (e *GitEngine) git(
	ctx context.Context,
	root projectfiles.Root,
	limit int,
	command string,
	args ...string,
) ([]byte, error) {
	var out bytes.Buffer
	overflow := false
	err := e.stream(ctx, root, func(o worktree.GitOutput) {
		if o.Stream != worktree.GitOutputStdout {
			return
		}
		if len(o.Chunk) > limit-out.Len() {
			overflow = true
		}
		out.Write(o.Chunk[:min(len(o.Chunk), limit-out.Len())])
	}, command, args...)
	if overflow {
		return nil, ErrUnavailable
	}
	return out.Bytes(), err
}
func validRef(ref string) bool {
	return ref != "" && !strings.HasPrefix(ref, "-") && !strings.Contains(ref, "..") && !strings.Contains(ref, "@{") &&
		!strings.ContainsFunc(ref, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

const (
	baseSourceRequest       BaseSource = "request"
	baseSourceWorktree      BaseSource = "worktree"
	baseSourceDefaultBranch BaseSource = "default_branch"
)

type baseChoice struct {
	ref    string
	source BaseSource
	// remoteDefault is set for a recorded base when the repository also has a remote default branch.
	remoteDefault string
}

func (e *GitEngine) resolveBase(ctx context.Context, root projectfiles.Root, request string) (baseChoice, error) {
	remoteDefault := ""
	if request == "" {
		remoteDefault = e.remoteDefaultBranch(ctx, root)
	}
	// A deleted integration branch can still have a durable fork point.
	// An explicit override remains strict. Never silently substitute another ref for it.
	start := root.CreatedHead
	if root.BaseRef == "" {
		start = ""
	}
	for i, ref := range []string{request, root.BaseRef, start, remoteDefault, "main", "master"} {
		if ref == "" {
			continue
		}
		choice := baseChoice{ref: ref, source: baseSourceDefaultBranch}
		switch i {
		case 0:
			choice.source = baseSourceRequest
		case 1, 2:
			choice.source = baseSourceWorktree
			choice.remoteDefault = remoteDefault
		}
		if validRef(ref) {
			if _, err := e.git(ctx, root, 256, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
				return choice, nil
			}
		}
		if i == 0 {
			return baseChoice{}, ErrBaseNotFound
		}
		if i == 1 {
			slog.DebugContext(ctx, "changes: recorded worktree base is unavailable", "worktree_id", root.WorktreeID)
		}
	}
	return baseChoice{}, ErrBaseNotFound
}

func (e *GitEngine) remoteDefaultBranch(ctx context.Context, root projectfiles.Root) string {
	branch, known, err := worktree.RemoteDefaultBranch(ctx, func(ctx context.Context, args ...string) ([]byte, error) {
		return e.git(ctx, root, 4096, args[0], args[1:]...)
	})
	if err != nil || !known {
		return ""
	}
	return branch.Name()
}

// forkPoint returns the newest commit that HEAD shares with the base. A recorded base stays where the branch
// started. When the branch later took commits of the remote default branch, the range from the recorded base also
// has the work of other people. The remote default branch is then the base. Git compares HEAD with both bases as if
// they were merged. One answer means that the two shared commits are on one line of history, and it is the newest.
// More answers mean that the branch is on top of another branch, which stays the base.
func (e *GitEngine) forkPoint(
	ctx context.Context,
	root projectfiles.Root,
	base baseChoice,
) (baseChoice, string, error) {
	output, err := e.git(ctx, root, 256, "merge-base", base.ref, "HEAD")
	if err != nil {
		return base, "", err
	}
	recorded := strings.TrimSpace(string(output))
	if base.remoteDefault == "" || base.remoteDefault == base.ref {
		return base, recorded, nil
	}
	output, err = e.git(ctx, root, 4096, "merge-base", "--all", "HEAD", base.ref, base.remoteDefault)
	shared := strings.Fields(string(output))
	if err != nil || len(shared) != 1 || shared[0] == recorded {
		return base, recorded, nil
	}
	return baseChoice{ref: base.remoteDefault, source: baseSourceDefaultBranch}, shared[0], nil
}

func (e *GitEngine) resolve(ctx context.Context, root projectfiles.Root, req Request) (Summary, error) {
	return e.resolveFrom(ctx, root, req, func() (baseChoice, error) { return e.resolveBase(ctx, root, req.BaseRef) })
}

// resolveFrom reads HEAD and the merge base again on each call. The caller can keep the choice of base.
func (e *GitEngine) resolveFrom(
	ctx context.Context,
	root projectfiles.Root,
	req Request,
	chooseBase func() (baseChoice, error),
) (Summary, error) {
	s := Summary{Files: []FileChange{}}
	head, err := e.headCommit(ctx, root)
	if err != nil {
		return s, err
	}
	s.HeadSHA = head
	branch, err := e.git(ctx, root, 4096, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil {
		s.HeadBranch = strings.TrimSpace(string(branch))
	}
	s.Scope = req.Scope
	if s.Scope != "" && s.Scope != Branch && s.Scope != Uncommitted {
		return s, ErrInvalidScope
	}
	if s.HeadSHA == "" {
		return e.resolveUnborn(ctx, root, req, s)
	}
	if s.Scope != Uncommitted {
		var base baseChoice
		base, err = chooseBase()
		if err == nil {
			base, s.MergeBaseSHA, err = e.forkPoint(ctx, root, base)
		}
		s.BaseRef, s.BaseSource = base.ref, base.source
		if s.Scope == Branch && err != nil {
			return s, ErrBaseNotFound
		}
		if s.Scope == "" {
			s.Scope = Uncommitted
			if err == nil && s.MergeBaseSHA != s.HeadSHA {
				s.Scope = Branch
			}
		}
	}
	if s.Scope == Uncommitted {
		s.BaseRef = ""
		s.BaseSource = ""
		s.MergeBaseSHA = s.HeadSHA
	}
	return pinned(s, req)
}

// pinned sets the revision of s and compares it with the revision that the request expects.
func pinned(s Summary, req Request) (Summary, error) {
	s.Revision = fmt.Sprintf(
		"sha256:%x",
		sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%s", s.Scope, s.BaseRef, s.HeadSHA, s.MergeBaseSHA)),
	)
	if req.Revision != "" && req.Revision != s.Revision {
		return s, ErrStale
	}
	return s, nil
}

type gitReadError struct {
	command string
	err     error
}

func (e *gitReadError) Error() string { return fmt.Sprintf("%s: %v", e.command, e.err) }
func (e *gitReadError) Unwrap() error { return e.err }
