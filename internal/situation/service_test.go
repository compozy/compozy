package situation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestRenderPromptPreservesSectionOrderAndOmitsUnavailableSections(t *testing.T) {
	t.Parallel()

	payload := contract.AgentContextPayload{
		Self: contract.AgentIdentityPayload{
			SessionID: "sess-1",
			AgentName: "coder",
			Provider:  "codex",
		},
		Workspace: contract.AgentWorkspacePayload{
			ID:      "ws-1",
			Name:    "compozy",
			RootDir: "/work/compozy",
		},
		Session: contract.AgentSessionPayload{
			ID:        "sess-1",
			Type:      session.SessionTypeUser,
			State:     session.StateActive,
			CreatedAt: fixedTime(),
			UpdatedAt: fixedTime(),
		},
		Capabilities: contract.AgentCapabilitySectionPayload{
			Section: contract.AgentContextSectionMetaPayload{Limit: 2},
		},
		Limits: contract.AgentLimitsPayload{
			MaxChildren:              5,
			MaxSpawnDepth:            1,
			MaxActiveExecutionLeases: 16,
			ContextSectionLimit:      2,
		},
		Provenance: contract.AgentContextProvenancePayload{
			GeneratedAt: fixedTime(),
			Source:      ProvenanceSource,
		},
	}

	rendered, err := RenderPrompt(&payload)
	if err != nil {
		t.Fatalf("RenderPrompt() error = %v", err)
	}

	wantOrder := []string{
		`"self"`,
		`"workspace"`,
		`"session"`,
		`"capabilities"`,
		"\n  \"limits\"",
		`"provenance"`,
	}
	assertOrder(t, rendered, wantOrder)
	for _, omitted := range []string{`"task"`, `"loop_execution"`} {
		if strings.Contains(rendered, omitted) {
			t.Fatalf("RenderPrompt() included unavailable section %s: %s", omitted, rendered)
		}
	}
}

func TestRenderPromptProvenanceCacheStability(t *testing.T) {
	t.Parallel()

	t.Run("Should omit generated_at from prompt while preserving context payload provenance", func(t *testing.T) {
		t.Parallel()

		service := NewService(Deps{Now: fixedNow})
		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID:           "sess-1",
			AgentName:    "coder",
			Provider:     "codex",
			Type:         session.SessionTypeUser,
			State:        session.StateActive,
			ACPSessionID: "acp-1",
			CreatedAt:    fixedTime(),
			UpdatedAt:    fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		if got, want := payload.Provenance.GeneratedAt, fixedTime(); !got.Equal(want) {
			t.Fatalf("Provenance.GeneratedAt = %s, want %s", got, want)
		}
		if got, want := payload.Provenance.Source, ProvenanceSource; got != want {
			t.Fatalf("Provenance.Source = %q, want %q", got, want)
		}

		rendered, err := RenderPrompt(&payload)
		if err != nil {
			t.Fatalf("RenderPrompt() error = %v", err)
		}
		if strings.Contains(rendered, "generated_at") {
			t.Fatalf("RenderPrompt() = %s, want no generated_at", rendered)
		}
		if !strings.Contains(rendered, `"source":"daemon.situation"`) {
			t.Fatalf("RenderPrompt() = %s, want provenance source", rendered)
		}

		payload.Provenance.GeneratedAt = fixedTime().Add(time.Hour)
		renderedLater, err := RenderPrompt(&payload)
		if err != nil {
			t.Fatalf("RenderPrompt(later generated_at) error = %v", err)
		}
		if renderedLater != rendered {
			t.Fatalf(
				"RenderPrompt() changed after generated_at-only change\nbefore: %s\nafter:  %s",
				rendered,
				renderedLater,
			)
		}
	})
}

// Invariant: the clock section carries the user's zone, offset, and local time beside UTC session
// timestamps, falls back to UTC for an unloadable zone, renders after provenance, and is absent
// without a zone source. Owning layer: situation service and prompt renderer.
func TestContextForSessionReportsUserClock(t *testing.T) {
	t.Parallel()

	info := &session.Info{
		ID: "sess-1", AgentName: "coder", Provider: "codex", Type: session.SessionTypeUser,
		State: session.StateActive, CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
	}
	contextFor := func(t *testing.T, timezone func() string) contract.AgentContextPayload {
		t.Helper()
		payload, err := NewService(Deps{Now: fixedNow, Timezone: timezone}).ContextForSession(t.Context(), info)
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		return payload
	}

	t.Run("Should report the user zone and local time while keeping UTC timestamps", func(t *testing.T) {
		t.Parallel()

		payload := contextFor(t, func() string { return "America/Sao_Paulo" })
		want := contract.AgentClockPayload{
			Timezone: "America/Sao_Paulo", UTCOffset: "-03:00", Now: "2026-04-26T09:00:00-03:00",
		}
		if payload.Clock == nil || *payload.Clock != want {
			t.Fatalf("Clock = %#v, want %#v", payload.Clock, want)
		}
		if payload.Session.CreatedAt.Location() != time.UTC {
			t.Fatalf("Session.CreatedAt = %s, want UTC", payload.Session.CreatedAt)
		}
		rendered, err := RenderPrompt(&payload)
		if err != nil {
			t.Fatalf("RenderPrompt() error = %v", err)
		}
		assertOrder(t, rendered, []string{`"provenance"`, `"clock": {"timezone":"America/Sao_Paulo"`})
	})

	t.Run("Should fall back to UTC for an unloadable zone", func(t *testing.T) {
		t.Parallel()

		payload := contextFor(t, func() string { return "Mars/Olympus" })
		want := contract.AgentClockPayload{Timezone: "UTC", UTCOffset: "+00:00", Now: "2026-04-26T12:00:00Z"}
		if payload.Clock == nil || *payload.Clock != want {
			t.Fatalf("Clock = %#v, want %#v", payload.Clock, want)
		}
	})

	t.Run("Should omit the clock without a zone source", func(t *testing.T) {
		t.Parallel()

		payload := contextFor(t, nil)
		if payload.Clock != nil {
			t.Fatalf("Clock = %#v, want nil", payload.Clock)
		}
		rendered, err := RenderPrompt(&payload)
		if err != nil {
			t.Fatalf("RenderPrompt() error = %v", err)
		}
		if strings.Contains(rendered, `"clock"`) {
			t.Fatalf("RenderPrompt() = %s, want no clock section", rendered)
		}
	})
}

func TestContextForSessionRuntimeIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should prefer the bound model over agent defaults and pending selection", func(t *testing.T) {
		t.Parallel()

		service := NewService(Deps{
			Now: fixedNow,
			AgentResolver: agentResolverFunc(
				func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					return compozyconfig.AgentDef{Name: "coder", Provider: "codex", Model: "default-model"}, nil
				},
			),
		})
		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID:        "sess-1",
			AgentName: "coder",
			Provider:  "codex",
			Model:     "bound-model",
			SelectedRuntime: &session.RuntimeSelection{
				Provider: "claude",
				Model:    "next-model",
			},
			State:     session.StateActive,
			CreatedAt: fixedTime(),
			UpdatedAt: fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		if got, want := payload.Self.Model, "bound-model"; got != want {
			t.Fatalf("Self.Model = %q, want %q", got, want)
		}
		if got, want := payload.Self.Provider, "codex"; got != want {
			t.Fatalf("Self.Provider = %q, want %q", got, want)
		}
	})

	t.Run("Should report the startup runtime over the agent definition defaults", func(t *testing.T) {
		t.Parallel()

		service := NewService(Deps{
			Now: fixedNow,
			AgentResolver: agentResolverFunc(
				func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					return compozyconfig.AgentDef{Name: "general", Provider: "claude", Model: "claude-opus-5-5"}, nil
				},
			),
		})
		payload, err := service.ContextForStartup(
			t.Context(),
			session.StartupPromptContext{
				SessionID: "sess-1", AgentName: "general", Provider: "codex", Model: "gpt-6-astra",
				SessionType: session.SessionTypeUser,
			},
			compozyconfig.AgentDef{Name: "general", Provider: "claude", Model: "claude-opus-5-5"},
			nil,
		)
		if err != nil {
			t.Fatalf("ContextForStartup() error = %v", err)
		}
		if payload.Self.Provider != "codex" || payload.Self.Model != "gpt-6-astra" {
			t.Fatalf("Self = %#v, want the codex runtime the startup prompt is built for", payload.Self)
		}
	})
}

