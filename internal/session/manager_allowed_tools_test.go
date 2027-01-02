package session

import (
	"errors"
	"slices"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestAllowedToolsOverridePolicyHelpers(t *testing.T) {
	t.Parallel()
	t.Run("Should expand an instance tool pattern only inside the supplied ceiling", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{}
		allowed, err := manager.DelegationTools(compozyconfig.ResolvedAgent{
			Tools: []string{"ext__swarm__*"}, DenyTools: []string{"ext__swarm__stop"},
		}, []string{"ext__swarm__read", "ext__swarm__stop", "ext__other__read"})
		if err != nil || !slices.Equal(allowed, []string{"ext__swarm__read"}) {
			t.Fatalf("extension policy: %v %v", allowed, err)
		}
	})
	t.Run("Should preserve a resumed child list without a router grant [UT-051]", func(t *testing.T) {
		t.Parallel()
		policy := toolspkg.DefaultPolicyInputs()
		universe := []toolspkg.ToolID{toolspkg.ToolIDToolInfo, toolspkg.ToolIDToolCall, toolspkg.ToolIDToolList}
		spec := sessionStartSpec{
			sessionID:   "child",
			startAction: sessionStartActionResume,
			sessionType: SessionTypeUser,
			lineage: &store.SessionLineage{
				ParentSessionID: "parent",
				RootSessionID:   "parent",
				SpawnDepth:      1,
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
					MaterializedTools: true,
					Tools:             []string{toolspkg.ToolIDToolInfo.String()},
				}),
			},
		}
		if err := spec.materializeRootDelegationPolicy(
			compozyconfig.AgentDef{},
			compozyconfig.ResolvedAgent{SessionMCP: true},
			toolspkg.ToolsetCatalog{},
			universe,
		); err != nil {
			t.Fatal(err)
		}
		policy.Session.Enforced = true
		for _, id := range spec.lineage.PermissionPolicy.Thaw().Tools {
			policy.Session.Tools = append(policy.Session.Tools, toolspkg.ToolID(id))
		}
		if !slices.Equal(policy.Session.Tools, []toolspkg.ToolID{toolspkg.ToolIDToolInfo}) {
			t.Fatalf("resume changed the stored list: %v", policy.Session.Tools)
		}
		evaluator, err := toolspkg.NewEffectivePolicyEvaluator(policy, toolspkg.ToolsetCatalog{}, universe)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range universe {
			router := id == toolspkg.ToolIDToolCall
			descriptor := toolspkg.Descriptor{
				ID:               id,
				ToolPresentation: toolspkg.NewToolPresentation(id.String(), "", ""),
				Description:      "Session policy fixture",
				InputSchema:      []byte(`{"type":"object"}`),
				Backend: toolspkg.BackendRef{
					Kind:       toolspkg.BackendNativeGo,
					NativeName: strings.TrimPrefix(id.String(), "compozy__"),
				},
				Source:     toolspkg.BuiltinSource(),
				Visibility: toolspkg.VisibilityModel,
				ReadOnly:   !router,
				OpenWorld:  router,
				Risk:       toolspkg.RiskRead,
			}
			if router {
				descriptor.Risk = toolspkg.RiskOpenWorld
			}
			decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
			if err != nil || decision.Callable != (id != toolspkg.ToolIDToolList) {
				t.Fatalf("%s decision = %+v, %v", id, decision, err)
			}
		}
	})

	catalog, err := toolspkg.NewToolsetCatalog(toolspkg.Toolset{
		ID:    toolspkg.ToolsetIDLoops,
		Tools: []string{"compozy__loop_*"},
	})
	if err != nil {
		t.Fatalf("NewToolsetCatalog() error = %v", err)
	}

	t.Run("Should accept unrestricted agent profiles", func(t *testing.T) {
		t.Parallel()

		err := validateAllowedToolsOverrideSubset(compozyconfig.ResolvedAgent{}, []string{
			toolspkg.ToolIDLoopStatus.String(),
		}, catalog)
		if err != nil {
			t.Fatalf("validateAllowedToolsOverrideSubset(unrestricted) error = %v", err)
		}
	})

	t.Run("Should accept wildcard agent profile matches", func(t *testing.T) {
		t.Parallel()

		err := validateAllowedToolsOverrideSubset(compozyconfig.ResolvedAgent{
			Tools: []string{"compozy__loop_*"},
		}, []string{
			toolspkg.ToolIDLoopStatus.String(),
		}, catalog)
		if err != nil {
			t.Fatalf("validateAllowedToolsOverrideSubset(wildcard) error = %v", err)
		}
	})

	t.Run("Should reject tools denied by the agent profile", func(t *testing.T) {
		t.Parallel()

		err := validateAllowedToolsOverrideSubset(compozyconfig.ResolvedAgent{
			DenyTools: []string{"compozy__loop_*"},
		}, []string{
			toolspkg.ToolIDLoopStatus.String(),
		}, catalog)
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("validateAllowedToolsOverrideSubset(denied) error = %v, want %v", err, ErrValidation)
		}
		if !strings.Contains(err.Error(), "denied by agent profile") {
			t.Fatalf("validateAllowedToolsOverrideSubset(denied) error = %v, want denied message", err)
		}
	})

	t.Run("Should accept members of toolset-only profiles", func(t *testing.T) {
		t.Parallel()

		err := validateAllowedToolsOverrideSubset(compozyconfig.ResolvedAgent{
			Toolsets: []string{toolspkg.ToolsetIDLoops.String()},
		}, []string{
			toolspkg.ToolIDLoopStatus.String(),
		}, catalog)
		if err != nil {
			t.Fatalf("validateAllowedToolsOverrideSubset(toolset member) error = %v", err)
		}
	})

	t.Run("Should reject nonmembers of toolset-only profiles", func(t *testing.T) {
		t.Parallel()

		err := validateAllowedToolsOverrideSubset(compozyconfig.ResolvedAgent{
			Toolsets: []string{toolspkg.ToolsetIDLoops.String()},
		}, []string{
			toolspkg.ToolIDSessionList.String(),
		}, catalog)
		if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "widens agent profile") {
			t.Fatalf("validateAllowedToolsOverrideSubset(toolset nonmember) error = %v, want widening validation", err)
		}
	})

	t.Run("Should start with no delegated tools for retired gateway and coordination toolsets", func(t *testing.T) {
		t.Parallel()
		delegated, err := concreteDelegationTools(compozyconfig.ResolvedAgent{
			Toolsets: []string{"compozy__gateway", "compozy__coordination"},
		}, catalog, []toolspkg.ToolID{toolspkg.ToolIDSessionList})
		if err != nil || len(delegated) != 0 {
			t.Fatalf("delegated tools = %v, %v, want empty list and no error", delegated, err)
		}
	})

	t.Run("Should reject invalid agent toolsets", func(t *testing.T) {
		t.Parallel()

		err := validateAllowedToolsOverrideSubset(compozyconfig.ResolvedAgent{
			Toolsets: []string{"Bad"},
		}, []string{
			toolspkg.ToolIDLoopStatus.String(),
		}, catalog)
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("validateAllowedToolsOverrideSubset(invalid toolset) error = %v, want %v", err, ErrValidation)
		}
		if !strings.Contains(err.Error(), "agent toolsets[0]") {
			t.Fatalf("validateAllowedToolsOverrideSubset(invalid toolset) error = %v, want indexed message", err)
		}
	})

	t.Run("Should reject blank requested tools", func(t *testing.T) {
		t.Parallel()

		_, _, err := normalizeAllowedToolsOverride([]string{" "})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("normalizeAllowedToolsOverride(blank) error = %v, want %v", err, ErrValidation)
		}
		if !strings.Contains(err.Error(), "allowed_tools[0]") {
			t.Fatalf("normalizeAllowedToolsOverride(blank) error = %v, want indexed message", err)
		}
	})

	t.Run("Should merge internal deny patterns without removing status", func(t *testing.T) {
		t.Parallel()

		spec := sessionStartSpec{deniedToolsOverride: []string{
			toolspkg.ToolIDLoopPause.String(),
			toolspkg.ToolIDLoopCancel.String(),
			toolspkg.ToolIDLoopPause.String(),
		}}
		resolved := compozyconfig.ResolvedAgent{DenyTools: []string{"compozy__config_*"}}
		if err := spec.applyDeniedToolsOverride(&resolved); err != nil {
			t.Fatalf("applyDeniedToolsOverride() error = %v", err)
		}
		want := []string{
			"compozy__config_*",
			toolspkg.ToolIDLoopCancel.String(),
			toolspkg.ToolIDLoopPause.String(),
		}
		if !slices.Equal(resolved.DenyTools, want) {
			t.Fatalf("resolved.DenyTools = %#v, want %#v", resolved.DenyTools, want)
		}
		if slices.Contains(resolved.DenyTools, toolspkg.ToolIDLoopStatus.String()) {
			t.Fatalf("resolved.DenyTools = %#v, status must remain available", resolved.DenyTools)
		}
	})
	t.Run("Should retain explicit retired tool restrictions without translation", func(t *testing.T) {
		t.Parallel()
		spec := sessionStartSpec{
			sessionID:            "retired-tools-session",
			allowedToolsOverride: []string{"compozy__memory_list"},
		}
		resolved := compozyconfig.ResolvedAgent{}
		if err := spec.applyAllowedToolsOverride(&resolved, catalog); err != nil {
			t.Fatal(err)
		}
		if !resolved.ToolPolicyEnforced || !slices.Equal(resolved.Tools, []string{"compozy__memory_list"}) ||
			spec.lineage == nil ||
			!slices.Equal(spec.lineage.PermissionPolicy.Thaw().Tools, []string{"compozy__memory_list"}) {
			t.Fatalf("retired override lost restriction: %#v, %#v", resolved, spec.lineage)
		}
		if err := validateAllowedToolsOverrideSubset(
			resolved,
			[]string{toolspkg.ToolIDLoopStatus.String()},
			catalog,
		); !errors.Is(
			err,
			ErrValidation,
		) {
			t.Fatalf("retired-only restriction widened: %v", err)
		}
		// Delegation ceilings retain exact policy atoms; the tool registry owns availability.
		ids, err := concreteDelegationTools(resolved, catalog, []toolspkg.ToolID{toolspkg.ToolIDLoopStatus})
		if err != nil || !slices.Equal(ids, []string{"compozy__memory_list"}) {
			t.Fatalf("concreteDelegationTools() = %#v, %v", ids, err)
		}
	})
}

