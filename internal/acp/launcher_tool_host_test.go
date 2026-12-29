package acp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acpadapter"
	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/toolruntime"
	shellquote "github.com/kballard/go-shellquote"
)

// Owner: ACP connection setup. First-read diagnostics must use the configured logger without a race.
func TestConfigureAgentConnection(t *testing.T) {
	t.Parallel()
	t.Run("Should install diagnostics before receiving immediate EOF", func(t *testing.T) {
		t.Parallel()
		for range 100 {
			handle := newFakeHandle(t.TempDir())
			if err := handle.stdoutWriter.Close(); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			driver := New(WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
			process := &AgentProcess{}
			driver.configureAgentConnection(process, handle, nil)
			select {
			case <-process.conn.Done():
			case <-t.Context().Done():
				t.Fatal("connection did not settle after EOF")
			}
			if err := handle.stdoutReader.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestLocalLauncherLaunchProvidesWorkingPipes(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
	handle, err := launcher.Launch(testutil.Context(t), LaunchSpec{
		Command: "sh -c 'read line; printf \"%s\\n\" \"$line\"; sleep 0.1'",
		Cwd:     root,
		Env:     os.Environ(),
	})
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if stopErr := handle.Stop(cleanupCtx); stopErr != nil {
			t.Fatalf("handle.Stop() cleanup error = %v", stopErr)
		}
	})
	if handle.PID() <= 0 {
		t.Fatalf("handle.PID() = %d, want positive pid", handle.PID())
	}
	if handle.Cwd() != root {
		t.Fatalf("handle.Cwd() = %q, want %q", handle.Cwd(), root)
	}

	if _, err := handle.Stdin().Write([]byte("hello launcher\n")); err != nil {
		t.Fatalf("handle.Stdin().Write() error = %v", err)
	}
	if err := handle.Stdin().Close(); err != nil {
		t.Fatalf("handle.Stdin().Close() error = %v", err)
	}
	output := make([]byte, len("hello launcher\n"))
	if _, err := io.ReadFull(handle.Stdout(), output); err != nil {
		t.Fatalf("io.ReadFull(stdout) error = %v", err)
	}
	if got := string(output); got != "hello launcher\n" {
		t.Fatalf("stdout = %q, want %q", got, "hello launcher\n")
	}
	if err := handle.Wait(); err != nil {
		t.Fatalf("handle.Wait() error = %v", err)
	}
	select {
	case <-handle.Done():
	case <-time.After(time.Second):
		t.Fatal("handle.Done() did not close after process exit")
	}
}

func TestLocalConstructorsReturnInterfaceImplementations(t *testing.T) {
	t.Parallel()

	if launcher := NewLocalLauncher(nil, 0); launcher == nil {
		t.Fatal("NewLocalLauncher() = nil, want launcher")
	}
	var missingContext context.Context
	if _, err := NewLocalToolHost(missingContext, t.TempDir(), "", nil); err == nil {
		t.Fatal("NewLocalToolHost(nil context) error = nil, want context validation failure")
	}

	host, err := NewLocalToolHost(t.Context(), t.TempDir(), "", nil)
	if err != nil {
		t.Fatalf("NewLocalToolHost() error = %v", err)
	}
	localHost, ok := host.(*localToolHost)
	if !ok {
		t.Fatalf("NewLocalToolHost() type = %T, want *localToolHost", host)
	}
	if localHost.terminals == nil {
		t.Fatal("NewLocalToolHost() terminals = nil, want terminal manager")
	}
	localHost.Close()
}

func TestLocalLauncherLaunchInvalidCommandReturnsError(t *testing.T) {
	t.Parallel()

	launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
	if _, err := launcher.Launch(testutil.Context(t), LaunchSpec{
		Command: "definitely-not-an-compozy-test-command",
		Cwd:     t.TempDir(),
	}); err == nil {
		t.Fatal("Launch(invalid command) error = nil, want non-nil")
	}
}

func TestLocalLauncherPrepareLaunchForwardsLeadingEnvironment(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should forward a route account's leading assignments as environment, not as the executable",
		func(t *testing.T) {
			t.Parallel()

			launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
			spec, err := launcher.PrepareLaunch(testutil.Context(t), LaunchSpec{
				Command: "QA_ACCOUNT=seat-two QA_HOME='/tmp/seat two' sh -c true",
				Cwd:     t.TempDir(),
				Env:     []string{"PATH=" + os.Getenv("PATH"), "QA_ACCOUNT=operator"},
			})
			if err != nil {
				t.Fatalf("PrepareLaunch(env-prefixed command) error = %v", err)
			}
			if filepath.Base(spec.ResolvedExecutable) != "sh" || !slices.Equal(spec.Args, []string{"-c", "true"}) {
				t.Fatalf(
					"PrepareLaunch() executable/args = %q %v, want sh [-c true]",
					spec.ResolvedExecutable,
					spec.Args,
				)
			}
			if strings.Contains(spec.Command, "QA_ACCOUNT") {
				t.Fatalf("PrepareLaunch() command = %q, want the assignments out of argv", spec.Command)
			}
			for key, want := range map[string]string{"QA_ACCOUNT": "seat-two", "QA_HOME": "/tmp/seat two"} {
				if got, ok := envValue(spec.Env, key); !ok || got != want {
					t.Fatalf("PrepareLaunch() env %s = %q (%t), want %q", key, got, ok, want)
				}
			}
		},
	)

	t.Run("Should keep internal daemon handoff variables out of the agent launch", func(t *testing.T) {
		t.Parallel()

		keys := []string{
			"COMPOZY_INTERNAL_RESTART_OPERATION_ID",
			"COMPOZY_INTERNAL_LOG_MIRROR_STDERR",
			procutil.InternalHandoffEnvPrefix + "TEST_HANDOFF",
		}
		command := "sh -c true"
		env := []string{"PATH=" + os.Getenv("PATH")}
		for _, key := range keys {
			command = key + "=from-command " + command
			env = append(env, key+"=from-daemon")
		}
		launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
		spec, err := launcher.PrepareLaunch(testutil.Context(t), LaunchSpec{
			Command: command,
			Cwd:     t.TempDir(),
			Env:     env,
		})
		if err != nil {
			t.Fatalf("PrepareLaunch(handoff assignment) error = %v", err)
		}
		for _, key := range keys {
			if got, ok := envValue(spec.Env, key); ok {
				t.Fatalf("PrepareLaunch() env %s = %q, want absent", key, got)
			}
		}
	})
}

func TestLocalLauncherLaunchHonorsCanceledContext(t *testing.T) {
	t.Parallel()

	launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
	spec := LaunchSpec{Command: "sh -c 'sleep 1'", Cwd: t.TempDir()}
	var missingContext context.Context
	if _, err := launcher.PrepareLaunch(missingContext, spec); err == nil {
		t.Fatal("PrepareLaunch(nil) error = nil, want context validation failure")
	}
	if _, err := launcher.Launch(missingContext, spec); err == nil {
		t.Fatal("Launch(nil) error = nil, want context validation failure")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := launcher.Launch(ctx, spec)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Launch(canceled context) error = %v, want context canceled", err)
	}
}

func TestDriverStartUsesFinalEnvironmentForProviderExecutable(t *testing.T) {
	t.Parallel()
	t.Run("Should probe and launch the provider executable from the final PATH", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Unix executable fixture; Windows environment semantics are covered separately")
		}

		providerBin := t.TempDir()
		commandName := "sh"
		daemonCommand, err := exec.LookPath(commandName)
		if err != nil {
			t.Fatalf("exec.LookPath(%s) error = %v", commandName, err)
		}

		testBinary, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable() error = %v", err)
		}
		providerCommand := filepath.Join(providerBin, commandName)
		if err := os.Symlink(testBinary, providerCommand); err != nil {
			t.Fatalf("os.Symlink(provider PATH command) error = %v", err)
		}
		if filepath.Clean(daemonCommand) == filepath.Clean(providerCommand) {
			t.Fatalf("daemon and final PATH both resolved %q; fixture requires distinct executables", commandName)
		}

		finalEnv := helperEnv("echo_prompt", "")
		finalEnv = append(finalEnv, "PATH="+providerBin)
		probeEnv := &providers.ProbeEnv{
			ProviderName: "provider-a",
			PreStartScope: providers.PreStartScope{
				WorkspaceID:  "workspace-a",
				HomeIdentity: t.TempDir(),
			},
			LookPath: func(command string) (string, error) {
				candidate := filepath.Join(providerBin, command)
				info, statErr := os.Stat(candidate)
				if statErr != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
					return "", exec.ErrNotFound
				}
				return candidate, nil
			},
			CommandEnv: finalEnv,
		}
		preStarter := &recordingProviderPreStarter{delegate: providers.NewPreStarter()}
		driver := New(
			WithLogger(testDiscardLogger()),
			WithProviderPreStarter(preStarter),
		)
		command := shellquote.Join(commandName, "-test.run=TestACPHelperProcess")
		finalCwd := t.TempDir()
		process, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:    "provider-path-helper",
			Command:      command,
			Cwd:          finalCwd,
			Env:          finalEnv,
			Permissions:  compozyconfig.PermissionModeApproveAll,
			ProviderName: "provider-a",
			ProviderConfig: &compozyconfig.ProviderConfig{
				Command:  command,
				AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			},
			ProviderAuthEnv: probeEnv,
		})
		if err != nil {
			t.Fatalf("Start(final provider PATH helper) error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := driver.Stop(testutil.Context(t), process); stopErr != nil {
				t.Errorf("Stop(final provider PATH helper) error = %v", stopErr)
			}
		})
		if got := process.Command; got != providerCommand {
			t.Fatalf("AgentProcess.Command = %q, want final PATH executable %q", got, providerCommand)
		}
		if preStarter.env == nil {
			t.Fatal("PreStart ProbeEnv = nil, want terminal launch identity")
		}
		launchStatus, err := providers.LaunchCommandStatus(
			testutil.Context(t),
			preStarter.provider,
			preStarter.env,
		)
		if err != nil {
			t.Fatalf("LaunchCommandStatus() error = %v", err)
		}
		if launchStatus == nil || launchStatus.Path != providerCommand {
			t.Fatalf("LaunchCommandStatus() = %#v, want path %q", launchStatus, providerCommand)
		}
		canonicalFinalCwd := mustCanonicalDir(t, finalCwd)
		if preStarter.env.CommandDir != canonicalFinalCwd {
			t.Fatalf(
				"PreStart CommandDir = %q, want final cwd %q",
				preStarter.env.CommandDir,
				canonicalFinalCwd,
			)
		}
		wantEffectiveCommand := effectiveCommandString(providerCommand, []string{"-test.run=TestACPHelperProcess"})
		if preStarter.provider.Command != wantEffectiveCommand {
			t.Fatalf(
				"PreStart provider command = %q, want effective command %q",
				preStarter.provider.Command,
				wantEffectiveCommand,
			)
		}
	})
}