func TestContextReportsEnforcedSpawnBudget(t *testing.T) {
	t.Parallel()

	sessionInfo := func(sessionType session.Type, lineage *store.SessionLineage) *session.Info {
		return &session.Info{
			ID: "sess-1", AgentName: "coder", Provider: "codex", Type: sessionType, Lineage: lineage,
			State: session.StateActive, CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
		}
	}
	tests := []struct {
		name             string
		info             *session.Info
		spawnMaxChildren int
		wantChildren     int
		wantActive       int
		wantDepth        int
		wantCanSpawn     bool
		wantReasonPart   string
	}{
		{
			name: "Should resolve an unset provenance budget to the enforced defaults",
			info: sessionInfo(session.SessionTypeUser, &store.SessionLineage{
				ParentSessionID: "sess-parent", RootSessionID: "sess-root", SpawnDepth: 2,
				Kind: store.LineageKindProvenance,
			}),
			wantChildren: store.DefaultSpawnMaxChildren,
			wantCanSpawn: true,
		},
		{
			name: "Should resolve an unset provenance budget to the configured session.spawn.max_children",
			info: sessionInfo(session.SessionTypeUser, &store.SessionLineage{
				ParentSessionID: "sess-parent", RootSessionID: "sess-root", SpawnDepth: 2,
				Kind: store.LineageKindProvenance,
			}),
			spawnMaxChildren: 10,
			wantChildren:     10,
			wantCanSpawn:     true,
		},
		{
			name: "Should report a coordinator budget from its lineage",
			info: sessionInfo(session.SessionTypeCoordinator, &store.SessionLineage{
				SpawnRole:   string(session.SessionTypeCoordinator),
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 3, MaxActivePerWorkspace: 4},
			}),
			wantChildren: 3,
			wantActive:   4,
			wantCanSpawn: true,
		},
		{
			name: "Should block governed spawns from a spawned child at the depth cap",
			info: sessionInfo(session.SessionTypeSpawned, &store.SessionLineage{
				ParentSessionID: "sess-parent", RootSessionID: "sess-parent", SpawnDepth: 1,
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 5, MaxDepth: 1, TTLSeconds: 3600},
			}),
			spawnMaxChildren: 10,
			wantChildren:     5,
			wantDepth:        1,
			wantCanSpawn:     false,
			wantReasonPart:   "compozy__subagent_delegate",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			payload, err := NewService(Deps{Now: fixedNow, SpawnMaxChildren: tt.spawnMaxChildren}).
				ContextForSession(t.Context(), tt.info)
			if err != nil {
				t.Fatalf("ContextForSession() error = %v", err)
			}
			limits := payload.Limits
			if limits.GovernedSpawnDepth != tt.wantDepth {
				t.Fatalf("Limits.GovernedSpawnDepth = %d, want %d", limits.GovernedSpawnDepth, tt.wantDepth)
			}
			if limits.MaxChildren != tt.wantChildren || limits.MaxSpawnDepth != store.DefaultSpawnMaxDepth ||
				limits.MaxActivePerWorkspace != tt.wantActive || limits.CanSpawnChildren != tt.wantCanSpawn {
				t.Fatalf("Limits = %#v, want max_children %d, depth %d, active %d, can_spawn %t",
					limits, tt.wantChildren, store.DefaultSpawnMaxDepth, tt.wantActive, tt.wantCanSpawn)
			}
			if !strings.Contains(limits.SpawnBlockedReason, tt.wantReasonPart) ||
				(tt.wantCanSpawn && limits.SpawnBlockedReason != "") {
				t.Fatalf(
					"Limits.SpawnBlockedReason = %q, want substring %q",
					limits.SpawnBlockedReason,
					tt.wantReasonPart,
				)
			}
			budget := payload.Session.Lineage.SpawnBudget
			if budget.MaxChildren != limits.MaxChildren || budget.MaxDepth != limits.MaxSpawnDepth {
				t.Fatalf("Session.Lineage.SpawnBudget = %#v, want the enforced limits %#v", budget, limits)
			}
			rendered, err := RenderPrompt(&payload)
			if err != nil {
				t.Fatalf("RenderPrompt() error = %v", err)
			}
			for _, unenforced := range []string{`"max_children":0`, `"max_depth":0`} {
				if strings.Contains(rendered, unenforced) {
					t.Fatalf("RenderPrompt() = %s, must not expose unenforced %s", rendered, unenforced)
				}
			}
		})
	}

	t.Run("Should prefer the engine's ancestor walk and never claim eligibility without it", func(t *testing.T) {
		t.Parallel()

		info := sessionInfo(session.SessionTypeSpawned, &store.SessionLineage{
			ParentSessionID: "sess-parent", SpawnBudget: store.SessionSpawnBudget{MaxDepth: 3},
		})
		resolved := session.ChildSpawnAllowance{
			Budget:        store.SessionSpawnBudget{MaxChildren: 5, MaxDepth: 3},
			GovernedDepth: 2,
			Allowed:       true,
		}
		tests := []struct {
			name        string
			resolver    spawnAllowanceResolverFunc
			wantDepth   int
			wantBlocked bool
			wantErr     error
		}{
			{
				name: "resolved",
				resolver: func(context.Context, *session.Info) (session.ChildSpawnAllowance, error) {
					return resolved, nil
				},
				wantDepth: 2,
			},
			{
				name: "fallback",
				resolver: func(context.Context, *session.Info) (session.ChildSpawnAllowance, error) {
					return session.ChildSpawnAllowance{}, errors.New("ancestor lookup failed")
				},
				wantDepth:   1,
				wantBlocked: true,
			},
			{
				name: "canceled",
				resolver: func(context.Context, *session.Info) (session.ChildSpawnAllowance, error) {
					return session.ChildSpawnAllowance{}, context.Canceled
				},
				wantErr: context.Canceled,
			},
		}
		for _, tt := range tests {
			payload, err := NewService(Deps{Now: fixedNow, SpawnAllowance: tt.resolver}).
				ContextForSession(t.Context(), info)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("%s: ContextForSession() error = %v, want %v", tt.name, err, tt.wantErr)
			}
			if tt.wantErr == nil && (payload.Limits.GovernedSpawnDepth != tt.wantDepth ||
				payload.Limits.CanSpawnChildren == tt.wantBlocked) {
				t.Fatalf("%s: Limits = %#v, want governed depth %d and blocked %t",
					tt.name, payload.Limits, tt.wantDepth, tt.wantBlocked)
			}
		}
	})

	t.Run("Should block governed spawns in a spawned child's startup context", func(t *testing.T) {
		t.Parallel()

		payload, err := NewService(Deps{Now: fixedNow}).ContextForStartup(
			t.Context(),
			session.StartupPromptContext{
				SessionID: "sess-child", AgentName: "coder", Provider: "codex",
				SessionType: session.SessionTypeSpawned,
				Lineage: &store.SessionLineage{
					ParentSessionID: "sess-parent", SpawnBudget: store.SessionSpawnBudget{MaxChildren: 5, MaxDepth: 1},
				},
			},
			compozyconfig.AgentDef{Name: "coder", Provider: "codex"},
			nil,
		)
		if err != nil {
			t.Fatalf("ContextForStartup() error = %v", err)
		}
		if payload.Limits.CanSpawnChildren || payload.Limits.SpawnBlockedReason == "" {
			t.Fatalf("Limits = %#v, want a blocked spawn with a reason", payload.Limits)
		}
	})
}

