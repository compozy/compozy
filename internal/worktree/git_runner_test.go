package worktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

type scriptedGitRunner struct {
	mu     sync.Mutex
	calls  int
	stdout []byte
	stderr []byte
	err    error
}

func (r *scriptedGitRunner) Run(context.Context, string, ...string) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return append([]byte(nil), r.stdout...), append([]byte(nil), r.stderr...), r.err
}

func (r *scriptedGitRunner) setResponse(stdout []byte, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stdout, r.err = stdout, err
}

func (r *scriptedGitRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

// Invariant: a daemon that starts without Git uses it after its installation. PATH belongs to the process, so
// this case cannot run in parallel with the suite below.
func TestDeferredGitRunner(t *testing.T) {
	t.Run("Should find Git after its installation", func(t *testing.T) {
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		bin := t.TempDir()
		t.Setenv("PATH", bin)
		runner := NewDeferredGitRunner(10 * time.Second)
		if _, _, err := runner.Run(t.Context(), "", "--version"); !errors.Is(err, ErrGitUnavailable) {
			t.Fatalf("Run(no Git) error = %v, want ErrGitUnavailable", err)
		}
		if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
			t.Fatal(err)
		}
		stdout, _, err := runner.Run(t.Context(), "", "--version")
		if err != nil || !strings.HasPrefix(string(stdout), "git version ") {
			t.Fatalf("Run(installed Git) = %q, %v, want the Git version", stdout, err)
		}
	})
}