func TestLocalProcessHandleStopTerminatesProcess(t *testing.T) {
	t.Parallel()

	launcher := newLocalLauncher(testDiscardLogger(), 10*time.Millisecond, 0)
	handle, err := launcher.Launch(testutil.Context(t), LaunchSpec{
		Command: "sh -c 'while :; do sleep 1; done'",
		Cwd:     t.TempDir(),
		Env:     os.Environ(),
	})
	if err != nil {
		t.Fatalf("Launch(long-running) error = %v", err)
	}

	stopCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := handle.Stop(stopCtx); err != nil {
		t.Fatalf("handle.Stop() error = %v", err)
	}
	select {
	case <-handle.Done():
	case <-time.After(time.Second):
		t.Fatal("handle.Done() did not close after Stop")
	}
	if err := handle.Wait(); err != nil {
		t.Fatalf("handle.Wait() after Stop error = %v", err)
	}
}

func TestLocalToolHostReadTextFile(t *testing.T) {
	t.Parallel()

	host, root := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
	target := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(target, []byte("from disk"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}

	content, err := host.ReadTextFile(testutil.Context(t), acpsdk.ReadTextFileRequest{Path: "notes.txt"})
	if err != nil {
		t.Fatalf("ReadTextFile() error = %v", err)
	}
	if content != "from disk" {
		t.Fatalf("ReadTextFile() = %q, want %q", content, "from disk")
	}

	if _, err := host.ReadTextFile(testutil.Context(t), acpsdk.ReadTextFileRequest{Path: "missing.txt"}); err == nil {
		t.Fatal("ReadTextFile(missing) error = nil, want non-nil")
	}
	if err := os.Truncate(target, maxTextFileBytes+1); err != nil {
		t.Fatal(err)
	}
	t.Run("Should refuse a complete file above the read limit", func(t *testing.T) {
		got, err := host.ReadTextFile(t.Context(), acpsdk.ReadTextFileRequest{Path: target})
		if got != "" || err == nil || !strings.Contains(err.Error(), "file exceeds read limit") {
			t.Fatalf("oversized file = %d bytes, %v", len(got), err)
		}
	})
	t.Run("Should refuse a directory", func(t *testing.T) {
		got, err := host.ReadTextFile(t.Context(), acpsdk.ReadTextFileRequest{Path: root})
		if got != "" || !errors.Is(err, fileutil.ErrDirectory) {
			t.Fatalf("directory = %d bytes, %v", len(got), err)
		}
	})
	t.Run("Should read a bounded range on either side of a large line", func(t *testing.T) {
		file, err := os.Create(filepath.Join(root, "ranges.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString("ok\n"); err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteAt([]byte("\nend\r\n"), maxTextFileBytes+4); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name        string
			line, limit *uint32
			want        string
		}{
			{"Should stop at the first line", new(uint32(1)), new(uint32(1)), "ok"},
			{"Should skip an oversized line", new(uint32(3)), new(uint32(1)), "end\r"},
			{"Should keep trailing separators", new(uint32(3)), nil, "end\r\n"},
			{"Should return no lines after EOF", new(uint32(7)), nil, ""},
			{"Should respect a zero limit", new(uint32(1)), new(uint32(0)), ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := host.ReadTextFile(t.Context(), acpsdk.ReadTextFileRequest{
					Path: file.Name(), Line: tc.line, Limit: tc.limit,
				})
				if err != nil || got != tc.want {
					t.Fatalf("read range = %q, %v, want %q", got, err, tc.want)
				}
			})
		}
		got, err := host.ReadTextFile(t.Context(), acpsdk.ReadTextFileRequest{
			Path: file.Name(), Line: new(uint32(2)), Limit: new(uint32(1)),
		})
		if got != "" || err == nil || !strings.Contains(err.Error(), "exceed the read limit") {
			t.Fatalf("oversized range = %d bytes, %v", len(got), err)
		}
	})
}

func TestLocalToolHostWriteTextFile(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		path         string
		linkTarget   string
		createMode   os.FileMode
		existingMode os.FileMode
	}{
		{"Should create ordinary files with the daemon umask", "nested/notes.txt", "", 0o644, 0o600},
		{"Should keep example files ordinary", ".env.example", "", 0o644, 0o600},
		{"Should restrict new credential files", "nested/.env", "", 0o600, 0o640},
		{"Should recognize the requested folder name", ".aws/credentials", "actual", 0o600, 0o640},
		{"Should recognize the resolved folder name", "alias/credentials", ".aws", 0o600, 0o640},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			host, root := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
			target := filepath.Join(root, tc.path)
			if tc.linkTarget != "" {
				dir := filepath.Join(root, tc.linkTarget)
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dir, filepath.Dir(target)); err != nil {
					t.Fatal(err)
				}
				target = filepath.Join(dir, filepath.Base(target))
			}
			if err := host.WriteTextFile(t.Context(), tc.path, "saved"); err != nil {
				t.Fatalf("WriteTextFile() error = %v", err)
			}
			content, err := os.ReadFile(target)
			if err != nil || string(content) != "saved" {
				t.Fatalf("read %q = %q, %v, want saved", target, content, err)
			}

			// Compare with a local reference to respect the process umask without changing it.
			reference := filepath.Join(root, "reference")
			if err := os.WriteFile(reference, nil, tc.createMode); err != nil {
				t.Fatal(err)
			}
			if got, want := writtenFileMode(t, target), writtenFileMode(t, reference); got != want {
				t.Fatalf("created mode = %v, want %04o after umask (%v)", got, tc.createMode, want)
			}
			if err := os.Chmod(target, tc.existingMode); err != nil {
				t.Fatal(err)
			}
			before := writtenFileMode(t, target)
			if err := host.WriteTextFile(t.Context(), target, "changed"); err != nil {
				t.Fatal(err)
			}
			if after := writtenFileMode(t, target); after != before {
				t.Fatalf("mode after overwrite = %v, want %v", after, before)
			}
		})
	}
}

func writtenFileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("os.Stat(%q) error = %v", path, err)
	}
	return info.Mode().Perm()
}

