package providers

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/subprocess"
	"github.com/kballard/go-shellquote"
)

func TestProviderAuthCommandEnvironmentPrefix(t *testing.T) {
	t.Parallel()

	t.Run("Should apply private leading assignments before resolving the executable", func(t *testing.T) {
		t.Parallel()

		testBinary, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable() error = %v", err)
		}
		command := "QA_LOGIN_TOKEN=distinctive-secret " + shellquote.Join(
			testBinary,
			"login",
			"--account",
			"hidden-account",
		)
		baseEnv := subprocess.SetEnvValue(os.Environ(), "QA_LOGIN_TOKEN", "stale-value")
		cmd, err := commandContext(t.Context(), ProviderAuthCommandSpec{
			Command: command,
			Env:     baseEnv,
			NoTTY:   true,
		})
		if err != nil {
			t.Fatalf("commandContext() error = %v", err)
		}
		if got, want := cmd.Path, testBinary; got != want {
			t.Fatalf("Path = %q, want %q", got, want)
		}
		if got, want := cmd.Args[1:], []string{"login", "--account", "hidden-account"}; !slices.Equal(got, want) {
			t.Fatalf("Args = %#v, want %#v", got, want)
		}
		if got, ok := subprocess.LookupEnv(cmd.Env, "QA_LOGIN_TOKEN"); !ok || got != "distinctive-secret" {
			t.Fatalf("QA_LOGIN_TOKEN = %q/%v, want distinctive-secret/true", got, ok)
		}
	})
}

