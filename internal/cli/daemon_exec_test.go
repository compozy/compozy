package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/account"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozylogger "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/procutil"
)

// not parallel: detached children inherit the test mode and isolated home through the environment.
func TestSpawnDetachedDaemonProcess(t *testing.T) {
	t.Run("Should pass the account token only to the daemon (UT-125)", func(t *testing.T) {
		t.Setenv("COMPOZY_TEST_DAEMON_MODE", "account-handoff")
		t.Setenv(account.TokenEnv, "sentinel")
		t.Setenv(procutil.InternalAccountTokenEnv, "")
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		child, err := spawnDetachedDaemonProcess(t.Context(), home, os.Executable)
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Wait(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should launch and reap a detached child", func(t *testing.T) {
		t.Setenv("COMPOZY_TEST_DAEMON_MODE", "success")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		process, err := spawnDetachedDaemonProcess(t.Context(), homePaths, os.Executable)
		if err != nil {
			t.Fatal(err)
		}
		if process.PID() <= 0 {
			t.Fatalf("pid = %d", process.PID())
		}
		if err := process.Wait(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should rotate structured logs while detached stdio remains open", func(t *testing.T) {
		t.Setenv("COMPOZY_TEST_DAEMON_MODE", "rotate")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_HOME", homePaths.HomeDir)
		process, err := spawnDetachedDaemonProcess(t.Context(), homePaths, os.Executable)
		if err != nil {
			t.Fatal(err)
		}
		if err := process.Wait(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(homePaths.LogFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "after-rotation") {
			t.Fatal("structured logging stopped after rotation")
		}
		backups, err := filepath.Glob(filepath.Join(filepath.Dir(homePaths.LogFile), "compozy-*.log"))
		if err != nil {
			t.Fatal(err)
		}
		if len(backups) == 0 {
			t.Fatal("structured log did not rotate")
		}
		stdio, err := os.ReadFile(homePaths.DaemonStdioLogFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(stdio), "raw-stderr") || strings.Contains(string(data), "raw-stderr") {
			t.Fatalf("raw stderr was not isolated: %s", stdio)
		}
	})
}

func TestSpawnDetachedDaemonProcessInjectsMirrorOverrideEnv(t *testing.T) {
	t.Run("Should disable stderr mirroring in detached child", func(t *testing.T) {
		t.Setenv("COMPOZY_TEST_DAEMON_MODE", "mirror")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		process, err := spawnDetachedDaemonProcess(t.Context(), homePaths, os.Executable)
		if err != nil {
			t.Fatal(err)
		}
		waitErr := process.Wait()
		if waitErr == nil || !strings.Contains(waitErr.Error(), "mirror=0") {
			t.Fatalf("child error = %v", waitErr)
		}
		data, err := os.ReadFile(homePaths.DaemonStdioLogFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "mirror=0") {
			t.Fatalf("stdio = %q", data)
		}
	})
}

func TestCaptureServiceOutput(t *testing.T) {
	t.Run("Should keep the crash trace of the launchd service", func(t *testing.T) {
		if runtime.GOOS != platformDarwin {
			t.Skip("only launchd discards the output of the service")
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_TEST_DAEMON_MODE", "service-output")
		t.Setenv("COMPOZY_HOME", homePaths.HomeDir)
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		// Like launchd, a command without output files writes to the null device.
		err = exec.CommandContext(t.Context(), executable, daemonDaemonKey, daemonStartKey).Run()
		if _, crashed := errors.AsType[*exec.ExitError](err); !crashed {
			t.Fatalf("child error = %v, want a crash", err)
		}
		data, err := os.ReadFile(homePaths.DaemonStdioLogFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "panic: service crash") {
			t.Fatalf("service output = %q, want the crash trace", data)
		}
	})
}

func runDetachedDaemonTestChild() int {
	switch os.Getenv("COMPOZY_TEST_DAEMON_MODE") {
	case "account-handoff":
		return testDaemonTokenHandoff()
	case "account-descendant":
		if _, exists := os.LookupEnv(account.TokenEnv); exists {
			return 3
		}
		if _, exists := os.LookupEnv(procutil.InternalAccountTokenEnv); exists {
			return 4
		}
		return 0
	case "success":
		return 0
	case "mirror":
		if _, err := fmt.Fprintf(
			os.Stderr,
			"mirror=%s\n",
			os.Getenv("COMPOZY_INTERNAL_LOG_MIRROR_STDERR"),
		); err != nil {
			return 2
		}
		return 1
	case "service-output":
		captureServiceOutput(context.Background(), commandDeps{
			resolveHome: func() (compozyconfig.HomePaths, error) {
				return compozyconfig.ResolveHomePathsFrom(os.Getenv("COMPOZY_HOME"))
			},
		})
		if compozylogger.MirrorToStderrEnabled(os.Getenv) {
			return 0
		}
		panic("service crash")
	case "rotate":
		paths, err := compozyconfig.ResolveHomePathsFrom(os.Getenv("COMPOZY_HOME"))
		if err != nil {
			return 2
		}
		log, closeFn, err := compozylogger.New(compozylogger.WithFile(paths.LogFile),
			compozylogger.WithFileRotation(compozylogger.FileRotationConfig{MaxSizeMB: 1, MaxBackups: 2}),
			compozylogger.WithMirrorToStderr(false))
		if err != nil {
			return 2
		}
		for range 20 {
			log.Info("rotation", "payload", strings.Repeat("x", 64*1024))
		}
		log.Info("after-rotation")
		if err := closeFn(); err != nil {
			return 2
		}
		if _, err := fmt.Fprintln(os.Stderr, "raw-stderr"); err != nil {
			return 2
		}
		return 0
	default:
		return 2
	}
}

func testDaemonTokenHandoff() int {
	if os.Getenv(procutil.InternalAccountTokenEnv) != "sentinel" || os.Getenv(account.TokenEnv) != "" {
		return 2
	}
	token, err := account.TakeLauncherToken(procutil.InternalAccountTokenEnv)
	if err != nil || token != "sentinel" {
		return 3
	}
	if _, exists := os.LookupEnv(account.TokenEnv); exists {
		return 4
	}
	if _, exists := os.LookupEnv(procutil.InternalAccountTokenEnv); exists {
		return 5
	}
	path, err := os.Executable()
	if err != nil {
		return 6
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, env := range [][]string{os.Environ(), procutil.FilteredDaemonEnv(nil), procutil.IsolatedDaemonEnv(nil)} {
		child := exec.CommandContext(ctx, path, os.Args[1:]...)
		env = append(env, "COMPOZY_TEST_DAEMON_MODE=account-descendant")
		child.Env = env
		if err := child.Run(); err != nil {
			return 7
		}
	}
	return 0
}
