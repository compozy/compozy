package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sys/execabs"
)

const (
	setupDiagnosticLimit = 16 * 1024
	defaultPOSIXShell    = "/bin/sh"
)

// errBootstrapSourceMissing reports a listed file that has no content: a dangling link, or a file that
// another process removed after the listing.
var errBootstrapSourceMissing = errors.New("worktree: bootstrap source is missing")

// copyBootstrapFiles copies the ignored files that match copy_list. It validates the registered paths
// once before and once after the copy, because that check reads each workspace and each worktree.
// copyBootstrapFile keeps each destination inside the checkout.
func (s *Service) copyBootstrapFiles(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	explicitPath bool, pack *FilePack,
) error {
	settings, root := s.worktreeSettings(workspace)
	if len(settings.CopyList) == 0 {
		return nil
	}
	if err := s.revalidateMutationPath(ctx, workspace, item, root, explicitPath); err != nil {
		return err
	}
	started := time.Now()
	files, err := s.listBootstrapFiles(ctx, workspace, settings.CopyList)
	if err != nil {
		return err
	}
	missing, excluded := 0, 0
	for _, relative := range files {
		if pack != nil && pack.includes(filepath.ToSlash(relative)) {
			excluded++
			continue
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("worktree: copy bootstrap files: %w", err)
		}
		err := s.copyBootstrapFile(workspace.Root, item.Path, relative)
		if errors.Is(err, errBootstrapSourceMissing) {
			missing++
			continue
		}
		if err != nil {
			return err
		}
	}
	s.logger.InfoContext(
		ctx,
		"worktree bootstrap files copied",
		logWorktreeIDKey, item.ID,
		"files", len(files)-missing-excluded,
		"missing", missing,
		"duration_ms", time.Since(started).Milliseconds(),
	)
	return s.revalidateMutationPath(ctx, workspace, item, root, explicitPath)
}

// listBootstrapFiles returns the complete list of ignored files that match the patterns. A large folder
// has more names than the output limit of Run, so the list streams under the checkout budget.
func (s *Service) listBootstrapFiles(
	parent context.Context,
	workspace Workspace,
	patterns []string,
) ([]string, error) {
	timeout := s.checkoutTimeout(workspace)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	args := []string{"ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--"}
	args = append(args, patterns...)
	_, streams := s.runner.(GitBudgetStreamRunner)
	stdout, stderr, err := s.checkoutCommand(ctx, workspace.Root, streams, args...)
	if err != nil {
		detail := diagnostics.RedactAndBound(string(stderr), 2048)
		if errors.Is(err, context.DeadlineExceeded) && parent.Err() == nil {
			return nil, fmt.Errorf(
				"worktree: list of copy_list files exceeded worktrees.checkout_timeout (%s): %s: %w",
				timeout, detail, err,
			)
		}
		return nil, fmt.Errorf("worktree: enumerate bootstrap files: %s: %w", detail, err)
	}
	if !streams && len(stdout) >= maxGitOutputBytes {
		return nil, errors.New("worktree: list of copy_list files exceeds the Git output limit")
	}
	files := make([]string, 0)
	for raw := range bytes.SplitSeq(stdout, []byte{0}) {
		if len(raw) > 0 {
			files = append(files, string(raw))
		}
	}
	return files, nil
}

func (s *Service) ensurePlacementParent(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	placementRoot string,
	explicitPath bool,
) error {
	if err := s.revalidateMutationPath(ctx, workspace, item, placementRoot, explicitPath); err != nil {
		return err
	}
	parent := filepath.Dir(item.Path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return refusal(ErrConfigInvalid, "worktrees.root is not writable: "+err.Error())
	}
	if err := s.revalidateMutationPath(ctx, workspace, item, placementRoot, explicitPath); err != nil {
		return err
	}
	probe, err := os.CreateTemp(parent, ".compozy-write-probe-")
	if err != nil {
		return refusal(ErrConfigInvalid, "worktrees.root is not writable: "+err.Error())
	}
	probePath := probe.Name()
	if cleanupErr := errors.Join(probe.Close(), os.Remove(probePath)); cleanupErr != nil {
		return fmt.Errorf("worktree: clean placement write probe: %w", cleanupErr)
	}
	return nil
}