func TestContextForSessionBoundsListsAndIncludesLoopExecutionProvenance(t *testing.T) {
	t.Parallel()

	gen := int64(1)
	nodeID := "build"
	itemIndex := int64(0)
	priorExec := execution.Execution{
		ID:          "exec-0",
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: "ws-1",
		LoopRunID:   "lr-1",
		LoopName:    "delivery",
		Kind:        execution.KindWorker,
		Generation:  &gen,
		NodeID:      &nodeID,
		ItemIndex:   &itemIndex,
		Attempt:     1,
		MaxAttempts: 3,
		Status:      execution.StatusFailed,
		SessionID:   "sess-prior",
		QueuedAt:    fixedTime().Add(-5 * time.Minute),
		StartedAt:   fixedTime().Add(-4 * time.Minute),
		EndedAt:     fixedTime().Add(-2 * time.Minute),
		Error:       "prior attempt failed with compozy_claim_PRIOR_SECRET",
	}
	execRecord := execution.Execution{
		ID:             "exec-1",
		ProfileID:      store.DefaultProfileID,
		WorkspaceID:    "ws-1",
		LoopRunID:      "lr-1",
		LoopName:       "delivery",
		Kind:           execution.KindWorker,
		Generation:     &gen,
		NodeID:         &nodeID,
		ItemIndex:      &itemIndex,
		Attempt:        2,
		MaxAttempts:    3,
		Status:         execution.StatusRunning,
		ClaimedBy:      actor.Ref{Kind: actor.KindAgentSession, Ref: "sess-1"},
		ClaimTokenHash: "sha256:lease-hash",
		SessionID:      "sess-1",
		QueuedAt:       fixedTime(),
		StartedAt:      fixedTime().Add(time.Minute),
	}

	capLimit := 8
	service := NewService(Deps{
		Now:          fixedNow,
		SectionLimit: 2,
		WorkspaceResolver: workspaceResolverFunc(func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
			return workspacepkg.ResolvedWorkspace{
				ID: "ws-1", Name: "Compozy", RootDir: "/work/compozy",
				Config: compozyconfig.Config{
					Defaults: compozyconfig.DefaultsConfig{Provider: "codex"},
					Loops:    compozyconfig.LoopsConfig{MaxActiveExecutionsPerWorkspace: &capLimit},
				},
			}, nil
		}),
		AgentResolver: agentResolverFunc(func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
			return compozyconfig.AgentDef{
				Name:     "coder",
				Provider: "codex",
				Model:    "gpt-test",
				Capabilities: &compozyconfig.CapabilityCatalog{Capabilities: []compozyconfig.CapabilityDef{
					{ID: "build", Summary: "Build code"},
					{ID: "review", Summary: "Review code"},
				}},
			}, nil
		}),
		SkillRegistry: skillRegistryFunc(
			func(context.Context, *workspacepkg.ResolvedWorkspace) ([]*skillspkg.Skill, error) {
				return []*skillspkg.Skill{
					{Meta: skillspkg.SkillMeta{Name: "alpha", Description: "Alpha skill"}, Enabled: true},
					{Meta: skillspkg.SkillMeta{Name: "beta", Description: "Beta skill"}, Enabled: true},
				}, nil
			},
		),
		ExecutionStore: executionStoreStub{
			executions: []execution.Execution{priorExec, execRecord},
		},
	})

	payload, err := service.ContextForSession(t.Context(), &session.Info{
		ID:          "sess-1",
		ProfileID:   store.DefaultProfileID,
		Name:        "Coding Session",
		AgentName:   "coder",
		Provider:    "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/work/compozy",
		Type:        session.SessionTypeUser,
		Lineage: &store.SessionLineage{
			ParentSessionID: "sess-parent",
			RootSessionID:   "sess-root",
			SpawnDepth:      1,
			SpawnRole:       "worker",
			SpawnBudget:     store.SessionSpawnBudget{MaxChildren: 3},
		},
		State:     session.StateActive,
		CreatedAt: fixedTime(),
		UpdatedAt: fixedTime(),
	})
	if err != nil {
		t.Fatalf("ContextForSession() error = %v", err)
	}

	if got, want := payload.Self.Model, "gpt-test"; got != want {
		t.Fatalf("Self.Model = %q, want %q", got, want)
	}
	if payload.Session.Lineage == nil ||
		payload.Session.Lineage.ParentSessionID != "sess-parent" ||
		payload.Session.Lineage.RootSessionID != "sess-root" ||
		payload.Session.Lineage.SpawnDepth != 1 {
		t.Fatalf("Session.Lineage = %#v, want spawned lineage projection", payload.Session.Lineage)
	}
	if !payload.LoopExecution.Available || payload.LoopExecution.ExecutionID != "exec-1" {
		t.Fatalf("LoopExecution section = %#v, want exec-1", payload.LoopExecution)
	}
	if payload.LoopExecution.Lease == nil || payload.LoopExecution.Lease.ExecutionID != "exec-1" {
		t.Fatalf("LoopExecution lease = %#v, want exec-1", payload.LoopExecution.Lease)
	}
	if len(payload.ActiveExecutionLeases) != 1 || payload.ActiveExecutionLeases[0].ExecutionID != "exec-1" {
		t.Fatalf("ActiveExecutionLeases = %#v, want exec-1", payload.ActiveExecutionLeases)
	}
	if len(payload.LoopExecution.PriorAttempts) != 1 || payload.LoopExecution.PriorAttempts[0].ID != "exec-0" {
		t.Fatalf("LoopExecution.PriorAttempts = %#v, want exec-0", payload.LoopExecution.PriorAttempts)
	}
	if strings.Contains(payload.LoopExecution.PriorAttempts[0].Error, "PRIOR_SECRET") {
		t.Fatalf("PriorAttempts[0].Error leaked claim token: %q", payload.LoopExecution.PriorAttempts[0].Error)
	}
	if got := payload.Capabilities.Section; got.Limit != 2 || got.Returned != 2 || !got.Truncated {
		t.Fatalf("Capability section = %#v, want truncated limit 2", got)
	}
	if got, want := payload.Limits.MaxChildren, 3; got != want {
		t.Fatalf("Limits.MaxChildren = %d, want %d", got, want)
	}
	if got, want := payload.Limits.MaxActiveExecutionLeases, 8; got != want {
		t.Fatalf("Limits.MaxActiveExecutionLeases = %d, want %d", got, want)
	}
	if !payload.Limits.CanSpawnChildren {
		t.Fatalf("Limits.CanSpawnChildren = false, want true for a provenance-linked user session")
	}
	if got, want := payload.Provenance.Source, ProvenanceSource; got != want {
		t.Fatalf("Provenance.Source = %q, want %q", got, want)
	}

	rendered, err := RenderPrompt(&payload)
	if err != nil {
		t.Fatalf("RenderPrompt(context) error = %v", err)
	}
	assertOrder(t, rendered, []string{
		`"self"`,
		`"workspace"`,
		`"session"`,
		`"loop_execution"`,
		`"capabilities"`,
		"\n  \"limits\"",
		`"provenance"`,
	})
	if strings.Contains(rendered, `"task":`) {
		t.Fatalf("RenderPrompt() contained legacy task section: %s", rendered)
	}
	if strings.Contains(rendered, "PRIOR_SECRET") || strings.Contains(rendered, `"claim_token":`) {
		t.Fatalf("RenderPrompt() leaked raw claim token field: %s", rendered)
	}
}

func TestContextForSessionProfileLeakProbe(t *testing.T) {
	t.Parallel()
	t.Run("Should omit foreign-profile loop execution context", func(t *testing.T) {
		t.Parallel()
		testContextForSessionProfileLeakProbe(t)
	})
}