func TestLocalToolHostRejectsNullBytePaths(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		run  func(*testing.T, *localToolHost) error
	}{
		{
			name: "Should reject NUL bytes for read tool paths",
			run: func(t *testing.T, host *localToolHost) error {
				_, err := host.ReadTextFile(testutil.Context(t), acpsdk.ReadTextFileRequest{Path: "leak\x00.txt"})
				return err
			},
		},
		{
			name: "Should reject NUL bytes for write tool paths",
			run: func(t *testing.T, host *localToolHost) error {
				return host.WriteTextFile(testutil.Context(t), "leak\x00.txt", "saved")
			},
		},
		{
			name: "Should reject NUL bytes for direct resolution",
			run: func(_ *testing.T, host *localToolHost) error {
				_, err := host.ResolvePath("leak\x00.txt")
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			host, root := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
			err := tc.run(t, host)
			if !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("null-byte path error = %v, want ErrInvalidPath", err)
			}
			matches, globErr := filepath.Glob(filepath.Join(root, "leak*"))
			if globErr != nil {
				t.Fatalf("filepath.Glob(leak*) error = %v", globErr)
			}
			if len(matches) != 0 {
				t.Fatalf("leak artifacts = %#v, want none", matches)
			}
		})
	}
}

func TestLocalToolHostResolvePath(t *testing.T) {
	t.Parallel()

	host, root := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
	resolved, err := host.ResolvePath("inside.txt")
	if err != nil {
		t.Fatalf("ResolvePath(relative) error = %v", err)
	}
	if want := filepath.Join(mustCanonicalDir(t, root), "inside.txt"); resolved != want {
		t.Fatalf("ResolvePath(relative) = %q, want %q", resolved, want)
	}

	if _, err := host.ResolvePath(filepath.Join(root, "..", "escape.txt")); !errors.Is(err, ErrPathOutsideWorkspace) {
		t.Fatalf("ResolvePath(outside) error = %v, want ErrPathOutsideWorkspace", err)
	}
}

func TestLocalToolHostAuthorize(t *testing.T) {
	t.Parallel()

	approveAll, _ := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
	for _, op := range []PermissionOperation{
		PermissionOperationReadTextFile,
		PermissionOperationWriteTextFile,
		PermissionOperationRequestToolGrant,
	} {
		if err := approveAll.Authorize(op); err != nil {
			t.Fatalf("Authorize(%s) with approve-all error = %v", op, err)
		}
	}

	denyAll, _ := newTestLocalToolHost(t, compozyconfig.PermissionModeDenyAll)
	for _, op := range []PermissionOperation{
		PermissionOperationReadTextFile,
		PermissionOperationWriteTextFile,
		PermissionOperationRequestToolGrant,
	} {
		if err := denyAll.Authorize(op); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("Authorize(%s) with deny-all error = %v, want ErrPermissionDenied", op, err)
		}
	}
}

func TestWithLocalAdditionalRootsAccumulatesAcrossOptions(t *testing.T) {
	t.Parallel()

	t.Run("Should accumulate additional roots across repeated options", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		first := t.TempDir()
		second := t.TempDir()
		host, err := newLocalToolHost(
			testutil.Context(t),
			root,
			compozyconfig.PermissionModeApproveAll,
			testDiscardLogger(),
			WithLocalAdditionalRoots(first),
			WithLocalAdditionalRoots(second),
		)
		if err != nil {
			t.Fatalf("newLocalToolHost() error = %v", err)
		}
		t.Cleanup(host.Close)

		if got, want := host.permissions.roots, []string{
			mustCanonicalDir(t, root),
			mustCanonicalDir(t, first),
			mustCanonicalDir(t, second),
		}; !slices.Equal(got, want) {
			t.Fatalf("permission roots = %#v, want %#v", got, want)
		}
	})
}

func TestLocalToolHostCreateTerminalUsesResolvedCwd(t *testing.T) {
	t.Parallel()

	host, root := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
	cwd := filepath.Join(root, "work")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", cwd, err)
	}
	var missingContext context.Context
	if _, err := createACPTestTerminal(missingContext, host, acpsdk.CreateTerminalRequest{
		SessionId: "sess-invalid",
		Command:   "pwd",
	}); err == nil {
		t.Fatal("CreateTerminal(nil context) error = nil, want context validation failure")
	}
	host.terminals.mu.RLock()
	terminalCount := len(host.terminals.terminals)
	host.terminals.mu.RUnlock()
	if terminalCount != 0 {
		t.Fatalf("terminal count after rejected create = %d, want 0", terminalCount)
	}

	response, err := createACPTestTerminal(testutil.Context(t), host, acpsdk.CreateTerminalRequest{
		SessionId: "sess-terminal",
		Command:   "pwd",
		Cwd:       new(cwd),
	})
	if err != nil {
		t.Fatalf("CreateTerminal() error = %v", err)
	}
	if _, err := host.WaitForTerminalExit(testutil.Context(t), string(response.TerminalId)); err != nil {
		t.Fatalf("WaitForTerminalExit() error = %v", err)
	}
	output, err := host.TerminalOutput(string(response.TerminalId))
	if err != nil {
		t.Fatalf("TerminalOutput() error = %v", err)
	}
	if got, want := strings.TrimSpace(output), mustCanonicalDir(t, cwd); got != want {
		t.Fatalf("terminal cwd output = %q, want %q", got, want)
	}
}

func TestLocalToolHostCreateTerminalRegistersProcess(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	root := t.TempDir()
	store := toolruntime.NewMemoryStore()
	registry := toolruntime.NewRegistry(store)
	host, err := newLocalToolHost(
		ctx,
		root,
		compozyconfig.PermissionModeApproveAll,
		testDiscardLogger(),
		withACPTestTerminalCore(t, registry),
	)
	if err != nil {
		t.Fatalf("newLocalToolHost() error = %v", err)
	}
	t.Cleanup(host.Close)

	response, err := createACPTestTerminal(ctx, host, acpsdk.CreateTerminalRequest{
		SessionId: "sess-terminal",
		Command:   "pwd",
	})
	if err != nil {
		t.Fatalf("CreateTerminal() error = %v", err)
	}
	if _, err := host.WaitForTerminalExit(ctx, string(response.TerminalId)); err != nil {
		t.Fatalf("WaitForTerminalExit() error = %v", err)
	}

	records, err := store.ListProcessRecords(ctx, toolruntime.ProcessQuery{
		Scope: toolruntime.InterruptScope{TerminalID: string(response.TerminalId)},
	})
	if err != nil {
		t.Fatalf("ListProcessRecords() error = %v", err)
	}
	if got, want := len(records), 1; got != want {
		t.Fatalf("records = %d, want %d", got, want)
	}
	record := records[0]
	if record.Source != toolruntime.ProcessSourceTerminal {
		t.Fatalf("record.Source = %q, want terminal", record.Source)
	}
	if record.Owner.TerminalID != string(response.TerminalId) {
		t.Fatalf("record.Owner.TerminalID = %q, want %q", record.Owner.TerminalID, string(response.TerminalId))
	}
	if record.State != toolruntime.ProcessStateCompleted {
		t.Fatalf("record.State = %q, want completed", record.State)
	}
}

func TestLocalToolHostWaitForTerminalExitSignalOnlyFailure(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal behavior")
	}

	t.Run("Should return error for signal-only exit", func(t *testing.T) {
		host, _ := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
		response, err := createACPTestTerminal(testutil.Context(t), host, acpsdk.CreateTerminalRequest{
			SessionId: "sess-terminal",
			Command:   "/bin/sh",
			Args:      []string{"-c", "kill -TERM $$"},
		})
		if err != nil {
			t.Fatalf("CreateTerminal() error = %v", err)
		}

		exitCode, err := host.WaitForTerminalExit(testutil.Context(t), string(response.TerminalId))
		if err == nil {
			t.Fatal("WaitForTerminalExit() error = nil, want signal failure")
		}
		if exitCode == 0 {
			t.Fatalf("WaitForTerminalExit() exitCode = %d, want non-zero fallback", exitCode)
		}
		if !strings.Contains(err.Error(), "signal") {
			t.Fatalf("WaitForTerminalExit() error = %v, want signal detail", err)
		}
	})
}