// Canonical suite: Git capability and subprocess trust contract.
func TestGitCapabilityAndRunner(t *testing.T) {
	t.Parallel()

	t.Run("Should cap captured output while reporting complete writes", func(t *testing.T) {
		t.Parallel()
		buffer := newCappedBuffer(5)
		for _, value := range [][]byte{[]byte("abc"), []byte("defgh")} {
			written, err := buffer.Write(value)
			if err != nil || written != len(value) {
				t.Fatalf("Write(%q) = %d, %v, want full input length", value, written, err)
			}
		}
		if got := buffer.String(); got != "abcde" {
			t.Fatalf("captured output = %q, want capped abcde", got)
		}
	})

	t.Run("Should coalesce split writes until a complete output line", func(t *testing.T) {
		t.Parallel()
		var outputs []GitOutput
		writer := &gitOutputWriter{
			stream: GitOutputStderr,
			onOutput: func(output GitOutput) {
				outputs = append(outputs, output)
			},
		}
		for _, value := range [][]byte{
			[]byte("claim_token=compozy_"),
			[]byte("claim_hook_secret\nnext"),
		} {
			if _, err := writer.Write(value); err != nil {
				t.Fatalf("Write(%q) error = %v", value, err)
			}
		}
		writer.Flush()
		if len(outputs) != 2 || string(outputs[0].Chunk) != "claim_token=compozy_claim_hook_secret\n" ||
			string(outputs[1].Chunk) != "next" {
			t.Fatalf("output chunks = %#v, want complete line then EOF remainder", outputs)
		}
	})

	t.Run("Should bound captured and unterminated streaming output", func(t *testing.T) {
		t.Parallel()
		var outputs []GitOutput
		writer := &gitOutputWriter{onOutput: func(output GitOutput) { outputs = append(outputs, output) }}
		input := []byte(strings.Repeat("x", maxGitOutputBytes+maxGitStreamChunkBytes))
		written, err := writer.Write(input)
		if err != nil || written != len(input) {
			t.Fatalf("Write(large) = %d, %v; want %d bytes", written, err, len(input))
		}
		capturedWithinLimit := len(writer.Bytes()) == maxGitOutputBytes
		pendingWithinLimit := len(writer.pending) < maxGitStreamChunkBytes
		if !capturedWithinLimit || !pendingWithinLimit || len(outputs) == 0 {
			t.Fatalf(
				"bounded writer captured=%d pending=%d outputs=%d",
				len(writer.Bytes()),
				len(writer.pending),
				len(outputs),
			)
		}
	})

	t.Run("Should report a missing Git executable", func(t *testing.T) {
		t.Parallel()
		gate := NewCapabilityGateWithLookPath(&scriptedGitRunner{}, func(string) (string, error) {
			return "", os.ErrNotExist
		})
		diagnostic, err := gate.Check(t.Context())
		if !errors.Is(err, ErrGitUnavailable) || diagnostic.Code != ErrGitUnavailable.Error() {
			t.Fatalf("Check() = (%#v, %v), want worktree_git_unavailable", diagnostic, err)
		}
	})

	t.Run("Should reject unavailable capability dependencies and failed probes", func(t *testing.T) {
		t.Parallel()
		var nilGate *CapabilityGate
		if diagnostic, err := nilGate.Check(
			t.Context(),
		); !errors.Is(err, ErrGitUnavailable) ||
			diagnostic.Code == "" {
			t.Fatalf("nil Check() = (%#v, %v), want unavailable", diagnostic, err)
		}
		cases := []struct {
			name string
			gate *CapabilityGate
		}{
			{name: "look path", gate: &CapabilityGate{runner: &scriptedGitRunner{}}},
			{name: "runner", gate: NewCapabilityGateWithLookPath(nil, func(string) (string, error) {
				return "/usr/bin/git", nil
			})},
			{name: "probe", gate: NewCapabilityGateWithLookPath(
				&scriptedGitRunner{stderr: []byte("probe failed"), err: errors.New("exit 1")},
				func(string) (string, error) { return "/usr/bin/git", nil },
			)},
		}
		for _, testCase := range cases {
			t.Run("Should reject missing "+testCase.name, func(t *testing.T) {
				t.Parallel()
				diagnostic, err := testCase.gate.Check(t.Context())
				if !errors.Is(err, ErrGitUnavailable) || diagnostic.Code != ErrGitUnavailable.Error() {
					t.Fatalf("Check() = (%#v, %v), want unavailable", diagnostic, err)
				}
			})
		}
	})

	t.Run("Should redact capability probe diagnostics", func(t *testing.T) {
		t.Parallel()
		secret := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
		gate := NewCapabilityGateWithLookPath(&scriptedGitRunner{}, func(string) (string, error) {
			return "", errors.New("lookup failed with " + secret)
		})
		diagnostic, err := gate.Check(t.Context())
		if !errors.Is(err, ErrGitUnavailable) || strings.Contains(diagnostic.Message, secret) ||
			strings.Contains(err.Error(), secret) {
			t.Fatalf("Check(secret) = (%#v, %v), want redacted unavailable diagnostic", diagnostic, err)
		}
	})

	t.Run("Should reject an unsupported Git version", func(t *testing.T) {
		t.Parallel()
		runner := &scriptedGitRunner{stdout: []byte("git version 2.30.1\n")}
		gate := NewCapabilityGateWithLookPath(runner, func(string) (string, error) { return "/usr/bin/git", nil })
		diagnostic, err := gate.Check(t.Context())
		if !errors.Is(err, ErrGitVersionUnsupported) || !strings.Contains(diagnostic.Message, "2.30.1") {
			t.Fatalf("Check() = (%#v, %v), want unsupported 2.30.1", diagnostic, err)
		}
	})

	t.Run("Should reject malformed Git version output deterministically", func(t *testing.T) {
		t.Parallel()
		for _, output := range []string{"", "git version 2", "git version two.45", "git version 2.x"} {
			t.Run("Should reject "+output, func(t *testing.T) {
				t.Parallel()
				runner := &scriptedGitRunner{stdout: []byte(output)}
				gate := NewCapabilityGateWithLookPath(runner, func(string) (string, error) {
					return "/usr/bin/git", nil
				})
				if _, err := gate.Check(t.Context()); !errors.Is(err, ErrGitVersionUnsupported) {
					t.Fatalf("Check(%q) error = %v, want unsupported", output, err)
				}
			})
		}
	})

	t.Run("Should cache a successful version probe", func(t *testing.T) {
		t.Parallel()
		runner := &scriptedGitRunner{stdout: []byte("git version 2.45.0\n")}
		gate := NewCapabilityGateWithLookPath(runner, func(string) (string, error) { return "/usr/bin/git", nil })
		for range 2 {
			diagnostic, err := gate.Check(t.Context())
			if err != nil || !diagnostic.Available {
				t.Fatalf("Check() = (%#v, %v), want available", diagnostic, err)
			}
		}
		if runner.callCount() != 1 {
			t.Fatalf("version probe calls = %d, want 1", runner.callCount())
		}
	})

	t.Run("Should probe again when a failed probe expires", func(t *testing.T) {
		t.Parallel()
		runner := &scriptedGitRunner{err: errors.New("probe timed out")}
		gate := NewCapabilityGateWithLookPath(runner, func(string) (string, error) { return "/usr/bin/git", nil })
		now := statusTestClock()
		gate.now = func() time.Time { return now }
		check := func(step string, available bool, calls int) {
			t.Helper()
			diagnostic, err := gate.Check(t.Context())
			if diagnostic.Available != available || (err == nil) != available || runner.callCount() != calls {
				t.Fatalf("%s: Check() = (%#v, %v) after %d probes, want available %t after %d",
					step, diagnostic, err, runner.callCount(), available, calls)
			}
		}
		check("first probe", false, 1)
		runner.setResponse([]byte("git version 2.45.0\n"), nil)
		now = now.Add(capabilityRetryInterval - time.Second)
		check("before the retry", false, 1)
		now = now.Add(time.Second)
		check("at the retry", true, 2)
		now = now.Add(24 * time.Hour)
		check("after a success", true, 2)
	})

	t.Run("Should retry a capability probe canceled by its caller", func(t *testing.T) {
		t.Parallel()
		runner := &scriptedGitRunner{stdout: []byte("git version 2.45.0\n")}
		gate := NewCapabilityGateWithLookPath(runner, func(string) (string, error) { return "/usr/bin/git", nil })
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := gate.Check(canceled); err == nil {
			t.Fatal("Check(canceled) error = nil")
		}
		diagnostic, err := gate.Check(t.Context())
		if err != nil || !diagnostic.Available || runner.callCount() != 2 {
			t.Fatalf(
				"Check(retry) = (%#v, %v), calls = %d; want available after two probes",
				diagnostic,
				err,
				runner.callCount(),
			)
		}
	})

	t.Run("Should preserve user environment and replace only unsafe Git process keys", func(t *testing.T) {
		t.Parallel()
		parent := []string{
			"HOME=/operator", "PATH=/bin", "GIT_CONFIG_GLOBAL=/operator/.gitconfig",
			"GIT_DIR=/tmp/admin", "GIT_WORK_TREE=/tmp/tree", "GIT_INDEX_FILE=/tmp/index",
			"GIT_OPTIONAL_LOCKS=1", "GIT_TERMINAL_PROMPT=1", "GCM_INTERACTIVE=always",
		}
		got := gitEnvironment(parent)
		want := []string{
			"HOME=/operator", "PATH=/bin", "GIT_CONFIG_GLOBAL=/operator/.gitconfig",
			"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("gitEnvironment() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should prevent claim and bound secrets from reaching Git subprocesses", func(t *testing.T) {
		t.Parallel()
		const secret = "git-bound-secret-123456"
		cleanup := diagnostics.RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)
		got := gitEnvironment([]string{
			"PATH=/bin", "HOME=/operator", "GIT_CONFIG_GLOBAL=/operator/.gitconfig",
			"CLAIM_TOKEN=compozy_claim_" + secret, "BOUND_SECRET=" + secret,
			"SAFE_NAME=" + secret, "LANG=en_US.UTF-8",
		})
		joined := strings.Join(got, "\n")
		if strings.Contains(joined, secret) || strings.Contains(joined, "CLAIM_TOKEN") ||
			strings.Contains(joined, "BOUND_SECRET") || strings.Contains(joined, "SAFE_NAME") {
			t.Fatalf("git environment leaked secret material: %#v", got)
		}
		for _, want := range []string{
			"PATH=/bin", "HOME=/operator", "GIT_CONFIG_GLOBAL=/operator/.gitconfig", "LANG=en_US.UTF-8",
		} {
			if !strings.Contains(joined, want) {
				t.Fatalf("git environment = %#v, missing operator setting %q", got, want)
			}
		}
	})

	t.Run("Should select the locale of a read apart from the locale of the operator", func(t *testing.T) {
		t.Parallel()
		for _, testCase := range []struct {
			name    string
			environ []string
			locale  GitLocale
			want    string
		}{
			{"Should keep messages in English", []string{"LC_ALL=pt_BR.UTF-8"}, GitLocaleMessages, "C"},
			{"Should keep a locale that knows characters", []string{"LANG=pt_BR.UTF-8"}, GitLocaleText, ""},
			{"Should add a locale when the daemon has none", nil, GitLocaleText, "UTF-8"},
			{"Should replace the C locale", []string{"LC_ALL=C", "LANG=pt_BR.UTF-8"}, GitLocaleText, "UTF-8"},
			{"Should keep the operator locale without a selection", []string{"LC_ALL=POSIX"}, "", "POSIX"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()
				runner := &RealGitRunner{
					executable: "/bin/sh", timeout: 10 * time.Second,
					environ: func() []string { return testCase.environ },
				}
				stdout, _, err := runner.RunStreamingWithLocale(
					t.Context(), "", testCase.locale, nil, "-c", `printf %s "$LC_ALL"`,
				)
				// The territory of a UTF-8 locale depends on the system.
				got := strings.TrimPrefix(strings.TrimPrefix(string(stdout), "en_US."), "C.")
				if err != nil || got != testCase.want {
					t.Fatalf("LC_ALL = %q, %v, want %q", stdout, err, testCase.want)
				}
			})
		}
	})

	t.Run("Should execute the resolved Git binary and capture failures", func(t *testing.T) {
		t.Parallel()
		runner, err := NewRealGitRunner(2 * time.Second)
		if err != nil {
			t.Fatalf("NewRealGitRunner() error = %v", err)
		}
		stdout, stderr, err := runner.Run(t.Context(), "", "--version")
		if err != nil || !strings.HasPrefix(string(stdout), "git version ") || len(stderr) != 0 {
			t.Fatalf("Run(--version) = %q, %q, %v, want captured Git version", stdout, stderr, err)
		}

		failed := &RealGitRunner{executable: "/bin/sh", timeout: time.Second, environ: os.Environ}
		_, stderr, err = failed.Run(t.Context(), "", "-c", "printf failed >&2; exit 7")
		if err == nil || string(stderr) != "failed" || !strings.Contains(err.Error(), "failed") {
			t.Fatalf("Run(failure) stderr/error = %q / %v, want captured diagnostic", stderr, err)
		}

		var unavailable *RealGitRunner
		if _, _, err := unavailable.Run(t.Context(), "", "--version"); !errors.Is(err, ErrGitUnavailable) {
			t.Fatalf("nil Run() error = %v, want ErrGitUnavailable", err)
		}
	})

	t.Run("Should deliver large input without consuming the argument budget", func(t *testing.T) {
		t.Parallel()
		runner, err := NewRealGitRunner(2 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		input := strings.Repeat("preservation revision\n", 30000)
		stdout, stderr, err := runner.RunWithInput(t.Context(), "", input, "hash-object", "--stdin")
		if err != nil || len(stderr) != 0 ||
			strings.TrimSpace(string(stdout)) != "7bdcb1a9a3b760dffb32f5abbe11eb49dd51bc03" {
			t.Fatalf("RunWithInput(large) = %q, %q, %v", stdout, stderr, err)
		}
	})

	t.Run("Should bound output captured by the real runner", func(t *testing.T) {
		t.Parallel()
		runner := &RealGitRunner{executable: "/bin/sh", timeout: time.Second, environ: os.Environ}
		stdout, stderr, err := runner.Run(
			t.Context(),
			"",
			"-c",
			"yes x | head -c 1100000; yes e | head -c 1100000 >&2",
		)
		if err != nil {
			t.Fatalf("Run(large output) error = %v", err)
		}
		if len(stdout) != maxGitOutputBytes || len(stderr) != maxGitOutputBytes {
			t.Fatalf(
				"Run(large output) captured stdout=%d stderr=%d, want %d each",
				len(stdout),
				len(stderr),
				maxGitOutputBytes,
			)
		}
	})

	t.Run("Should stream both output channels while preserving captured output", func(t *testing.T) {
		t.Parallel()
		runner := &RealGitRunner{executable: "/bin/sh", timeout: time.Second, environ: os.Environ}
		var mu sync.Mutex
		chunks := map[GitOutputStream]string{}
		stdout, stderr, err := runner.RunStreaming(
			t.Context(), "", func(output GitOutput) {
				mu.Lock()
				chunks[output.Stream] += string(output.Chunk)
				mu.Unlock()
			},
			"-c", "printf streamed-out; printf streamed-err >&2",
		)
		if err != nil || string(stdout) != "streamed-out" || string(stderr) != "streamed-err" {
			t.Fatalf("RunStreaming() = %q, %q, %v", stdout, stderr, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if chunks[GitOutputStdout] != "streamed-out" || chunks[GitOutputStderr] != "streamed-err" {
			t.Fatalf("streamed chunks = %#v, want both complete channels", chunks)
		}
	})

	t.Run("Should let a per-call budget outlast the runner timeout", func(t *testing.T) {
		t.Parallel()
		runner := &RealGitRunner{executable: "/bin/sh", timeout: 100 * time.Millisecond, environ: os.Environ}
		stdout, _, err := runner.RunWithTimeout(t.Context(), "", 10*time.Second, "-c", "sleep 0.4; echo finished")
		if err != nil || strings.TrimSpace(string(stdout)) != "finished" {
			t.Fatalf("RunWithTimeout() = %q, %v, want the slow command to finish", stdout, err)
		}
	})

	t.Run("Should let a stopped command remove its lock file", func(t *testing.T) {
		t.Parallel()
		const script = `trap 'rm -f "$1"; exit 1' TERM; : >"$1"; echo locked; while :; do sleep 0.1; done`
		for _, testCase := range []struct {
			name    string
			timeout time.Duration
			cancel  bool
			want    error
		}{
			{name: "after a cancel", timeout: time.Minute, cancel: true, want: context.Canceled},
			{name: "after its limit", timeout: time.Second, want: context.DeadlineExceeded},
		} {
			t.Run("Should clean up "+testCase.name, func(t *testing.T) {
				t.Parallel()
				lock := filepath.Join(t.TempDir(), "index.lock")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				runner := &RealGitRunner{executable: "/bin/sh", environ: os.Environ}
				_, _, err := runner.RunStreamingWithTimeout(ctx, "", testCase.timeout, func(GitOutput) {
					if testCase.cancel {
						cancel()
					}
				}, "-c", script, "sh", lock)
				if !errors.Is(err, testCase.want) {
					t.Fatalf("RunStreamingWithTimeout() error = %v, want %v", err, testCase.want)
				}
				if _, statErr := os.Stat(lock); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("Stat(lock) error = %v, want the command to remove it", statErr)
				}
			})
		}
	})

	t.Run("Should accept a command whose background child keeps the output open", func(t *testing.T) {
		t.Parallel()
		runner := &RealGitRunner{
			executable: "/bin/sh", timeout: 5 * time.Second, drainLimit: 500 * time.Millisecond, environ: os.Environ,
		}
		stdout, _, err := runner.Run(t.Context(), "", "-c", "sleep 8 & echo committed")
		if err != nil || strings.TrimSpace(string(stdout)) != "committed" {
			t.Fatalf("Run(background child) = %q, %v, want the result of the command", stdout, err)
		}
	})

	t.Run("Should kill and wait for a command that exceeds its timeout", func(t *testing.T) {
		t.Parallel()
		runner := &RealGitRunner{executable: "/bin/sh", timeout: 250 * time.Millisecond, environ: os.Environ}
		_, stderr, err := runner.Run(t.Context(), "", "-c", "echo timed-out >&2; sleep 5")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run() error = %v, want context deadline exceeded", err)
		}
		if !strings.Contains(string(stderr), "timed-out") || !strings.Contains(err.Error(), "timed-out") {
			t.Fatalf("Run() stderr/error = %q / %v, want captured stderr", stderr, err)
		}
	})
}