func (s *Service) copyBootstrapFile(sourceRoot, targetRoot, relative string) error {
	source := filepath.Join(sourceRoot, filepath.Clean(relative))
	_, canonicalSource, err := fileutil.ResolveExistingPathWithinRoot(sourceRoot, source)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %w", errBootstrapSourceMissing, err)
	}
	if err != nil {
		return fmt.Errorf("worktree: resolve bootstrap source: %w", err)
	}
	canonicalTarget, err := fileutil.CanonicalExistingDirectory(targetRoot)
	if err != nil {
		return fmt.Errorf("worktree: resolve bootstrap target: %w", err)
	}
	insideTarget, err := fileutil.PathWithinRoot(canonicalTarget, canonicalSource)
	if err != nil {
		return fmt.Errorf("worktree: compare bootstrap roots: %w", err)
	}
	if insideTarget {
		return nil
	}
	info, err := os.Lstat(canonicalSource)
	if err != nil {
		return fmt.Errorf("worktree: inspect bootstrap source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	destination := filepath.Join(canonicalTarget, filepath.Clean(relative))
	contained, err := fileutil.PathWithinRoot(canonicalTarget, destination)
	if err != nil || !contained {
		return refusal(ErrConfigInvalid, "worktrees.copy_list escaped the target root")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return fmt.Errorf("worktree: create bootstrap parent: %w", err)
	}
	canonicalParent, err := fileutil.CanonicalExistingDirectory(filepath.Dir(destination))
	if err != nil {
		return fmt.Errorf("worktree: resolve bootstrap destination parent: %w", err)
	}
	parentContained, err := fileutil.PathWithinRoot(canonicalTarget, canonicalParent)
	if err != nil || !parentContained {
		return refusal(ErrConfigInvalid, "worktrees.copy_list destination escaped the target root")
	}
	destination = filepath.Join(canonicalParent, filepath.Base(destination))
	return s.copyBootstrapContent(canonicalSource, destination, info.Mode().Perm())
}

// copyBootstrapContent shares the disk blocks of the source where the filesystem can do it, and copies
// the bytes otherwise. It never replaces a file of the checkout.
func (s *Service) copyBootstrapContent(source, destination string, mode os.FileMode) error {
	if !cloneBlocksChanges(source) {
		err := s.cloneFile(source, destination)
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		if err == nil {
			if err := os.Chmod(destination, mode); err != nil {
				return fmt.Errorf("worktree: secure bootstrap destination: %w", err)
			}
			return nil
		}
	}
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("worktree: open bootstrap source: %w", err)
	}
	defer func() {
		if closeErr := input.Close(); closeErr != nil {
			s.logger.Warn("worktree bootstrap source close failed", "error", closeErr)
		}
	}()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("worktree: create bootstrap destination: %w", err)
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	return errors.Join(copyErr, closeErr)
}

func (s *Service) runSetup(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	explicitPath bool,
) (SetupState, string) {
	settings, root := s.worktreeSettings(workspace)
	command := strings.TrimSpace(settings.SetupCommand)
	if !delegationSetupAllowed(ctx, command) {
		return SetupFailed, "The setup command requires full access."
	}
	if command == "" {
		return SetupNone, ""
	}
	if err := s.revalidateMutationPath(ctx, workspace, item, root, explicitPath); err != nil {
		return SetupFailed, diagnostics.RedactAndBound(err.Error(), setupDiagnosticLimit)
	}
	return s.runWorktreeCommand(ctx, workspace, item, command, settings.SetupTimeout, nil)
}

func bootstrapShell(platform, configured, command string) (string, []string) {
	shell := strings.TrimSpace(configured)
	if platform == "windows" && shell == "" {
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", command}
	}
	if shell == "" {
		shell = defaultPOSIXShell
	}
	return shell, []string{"-c", command}
}

