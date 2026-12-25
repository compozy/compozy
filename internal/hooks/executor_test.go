package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/toolruntime"
)

func TestNativeExecutorExecuteCallsCallback(t *testing.T) {
	t.Parallel()

	var called bool
	executor := NewNativeExecutor(func(ctx context.Context, hook RegisteredHook, payload []byte) ([]byte, error) {
		called = true
		if hook.Name != "native-hook" {
			t.Fatalf("hook.Name = %q, want %q", hook.Name, "native-hook")
		}
		if got := string(payload); got != `{"value":"demo"}` {
			t.Fatalf("payload = %q, want %q", got, `{"value":"demo"}`)
		}
		if ctx == nil {
			t.Fatal("ctx = nil, want non-nil")
		}
		return []byte(`{"ok":true}`), nil
	})

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "native-hook"}, []byte(`{"value":"demo"}`))
	if err != nil {
		t.Fatalf("Execute() error = %v, want nil", err)
	}
	if !called {
		t.Fatal("native callback was not called")
	}
	if got := string(output); got != `{"ok":true}` {
		t.Fatalf("output = %q, want %q", got, `{"ok":true}`)
	}
}

func TestNativeExecutorExecuteRecoversPanic(t *testing.T) {
	t.Parallel()

	executor := NewNativeExecutor(func(context.Context, RegisteredHook, []byte) ([]byte, error) {
		panic("boom")
	})

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "panic-hook"}, nil)
	if err == nil {
		t.Fatal("Execute() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "panic-hook") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Execute() error = %q, want panic detail", err)
	}
	if output != nil {
		t.Fatalf("output = %q, want nil", string(output))
	}
}

func TestSubprocessExecutorExecutePassesPayloadViaStdin(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	executor := NewSubprocessExecutor("/bin/sh", []string{"-c", "payload=$(cat); printf '%s' \"$payload\""})
	payload := []byte(`{"event":"session.post_create","session_id":"session-123"}`)

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "stdin-hook"}, payload)
	if err != nil {
		t.Fatalf("Execute() error = %v, want nil", err)
	}
	if !bytes.Equal(output, payload) {
		t.Fatalf("output = %q, want %q", string(output), string(payload))
	}
}

func TestSubprocessExecutorExecuteCapturesLargeJSONPatch(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	payloadBytes := 64 * 1024
	command := fmt.Sprintf(
		"printf '{\"prompt\":\"'; yes a | tr -d '\\n' | head -c %d; printf '\"}'",
		payloadBytes,
	)
	executor := NewSubprocessExecutor("/bin/sh", []string{"-c", command})

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "large-json-hook"}, nil)
	if err != nil {
		t.Fatalf("Execute() error = %v, want nil", err)
	}
	if !json.Valid(output) {
		t.Fatalf("output is not valid JSON: %q", string(output))
	}
	if strings.Contains(string(output), subprocessCaptureTruncate) {
		t.Fatalf("output contains truncation marker, want full JSON patch")
	}
}

func TestSubprocessExecutorExecuteRegistersProcess(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	ctx := t.Context()
	store := toolruntime.NewMemoryStore()
	registry := toolruntime.NewRegistry(store)
	executor := NewSubprocessExecutor(
		"/bin/sh",
		[]string{"-c", "printf tracked-hook"},
		WithSubprocessProcessRegistry(registry),
	)
	payload := []byte(`{"session_id":"sess-hook","turn_id":"turn-hook","tool_call_id":"tool-hook"}`)

	output, err := executor.Execute(ctx, RegisteredHook{Name: "tracked-hook"}, payload)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got, want := string(output), "tracked-hook"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}

	records, err := store.ListProcessRecords(ctx, toolruntime.ProcessQuery{
		Scope: toolruntime.InterruptScope{HookName: "tracked-hook"},
	})
	if err != nil {
		t.Fatalf("ListProcessRecords() error = %v", err)
	}
	if got, want := len(records), 1; got != want {
		t.Fatalf("records = %d, want %d", got, want)
	}
	record := records[0]
	if record.State != toolruntime.ProcessStateCompleted {
		t.Fatalf("record.State = %q, want completed", record.State)
	}
	if record.Owner.SessionID != "sess-hook" ||
		record.Owner.TurnID != "turn-hook" ||
		record.Owner.ToolCallID != "tool-hook" {
		t.Fatalf("record.Owner = %#v, want payload ownership", record.Owner)
	}
}

func TestSubprocessExecutorExecuteTimesOut(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	executor := NewSubprocessExecutor("/bin/sh", []string{"-c", "while :; do :; done"})

	started := time.Now()
	_, err := executor.Execute(t.Context(), RegisteredHook{
		Name:    "timeout-hook",
		Timeout: 120 * time.Millisecond,
	}, nil)
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("Execute() error = nil, want timeout error")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Execute() error = %q, want timeout detail", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("Execute() elapsed = %s, want prompt timeout handling", elapsed)
	}
}

