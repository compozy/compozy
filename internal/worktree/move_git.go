package worktree

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
)

const moveHeadsPrefix = "refs/heads/"

const (
	gitBlob   = "blob"
	gitCommit = "commit"
	// moveCommandTimeout is the maximum of session.move.phase_timeout. The caller sets the shorter limit of its
	// phase, because the size of the repository sets the duration of a snapshot, a bundle or an import.
	moveCommandTimeout = 15 * time.Minute
	moveOriginTimeout  = 10 * time.Minute
	MoveProjectTimeout = moveOriginTimeout + 2*defaultGitTimeout
)

var (
	ErrMoveNotGit                    = errors.New("move_not_git")
	ErrMoveNoOrigin                  = errors.New("move_no_origin")
	ErrMoveDetachedHead              = errors.New("move_detached_head")
	ErrMoveOperationInProgress       = errors.New("move_operation_in_progress")
	ErrMoveShallowRepository         = errors.New("move_shallow_repository")
	ErrMoveLFSUnpushed               = errors.New("move_lfs_unpushed")
	ErrMoveCaptureUnstable           = errors.New("move_capture_unstable")
	ErrMoveBundlePrerequisiteMissing = errors.New("move_bundle_prerequisite_missing")
	ErrMoveBranchRace                = errors.New("move_branch_race")
	ErrMoveReleasePreviewStale       = errors.New("release_preview_stale")
	ErrMoveCheckoutInUse             = errors.New("move_checkout_in_use")
)

// MoveOperationAdvice tells how to continue after ErrMoveOperationInProgress.
const MoveOperationAdvice = "Finish or abort the merge, cherry-pick, revert or rebase in the source checkout, " +
	"then try again."

type ErrMoveNestedRepoDirty struct{ Path string }

func (e *ErrMoveNestedRepoDirty) Error() string {
	return refusal(errors.New("move_nested_repo_dirty"), e.Path).Error()
}

type ErrMoveBranchHeld struct{ Path, Local string }

func (e *ErrMoveBranchHeld) Error() string {
	return fmt.Sprintf("%s: %s (local %s)", ErrBranchHeld, e.Path, e.Local)
}

func (*ErrMoveBranchHeld) Unwrap() error { return ErrBranchHeld }

type ErrMoveBranchDiverged struct{ Local, Incoming string }

func (e *ErrMoveBranchDiverged) Error() string {
	return fmt.Sprintf("move_branch_diverged: local %s, incoming %s", e.Local, e.Incoming)
}

type ErrMoveBundleTooLarge struct {
	Size, Limit int64
	Estimated   bool
}

func (e *ErrMoveBundleTooLarge) Error() string {
	return fmt.Sprintf("move_bundle_too_large: %d bytes exceeds %d bytes", e.Size, e.Limit)
}

type ErrMoveOriginTransportUnsupported struct{ Scheme string }

func (e *ErrMoveOriginTransportUnsupported) Error() string {
	return "move_origin_transport_unsupported: " + e.Scheme
}

// ErrMoveGitTimeout names the Git command of a move that reached its time limit.
type ErrMoveGitTimeout struct {
	Command string
	Cause   error
}

func (e *ErrMoveGitTimeout) Error() string {
	return fmt.Sprintf("git %s did not finish in time: %v", e.Command, e.Cause)
}
func (e *ErrMoveGitTimeout) Unwrap() error { return e.Cause }

func moveGitError(err error, args []string) error {
	if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	for len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	return &ErrMoveGitTimeout{Command: args[0], Cause: err}
}

type moveGit struct {
	runner  moveGitRunner
	path    string
	options moveGitOptions
}

func (s *Service) moveGit(path string) (moveGit, error) {
	runner, ok := s.runner.(moveGitRunner)
	if !ok {
		return moveGit{}, errors.New("worktree: git runner lacks move plumbing")
	}
	return moveGit{runner: runner, path: path, options: moveGitOptions{timeout: moveCommandTimeout}}, nil
}

func (g moveGit) run(ctx context.Context, args ...string) (string, error) {
	var output bytes.Buffer
	g.options.output = &output
	err := g.runner.runMoveGit(ctx, g.path, g.options, args...)
	if errors.Is(err, procutil.ErrCommandNotReaped) {
		// The process can still write to the buffer, so it is not safe to read.
		return "", moveGitError(err, args)
	}
	return output.String(), moveGitError(err, args)
}

func (g moveGit) value(ctx context.Context, args ...string) (string, error) {
	output, err := g.run(ctx, args...)
	return strings.TrimSuffix(output, "\n"), err
}

func (g moveGit) resolveMoveRef(ctx context.Context, ref string) (string, error) {
	return g.value(ctx, "rev-parse", "--verify", "--quiet", ref)
}

func (g moveGit) moveHeadBranch(ctx context.Context) (string, error) {
	return g.value(ctx, "symbolic-ref", "--quiet", "HEAD")
}

func (g moveGit) moveGitPath(ctx context.Context, name string) (string, error) {
	return g.value(ctx, "rev-parse", "--path-format=absolute", "--git-path", name)
}

func (g moveGit) command(ctx context.Context, args ...string) error {
	return moveGitError(g.runner.runMoveGit(ctx, g.path, g.options, args...), args)
}

func (g moveGit) withInput(input string) moveGit {
	g.options.input = strings.NewReader(input)
	return g
}

func moveOID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}

