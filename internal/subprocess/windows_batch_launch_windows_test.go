//go:build windows

package subprocess

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestWindowsBatchLaunchPreservesQuotedArguments is the regression test for
// compozy/compozy#2176. It launches an uppercase .CMD fixture from a path
// containing a space (mirroring C:\Program Files\nodejs\npx.CMD) through the
// real Launch boundary with the same argument shape as the npx adapter
// warm-up, including the single space-containing value "exit 0".
//
// The fixture records the raw %* tail that a npm .CMD shim forwards to node.
// The exact RAW line asserts that cmd.exe's outer-quote stripping removed only
// the shaping wrapper and that the inner quotes around "exit 0" survive.
func TestWindowsBatchLaunchPreservesQuotedArguments(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the spaced batch path and every quoted argument", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		spaceDir := filepath.Join(dir, "Program Files")
		if err := os.MkdirAll(spaceDir, 0o755); err != nil {
			t.Fatalf("create spaced directory: %v", err)
		}

		marker := filepath.Join(dir, "args-marker.txt")
		// Uppercase extension exactly as PATHEXT preserves it on the reporter's machine.
		cmdPath := filepath.Join(spaceDir, "npx.CMD")
		script := "@echo off\r\n" +
			"setlocal\r\n" +
			"> \"" + marker + "\" echo RAW=%*\r\n" +
			"exit /b 0\r\n"
		if err := os.WriteFile(cmdPath, []byte(script), 0o755); err != nil {
			t.Fatalf("write batch fixture: %v", err)
		}

		// Mirror npxPrepareArgs for
		// `npx -y @agentclientprotocol/claude-agent-acp@latest`.
		args := []string{
			"-y",
			"--package=@agentclientprotocol/claude-agent-acp@latest",
			"--call",
			"exit 0",
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		proc, err := Launch(ctx, LaunchConfig{
			Command:          cmdPath,
			Executable:       cmdPath,
			Args:             args,
			Dir:              spaceDir,
			Env:              os.Environ(),
			DisableTransport: true,
		})
		if err != nil {
			t.Fatalf("Launch(.CMD) returned error: %v", err)
		}

		select {
		case <-proc.Done():
		case <-time.After(45 * time.Second):
			if shutdownErr := proc.Shutdown(ctx); shutdownErr != nil {
				t.Logf("shutdown after timeout: %v", shutdownErr)
			}
			t.Fatal("batch process did not exit within 45s")
		}
		if waitErr := proc.Wait(); waitErr != nil {
			t.Fatalf("batch process exited with error: %v", waitErr)
		}

		markerBytes, err := os.ReadFile(marker)
		if err != nil {
			t.Fatalf("read marker: %v", err)
		}
		markerText := string(markerBytes)
		t.Logf("batch marker output:\n%s", markerText)

		// The fixture writes only the RAW line. This is the exact %* tail the
		// npm .CMD shim forwards to node: cmd's outer-quote stripping must have
		// removed only the shaping wrapper, while the inner quotes around
		// "exit 0" and the full --package=... token survive.
		wantRawLine := `RAW=-y --package=@agentclientprotocol/claude-agent-acp@latest --call "exit 0"`
		if got := strings.TrimSpace(markerText); got != wantRawLine {
			t.Fatalf("raw %%* tail mismatch:\nwant: %q\n got: %q", wantRawLine, got)
		}
	})
}

// TestWindowsBatchLaunchProtectsCmdMetacharacters covers the cmd.exe layer of
// the batch shaping: an argument containing a cmd metacharacter (for example
// the '&' in a URL query) must be quoted so it stays one argument after the
// outer /c wrapper quotes are stripped, instead of splitting the command.
func TestWindowsBatchLaunchProtectsCmdMetacharacters(t *testing.T) {
	t.Parallel()

	t.Run("Should quote cmd metacharacters so an ampersand does not split the command", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		spaceDir := filepath.Join(dir, "Program Files")
		if err := os.MkdirAll(spaceDir, 0o755); err != nil {
			t.Fatalf("create spaced directory: %v", err)
		}

		marker := filepath.Join(dir, "args-marker.txt")
		cmdPath := filepath.Join(spaceDir, "probe.CMD")
		script := "@echo off\r\n" +
			"setlocal\r\n" +
			"> \"" + marker + "\" echo RAW=%*\r\n" +
			"exit /b 0\r\n"
		if err := os.WriteFile(cmdPath, []byte(script), 0o755); err != nil {
			t.Fatalf("write batch fixture: %v", err)
		}

		args := []string{"--url=https://host/?a=1&b=2"}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		proc, err := Launch(ctx, LaunchConfig{
			Command:          cmdPath,
			Executable:       cmdPath,
			Args:             args,
			Dir:              spaceDir,
			Env:              os.Environ(),
			DisableTransport: true,
		})
		if err != nil {
			t.Fatalf("Launch(.CMD) returned error: %v", err)
		}

		select {
		case <-proc.Done():
		case <-time.After(45 * time.Second):
			if shutdownErr := proc.Shutdown(ctx); shutdownErr != nil {
				t.Logf("shutdown after timeout: %v", shutdownErr)
			}
			t.Fatal("batch process did not exit within 45s")
		}
		if waitErr := proc.Wait(); waitErr != nil {
			t.Fatalf("batch process exited with error; an unquoted metacharacter may have split the command: %v", waitErr)
		}

		markerBytes, err := os.ReadFile(marker)
		if err != nil {
			t.Fatalf("read marker: %v", err)
		}
		markerText := string(markerBytes)
		t.Logf("batch marker output:\n%s", markerText)

		// The token must reach the batch as one quoted argument; without
		// cmd-aware quoting the '&' splits the command and truncates the URL.
		if !strings.Contains(markerText, `"--url=https://host/?a=1&b=2"`) {
			t.Fatalf("metacharacter argument was not preserved as one quoted token; marker:\n%s", markerText)
		}
	})
}
