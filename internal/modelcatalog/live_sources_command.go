package modelcatalog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/subprocess"
)

const (
	noDiscoveryDiagnostic = "no diagnostic output"
	discoveryPipeDelay    = time.Second
)

// DiscoveryCommandRequest describes one timeout-bound discovery subprocess.
type DiscoveryCommandRequest struct {
	ProviderID string
	Command    string
	Args       []string
	Dir        string
	Env        []string
	Timeout    time.Duration
}

// DiscoveryCommandResult captures safe subprocess output for parsing.
type DiscoveryCommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// DiscoveryCommandExecutor runs a provider discovery command.
type DiscoveryCommandExecutor interface {
	RunDiscoveryCommand(ctx context.Context, req DiscoveryCommandRequest) (DiscoveryCommandResult, error)
}

// ExecDiscoveryCommandExecutor runs discovery commands as subprocesses.
type ExecDiscoveryCommandExecutor struct{}

var _ DiscoveryCommandExecutor = ExecDiscoveryCommandExecutor{}

// discoveryFailure returns the redacted discovery failure diagnostic, or nil on success.
func discoveryFailure(
	providerID string,
	result DiscoveryCommandResult,
	runErr error,
) error {
	if runErr != nil {
		detail := firstNonEmptyLine(result.Stderr)
		if detail == "" {
			detail = firstNonEmptyLine(result.Stdout)
		}
		if detail != "" {
			return fmt.Errorf("%w: %s", runErr, RedactString(detail))
		}
		return runErr
	}
	if result.ExitCode != 0 {
		detail := firstNonEmptyLine(result.Stderr)
		if detail == "" {
			detail = firstNonEmptyLine(result.Stdout)
		}
		if detail == "" {
			detail = noDiscoveryDiagnostic
		}
		return fmt.Errorf(
			"model catalog: discovery command for %q exited %d: %s",
			providerID,
			result.ExitCode,
			RedactString(detail),
		)
	}
	return nil
}

func (s *LiveProviderSource) listCommand(
	ctx context.Context,
	command string,
	env []string,
	timeout time.Duration,
	now time.Time,
) ([]ModelRow, error) {
	bin, args, err := parseDiscoveryCommand(command)
	if err != nil {
		return nil, err
	}
	result, err := s.commandExecutor.RunDiscoveryCommand(ctx, DiscoveryCommandRequest{
		ProviderID: s.providerID,
		Command:    bin,
		Args:       args,
		Dir:        s.workingDir,
		Env:        env,
		Timeout:    timeout,
	})
	if failure := discoveryFailure(s.providerID, result, err); failure != nil {
		return nil, failure
	}
	rows, err := parseLiveModelPayload(s.providerID, []byte(result.Stdout), now)
	if err == nil {
		return rows, nil
	}
	if s.adapter.parseCommandRows != nil {
		rows, parseErr := s.adapter.parseCommandRows(s.providerID, result.Stdout, now)
		if parseErr == nil {
			return rows, nil
		}
		return nil, fmt.Errorf(
			"model catalog: parse discovery command output for %q: %w",
			s.providerID,
			parseErr,
		)
	}
	lineRows := parseLineModelRows(s.providerID, result.Stdout, now)
	if len(lineRows) > 0 {
		return lineRows, nil
	}
	return nil, fmt.Errorf("model catalog: parse discovery command output for %q: %w", s.providerID, err)
}

func parseDiscoveryCommand(command string) (string, []string, error) {
	parts, err := compozyconfig.SplitCommand(command)
	if err != nil {
		return "", nil, fmt.Errorf("model catalog: parse discovery command %q: %w", command, err)
	}
	if len(parts) == 0 {
		return "", nil, fmt.Errorf("model catalog: discovery command is empty")
	}
	return parts[0], parts[1:], nil
}

func firstEnvValue(env []string, keys ...string) string {
	keySet := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if trimmed := strings.TrimSpace(key); trimmed != "" {
			keySet[trimmed] = struct{}{}
		}
	}
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, exists := keySet[key]; exists && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstNonEmptyLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// RunDiscoveryCommand runs one subprocess with the caller-supplied deadline.
func (ExecDiscoveryCommandExecutor) RunDiscoveryCommand(
	ctx context.Context,
	req DiscoveryCommandRequest,
) (_ DiscoveryCommandResult, err error) {
	if ctx == nil {
		return DiscoveryCommandResult{}, fmt.Errorf("model catalog: discovery command context is required")
	}
	if strings.TrimSpace(req.Command) == "" {
		return DiscoveryCommandResult{}, fmt.Errorf("model catalog: discovery command is required")
	}
	env := slices.Clone(req.Env)
	dir := strings.TrimSpace(req.Dir)
	executable, resolveErr := subprocess.ResolveExecutable(req.Command, env, dir)
	if resolveErr != nil {
		return DiscoveryCommandResult{}, fmt.Errorf("model catalog: resolve discovery executable: %w", resolveErr)
	}
	// #nosec G204 -- discovery commands come from validated provider model discovery config.
	cmd := exec.CommandContext(ctx, executable, req.Args...)
	cmd.Dir = dir
	cmd.Env = env
	// Use a regular file for stdout. Native CLIs can exit before asynchronous
	// pipe writes drain (observed with large OpenCode --verbose catalogs).
	// A file descriptor avoids publishing a successful but truncated generation.
	stdout, err := os.CreateTemp("", "compozy-model-discovery-*")
	if err != nil {
		return DiscoveryCommandResult{}, fmt.Errorf("model catalog: create discovery capture: %w", err)
	}
	defer func() { err = errors.Join(err, stdout.Close(), os.Remove(stdout.Name())) }()
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	runErr := runDiscoveryProcess(cmd)
	if _, seekErr := stdout.Seek(0, io.SeekStart); seekErr != nil {
		return DiscoveryCommandResult{}, errors.Join(runErr, seekErr)
	}
	output, readErr := io.ReadAll(io.LimitReader(stdout, maxLiveDiscoveryPayloadSize+1))
	if readErr != nil {
		return DiscoveryCommandResult{}, errors.Join(runErr, readErr)
	}
	if len(output) > maxLiveDiscoveryPayloadSize {
		return DiscoveryCommandResult{}, fmt.Errorf(
			"model catalog: discovery output exceeds %d bytes",
			maxLiveDiscoveryPayloadSize,
		)
	}
	result := DiscoveryCommandResult{
		Stdout: strings.TrimSpace(string(output)),
		Stderr: strings.TrimSpace(stderr.String()),
	}
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if runErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return result, fmt.Errorf("model catalog: discovery command timed out after %s: %w", req.Timeout, ctx.Err())
		}
		return result, fmt.Errorf("model catalog: discovery command failed: %w", runErr)
	}
	return result, nil
}

// runDiscoveryProcess ends the helpers of a command with its context, because a helper can keep the error pipe open.
func runDiscoveryProcess(cmd *exec.Cmd) error {
	cmd.WaitDelay = discoveryPipeDelay
	procutil.ConfigureCommandProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.SignalCommandProcessGroup(cmd, syscall.SIGKILL) }
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		return errors.Join(err, cmd.Cancel(), cmd.Wait())
	}
	err := cmd.Wait()
	if errors.Is(err, exec.ErrWaitDelay) {
		// The command succeeded and its output file is complete. Only a helper still holds the error pipe.
		err = nil
	}
	return errors.Join(err, procutil.ReleaseCommandProcessGroup(cmd))
}