func testContextForSessionProfileLeakProbe(t *testing.T) {
	const foreignProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	ownedExec := execution.Execution{
		ID: "exec-owned", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
		LoopRunID: "lr-owned", LoopName: "owned-loop", Kind: execution.KindWorker,
		SessionID: "sess-1", Status: execution.StatusRunning,
	}
	foreignExec := execution.Execution{
		ID: "exec-foreign", ProfileID: foreignProfileID, WorkspaceID: "ws-1",
		LoopRunID: "lr-foreign", LoopName: "FOREIGN_PROFILE_SECRET", Kind: execution.KindWorker,
		SessionID: "sess-1", Status: execution.StatusRunning,
	}
	service := NewService(Deps{
		Now: fixedNow,
		WorkspaceResolver: workspaceResolverFunc(func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
			return workspacepkg.ResolvedWorkspace{
				ID: "ws-1", Name: "Compozy", RootDir: "/work/compozy",
			}, nil
		}),
		ExecutionStore: executionStoreStub{
			executions: []execution.Execution{ownedExec, foreignExec},
		},
	})

	payload, err := service.ContextForSession(t.Context(), &session.Info{
		ID: "sess-1", ProfileID: store.DefaultProfileID, AgentName: "coder", Provider: "codex",
		WorkspaceID: "ws-1", Workspace: "/work/compozy", Type: session.SessionTypeUser,
		State: session.StateActive, CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
	})
	if err != nil {
		t.Fatalf("ContextForSession() error = %v", err)
	}
	if !payload.LoopExecution.Available || payload.LoopExecution.ExecutionID != ownedExec.ID {
		t.Fatalf("LoopExecution context = %#v, want owned execution only", payload.LoopExecution)
	}
	if len(payload.ActiveExecutionLeases) != 1 || payload.ActiveExecutionLeases[0].ExecutionID != ownedExec.ID {
		t.Fatalf("ActiveExecutionLeases = %#v, want owned lease only", payload.ActiveExecutionLeases)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal(payload) error = %v", err)
	}
	if strings.Contains(string(encoded), "FOREIGN_PROFILE_SECRET") ||
		strings.Contains(string(encoded), foreignExec.ID) {
		t.Fatalf("situation payload leaked foreign profile data: %s", encoded)
	}
}

func TestContextForSessionKeepsLoopExecutionWhenPriorAttemptsFail(t *testing.T) {
	t.Parallel()

	t.Run("Should keep active execution context when prior attempt lookup fails", func(t *testing.T) {
		t.Parallel()

		execRecord := execution.Execution{
			ID: "exec-active", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-active",
			LoopRunID: "lr-active", LoopName: "nightly", Kind: execution.KindWorker,
			Attempt: 2, Status: execution.StatusRunning, SessionID: "sess-active",
			QueuedAt: fixedTime(), StartedAt: fixedTime().Add(time.Minute),
		}
		service := NewService(Deps{
			Now: fixedNow,
			ExecutionStore: executionStoreStub{
				executions:               []execution.Execution{execRecord},
				listLoopRunExecutionsErr: errors.New("history lookup unavailable"),
			},
		})

		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID: "sess-active", ProfileID: store.DefaultProfileID, AgentName: "coder", Provider: "codex",
			WorkspaceID: execRecord.WorkspaceID, Workspace: "/work/compozy",
			Type: session.SessionTypeSystem, State: session.StateActive,
			CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession(active lease) error = %v", err)
		}
		if !payload.LoopExecution.Available || payload.LoopExecution.ExecutionID != execRecord.ID {
			t.Fatalf("LoopExecution = %#v, want active execution context", payload.LoopExecution)
		}
		if len(payload.LoopExecution.PriorAttempts) != 0 {
			t.Fatalf("PriorAttempts = %#v, want empty on lookup error", payload.LoopExecution.PriorAttempts)
		}
		if payload.LoopExecution.Lease == nil || payload.LoopExecution.Lease.ExecutionID != execRecord.ID {
			t.Fatalf("LoopExecution.Lease = %#v, want active execution lease", payload.LoopExecution.Lease)
		}
	})

	t.Run("Should respect preserved execution context budget trimming and default cap", func(t *testing.T) {
		t.Parallel()

		zero := 0
		service := NewService(Deps{
			Now: fixedNow,
			WorkspaceResolver: workspaceResolverFunc(
				func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-unlimited", Name: "Compozy", RootDir: "/work/compozy",
						Config: compozyconfig.Config{
							Loops: compozyconfig.LoopsConfig{MaxActiveExecutionsPerWorkspace: &zero},
						},
					}, nil
				},
			),
		})
		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID: "sess-unlimited", ProfileID: store.DefaultProfileID, AgentName: "coder",
			WorkspaceID: "ws-unlimited", Workspace: "/work/compozy",
			Type: session.SessionTypeUser, State: session.StateActive,
			CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		if payload.Limits.MaxActiveExecutionLeases != 0 {
			t.Fatalf(
				"Limits.MaxActiveExecutionLeases = %d, want 0 (explicit unlimited)",
				payload.Limits.MaxActiveExecutionLeases,
			)
		}

		oversized := contract.AgentLoopExecutionContextPayload{
			Available:    true,
			ExecutionID:  "exec-big",
			LoopRunID:    "lr-big",
			HandoffError: strings.Repeat("x", 512),
		}
		if _, err := enforceExecutionContextBudget(&oversized, 32); !errors.Is(err, execution.ErrPayloadTooLarge) {
			t.Fatalf("enforceExecutionContextBudget(oversized) error = %v, want %v", err, execution.ErrPayloadTooLarge)
		}
	})
}

func TestContextForSessionIncludesCompactSoulProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should expose compact soul before loop_execution without full body", func(t *testing.T) {
		t.Parallel()

		snapshot := testSituationSoulSnapshot(t, "body-secret-marker")
		execRecord := execution.Execution{
			ID: "exec-soul", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			LoopRunID: "lr-soul", LoopName: "soul-loop", Kind: execution.KindWorker,
			Status: execution.StatusRunning, SessionID: "sess-1",
			QueuedAt: fixedTime(), StartedAt: fixedTime().Add(time.Minute),
		}
		service := NewService(Deps{
			Now:          fixedNow,
			SectionLimit: 3,
			WorkspaceResolver: workspaceResolverFunc(
				func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-1", Name: "Compozy", RootDir: "/work/compozy",
						Config: compozyconfig.Config{Defaults: compozyconfig.DefaultsConfig{Provider: "codex"}},
					}, nil
				},
			),
			AgentResolver: agentResolverFunc(
				func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					return compozyconfig.AgentDef{Name: "coder", Provider: "codex", Model: "gpt-test"}, nil
				},
			),
			ExecutionStore: executionStoreStub{
				executions: []execution.Execution{execRecord},
			},
			SoulSnapshots: soulSnapshotStoreStub{
				snapshots: map[string]soul.Snapshot{snapshot.ID: snapshot},
			},
		})

		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID:             "sess-1",
			ProfileID:      store.DefaultProfileID,
			AgentName:      "coder",
			Provider:       "codex",
			WorkspaceID:    "ws-1",
			Workspace:      "/work/compozy",
			Type:           session.SessionTypeUser,
			State:          session.StateActive,
			SoulSnapshotID: snapshot.ID,
			SoulDigest:     snapshot.Digest,
			CreatedAt:      fixedTime(),
			UpdatedAt:      fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}

		if !payload.Soul.Present || !payload.Soul.Active || !payload.Soul.Valid {
			t.Fatalf("Soul flags = %#v, want present active valid", payload.Soul)
		}
		if got, want := payload.Soul.SnapshotID, snapshot.ID; got != want {
			t.Fatalf("Soul.SnapshotID = %q, want %q", got, want)
		}
		if got, want := payload.Soul.Role, "Reviewer"; got != want {
			t.Fatalf("Soul.Role = %q, want %q", got, want)
		}
		if got, want := payload.Soul.Tone, []string{"direct"}; !slices.Equal(got, want) {
			t.Fatalf("Soul.Tone = %#v, want %#v", got, want)
		}
		if got, want := payload.Soul.Principles, []string{"protect correctness"}; !slices.Equal(got, want) {
			t.Fatalf("Soul.Principles = %#v, want %#v", got, want)
		}
		encodedSoul, err := json.Marshal(payload.Soul)
		if err != nil {
			t.Fatalf("json.Marshal(Soul) error = %v", err)
		}
		if strings.Contains(string(encodedSoul), "body-secret-marker") ||
			strings.Contains(string(encodedSoul), `"body":`) {
			t.Fatalf("Soul compact payload leaked full body data: %s", encodedSoul)
		}

		rendered, err := RenderPrompt(&payload)
		if err != nil {
			t.Fatalf("RenderPrompt(context) error = %v", err)
		}
		assertOrder(t, rendered, []string{
			`"self"`,
			`"workspace"`,
			`"session"`,
			`"soul"`,
			`"loop_execution"`,
			`"capabilities"`,
			"\n  \"limits\"",
			`"provenance"`,
		})
		if strings.Contains(rendered, "body-secret-marker") || strings.Contains(rendered, `"body":`) {
			t.Fatalf("RenderPrompt() leaked full soul body: %s", rendered)
		}
	})
}

