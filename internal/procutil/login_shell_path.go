package procutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	loginShellPathProcessDrainDeadline = 250 * time.Millisecond
	// loginShellPathOutputDrainDeadline bounds the wait for processes of the startup files that keep
	// the shell output open. An interactive shell gives them their own process groups.
	loginShellPathOutputDrainDeadline = time.Second
)

var errLoginShellPathOutputTooLarge = errors.New("procutil: login shell PATH output exceeds limit")

// LoginShellPathOptions bounds login shell PATH resolution.
type LoginShellPathOptions struct {
	Timeout        time.Duration
	MaxOutputBytes int
	// AccountShell resolves the account's recorded login shell. Nil uses AccountLoginShell.
	AccountShell func(context.Context) (string, error)
}

// ResolveLoginShellPath returns the PATH produced by the operator's login shell.
func ResolveLoginShellPath(
	ctx context.Context,
	environment []string,
	options LoginShellPathOptions,
) (string, error) {
	if ctx == nil {
		return "", errors.New("procutil: login shell PATH context is required")
	}
	if options.Timeout <= 0 {
		return "", errors.New("procutil: login shell PATH timeout must be positive")
	}
	if options.MaxOutputBytes <= 0 {
		return "", errors.New("procutil: login shell PATH output limit must be positive")
	}
	if runtime.GOOS == "windows" {
		return validateLoginShellPath(environmentValue(environment, "PATH"))
	}

	home := strings.TrimSpace(environmentValue(environment, "HOME"))
	if home == "" || !filepath.IsAbs(home) {
		return "", errors.New("procutil: operator home must be an absolute path")
	}
	// The timeout bounds the whole resolution, account-shell lookup included.
	commandCtx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()
	shell := resolveLoginShell(commandCtx, environment, options.AccountShell)

	output := &boundedCommandOutput{limit: options.MaxOutputBytes}
	command := exec.CommandContext(commandCtx, shell, "-ilc", `printf '\000%s\000' "$PATH"`)
	command.Cancel = func() error {
		return SignalCommandProcessGroup(command, syscall.SIGKILL)
	}
	command.Dir = filepath.Clean(home)
	command.Env = withEnvironmentValue(environment, "DISABLE_AUTO_UPDATE", "true")
	command.Stdout = output
	command.WaitDelay = loginShellPathOutputDrainDeadline
	ConfigureCommandProcessGroup(command)
	if err := command.Start(); err != nil {
		return "", fmt.Errorf("procutil: start login shell PATH resolver: %w", err)
	}
	if err := RegisterCommandProcessGroup(command); err != nil {
		killErr := KillCommandProcessGroupAndWait(command, loginShellPathProcessDrainDeadline)
		waitErr := command.Wait()
		return "", errors.Join(
			fmt.Errorf("procutil: register login shell process group: %w", err),
			killErr,
			waitErr,
		)
	}
	waitErr := command.Wait()
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		// The shell exited with success, so the output it wrote is complete.
		waitErr = nil
	}
	releaseErr := ReleaseCommandProcessGroup(command)
	if err := errors.Join(waitErr, releaseErr); err != nil {
		if ctxErr := commandCtx.Err(); ctxErr != nil {
			return "", fmt.Errorf("procutil: resolve login shell PATH: %w", errors.Join(ctxErr, releaseErr))
		}
		return "", fmt.Errorf("procutil: wait for login shell PATH resolver: %w", err)
	}
	if output.exceeded {
		return "", fmt.Errorf(
			"procutil: login shell PATH output exceeded %d bytes: %w",
			options.MaxOutputBytes,
			errLoginShellPathOutputTooLarge,
		)
	}

	path, err := parseLoginShellPath(output.data)
	if err != nil {
		return "", err
	}
	return validateLoginShellPath(path)
}

type boundedCommandOutput struct {
	data     []byte
	limit    int
	exceeded bool
}

func (o *boundedCommandOutput) Write(chunk []byte) (int, error) {
	remaining := o.limit - len(o.data)
	if remaining > 0 {
		keep := min(len(chunk), remaining)
		o.data = append(o.data, chunk[:keep]...)
	}
	if len(chunk) > remaining {
		o.exceeded = true
	}
	return len(chunk), nil
}

func parseLoginShellPath(output []byte) (string, error) {
	before, _, found := bytes.CutLast(output, []byte{0})
	if !found {
		return "", errors.New("procutil: login shell PATH terminator is missing")
	}
	_, path, found := bytes.CutLast(before, []byte{0})
	if !found {
		return "", errors.New("procutil: login shell PATH delimiter is missing")
	}
	return string(path), nil
}

func validateLoginShellPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("procutil: login shell PATH is empty")
	}
	if strings.ContainsAny(path, "\x00\r\n") {
		return "", errors.New("procutil: login shell PATH contains an invalid delimiter")
	}
	return path, nil
}

// resolveLoginShell keeps the inherited SHELL, which a launchd-started desktop
// app receives from the login session, when it names an executable; otherwise
// it falls back to the account's recorded shell before a platform default.
func resolveLoginShell(
	ctx context.Context,
	environment []string,
	accountShell func(context.Context) (string, error),
) string {
	if shell := strings.TrimSpace(environmentValue(environment, "SHELL")); filepath.IsAbs(shell) {
		if _, err := exec.LookPath(shell); err == nil {
			return shell
		}
	}
	if accountShell == nil {
		accountShell = AccountLoginShell
	}
	if shell, err := accountShell(ctx); err == nil && filepath.IsAbs(shell) {
		return shell
	}
	return defaultLoginShell()
}

func defaultLoginShell() string {
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

func environmentValue(environment []string, key string) string {
	for _, entry := range slices.Backward(environment) {
		name, value, found := strings.Cut(entry, "=")
		if found && name == key {
			return value
		}
	}
	return ""
}

func withEnvironmentValue(environment []string, key string, value string) []string {
	result := make([]string, 0, len(environment)+1)
	written := false
	for _, entry := range environment {
		name, _, found := strings.Cut(entry, "=")
		if !found || name != key {
			result = append(result, entry)
			continue
		}
		if !written {
			result = append(result, key+"="+value)
			written = true
		}
	}
	if !written {
		result = append(result, key+"="+value)
	}
	return result
}
