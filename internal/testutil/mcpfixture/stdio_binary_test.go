package mcpfixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultStdioFixtureTestTimeout = 15 * time.Second

func stdioFixtureTestContext(t *testing.T, timeout time.Duration) (context.Context, context.CancelFunc) {
	t.Helper()
	if timeout <= 0 {
		timeout = defaultStdioFixtureTestTimeout
		if raw := strings.TrimSpace(os.Getenv("COMPOZY_TEST_MCPFIXTURE_TIMEOUT")); raw != "" {
			if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
				timeout = parsed
			}
		}
	}
	return context.WithTimeout(t.Context(), timeout)
}

func TestMain(m *testing.M) {
	code := m.Run()
	if err := CleanupStdioBinary(context.Background()); err != nil {
		// Best-effort stderr diagnostic during test process exit; preserve nonzero exit status.
		_, _ = fmt.Fprintf(os.Stderr, "mcpfixture tests: cleanup stdio binary: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// Invariant: RequireStdioBinary builds one cached lightweight stdio fixture binary that records
// launches, serves deterministic MCP tools over stdio, and cleans up on CleanupStdioBinary.
// Owner: internal/testutil/mcpfixture; canonical suite: stdio_binary_test.go.
func TestStdioBinary(t *testing.T) {
	t.Run("Should share one cached helper binary across concurrent callers", func(t *testing.T) {
		const workers = 4
		paths := make([]string, workers)
		errs := make([]error, workers)
		var wg sync.WaitGroup
		for idx := range workers {
			wg.Go(func() {
				paths[idx], errs[idx] = DefaultStdioBinaryPath(
					t.Context(),
					WithStdioBuildTimeout(defaultStdioBinaryBuildTimeout),
				)
			})
		}
		wg.Wait()

		var built string
		for idx := range workers {
			if errs[idx] != nil {
				t.Fatalf("DefaultStdioBinaryPath()[%d] error = %v", idx, errs[idx])
			}
			if paths[idx] == "" {
				t.Fatalf("DefaultStdioBinaryPath()[%d] returned empty path", idx)
			}
			if built == "" {
				built = paths[idx]
			} else if paths[idx] != built {
				t.Fatalf("DefaultStdioBinaryPath()[%d] = %q, want shared %q", idx, paths[idx], built)
			}
		}
		if _, err := os.Stat(built); err != nil {
			t.Fatalf("os.Stat(%q) error = %v", built, err)
		}
	})

	t.Run("Should serve stdio tools and append the start marker", func(t *testing.T) {
		binary := RequireStdioBinary(t.Context(), t)
		marker := filepath.Join(t.TempDir(), "starts")

		ctx, cancel := stdioFixtureTestContext(t, 0)
		defer cancel()

		client := mcpsdk.NewClient(
			&mcpsdk.Implementation{Name: "mcpfixture-test", Version: "1.0.0"},
			&mcpsdk.ClientOptions{Capabilities: &mcpsdk.ClientCapabilities{}},
		)
		session, err := client.Connect(
			ctx,
			&mcpsdk.CommandTransport{Command: exec.CommandContext(ctx, binary, "--start-marker", marker)},
			nil,
		)
		if err != nil {
			t.Fatalf("client.Connect() error = %v", err)
		}
		defer func() {
			if closeErr := session.Close(); closeErr != nil {
				t.Errorf("session.Close() error = %v", closeErr)
			}
		}()

		listed, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("session.ListTools() error = %v", err)
		}
		foundEcho := false
		for _, tool := range listed.Tools {
			if tool.Name == "echo" {
				foundEcho = true
			}
		}
		if !foundEcho {
			t.Fatalf("listed tools = %+v, want echo", listed.Tools)
		}

		raw, err := os.ReadFile(marker)
		if err != nil {
			t.Fatalf("os.ReadFile(%q) error = %v", marker, err)
		}
		if got := strings.TrimSpace(string(raw)); got != "start" {
			t.Fatalf("start marker = %q, want %q", got, "start")
		}
	})

	t.Run("Should remove the cached directory on CleanupStdioBinary", func(t *testing.T) {
		built := RequireStdioBinary(t.Context(), t)
		dir := filepath.Dir(built)
		if err := CleanupStdioBinary(t.Context()); err != nil {
			t.Fatalf("CleanupStdioBinary() error = %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) after CleanupStdioBinary() = %v, want os.ErrNotExist", dir, err)
		}
	})
}
