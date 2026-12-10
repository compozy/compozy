//go:build windows

package subprocess

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/toolruntime"
)

// Environment markers used by the re-executed test binary that acts as the
// child-argv oracle for TestWindowsBatchLaunchDeliversExactChildArgv.
const (
	windowsArgvHelperEnv  = "ROACH_WINDOWS_ARGV_HELPER"
	windowsArgvFileEnv    = "ROACH_WINDOWS_ARGV_FILE"
	windowsArgvHelperTest = "TestWindowsBatchArgvHelperProcess"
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
			t.Fatalf("Batch process exited with an error. A metacharacter may have split the command: %v", waitErr)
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

// TestWindowsBatchArgvHelperProcess is the child-argv oracle. The fixture .CMD
// re-executes this same test binary with -test.run matching this test and a
// marker environment variable; the helper records the positional arguments
// (after the "--" flag terminator) as JSON and exits. During a normal test run
// the marker is absent and the test skips.
func TestWindowsBatchArgvHelperProcess(t *testing.T) {
	if os.Getenv(windowsArgvHelperEnv) != "1" {
		t.Skip("argv helper process only")
	}

	t.Run("Should write the positional arguments as JSON and exit", func(t *testing.T) {
		argv, err := json.Marshal(flag.Args())
		if err != nil {
			os.Exit(2)
		}
		if err := os.WriteFile(os.Getenv(windowsArgvFileEnv), argv, 0o600); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	})
}

// TestWindowsBatchLaunchDeliversExactChildArgv exercises the full chain a real
// npm .CMD shim uses: shaped cmd.exe -> fixture .CMD -> the re-executed test
// binary, whose CRT CommandLineToArgvW decode is recorded. This asserts the
// child actually receives the original argument, not merely that the raw %*
// tail looks quoted. It covers literal quotes, cmd metacharacters and trailing
// backslashes in paths with spaces.
func TestWindowsBatchLaunchDeliversExactChildArgv(t *testing.T) {
	t.Parallel()

	t.Run("Should deliver each argument verbatim to the child", func(t *testing.T) {
		t.Parallel()

		arguments := []string{
			`{"url":"https://host/?a=1&b=2"}`,
			`a"b&c`,
			`{"a b":"x&y","c":1}`,
			`--url=https://host/?a=1&b=2`,
			`C:\Program Files\CompozyOS\`,
			"exit 0",
		}

		for _, argument := range arguments {
			argument := argument
			t.Run("Should round-trip "+argument, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				spaceDir := filepath.Join(dir, "Program Files")
				if err := os.MkdirAll(spaceDir, 0o755); err != nil {
					t.Fatalf("create spaced directory: %v", err)
				}

				argvFile := filepath.Join(dir, "argv.json")
				helperExe, err := os.Executable()
				if err != nil {
					t.Fatalf("os.Executable() error = %v", err)
				}
				cmdPath := filepath.Join(spaceDir, "argv.CMD")
				// The helper flag comes before the "--" terminator; %* forwards
				// the single shaped argument as the only positional value.
				script := "@echo off\r\n" +
					`"` + helperExe + `" -test.run=` + windowsArgvHelperTest + ` -- %*` + "\r\n" +
					"exit /b %ERRORLEVEL%\r\n"
				if err := os.WriteFile(cmdPath, []byte(script), 0o755); err != nil {
					t.Fatalf("write argv batch fixture: %v", err)
				}

				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()

				env := append(os.Environ(),
					windowsArgvHelperEnv+"=1",
					windowsArgvFileEnv+"="+argvFile,
				)
				proc, err := Launch(ctx, LaunchConfig{
					Command:          cmdPath,
					Executable:       cmdPath,
					Args:             []string{argument},
					Dir:              spaceDir,
					Env:              env,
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
					t.Fatal("argv batch process did not exit within 45s")
				}
				if waitErr := proc.Wait(); waitErr != nil {
					t.Fatalf("argv batch process exited with error (argument may have split): %v", waitErr)
				}

				raw, err := os.ReadFile(argvFile)
				if err != nil {
					t.Fatalf("read child argv marker: %v", err)
				}
				var got []string
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatalf("decode child argv %q: %v", string(raw), err)
				}
				want := []string{argument}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("child argv mismatch for %q:\n got: %#v\nwant: %#v", argument, got, want)
				}
			})
		}
	})
}

// TestWindowsBatchLaunchDeliversMultipleArgumentsVerbatim locks cross-argument
// quoting for the argument shapes Compozy actually passes (flags, package
// specs, paths and URL queries without literal quote characters): every argv
// element must survive as its own element in the child even when earlier
// arguments contain spaces and later arguments contain cmd metacharacters.
func TestWindowsBatchLaunchDeliversMultipleArgumentsVerbatim(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve every argument of a multi-argument launch", func(t *testing.T) {
		t.Parallel()

		vectors := [][]string{
			{
				"-y",
				"--package=@agentclientprotocol/claude-agent-acp@latest",
				"--call",
				"exit 0",
			},
			{"first", "--url=https://host/?a=1&b=2", "last"},
			{`C:\Program Files\nodejs\npx.CMD`, "-y", "a|b&c<d>"},
		}

		for _, want := range vectors {
			want := want
			t.Run("Should round-trip "+strings.Join(want, " "), func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				spaceDir := filepath.Join(dir, "Program Files")
				if err := os.MkdirAll(spaceDir, 0o755); err != nil {
					t.Fatalf("create spaced directory: %v", err)
				}

				argvFile := filepath.Join(dir, "argv.json")
				helperExe, err := os.Executable()
				if err != nil {
					t.Fatalf("os.Executable() error = %v", err)
				}
				cmdPath := filepath.Join(spaceDir, "multi.CMD")
				script := "@echo off\r\n" +
					`"` + helperExe + `" -test.run=` + windowsArgvHelperTest + ` -- %*` + "\r\n" +
					"exit /b %ERRORLEVEL%\r\n"
				if err := os.WriteFile(cmdPath, []byte(script), 0o755); err != nil {
					t.Fatalf("write multi-arg batch fixture: %v", err)
				}

				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				env := append(os.Environ(),
					windowsArgvHelperEnv+"=1",
					windowsArgvFileEnv+"="+argvFile,
				)
				proc, err := Launch(ctx, LaunchConfig{
					Command:          cmdPath,
					Executable:       cmdPath,
					Args:             want,
					Dir:              spaceDir,
					Env:              env,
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
					t.Fatal("multi-arg batch process did not exit within 45s")
				}
				if waitErr := proc.Wait(); waitErr != nil {
					t.Fatalf("multi-arg batch process exited with error: %v", waitErr)
				}

				raw, err := os.ReadFile(argvFile)
				if err != nil {
					t.Fatalf("read child argv marker: %v", err)
				}
				var got []string
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatalf("decode child argv %q: %v", string(raw), err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("multi-arg child argv mismatch:\n got: %#v\nwant: %#v", got, want)
				}
			})
		}
	})
}

func TestWindowsBatchLaunchRejectsUnsafeArguments(t *testing.T) {
	t.Parallel()

	t.Run("Should reject unsupported arguments before starting an unknown shim", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "custom.CMD")
		if err := os.WriteFile(path, []byte("@exit /b 0\r\n"), 0o600); err != nil {
			t.Fatalf("write batch fixture: %v", err)
		}
		proc, err := Launch(t.Context(), LaunchConfig{
			Command: path, Executable: path, Args: []string{`a"b`, `caret^`},
			Dir: dir, DisableTransport: true,
		})
		if proc != nil {
			cleanupProcessShutdownContract(t, proc)
			t.Error("Launch(.CMD) started a process")
		}
		if !errors.Is(err, ErrUnsafeWindowsBatchArgs) {
			t.Errorf("Launch(.CMD) error = %v, want %v", err, ErrUnsafeWindowsBatchArgs)
		}
	})
}

