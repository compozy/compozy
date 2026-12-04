package session

import (
	"errors"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// UT-160: an isolated verdict session must be able to run an agent that
// declares tools.
//
// The session manager treats hosted MCP as required when the resolved agent
// declares tools or toolsets and rejects the verdict-only runtime with
// ErrHostedMCPUnavailable. Deny-all permissions do not clear those lists, so a
// tool-enabled agent could never judge.
func TestVerdictOnlySessionRunsToolEnabledAgent(t *testing.T) {
	t.Parallel()

	t.Run("Should judge with an agent that declares tools", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		addToolEnabledAgentToHarness(t, h, compozyconfig.AgentDef{
			Name:     "tooled-judge",
			Provider: "claude",
			Prompt:   "You are a coding assistant.",
			Tools:    []string{toolspkg.ToolIDTaskRunClaimNext.String()},
		})

		created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:   "tooled-judge",
			Name:        "verdict-tooled",
			Workspace:   h.workspaceID,
			RuntimeMode: RuntimeModeVerdictOnly,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v, want a verdict-only session for a tool-enabled agent", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), created.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})
		if created.AgentName != "tooled-judge" {
			t.Fatalf("created.AgentName = %q, want %q", created.AgentName, "tooled-judge")
		}
	})

	t.Run("Should keep the runtime of the tool-enabled judge", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		addToolEnabledAgentToHarness(t, h, compozyconfig.AgentDef{
			Name:            "tooled-judge",
			Provider:        "claude",
			Model:           "test-model",
			ReasoningEffort: "medium",
			Prompt:          "You are a coding assistant.",
			Tools:           []string{toolspkg.ToolIDTaskRunClaimNext.String()},
		})

		created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:   "tooled-judge",
			Name:        "verdict-tooled-runtime",
			Workspace:   h.workspaceID,
			RuntimeMode: RuntimeModeVerdictOnly,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), created.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop() error = %v", stopErr)
			}
		})
		if created.AgentName != "tooled-judge" {
			t.Fatalf("created.AgentName = %q, want %q", created.AgentName, "tooled-judge")
		}
		// The tool-free copy keeps the runtime of the agent it replaces, so the
		// judge does not silently run on a different provider, model or effort.
		if created.Provider != "claude" {
			t.Fatalf("created.Provider = %q, want %q", created.Provider, "claude")
		}
		if created.Model != "test-model" {
			t.Fatalf("created.Model = %q, want %q", created.Model, "test-model")
		}
		if created.ReasoningEffort != "medium" {
			t.Fatalf("created.ReasoningEffort = %q, want %q", created.ReasoningEffort, "medium")
		}
	})
}

// addToolEnabledAgentToHarness registers an agent that declares tools in the
// harness workspace, so a verdict-only session resolves it.
func addToolEnabledAgentToHarness(t *testing.T, h *harness, agent compozyconfig.AgentDef) {
	t.Helper()

	h.resolver.mu.Lock()
	resolved, ok := h.resolver.byRef[h.workspaceID]
	if !ok {
		h.resolver.mu.Unlock()
		t.Fatalf("harness workspace %q is not registered", h.workspaceID)
	}
	cloned := cloneResolvedWorkspaceForTests(&resolved)
	cloned.Agents = append(cloned.Agents, agent)
	h.resolver.byRef[h.workspaceID] = cloned
	h.resolver.byRef[h.workspaceName] = cloned
	h.resolver.mu.Unlock()
}

// UT-160: the tool-free copy keeps every runtime field and drops only the
// tool declarations.
func TestVerdictOnlyAgentDefDropsToolsOnly(t *testing.T) {
	t.Parallel()

	agent := compozyconfig.AgentDef{
		Name:            "judge",
		Provider:        "claude",
		Model:           "test-model",
		ReasoningEffort: "medium",
		Prompt:          "You are a coding assistant.",
		Tools:           []string{toolspkg.ToolIDTaskRunClaimNext.String()},
		Toolsets:        []string{"sessions"},
		DenyTools:       []string{"terminal_exec"},
		MCPServers:      []compozyconfig.MCPServer{{Name: "extra"}},
	}

	toolFree := verdictOnlyAgentDef(agent)

	if len(toolFree.Tools) != 0 {
		t.Fatalf("verdictOnlyAgentDef().Tools = %v, want empty", toolFree.Tools)
	}
	if len(toolFree.Toolsets) != 0 {
		t.Fatalf("verdictOnlyAgentDef().Toolsets = %v, want empty", toolFree.Toolsets)
	}
	if len(toolFree.DenyTools) != 0 {
		t.Fatalf("verdictOnlyAgentDef().DenyTools = %v, want empty", toolFree.DenyTools)
	}
	if len(toolFree.MCPServers) != 0 {
		t.Fatalf("verdictOnlyAgentDef().MCPServers = %v, want empty", toolFree.MCPServers)
	}
	if toolFree.Permissions != string(compozyconfig.PermissionModeDenyAll) {
		t.Fatalf(
			"verdictOnlyAgentDef().Permissions = %q, want %q",
			toolFree.Permissions,
			compozyconfig.PermissionModeDenyAll,
		)
	}
	if toolFree.Provider != agent.Provider || toolFree.Model != agent.Model ||
		toolFree.ReasoningEffort != agent.ReasoningEffort || toolFree.Prompt != agent.Prompt {
		t.Fatalf("verdictOnlyAgentDef() = %#v, want the runtime of the original agent", toolFree)
	}
	if len(agent.Tools) == 0 || len(agent.Toolsets) == 0 {
		t.Fatal("verdictOnlyAgentDef() mutated the original agent definition")
	}
}
