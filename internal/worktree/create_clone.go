package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	cloneRevParseCommand = "rev-parse"
	cloneFailedReason    = "clone_failed"
)

type fileCloner func(string, string) error

var errCloneUnsupported = errors.New("worktree: file cloning is not supported on this platform")

type cloneCheckoutResult struct {
	Cloned, Git int
	Reason      string
}
type cloneModes struct{ regular, executable os.FileMode }

func (s *Service) checkoutCommand(
	ctx context.Context,
	dir string,
	stream bool,
	args ...string,
) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, nil, errors.New("worktree: checkout budget is missing")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return nil, nil, context.DeadlineExceeded
	}
	if stream {
		if runner, ok := s.runner.(GitBudgetStreamRunner); ok {
			var output bytes.Buffer
			_, stderr, err := runner.RunStreamingWithTimeout(ctx, dir, remaining, func(chunk GitOutput) {
				if chunk.Stream == GitOutputStdout {
					output.Write(chunk.Chunk)
				}
			}, args...)
			return output.Bytes(), stderr, err
		}
		return nil, nil, errors.New("worktree: budget streaming is unavailable")
	}
	if runner, ok := s.runner.(GitTimeoutRunner); ok {
		return runner.RunWithTimeout(ctx, dir, remaining, args...)
	}
	return s.runner.Run(ctx, dir, args...)
}

func (s *Service) addDonorCheckout(parent context.Context, workspace Workspace, item Worktree, donor string) error {
	started := time.Now()
	timeout := s.checkoutTimeout(workspace)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	budgetDeadline, _ := ctx.Deadline()
	parentDeadline, hasParentDeadline := parent.Deadline()
	ownsDeadline := !hasParentDeadline || budgetDeadline.Before(parentDeadline)
	donor, modes, reason := s.chooseClone(ctx, workspace, item, donor)
	var result cloneCheckoutResult
	var stderr []byte
	var err error
	if reason != "" {
		result.Reason = reason
		_, stderr, err = s.checkoutCommand(
			ctx, workspace.Root, false, worktreeDescriptorName, gitWorktreeAddCommand, item.Path, item.Branch,
		)
	} else {
		result, stderr, err = s.cloneCheckout(ctx, workspace, item, donor, modes, started)
	}
	if err != nil && ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
		err = errors.Join(err, ctx.Err())
	}
	if err != nil {
		detail := diagnostics.RedactAndBound(string(stderr), 2048)
		if errors.Is(err, context.DeadlineExceeded) && parent.Err() == nil && ownsDeadline {
			return fmt.Errorf(
				"worktree: checkout exceeded worktrees.checkout_timeout (%s); raise it for large repositories: %s: %w",
				timeout, detail, err,
			)
		}
		return fmt.Errorf("worktree: add checkout: %s: %w", detail, err)
	}
	attrs := []any{logWorktreeIDKey, item.ID, "duration_ms", time.Since(started).Milliseconds()}
	if result.Cloned > 0 {
		attrs = append(attrs, "method", "clone", "cloned_files", result.Cloned, "git_files", result.Git)
	} else {
		attrs = append(attrs, "method", "git", "reason", result.Reason)
	}
	s.logger.InfoContext(parent, "worktree child checkout ready", attrs...)
	return nil
}

func (s *Service) chooseClone(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	donor string,
) (string, cloneModes, string) {
	var modes cloneModes
	settings, _ := s.worktreeSettings(workspace)
	if !settings.CloneChildCheckouts {
		return donor, modes, "disabled"
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return donor, modes, "unsupported_platform"
	}
	root, available := s.cloneDonorRoot(ctx, workspace, donor)
	if !available {
		return donor, modes, "donor_unavailable"
	}
	donor = root
	if reason := s.cloneRepositoryReason(ctx, workspace); reason != "" {
		return donor, modes, reason
	}
	modes, err := s.probeClone(item, donor)
	if errors.Is(err, errCloneUnsupported) {
		return donor, modes, "unsupported_platform"
	}
	if err != nil {
		return donor, modes, "unsupported_filesystem"
	}
	return donor, modes, ""
}

