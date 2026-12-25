//go:build !windows

package extensionpkg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/testutil"
)

func TestOSBuildCommandRunnerCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should stop the complete process group when canceled", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		pidPath := filepath.Join(directory, "child.pid")
		ctx, cancel := context.WithCancel(testutil.Context(t))
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			_, err := (osBuildCommandRunner{}).Run(ctx, directory, []string{
				"sh",
				"-c",
				"sleep 30 & child=$!; printf '%s' \"$child\" > child.pid; wait",
			})
			errCh <- err
		}()

		pid := waitForBuildRunnerChildPID(t, pidPath)
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Run() error = %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Run() did not return after cancellation")
		}
		if procutil.Alive(pid) {
			t.Fatalf("child process %d is still alive after cancellation", pid)
		}
	})
}

// Invariant: a build that the daemon starts gets no daemon credential, and its failure text is bounded
// and redacted.
func TestOSBuildCommandRunnerKeepsCredentialsOut(t *testing.T) {
	const providerKey = "sk-ant-api03-abcdefghijklmnopqrstuv"
	t.Setenv("ANTHROPIC_API_KEY", providerKey)
	t.Setenv("COMPOZY_VAULT_KEY", "vault-master-value")
	t.Setenv("COMPOZY_INTERNAL_ACCOUNT_TOKEN", "account-handoff-value")
	t.Setenv("COMPOZY_BIN", "/opt/compozy/bin/compozy")
	script := `printf '%s|%s|%s|%s|%s' "${ANTHROPIC_API_KEY-unset}" "${COMPOZY_VAULT_KEY-unset}" ` +
		`"${COMPOZY_INTERNAL_ACCOUNT_TOKEN-unset}" "$COMPOZY_BIN" "${PATH:+path}"`

	t.Run("Should filter the environment of a daemon build", func(t *testing.T) {
		output, err := (osBuildCommandRunner{}).Run(t.Context(), t.TempDir(), []string{"sh", "-c", script})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := string(output.Stdout), "unset|unset|unset|/opt/compozy/bin/compozy|path"; got != want {
			t.Fatalf("build environment = %q, want %q", got, want)
		}
	})

	t.Run("Should give a shell build the environment of the person except internal handoffs", func(t *testing.T) {
		runner := osBuildCommandRunner{inheritEnv: true}
		output, err := runner.Run(t.Context(), t.TempDir(), []string{"sh", "-c", script})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		want := providerKey + "|vault-master-value|unset|/opt/compozy/bin/compozy|path"
		if got := string(output.Stdout); got != want {
			t.Fatalf("build environment = %q, want %q", got, want)
		}
	})

	t.Run("Should bound and redact the output in an error", func(t *testing.T) {
		_, err := (osBuildCommandRunner{}).Run(t.Context(), t.TempDir(), []string{
			"sh", "-c",
			"echo first-line; yes filler | head -n 200000; echo 'key " + providerKey + "' >&2; echo last-line; exit 3",
		})
		if err == nil {
			t.Fatal("Run() error = nil, want the exit status")
		}
		message := err.Error()
		if len(message) > 3*buildCommandErrorTail || strings.Contains(message, "first-line") ||
			!strings.Contains(message, "last-line") {
			t.Fatalf("Run() error has %d bytes, want the bounded end of the output", len(message))
		}
		if strings.Contains(message, providerKey) {
			t.Fatal("Run() error contains the provider key")
		}
	})
}

func waitForBuildRunnerChildPID(t *testing.T, path string) int {
	t.Helper()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			value := strings.TrimSpace(string(data))
			if value != "" {
				pid, parseErr := strconv.Atoi(value)
				if parseErr != nil {
					t.Fatalf("parse child pid %q: %v", data, parseErr)
				}
				return pid
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read child pid: %v", err)
		}
		select {
		case <-deadline.C:
			t.Fatal("child process did not publish its pid")
		case <-ticker.C:
		}
	}
}