func TestLocalToolHostScopedInterruptStopsOnlyRequestedTerminal(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell process-group interrupt test")
	}

	t.Run("Should stop only the requested terminal", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		root := t.TempDir()
		store := toolruntime.NewMemoryStore()
		registry := toolruntime.NewRegistry(store)
		host, err := newLocalToolHost(
			ctx,
			root,
			compozyconfig.PermissionModeApproveAll,
			testDiscardLogger(),
			withACPTestTerminalCore(t, registry),
		)
		if err != nil {
			t.Fatalf("newLocalToolHost() error = %v", err)
		}
		t.Cleanup(host.Close)

		first, err := createACPTestTerminal(ctx, host, acpsdk.CreateTerminalRequest{
			SessionId: "sess-terminal",
			Command:   "/bin/sh",
			Args:      []string{"-c", "sleep 5"},
		})
		if err != nil {
			t.Fatalf("CreateTerminal(first) error = %v", err)
		}
		second, err := createACPTestTerminal(ctx, host, acpsdk.CreateTerminalRequest{
			SessionId: "sess-terminal",
			Command:   "/bin/sh",
			Args:      []string{"-c", "sleep 5"},
		})
		if err != nil {
			t.Fatalf("CreateTerminal(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := host.releaseTerminalWithContext(testutil.Context(t), string(first.TerminalId)); err != nil {
				t.Fatalf("ReleaseTerminal(first) error = %v", err)
			}
		})

		report, err := registry.Interrupt(ctx, toolruntime.InterruptScope{TerminalID: string(second.TerminalId)})
		if err != nil {
			t.Fatalf("Interrupt(second) error = %v", err)
		}
		if report.Matched != 1 || report.Signaled != 1 {
			t.Fatalf("Interrupt(second) = %#v, want one signaled terminal", report)
		}
		waitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		exitCode, err := host.WaitForTerminalExit(waitCtx, string(second.TerminalId))
		if err != nil && !strings.Contains(err.Error(), "signal") {
			t.Fatalf("WaitForTerminalExit(second) error = %v, want signal detail", err)
		}
		if err == nil && exitCode == 0 {
			t.Fatalf("WaitForTerminalExit(second) exitCode = %d, want interrupted terminal to stop non-zero", exitCode)
		}

		stillRunningCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		if _, err := host.WaitForTerminalExit(
			stillRunningCtx,
			string(first.TerminalId),
		); !errors.Is(
			err,
			context.DeadlineExceeded,
		) {
			t.Fatalf("WaitForTerminalExit(first) error = %v, want context deadline", err)
		}
	})
}

func TestDriverUsesInjectedLauncherAndToolHostOptions(t *testing.T) {
	t.Parallel()

	launcher := &recordingLauncher{delegate: newLocalLauncher(testDiscardLogger(), time.Second, 0)}
	toolHost, _ := newTestLocalToolHost(t, compozyconfig.PermissionModeApproveAll)
	driver := New(WithLauncher(launcher), WithToolHost(toolHost))

	if driver.launcher != launcher {
		t.Fatal("WithLauncher() did not apply")
	}
	if driver.toolHost != toolHost {
		t.Fatal("WithToolHost() did not apply")
	}
}

func TestDriverStartUsesInjectedLauncher(t *testing.T) {
	t.Parallel()

	type processContextKey struct{}
	parentCtx, cancelParent := context.WithCancel(
		context.WithValue(testutil.Context(t), processContextKey{}, "process-value"),
	)
	t.Cleanup(cancelParent)
	handle := newFakeHandle(t.TempDir())
	launcher := &recordingLauncher{handle: handle}
	driver := New(WithLogger(testDiscardLogger()), WithLauncher(launcher))
	proc, err := driver.launchAgentProcess(parentCtx, StartOpts{
		AgentName:   "helper",
		Command:     "sh -c 'cat'",
		Cwd:         t.TempDir(),
		Permissions: compozyconfig.PermissionModeApproveAll,
	})
	if err != nil {
		t.Fatalf("launchAgentProcess() error = %v", err)
	}
	if got := proc.processCtx.Value(processContextKey{}); got != "process-value" {
		t.Fatalf("process context value = %v, want process-value", got)
	}
	cancelParent()
	if err := proc.processCtx.Err(); err != nil {
		t.Fatalf("process context after parent cancellation = %v, want detached lifetime", err)
	}
	if err := handle.finish(); err != nil {
		t.Fatalf("finish fake handle: %v", err)
	}
	select {
	case <-proc.Done():
	case <-time.After(time.Second):
		t.Fatal("process Done() did not close for fake handle")
	}

	spec, ok := launcher.lastSpec()
	if !ok {
		t.Fatal("launchAgentProcess() did not call injected launcher")
	}
	if spec.Command != "sh -c 'cat'" {
		t.Fatalf("launcher command = %q, want %q", spec.Command, "sh -c 'cat'")
	}
}

func TestDriverStartUsesInjectedProviderPreStarter(t *testing.T) {
	t.Parallel()
	t.Run("Should use the injected provider pre-starter before launch", testDriverStartUsesInjectedProviderPreStarter)
	t.Run("Should transport the terminal launch result into provider pre-start", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name         string
			prepareErr   error
			wantCode     string
			wantErrorIs  error
			secretMarker string
		}{
			{
				name:       "normalized not found",
				prepareErr: fmt.Errorf("first launch lookup: %w", exec.ErrNotFound),
				wantCode:   diagcontract.CodeProviderCLIMissing,
			},
			{
				name:         "operational sentinel",
				prepareErr:   fmt.Errorf("launch metadata token=launch-resolution-secret: %w", os.ErrNotExist),
				wantCode:     diagcontract.CodeProviderClassificationUnknown,
				wantErrorIs:  os.ErrNotExist,
				secretMarker: "launch-resolution-secret",
			},
			{
				name:        "canceled resolver",
				prepareErr:  context.Canceled,
				wantCode:    diagcontract.CodeProviderClassificationUnknown,
				wantErrorIs: context.Canceled,
			},
			{
				name:        "deadline resolver",
				prepareErr:  context.DeadlineExceeded,
				wantCode:    diagcontract.CodeProviderClassificationUnknown,
				wantErrorIs: context.DeadlineExceeded,
			},
		}
		for _, tt := range tests {
			t.Run("Should preserve "+tt.name, func(t *testing.T) {
				t.Parallel()

				launcher := &terminalPreparingLauncher{prepareErr: tt.prepareErr}
				var fallbackCalls atomic.Int32
				probe := &providers.ProbeEnv{
					ProviderName: "provider-a",
					ResolveCommand: func(context.Context, string, []string, string) (string, error) {
						fallbackCalls.Add(1)
						return "/later/bin/provider-launch", nil
					},
				}
				driver := New(
					WithProviderPreStarter(providers.NewPreStarter()),
					WithLauncher(launcher),
				)
				_, err := driver.Start(testutil.Context(t), StartOpts{
					AgentName:       "helper",
					Command:         "provider-launch acp",
					Cwd:             t.TempDir(),
					Env:             []string{"PATH=/final/bin"},
					Permissions:     compozyconfig.PermissionModeApproveAll,
					ProviderName:    "provider-a",
					ProviderConfig:  &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNativeCLI},
					ProviderAuthEnv: probe,
				})
				if err == nil {
					t.Fatal("Start() error = nil, want terminal launch failure")
				}
				structured, structuredMatched := errors.AsType[*diagnosticspkg.StructuredError](err)
				if !structuredMatched || structured == nil {
					t.Fatalf("Start() error = %v, want structured provider diagnostic", err)
				}
				if got := structured.Item.Code; got != tt.wantCode {
					t.Fatalf("Start() diagnostic code = %q, want %q", got, tt.wantCode)
				}
				if tt.wantErrorIs != nil && !errors.Is(err, tt.wantErrorIs) {
					t.Fatalf("Start() error = %v, want wrapped %v", err, tt.wantErrorIs)
				}
				if tt.secretMarker != "" && strings.Contains(err.Error(), tt.secretMarker) {
					t.Fatalf("Start() error = %v, leaked terminal cause", err)
				}
				if got := fallbackCalls.Load(); got != 0 {
					t.Fatalf("fallback resolver calls = %d, want 0", got)
				}
				if launcher.prepareCalls != 1 {
					t.Fatalf("PrepareLaunch calls = %d, want 1", launcher.prepareCalls)
				}
				if launcher.launchCalls != 0 {
					t.Fatalf("Launch calls = %d, want 0", launcher.launchCalls)
				}
			})
		}
	})
	t.Run("Should preserve an injected pre-start cause", func(t *testing.T) {
		t.Parallel()

		causes := []error{context.Canceled, context.DeadlineExceeded, errors.New("provider probe sentinel")}
		for _, cause := range causes {
			t.Run(cause.Error(), func(t *testing.T) {
				t.Parallel()

				item := providers.DiagnosticItem("provider-a", providers.Classification{
					State:   providers.ProviderAuthStateUnknown,
					Message: "Provider auth status is unknown.",
				})
				preStarter := &recordingProviderPreStarter{report: providers.PreStartReport{
					Item:  &item,
					Cause: cause,
				}}
				driver := New(WithProviderPreStarter(preStarter), WithLauncher(&recordingLauncher{}))
				_, err := driver.Start(testutil.Context(t), StartOpts{
					AgentName:       "helper",
					Command:         "helper",
					Cwd:             t.TempDir(),
					Permissions:     compozyconfig.PermissionModeApproveAll,
					ProviderName:    "provider-a",
					ProviderConfig:  &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNativeCLI},
					ProviderAuthEnv: &providers.ProbeEnv{ProviderName: "provider-a"},
				})
				if !errors.Is(err, cause) {
					t.Fatalf("Start() error = %v, want wrapped %v", err, cause)
				}
			})
		}
	})
	t.Run("Should preserve a concrete auth status resolver cause", func(t *testing.T) {
		t.Parallel()

		resolverSentinel := errors.New("provider status resolver sentinel")
		resolveCalls := 0
		preStarter := &recordingProviderPreStarter{delegate: providers.NewPreStarter()}
		launcher := &recordingLauncher{err: errors.New("provider launcher must not run")}
		driver := New(WithProviderPreStarter(preStarter), WithLauncher(launcher))
		provider := compozyconfig.ProviderConfig{
			Command:       "/final/bin/provider-launch acp",
			AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
			AuthStatusCmd: "provider-status auth status",
		}
		cwd := t.TempDir()
		probeEnv := providers.ProbeEnv{
			ProviderName: "provider-a",
			ResolveCommand: func(
				_ context.Context,
				command string,
				_ []string,
				_ string,
			) (string, error) {
				resolveCalls++
				if command != "provider-status" {
					t.Fatalf("LookPath(%q), want provider-status", command)
				}
				if resolveCalls == 1 {
					return "", fmt.Errorf("resolver failed token=acp-resolution-secret: %w", resolverSentinel)
				}
				return "/later/bin/provider-status", nil
			},
			RunCommand: func(
				_ context.Context,
				spec providers.ProviderAuthCommandSpec,
			) (providers.ProviderAuthCommandResult, error) {
				t.Fatalf("RunCommand(%q) called after resolver failure", spec.Command)
				return providers.ProviderAuthCommandResult{}, nil
			},
		}
		probeEnv = probeEnv.WithLaunchExecutableResolution(subprocess.NewExecutableResolution(
			provider.Command,
			nil,
			mustCanonicalDir(t, cwd),
			"/final/bin/provider-launch",
			nil,
		))
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "helper",
			Command:         provider.Command,
			Cwd:             cwd,
			Permissions:     compozyconfig.PermissionModeApproveAll,
			ProviderName:    "provider-a",
			ProviderConfig:  &provider,
			ProviderAuthEnv: &probeEnv,
		})
		if !errors.Is(err, resolverSentinel) {
			t.Fatalf("Start() error = %v, want wrapped resolver sentinel", err)
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("status resolver calls = %d, want %d", got, want)
		}
		if strings.Contains(err.Error(), "acp-resolution-secret") {
			t.Fatalf("Start() error = %v, leaked resolver secret", err)
		}
		if !strings.Contains(err.Error(), "[REDACTED]") {
			t.Fatalf("Start() error = %v, want redaction marker", err)
		}
		if _, called := launcher.lastSpec(); called {
			t.Fatal("provider launcher was called after resolver failure")
		}
	})
}