func (s *Service) cloneDonorRoot(ctx context.Context, workspace Workspace, donor string) (string, bool) {
	query := func(dir string, args ...string) (string, error) {
		out, _, err := s.checkoutCommand(ctx, dir, false, args...)
		return strings.TrimSuffix(string(out), "\n"), err
	}
	root, err := query(donor, cloneRevParseCommand, "--show-toplevel")
	if err != nil {
		return "", false
	}
	common, err := query(donor, cloneRevParseCommand, "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", false
	}
	own, err := query(workspace.Root, cloneRevParseCommand, "--path-format=absolute", "--git-common-dir")
	if err != nil || filepath.Clean(common) != filepath.Clean(own) {
		return "", false
	}
	return root, true
}

func (s *Service) cloneRepositoryReason(ctx context.Context, workspace Workspace) string {
	if s.cloneConfigBool(ctx, workspace.Root, "core.sparseCheckout") {
		return "sparse_checkout"
	}
	format, _, err := s.checkoutCommand(ctx, workspace.Root, false, cloneRevParseCommand, "--show-object-format")
	if err != nil || strings.TrimSpace(string(format)) != "sha1" {
		return "object_format"
	}
	autocrlf := s.cloneConfigBool(ctx, workspace.Root, "core.autocrlf")
	eol := s.cloneConfigValue(ctx, workspace.Root, "--get", "core.eol")
	if autocrlf || strings.EqualFold(eol, "crlf") {
		return "line_endings"
	}
	return ""
}

func (s *Service) cloneConfigBool(ctx context.Context, root, key string) bool {
	value := s.cloneConfigValue(ctx, root, "--bool", key)
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return false
	}
	return enabled
}

func (s *Service) cloneConfigValue(ctx context.Context, root string, args ...string) string {
	out, _, err := s.checkoutCommand(ctx, root, false, append([]string{"config"}, args...)...)
	if err != nil {
		// Unset keys and core.autocrlf=input have no boolean value. Later commands enforce cancellation.
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (s *Service) probeClone(item Worktree, donor string) (modes cloneModes, err error) {
	parent := filepath.Dir(item.Path)
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return modes, err
	}
	probe := filepath.Join(parent, ".compozy-clone-probe-"+item.ID)
	if err := os.Mkdir(probe, 0o777); err != nil {
		return modes, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(probe)) }()
	info, err := os.Stat(probe)
	if err != nil {
		return modes, err
	}
	modes.executable = info.Mode().Perm()
	modes.regular = modes.executable &^ 0o111
	source := filepath.Join(donor, ".git")
	info, err = os.Stat(source)
	if err != nil {
		return modes, err
	}
	if info.IsDir() {
		source = filepath.Join(source, removalHeadRef)
	}
	return modes, s.cloneFile(source, filepath.Join(probe, "probe"))
}

func (s *Service) cloneCheckout(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	donor string,
	modes cloneModes,
	modified time.Time,
) (cloneCheckoutResult, []byte, error) {
	result := cloneCheckoutResult{Reason: cloneFailedReason}
	var stderr []byte
	run := func(dir string, args ...string) ([]byte, error) {
		out, commandStderr, err := s.checkoutCommand(ctx, dir, false, args...)
		stderr = commandStderr
		return out, err
	}
	if err := registerCloneCheckout(workspace, item, run); err != nil {
		return result, stderr, err
	}
	child := workspace
	child.Root = item.Path
	result.Reason = s.cloneRepositoryReason(ctx, child)
	if result.Reason == "" {
		var err error
		result, err = s.populateCloneCheckout(ctx, item, donor, modes, modified, run)
		if err != nil {
			return result, stderr, err
		}
	}
	if _, err := run(item.Path, "reset", "--quiet", "--hard", "--no-recurse-submodules", removalHeadRef); err != nil {
		return result, stderr, err
	}
	if _, err := run(workspace.Root, worktreeDescriptorName, "unlock", item.Path); err != nil {
		return result, stderr, err
	}
	err := runCloneHook(workspace, item, run)
	return result, stderr, err
}

type cloneCheckoutCommand func(string, ...string) ([]byte, error)

func registerCloneCheckout(workspace Workspace, item Worktree, run cloneCheckoutCommand) error {
	if _, err := run(
		workspace.Root, worktreeDescriptorName, gitWorktreeAddCommand, "--no-checkout", "--lock", "--reason",
		gitAddLockReason, item.Path, item.Branch,
	); err != nil {
		return err
	}
	return nil
}