func TestSubprocessExecutorShutdownWaitIsBounded(t *testing.T) {
	t.Parallel()

	t.Run("Should stop waiting when command wait does not settle", func(t *testing.T) {
		t.Parallel()

		waitCh := make(chan error)
		started := time.Now()
		err := waitForSubprocessCommand(waitCh, 20*time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waitForSubprocessCommand() error = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("waitForSubprocessCommand() elapsed = %s, want bounded wait", elapsed)
		}
	})

	t.Run("Should bound detached completion persistence", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("subprocess shell test requires POSIX shell")
		}

		store := newBlockingHookLifecycleStore()
		executor := NewSubprocessExecutor(
			"/bin/sh",
			[]string{"-c", "printf tracked-hook"},
			WithSubprocessProcessRegistry(toolruntime.NewRegistry(store)),
			WithSubprocessRegistryTimeout(20*time.Millisecond),
		)
		started := time.Now()
		_, err := executor.Execute(t.Context(), RegisteredHook{Name: "blocked-completion-hook"}, nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Execute() error = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("Execute() elapsed = %s, want bounded completion persistence", elapsed)
		}
	})

	t.Run("Should bound checkpoint and completion persistence after cancellation", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("subprocess shell test requires POSIX shell")
		}

		store := newBlockingHookLifecycleStore()
		executor := NewSubprocessExecutor(
			"/bin/sh",
			[]string{"-c", "while :; do :; done"},
			WithSubprocessProcessRegistry(toolruntime.NewRegistry(store)),
			WithSubprocessRegistryTimeout(20*time.Millisecond),
		)
		started := time.Now()
		_, err := executor.Execute(t.Context(), RegisteredHook{
			Name:    "blocked-cancellation-hook",
			Timeout: 20 * time.Millisecond,
		}, nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Execute() error = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("Execute() elapsed = %s, want bounded terminal persistence", elapsed)
		}
	})
}

type blockingHookLifecycleStore struct {
	*toolruntime.MemoryStore
	mu      sync.Mutex
	upserts int
}

func newBlockingHookLifecycleStore() *blockingHookLifecycleStore {
	return &blockingHookLifecycleStore{MemoryStore: toolruntime.NewMemoryStore()}
}

func (s *blockingHookLifecycleStore) UpsertProcessRecord(
	ctx context.Context,
	record toolruntime.ProcessRecord,
) error {
	s.mu.Lock()
	s.upserts++
	initial := s.upserts == 1
	s.mu.Unlock()
	if initial {
		return s.MemoryStore.UpsertProcessRecord(ctx, record)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (s *blockingHookLifecycleStore) UpdateProcessRecordState(
	ctx context.Context,
	_ toolruntime.ProcessStateUpdate,
) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestSubprocessExecutorExecuteCapturesStderrOnFailure(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	executor := NewSubprocessExecutor(
		"/bin/sh",
		[]string{"-c", "printf 'partial-stdout'; printf 'problem' >&2; exit 7"},
	)

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "stderr-hook"}, nil)
	if err == nil {
		t.Fatal("Execute() error = nil, want non-nil")
	}
	if got := string(output); got != "partial-stdout" {
		t.Fatalf("output = %q, want %q", got, "partial-stdout")
	}
	if !strings.Contains(err.Error(), "hook command failed") || !strings.Contains(err.Error(), "redacted output") {
		t.Fatalf("Execute() error = %q, want stderr summary detail", err)
	}
}

func TestSubprocessExecutorExecuteCapsCapturedOutput(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	overflowBytes := subprocessCaptureLimitBytes + 1024
	executor := NewSubprocessExecutor(
		"/bin/sh",
		[]string{
			"-c",
			fmt.Sprintf(
				"yes x | tr -d '\\n' | head -c %[1]d; "+
					"yes y | tr -d '\\n' | head -c %[1]d >&2; exit 7",
				overflowBytes,
			),
		},
	)

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "truncate-hook"}, nil)
	if err == nil {
		t.Fatal("Execute() error = nil, want non-nil")
	}
	if !strings.Contains(string(output), subprocessCaptureTruncate) {
		t.Fatalf("output = %q, want truncation marker", string(output))
	}
	if !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("Execute() error = %q, want truncated stderr summary", err)
	}
}

func TestWasmExecutorExecuteReturnsErrNotImplemented(t *testing.T) {
	t.Parallel()

	executor := &WasmExecutor{}

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "wasm-hook"}, nil)
	if !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("Execute() error = %v, want ErrNotImplemented", err)
	}
	if output != nil {
		t.Fatalf("output = %q, want nil", string(output))
	}
}

func TestSubprocessExecutorExecuteFiltersEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	t.Setenv("HOOK_TEST_AMBIENT_SECRET", "ambient-secret")
	executor := NewSubprocessExecutor(
		"/bin/sh",
		[]string{"-c", `printf '%s|%s|%s' "${HOOK_TEST_AMBIENT_SECRET:-}" "${PATH:+present}" "${HOOK_CUSTOM_ENV:-}"`},
		WithSubprocessEnv(map[string]string{"HOOK_CUSTOM_ENV": "custom-value"}),
	)

	output, err := executor.Execute(t.Context(), RegisteredHook{Name: "env-hook"}, nil)
	if err != nil {
		t.Fatalf("Execute() error = %v, want nil", err)
	}
	if got := string(output); got != "|present|custom-value" {
		t.Fatalf("output = %q, want %q", got, "|present|custom-value")
	}
}

func TestSubprocessExecutorExecuteResolvesSecretEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("subprocess shell test requires POSIX shell")
	}

	t.Setenv("HOOK_TEST_SECRET_SOURCE", "resolved-secret-value")
	script := []string{"-c", `printf '%s|%s' "${HOOK_SECRET:-}" "${HOOK_CUSTOM_ENV:-}"`}
	testCases := []struct {
		name string
		opts []SubprocessExecutorOption
		want string
	}{
		{
			name: "Should run a hook that declares only secret_env",
			opts: []SubprocessExecutorOption{
				WithSubprocessSecretEnv(map[string]string{"HOOK_SECRET": "env:HOOK_TEST_SECRET_SOURCE"}, nil),
			},
			want: "resolved-secret-value|",
		},
		{
			name: "Should resolve a secret_env name that has surrounding spaces",
			opts: []SubprocessExecutorOption{
				WithSubprocessEnv(map[string]string{"HOOK_CUSTOM_ENV": "custom-value"}),
				WithSubprocessSecretEnv(map[string]string{" HOOK_SECRET ": "env:HOOK_TEST_SECRET_SOURCE"}, nil),
			},
			want: "resolved-secret-value|custom-value",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			output, err := NewSubprocessExecutor("/bin/sh", script, tc.opts...).
				Execute(t.Context(), RegisteredHook{Name: "secret-env-hook"}, nil)
			if err != nil {
				t.Fatalf("Execute() error = %v, want nil", err)
			}
			if got := string(output); got != tc.want {
				t.Fatalf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSubprocessProcessEnvPassesCATrustBundles(t *testing.T) {
	t.Parallel()

	t.Run("Should pass set CA trust bundles and let hook env override them", func(t *testing.T) {
		t.Parallel()

		daemon := map[string]string{
			"PATH":                "/usr/bin",
			"NODE_EXTRA_CA_CERTS": "/etc/ssl/certs/ca-certificates.crt",
			"SSL_CERT_FILE":       "/etc/ssl/daemon-ca.crt",
			"UNLISTED_SETTING":    "value",
		}
		lookup := func(key string) (string, bool) {
			value, ok := daemon[key]
			return value, ok
		}
		env := subprocessProcessEnvWith(map[string]string{"SSL_CERT_FILE": "/hook/ca.crt"}, lookup)
		for _, want := range []string{
			"NODE_EXTRA_CA_CERTS=/etc/ssl/certs/ca-certificates.crt",
			"SSL_CERT_FILE=/hook/ca.crt",
		} {
			if !slices.Contains(env, want) {
				t.Fatalf("subprocessProcessEnvWith() = %#v, missing %q", env, want)
			}
		}
		for _, entry := range env {
			if strings.HasPrefix(entry, "REQUESTS_CA_BUNDLE=") || entry == "UNLISTED_SETTING=value" {
				t.Fatalf("subprocessProcessEnvWith() passed %q", entry)
			}
		}
	})

	t.Run("Should pass a proxy without credentials and let hook env replace it", func(t *testing.T) {
		t.Parallel()

		daemon := map[string]string{
			"HTTP_PROXY":  "http://operator:hidden@proxy.example:3128",
			"HTTPS_PROXY": "http://proxy.example:3128",
			"https_proxy": "http://proxy.example:3128",
			"ALL_PROXY":   "http://proxy.example:3128",
		}
		lookup := func(key string) (string, bool) {
			value, ok := daemon[key]
			return value, ok
		}
		got := subprocessProcessEnvWith(map[string]string{"HTTPS_PROXY": "http://hook.example:8080"}, lookup)
		want := []string{
			"ALL_PROXY=http://proxy.example:3128",
			"HTTPS_PROXY=http://hook.example:8080",
			"NO_PROXY=localhost,127.0.0.1,::1",
			"no_proxy=localhost,127.0.0.1,::1",
		}
		if !slices.Equal(got, want) {
			t.Fatalf("subprocessProcessEnvWith() = %#v, want %#v", got, want)
		}
	})
}
