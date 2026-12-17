package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestLoadForHomeContextHonorsCancellation(t *testing.T) {
	t.Parallel()

	// Invariant: a context-aware load stops at the next layer boundary once the caller's context
	// is canceled, and never returns a successful snapshot for a canceled request.
	// Owner: config loading; canonical suite: config_load_test.go.
	t.Run("Should refuse a canceled context before reading any layer", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := LoadForHomeContext(ctx, homePaths)
		assertCanceledStage(t, err, "load config")
	})

	t.Run("Should stop between layers when the context is canceled mid-load", func(t *testing.T) {
		t.Parallel()

		// The loader checks the context before every layer, so a context that reports cancellation
		// at a later check proves the load stops between layers instead of running to completion.
		homePaths := configLoadTestHome(t)
		ctx := &cancelAfterChecksContext{Context: t.Context(), limit: 4}
		_, err := LoadForHomeContext(ctx, homePaths)
		assertCanceledStage(t, err, "load global MCP JSON")
		if ctx.checks < 4 {
			t.Fatalf("LoadForHomeContext() context checks = %d, want the load to reach the later layer", ctx.checks)
		}
	})

	t.Run("Should not report success when the context is canceled during the load", func(t *testing.T) {
		t.Parallel()

		// The final checkpoint guards the success path: a load canceled while it ran must fail
		// instead of handing the caller a snapshot it never asked for. The limit is the number of
		// checks a successful load performs, so only the final one can observe the cancellation.
		homePaths := configLoadTestHome(t)
		ctx := &cancelAfterChecksContext{Context: t.Context(), limit: 6}
		_, err := LoadForHomeContext(ctx, homePaths)
		assertCanceledStage(t, err, "load config")
	})

	t.Run("Should stop before the workspace profile overlay", func(t *testing.T) {
		t.Parallel()

		// The workspace-profile overlay is read after the workspace MCP sidecar, so it needs its
		// own checkpoint. The fixture writes a malformed overlay on purpose: without the
		// checkpoint the canceled load reads it and reports the parse error instead of the
		// cancellation. The limit counts the checkpoints the load performs before it reaches
		// that one, including the workspace .env read that precedes every layer.
		homePaths := configLoadTestHome(t)
		workspaceRoot := filepath.Join(t.TempDir(), "workspace")
		writeFile(t, workspaceConfigFile(workspaceRoot), "[subagents]\nresult_max_chars = 30000\n")
		writeFile(t, workspaceProfileConfigFile(workspaceRoot, "pv1"), "[skills\ndisabled_skills = [\n")
		ctx := &cancelAfterChecksContext{Context: t.Context(), limit: 10}
		_, err := LoadForHomeContext(
			ctx,
			homePaths,
			WithWorkspaceRoot(workspaceRoot),
			WithProfile("pv1"),
		)
		assertCanceledStage(t, err, "load workspace profile config")
	})

	t.Run("Should read the workspace profile overlay when the context is live", func(t *testing.T) {
		t.Parallel()

		// The companion of the cancellation case: it proves the fixture sits on the path the
		// loader reads, so the cancellation case is not vacuous.
		homePaths := configLoadTestHome(t)
		workspaceRoot := filepath.Join(t.TempDir(), "workspace")
		writeFile(t, workspaceConfigFile(workspaceRoot), "[subagents]\nresult_max_chars = 30000\n")
		writeFile(
			t,
			workspaceProfileConfigFile(workspaceRoot, "pv1"),
			"[skills]\ndisabled_skills = [\"profile-only\"]\n",
		)
		cfg, err := LoadForHomeContext(
			t.Context(),
			homePaths,
			WithWorkspaceRoot(workspaceRoot),
			WithProfile("pv1"),
		)
		if err != nil {
			t.Fatalf("LoadForHomeContext(live) error = %v", err)
		}
		if got, want := cfg.Skills.DisabledSkills, []string{"profile-only"}; !slices.Equal(got, want) {
			t.Fatalf("LoadForHomeContext(live).Skills.DisabledSkills = %#v, want %#v", got, want)
		}
	})

	t.Run("Should still load when the context is live", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		cfg, err := LoadForHomeContext(t.Context(), homePaths)
		if err != nil {
			t.Fatalf("LoadForHomeContext() error = %v", err)
		}
		if cfg.Defaults.Agent != DefaultAgentName {
			t.Fatalf("LoadForHomeContext().Defaults.Agent = %q, want %q", cfg.Defaults.Agent, DefaultAgentName)
		}
	})
}

// assertCanceledStage asserts that a canceled load reports the stage it stopped at while keeping
// the cancellation matchable with errors.Is, so wrapping cannot hide the caller's cancellation.
func assertCanceledStage(t *testing.T, err error, stage string) {
	t.Helper()

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("LoadForHomeContext(canceled) error = %v, want context.Canceled", err)
	}
	if got := err.Error(); !strings.Contains(got, stage) {
		t.Fatalf("LoadForHomeContext(canceled) error = %v, want the %q stage", got, stage)
	}
}

// cancelAfterChecksContext reports cancellation once the loader has observed the context at least
// limit times, so a test can pin which layer boundary observes the cancellation.
type cancelAfterChecksContext struct {
	context.Context
	mu     sync.Mutex
	checks int
	limit  int
}

func (c *cancelAfterChecksContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.checks++
	if c.checks >= c.limit {
		return context.Canceled
	}
	return nil
}

func configLoadTestHome(t *testing.T) HomePaths {
	t.Helper()

	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", home, err)
	}
	homePaths, err := ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	return homePaths
}