func (s *Service) runWorktreeCommand(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	command string,
	timeout time.Duration,
	onOutput GitOutputHandler,
) (SetupState, string) {
	shell, args := bootstrapShell(runtime.GOOS, s.getenv("SHELL"), command)
	setupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := setupCtx.Err(); err != nil {
		return SetupFailed, err.Error()
	}
	// #nosec G204 -- the worktree setup command is explicit operator configuration for this shell.
	cmd := execabs.CommandContext(context.WithoutCancel(setupCtx), shell, args...)
	cmd.WaitDelay = gitOutputDrainLimit
	cmd.Dir = item.Path
	cmd.Stdin = nil
	cmd.Env = setupEnvironment(s.environ(), workspace, item, shell)
	procutil.ConfigureCommandProcessGroup(cmd)
	// Capture each bounded stream before publishing so multiline secrets are redacted together.
	stdout := newCappedBuffer(setupDiagnosticLimit)
	stderr := newCappedBuffer(setupDiagnosticLimit)
	defer func() {
		if onOutput != nil {
			for _, output := range []GitOutput{
				{Stream: GitOutputStdout, Chunk: []byte(stdout.String())},
				{Stream: GitOutputStderr, Chunk: []byte(stderr.String())},
			} {
				if len(output.Chunk) > 0 {
					onOutput(output)
				}
			}
		}
	}()
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return SetupFailed, diagnostics.RedactAndBound(err.Error(), setupDiagnosticLimit)
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		killErr := procutil.KillCommandProcessGroupAndWait(cmd, time.Second)
		waitErr := cmd.Wait()
		return SetupFailed, diagnostics.RedactAndBound(errors.Join(err, killErr, waitErr).Error(), setupDiagnosticLimit)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	var runErr error
	select {
	case runErr = <-waitCh:
		// The command itself succeeded. A background process that it started kept the output open.
		if errors.Is(runErr, exec.ErrWaitDelay) {
			runErr = nil
		}
		runErr = errors.Join(runErr, procutil.ReleaseCommandProcessGroup(cmd))
	case <-setupCtx.Done():
		stopErr := procutil.StopCommandProcessGroup(cmd, waitCh, procutil.CommandStopGrace)
		if errors.Is(stopErr, procutil.ErrCommandNotReaped) {
			// The process can still write to the buffers, so they are not safe to read.
			stdout, stderr = newCappedBuffer(0), newCappedBuffer(0)
		}
		runErr = errors.Join(setupCtx.Err(), stopErr)
	}
	if runErr == nil {
		return SetupOK, ""
	}
	detail := strings.TrimSpace(stderr.String())
	if detail == "" {
		detail = strings.TrimSpace(stdout.String())
	}
	if detail == "" {
		return SetupFailed, diagnostics.RedactAndBound(runErr.Error(), setupDiagnosticLimit)
	}
	return SetupFailed, diagnostics.RedactAndBound(fmt.Sprintf("%v: %s", runErr, detail), setupDiagnosticLimit)
}

func windowsSetupVariable(name string) bool {
	switch name {
	case "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "USERPROFILE", "TEMP", "TMP", "APPDATA", "LOCALAPPDATA":
		return true
	}
	return false
}

func setupEnvironment(parent []string, workspace Workspace, item Worktree, shell string) []string {
	allowed := make([]string, 0, len(parent)+5)
	trust := procutil.CATrustEnvKeys()
	for _, entry := range parent {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(name))
		if upper == "PATH" || upper == "HOME" || upper == "LANG" || upper == "TMPDIR" ||
			strings.HasPrefix(upper, "LC_") || slices.Contains(trust, upper) ||
			(runtime.GOOS == "windows" && windowsSetupVariable(upper)) {
			allowed = append(allowed, entry)
		}
	}
	return append(allowed,
		"SHELL="+shell,
		"COMPOZY_WORKSPACE_ROOT="+workspace.Root,
		"COMPOZY_WORKTREE_PATH="+item.Path,
		"COMPOZY_WORKTREE_ID="+item.ID,
		"COMPOZY_WORKTREE_BRANCH="+item.Branch,
	)
}

