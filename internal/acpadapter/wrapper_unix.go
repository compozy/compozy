//go:build unix

package acpadapter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const afterSetup = "--internal-acp-after-setup"

// WrapperPrefix lets the setup command finish before the adapter receives npm settings.
// Use the original npx command if this process cannot replace itself.
func WrapperPrefix() ([]string, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve adapter launcher: %w", err)
	}
	return []string{WrapperFlag, self, afterSetup}, nil
}

// ExecAfterSetup runs in the wrapper child. Keep the PID, pipes and process group.
// Read npm settings here because setup can change HOME, PATH or the working directory.
func ExecAfterSetup(args []string) error {
	if len(args) == 0 || args[0] != afterSetup {
		return nil
	}
	if len(args) < 3 || !filepath.IsAbs(args[1]) || filepath.Base(args[1]) != "node" || !filepath.IsAbs(args[2]) {
		return errors.New("invalid managed adapter command")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("identify adapter directory: %w", err)
	}
	// #nosec G204 -- The wrapper passes absolute Node and adapter paths as separate arguments without a shell.
	if err := syscall.Exec(args[1], args[1:], LaunchEnvironment(os.Environ(), cwd)); err != nil {
		return fmt.Errorf("start managed adapter after account setup: %w", err)
	}
	return nil
}