func testDriverStartUsesInjectedProviderPreStarter(t *testing.T) {
	t.Helper()

	item := providers.DiagnosticItem("provider-a", providers.Classification{
		State:   providers.ProviderAuthStateMissingCLI,
		Code:    diagcontract.CodeProviderCLIMissing,
		Message: "Provider CLI is not installed or not available on PATH.",
		Kind:    providers.ProviderFailureCLIMissing,
		Action:  providers.ProviderFailureActionInstallCLI,
	})
	preStarter := &recordingProviderPreStarter{report: providers.PreStartReport{Item: &item}}
	launcher := &recordingLauncher{err: errors.New("provider launcher must not run")}
	driver := New(WithProviderPreStarter(preStarter), WithLauncher(launcher))
	probeEnv := &providers.ProbeEnv{ProviderName: "provider-a"}
	cwd := t.TempDir()
	_, err := driver.Start(testutil.Context(t), StartOpts{
		AgentName:       "helper",
		Command:         "helper",
		Cwd:             cwd,
		Permissions:     compozyconfig.PermissionModeApproveAll,
		ProviderName:    "provider-a",
		ProviderConfig:  &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNativeCLI},
		ProviderAuthEnv: probeEnv,
	})
	if err == nil {
		t.Fatal("Start() error = nil, want injected pre-start diagnostic failure")
	}
	if preStarter.calls != 1 {
		t.Fatalf("PreStarter calls = %d, want 1", preStarter.calls)
	}
	if preStarter.env == nil {
		t.Fatal("PreStarter ProbeEnv = nil, want finalized injected probe")
	}
	if got := preStarter.env.ProviderName; got != probeEnv.ProviderName {
		t.Fatalf("PreStarter ProviderName = %q, want %q", got, probeEnv.ProviderName)
	}
	canonicalCwd := mustCanonicalDir(t, cwd)
	if got := preStarter.env.CommandDir; got != canonicalCwd {
		t.Fatalf("PreStarter CommandDir = %q, want %q", got, canonicalCwd)
	}
	if _, called := launcher.lastSpec(); called {
		t.Fatal("provider launcher was called after injected pre-start failure")
	}
}

func TestDriverStartRejectsProviderWithoutInjectedPreStarter(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should reject provider launch without an injected pre-starter",
		testDriverStartRejectsProviderWithoutInjectedPreStarter,
	)
}

func testDriverStartRejectsProviderWithoutInjectedPreStarter(t *testing.T) {
	t.Helper()

	launcher := &recordingLauncher{err: errors.New("provider launcher must not run")}
	driver := New(WithLauncher(launcher))
	_, err := driver.Start(testutil.Context(t), StartOpts{
		AgentName:    "helper",
		Command:      "helper",
		Cwd:          t.TempDir(),
		Permissions:  compozyconfig.PermissionModeApproveAll,
		ProviderName: "provider-a",
	})
	if err == nil || !strings.Contains(err.Error(), "provider pre-starter is required") {
		t.Fatalf("Start() error = %v, want missing injected pre-starter", err)
	}
	if _, called := launcher.lastSpec(); called {
		t.Fatal("provider launcher was called without an injected pre-starter")
	}
}

func TestDriverLaunchAgentProcessWrapsLauncherErrors(t *testing.T) {
	t.Parallel()

	launchErr := errors.New("launch failed")
	driver := New(WithLogger(testDiscardLogger()), WithLauncher(&recordingLauncher{err: launchErr}))
	_, err := driver.launchAgentProcess(testutil.Context(t), StartOpts{
		AgentName:   "helper",
		Command:     "sh -c 'cat'",
		Cwd:         t.TempDir(),
		Permissions: compozyconfig.PermissionModeApproveAll,
	})
	if err == nil {
		t.Fatal("launchAgentProcess() error = nil, want non-nil")
	}
	if !errors.Is(err, launchErr) {
		t.Fatalf("launchAgentProcess() error = %v, want wrapped launch error", err)
	}
	if !strings.Contains(err.Error(), `helper`) ||
		!strings.Contains(err.Error(), compozyconfig.CommandFingerprint(`sh -c 'cat'`)) {
		t.Fatalf("launchAgentProcess() error = %v, want agent and command fingerprint context", err)
	}
	if strings.Contains(err.Error(), `sh -c 'cat'`) {
		t.Fatalf("launchAgentProcess() error = %v, want no raw command", err)
	}
}