func TestWindowsBatchLaunchInvokesNPMNodeShimDirectly(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the child arguments and the configured process identity", func(t *testing.T) {
		t.Parallel()

		node, err := exec.LookPath("node.exe")
		if err != nil {
			t.Fatalf("resolve Node.js for the npm shim fixture: %v", err)
		}
		dir := t.TempDir()
		moduleDir := filepath.Join(dir, "Program Files", "node_modules")
		shimDir := filepath.Join(moduleDir, ".bin")
		if err := os.MkdirAll(shimDir, 0o755); err != nil {
			t.Fatalf("create npm shim directory: %v", err)
		}
		shimPath := filepath.Join(shimDir, "argv.CMD")
		if err := os.WriteFile(
			shimPath,
			[]byte(strings.ReplaceAll(windowsNPMArgvShim, "\n", "\r\n")),
			0o600,
		); err != nil {
			t.Fatalf("write npm shim fixture: %v", err)
		}
		script := []byte("process.stdout.write(JSON.stringify(process.argv.slice(2)))\n")
		if err := os.WriteFile(filepath.Join(moduleDir, "argv fixture.js"), script, 0o600); err != nil {
			t.Fatalf("write Node.js argv fixture: %v", err)
		}

		const command = "argv.CMD"
		args := []string{`quoted"label`, `caret^`, "two words", ""}
		env := SetEnvValue(os.Environ(), "PATH", filepath.Dir(node))
		env = SetEnvValue(env, "PATHEXT", ".EXE")
		store := toolruntime.NewMemoryStore()
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		proc, err := Launch(ctx, LaunchConfig{
			Command: command, Executable: shimPath, Args: args, Dir: dir, Env: env,
			DisableTransport: true, ProcessRegistry: toolruntime.NewRegistry(store),
		})
		if err != nil {
			t.Fatalf("Launch(npm shim) error = %v", err)
		}
		cleanupProcessShutdownContract(t, proc)
		select {
		case <-proc.Done():
		case <-ctx.Done():
			t.Fatalf("Node.js argv fixture did not exit: %v", ctx.Err())
		}
		if err := proc.Wait(); err != nil {
			t.Fatalf("wait for Node.js argv fixture: %v", err)
		}
		var childArgs []string
		if err := jsonv2.UnmarshalRead(proc.Stdout(), &childArgs); err != nil {
			t.Fatalf("decode Node.js argv: %v", err)
		}
		if !slices.Equal(childArgs, args) {
			t.Errorf("Node.js argv = %q, want %q", childArgs, args)
		}
		records, err := store.ListProcessRecords(ctx, toolruntime.ProcessQuery{})
		if err != nil || len(records) != 1 {
			t.Fatalf("expected one process record, found %d: %v", len(records), err)
		}
		if record := records[0]; record.Command != command || !slices.Equal(record.Args, args) {
			t.Errorf(
				"process record command = %q, args = %q, want %q and %q",
				record.Command,
				record.Args,
				command,
				args,
			)
		}
	})
}

const windowsNPMArgvShim = `@ECHO off
GOTO start
:find_dp0
SET dp0=%~dp0
EXIT /b
:start
SETLOCAL
CALL :find_dp0

IF EXIST "%dp0%\node.exe" (
  SET "_prog=%dp0%\node.exe"
) ELSE (
  SET "_prog=node"
)

endLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & set PATHEXT=%PATHEXT:;.JS;=;% & "%_prog%"  "%dp0%\..\argv fixture.js" %*
`
