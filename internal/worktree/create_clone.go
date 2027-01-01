package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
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

func (s *Service) addCheckout(parent context.Context, workspace Workspace, item Worktree, choice cloneChoice) error {
	started := time.Now()
	timeout := s.checkoutTimeout(workspace)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	budgetDeadline, _ := ctx.Deadline()
	parentDeadline, hasParentDeadline := parent.Deadline()
	ownsDeadline := !hasParentDeadline || budgetDeadline.Before(parentDeadline)
	var result cloneCheckoutResult
	var stderr []byte
	var err error
	if choice.Reason != "" {
		result.Reason = choice.Reason
		_, stderr, err = s.checkoutCommand(
			ctx, workspace.Root, false, worktreeDescriptorName, gitWorktreeAddCommand, item.Path, item.Branch,
		)
	} else {
		result, stderr, err = s.cloneCheckout(ctx, workspace, item, choice, started)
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
		attrs = append(attrs, "method", "clone", "donor", choice.Source,
			"cloned_files", result.Cloned, "git_files", result.Git)
		if choice.Source == donorNearest {
			attrs = append(attrs, "donor_changed_files", choice.Changed)
		}
	} else {
		attrs = append(attrs, "method", "git", "reason", result.Reason)
	}
	s.logger.InfoContext(parent, "worktree checkout ready", attrs...)
	return nil
}

func (s *Service) cloneDonorRoot(ctx context.Context, commonDir, donor string) (string, bool) {
	query := func(dir string, args ...string) (string, error) {
		out, _, err := s.checkoutCommand(ctx, dir, false, args...)
		return strings.TrimSuffix(string(out), "\n"), err
	}
	root, err := query(donor, cloneRevParseCommand, "--show-toplevel")
	if err != nil || !filepath.IsAbs(root) || ctx.Err() != nil {
		return "", false
	}
	common, err := query(donor, cloneRevParseCommand, "--path-format=absolute", "--git-common-dir")
	if err != nil || ctx.Err() != nil || !filepath.IsAbs(common) {
		return "", false
	}
	canonical, err := fileutil.CanonicalExistingDirectoryExact(common)
	if err != nil || canonical != commonDir {
		return "", false
	}
	return root, true
}

func (s *Service) cloneRepositoryReason(ctx context.Context, root string) string {
	sparse, ok := s.cloneConfigBool(ctx, root, "core.sparseCheckout")
	if !ok {
		return donorUnavailable
	}
	if sparse {
		return "sparse_checkout"
	}
	format, _, err := s.checkoutCommand(ctx, root, false, cloneRevParseCommand, "--show-object-format")
	if err != nil || ctx.Err() != nil {
		return donorUnavailable
	}
	if strings.TrimSpace(string(format)) != "sha1" {
		return "object_format"
	}
	autocrlf, ok := s.cloneConfigBool(ctx, root, "core.autocrlf")
	if !ok {
		return donorUnavailable
	}
	eol, ok := s.cloneConfigValue(ctx, root, "--get", "core.eol")
	if !ok {
		return donorUnavailable
	}
	if autocrlf || strings.EqualFold(eol, "crlf") {
		return "line_endings"
	}
	return ""
}

func (s *Service) cloneConfigBool(ctx context.Context, root, key string) (bool, bool) {
	value, ok := s.cloneConfigValue(ctx, root, "--bool", key)
	if !ok && key == "core.autocrlf" {
		// Git accepts input for autocrlf but rejects it as a boolean.
		raw, read := s.cloneConfigValue(ctx, root, "--get", key)
		return false, read && strings.EqualFold(raw, "input")
	}
	if !ok || value == "" {
		return false, ok
	}
	enabled, err := strconv.ParseBool(value)
	return enabled, err == nil
}

func (s *Service) cloneConfigValue(ctx context.Context, root, option, key string) (string, bool) {
	out, stderr, err := s.checkoutCommand(ctx, root, false, "config", option, key)
	if ctx.Err() != nil {
		return "", false
	}
	if err != nil {
		return "", gitExitedWithCode(err, 1) && len(bytes.TrimSpace(stderr)) == 0
	}
	return strings.TrimSpace(string(out)), true
}

func (d *donorSearch) probeClone(source string, device uint64, known bool) (modes cloneModes, err error) {
	item := d.item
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
	err = d.service.cloneFile(source, filepath.Join(probe, "probe"))
	if known && cloneUnavailable(err) {
		d.excludedDevices[device] = true
	}
	return modes, err
}

func (s *Service) cloneCheckout(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	choice cloneChoice,
	modified time.Time,
) (cloneCheckoutResult, []byte, error) {
	var result cloneCheckoutResult
	var stderr []byte
	run := func(dir string, args ...string) ([]byte, error) {
		out, commandStderr, err := s.checkoutCommand(ctx, dir, false, args...)
		stderr = commandStderr
		return out, err
	}
	if err := registerCloneCheckout(workspace, item, run); err != nil {
		return result, stderr, err
	}
	if choice.Source == donorNearest {
		head, err := run(item.Path, cloneRevParseCommand, "--verify", removalHeadRef)
		if err != nil {
			return result, stderr, err
		}
		if strings.TrimSpace(string(head)) != choice.Target {
			result.Reason = "branch_moved"
		}
	}
	if result.Reason == "" {
		result.Reason = s.cloneRepositoryReason(ctx, item.Path)
	}
	if result.Reason == "" {
		var err error
		result, err = s.populateCloneCheckout(ctx, item, choice.Donor, choice.Modes, modified, run)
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