func (s *Service) validateCreatePath(
	ctx context.Context,
	workspace Workspace,
	candidate string,
	explicit bool,
	currentID string,
) error {
	canonicalCandidate, err := canonicalFuturePath(candidate)
	if err != nil {
		if !explicit {
			return refusal(ErrConfigInvalid, "worktrees.root cannot resolve the derived path: "+err.Error())
		}
		return refusal(ErrPathExists, "explicit path cannot be resolved: "+err.Error())
	}
	_, placementRoot := s.worktreeSettings(workspace)
	if !explicit {
		canonicalRoot, rootErr := canonicalFuturePath(placementRoot)
		contained, err := fileutil.PathWithinRoot(canonicalRoot, canonicalCandidate)
		if rootErr != nil || err != nil || !contained {
			return refusal(ErrConfigInvalid, "worktrees.root does not contain the derived path")
		}
	}
	workspaces := []Workspace{workspace}
	if s.resolver != nil {
		workspaces, err = s.resolver.ListWorktreeWorkspaces(ctx)
		if err != nil {
			return fmt.Errorf("worktree: list workspace roots for containment: %w", err)
		}
	}
	for _, registered := range workspaces {
		if explicit && pathsOverlap(canonicalRegisteredPath(registered.Root), canonicalCandidate) {
			return refusal(ErrPathExists, "explicit path overlaps a workspace root")
		}
		rows, listErr := s.store.List(ctx, registered.ID)
		if listErr != nil {
			return fmt.Errorf("worktree: list paths for containment: %w", listErr)
		}
		for _, row := range rows {
			if row.ID == currentID || row.State == StateRemoved || row.State == StateDismissed {
				continue
			}
			if pathsOverlap(canonicalRegisteredPath(row.Path), canonicalCandidate) {
				return refusal(ErrPathExists, "path overlaps an existing worktree")
			}
		}
	}
	return nil
}

func (s *Service) revalidateMutationPath(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	placementRoot string,
	explicitPath bool,
) error {
	canonicalRoot, rootErr := canonicalFuturePath(placementRoot)
	canonicalPath, pathErr := canonicalFuturePath(item.Path)
	if rootErr != nil || pathErr != nil {
		return refusal(ErrConfigInvalid, "worktree path cannot be canonicalized")
	}
	if !explicitPath {
		derived, err := fileutil.PathWithinRoot(canonicalRoot, canonicalPath)
		if err != nil {
			return fmt.Errorf("worktree: compare placement root: %w", err)
		}
		if !derived {
			return refusal(ErrConfigInvalid, "worktrees.root no longer contains the derived path")
		}
	}
	return s.validateCreatePath(ctx, workspace, item.Path, explicitPath, item.ID)
}

// canonicalRegisteredPath resolves a path of the registry for an overlap check. A folder that the daemon
// cannot read, for example on a disk without permission, keeps its registered name below the deepest
// folder that resolves. So that path blocks only a candidate that it overlaps.
func canonicalRegisteredPath(value string) string {
	absolute, err := filepath.Abs(filepath.Clean(value))
	if err != nil {
		return filepath.Clean(value)
	}
	remainder := ""
	for current := absolute; ; {
		if resolved, err := canonicalFuturePath(current); err == nil {
			return filepath.Join(resolved, remainder)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return absolute
		}
		remainder = filepath.Join(filepath.Base(current), remainder)
		current = parent
	}
}

func canonicalFuturePath(value string) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(value))
	if err != nil {
		return "", err
	}
	current := absolute
	var remainder []string
	for {
		resolved, resolveErr := filepath.EvalSymlinks(current)
		if resolveErr == nil {
			for _, v := range slices.Backward(remainder) {
				resolved = filepath.Join(resolved, v)
			}
			return filepath.Clean(resolved), nil
		}
		if !errors.Is(resolveErr, os.ErrNotExist) {
			return "", resolveErr
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", resolveErr
		}
		remainder = append(remainder, filepath.Base(current))
		current = parent
	}
}

func pathsOverlap(first, second string) bool {
	firstContains, firstErr := fileutil.PathWithinRoot(filepath.Clean(first), filepath.Clean(second))
	secondContains, secondErr := fileutil.PathWithinRoot(filepath.Clean(second), filepath.Clean(first))
	return firstErr == nil && secondErr == nil && (firstContains || secondContains)
}
