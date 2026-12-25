package extfixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const defaultActivationFixtureTestTimeout = 15 * time.Second

func TestMain(m *testing.M) {
	code := m.Run()
	if err := CleanupActivationBinary(context.Background()); err != nil {
		// Best-effort stderr diagnostic during test process exit; preserve nonzero exit status.
		_, _ = fmt.Fprintf(os.Stderr, "extfixture tests: cleanup activation binary: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// Invariant: RequireActivationBinary builds one cached lightweight extension fixture binary that
// serves initialize, provide_tools, tools/call, health_check, and shutdown over stdio and cleans up.
// Owner: internal/testutil/extfixture; canonical suite: activation_binary_test.go.
func TestActivationBinary(t *testing.T) {
	t.Run("Should share one cached helper binary across concurrent callers", func(t *testing.T) {
		const workers = 4
		paths := make([]string, workers)
		errs := make([]error, workers)
		var wg sync.WaitGroup
		for idx := range workers {
			wg.Go(func() {
				paths[idx], errs[idx] = DefaultActivationBinaryPath(
					t.Context(),
					WithActivationBuildTimeout(defaultActivationBinaryBuildTimeout),
				)
			})
		}
		wg.Wait()

		var built string
		for idx := range workers {
			if errs[idx] != nil {
				t.Fatalf("DefaultActivationBinaryPath()[%d] error = %v", idx, errs[idx])
			}
			if paths[idx] == "" {
				t.Fatalf("DefaultActivationBinaryPath()[%d] returned empty path", idx)
			}
			if built == "" {
				built = paths[idx]
			} else if paths[idx] != built {
				t.Fatalf("DefaultActivationBinaryPath()[%d] = %q, want shared %q", idx, paths[idx], built)
			}
		}
		if _, err := os.Stat(built); err != nil {
			t.Fatalf("os.Stat(%q) error = %v", built, err)
		}
	})

	t.Run("Should serve activation extension protocol methods over stdio", func(t *testing.T) {
		binary := RequireActivationBinary(t.Context(), t)
		ctx, cancel := context.WithTimeout(t.Context(), defaultActivationFixtureTestTimeout)
		defer cancel()

		proc, err := subprocess.Launch(ctx, subprocess.LaunchConfig{
			Command: binary,
			Dir:     t.TempDir(),
		})
		if err != nil {
			t.Fatalf("subprocess.Launch() error = %v", err)
		}
		defer func() {
			if shutdownErr := proc.Shutdown(context.Background()); shutdownErr != nil {
				t.Errorf("proc.Shutdown() error = %v", shutdownErr)
			}
		}()

		initResp, err := proc.Initialize(ctx, subprocess.InitializeRequest{
			ProtocolVersion:          "1",
			SupportedProtocolVersion: []string{"1"},
			CompozyVersion:           "0.9.0",
			SessionNonce:             "test-session-nonce",
			Extension: subprocess.InitializeExtension{
				Name:       "activation",
				Version:    "0.1.0",
				SourceTier: "user",
			},
			Capabilities: subprocess.InitializeCapabilities{
				Provides: []string{extensionprotocol.CapabilityToolProvider},
			},
			Runtime: subprocess.InitializeRuntime{
				HealthCheckIntervalMS: 30_000,
				HealthCheckTimeoutMS:  5_000,
				ShutdownTimeoutMS:     10_000,
				DefaultHookTimeoutMS:  5_000,
				DefaultViewTimeoutMS:  3_000,
			},
		})
		if err != nil {
			t.Fatalf("proc.Initialize() error = %v", err)
		}
		if initResp.ExtensionInfo.Name != "activation" || !initResp.Supports.HealthCheck {
			t.Fatalf("Initialize() = %+v, want activation with health check support", initResp)
		}

		var provided toolspkg.ExtensionProvideToolsResponse
		if err := proc.Call(ctx, "provide_tools", map[string]any{}, &provided); err != nil {
			t.Fatalf("proc.Call(provide_tools) error = %v", err)
		}
		if len(provided.Tools) != 1 || provided.Tools[0].ID != "ext__activation__ping" {
			t.Fatalf("provide_tools = %+v, want ext__activation__ping", provided.Tools)
		}

		var called toolspkg.ExtensionToolCallResponse
		if err := proc.Call(ctx, "tools/call", map[string]any{"handler": "ping"}, &called); err != nil {
			t.Fatalf("proc.Call(tools/call) error = %v", err)
		}
		if len(called.Result.Content) != 1 || called.Result.Content[0].Text != "pong" {
			t.Fatalf("tools/call = %+v, want pong", called.Result)
		}
	})

	t.Run("Should remove the cached directory on CleanupActivationBinary", func(t *testing.T) {
		built := RequireActivationBinary(t.Context(), t)
		dir := filepath.Dir(built)
		if err := CleanupActivationBinary(t.Context()); err != nil {
			t.Fatalf("CleanupActivationBinary() error = %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) after CleanupActivationBinary() = %v, want os.ErrNotExist", dir, err)
		}
	})
}
