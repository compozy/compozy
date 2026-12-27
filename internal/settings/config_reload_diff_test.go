package settings

import (
	"slices"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

// TestLiveReloadPathsKeepsRealGlobalChanges covers the live classification of the changed
// paths a restart-required reload may still take.
//
// Invariant: a genuine global change keeps its own live rule, a materialized default is not
// a change, and a level-only log edit never asks the operator to restart.
// Owner: Settings config-apply reload diff; canonical suite: config_reload_diff_test.go.
func TestLiveReloadPathsKeepsRealGlobalChanges(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a real global runtime MCP change live", func(t *testing.T) {
		t.Parallel()
		current := compozyconfig.Config{}
		current.Providers = map[string]compozyconfig.ProviderConfig{
			"claude": {RuntimeMCP: "load"},
		}
		desired := compozyconfig.Config{}
		desired.Providers = map[string]compozyconfig.ProviderConfig{
			"claude": {RuntimeMCP: "off"},
		}
		changed := globalChangedPaths(&current, &desired)
		if !slices.Contains(changed, "providers.claude.runtime_mcp") {
			t.Fatalf("globalChangedPaths() = %v, want the runtime MCP change", changed)
		}
		live := liveReloadPaths(changed)
		if !slices.Contains(live, "providers.claude.runtime_mcp") {
			t.Fatalf("liveReloadPaths() = %v, want the runtime MCP change live", live)
		}
	})

	t.Run("Should not report a materialized runtime MCP default as a change", func(t *testing.T) {
		t.Parallel()
		current := compozyconfig.Config{}
		current.Providers = map[string]compozyconfig.ProviderConfig{
			"claude": {},
		}
		desired := compozyconfig.Config{}
		desired.Providers = map[string]compozyconfig.ProviderConfig{
			"claude": {RuntimeMCP: "load"},
		}
		changed := globalChangedPaths(&current, &desired)
		if slices.Contains(changed, "providers.claude.runtime_mcp") {
			t.Fatalf("globalChangedPaths() = %v, want no runtime MCP change", changed)
		}
	})

	t.Run("Should keep a level-only log edit live without a restart", func(t *testing.T) {
		t.Parallel()
		current := compozyconfig.Config{}
		current.Log = compozyconfig.LogConfig{Level: "info"}
		desired := compozyconfig.Config{}
		desired.Log = compozyconfig.LogConfig{Level: "debug"}
		changed := reloadChangedPaths(&current, &desired)
		if !slices.Contains(changed, "log.level") {
			t.Fatalf("reloadChangedPaths() = %v, want the log level", changed)
		}
		if slices.Contains(changed, "log.*") {
			t.Fatalf("reloadChangedPaths() = %v, want no wildcard log path", changed)
		}
		rule, err := lifecycle.ClassifyPath("log.level")
		if err != nil || rule.Lifecycle != lifecycle.Live {
			t.Fatalf("log.level rule = %v, %v, want live", rule, err)
		}
		if pending := pendingRestartPaths(changed); len(pending) != 0 {
			t.Fatalf("pendingRestartPaths() = %v, want none", pending)
		}
	})
}