func (s *Service) populateCloneCheckout(
	ctx context.Context, item Worktree, donor string, modes cloneModes, modified time.Time, run cloneCheckoutCommand,
) (cloneCheckoutResult, error) {
	if _, err := run(
		item.Path, "-c", "index.version=2", "-c", "core.splitIndex=false",
		"-c", "index.sparse=false", "-c", "index.skipHash=false", "read-tree", removalHeadRef,
	); err != nil {
		return cloneCheckoutResult{Reason: cloneFailedReason}, err
	}
	indexPath, err := run(item.Path, cloneRevParseCommand, "--git-path", "index")
	if err != nil {
		return cloneCheckoutResult{Reason: cloneFailedReason}, err
	}
	index := strings.TrimSuffix(string(indexPath), "\n")
	if !filepath.IsAbs(index) {
		index = filepath.Join(item.Path, index)
	}
	return s.cloneAndRecord(ctx, item.Path, donor, modes, modified, index)
}

func (s *Service) cloneAndRecord(
	ctx context.Context, target, donor string, modes cloneModes, modified time.Time, index string,
) (cloneCheckoutResult, error) {
	result := cloneCheckoutResult{Reason: cloneFailedReason}
	raw, err := os.ReadFile(index)
	if err != nil {
		return result, ctx.Err()
	}
	entries, err := parseIndexFiles(raw)
	for _, entry := range entries {
		if entry.regular {
			result.Git++
		}
	}
	if err != nil {
		if errors.Is(err, errIndexUnsupported) {
			result.Reason = "index_version"
		}
		return result, ctx.Err()
	}
	if clonePathsCollide(ctx, target, entries) {
		result.Reason = "path_collision"
		return result, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	excluded, err := s.cloneExclusions(ctx, target)
	if err != nil {
		return result, ctx.Err()
	}
	accepted := s.cloneEntries(ctx, donor, target, modes, modified, entries, excluded, raw)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if accepted > 0 {
		if err := s.writeCloneIndex(index, raw); err == nil {
			result.Cloned = accepted
			result.Git -= accepted
		}
	}
	return result, ctx.Err()
}

func runCloneHook(workspace Workspace, item Worktree, run cloneCheckoutCommand) error {
	rootHooks, err := resolveCloneHooks(workspace.Root, run)
	if err != nil {
		return err
	}
	childHooks, err := resolveCloneHooks(item.Path, run)
	if err != nil {
		return err
	}
	args := []string{}
	if !sameCloneHooks(rootHooks, childHooks) {
		args = append(args, "-c", "core.hooksPath="+rootHooks)
	}
	head, err := run(item.Path, cloneRevParseCommand, removalHeadRef)
	if err != nil {
		return err
	}
	args = append(
		args, "hook", "run", "--ignore-missing", "post-checkout", "--",
		strings.Repeat("0", 40), strings.TrimSpace(string(head)), "1",
	)
	_, err = run(item.Path, args...)
	return err
}

func sameCloneHooks(root, child string) bool {
	if root == child {
		return true
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return false
	}
	childInfo, err := os.Stat(child)
	if err != nil {
		return false
	}
	return os.SameFile(rootInfo, childInfo)
}

func resolveCloneHooks(dir string, run cloneCheckoutCommand) (string, error) {
	output, err := run(dir, cloneRevParseCommand, "--git-path", "hooks")
	if err != nil {
		return "", err
	}
	path := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return filepath.Clean(path), nil
}

func (s *Service) cloneExclusions(ctx context.Context, dir string) (map[string]bool, error) {
	excluded := make(map[string]bool)
	for _, paths := range [][]string{
		{".", ":(exclude,attr:!filter !ident !working-tree-encoding)"},
		{":(attr:eol=crlf)"},
	} {
		args := append([]string{"ls-files", "-z", "--"}, paths...)
		out, _, err := s.checkoutCommand(ctx, dir, true, args...)
		if err != nil {
			return nil, err
		}
		for path := range strings.SplitSeq(string(out), "\x00") {
			excluded[path] = true
		}
	}
	return excluded, nil
}

func (s *Service) writeCloneIndex(index string, raw []byte) (err error) {
	sealIndex(raw)
	lock := index + ".lock"
	file, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			if removeErr := os.Remove(lock); !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	_, writeErr := file.Write(raw)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return s.renameIndex(lock, index)
}