func movePath(path string) (string, error) {
	local, err := filepath.Localize(path)
	if err != nil || path == "." {
		return "", errors.New("worktree: invalid move path")
	}
	for part := range strings.SplitSeq(path, "/") {
		// Git admin aliases are forbidden even on a case-insensitive checkout.
		part = strings.ToLower(strings.TrimRight(part, ". "))
		if part == gitMetadataDir || strings.HasPrefix(part, "git~") || strings.HasPrefix(part, ".git:") {
			return "", errors.New("worktree: move path addresses Git metadata")
		}
	}
	return local, nil
}

const (
	gitMetadataDir = ".git"
	sshTransport   = "ssh"
)

func moveOriginProtocols(origin string, allowLoopbackHTTP bool) (string, error) {
	scheme := "file"
	if strings.Contains(origin, "://") {
		parsed, err := url.Parse(origin)
		if err != nil {
			return "", &ErrMoveOriginTransportUnsupported{Scheme: "invalid"}
		}
		scheme = parsed.Scheme
		if parsed.Hostname() == "" && (scheme == httpsScheme || scheme == sshTransport || scheme == httpScheme) {
			return "", &ErrMoveOriginTransportUnsupported{Scheme: "invalid"}
		}
		switch scheme {
		case httpsScheme, sshTransport:
			return "https:ssh", nil
		case httpScheme:
			if allowLoopbackHTTP && parsed.Hostname() == "127.0.0.1" {
				return "https:ssh:http", nil
			}
		}
	} else if host, path, ok := strings.Cut(origin, ":"); ok && len(host) > 1 && path != "" &&
		!strings.ContainsAny(host, "/\\:") && !strings.HasPrefix(path, ":") {
		return "https:ssh", nil // Git's SCP-like SSH syntax.
	}
	return "", &ErrMoveOriginTransportUnsupported{Scheme: diagnostics.RedactAndBound(scheme, 32)}
}

// MoveOrigin validates the effective fetch URL after Git applies insteadOf.
func (s *Service) MoveOrigin(ctx context.Context, path string) (string, error) {
	origin, _, err := s.runner.Run(ctx, path, "remote", "get-url", "origin")
	if gitExitedWithCode(err, 2) {
		return "", ErrMoveNoOrigin
	}
	if err != nil {
		return "", err
	}
	value := strings.TrimSuffix(string(origin), "\n")
	_, err = moveOriginProtocols(value, s.allowMoveLoopbackHTTP)
	return value, err
}

type MovePrerequisites struct {
	KnownCommits []string
	Fetch        string
	FetchError   string
}

// originFetch applies the same transport restrictions and time limit to move and Auto fetches.
func (s *Service) originFetch(ctx context.Context, git moveGit) (moveGit, []string, string, error) {
	origin, err := s.MoveOrigin(ctx, git.path)
	if err != nil {
		return moveGit{}, nil, "", err
	}
	git.options.protocols, err = moveOriginProtocols(origin, s.allowMoveLoopbackHTTP)
	if err != nil {
		return moveGit{}, nil, "", err
	}
	git.options.timeout = moveOriginTimeout
	args := []string{"fetch", "--no-recurse-submodules"}
	if strings.HasPrefix(origin, "http://") {
		args = append([]string{"-c", "http.followRedirects=false"}, args...)
	}
	return git, args, origin, nil
}

// CheckMovePrerequisites checks the target object store even when origin is offline.
func (s *Service) CheckMovePrerequisites(
	ctx context.Context, ws Workspace, candidates []string,
) (MovePrerequisites, error) {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return MovePrerequisites{}, err
	}
	fetch, args, _, err := s.originFetch(ctx, git)
	if err != nil {
		return MovePrerequisites{}, err
	}
	result := MovePrerequisites{Fetch: "ok", KnownCommits: []string{}}
	args = append(args, originRemote)
	if err := fetch.command(ctx, args...); err != nil {
		if ctx.Err() != nil {
			return MovePrerequisites{}, errors.Join(ctx.Err(), err)
		}
		result.Fetch = "failed"
		result.FetchError = diagnostics.RedactAndBound(err.Error(), 2048)
	}
	kinds, err := git.objectInfo(ctx, candidates)
	if err != nil {
		return MovePrerequisites{}, err
	}
	for _, oid := range candidates {
		if kinds[oid].kind == gitCommit {
			result.KnownCommits = append(result.KnownCommits, oid)
			delete(kinds, oid)
		}
	}
	return result, nil
}

type moveObjectInfo struct {
	kind  string
	bytes int64
}

func (g moveGit) objectInfo(ctx context.Context, oids []string) (map[string]moveObjectInfo, error) {
	result := make(map[string]moveObjectInfo, len(oids))
	if len(oids) == 0 {
		return result, nil
	}
	for _, oid := range oids {
		if !moveOID(oid) {
			return nil, errors.New("worktree: invalid move object ID")
		}
	}
	output, err := g.withInput(strings.Join(oids, "\n")+"\n").run(ctx, "cat-file", "--batch-check")
	if err != nil {
		return nil, err
	}
	for record := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(record)
		if len(fields) == 2 && fields[1] == "missing" || len(fields) == 0 {
			continue
		}
		if len(fields) != 3 {
			return nil, errors.New("worktree: invalid Git object info")
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 {
			return nil, errors.New("worktree: invalid Git object size")
		}
		result[fields[0]] = moveObjectInfo{kind: fields[1], bytes: size}
	}
	return result, nil
}

func (g moveGit) temporaryObjects(ctx context.Context, directory string) (moveGit, error) {
	objects, err := g.moveGitPath(ctx, "objects")
	if err != nil {
		return moveGit{}, err
	}
	g.options.objects = filepath.Join(directory, "objects")
	if err := os.Mkdir(g.options.objects, 0o700); err != nil {
		return moveGit{}, err
	}
	g.options.alternates = strconv.Quote(objects)
	return g, nil
}
