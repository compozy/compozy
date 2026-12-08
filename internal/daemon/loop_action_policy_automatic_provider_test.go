package daemon

import (
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// UT-160: the verdict policy gate must not refuse a valid automatic-provider setup.
//
// The gate resolves the agent before the session manager starts. When neither
// the agent nor the project default names a provider, the resolution returns
// ErrAgentProviderRequired, and the gate used to fail the request there — so
// the session manager's automatic-provider fallback never ran and an isolated
// verdict could not judge even though a usable provider was available.
func TestResolveLoopSessionAgentDefersAutomaticProvider(t *testing.T) {
	t.Parallel()

	t.Run("Should accept an agent whose provider resolves automatically", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
		// No agent provider and no project default: the session manager resolves
		// the automatic provider when the session starts.
		agentDef := compozyconfig.AgentDef{
			Name:   "judge",
			Prompt: "Judge the evidence.",
		}

		resolved, err := resolveLoopSessionAgent(&cfg, agentDef, &session.CreateOpts{}, "judge")
		if err != nil {
			t.Fatalf("resolveLoopSessionAgent() error = %v, want the automatic provider to be deferred", err)
		}
		if resolved.Provider != "" {
			t.Fatalf("resolved.Provider = %q, want empty for an unresolved provider", resolved.Provider)
		}
	})

	t.Run("Should still refuse a provider the operator disabled", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
		cfg.Defaults.Provider = "mock"
		disabled := false
		cfg.Providers["mock"] = compozyconfig.ProviderConfig{Command: "mock-acp", Enabled: &disabled}
		agentDef := compozyconfig.AgentDef{
			Name:     "judge",
			Provider: "mock",
			Prompt:   "Judge the evidence.",
		}

		if _, err := resolveLoopSessionAgent(&cfg, agentDef, &session.CreateOpts{}, "judge"); err == nil {
			t.Fatal("resolveLoopSessionAgent() error = nil, want a disabled provider to be refused")
		}
	})

	t.Run("Should keep the resolved provider of a configured agent", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
		cfg.Defaults.Provider = "mock"
		cfg.Providers["mock"] = compozyconfig.ProviderConfig{Command: "mock-acp"}
		agentDef := compozyconfig.AgentDef{
			Name:     "judge",
			Provider: "mock",
			Prompt:   "Judge the evidence.",
		}

		resolved, err := resolveLoopSessionAgent(&cfg, agentDef, &session.CreateOpts{}, "judge")
		if err != nil {
			t.Fatalf("resolveLoopSessionAgent() error = %v", err)
		}
		if resolved.Provider != "mock" {
			t.Fatalf("resolved.Provider = %q, want %q", resolved.Provider, "mock")
		}
	})
}

// The gate must not clear a provider the caller requested explicitly.
func TestResolveLoopSessionAgentKeepsRequestedProvider(t *testing.T) {
	t.Parallel()

	cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
	cfg.Providers["mock"] = compozyconfig.ProviderConfig{Command: "mock-acp"}
	agentDef := compozyconfig.AgentDef{
		Name:   "judge",
		Prompt: "Judge the evidence.",
	}
	opts := session.CreateOpts{Provider: "mock"}

	resolved, err := resolveLoopSessionAgent(&cfg, agentDef, &opts, "judge")
	if err != nil {
		t.Fatalf("resolveLoopSessionAgent() error = %v", err)
	}
	if resolved.Provider != "mock" {
		t.Fatalf("resolved.Provider = %q, want %q", resolved.Provider, "mock")
	}
}

// The gate keeps narrowing the verdict envelope even when the provider is
// unresolved: the verdict-only runtime and deny-all permissions still apply.
func TestVerdictGateKeepsEnvelopeWithoutResolvedProvider(t *testing.T) {
	t.Parallel()

	cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
	resolved := workspacepkg.ResolvedWorkspace{
		ID:          "ws-loop",
		RootDir:     t.TempDir(),
		WorkspaceID: "ws-loop",
		Config:      cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:   "judge",
			Prompt: "Judge the evidence.",
		}},
	}
	gate := &loopSessionPolicyGate{
		workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
		},
	}
	opts := session.CreateOpts{Workspace: "ws-loop"}

	if _, err := gate.applyResolved(t.Context(), &opts, "judge", nil); err != nil {
		t.Fatalf("applyResolved() error = %v, want the automatic provider to be deferred", err)
	}
	if opts.Provider != "" {
		t.Fatalf("opts.Provider = %q, want empty for an unresolved provider", opts.Provider)
	}
}

// UT-160: deferring the provider must not drop the requested runtime.
//
// An unresolved agent carries no runtime of its own. The gate used to
// overwrite the requested model and effort with the empty ones, so the
// session manager selected a provider without those choices and the judge
// silently ran with different settings.
func TestVerdictGateKeepsRequestedRuntimeWithoutResolvedProvider(t *testing.T) {
	t.Parallel()

	cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
	resolved := workspacepkg.ResolvedWorkspace{
		ID:          "ws-loop",
		RootDir:     t.TempDir(),
		WorkspaceID: "ws-loop",
		Config:      cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:   "judge",
			Prompt: "Judge the evidence.",
		}},
	}
	gate := &loopSessionPolicyGate{
		workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
		},
	}
	opts := session.CreateOpts{
		Workspace:       "ws-loop",
		Model:           "judge-model",
		ReasoningEffort: "high",
	}

	if _, err := gate.applyResolved(t.Context(), &opts, "judge", nil); err != nil {
		t.Fatalf("applyResolved() error = %v", err)
	}
	if opts.Model != "judge-model" {
		t.Fatalf("opts.Model = %q, want the requested model to survive", opts.Model)
	}
	if opts.ReasoningEffort != "high" {
		t.Fatalf("opts.ReasoningEffort = %q, want the requested effort to survive", opts.ReasoningEffort)
	}
}