func TestDriverStartFailedResolutionHidesRouteCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should describe MCP wire shape without exposing launch secrets", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		driver := New(WithLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
		servers := toSDKMCPServers(
			[]compozyconfig.MCPServer{
				{
					Name:    "hosted",
					Command: "/private-seat/compozy",
					Args:    []string{"--bind-nonce", "private-nonce"},
					Env:     map[string]string{"TOKEN": "private-token"},
				},
				{Name: "configured", Command: "TOKEN=private-command-token helper"},
			},
		)
		driver.logMCPServerShape("session/new", servers)
		for _, secret := range []string{"private-seat", "private-nonce", "private-token", "private-command-token"} {
			if strings.Contains(logs.String(), secret) {
				t.Fatalf("MCP diagnostic exposes %q", secret)
			}
		}
		for _, server := range servers {
			stdio := server.Stdio
			fingerprint := "command_fingerprint=" + compozyconfig.CommandFingerprint(stdio.Command)
			var record string
			for line := range strings.SplitSeq(logs.String(), "\n") {
				if strings.Contains(line, fingerprint) {
					record = line
					break
				}
			}
			for _, field := range []string{
				fingerprint, "method=session/new", "transport=stdio", "type_field_present=false",
				fmt.Sprintf("arg_count=%d", len(stdio.Args)), fmt.Sprintf("env_count=%d", len(stdio.Env)),
			} {
				if !slices.Contains(strings.Fields(record), field) {
					t.Fatalf("MCP diagnostic record for %s is missing %q", fingerprint, field)
				}
			}
		}
	})

	t.Run("Should keep a route's private assignment and arguments out of errors and logs", func(t *testing.T) {
		t.Parallel()

		const command = "ACCOUNT=private-seat /missing-compozy-route-executable --account private-seat"
		var logs bytes.Buffer
		driver := New(WithLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:   "route-helper",
			Command:     command,
			Cwd:         t.TempDir(),
			Env:         []string{"PATH=" + os.Getenv("PATH")},
			Permissions: compozyconfig.PermissionModeApproveAll,
		})
		if err == nil {
			t.Fatal("Start(missing route executable) error = nil, want resolution failure")
		}
		for _, leak := range []string{"private-seat", "ACCOUNT=", "--account", command} {
			if strings.Contains(err.Error(), leak) {
				t.Fatalf("Start() error = %v, want no %q", err, leak)
			}
			if strings.Contains(logs.String(), leak) {
				t.Fatalf("driver logs contain %q:\n%s", leak, logs.String())
			}
		}
		if !strings.Contains(err.Error(), compozyconfig.CommandFingerprint(command)) {
			t.Fatalf("Start() error = %v, want the command fingerprint", err)
		}
		if !strings.Contains(err.Error(), "missing-compozy-route-executable") {
			t.Fatalf("Start() error = %v, want the safe executable identity", err)
		}
	})
}

type recordingLauncher struct {
	launched Handle
	delegate Launcher
	handle   Handle
	err      error

	mu     sync.Mutex
	called bool
	spec   LaunchSpec
}

type terminalPreparingLauncher struct {
	prepareErr   error
	prepareCalls int
	launchCalls  int
}

func (l *terminalPreparingLauncher) PrepareLaunch(
	_ context.Context,
	spec LaunchSpec,
) (LaunchSpec, error) {
	l.prepareCalls++
	return spec, l.prepareErr
}

func (l *terminalPreparingLauncher) Launch(
	context.Context,
	LaunchSpec,
) (Handle, error) {
	l.launchCalls++
	return nil, errors.New("terminalPreparingLauncher: Launch must not run after prepare failure")
}

type recordingProviderPreStarter struct {
	calls    int
	provider compozyconfig.ProviderConfig
	env      *providers.ProbeEnv
	report   providers.PreStartReport
	delegate ProviderPreStarter
}

func (s *recordingProviderPreStarter) PreStart(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env *providers.ProbeEnv,
) providers.PreStartReport {
	s.calls++
	s.provider = provider
	s.env = env
	if s.delegate != nil {
		return s.delegate.PreStart(ctx, provider, env)
	}
	return s.report
}

func (l *recordingLauncher) Launch(
	ctx context.Context,
	spec LaunchSpec,
) (Handle, error) {
	l.mu.Lock()
	l.called = true
	l.spec = spec
	l.mu.Unlock()
	if l.handle != nil {
		return l.handle, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	handle, err := l.delegate.Launch(ctx, spec)
	l.mu.Lock()
	l.launched = handle
	l.mu.Unlock()
	return handle, err
}

func (l *recordingLauncher) lastSpec() (LaunchSpec, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.spec, l.called
}

type fakeHandle struct {
	cwd          string
	stdoutReader *io.PipeReader
	stdoutWriter *io.PipeWriter
	done         chan struct{}
	finishOnce   sync.Once
}

type noopWriteCloser struct{}

func newFakeHandle(cwd string) *fakeHandle {
	stdoutReader, stdoutWriter := io.Pipe()
	return &fakeHandle{
		cwd:          cwd,
		stdoutReader: stdoutReader,
		stdoutWriter: stdoutWriter,
		done:         make(chan struct{}),
	}
}

func (h *fakeHandle) PID() int {
	return 123
}

func (h *fakeHandle) Cwd() string {
	return h.cwd
}

func (h *fakeHandle) Stdin() io.WriteCloser {
	return noopWriteCloser{}
}

func (h *fakeHandle) Stdout() io.ReadCloser {
	return h.stdoutReader
}

func (h *fakeHandle) Stderr() string {
	return ""
}

func (h *fakeHandle) Done() <-chan struct{} {
	return h.done
}

func (h *fakeHandle) Wait() error {
	<-h.done
	return nil
}

func (h *fakeHandle) Stop(context.Context) error {
	return h.finish()
}

func (h *fakeHandle) finish() error {
	var closeErr error
	h.finishOnce.Do(func() {
		closeErr = h.stdoutWriter.Close()
		close(h.done)
	})
	return closeErr
}

func (noopWriteCloser) Write(p []byte) (int, error) {
	return len(p), nil
}

func (noopWriteCloser) Close() error {
	return nil
}

func newTestLocalToolHost(
	t *testing.T,
	mode compozyconfig.PermissionMode,
) (*localToolHost, string) {
	t.Helper()

	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	host, err := newLocalToolHost(ctx, root, mode, testDiscardLogger(), withACPTestTerminalCore(t, nil))
	if err != nil {
		t.Fatalf("newLocalToolHost() error = %v", err)
	}
	t.Cleanup(host.Close)
	return host, root
}

func testDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Invariant: package preparation precedes ACP deadlines and concurrent installs never overlap.
// Owner: local launcher; canonical suite: launcher_tool_host_test.go.
func TestLocalLauncherNPXPreparation(t *testing.T) {
	// The probe deadline test must own the global install slot at startup.
	t.Run("Should prepare concurrent starts before the bounded handshake", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("shell fixture; Windows subprocess parity is cross-built")
		}
		root := t.TempDir()
		runner := filepath.Join(root, "npx")
		script := "#!/bin/sh\ncase \"$*\" in\n*'--call exit 0'*)\n" +
			"mkdir guard || exit 42\nsleep 0.75\nrmdir guard\ntouch ready\nexit 0;;\nesac\n" +
			"test -f ready || exit 43\nexec " + helperCommand(t) + "\n"
		if err := os.WriteFile(runner, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		driver := New(WithControlTimeout(500*time.Millisecond), WithStopTimeout(3*time.Second))
		var wg sync.WaitGroup
		for _, args := range [][]string{
			{"-y", "custom-adapter@latest", "--acp"},
			{"-y", "--package=custom-adapter@latest", "custom-adapter", "--acp"},
			{"-y", "-p", "custom-adapter@latest", "-c", "custom-adapter --acp"},
		} {
			wg.Go(func() {
				proc, err := driver.Start(t.Context(), StartOpts{
					AgentName: "cold-adapter", Command: shellquote.Join(append([]string{runner}, args...)...),
					Cwd: root, Env: helperEnv("initialize_contract", ""), Inspection: true,
				})
				if err != nil {
					t.Errorf("Start() = %v", err)
					return
				}
				if err := driver.Stop(t.Context(), proc); err != nil {
					t.Errorf("Stop() = %v", err)
				}
			})
		}
		wg.Wait()
	})
	for _, args := range [][]string{
		{"-y", "@agentclientprotocol/claude-agent-acp@latest"},
		{"-y", "@agentclientprotocol/codex-acp@2.13.0"},
		{"-y", "-p", "@agentclientprotocol/claude-agent-acp@latest", "-c", "claude-agent-acp"},
		{"-y", "--package=@agentclientprotocol/codex-acp@2.13.0", "codex-acp"},
		{"-y", "--package", "other", "-p=@agentclientprotocol/codex-acp", "codex-acp"},
	} {
		t.Run(
			"Should finish a bridge install after its probe expires for "+strings.Join(args, " "),
			func(t *testing.T) {
				root := t.TempDir()
				runner := filepath.Join(root, "npx")
				script := `#!/bin/sh
case "$*" in
*'--call exit 0'*)
  if mkdir install; then
    while [ ! -f resume ]; do sleep 0.02; done
    touch ready
  else
    test -f ready || exit 42
  fi;;
*) touch launched;;
esac
`
				if runtime.GOOS == "windows" {
					runner += ".CMD"
					script = strings.ReplaceAll(`@echo off
if "%~3"=="--call" goto prepare
if "%~4"=="--call" goto prepare
if "%~5"=="--call" goto prepare
if "%~6"=="--call" goto prepare
if "%~7"=="--call" goto prepare
type nul > launched
exit /b 0
:prepare
if exist ready exit /b 0
mkdir install || exit /b 42
node -e "const fs=require('node:fs'); (function wait(){ if (!fs.existsSync('resume')) setTimeout(wait,20) })()" || exit /b 43
type nul > ready
`, "\n", "\r\n")
				}
				if err := os.WriteFile(runner, []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
				launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
				spec := LaunchSpec{
					ResolvedExecutable: runner, Args: args,
					Cwd: root, Env: os.Environ(),
				}
				ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, time.Second))
				defer cancel()
				_, err := launcher.Launch(ctx, spec)
				if err := os.WriteFile(filepath.Join(root, "resume"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("Launch() = %v, want original probe deadline", err)
				}
				if _, err := os.Stat(filepath.Join(root, "install")); err != nil {
					t.Fatalf("installer did not start: %v", err)
				}
				if err := launcher.prepareNPX(t.Context(), spec); err != nil {
					t.Fatalf("retry overlapped the first install or found a partial install: %v", err)
				}
				if _, err := os.Stat(filepath.Join(root, "launched")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expired probe launched the adapter: %v", err)
				}
			},
		)
	}
	t.Run("Should stop and join a detached installer at shutdown", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		runner := filepath.Join(root, "npx")
		script := "#!/bin/sh\necho $$ > installer.pid\nwhile true; do sleep 1; done\n"
		if runtime.GOOS == "windows" {
			runner += ".CMD"
			script = `@echo off
node -e "require('node:fs').writeFileSync('installer.pid',String(process.pid)); setInterval(()=>{},1000)"
`
			script = strings.ReplaceAll(script, "\n", "\r\n")
		}
		if err := os.WriteFile(runner, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		launcher := newLocalLauncher(testDiscardLogger(), 250*time.Millisecond, 0)
		launcher.installations = newNPXInstallations()
		stop := func() {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), testutil.Scaled(t, 8*time.Second))
			defer cancel()
			if err := launcher.installations.shutdown(ctx); err != nil {
				t.Errorf("installer shutdown: %v", err)
			}
		}
		t.Cleanup(stop)
		spec := LaunchSpec{
			ResolvedExecutable: runner, Args: []string{"-y", "@agentclientprotocol/codex-acp@latest"},
			Cwd: root, Env: os.Environ(),
		}
		ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, time.Second))
		defer cancel()
		if _, err := launcher.Launch(ctx, spec); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("probe returned %v, want its original deadline", err)
		}
		data, err := os.ReadFile(filepath.Join(root, "installer.pid"))
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil || !procutil.Alive(pid) {
			t.Fatalf("installer %d did not survive the probe deadline: %v", pid, err)
		}
		stop()
		if procutil.Alive(pid) {
			t.Fatalf("installer %d survived shutdown", pid)
		}
		if err := launcher.prepareNPX(t.Context(), spec); !errors.Is(err, context.Canceled) {
			t.Fatalf("installer admission after shutdown returned %v", err)
		}
	})
	t.Run("Should stop interrupted preparation and allow retry", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("shell fixture; Windows subprocess parity is cross-built")
		}
		root := t.TempDir()
		runner := filepath.Join(root, "npx")
		if err := os.WriteFile(runner, []byte("#!/bin/sh\nread line\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
		spec := LaunchSpec{ResolvedExecutable: runner, Args: []string{"-y", "custom"}, Cwd: root, Env: os.Environ()}
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		err := launcher.prepareNPX(ctx, spec)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("prepareNPX() = %v, want deadline", err)
		}
		if item, ok := diagnosticspkg.ItemFromError(err); ok {
			t.Fatalf("caller cancellation was reclassified: %#v", item)
		}
		if err := os.WriteFile(runner, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := launcher.prepareNPX(t.Context(), spec); err != nil {
			t.Fatalf("retry = %v", err)
		}
	})
}