func TestDefaultProviderAuthCommandRunner(t *testing.T) {
	t.Parallel()

	t.Run("Should remove structured identity before bounding subprocess output", func(t *testing.T) {
		t.Parallel()
		shell, err := exec.LookPath("sh")
		if err != nil {
			t.Skipf("POSIX shell unavailable: %v", err)
		}
		payload := `{"email":"private@example.test","orgId":"private-org-id","orgName":"` + strings.Repeat(
			"Private Organization ",
			300,
		) + `","loggedIn":true}`
		result, err := DefaultProviderAuthCommandRunner(t.Context(), ProviderAuthCommandSpec{
			Command: "sh", Executable: shell,
			Args:  []string{"-c", `printf '%s' "$1"; printf '%s' "$1" >&2`, "probe", payload},
			NoTTY: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.ExitCode != 0 {
			t.Fatalf("ExitCode = %d, want 0", result.ExitCode)
		}
		for _, output := range []string{result.Stdout, result.Stderr} {
			var verdict map[string]bool
			if err := json.Unmarshal([]byte(output), &verdict); err != nil {
				t.Fatal(err)
			}
			if len(verdict) != 1 || !verdict["loggedIn"] {
				t.Fatalf("output = %q, want only loggedIn true", output)
			}
		}
	})

	t.Run("Should return when a lingering child keeps the output pipe open", func(t *testing.T) {
		t.Parallel()

		shell, err := exec.LookPath("sh")
		if err != nil {
			t.Skipf("POSIX shell unavailable: %v", err)
		}
		type runOutcome struct {
			result ProviderAuthCommandResult
			err    error
		}
		outcome := make(chan runOutcome, 1)
		ctx := t.Context()
		go func() {
			result, runErr := DefaultProviderAuthCommandRunner(ctx, ProviderAuthCommandSpec{
				Command:    "sh",
				Executable: shell,
				Args:       []string{"-c", "sleep 120 & exit 0"},
				Timeout:    DefaultProviderAuthCommandTimeout,
				NoTTY:      true,
			})
			outcome <- runOutcome{result: result, err: runErr}
		}()

		budget := time.NewTimer(20 * time.Second)
		defer budget.Stop()
		var observed runOutcome
		select {
		case observed = <-outcome:
		case <-budget.C:
			t.Fatal("DefaultProviderAuthCommandRunner() never returned, want the inherited pipe bounded")
		}
		if observed.err != nil {
			t.Fatalf("DefaultProviderAuthCommandRunner() error = %v", observed.err)
		}
		if observed.result.ExitCode != 0 {
			t.Fatalf("ExitCode = %d, want 0 from the completed status command", observed.result.ExitCode)
		}
	})
}

// A status command can redeem a single-use refresh token. These cases protect the login that a
// killed command would lose.
func TestAuthStatusCommandStoresItsLogin(t *testing.T) {
	t.Parallel()

	t.Run("Should let a command finish after its caller stops waiting", func(t *testing.T) {
		t.Parallel()

		script := newStatusScript(t, `echo started > "$1"; read -r login < "$2"; printf '%s' "$login" > "$3"`)
		var commands authStatusCommands
		ctx, leave := context.WithCancel(t.Context())
		defer leave()
		outcome := make(chan error, 1)
		go func() {
			_, err := commands.run(ctx, script.spec)
			outcome <- err
		}()
		script.awaitStart(t, outcome)

		leave()
		if err := <-outcome; !errors.Is(err, context.Canceled) {
			t.Fatalf("run() error = %v, want the caller to stop waiting", err)
		}
		if err := commands.wait(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("wait() error = %v, want the command to continue", err)
		}
		script.sendLogin(t, "renewed\n")
		joinCtx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		if err := commands.wait(joinCtx); err != nil {
			t.Fatalf("wait() error = %v", err)
		}
		script.requireLogin(t, "renewed")
	})

	t.Run("Should let a command store its login after the stop signal", func(t *testing.T) {
		t.Parallel()

		script := newStatusScript(t, `sleep 120 >/dev/null 2>&1 & child=$!
trap 'kill "$child"; printf saved > "$3"; exit 0' TERM
echo started > "$1"
wait "$child"`)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		outcome := make(chan error, 1)
		go func() {
			_, err := runAuthStatusCommand(ctx, script.spec)
			outcome <- err
		}()
		script.awaitStart(t, outcome)

		stop()
		if err := <-outcome; !errors.Is(err, context.Canceled) {
			t.Fatalf("runAuthStatusCommand() error = %v, want the stop", err)
		}
		script.requireLogin(t, "saved")
	})
}

// statusScript is a fake status command. It writes to the pipe $1 when it runs, can read a login
// from the pipe $2, and stores the login in the file $3.
type statusScript struct {
	spec    ProviderAuthCommandSpec
	started string
	login   string
	stored  string
}

func newStatusScript(t *testing.T, body string) statusScript {
	t.Helper()
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("POSIX shell unavailable: %v", err)
	}
	dir := t.TempDir()
	script := statusScript{
		started: filepath.Join(dir, "started"),
		login:   filepath.Join(dir, "login"),
		stored:  filepath.Join(dir, "stored"),
	}
	if out, err := exec.CommandContext(t.Context(), "mkfifo", script.started, script.login).
		CombinedOutput(); err != nil {
		t.Skipf("mkfifo unavailable: %s %v", out, err)
	}
	script.spec = ProviderAuthCommandSpec{
		Command:    "sh",
		Executable: shell,
		Args:       []string{"-c", body, "status", script.started, script.login, script.stored},
		NoTTY:      true,
	}
	return script
}

// awaitStart returns when the command runs. A command that ended before fails the test.
func (s statusScript) awaitStart(t *testing.T, outcome <-chan error) {
	t.Helper()
	started := make(chan error, 1)
	go func() {
		_, err := os.ReadFile(s.started)
		started <- err
	}()
	select {
	case err := <-started:
		if err != nil {
			t.Fatalf("read start pipe: %v", err)
		}
	case err := <-outcome:
		t.Fatalf("status command ended before it started its work: %v", err)
	}
}

// sendLogin opens the pipe for both directions, so a command that is gone cannot block the test.
func (s statusScript) sendLogin(t *testing.T, login string) {
	t.Helper()
	pipe, err := os.OpenFile(s.login, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open login pipe: %v", err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close login pipe: %v", err)
		}
	})
	if _, err := pipe.WriteString(login); err != nil {
		t.Fatalf("write login: %v", err)
	}
}

func (s statusScript) requireLogin(t *testing.T, want string) {
	t.Helper()
	stored, err := os.ReadFile(s.stored)
	if err != nil {
		t.Fatalf("read stored login: %v", err)
	}
	if string(stored) != want {
		t.Fatalf("stored login = %q, want %q", stored, want)
	}
}

func TestProviderAuthEnvironmentInheritance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell")
	}
	t.Setenv("PROVIDER_PARENT_MARKER", "parent")
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{name: "Should inherit when unspecified", want: "parent"},
		{name: "Should retain explicit empty through probe normalization", env: []string{}, want: "absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := (&ProbeEnv{CommandEnv: tc.env}).Normalize()
			cmd, err := commandContext(
				t.Context(),
				ProviderAuthCommandSpec{
					Command: `/bin/sh -c 'printf %s "${PROVIDER_PARENT_MARKER:-absent}"'`,
					Env:     probe.CommandEnv,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			output, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			if string(output) != tc.want {
				t.Fatalf("child marker=%q,want %q", output, tc.want)
			}
		})
	}
}