func TestContextForSessionMissingOptionalServicesOmitsUnavailableSections(t *testing.T) {
	t.Parallel()

	service := NewService(Deps{
		Now:          fixedNow,
		SectionLimit: 3,
	})

	payload, err := service.ContextForSession(t.Context(), &session.Info{
		ID:          "sess-1",
		AgentName:   "coder",
		Provider:    "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/work/compozy",
		Type:        session.SessionTypeUser,
		State:       session.StateActive,
		CreatedAt:   fixedTime(),
		UpdatedAt:   fixedTime(),
	})
	if err != nil {
		t.Fatalf("ContextForSession() error = %v", err)
	}
	if payload.LoopExecution.Available {
		t.Fatalf("LoopExecution.Available = true, want false without execution store")
	}

	rendered, err := RenderPrompt(&payload)
	if err != nil {
		t.Fatalf("RenderPrompt() error = %v", err)
	}
	for _, omitted := range []string{`"task"`, `"loop_execution"`} {
		if strings.Contains(rendered, omitted) {
			t.Fatalf("RenderPrompt() included unavailable section %s: %s", omitted, rendered)
		}
	}
}

func TestPromptStartupSectionIncludesStartupIdentity(t *testing.T) {
	t.Parallel()

	service := NewService(Deps{Now: fixedNow, SectionLimit: 4})
	workspace := &workspacepkg.ResolvedWorkspace{
		ID: "ws-1", Name: "Compozy", RootDir: "/work/compozy",
		Config: compozyconfig.Config{Defaults: compozyconfig.DefaultsConfig{Provider: "codex"}},
	}

	rendered, err := service.PromptStartupSection(
		t.Context(),
		session.StartupPromptContext{
			SessionID:   "sess-start",
			SessionName: "Startup",
			AgentName:   "coder",
			Provider:    "codex",
			WorkspaceID: "ws-1",
			Workspace:   "/work/compozy",
			SessionType: session.SessionTypeUser,
			CreatedAt:   fixedTime(),
			UpdatedAt:   fixedTime(),
		},
		compozyconfig.AgentDef{Name: "coder", Provider: "codex", Model: "gpt-test"},
		workspace,
	)
	if err != nil {
		t.Fatalf("PromptStartupSection() error = %v", err)
	}
	for _, want := range []string{
		`"session_id":"sess-start"`,
		`"agent_name":"coder"`,
		`"model":"gpt-test"`,
		`"workspace"`,
		`"provenance"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("PromptStartupSection() = %s, want substring %q", rendered, want)
		}
	}
}

func TestAugmentPrefixesFreshSituationWithoutRewritingMessage(t *testing.T) {
	t.Parallel()

	service := NewService(Deps{Now: fixedNow, SectionLimit: 2})
	augmented, err := service.Augment(
		t.Context(),
		&session.Session{
			ID:        "sess-1",
			AgentName: "coder",
			Provider:  "codex",
			Type:      session.SessionTypeUser,
			State:     session.StateActive,
			CreatedAt: fixedTime(),
			UpdatedAt: fixedTime(),
		},
		"original prompt",
	)
	if err != nil {
		t.Fatalf("Augment() error = %v", err)
	}
	if !strings.HasPrefix(augmented, promptContextOpen) {
		t.Fatalf("Augment() = %q, want situation context prefix", augmented)
	}
	if !strings.HasSuffix(augmented, "original prompt") {
		t.Fatalf("Augment() = %q, want original message suffix", augmented)
	}
	if got := strings.Count(augmented, promptContextOpen); got != 1 {
		t.Fatalf("situation context occurrences = %d, want 1", got)
	}
}

func TestAugmentCompactsRepeatedSituationSections(t *testing.T) {
	t.Parallel()
	t.Run("Should reuse lineage despite volatile session changes and resend real policy changes", func(t *testing.T) {
		t.Parallel()
		service := NewService(Deps{Now: fixedNow, SectionLimit: 2})
		sess := newSituationCompactionSession()
		policy := store.SessionPermissionPolicy{}
		for i := range 330 {
			policy.Tools = append(
				policy.Tools,
				fmt.Sprintf("compozy__representative_tool_%03d", i),
			)
		}
		sess.Lineage = &store.SessionLineage{PermissionPolicy: store.FreezePermissionPolicy(policy)}
		first, err := service.Augment(t.Context(), sess, "first")
		if err != nil {
			t.Fatal(err)
		}
		sess.UpdatedAt = fixedTime().Add(time.Minute)
		sess.Name = "Renamed"
		sess.State = session.StateStarting
		second, err := service.Augment(t.Context(), sess, "second")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("situation first=%d later=%d characters", len(first), len(second))
		if len(second) >= 1000 || strings.Contains(second, "representative_tool") {
			t.Fatalf("static lineage resent: %s", second)
		}
		if !strings.Contains(second, "Renamed") {
			t.Fatal("volatile session update was lost")
		}
		policy.Tools = append(policy.Tools, "compozy__new_tool")
		sess.Lineage.PermissionPolicy = store.FreezePermissionPolicy(policy)
		changed, err := service.Augment(t.Context(), sess, "changed")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(changed, "compozy__new_tool") {
			t.Fatal("changed policy was not delivered")
		}
	})

	t.Run("Should remind the main once at threshold and rearm after a usage drop", func(t *testing.T) {
		t.Parallel()
		observation := ContextObservation{Known: true, Main: true, Size: 100, Threshold: .8}
		service := NewService(
			Deps{
				Now: fixedNow,
				ContextUsage: func(context.Context, *session.Info) (ContextObservation, error) {
					return observation, nil
				},
			},
		)
		sess := newSituationCompactionSession()
		for _, step := range []struct {
			used                      int64
			known, main, remind, full bool
		}{
			{79, true, true, false, true}, {80, true, true, true, false}, {90, true, true, false, false},
			{20, true, true, false, true}, {80, true, true, true, false}, {99, false, true, false, false},
			{99, true, false, false, false},
		} {
			observation.Used, observation.Known, observation.Main = step.used, step.known, step.main
			got, err := service.Augment(t.Context(), sess, "continue")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, "<compozy-context-reminder>") != step.remind {
				t.Fatalf("reminder mismatch at %+v: %s", step, got)
			}
			if strings.Contains(got, `"unchanged":true`) == step.full {
				t.Fatalf("full sections mismatch at %+v: %s", step, got)
			}
		}
	})

	t.Run("Should restore full sections once after each completed compaction", func(t *testing.T) {
		t.Parallel()
		var boundary int64
		service := NewService(
			Deps{
				Now:                fixedNow,
				CompactionBoundary: func(context.Context, string) (*int64, error) { return new(boundary), nil },
			},
		)
		sess := newSituationCompactionSession()
		for _, step := range []struct {
			boundary     int64
			full, notice bool
		}{
			{0, true, false}, {0, false, false}, {42, true, true}, {42, false, false}, {84, true, true},
		} {
			boundary = step.boundary
			got, err := service.Augment(t.Context(), sess, "continue")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, `"unchanged":true`) == step.full {
				t.Fatalf("full sections mismatch at boundary %d: %s", boundary, got)
			}
			if strings.Contains(got, "<compozy-context-notice>") != step.notice {
				t.Fatalf("notice mismatch at boundary %d: %s", boundary, got)
			}
			if !strings.HasSuffix(got, "continue") {
				t.Fatal("original input lost")
			}
		}
	})

	t.Run("Should compact unchanged sections for the same ACP session and workspace", func(t *testing.T) {
		t.Parallel()

		service := NewService(Deps{Now: fixedNow, SectionLimit: 2})
		sess := newSituationCompactionSession()
		first, err := service.Augment(t.Context(), sess, "first prompt")
		if err != nil {
			t.Fatalf("Augment(first) error = %v", err)
		}
		if strings.Contains(first, `"unchanged":true`) {
			t.Fatalf("Augment(first) = %s, want full sections", first)
		}
		if !strings.Contains(first, `"agent_name":"coder"`) {
			t.Fatalf("Augment(first) = %s, want full self section", first)
		}

		second, err := service.Augment(t.Context(), sess, "second prompt")
		if err != nil {
			t.Fatalf("Augment(second) error = %v", err)
		}
		for _, want := range []string{
			`"unchanged":true`,
			`"section":"self"`,
			`"reuse":"previous_full_section_same_acp_session"`,
		} {
			if !strings.Contains(second, want) {
				t.Fatalf("Augment(second) = %s, want %q", second, want)
			}
		}
		if strings.Contains(second, `"agent_name":"coder"`) {
			t.Fatalf("Augment(second) = %s, want compact self section", second)
		}
		if !strings.HasSuffix(second, "second prompt") {
			t.Fatalf("Augment(second) = %q, want second prompt suffix", second)
		}
	})

	t.Run("Should refresh changed sections while compacting stable identity", func(t *testing.T) {
		t.Parallel()

		service := NewService(Deps{Now: fixedNow, SectionLimit: 2})
		sess := newSituationCompactionSession()
		if _, err := service.Augment(t.Context(), sess, "first prompt"); err != nil {
			t.Fatalf("Augment(first) error = %v", err)
		}
		sess.UpdatedAt = fixedTime().Add(time.Minute)

		second, err := service.Augment(t.Context(), sess, "second prompt")
		if err != nil {
			t.Fatalf("Augment(second) error = %v", err)
		}
		if !strings.Contains(second, `"section":"self"`) {
			t.Fatalf("Augment(second) = %s, want stable self section compacted", second)
		}
		if strings.Contains(second, `"section":"session"`) {
			t.Fatalf("Augment(second) = %s, want changed session section refreshed", second)
		}
		if !strings.Contains(second, `"updated_at":"2026-04-26T12:01:00Z"`) {
			t.Fatalf("Augment(second) = %s, want refreshed session updated_at", second)
		}
	})

	t.Run("Should reset compaction when ACP session changes", func(t *testing.T) {
		t.Parallel()

		service := NewService(Deps{Now: fixedNow, SectionLimit: 2})
		sess := newSituationCompactionSession()
		if _, err := service.Augment(t.Context(), sess, "first prompt"); err != nil {
			t.Fatalf("Augment(first) error = %v", err)
		}
		sess.ACPSessionID = "acp-2"

		second, err := service.Augment(t.Context(), sess, "second prompt")
		if err != nil {
			t.Fatalf("Augment(second) error = %v", err)
		}
		if strings.Contains(second, `"unchanged":true`) {
			t.Fatalf("Augment(second after ACP reset) = %s, want full sections", second)
		}
		if !strings.Contains(second, `"agent_name":"coder"`) {
			t.Fatalf("Augment(second after ACP reset) = %s, want full self section", second)
		}
	})
}

func TestSituationHelperBranches(t *testing.T) {
	t.Parallel()

	service := NewService(Deps{Now: fixedNow})
	if got, err := service.Augment(t.Context(), nil, "message"); err != nil || got != "message" {
		t.Fatalf("Augment(nil session) = %q, %v; want original message", got, err)
	}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.ContextForSession(canceledCtx, &session.Info{ID: "sess-1"}); err == nil {
		t.Fatal("ContextForSession(canceled ctx) error = nil, want validation error")
	}
	if !isContextError(context.Canceled) {
		t.Fatal("isContextError(context.Canceled) = false, want true")
	}
	if !isContextError(context.DeadlineExceeded) {
		t.Fatal("isContextError(context.DeadlineExceeded) = false, want true")
	}
}

func TestSelectionPreviewAndBoundingHelpers(t *testing.T) {
	t.Parallel()

	queuedAt := fixedTime()
	execs := []execution.Execution{
		{ID: "done", Status: execution.StatusCompleted, QueuedAt: queuedAt.Add(4 * time.Minute)},
		{ID: "queued", Status: execution.StatusQueued, QueuedAt: queuedAt.Add(3 * time.Minute)},
		{ID: "claimed", Status: execution.StatusClaimed, QueuedAt: queuedAt.Add(2 * time.Minute)},
		{ID: "starting", Status: execution.StatusStarting, QueuedAt: queuedAt.Add(time.Minute)},
		{ID: "running", Status: execution.StatusRunning, StartedAt: queuedAt.Add(5 * time.Minute)},
	}
	selected, ok := selectActiveExecution(execs)
	if !ok || selected.ID != "running" {
		t.Fatalf("selectActiveExecution() = %#v, %v; want running", selected, ok)
	}
	if _, ok := selectActiveExecution([]execution.Execution{{ID: "done", Status: execution.StatusCompleted}}); ok {
		t.Fatal("selectActiveExecution(terminal) ok = true, want false")
	}
	if got := activeExecutionRank(execution.StatusCanceled); got != -1 {
		t.Fatalf("activeExecutionRank(canceled) = %d, want -1", got)
	}
	if got := executionActivityTime(&execution.Execution{
		QueuedAt:  queuedAt,
		StartedAt: queuedAt.Add(time.Minute),
	}); !got.Equal(queuedAt.Add(time.Minute)) {
		t.Fatalf("executionActivityTime() = %s, want latest start", got)
	}

	long := strings.Repeat("x", 30)
	if got := truncateUTF8Bytes(long, 12); !utf8.ValidString(got) || len(got) != 12 || !strings.HasSuffix(got, "...") {
		t.Fatalf("truncateUTF8Bytes() = %q, want 12-byte ellipsized value", got)
	}
	if got, want := truncateUTF8Bytes("abcdef", 2), ".."; got != want {
		t.Fatalf("truncateUTF8Bytes(short limit) = %q, want %q", got, want)
	}
}

func assertOrder(t *testing.T, value string, tokens []string) {
	t.Helper()

	last := -1
	for _, token := range tokens {
		index := strings.Index(value, token)
		if index < 0 {
			t.Fatalf("missing token %q in %s", token, value)
		}
		if index <= last {
			t.Fatalf("token %q appeared out of order in %s", token, value)
		}
		last = index
	}
}

func fixedNow() time.Time {
	return fixedTime()
}

func fixedTime() time.Time {
	return time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
}

func newSituationCompactionSession() *session.Session {
	return &session.Session{
		ID: "sess-compact",
		Lineage: &store.SessionLineage{
			PermissionPolicy: store.FreezePermissionPolicy(
				store.SessionPermissionPolicy{Tools: []string{"compozy__session_status"}},
			),
		},
		Name:         "Compaction Session",
		AgentName:    "coder",
		Provider:     "codex",
		WorkspaceID:  "ws-compact",
		Workspace:    "/work/compozy",
		Type:         session.SessionTypeUser,
		State:        session.StateActive,
		ACPSessionID: "acp-1",
		CreatedAt:    fixedTime(),
		UpdatedAt:    fixedTime(),
	}
}

type workspaceResolverFunc func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)

func (fn workspaceResolverFunc) Resolve(
	ctx context.Context,
	idOrPath string,
) (workspacepkg.ResolvedWorkspace, error) {
	return fn(ctx, idOrPath)
}

type userWorkspaceResolverStub struct {
	resolveFn     func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
	resolveUserFn func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
}

func (s userWorkspaceResolverStub) Resolve(
	ctx context.Context,
	idOrPath string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.resolveFn(ctx, idOrPath)
}

func (s userWorkspaceResolverStub) ResolveUser(
	ctx context.Context,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.resolveUserFn(ctx, profileID)
}

type agentResolverFunc func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error)

func (fn agentResolverFunc) ResolveAgent(
	name string,
	workspace *workspacepkg.ResolvedWorkspace,
) (compozyconfig.AgentDef, error) {
	return fn(name, workspace)
}

type skillRegistryFunc func(context.Context, *workspacepkg.ResolvedWorkspace) ([]*skillspkg.Skill, error)

func (fn skillRegistryFunc) ForWorkspace(
	ctx context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
) ([]*skillspkg.Skill, error) {
	return fn(ctx, workspace)
}

func (fn skillRegistryFunc) ForAgent(
	ctx context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
	_ string,
) ([]*skillspkg.Skill, error) {
	return fn(ctx, workspace)
}

type spawnAllowanceResolverFunc func(context.Context, *session.Info) (session.ChildSpawnAllowance, error)

func (fn spawnAllowanceResolverFunc) ChildSpawnAllowance(
	ctx context.Context,
	info *session.Info,
) (session.ChildSpawnAllowance, error) {
	return fn(ctx, info)
}

type executionStoreStub struct {
	executions               []execution.Execution
	getExecutionErr          error
	listSessionExecutionsErr error
	listLoopRunExecutionsErr error
}

func (s executionStoreStub) GetExecution(_ context.Context, id string) (execution.Execution, error) {
	if s.getExecutionErr != nil {
		return execution.Execution{}, s.getExecutionErr
	}
	for i := range s.executions {
		if strings.TrimSpace(s.executions[i].ID) == strings.TrimSpace(id) {
			return s.executions[i], nil
		}
	}
	return execution.Execution{}, execution.ErrNotFound
}

func (s executionStoreStub) ListExecutionsBySession(
	_ context.Context,
	sessionID string,
) ([]execution.Execution, error) {
	if s.listSessionExecutionsErr != nil {
		return nil, s.listSessionExecutionsErr
	}
	result := make([]execution.Execution, 0, len(s.executions))
	for i := range s.executions {
		if strings.TrimSpace(s.executions[i].SessionID) == strings.TrimSpace(sessionID) {
			result = append(result, s.executions[i])
		}
	}
	return result, nil
}

func (s executionStoreStub) ListLoopRunExecutions(_ context.Context, loopRunID string) ([]execution.Execution, error) {
	if s.listLoopRunExecutionsErr != nil {
		return nil, s.listLoopRunExecutionsErr
	}
	result := make([]execution.Execution, 0, len(s.executions))
	for i := range s.executions {
		if strings.TrimSpace(s.executions[i].LoopRunID) == strings.TrimSpace(loopRunID) {
			result = append(result, s.executions[i])
		}
	}
	return result, nil
}

type soulSnapshotStoreStub struct {
	snapshots map[string]soul.Snapshot
}

func (s soulSnapshotStoreStub) GetSoulSnapshot(_ context.Context, id string) (soul.Snapshot, error) {
	snapshot, ok := s.snapshots[strings.TrimSpace(id)]
	if !ok {
		return soul.Snapshot{}, soul.ErrSnapshotNotFound
	}
	return snapshot, nil
}

func testSituationSoulSnapshot(t *testing.T, body string) soul.Snapshot {
	t.Helper()

	cfg := compozyconfig.DefaultSoulConfig()
	resolved, err := soul.Parse(t.Context(), soul.ParseRequest{
		SourcePath:    "/work/compozy/.compozy/agents/coder/SOUL.md",
		WorkspaceRoot: "/work/compozy",
		Content: []byte(strings.Join([]string{
			"---",
			"role: Reviewer",
			"tone:",
			"  - direct",
			"principles:",
			"  - protect correctness",
			"---",
			body,
		}, "\n")),
		Config: cfg,
	})
	if err != nil {
		t.Fatalf("soul.Parse() error = %v", err)
	}
	provenance, err := soul.NewConfigProvenance(cfg, "test")
	if err != nil {
		t.Fatalf("NewConfigProvenance() error = %v", err)
	}
	snapshot, err := soul.SnapshotFromResolved(
		"soul-situation",
		"ws-1",
		"coder",
		&resolved,
		provenance,
		fixedTime(),
		"",
	)
	if err != nil {
		t.Fatalf("SnapshotFromResolved() error = %v", err)
	}
	return snapshot
}

// UT-044: the situation layer renders current depth/live counts only when relevant.
func TestSubagentSituation(t *testing.T) {
	t.Run("Should use the remote root depth in startup and turn prompts without a local roster", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service := NewService(Deps{Subagents: func() SubagentProvider { return subagentSituationStub{live: 1} }})
		lineage := &store.SessionLineage{
			RootSessionID: "remote",
			SpawnDepth:    3,
			Kind:          store.LineageKindSpawn,
			SpawnRole:     store.SubagentSpawnRole,
		}
		startup, err := service.PromptStartupSection(
			ctx,
			session.StartupPromptContext{
				SessionID:   "remote",
				WorkspaceID: "ws",
				AgentName:   "coder",
				Provider:    "codex",
				SessionType: session.SessionTypeSpawned,
				Lineage:     lineage,
			},
			compozyconfig.AgentDef{Name: "coder", Provider: "codex"},
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		turn, err := service.Augment(
			ctx,
			&session.Session{
				ID:          "remote",
				WorkspaceID: "ws",
				AgentName:   "coder",
				Provider:    "codex",
				State:       session.StateActive,
				Type:        session.SessionTypeSpawned,
				Lineage:     lineage,
			},
			"work",
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, prompt := range []string{startup, turn} {
			if !strings.Contains(prompt, "Subagents: depth 3 · live 1") {
				t.Fatal(prompt)
			}
		}
	})
	for _, tc := range []struct {
		name        string
		depth, live int
		want        string
	}{
		{"Should render depth and live children", 1, 2, "Subagents: depth 1 · live 2"},
		{"Should render parent live children", 0, 2, "Subagents: depth 0 · live 2"},
		{"Should omit unrelated sessions", 0, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider := subagentSituationStub{depth: tc.depth, live: tc.live}
			service := NewService(Deps{Subagents: func() SubagentProvider { return provider }})
			rendered, err := service.Augment(
				t.Context(),
				&session.Session{
					ID:          "sess",
					WorkspaceID: "ws",
					AgentName:   "coder",
					Provider:    "codex",
					State:       session.StateActive,
				},
				"work",
			)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && strings.Contains(rendered, "Subagents:") ||
				tc.want != "" && !strings.Contains(rendered, tc.want) {
				t.Fatalf("rendered = %q", rendered)
			}
		})
	}
}

type subagentSituationStub struct{ depth, live int }

var _ SubagentProvider = subagentSituationStub{}

func (p subagentSituationStub) GetSubagentByChild(context.Context, string) (store.SessionSubagent, error) {
	if p.depth == 0 {
		return store.SessionSubagent{}, store.ErrSubagentNotFound
	}
	return store.SessionSubagent{WorkspaceID: "ws", Depth: p.depth}, nil
}
func (p subagentSituationStub) Summaries(_ context.Context, ids []string) (map[string]store.SubagentSummary, error) {
	return map[string]store.SubagentSummary{ids[0]: {Live: p.live}}, nil
}

func TestContextForSessionReportsTheSessionDefaultModel(t *testing.T) {
	t.Parallel()

	contextFor := func(t *testing.T, agent compozyconfig.AgentDef, provider string) contract.AgentIdentityPayload {
		t.Helper()
		service := NewService(Deps{
			Now: fixedNow,
			WorkspaceResolver: workspaceResolverFunc(
				func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-1", Name: "Compozy", RootDir: "/work/compozy",
						Config: compozyconfig.Config{Defaults: compozyconfig.DefaultsConfig{
							Provider: "codex", Model: "gpt-5.6-terra", ReasoningEffort: "high",
						}},
					}, nil
				},
			),
			AgentResolver: agentResolverFunc(
				func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					return agent, nil
				},
			),
		})
		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID: "sess-1", ProfileID: store.DefaultProfileID, AgentName: agent.Name, Provider: provider,
			WorkspaceID: "ws-1", Workspace: "/work/compozy", Type: session.SessionTypeUser,
			State: session.StateActive, CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		return payload.Self
	}

	t.Run("Should report the saved model for a default-provider session", func(t *testing.T) {
		t.Parallel()

		self := contextFor(t, compozyconfig.AgentDef{Name: "general"}, "codex")
		if self.Provider != "codex" || self.Model != "gpt-5.6-terra" {
			t.Fatalf("Self = %s/%s, want codex/gpt-5.6-terra", self.Provider, self.Model)
		}
	})

	t.Run("Should keep the saved model off an agent-authored provider", func(t *testing.T) {
		t.Parallel()

		self := contextFor(t, compozyconfig.AgentDef{Name: "coder", Provider: "claude"}, "claude")
		if self.Provider != "claude" || self.Model == "gpt-5.6-terra" {
			t.Fatalf("Self = %s/%s, want claude without the codex session model", self.Provider, self.Model)
		}
	})
}

func TestCapabilitiesForSession(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve capability resolution and bounds without unrelated context reads", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{
			ID:          "sess-capabilities",
			ProfileID:   store.DefaultProfileID,
			AgentName:   "coder",
			WorkspaceID: "ws-capabilities",
			Provider:    "codex",
		}
		deps := Deps{
			SectionLimit: 2,
			WorkspaceResolver: workspaceResolverFunc(
				func(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
					if id != info.WorkspaceID {
						t.Fatalf("workspace = %q", id)
					}
					return workspacepkg.ResolvedWorkspace{ID: id}, nil
				},
			),
			AgentResolver: agentResolverFunc(
				func(name string, resolved *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					if name != info.AgentName || resolved.ID != info.WorkspaceID {
						t.Fatal("capability resolution lost session scope")
					}
					return compozyconfig.AgentDef{
						Name: name,
						Capabilities: &compozyconfig.CapabilityCatalog{Capabilities: []compozyconfig.CapabilityDef{
							{ID: " review ", Summary: " Review code "}, {ID: "build", Summary: "Build code"},
						}},
					}, nil
				},
			),
			SkillRegistry: skillRegistryFunc(
				func(_ context.Context, resolved *workspacepkg.ResolvedWorkspace) ([]*skillspkg.Skill, error) {
					if resolved.ID != info.WorkspaceID {
						t.Fatal("skill resolution lost workspace")
					}
					return []*skillspkg.Skill{{Meta: skillspkg.SkillMeta{Name: "test"}, Enabled: true}}, nil
				},
			),
		}
		full, err := NewService(deps).ContextForSession(t.Context(), info)
		if err != nil {
			t.Fatal(err)
		}
		deps.ExecutionStoreFunc = func() ExecutionStore {
			t.Error("capability read resolved loop execution context")
			return nil
		}
		deps.SoulSnapshotsFunc = func() SoulSnapshotStore {
			t.Error("capability read resolved soul context")
			return nil
		}
		deps.SpawnAllowanceFunc = func() SpawnAllowanceResolver {
			t.Error("capability read resolved spawn limits")
			return nil
		}
		capabilities, err := NewService(deps).CapabilitiesForSession(t.Context(), info)
		if err != nil {
			t.Fatal(err)
		}
		if capabilities.Section != full.Capabilities.Section ||
			!slices.Equal(capabilities.Capabilities, full.Capabilities.Capabilities) {
			t.Fatalf("capabilities = %#v, full context = %#v", capabilities, full.Capabilities)
		}
		if capabilities.Section.Returned != 2 || !capabilities.Section.Truncated ||
			capabilities.Capabilities[0].ID != "build" {
			t.Fatalf("capabilities lost ordering or bounds: %#v", capabilities)
		}
	})
	t.Run("Should retain fresh agent capabilities across reads", func(t *testing.T) {
		t.Parallel()
		capability := "build"
		service := NewService(
			Deps{
				AgentResolver: agentResolverFunc(
					func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
						return compozyconfig.AgentDef{
							Name: "coder",
							Capabilities: &compozyconfig.CapabilityCatalog{
								Capabilities: []compozyconfig.CapabilityDef{{ID: capability}},
							},
						}, nil
					},
				),
			},
		)
		info := &session.Info{AgentName: "coder"}
		for _, expected := range []string{"build", "review"} {
			capability = expected
			result, err := service.CapabilitiesForSession(t.Context(), info)
			if err != nil || len(result.Capabilities) != 1 || result.Capabilities[0].ID != expected {
				t.Fatalf("capabilities = %#v, %v", result, err)
			}
		}
	})
	t.Run("Should resolve user-scope sessions without looking up the home path as a workspace", func(t *testing.T) {
		t.Parallel()
		userInfo := &session.Info{
			ID:        "sess-global-main",
			ProfileID: store.DefaultProfileID,
			AgentName: "watcher",
			Workspace: "/home/operator",
			Provider:  "codex",
		}
		var resolveUserCalls int
		resolver := userWorkspaceResolverStub{
			resolveFn: func(_ context.Context, target string) (workspacepkg.ResolvedWorkspace, error) {
				t.Fatalf("unexpected workspace path lookup %q for user-scope session", target)
				return workspacepkg.ResolvedWorkspace{}, nil
			},
			resolveUserFn: func(_ context.Context, profileID string) (workspacepkg.ResolvedWorkspace, error) {
				resolveUserCalls++
				if profileID != store.DefaultProfileID {
					t.Fatalf("ResolveUser profileID = %q, want %q", profileID, store.DefaultProfileID)
				}
				return workspacepkg.ResolvedWorkspace{
					Scope:       workspacepkg.ScopeUser,
					ProfileID:   profileID,
					ProfileName: "default",
					RootDir:     "/home/operator",
				}, nil
			},
		}
		service := NewService(Deps{
			WorkspaceResolver: resolver,
			AgentResolver: agentResolverFunc(
				func(name string, resolved *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					if name != "watcher" || resolved == nil || resolved.Scope != workspacepkg.ScopeUser {
						t.Fatalf("agent resolver got (%q, %#v)", name, resolved)
					}
					return compozyconfig.AgentDef{
						Name: name,
						Capabilities: &compozyconfig.CapabilityCatalog{
							Capabilities: []compozyconfig.CapabilityDef{{ID: "watch"}},
						},
					}, nil
				},
			),
		})
		got, err := service.CapabilitiesForSession(t.Context(), userInfo)
		if err != nil || len(got.Capabilities) != 1 || got.Capabilities[0].ID != "watch" {
			t.Fatalf("CapabilitiesForSession() = %#v, %v", got, err)
		}
		if resolveUserCalls != 1 {
			t.Fatalf("ResolveUser calls = %d, want 1", resolveUserCalls)
		}

		// Plain WorkspaceResolver without UserRuntimeResolver also avoids Resolve(home).
		plainService := NewService(Deps{
			WorkspaceResolver: workspaceResolverFunc(
				func(_ context.Context, target string) (workspacepkg.ResolvedWorkspace, error) {
					t.Fatalf("unexpected Resolve(%q) for user-scope session", target)
					return workspacepkg.ResolvedWorkspace{}, nil
				},
			),
		})
		if _, err := plainService.CapabilitiesForSession(t.Context(), userInfo); err != nil {
			t.Fatalf("plain CapabilitiesForSession() error = %v", err)
		}
	})
	t.Run("Should propagate cancellation and dependency failures", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		service := NewService(Deps{})
		if _, err := service.CapabilitiesForSession(ctx, &session.Info{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation = %v", err)
		}
		service = NewService(Deps{SkillRegistry: contextErrorSkillRegistry{err: context.DeadlineExceeded}})
		if _, err := service.CapabilitiesForSession(
			t.Context(),
			&session.Info{},
		); !errors.Is(
			err,
			context.DeadlineExceeded,
		) {
			t.Fatalf("registry error = %v", err)
		}
		if _, err := service.CapabilitiesForSession(t.Context(), nil); err == nil ||
			err.Error() != "situation: session info is required" {
			t.Fatalf("nil session error = %v, want situation: session info is required", err)
		}
	})
}