func TestLocalLauncherNPXResolution(t *testing.T) {
	t.Parallel()

	t.Run("Should diagnose an unresolvable npm package as a configuration error", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Unix executable fixture")
		}
		root := t.TempDir()
		runner := filepath.Join(root, "npx")
		if err := os.WriteFile(
			runner,
			[]byte("#!/bin/sh\necho 'npm error code ETARGET' >&2\nexit 1\n"),
			0o700,
		); err != nil {
			t.Fatal(err)
		}
		launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
		err := launcher.prepareNPX(t.Context(), LaunchSpec{ResolvedExecutable: runner,
			Args: []string{"-y", "missing@invalid"}, Cwd: root, Env: os.Environ()})
		got := ClassifyProbeError("custom", err)
		if got.State != providers.ProviderAuthStateUnknown || got.Action != providers.ProviderFailureActionInspect ||
			!strings.Contains(got.Message, "Correct the provider command") {
			t.Fatalf("resolution classification = %#v, error %v", got, err)
		}
		failure, ok := FailureFromError(err, store.FailureStartup)
		if !ok || failure.ReasonCode != store.FailureReasonNPXResolve {
			t.Fatalf("failure = %#v", failure)
		}
	})
}

func TestLocalLauncherEnvironmentInheritance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell to report child environment")
	}
	t.Setenv("ACP_OPERATOR_TOKEN", "operator-credential")
	t.Setenv("COMPOZY_INTERNAL_TEST_HANDOFF", "internal")
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{name: "Should inherit only when unspecified", want: "operator-credential"},
		{name: "Should preserve explicitly empty environment", env: []string{}},
		{name: "Should preserve environment emptied when executable discovery fails", env: daemonMatchedEnv([]string{"COMPOZY_INTERNAL_TEST_HANDOFF=explicit"}, func() (string, error) { return "", errors.New("executable unavailable") })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := normalizeStartOpts(
				StartOpts{
					AgentName: "env-test",
					Command:   "/bin/sh -c 'printf %s:%s \"$ACP_OPERATOR_TOKEN\" \"$COMPOZY_INTERNAL_TEST_HANDOFF\"'",
					Cwd:       t.TempDir(),
					Env:       tc.env,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			spec := cloneLaunchSpec(launchSpecFromStartOpts(opts))
			opts = applyLaunchSpecToStartOpts(opts, spec)
			spec = launchSpecFromStartOpts(opts)
			if (spec.Env == nil) != (tc.env == nil) {
				t.Fatal("launch preparation changed environment presence")
			}
			launcher := newLocalLauncher(testDiscardLogger(), time.Second, 0)
			handle, err := launcher.Launch(t.Context(), spec)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := handle.Stop(t.Context()); err != nil {
					t.Errorf("stop child: %v", err)
				}
			})
			output, err := io.ReadAll(handle.Stdout())
			if err != nil {
				t.Fatal(err)
			}
			if err := handle.Wait(); err != nil {
				t.Fatal(err)
			}
			if string(output) != tc.want+":" {
				t.Fatalf("child environment = %q, want %q", output, tc.want+":")
			}
		})
	}
}

