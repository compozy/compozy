package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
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
		_, stderr, err = s.checkoutCommand(ctx, workspace.Root, false, "worktree", "add", item.Path, item.Branch)
	} else {
		result, stderr, err = s.cloneCheckout(ctx, workspace, item, donor, modes)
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
	attrs := []any{"worktree_id", item.ID, "duration_ms", time.Since(started).Milliseconds()}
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
	query := func(dir string, args ...string) (string, error) {
		out, _, err := s.checkoutCommand(ctx, dir, false, args...)
		return strings.TrimSpace(string(out)), err
	}
	root, err := query(donor, "rev-parse", "--show-toplevel")
	if err != nil {
		return donor, modes, "donor_unavailable"
	}
	common, err := query(donor, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return donor, modes, "donor_unavailable"
	}
	own, err := query(workspace.Root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || filepath.Clean(common) != filepath.Clean(own) {
		return donor, modes, "donor_unavailable"
	}
	donor = root
	sparse, _ := query(workspace.Root, "config", "--bool", "core.sparseCheckout")
	if sparse == "true" {
		return donor, modes, "sparse_checkout"
	}
	format, err := query(workspace.Root, "rev-parse", "--show-object-format")
	if err != nil || format != "sha1" {
		return donor, modes, "object_format"
	}
	autocrlf, _ := query(workspace.Root, "config", "--bool", "core.autocrlf")
	eol, _ := query(workspace.Root, "config", "--get", "core.eol")
	if strings.EqualFold(autocrlf, "true") || strings.EqualFold(eol, "crlf") {
		return donor, modes, "line_endings"
	}
	modes, err = s.probeClone(item, donor)
	if errors.Is(err, errCloneUnsupported) {
		return donor, modes, "unsupported_platform"
	}
	if err != nil {
		return donor, modes, "unsupported_filesystem"
	}
	return donor, modes, ""
}

func (s *Service) probeClone(item Worktree, donor string) (modes cloneModes, err error) {
	parent := filepath.Dir(item.Path)
	if err = os.MkdirAll(parent, 0o777); err != nil {
		return modes, err
	}
	probe := filepath.Join(parent, ".compozy-clone-probe-"+item.ID)
	if err = os.RemoveAll(probe); err != nil {
		return modes, err
	}
	if err = os.Mkdir(probe, 0o777); err != nil {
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
		source = filepath.Join(source, "HEAD")
	}
	return modes, s.cloneFile(source, filepath.Join(probe, "probe"))
}

func (s *Service) cloneCheckout(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	donor string,
	modes cloneModes,
) (cloneCheckoutResult, []byte, error) {
	result := cloneCheckoutResult{Reason: "clone_failed"}
	var stderr []byte
	run := func(dir string, args ...string) ([]byte, error) {
		out, commandStderr, err := s.checkoutCommand(ctx, dir, false, args...)
		stderr = commandStderr
		return out, err
	}
	if _, err := run(
		workspace.Root, "worktree", "add", "--no-checkout", "--lock", "--reason",
		gitAddLockReason, item.Path, item.Branch,
	); err != nil {
		return result, stderr, err
	}
	if _, err := run(
		item.Path, "-c", "index.version=2", "-c", "core.splitIndex=false",
		"-c", "index.sparse=false", "-c", "index.skipHash=false", "read-tree", "HEAD",
	); err != nil {
		return result, stderr, err
	}
	indexPath, err := run(item.Path, "rev-parse", "--git-path", "index")
	if err != nil {
		return result, stderr, err
	}
	index := strings.TrimSpace(string(indexPath))
	if !filepath.IsAbs(index) {
		index = filepath.Join(item.Path, index)
	}
	raw, readErr := os.ReadFile(index)
	if readErr == nil {
		entries, parseErr := parseIndexFiles(raw)
		result.Git = len(entries)
		if errors.Is(parseErr, errIndexUnsupported) {
			result.Reason = "index_version"
		}
		if parseErr == nil {
			excluded, excludeErr := s.cloneExclusions(ctx, item.Path)
			if excludeErr == nil {
				accepted := s.cloneEntries(ctx, donor, item.Path, modes, entries, excluded, raw)
				if err := ctx.Err(); err != nil {
					return result, stderr, err
				}
				if accepted > 0 {
					if err := s.writeCloneIndex(index, raw); err == nil {
						result.Cloned = accepted
						result.Git -= accepted
					}
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return result, stderr, err
	}
	if _, err := run(item.Path, "reset", "--quiet", "--hard", "--no-recurse-submodules", "HEAD"); err != nil {
		return result, stderr, err
	}
	if _, err := run(workspace.Root, "worktree", "unlock", item.Path); err != nil {
		return result, stderr, err
	}
	hookConfig, _, configErr := s.checkoutCommand(ctx, workspace.Root, false, "config", "--get", "core.hooksPath")
	args := []string{}
	configuredHooks := strings.TrimSpace(string(hookConfig))
	if configErr == nil && configuredHooks != "" && !filepath.IsAbs(configuredHooks) {
		hooks, err := run(workspace.Root, "rev-parse", "--git-path", "hooks")
		if err != nil {
			return result, stderr, err
		}
		hookPath := strings.TrimSpace(string(hooks))
		if !filepath.IsAbs(hookPath) {
			hookPath = filepath.Join(workspace.Root, hookPath)
		}
		args = append(args, "-c", "core.hooksPath="+hookPath)
	}
	head, err := run(item.Path, "rev-parse", "HEAD")
	if err != nil {
		return result, stderr, err
	}
	args = append(
		args, "hook", "run", "--ignore-missing", "post-checkout", "--",
		strings.Repeat("0", 40), strings.TrimSpace(string(head)), "1",
	)
	_, err = run(item.Path, args...)
	return result, stderr, err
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
		for _, path := range strings.Split(string(out), "\x00") {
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
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return s.renameIndex(lock, index)
}