func TestSessionCanRedirectShellWaits(t *testing.T) {
	t.Parallel()
	catalog, err := toolspkg.NewToolsetCatalog(toolspkg.Toolset{
		ID:    toolspkg.ToolsetIDSessions,
		Tools: []string{toolspkg.ToolIDMonitorCreate.String()},
	})
	if err != nil {
		t.Fatalf("NewToolsetCatalog() error = %v", err)
	}
	universe := []toolspkg.ToolID{toolspkg.ToolIDTerminalExec, toolspkg.ToolIDMonitorCreate}
	both := []string{toolspkg.ToolIDTerminalExec.String(), toolspkg.ToolIDMonitorCreate.String()}

	cases := map[string]struct {
		spec     sessionStartSpec
		resolved compozyconfig.ResolvedAgent
		want     bool
	}{
		"Should guard an unrestricted agent": {
			resolved: compozyconfig.ResolvedAgent{SessionMCP: true},
			want:     true,
		},
		"Should guard an allowlist naming both tools": {
			resolved: compozyconfig.ResolvedAgent{SessionMCP: true, ToolPolicyEnforced: true, Tools: both},
			want:     true,
		},
		"Should skip an agent denied the monitor": {
			resolved: compozyconfig.ResolvedAgent{
				SessionMCP: true,
				DenyTools:  []string{toolspkg.ToolIDMonitorCreate.String()},
			},
		},
		"Should skip an allowlist without the terminal": {
			resolved: compozyconfig.ResolvedAgent{
				SessionMCP: true,
				Toolsets:   []string{toolspkg.ToolsetIDSessions.String()},
			},
		},
		"Should skip a spawned child narrowed below the wait tools": {
			spec: sessionStartSpec{sessionID: "child", lineage: &store.SessionLineage{
				ParentSessionID: "parent", RootSessionID: "parent", SpawnDepth: 1,
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{Tools: both[:1]}),
			}},
			resolved: compozyconfig.ResolvedAgent{SessionMCP: true},
		},
		"Should skip a provider without session MCP": {
			resolved: compozyconfig.ResolvedAgent{},
		},
		"Should skip the Pi harness": {
			resolved: compozyconfig.ResolvedAgent{SessionMCP: true, Harness: compozyconfig.ProviderHarnessPiACP},
		},
		"Should skip a verdict-only session": {
			spec:     sessionStartSpec{runtimeMode: RuntimeModeVerdictOnly},
			resolved: compozyconfig.ResolvedAgent{SessionMCP: true},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			manager := &Manager{
				hostedMCP:      &recordingHostedMCPLauncher{},
				toolsetCatalog: catalog,
				toolUniverse:   universe,
			}
			spec := tc.spec
			if got := manager.sessionCanRedirectShellWaits(&spec, tc.resolved); got != tc.want {
				t.Fatalf("sessionCanRedirectShellWaits() = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("Should skip a session without a hosted MCP launcher", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{toolsetCatalog: catalog, toolUniverse: universe}
		resolved := compozyconfig.ResolvedAgent{SessionMCP: true}
		if manager.sessionCanRedirectShellWaits(&sessionStartSpec{}, resolved) {
			t.Fatal("sessionCanRedirectShellWaits() = true, want false")
		}
	})
}