// The launcher uses the current executable as the adapter helper, as cli.Main does.
func TestMain(m *testing.M) {
	if os.Getenv(testHelperEnvKey) == "1" {
		if err := acpadapter.ExecAfterSetup(os.Args[1:]); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

// Owner: local launcher. A built-in adapter starts from the store of CompozyOS,
// and npx stays the way for everything that the store cannot start.
func TestLocalLauncherManagedAdapter(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture; Windows subprocess parity is cross-built")
	}
	const id, next = "pi-acp", "1.0.0"
	adapters, err := acpadapter.Adapters()
	if err != nil {
		t.Fatalf("Adapters() error = %v", err)
	}
	baseline := adapters[slices.IndexFunc(adapters, func(a acpadapter.Adapter) bool { return a.ID == id })].Baseline

	type fixture struct {
		root      string
		manager   *acpadapter.Manager
		launcher  *localLauncher
		start     func(*testing.T) *AgentProcess
		startWith func(*testing.T, string) *AgentProcess
		calls     func(*testing.T) []string
	}
	newFixture := func(t *testing.T, files ...string) fixture {
		t.Helper()
		root := mustCanonicalDir(t, t.TempDir())
		scripts := map[string]string{
			"npm": `echo "npm $1" >> ROOT/calls
if [ "$1" = view ]; then
  case "$2" in
  pi-acp) echo '{"versions":["NEXT"],"time":{"NEXT":"2026-01-01T00:00:00Z"},"dist-tags":{"latest":"NEXT"}}';;
  *) echo '"NEXT"';;
  esac
  exit 0
fi
test ! -f ROOT/offline || exit 1
while test -f ROOT/hang; do sleep 0.1; done
version=BASELINE
if [ "$1" = install ]; then
  version=NEXT
  echo '{"packages":{"node_modules/pi-acp":{"version":"NEXT","integrity":"sha512-test"}}}' > package-lock.json
fi
mkdir -p node_modules/pi-acp
echo '{"name":"pi-acp","version":"'$version'","bin":{"pi-acp":"index.js"}}' > node_modules/pi-acp/package.json
: > node_modules/pi-acp/index.js
`,
			"setup": `test "$1" = --compozy-acp || exit 9
case "$PATH" in *ROOT/node_modules/.bin*) exit 10;; esac
shift
test "${NODE_OPTIONS-}" = "--no-warnings" || exit 13
export PATH="ROOT/account-bin:$PATH"
echo "setup:$ACP_TEST_ACCOUNT" >> ROOT/calls
export CODEX_HOME="ROOT/account"
exec "$@"
`,
			"node": `if [ "$1" = --version ]; then echo v24.0.0; exit 0; fi
if [ "$ACP_TEST_ACCOUNT" = demo ]; then
  test "$CODEX_HOME" = "ROOT/account" || exit 11
  case "$PATH" in ROOT/node_modules/.bin:*ROOT/account-bin:*) ;; *) exit 14;; esac
  test "$NODE_OPTIONS" = "--trace-warnings" || exit 15
  test "$npm_config_proxy" = "http://proxy.test" || exit 16
fi
echo "node $1" >> ROOT/calls
case "$1" in */NEXT/*) test ! -f ROOT/broken || exit 1;; esac
exec HELPER
`,
			"npx": `if [ "$ACP_TEST_ACCOUNT" = demo ]; then test "$CODEX_HOME" = "ROOT/account" || exit 12; fi
echo npx >> ROOT/calls
case "$*" in *'--call exit 0'*) exit 0;; esac
exec HELPER
`,
		}
		bin := filepath.Join(root, "bin")
		if err := os.Mkdir(bin, 0o700); err != nil {
			t.Fatal(err)
		}
		values := strings.NewReplacer("ROOT", root, "NEXT", next, "BASELINE", baseline, "HELPER", helperCommand(t))
		for name, script := range scripts {
			if err := os.WriteFile(
				filepath.Join(bin, name),
				[]byte("#!/bin/sh\n"+values.Replace(script)),
				0o700,
			); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range files {
			if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		env := setEnvValue(
			helperEnv("initialize_contract", ""),
			"PATH",
			bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		)
		env = slices.DeleteFunc(env, func(entry string) bool {
			key, _, _ := strings.Cut(entry, "=")
			return strings.HasPrefix(strings.ToUpper(key), "NPM_CONFIG_")
		})
		env = setEnvValue(env, "NODE_OPTIONS", "--no-warnings")
		manager, err := acpadapter.New(acpadapter.Options{
			Root: filepath.Join(root, "tools"), Handshake: VerifyAdapter, Logger: testDiscardLogger(),
			Environment: func() []string { return env },
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := manager.Shutdown(ctx); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		launcher := newLocalLauncher(testDiscardLogger(), 3*time.Second, 0)
		launcher.adapters = func() *acpadapter.Manager { return manager }
		driver := New(WithLogger(testDiscardLogger()))
		driver.launcher = launcher
		startWith := func(t *testing.T, command string) *AgentProcess {
			t.Helper()
			process, err := driver.Start(t.Context(), StartOpts{
				AgentName:  "managed-adapter",
				Command:    command,
				Cwd:        root,
				Env:        env,
				Inspection: true,
			})
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			t.Cleanup(func() { stopProcess(t, driver, process) })
			return process
		}
		return fixture{
			root: root, manager: manager, launcher: launcher, startWith: startWith,
			start: func(t *testing.T) *AgentProcess {
				t.Helper()
				return startWith(t, "npx -y pi-acp@latest")
			},
			calls: func(t *testing.T) []string {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(root, "calls"))
				if err != nil {
					t.Fatal(err)
				}
				return strings.Fields(strings.ReplaceAll(string(data), "npm ", "npm:"))
			},
		}
	}

	t.Run("Should install one time and start without npm or npx", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		entry := filepath.Join(f.root, "tools", id, baseline, "node_modules", id, "index.js")
		for range 2 {
			process := f.start(t)
			if !isNPX(process.Command) {
				t.Errorf("Command = %q, want the configured runner", process.Command)
			}
		}
		if got, want := f.calls(t), []string{"npm:ci", "node", entry, "node", entry}; !slices.Equal(got, want) {
			t.Fatalf("processes = %q, want %q", got, want)
		}
	})

	t.Run("Should retain the Codex bridge identity for a managed wrapper", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		spec, err := f.launcher.PrepareLaunch(t.Context(), LaunchSpec{
			Command: "ACP_TEST_ACCOUNT=demo setup --compozy-acp npx -y @agentclientprotocol/codex-acp@latest",
			Cwd:     f.root, Env: []string{"PATH=" + filepath.Join(f.root, "bin")},
		})
		if err != nil {
			t.Fatal(err)
		}
		strategy := providerexec.StrategyFor(compozyconfig.ProviderConfig{Command: spec.Command})
		if !spec.adapter.wrapped || strategy.Kind != providerexec.StrategyNativeCLIBridge ||
			strategy.NativeCLI.BridgeEnvKey != "CODEX_PATH" {
			t.Fatalf("wrapped = %v, strategy = %+v, want the Codex bridge", spec.adapter.wrapped, strategy)
		}
		process := &AgentProcess{}
		process.setHostedToolIdentity(StartOpts{
			Command: spec.Command,
			MCPServers: []compozyconfig.MCPServer{{
				Name: toolmeta.HostedServerName, Args: []string{toolmeta.HostedBindNonceFlag, "nonce"},
			}},
		})
		if got := process.hostedToolIdentitySnapshot(); got != (hostedToolIdentity{launched: true, codex: true}) {
			t.Fatalf("hosted tool identity = %+v, want only Codex", got)
		}
	})

	const wrapped = "ACP_TEST_ACCOUNT=demo setup --compozy-acp npx -y pi-acp@latest"
	t.Run("Should preserve account setup and lease the managed entry for a wrapper", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		config := []byte("node-options=--trace-warnings\nproxy=http://proxy.test\n")
		if err := os.WriteFile(filepath.Join(f.root, ".npmrc"), config, 0o600); err != nil {
			t.Fatal(err)
		}
		process := f.startWith(t, wrapped)
		entry := filepath.Join(f.root, "tools", id, baseline, "node_modules", id, "index.js")
		if lease := adapterLease(process); lease == nil || lease.Entry != entry {
			t.Fatalf("adapterLease() = %+v, want %s", lease, entry)
		}
		if got, want := f.calls(t), []string{"npm:ci", "setup:demo", "node", entry}; !slices.Equal(got, want) {
			t.Fatalf("processes = %q, want %q", got, want)
		}
	})

	t.Run("Should preserve the wrapper when the managed install fails", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "offline")
		process := f.startWith(t, wrapped)
		if lease := adapterLease(process); lease != nil {
			t.Fatalf("adapterLease() = %+v, want nil", lease)
		}
		if got, want := f.calls(t), []string{"npm:ci", "setup:demo", "npx"}; !slices.Equal(got, want) {
			t.Fatalf("processes = %q, want %q", got, want)
		}
	})

	t.Run("Should start with npx when the first install fails", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "offline")
		f.start(t)
		if got, want := f.calls(t), []string{"npm:ci", "npx", "npx"}; !slices.Equal(got, want) {
			t.Fatalf("processes = %q, want %q", got, want)
		}
	})

	t.Run("Should start with npx while an install does not end", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "hang")
		f.launcher.prepareBudget = testutil.Scaled(t, 5*time.Second)
		f.start(t)
		if got, want := f.calls(t), []string{"npm:ci", "npx", "npx"}; !slices.Equal(got, want) {
			t.Fatalf("processes = %q, want %q", got, want)
		}
		if err := os.Remove(filepath.Join(f.root, "hang")); err != nil {
			t.Fatal(err)
		}
		testutil.Eventually(t, "the background install", 30*time.Second, func() bool {
			status, _ := f.manager.Status(id)
			return status.Installed == baseline
		})
	})

	t.Run("Should replace and block a version that stops to initialize", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.start(t)
		if err := f.manager.Update(id); err != nil {
			t.Fatalf("Update() error = %v", err)
		}
		testutil.Eventually(t, "adapter update", 30*time.Second, func() bool {
			status, _ := f.manager.Status(id)
			return status.State != acpadapter.StateInstalling
		})
		if status, _ := f.manager.Status(id); status.Installed != next {
			t.Fatalf("Status() = %+v, want version %s", status, next)
		}
		if err := os.WriteFile(filepath.Join(f.root, "broken"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		process := f.start(t)
		if lease := adapterLease(process); lease == nil || lease.Version != baseline {
			t.Fatalf("lease = %+v, want version %s", lease, baseline)
		}
		status, _ := f.manager.Status(id)
		if status.Installed != baseline || status.State != acpadapter.StateBlocked {
			t.Fatalf("Status() = %+v, want %s and a blocked version", status, baseline)
		}
	})
}
