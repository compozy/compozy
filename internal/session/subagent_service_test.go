package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/worktree"
)

// Invariant: delegation validates its semantic request before any effect; owner: session service.
func TestSubagentRequest(t *testing.T) {
	t.Parallel()
	t.Run("Should require worktree isolation for either file list UT-034", func(t *testing.T) {
		t.Parallel()
		for _, req := range []SubagentRequest{{Files: []string{"one"}}, {ReturnFiles: []string{"two"}}} {
			err := normalizeIsolation(&req)
			if detail, ok := errors.AsType[*SubagentError](err); !ok || detail.Code != "files_require_worktree" {
				t.Fatal(err)
			}
		}
	})
	for _, tc := range []struct {
		name, task string
		valid      bool
	}{
		{"Should reject whitespace UT-006", " \n", false},
		{"Should accept 120000 runes UT-007", strings.Repeat("界", 120000), true},
		{"Should reject 120001 runes UT-007", strings.Repeat("界", 120001), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := subagentTestRequest()
			req.Task = tc.task
			_, err := normalizeSubagentRequest(req)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
	t.Run("Should derive full stored title and reject explicit overflow UT-008", func(t *testing.T) {
		t.Parallel()
		req := subagentTestRequest()
		req.Title = ""
		req.Task = strings.Repeat("x", 100) + "\nrest"
		normalized, err := normalizeSubagentRequest(req)
		if err != nil || normalized.Title != strings.Repeat("x", 100) {
			t.Fatalf("%+v %v", normalized, err)
		}
		req.Title = strings.Repeat("x", 513)
		if _, err := normalizeSubagentRequest(req); !errors.Is(err, ErrSubagentInvalidRequest) {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name  string
		files []string
		want  string
	}{
		{
			name:  "Should accept handoff files at both limits",
			files: slices.Repeat([]string{strings.Repeat("界", 1024)}, 64),
		},
		{
			name:  "Should reject too many handoff files",
			files: slices.Repeat([]string{"file.go"}, 65),
			want:  "handoff.files exceeds 64 items.",
		},
		{
			name:  "Should reject an oversized handoff file",
			files: []string{strings.Repeat("界", 1025)},
			want:  "handoff.files item exceeds 1024 characters.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := subagentTestRequest()
			req.Handoff = &SubagentHandoff{Files: tc.files}
			_, err := normalizeSubagentRequest(req)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("handoff at the limits was rejected: %v", err)
				}
				return
			}
			detail, ok := errors.AsType[*SubagentError](err)
			if !ok || !errors.Is(err, ErrSubagentInvalidRequest) || detail.Message != tc.want {
				t.Fatalf("error = %v, want invalid_request: %s", err, tc.want)
			}
		})
	}
	t.Run("Should prefix only non-general roles UT-009", func(t *testing.T) {
		t.Parallel()
		if subagentPrompt("review", "task") != "Act as the review subagent for this task.\n\ntask" ||
			subagentPrompt("general", "task") != "task" {
			t.Fatal("role prompt mismatch")
		}
	})
	for _, tc := range []struct {
		name        string
		input, want time.Duration
		mode        string
	}{{"Should default wait UT-010", 0, 10 * time.Minute, "wait"}, {"Should clamp short wait UT-010", 10 * time.Millisecond, time.Second, "wait"}, {"Should clamp long wait UT-010", 5000 * time.Second, time.Hour, "wait"}, {"Should ignore async timeout UT-010", time.Hour, 0, "async"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := subagentTestRequest()
			req.Mode = tc.mode
			req.Timeout = tc.input
			got, err := normalizeSubagentRequest(req)
			if err != nil || got.Timeout != tc.want {
				t.Fatalf("%v %v", got.Timeout, err)
			}
		})
	}
	t.Run("Should hash parent and default tool identity UT-015", func(t *testing.T) {
		t.Parallel()
		sum := sha256.Sum256([]byte("parentcall"))
		req, err := normalizeSubagentRequest(subagentTestRequest())
		if err != nil || req.IdempotencyKey != "call" ||
			subagentID("parent", req.IdempotencyKey) != "sub-"+hex.EncodeToString(sum[:8]) {
			t.Fatal("unstable id", err)
		}
	})
}

// TestSubagentTargetAndPermissions covers delegated target inheritance and the
// permission boundary between the parent and its requested child runtime.
func callerSubagentLimit(info *Info) SubagentPermissionLimit {
	return SubagentPermissionLimit{Mode: permissionMode(info)}
}

func TestSubagentTargetAndPermissions(t *testing.T) {
	t.Parallel()
	t.Run("Should keep inherited reasoning scoped to the selected model", func(t *testing.T) {
		t.Parallel()
		// Invariant: selecting a child model cannot carry the parent's model-specific effort.
		// Owner: subagent target resolution; canonical suite: this function.
		parent := SubagentTarget{Provider: "claude", Model: "opus", ReasoningEffort: "medium"}
		child := resolveSubagentTarget(parent, SubagentTarget{Model: "haiku"}, SubagentTarget{}, false)
		if child.Model != "haiku" || child.ReasoningEffort != "" {
			t.Fatalf("child = %#v, want Haiku without inherited effort", child)
		}
		explicit := resolveSubagentTarget(
			parent,
			SubagentTarget{Model: "sonnet", ReasoningEffort: "high"},
			SubagentTarget{},
			false,
		)
		if explicit.ReasoningEffort != "high" {
			t.Fatalf("explicit effort = %q, want high", explicit.ReasoningEffort)
		}
	})
	t.Run("Should default omitted runtime speed to normal", func(t *testing.T) {
		t.Parallel()
		target := resolveSubagentTarget(SubagentTarget{}, SubagentTarget{}, SubagentTarget{}, false)
		row := presentSubagent(&store.SessionSubagent{Origin: store.SubagentOriginDelegated})
		if target.Speed != "normal" || row.RuntimeSpeed != "normal" {
			t.Fatal(target, row)
		}
	})
	t.Run("Should inherit only matching provider runtime UT-001 UT-002", func(t *testing.T) {
		t.Parallel()
		in := SubagentTarget{
			Agent:           "claude",
			Provider:        "claude",
			Model:           "opus",
			ReasoningEffort: "xhigh",
			Speed:           "normal",
		}
		got := resolveSubagentTarget(in, SubagentTarget{}, SubagentTarget{}, false)
		if got.Model != "opus" || got.ReasoningEffort != "xhigh" || got.Agent != "claude" {
			t.Fatal(got)
		}
		got = resolveSubagentTarget(
			in,
			SubagentTarget{Provider: "codex"},
			SubagentTarget{Model: "sol", Speed: "fast"},
			false,
		)
		if got.Model != "sol" || got.ReasoningEffort != "" || got.Speed != "fast" {
			t.Fatal(got)
		}
	})
	t.Run("Should resolve the configured target runtime before falling back to the caller", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"caller", "reviewer"} {
			workspace.Config.Providers[name] = compozyconfig.ProviderConfig{
				Command: "go", AuthMode: compozyconfig.ProviderAuthModeNone,
				Models: compozyconfig.ProviderModelsConfig{
					Default:   name + "-default",
					Reasoning: compozyconfig.ProviderReasoningConfig{Apply: compozyconfig.ReasoningApplyACPOption},
				},
			}
		}
		workspace.Agents = []compozyconfig.AgentDef{
			{Name: "coder", Provider: "caller", Prompt: "Code."},
			{
				Name:            "reviewer",
				Provider:        "reviewer",
				Model:           "reviewer-model",
				ReasoningEffort: "medium",
				Prompt:          "Review.",
			},
			{
				Name:            "same-provider",
				Provider:        "caller",
				Model:           "same-provider-model",
				ReasoningEffort: "low",
				Prompt:          "Review.",
			},
			{Name: "model-only", Model: "configured-model", ReasoningEffort: "low", Prompt: "Review."},
			{Name: "no-runtime", Prompt: "Review."},
			{Name: "operator-override", Prompt: "Review."},
		}
		workspace.Config.Agents.Overrides = map[string]compozyconfig.AgentOverride{
			"operator-override": {Provider: "reviewer", Model: "override-model", ReasoningEffort: "medium"},
		}
		h.resolver.upsert(&workspace)
		runtime := managerSubagentRuntime{h.manager}
		parent := &Info{
			WorkspaceID: h.workspaceID, AgentName: "coder", Provider: "caller",
			Model: "active-model", ReasoningEffort: "high", Speed: "fast",
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "fixture-option", ValueID: "parent"}},
		}
		for _, tc := range []struct {
			name                    string
			request                 SubagentTarget
			provider, model, effort string
			inheritOptions          bool
		}{
			{"Should select a named agent on another provider", SubagentTarget{Agent: "reviewer"},
				"reviewer", "reviewer-model", "medium", false},
			{"Should select a named agent on the caller's provider", SubagentTarget{Agent: "same-provider"},
				"caller", "same-provider-model", "low", false},
			{"Should select a named agent's model with a fallback provider", SubagentTarget{Agent: "model-only"},
				"caller", "configured-model", "low", false},
			{"Should use the operator's agent runtime override", SubagentTarget{Agent: "operator-override"},
				"reviewer", "override-model", "medium", false},
			{"Should honor explicit runtime overrides", SubagentTarget{Agent: "reviewer", Provider: "caller",
				Model: "explicit-model", ReasoningEffort: "xhigh"}, "caller", "explicit-model", "xhigh", false},
			{"Should use the selected provider's defaults when only the provider is overridden",
				SubagentTarget{Agent: "reviewer", Provider: "caller"}, "caller", "caller-default", "", false},
			{"Should keep configured effort when only the same model is selected",
				SubagentTarget{Agent: "reviewer", Model: "reviewer-model"}, "reviewer", "reviewer-model", "medium", false},
			{"Should drop configured effort when a different model is selected",
				SubagentTarget{Agent: "reviewer", Model: "different-model"}, "reviewer", "different-model", "", false},
			{"Should honor explicit effort with the named agent's model",
				SubagentTarget{Agent: "reviewer", ReasoningEffort: "high"}, "reviewer", "reviewer-model", "high", false},
			{"Should keep the active runtime when reselecting the caller's provider",
				SubagentTarget{Provider: "caller"}, "caller", "active-model", "high", true},
			{"Should keep the active model when overriding only effort",
				SubagentTarget{ReasoningEffort: "medium"}, "caller", "active-model", "medium", true},
			{"Should drop the caller's effort when overriding its model",
				SubagentTarget{Model: "different-model"}, "caller", "different-model", "", true},
			{"Should inherit the caller's runtime when no target is specified", SubagentTarget{},
				"caller", "active-model", "high", true},
			{"Should inherit the caller's runtime when the named agent specifies none", SubagentTarget{Agent: "no-runtime"},
				"caller", "active-model", "high", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, err := runtime.Resolve(t.Context(), parent, tc.request)
				if err != nil {
					t.Fatalf("Resolve() error = %v", err)
				}
				if got.Provider != tc.provider || got.Model != tc.model || got.ReasoningEffort != tc.effort {
					t.Fatalf("runtime = %s/%s/%s, want %s/%s/%s",
						got.Provider, got.Model, got.ReasoningEffort, tc.provider, tc.model, tc.effort)
				}
				wantSpeed := "normal"
				var wantOptions []acp.SessionConfigOptionSelection
				if tc.inheritOptions {
					wantSpeed = string(parent.Speed)
					wantOptions = parent.ACPOptions
				}
				if got.Speed != wantSpeed || !slices.Equal(got.ACPOptions, wantOptions) {
					t.Fatalf(
						"speed and ACP options = %s, %+v; want %s, %+v",
						got.Speed,
						got.ACPOptions,
						wantSpeed,
						wantOptions,
					)
				}
			})
		}
	})
	t.Run("Should enforce pinned runtime_policy resolution rules", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"caller", "reviewer"} {
			workspace.Config.Providers[name] = compozyconfig.ProviderConfig{
				Command: "go", AuthMode: compozyconfig.ProviderAuthModeNone,
				Models: compozyconfig.ProviderModelsConfig{
					Default:   name + "-default",
					Reasoning: compozyconfig.ProviderReasoningConfig{Apply: compozyconfig.ReasoningApplyACPOption},
				},
			}
		}
		workspace.Agents = []compozyconfig.AgentDef{
			{Name: "coder", Provider: "caller", Prompt: "Code."},
			{
				Name:            "pinned-full",
				Provider:        "reviewer",
				Model:           "reviewer-model",
				ReasoningEffort: "medium",
				AgentRuntimeDefaults: &compozyconfig.AgentRuntimeDefaults{
					Speed: "fast",
				},
				Prompt: "Review.",
			},
			{Name: "provider-only", Provider: "reviewer", Prompt: "Review."},
			{
				Name:     "speed-only-provider",
				Provider: "reviewer",
				Prompt:   "Review.",
				AgentRuntimeDefaults: &compozyconfig.AgentRuntimeDefaults{
					Speed: "fast",
				},
			},
			{
				Name:                 "speed-only",
				Prompt:               "Review.",
				AgentRuntimeDefaults: &compozyconfig.AgentRuntimeDefaults{Speed: "fast"},
			},
			{Name: "model-only", Model: "configured-model", ReasoningEffort: "low", Prompt: "Review."},
			{Name: "no-runtime", Prompt: "Review."},
			{Name: "operator-override", Prompt: "Review."},
		}
		workspace.Config.Agents.Overrides = map[string]compozyconfig.AgentOverride{
			"operator-override": {Provider: "reviewer", Model: "override-model", ReasoningEffort: "medium"},
		}
		h.resolver.upsert(&workspace)
		runtime := managerSubagentRuntime{h.manager}
		parent := &Info{
			WorkspaceID: h.workspaceID, AgentName: "coder", Provider: "caller",
			Model: "active-model", ReasoningEffort: "high", Speed: "fast",
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "fixture-option", ValueID: "parent"}},
		}
		for _, tc := range []struct {
			name                           string
			request                        SubagentTarget
			provider, model, effort, speed string
		}{
			{
				"Should use the exact pin including speed when fully pinned",
				SubagentTarget{Agent: "pinned-full", RuntimePolicy: RuntimePolicyPinned},
				"reviewer", "reviewer-model", "medium", "fast",
			},
			{
				"Should use the operator override pin",
				SubagentTarget{Agent: "operator-override", RuntimePolicy: RuntimePolicyPinned},
				"reviewer", "override-model", "medium", "normal",
			},
			{
				"Should use the pinned provider and its default model when model is omitted",
				SubagentTarget{Agent: "provider-only", RuntimePolicy: RuntimePolicyPinned},
				"reviewer", "reviewer-default", "", "normal",
			},
			{
				"Should use the pinned speed when pinned with provider and speed only",
				SubagentTarget{Agent: "speed-only-provider", RuntimePolicy: RuntimePolicyPinned},
				"reviewer", "reviewer-default", "", "fast",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, err := runtime.Resolve(t.Context(), parent, tc.request)
				if err != nil {
					t.Fatalf("Resolve() error = %v", err)
				}
				if got.Provider != tc.provider || got.Model != tc.model ||
					got.ReasoningEffort != tc.effort || got.Speed != tc.speed {
					t.Fatalf("runtime = %s/%s/%s/%s, want %s/%s/%s/%s",
						got.Provider, got.Model, got.ReasoningEffort, got.Speed,
						tc.provider, tc.model, tc.effort, tc.speed)
				}
			})
		}
		t.Run("Should preserve requested acp_options under pinned", func(t *testing.T) {
			t.Parallel()
			opts := []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}}
			got, err := runtime.Resolve(t.Context(), parent, SubagentTarget{
				Agent: "pinned-full", RuntimePolicy: RuntimePolicyPinned, ACPOptions: opts,
			})
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			if !slices.Equal(got.ACPOptions, opts) {
				t.Fatalf("ACPOptions = %+v, want %+v", got.ACPOptions, opts)
			}
		})
		for _, agentName := range []string{"no-runtime", "model-only", "speed-only"} {
			t.Run("Should fail with runtime_unpinned for "+agentName, func(t *testing.T) {
				t.Parallel()
				_, err := runtime.Resolve(t.Context(), parent, SubagentTarget{
					Agent: agentName, RuntimePolicy: RuntimePolicyPinned,
				})
				detail, ok := errors.AsType[*SubagentError](err)
				if !ok || detail.Code != "runtime_unpinned" {
					t.Fatalf("Resolve(%s) error = %v, want runtime_unpinned", agentName, err)
				}
			})
		}
		t.Run(
			"Should return runtime_unpinned from Resolve rather than provider error from PermissionLimit",
			func(t *testing.T) {
				t.Parallel()
				noProviderParent := &Info{WorkspaceID: h.workspaceID, AgentName: "coder"}
				req := SubagentTarget{Agent: "no-runtime", RuntimePolicy: RuntimePolicyPinned}
				if _, err := runtime.PermissionLimit(t.Context(), noProviderParent, req); err != nil {
					t.Fatalf("PermissionLimit() error = %v, want nil", err)
				}
				_, err := runtime.Resolve(t.Context(), noProviderParent, req)
				detail, ok := errors.AsType[*SubagentError](err)
				if !ok || detail.Code != "runtime_unpinned" {
					t.Fatalf("Resolve() error = %v, want runtime_unpinned", err)
				}
			},
		)
	})
	t.Run(
		"Should reject invalid runtime_policy combinations and reserve no row on runtime_unpinned",
		func(t *testing.T) {
			t.Parallel()
			for _, target := range []SubagentTarget{
				{RuntimePolicy: "explicit", Agent: "reviewer"},
				{RuntimePolicy: RuntimePolicyPinned},
				{RuntimePolicy: RuntimePolicyPinned, Agent: "reviewer", Provider: "caller"},
				{RuntimePolicy: RuntimePolicyPinned, Agent: "reviewer", Model: "other"},
				{RuntimePolicy: RuntimePolicyPinned, Agent: "reviewer", ReasoningEffort: "high"},
				{RuntimePolicy: RuntimePolicyPinned, Agent: "reviewer", Speed: "fast"},
			} {
				req := subagentTestRequest()
				req.Target = target
				if _, err := normalizeSubagentRequest(req); !errors.Is(err, ErrSubagentInvalidRequest) {
					t.Fatalf("normalizeSubagentRequest(%+v) error = %v, want ErrSubagentInvalidRequest", target, err)
				}
			}
			s, db, runtime := newSubagentTestService(t)
			runtime.resolveErr = runtimeUnpinnedError("no-runtime")
			req := subagentTestRequest()
			req.Target = SubagentTarget{Agent: "no-runtime", RuntimePolicy: RuntimePolicyPinned}
			_, err := s.Delegate(t.Context(), req)
			detail, ok := errors.AsType[*SubagentError](err)
			if !ok || detail.Code != "runtime_unpinned" || len(db.rows) != 0 {
				t.Fatalf("Delegate() err=%v rows=%d, want runtime_unpinned and 0 rows", err, len(db.rows))
			}
		},
	)
	t.Run("Should enforce permission mode ranks UT-011", func(t *testing.T) {
		t.Parallel()
		info := &Info{EffectivePermissions: "approve-reads"}
		req := subagentTestRequest()
		req.PermissionMode = compozyconfig.PermissionModeApproveAll
		if _, _, err := subagentPermissions(
			info,
			req,
			callerSubagentLimit(info),
		); !errors.Is(
			err,
			ErrSpawnPermissionDenied,
		) {
			t.Fatal(err)
		}
		req.PermissionMode = "inherit"
		mode, _, err := subagentPermissions(info, req, callerSubagentLimit(info))
		if err != nil || mode != "approve-reads" {
			t.Fatal(mode, err)
		}
		req.PermissionMode = "deny-all"
		if _, _, err := subagentPermissions(info, req, callerSubagentLimit(info)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should bound an instance child by its own level and leave an unset mode to it", func(t *testing.T) {
		t.Parallel()
		info := &Info{EffectivePermissions: "approve-reads"}
		limit := SubagentPermissionLimit{Mode: compozyconfig.PermissionModeApproveAll, ChildOwnsLevel: true}
		req := subagentTestRequest()
		req.PermissionMode = "inherit"
		mode, _, err := subagentPermissions(info, req, limit)
		if err != nil || mode != "" {
			t.Fatal(mode, err)
		}
		req.PermissionMode = compozyconfig.PermissionModeApproveAll
		mode, _, err = subagentPermissions(info, req, limit)
		if err != nil || mode != compozyconfig.PermissionModeApproveAll {
			t.Fatal(mode, err)
		}
		limit.Mode = compozyconfig.PermissionModeApproveReads
		if _, _, err := subagentPermissions(info, req, limit); !errors.Is(err, ErrSpawnPermissionDenied) {
			t.Fatal(err)
		}
	})
	t.Run("Should distinguish omitted and empty atoms UT-012", func(t *testing.T) {
		t.Parallel()
		info := &Info{
			EffectivePermissions: "approve-reads",
			Lineage: &store.SessionLineage{
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
					Tools:          []string{"A", "B"},
					Skills:         []string{"A"},
					MCPServers:     []string{"A"},
					WorkspacePaths: []string{"A"},
				}),
			},
		}
		req := subagentTestRequest()
		_, policy, err := subagentPermissions(info, req, callerSubagentLimit(info))
		if err != nil || len(policy.Tools) != 2 {
			t.Fatal(policy, err)
		}
		req.Narrowing = &SubagentPermissionNarrowing{
			Tools:          []string{},
			Skills:         []string{},
			MCPServers:     []string{},
			WorkspacePaths: []string{},
		}
		_, policy, err = subagentPermissions(info, req, callerSubagentLimit(info))
		if err != nil || len(policy.Tools) != 0 || len(policy.Skills) != 0 || len(policy.MCPServers) != 0 ||
			len(policy.WorkspacePaths) != 0 {
			t.Fatal(policy, err)
		}
		for _, n := range []*SubagentPermissionNarrowing{{Tools: []string{"C"}}, {Skills: []string{"C"}}, {MCPServers: []string{"C"}}, {WorkspacePaths: []string{"C"}}} {
			req.Narrowing = n
			_, _, err := subagentPermissions(info, req, callerSubagentLimit(info))
			if err == nil || !strings.Contains(err.Error(), "C") {
				t.Fatal(err)
			}
		}
	})
}

// The peer pauses before start. The service owns admission, cancellation and the real local queue.
type fallbackPeer struct {
	RemoteDelegator
	db       *globaldb.GlobalDB
	dispatch func(context.Context, string) error
}

func (p *fallbackPeer) Plan(_ context.Context, row *store.SessionSubagent, _ *RemoteTarget) (DelegationPlan, error) {
	return DelegationPlan{
		Reserve: func(ctx context.Context, _ *SubagentPermissionNarrowing) (store.SessionSubagent, bool, error) {
			now := store.FormatTimestamp(row.CreatedAt)
			row.RemoteJSON = `{"computer_id":"peer"}`
			return p.db.ReserveRemoteSubagent(ctx, row, &store.SourceDelegation{
				DelegationID: "attempt", SubagentID: row.ID, Attached: 1, ComputerID: "peer",
				Phase: "sending", CreatedAt: now, UpdatedAt: now, LastContactAt: now,
			})
		},
	}, nil
}

func (p *fallbackPeer) Dispatch(ctx context.Context, id string) error {
	if p.dispatch != nil {
		return p.dispatch(ctx, id)
	}
	return nil
}

func (p *fallbackPeer) local(ctx context.Context, s *subagentService, req SubagentRequest, id string) error {
	j, err := p.db.AttachedDelegation(ctx, id)
	if err != nil {
		return err
	}
	return s.ScheduleLocal(ctx, SubagentRequest{
		Caller: req.Caller, Isolation: SubagentIsolationWorktree, BaseRef: "head",
	}, id, func() (*store.SessionSubagent, error) {
		next := j
		next.Attached, next.Phase = 0, "closed"
		var saved *store.SessionSubagent
		err := p.db.SaveSourceDelegation(ctx, &j, &next, func(row *store.SessionSubagent) error {
			row.RemoteJSON = ""
			row.PlacementJSON = `{"reason":"all_full"}`
			saved = row
			return nil
		})
		return saved, err
	})
}

type failFirstQueueRead struct {
	store.SubagentStore
	failed bool
}

func (db *failFirstQueueRead) GetSubagent(ctx context.Context, ws, id string) (store.SessionSubagent, error) {
	if !db.failed {
		db.failed = true
		return store.SessionSubagent{}, context.DeadlineExceeded
	}
	return db.SubagentStore.GetSubagent(ctx, ws, id)
}

func fallbackAfterTurn(t *testing.T, s *subagentService, peer *fallbackPeer, req SubagentRequest,
	id, scenario string, parent *Session) {
	t.Helper()
	ctx := t.Context()
	manager := s.starts.manager
	switch scenario {
	case "new runtime":
		parent.RuntimeGeneration++
		if err := peer.local(ctx, s, req, id); !errors.Is(err, ErrSubagentParentNotActive) {
			t.Fatalf("replacement runtime: %v", err)
		}
		if _, err := peer.db.AttachedDelegation(ctx, id); err != nil {
			t.Fatalf("lost remote ownership: %v", err)
		}
		return
	case "queued":
		_, release, err := manager.BeginSlot(ctx, "local", "", 1)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
	default:
		slot, err := manager.ReserveSlot(SlotRequest{Owner: "local", RequestID: id}, 1)
		if err != nil {
			t.Fatal(err)
		}
		ctx = WithSubagentSlot(ctx, slot, 1)
	}
	if scenario == "read failure" {
		s.store = &failFirstQueueRead{SubagentStore: peer.db}
	}
	if err := peer.local(ctx, s, req, id); err != nil {
		t.Fatal(err)
	}
}

func assertLocalFallback(t *testing.T, s *subagentService, runtime *subagentTestRuntime, id, scenario string) {
	t.Helper()
	row, err := s.Get(t.Context(), "ws", id)
	if err != nil || row.ID != id || row.RemoteJSON != "" || s.inFlight(id) || len(s.fallbacks) != 0 ||
		s.starts.manager.OccupiedSlots() != 0 {
		t.Fatalf("local ownership: %+v, %v", row, err)
	}
	switch scenario {
	case "full queue", "worktree failure", "read failure":
		if row.Status != store.SubagentStatusFailed || row.SettledAt == nil || row.WakeMessageID == nil ||
			len(runtime.queues) != 1 || len(runtime.spawned) != 0 {
			t.Fatalf("failed fallback: %+v, wakes %d", row, len(runtime.queues))
		}
	default:
		if row.Status != store.SubagentStatusRunning || len(runtime.spawned) != 1 || len(runtime.admitted) != 1 ||
			runtime.spawned[0].queuedGrant == nil || !strings.Contains(runtime.admitted[id], "Review this change") {
			t.Fatalf("local start: %+v, starts %d, prompts %v", row, len(runtime.spawned), runtime.admitted)
		}
		if scenario == "wait" {
			settleTestChild(t, s, runtime, &row)
			if len(runtime.queues) != 1 {
				t.Fatalf("completion wakes after yield = %d", len(runtime.queues))
			}
		}
	}
}

// Replay the persisted capture with a fresh service and an already claimed wake.
func retryCapturedFiles(t *testing.T, files subagentFiles, captured *store.SessionSubagent, expired bool) {
	t.Helper()
	ctx := t.Context()
	h := newDeriveHarness(t)
	parent := createSession(t, h.harness)
	t.Cleanup(func() { reportSessionStop(t, h.harness, parent.ID) })
	row, _, err := h.db.ReserveSubagent(ctx, &store.SessionSubagent{
		ID: captured.ID, WorkspaceID: h.workspaceID, ParentSessionID: parent.ID, ParentTurnID: "turn",
		Origin: store.SubagentOriginDelegated, IdempotencyKey: "return", RequestFingerprint: "return",
		WakePolicy: store.SubagentWakePolicySettledOnly, Depth: 1, Isolation: SubagentIsolationWorktree,
		FilesJSON: captured.FilesJSON, CreatedAt: captured.CreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, changed, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
		ID:             row.ID,
		Status:         captured.Status,
		Result:         new("answer"),
		SettledAt:      *captured.SettledAt,
		FileReturnJSON: captured.FileReturnJSON,
	})
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if _, err := h.db.OpenOrJoinWake(ctx, parent.ID, []string{row.ID}, "original-wake"); err != nil {
		t.Fatal(err)
	}
	s, _, _ := newSubagentTestService(t)
	s.store, s.files = h.db, files
	deadline := captured.SettledAt.Add(14 * 24 * time.Hour)
	s.now = func() time.Time {
		if expired {
			return deadline
		}
		return deadline.Add(-time.Second)
	}
	before, err := h.db.GetSubagentByID(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.RetryReturn(ctx, row.WorkspaceID, row.ID)
	if expired {
		if !errors.Is(err, ErrReturnExpired) {
			t.Fatal(err)
		}
	} else {
		if err != nil {
			t.Fatal(err)
		}
		result := SubagentFileReturn(&got.SessionSubagent)
		if result == nil || result.State != fileReturnReturned || result.ExpiresAt != nil || result.FilesTotal != 1 ||
			result.Bytes != 5 {
			t.Fatal(result)
		}
		assertMoveRecoveryFile(t, filepath.Join(result.Path, "pkg", "report"), "after")
		if _, err := s.RetryReturn(ctx, row.WorkspaceID, row.ID); !errors.Is(err, ErrReturnNotNeeded) {
			t.Fatal(err)
		}
		if err := h.db.PublishLocalSubagentFiles(ctx, &before, "stale"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(files.root, row.ID, retainedFilesDir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	saved, err := h.db.GetSubagentByID(ctx, row.ID)
	if err != nil || saved.Status != before.Status || saved.Result == nil || *saved.Result != "answer" ||
		saved.SettledAt == nil || !saved.SettledAt.Equal(*before.SettledAt) || !saved.UpdatedAt.Equal(before.UpdatedAt) ||
		saved.Delivery != before.Delivery || saved.WakeMessageID == nil || *saved.WakeMessageID != "original-wake" {
		t.Fatal(saved, err)
	}
	wakes, err := h.db.ListOpenWakes(ctx)
	if err != nil || len(wakes) != 1 || wakes[0].WakeMessageID != "original-wake" {
		t.Fatal(wakes, err)
	}
}

// Delegation owns one durable reservation and one cancelable start for each idempotency key.
func TestSubagentStartAdmission(t *testing.T) {
	t.Parallel()

	newService := func(t *testing.T, hardLimit int) (*subagentService, *subagentTestRuntime, *Session) {
		t.Helper()
		s, _, runtime := newSubagentTestService(t)
		parent := &Session{ID: "parent", WorkspaceID: "ws", State: StateActive, currentTurnID: "turn"}
		s.now = time.Now
		manager := &Manager{
			now: s.now, sessions: map[string]*Session{"parent": parent}, workAdmission: &admission.Gate{},
		}
		WithAgentLimit(hardLimit)(manager)
		s.workAdmission = manager.workAdmission
		s.starts = newSubagentStartQueue(manager)
		return s, runtime, parent
	}

	for _, scenario := range []string{
		"immediate", "queued", "wait", "full queue", "worktree failure", "read failure", "new runtime",
	} {
		t.Run("Should keep one accepted local fallback: "+scenario+" (UT-050, IT-010, IT-018)", func(t *testing.T) {
			t.Parallel()
			db := openManagerInputQueueStore(t)
			s, runtime, parent := newService(t, 1)
			h := &harness{workspaceID: "ws", workspaceName: "Project", workspace: t.TempDir()}
			registerManagerInputQueueWorkspace(t, db, h)
			registerManagerInputQueueSession(t, db, h, parent)
			registerManagerInputQueueSession(t, db, h, &Session{ID: "child-1"})
			s.store = db
			peer := &fallbackPeer{db: db}
			s.BindRemote(peer)
			tree := &subagentWorktreeStub{}
			switch scenario {
			case "worktree failure":
				tree.provisionErr = testSubagentError()
			case "immediate", "queued", "wait":
				tree.worktree = SubagentWorktree{ID: "isolated", BaseRef: "head"}
			}
			s.worktrees = tree
			// Only the test releases the queue after it inspects the pending reservation.
			s.starts.running = true
			var workers sync.WaitGroup
			s.launch = workers.Go
			if scenario == "full queue" {
				WithSubagentStartLimits(1, 1)(s)
				blocker := subagentTestRequest()
				blocker.IdempotencyKey = "blocker"
				requireSubagent(t, s, blocker)
			}
			req := subagentTestRequest()
			req.Isolation = SubagentIsolationWorktree
			req.Remote = &RemoteTarget{}
			if scenario == "wait" {
				req.Mode, req.Timeout = SubagentModeWait, 5*time.Second
				peer.dispatch = func(ctx context.Context, id string) error {
					return peer.local(ctx, s, req, id)
				}
			}
			accepted := requireSubagent(t, s, req)
			workers.Wait()
			if accepted.Status != store.SubagentStatusQueued || accepted.WaitTimedOut ||
				accepted.WakePolicy != store.SubagentWakePolicyAlways {
				t.Fatalf("accepted result: %+v", accepted)
			}
			parent.setCurrentTurnID("")
			snap := runtime.snapshots[parent.ID]
			snap.Active, snap.TurnID = false, ""
			runtime.snapshots[parent.ID] = snap
			if scenario != "wait" {
				fallbackAfterTurn(t, s, peer, req, accepted.ID, scenario, parent)
				workers.Wait()
			}
			if scenario == "new runtime" {
				return
			}
			if scenario == "queued" || scenario == "wait" {
				if len(s.starts.pending) != 1 || len(runtime.spawned) != 0 {
					t.Fatalf("pending %d, spawned %d", len(s.starts.pending), len(runtime.spawned))
				}
				s.drainSubagentStarts()
				workers.Wait()
			}
			assertLocalFallback(t, s, runtime, accepted.ID, scenario)
		})
	}

	t.Run("Should queue automatic work once when all slots are full (IT-010)", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, parent := newService(t, 1)
			s.worktrees = &subagentWorktreeStub{worktree: SubagentWorktree{ID: "isolated"}}
			req := subagentTestRequest()
			req.Isolation = SubagentIsolationWorktree
			req.Place = func(_ context.Context, r *SubagentRequest) error {
				r.Remote = &RemoteTarget{Local: store.ComputerPlacement{Reason: "all_full"}}
				return nil
			}
			row := requireSubagent(t, s, req)
			again := requireSubagent(t, s, req)
			synctest.Wait()
			if row.Status != store.SubagentStatusQueued || again.ID != row.ID || len(s.starts.pending) != 1 ||
				row.PlacementJSON == "" || len(runtime.spawned) != 0 {
				t.Fatalf("expected one queued row, got %+v and %+v", row, again)
			}
			parent.setCurrentTurnID("")
			time.Sleep(agentLimitPollInterval)
			synctest.Wait()
			if len(runtime.spawned) != 1 || len(runtime.admitted) != 1 || len(s.starts.pending) != 0 {
				t.Fatalf(
					"starts %d, prompts %d, queued %d",
					len(runtime.spawned),
					len(runtime.admitted),
					len(s.starts.pending),
				)
			}
		})
	})

	const interruptedCapture = "interrupted settlement"
	const captureFile = "capture failure"
	const captureDirectory = "capture directory collision"
	for _, action := range []string{"start", "restart", "restart without files", "cancel", "delete", "too large", "return failure", "expired return", captureFile, captureDirectory, interruptedCapture} {
		t.Run("Should preserve the file snapshot and clean the queue on "+action+" UT-053 UT-036", func(t *testing.T) {
			t.Parallel()
			s, runtime, _ := newService(t, 1)
			// Hold the queue until the test supplies the next scheduling or boot event.
			s.starts.running = true
			root, child, home := t.TempDir(), t.TempDir(), t.TempDir()
			runner, err := worktree.NewRealGitRunner(10 * time.Second)
			if err != nil {
				t.Fatal(err)
			}
			git := func(args ...string) string { return runMoveRecoveryGit(t, runner, root, args...) }
			git("init", "-b", "main")
			if err = os.WriteFile(filepath.Join(root, ".gitignore"), []byte("report\n"), 0600); err != nil {
				t.Fatal(err)
			}
			git("add", ".gitignore")
			git(
				"-c",
				"user.name=Tester",
				"-c",
				"user.email=test@example.test",
				"-c",
				"commit.gpgsign=false",
				"commit",
				"-m",
				"ignore report",
			)
			sha := git("rev-parse", "HEAD")
			git("worktree", "add", "--detach", child, sha)
			service := worktree.NewService(
				nil,
				runner,
				worktree.WithWorkspaceResolver(moveRecoveryResolver{worktree.Workspace{ID: "ws", Root: root}}),
			)
			t.Cleanup(service.Close)
			WithSubagentFiles(home, func() *worktree.Service { return service })(s)
			parent := runtime.snapshots["parent"]
			parent.Info.Workspace = root
			parent.CWD = filepath.Join(root, "pkg")
			if err = os.Mkdir(parent.CWD, 0700); err != nil {
				t.Fatal(err)
			}
			runtime.snapshots["parent"] = parent
			wt := &subagentWorktreeStub{}
			s.worktrees = wt
			req := subagentTestRequest()
			req.Isolation = SubagentIsolationWorktree
			if action != "restart without files" {
				req.Files = []string{"report"}
			}
			src := filepath.Join(parent.CWD, "report")
			if err = os.WriteFile(src, []byte("first"), 0600); err != nil {
				t.Fatal(err)
			}
			row := requireSubagent(t, s, req)
			if row.Status != store.SubagentStatusQueued || len(s.starts.pending) != 1 {
				t.Fatal(row)
			}
			folder := filepath.Join(home, "subagents", row.ID)
			if req.Files != nil {
				assertMoveRecoveryFile(t, filepath.Join(folder, "in", "pkg", "report"), "first")
			}
			if err = os.Remove(src); err != nil {
				t.Fatal(err)
			}
			if again := requireSubagent(t, s, req); again.ID != row.ID {
				t.Fatal(again)
			}
			actor := SubagentActor{Kind: SubagentActorOperator}
			switch action {
			case "restart", "restart without files":
				s.starts.remove(row.ID)
				orphan := filepath.Join(home, "subagents", "sub-0000000000000000")
				if err = os.MkdirAll(filepath.Join(orphan, "in"), 0700); err != nil {
					t.Fatal(err)
				}
				if err = s.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if _, err = os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("orphaned pack survived recovery", err)
				}
				got, err := s.store.GetSubagentByID(t.Context(), row.ID)
				if err != nil || got.Status != store.SubagentStatusFailed || got.Error == nil ||
					*got.Error != "delegation interrupted" ||
					got.Delivery == store.SubagentDeliveryNone {
					t.Fatal(got, err)
				}
			case "cancel":
				if _, err = s.Cancel(t.Context(), actor, row.ID, ""); err != nil {
					t.Fatal(err)
				}
			case "delete":
				if err = s.Delete(t.Context(), actor, "ws", row.ID, SubagentDeleteOptions{}); err != nil {
					t.Fatal(err)
				}
			default:
				wt.worktree = SubagentWorktree{ID: "wt", Path: child, BaseSHA: sha, Branch: "files", BaseRef: sha}
				start := s.starts.pending[0]
				s.starts.pending = nil
				s.runQueuedSubagent(start, nil)
				running, err := s.Get(t.Context(), "ws", row.ID)
				if err != nil || running.ChildSessionID == nil || len(wt.requests) != 1 ||
					wt.requests[0].BaseRef != sha ||
					!strings.Contains(runtime.admitted[row.ID], "report") {
					t.Fatal(running, err)
				}
				dest := filepath.Join(child, "pkg", "report")
				assertMoveRecoveryFile(t, dest, "first")
				if err = s.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(dest, []byte("after"), 0600); err != nil {
					t.Fatal(err)
				}
				if action == "too large" {
					if err = os.Truncate(dest, worktree.MaxPackBytes+1); err != nil {
						t.Fatal(err)
					}
				}
				conflict := filepath.Join(folder, retainedFilesDir)
				switch action {
				case interruptedCapture:
					// Discard the first settlement write after capture, before files can publish.
					blocked := filepath.Join(folder, returnedFilesDir)
					if err := os.WriteFile(blocked, []byte("busy"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(dest, []byte("earlier"), 0600); err != nil {
						t.Fatal(err)
					}
					_ = s.collectFiles(t.Context(), &running.SessionSubagent, s.now())
					assertMoveRecoveryFile(t, filepath.Join(conflict, "pkg", "report"), "earlier")
					if err := os.Remove(blocked); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(dest, []byte("after"), 0600); err != nil {
						t.Fatal(err)
					}
				case captureDirectory:
					// Even a directory with matching output bytes belongs to the original writer.
					if err := os.MkdirAll(filepath.Join(conflict, "pkg"), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(
						filepath.Join(conflict, "pkg", "report"),
						[]byte("after"),
						0600,
					); err != nil {
						t.Fatal(err)
					}
					conflict = filepath.Join(conflict, "keep")
					fallthrough
				case captureFile:
					if err := os.WriteFile(conflict, []byte("existing"), 0600); err != nil {
						t.Fatal(err)
					}
				case "return failure", "expired return":
					if err := os.WriteFile(
						filepath.Join(folder, returnedFilesDir),
						[]byte("existing"),
						0600,
					); err != nil {
						t.Fatal(err)
					}
				}
				settleTestChild(t, s, runtime, &running)
				got, err := s.store.GetSubagentByID(t.Context(), row.ID)
				if err != nil || got.Status != store.SubagentStatusCompleted {
					t.Fatal(got, err)
				}
				files := SubagentFileReturn(&got)
				if action == captureFile || action == captureDirectory {
					assertMoveRecoveryFile(t, conflict, "existing")
					if files == nil || files.State != "failed" || files.ExpiresAt != nil {
						t.Fatal(files)
					}
					if _, err := s.RetryReturn(t.Context(), "ws", row.ID); !errors.Is(err, ErrReturnNotNeeded) {
						t.Fatal(err)
					}
					if err := s.Recover(t.Context()); err != nil {
						t.Fatal(err)
					}
					assertMoveRecoveryFile(t, conflict, "existing")
					restarted, _, _ := newSubagentTestService(t)
					restarted.files, restarted.store = s.files, s.store
					restarted.now = func() time.Time { return got.SettledAt.Add(15 * 24 * time.Hour) }
					restarted.sweepSubagentPack(t.Context(), row.ID)
					assertMoveRecoveryFile(t, conflict, "existing")
					break
				}
				if action == "return failure" || action == "expired return" {
					if files == nil || files.State != "failed" || files.ExpiresAt == nil || got.SettledAt == nil ||
						files.ExpiresAt.Sub(*got.SettledAt) != 14*24*time.Hour {
						t.Fatal(files)
					}
					assertMoveRecoveryFile(t, filepath.Join(folder, "files"), "existing")
					if err := os.WriteFile(dest, []byte("modified after settlement"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(filepath.Join(folder, "files")); err != nil {
						t.Fatal(err)
					}
					retryCapturedFiles(t, s.files, &got, action == "expired return")
					break
				}
				if files == nil || files.ExpiresAt != nil {
					t.Fatal(files)
				}
				if action == "too large" {
					if files.State != "too_large" || files.Path != child {
						t.Fatal(files)
					}
					if _, err = os.Stat(filepath.Join(folder, "files")); !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
				} else {
					if files.State != "returned" || files.FilesTotal != 1 || files.Bytes != 5 {
						t.Fatal(files)
					}
					assertMoveRecoveryFile(t, filepath.Join(folder, "files", "pkg", "report"), "after")
					if _, err := os.Stat(conflict); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("capture after settlement: %v", err)
					}
					if err = s.Delete(t.Context(), actor, "ws", row.ID, SubagentDeleteOptions{}); err != nil {
						t.Fatal(err)
					}
					if _, err = os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
				}
			}
			if _, err = os.Stat(filepath.Join(folder, "in")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
	t.Run("Should retain 50 requests in order across a parent turn and skip canceled requests", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, parent := newService(t, 1)
			WithSubagentStartLimits(1, 50)(s)
			var expected []string
			for i := range 50 {
				req := subagentTestRequest()
				req.IdempotencyKey = fmt.Sprintf("request-%d", i)
				row := requireSubagent(t, s, req)
				if row.Status != store.SubagentStatusQueued || row.ChildSessionID != nil || row.PendingTask != nil {
					t.Fatalf("Delegate(%d) = %+v, want a queued reservation", i, row)
				}
				if again := requireSubagent(
					t,
					s,
					req,
				); again.ID != row.ID ||
					again.Status != store.SubagentStatusQueued {
					t.Fatalf("Delegate(replay %d) = %+v", i, again)
				}
				expected = append(expected, row.ID)
			}
			if _, err := s.Cancel(
				t.Context(),
				SubagentActor{Kind: SubagentActorOperator},
				expected[4],
				"",
			); err != nil {
				t.Fatal(err)
			}
			expected = slices.Delete(expected, 4, 5)
			time.Sleep(spawnAgentLimitWait + agentLimitPollInterval)
			synctest.Wait()
			if len(runtime.spawned) != 0 {
				t.Fatalf("starts at the limit = %d, want none", len(runtime.spawned))
			}
			parent.setCurrentTurnID("")
			runtime.snapshots["parent"] = subagentSnapshot{Info: runtime.snapshots["parent"].Info}
			if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(agentLimitPollInterval)
			synctest.Wait()
			if len(runtime.spawned) != len(expected) || len(runtime.admitted) != len(expected) {
				t.Fatalf(
					"starts = %d, prompts = %d, want %d each",
					len(runtime.spawned),
					len(runtime.admitted),
					len(expected),
				)
			}
			for i, opts := range runtime.spawned {
				if opts.IdempotencyKey != expected[i] || opts.queuedGrant == nil || opts.queuedGrant.parent != parent ||
					!parent.permitsSubagentStart(&opts) {
					t.Fatalf("start %d = %s, want %s on the same parent", i, opts.IdempotencyKey, expected[i])
				}
			}
			if s.starts.starting != 0 || len(s.flights) != 0 || s.starts.manager.workingAgents("") != 0 {
				t.Fatal("a completed launch retained admission capacity")
			}
		})
	})

	t.Run("Should return queued with a wake when the waiting parent holds the last slot", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, parent := newService(t, 1)
			req := subagentTestRequest()
			req.Mode = SubagentModeWait
			before := time.Now()
			row := requireSubagent(t, s, req)
			if row.Status != store.SubagentStatusQueued || row.WakePolicy != store.SubagentWakePolicyAlways ||
				row.WaitTimedOut || !time.Now().Equal(before) {
				t.Fatalf("waiting parent received %+v after %v", row, time.Since(before))
			}
			parent.setCurrentTurnID("")
			time.Sleep(agentLimitPollInterval)
			synctest.Wait()
			if len(runtime.admitted) != 1 || len(s.starts.waiting) != 0 {
				t.Fatalf("admissions = %v, waiters = %v", runtime.admitted, s.starts.waiting)
			}
		})
	})

	t.Run("Should reject a wider child after a change to the original or live authority", func(t *testing.T) {
		t.Parallel()
		parent := &Session{ID: "parent", State: StateActive, WorkspaceID: "ws", RuntimeGeneration: 3}
		original := &Info{ID: "parent", State: StateActive, WorkspaceID: "ws", RuntimeGeneration: 3}
		ceiling := store.SessionPermissionPolicy{Tools: []string{"read"}}
		grant := newSubagentStartGrant(parent, original, &ceiling)
		opts := SpawnOpts{queuedGrant: grant, ParentTurnID: "turn"}
		if err := opts.validateSpawnAuthority(ceiling, ceiling); err != nil {
			t.Fatal(err)
		}
		wide := store.SessionPermissionPolicy{Tools: []string{"read", "write"}}
		if err := opts.validateSpawnAuthority(wide, wide); !errors.Is(err, ErrSpawnPermissionDenied) {
			t.Fatalf("wider original authority error = %v", err)
		}
		if err := opts.validateSpawnAuthority(
			store.SessionPermissionPolicy{},
			ceiling,
		); !errors.Is(
			err,
			ErrSpawnPermissionDenied,
		) {
			t.Fatalf("revoked live authority error = %v", err)
		}
		parent.RuntimeGeneration++
		if err := opts.validateSpawnAuthority(ceiling, ceiling); !errors.Is(err, ErrSubagentParentNotActive) {
			t.Fatalf("rebound runtime error = %v", err)
		}
		parent.RuntimeGeneration--
		grant.revoked.Store(true)
		if parent.permitsSubagentStart(&opts) {
			t.Fatal("revoked launch still held a grant")
		}
	})

	t.Run("Should bound simultaneous starts before provisioning a worktree", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, _ := newService(t, 0)
			WithSubagentStartLimits(1, 1)(s)
			worktrees := &subagentWorktreeStub{worktree: SubagentWorktree{ID: "isolated"}}
			s.worktrees = worktrees
			runtime.spawnBlock = make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, err := s.Delegate(t.Context(), subagentTestRequest())
				done <- err
			}()
			synctest.Wait()
			req := subagentTestRequest()
			req.IdempotencyKey = "second"
			req.Isolation = SubagentIsolationWorktree
			second := requireSubagent(t, s, req)
			if second.Status != store.SubagentStatusQueued || len(worktrees.requests) != 0 || s.starts.starting != 1 {
				t.Fatalf("second = %+v, worktrees = %v, starts = %d", second, worktrees.requests, s.starts.starting)
			}
			req.IdempotencyKey = "overflow"
			req.Isolation = subagentIsolationShared
			overflow := requireSubagent(t, s, req)
			if overflow.Status != store.SubagentStatusFailed || overflow.Error == nil {
				t.Fatalf("overflow = %+v, want a terminal refusal", overflow)
			}
			close(runtime.spawnBlock)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if len(worktrees.requests) != 1 || len(runtime.admitted) != 2 || runtime.admitted[second.ID] == "" {
				t.Fatalf("worktrees = %v, admissions = %v", worktrees.requests, runtime.admitted)
			}
		})
	})

	// A checkout can commit at the instant a blocked provision receives cancellation.
	// Deletion must keep the ownership row available through SafeRollback.
	for _, tc := range []struct {
		name                 string
		remove, failRollback bool
	}{
		{name: "Should cancel provision and retain a canceled reservation"},
		{name: "Should join rollback before deleting a dequeued reservation", remove: true},
		{name: "Should retain the retry marker when rollback fails during deletion", remove: true, failRollback: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, runtime, parent := newService(t, 1)
				actor := SubagentActor{Kind: SubagentActorOperator}
				hook := &subagentTestHook{}
				s.settled = hook
				worktrees := &subagentWorktreeStub{worktree: SubagentWorktree{ID: "isolated", BaseSHA: "base"}}
				var logs strings.Builder
				if tc.failRollback {
					worktrees.errorRollback = errors.New("checkout lock unavailable")
					s.logger = slog.New(slog.NewTextHandler(&logs, nil))
				}
				s.worktrees = worktrees
				req := subagentTestRequest()
				req.Isolation = SubagentIsolationWorktree
				row := requireSubagent(t, s, req)
				if row.Status != store.SubagentStatusQueued {
					t.Fatalf("reservation = %+v", row)
				}
				release := make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				var canceled, rollingBack bool
				worktrees.onProvision = func(ctx context.Context) {
					select {
					case <-ctx.Done():
						canceled = true
					case <-release:
					}
				}
				worktrees.onRollback = func(ctx context.Context, ws, id, run, base string) {
					if ctx.Err() != nil || ws != "ws" || id != "isolated" || run != row.ID || base != "base" {
						t.Errorf("rollback = %s/%s run %s at %s, context error = %v", ws, id, run, base, ctx.Err())
					}
					rollingBack = true
					<-release
				}
				parent.setCurrentTurnID("")
				time.Sleep(agentLimitPollInterval)
				synctest.Wait()
				if len(worktrees.requests) != 1 {
					t.Fatalf("provision requests = %v", worktrees.requests)
				}
				done := make(chan error, 1)
				go func() {
					if tc.remove {
						done <- s.Delete(t.Context(), actor, "ws", row.ID, SubagentDeleteOptions{})
						return
					}
					_, err := s.Cancel(t.Context(), actor, row.ID, "")
					done <- err
				}()
				synctest.Wait()
				inProgress, err := s.store.GetSubagent(t.Context(), "ws", row.ID)
				if err != nil || !canceled || !rollingBack || inProgress.WorktreeState().ID != "isolated" ||
					inProgress.WorktreeState().Cleanup != subagentCheckoutCleanupPending || (tc.remove && len(done) != 0) {
					t.Fatalf(
						"canceled = %t, rollback = %t, reservation = %+v, error = %v",
						canceled,
						rollingBack,
						inProgress,
						err,
					)
				}
				unblock()
				err = <-done
				synctest.Wait()
				if tc.failRollback {
					// Delete reports the durable marker. The worker records the rollback cause.
					want := fmt.Sprintf("checkout cleanup is pending for %q", row.ID)
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("delete error = %v, want %q", err, want)
					}
					if !strings.Contains(logs.String(), worktrees.errorRollback.Error()) {
						t.Fatalf("missing rollback cause in %q", logs.String())
					}
				} else if err != nil {
					t.Fatalf("cancel or delete error = %v", err)
				}
				after, readErr := s.store.GetSubagent(t.Context(), "ws", row.ID)
				switch {
				case tc.failRollback:
					if readErr != nil || after.WorktreeState().Cleanup != subagentCheckoutCleanupPending {
						t.Fatalf("lost cleanup marker: %+v, error = %v", after, readErr)
					}
				case tc.remove:
					if !errors.Is(readErr, store.ErrSubagentNotFound) || hook.calls != 0 || len(runtime.queues) != 0 {
						t.Fatalf(
							"deleted row = %+v, error = %v, hooks = %d, wakes = %v",
							after,
							readErr,
							hook.calls,
							runtime.queues,
						)
					}
				default:
					if readErr != nil || after.Status != store.SubagentStatusCanceled ||
						after.WorktreeState().Cleanup != "done" {
						t.Fatalf("canceled row = %+v, error = %v", after, readErr)
					}
				}
				if worktrees.rollbacks != 1 || len(runtime.spawned) != 0 || s.inFlight(row.ID) ||
					s.starts.starting != 0 {
					t.Fatalf(
						"rollbacks = %d, starts = %d, slots = %d",
						worktrees.rollbacks,
						len(runtime.spawned),
						s.starts.starting,
					)
				}
				if tc.failRollback {
					worktrees.errorRollback = nil
					if err := s.recoverIsolationCleanup(t.Context()); err != nil {
						t.Fatal(err)
					}
					if err := s.Delete(
						t.Context(),
						actor,
						"ws",
						row.ID,
						SubagentDeleteOptions{},
					); err != nil ||
						worktrees.rollbacks != 2 {
						t.Fatalf("delete after recovery = %v, rollback attempts = %d", err, worktrees.rollbacks)
					}
				}
			})
		})
	}

	t.Run("Should admit one start per sample after the maximum pressure wait", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, _ := newService(t, 0)
			monitor := admission.NewLoadMonitor(admission.LoadMonitorConfig{
				Threshold: 1, LogicalCPUs: 4, MaxWait: 2 * time.Second, Interval: 5 * time.Second,
				Sample:       func() (float64, error) { return 20, nil },
				SampleMemory: func() (admission.MemorySnapshot, error) { return admission.MemorySnapshot{}, nil },
			})
			if err := monitor.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := monitor.Shutdown(context.Background()); err != nil {
					t.Error(err)
				}
			})
			s.workAdmission.(*admission.Gate).SetLoadMonitor(monitor)
			for i := range 2 {
				req := subagentTestRequest()
				req.IdempotencyKey = fmt.Sprintf("pressured-%d", i)
				if row := requireSubagent(t, s, req); row.Status != store.SubagentStatusQueued {
					t.Fatalf("pressured request = %+v", row)
				}
			}
			spawnCount := func() int {
				runtime.mu.Lock()
				defer runtime.mu.Unlock()
				return len(runtime.spawned)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if got := spawnCount(); got != 0 {
				t.Fatalf("starts before the pressure bound = %d, want none", got)
			}
			time.Sleep(3 * time.Second)
			synctest.Wait()
			if got := spawnCount(); got != 1 {
				t.Fatalf("starts during the first sample = %d, want 1", got)
			}
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if got := spawnCount(); got != 2 {
				t.Fatalf("starts after the second sample = %d, want 2", got)
			}
		})
	})

	t.Run("Should wake the parent once after a queued hook denial", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, parent := newService(t, 1)
			runtime.spawnErr = ErrSubagentCapabilityDenied
			row := requireSubagent(t, s, subagentTestRequest())
			parent.setCurrentTurnID("")
			time.Sleep(agentLimitPollInterval)
			synctest.Wait()
			failed, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || failed.Status != store.SubagentStatusFailed || len(runtime.queues) != 1 ||
				len(runtime.admitted) != 0 {
				t.Fatalf("failed delegation = %+v, wakes = %v, error = %v", failed, runtime.queues, err)
			}
		})
	})

	for _, tc := range []struct {
		name, status string
	}{
		{"Should settle a waiting delegate after cancellation of its last queued child", store.SubagentStatusCanceled},
		{"Should settle a waiting delegate after its last child fails before link", store.SubagentStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, runtime, _ := newService(t, 2)
				first := requireSubagent(t, s, subagentTestRequest())
				child := &Session{
					ID:            *first.ChildSessionID,
					WorkspaceID:   "ws",
					State:         StateActive,
					currentTurnID: "child-turn",
				}
				s.starts.manager.sessions[child.ID] = child
				runtime.snapshots[child.ID].Info.EffectivePermissions = runtime.snapshots["parent"].Info.EffectivePermissions
				req := subagentTestRequest()
				req.Caller.SessionID, req.Caller.TurnID = child.ID, "child-turn"
				leaf := requireSubagent(t, s, req)
				if leaf.Status != store.SubagentStatusQueued || leaf.ChildSessionID != nil {
					t.Fatalf("leaf = %+v, want an unlinked reservation", leaf)
				}
				settleTestChild(t, s, runtime, &first)
				waiting, err := s.Get(t.Context(), "ws", first.ID)
				if err != nil || waiting.WorkState != store.SubagentWorkStateWaitingForChildren {
					t.Fatalf("parent before settlement = %+v, error = %v", waiting, err)
				}
				if tc.status == store.SubagentStatusCanceled {
					if _, err := s.Cancel(
						t.Context(),
						SubagentActor{Kind: SubagentActorOperator},
						leaf.ID,
						"",
					); err != nil {
						t.Fatal(err)
					}
				} else {
					runtime.spawnErr = ErrSubagentCapabilityDenied
					child.setCurrentTurnID("")
					time.Sleep(agentLimitPollInterval)
				}
				synctest.Wait()
				last, err := s.Get(t.Context(), "ws", leaf.ID)
				if err != nil || last.Status != tc.status || last.ChildSessionID != nil {
					t.Fatalf("leaf = %+v, error = %v", last, err)
				}
				done, err := s.Get(t.Context(), "ws", first.ID)
				if err != nil || done.Status != store.SubagentStatusCompleted ||
					done.WorkState != store.SubagentWorkStateResultAvailable ||
					done.Delivery != store.SubagentDeliveryClaimed {
					t.Fatalf("parent after settlement = %+v, error = %v", done, err)
				}
			})
		})
	}

	t.Run("Should cancel an interrupted turn before a queued launch", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, parent := newService(t, 1)
			row := requireSubagent(t, s, subagentTestRequest())
			if err := s.OnParentTurnInterrupted(t.Context(), "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			parent.setCurrentTurnID("")
			synctest.Wait()
			canceled, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || canceled.Status != store.SubagentStatusCanceled || len(runtime.spawned) != 0 ||
				s.inFlight(row.ID) {
				t.Fatalf("canceled delegation = %+v, error = %v", canceled, err)
			}
		})
	})

	t.Run("Should reject a new parent generation and drain queued work without a start", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, runtime, _ := newService(t, 1)
			row := requireSubagent(t, s, subagentTestRequest())
			m := s.starts.manager
			m.mu.Lock()
			m.sessions["parent"] = &Session{ID: "parent", State: StateActive, WorkspaceID: "ws"}
			m.mu.Unlock()
			time.Sleep(agentLimitPollInterval)
			synctest.Wait()
			failed, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || failed.Status != store.SubagentStatusFailed || len(runtime.spawned) != 0 {
				t.Fatalf("stale delegation = %+v, error = %v", failed, err)
			}
			m.sessions["parent"].setCurrentTurnID("turn")
			req := subagentTestRequest()
			req.IdempotencyKey = "drain"
			row = requireSubagent(t, s, req)
			s.workAdmission.(*admission.Gate).Drain()
			time.Sleep(agentLimitPollInterval)
			synctest.Wait()
			failed, err = s.Get(t.Context(), "ws", row.ID)
			if err != nil || failed.Status != store.SubagentStatusFailed || len(runtime.spawned) != 0 ||
				s.inFlight(row.ID) {
				t.Fatalf("drained delegation = %+v, error = %v", failed, err)
			}
		})
	})
}

// Invariant: one semantic request owns one child, failure cleanup, and one terminal event; owner: service.
func TestSubagentDelegate(t *testing.T) {
	t.Run("Should release the parent during placement and select once for concurrent replays", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			svc, _, _ := newSubagentTestService(t)
			req := subagentTestRequest()
			resume := make(chan struct{})
			calls := 0
			req.Place = func(_ context.Context, r *SubagentRequest) error {
				calls++
				<-resume
				r.Remote = &RemoteTarget{Local: store.ComputerPlacement{Reason: "shared_checkout"}}
				return nil
			}
			type result struct {
				row Subagent
				err error
			}
			replies := make(chan result, 2)
			for range 2 {
				go func() { row, err := svc.Delegate(t.Context(), req); replies <- result{row, err} }()
			}
			synctest.Wait()
			unlock := svc.lock(req.Caller.SessionID)
			unlock()
			close(resume)
			first, second := <-replies, <-replies
			if first.err != nil || second.err != nil || calls != 1 || first.row.ID != second.row.ID ||
				first.row.PlacementJSON == "" || second.row.PlacementJSON != first.row.PlacementJSON {
				t.Fatalf("selection count %d, results %+v and %+v", calls, first, second)
			}
		})
	})

	t.Run("Should return held from wait mode without waiting for a paused child", func(t *testing.T) {
		t.Parallel()
		service, _, runtime := newSubagentTestService(t)
		first := requireSubagent(t, service, subagentTestRequest())
		snapshot := runtime.snapshots[*first.ChildSessionID]
		snapshot.Held = true
		runtime.snapshots[*first.ChildSessionID] = snapshot
		result, err := service.wait(t.Context(), &first.SessionSubagent, time.Minute)
		if err != nil || result.Delivery != "held" || result.WaitTimedOut {
			t.Fatalf("held wait: %+v %v", result, err)
		}
	})

	t.Parallel()
	t.Run("Should complete a wait after a failed sibling closes the roster stream", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			svc, db, runtime := newSubagentTestService(t)
			child := requireSubagent(t, svc, subagentTestRequest())
			sibling := store.SessionSubagent{
				ID: "failed-sibling", WorkspaceID: child.WorkspaceID, ParentSessionID: child.ParentSessionID,
				Origin: store.SubagentOriginDelegated, Status: store.SubagentStatusFailed,
			}
			db.rows[sibling.ID] = sibling
			svc.store = failingSubagentRosterRead{SubagentStore: db, id: sibling.ID}
			roster, stopRoster, err := svc.SubscribeSubagentRosterUpdates(ctx, child.ParentSessionID)
			if err != nil {
				t.Fatal(err)
			}
			defer stopRoster()

			type waitResult struct {
				subagent Subagent
				err      error
			}
			done := make(chan waitResult, 1)
			go func() {
				value, err := svc.wait(ctx, &child.SessionSubagent, time.Minute)
				done <- waitResult{subagent: value, err: err}
			}()
			synctest.Wait()

			svc.publish(ctx, &sibling)
			synctest.Wait()
			if update, open := <-roster; open {
				t.Fatalf("roster sent an update after a failed reload: %+v", update)
			}
			settleTestChild(t, svc, runtime, &child)
			result := <-done
			if result.err != nil || result.subagent.Status != store.SubagentStatusCompleted ||
				result.subagent.WaitTimedOut {
				t.Fatalf("wait after sibling reload failure = %+v, %v", result.subagent, result.err)
			}
		})
	})

	t.Run("Should keep ACP mode selections consistent with narrowed delegation permissions", func(t *testing.T) {
		t.Parallel()

		fullAccess := acp.SessionConfigOptionSelection{ID: "mode", ValueID: "agent-full-access"}
		thinking := acp.SessionConfigOptionSelection{ID: "thinking", ValueID: "high"}
		for _, tc := range []struct {
			name       string
			requested  compozyconfig.PermissionMode
			childLimit *SubagentPermissionLimit
			explicit   []acp.SessionConfigOptionSelection
			want       []acp.SessionConfigOptionSelection
		}{
			{
				name:      "Should drop inherited full access when the request narrows permissions",
				requested: compozyconfig.PermissionModeApproveReads,
				want:      []acp.SessionConfigOptionSelection{thinking},
			},
			{
				name:       "Should drop inherited full access when the child definition narrows permissions",
				childLimit: &SubagentPermissionLimit{Mode: compozyconfig.PermissionModeDenyAll, ChildOwnsLevel: true},
				want:       []acp.SessionConfigOptionSelection{thinking},
			},
			{
				name: "Should retain inherited full access for an approve-all child",
				want: []acp.SessionConfigOptionSelection{fullAccess, thinking},
			},
			{
				name:      "Should preserve explicitly requested full access for validation at startup",
				requested: compozyconfig.PermissionModeApproveReads,
				explicit:  []acp.SessionConfigOptionSelection{fullAccess},
				want:      []acp.SessionConfigOptionSelection{fullAccess},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				s, _, runtime := newSubagentTestService(t)
				parent := runtime.snapshots["parent"].Info
				parent.EffectivePermissions = string(compozyconfig.PermissionModeApproveAll)
				parent.ACPOptions = []acp.SessionConfigOptionSelection{fullAccess, thinking}
				runtime.permissionLimit = tc.childLimit

				req := subagentTestRequest()
				req.PermissionMode = tc.requested
				req.Target.ACPOptions = tc.explicit
				requireSubagent(t, s, req)
				if len(runtime.spawned) != 1 {
					t.Fatalf("spawn count = %d, want 1", len(runtime.spawned))
				}
				if got := runtime.spawned[0].ACPOptions; !slices.Equal(got, tc.want) {
					t.Fatalf("spawn ACP options = %#v, want %#v", got, tc.want)
				}
			})
		}
	})
	t.Run("Should replay without another child and reject changed task UT-016 UT-059", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		req := subagentTestRequest()
		first := requireSubagent(t, s, req)
		second := requireSubagent(t, s, req)
		if first.ID != second.ID || *first.ChildSessionID != *second.ChildSessionID || len(runtime.spawned) != 1 {
			t.Fatal(first, second)
		}
		req.Task = "different"
		if _, err := s.Delegate(t.Context(), req); !errors.Is(err, ErrSubagentInvalidRequest) {
			t.Fatal(err)
		}
	})
	t.Run("Should replay a saved delegation after its target became unavailable", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		req := subagentTestRequest()
		first := requireSubagent(t, s, req)
		runtime.permissionLimitErr = &SubagentError{Code: "agent_not_found", Err: ErrSubagentTargetUnavailable}
		second := requireSubagent(t, s, req)
		if first.ID != second.ID || len(runtime.spawned) != 1 {
			t.Fatal(first, second)
		}
		req.IdempotencyKey = "new-work"
		if _, err := s.Delegate(t.Context(), req); !errors.Is(err, ErrSubagentTargetUnavailable) {
			t.Fatalf("Delegate(new work) error = %v, want the target error", err)
		}
	})
	t.Run("Should retain failed reservation on spawn error UT-059", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		runtime.spawnErr = testSubagentError()
		row := requireSubagent(t, s, subagentTestRequest())
		if row.Status != "failed" || row.Error == nil || len(db.rows) != 1 {
			t.Fatal(row)
		}
	})
	t.Run("Should format prompt with structured handoff and prior subagent context", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		prior := requireSubagent(t, s, subagentTestRequest())

		followUp := subagentTestRequest()
		followUp.IdempotencyKey = "follow-up-call"
		followUp.PriorSubagentID = prior.ID
		followUp.Handoff = &SubagentHandoff{
			Objections: "Unit tests failed on empty inputs",
			Findings:   "The parser works for normal cases",
			Files:      []string{"src/parser.ts"},
		}
		followUp.Task = "Fix the edge cases"

		second := requireSubagent(t, s, followUp)
		if second.ID == prior.ID {
			t.Fatal("expected different subagent id")
		}
		prompt := runtime.admitted[second.ID]
		if !strings.Contains(prompt, prior.ID) ||
			!strings.Contains(prompt, "Unit tests failed on empty inputs") ||
			!strings.Contains(prompt, "The parser works for normal cases") ||
			!strings.Contains(prompt, "src/parser.ts") ||
			!strings.Contains(prompt, "Fix the edge cases") {
			t.Fatalf("unexpected prompt: %s", prompt)
		}
	})
	t.Run("Should reject non-existent prior_subagent_id", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newSubagentTestService(t)
		req := subagentTestRequest()
		req.PriorSubagentID = "sub-nonexistent"
		_, err := s.Delegate(t.Context(), req)
		if !errors.Is(err, ErrSubagentInvalidRequest) || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("expected not found error, got: %v", err)
		}
	})
	t.Run("Should reject prior_subagent_id from different session", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		db.rows["sub-other"] = store.SessionSubagent{
			ID:              "sub-other",
			WorkspaceID:     "ws",
			ParentSessionID: "other-parent",
			Status:          "completed",
		}
		req := subagentTestRequest()
		req.PriorSubagentID = "sub-other"
		_, err := s.Delegate(t.Context(), req)
		if !errors.Is(err, ErrSubagentInvalidRequest) || !strings.Contains(err.Error(), "different session") {
			t.Fatalf("expected different session error, got: %v", err)
		}
	})
	t.Run("Should inherit worktree branch from prior subagent", func(t *testing.T) {
		t.Parallel()
		wt := &subagentWorktreeStub{
			worktree: SubagentWorktree{
				ID:     "wt-follow-up",
				Name:   "follow-up",
				Branch: "worktree/follow-up",
			},
		}
		s, db, _ := newSubagentTestService(t)
		s.worktrees = wt
		db.rows["sub-wt-prior"] = store.SessionSubagent{
			ID:              "sub-wt-prior",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			Status:          "completed",
			Isolation:       SubagentIsolationWorktree,
			Worktree: &store.SubagentWorktreeState{
				Branch: "worktree/sub-wt-prior",
			},
		}
		req := subagentTestRequest()
		req.IdempotencyKey = "follow-up-wt"
		req.PriorSubagentID = "sub-wt-prior"
		req.Isolation = SubagentIsolationWorktree
		requireSubagent(t, s, req)
		if len(wt.requests) == 0 || wt.requests[len(wt.requests)-1].BaseRef != "worktree/sub-wt-prior" {
			t.Fatalf("expected BaseRef to be worktree/sub-wt-prior, got: %+v", wt.requests)
		}
	})
	t.Run("Should reject prior worktree subagent when worktree branch is missing", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		db.rows["sub-wt-pending"] = store.SessionSubagent{
			ID:              "sub-wt-pending",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			Status:          "running",
			Isolation:       SubagentIsolationWorktree,
		}
		req := subagentTestRequest()
		req.IdempotencyKey = "follow-up-pending-wt"
		req.PriorSubagentID = "sub-wt-pending"
		req.Isolation = SubagentIsolationWorktree
		_, err := s.Delegate(t.Context(), req)
		if !errors.Is(err, ErrSubagentInvalidRequest) ||
			!strings.Contains(err.Error(), "no associated worktree branch yet") {
			t.Fatalf("expected branch not ready error, got: %v", err)
		}
	})
	t.Run("Should stop child after failed first admission UT-059", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		runtime.errorAdmit = testSubagentError()
		row := requireSubagent(t, s, subagentTestRequest())
		if row.Status != "failed" || len(runtime.stopped) != 1 || len(runtime.queues) != 0 {
			t.Fatal(row, runtime.stopped)
		}
	})
	t.Run("Should delete reservation on hook denial IT-022 service", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		runtime.spawnErr = ErrSubagentCapabilityDenied
		if _, err := s.Delegate(
			t.Context(),
			subagentTestRequest(),
		); !errors.Is(err, ErrSubagentCapabilityDenied) ||
			len(db.rows) != 0 {
			t.Fatal(err, db.rows)
		}
	})
	t.Run("Should count the grant depth for both kinds of children on the target R20", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		parent := runtime.snapshots["parent"].Info
		parent.Type = SessionTypeSpawned
		parent.Lineage = &store.SessionLineage{
			RootSessionID: parent.ID,
			Kind:          store.LineageKindSpawn,
			SpawnRole:     store.SubagentSpawnRole,
			SpawnDepth:    3,
		}
		parent.StartedBy = store.SessionStartedBy{Kind: "computer", ComputerID: "source", SessionID: "sender"}
		req := subagentTestRequest()
		caps, err := s.Capabilities(t.Context(), req.Caller)
		if err != nil || caps.Depth != 3 {
			t.Fatalf("target capabilities = %#v, %v", caps, err)
		}
		child := requireSubagent(t, s, req)
		if child.Depth != 4 {
			t.Fatal(child.Depth)
		}
		event := NativeSubagentEvent{
			WorkspaceID:        "ws",
			ParentTurnID:       "turn",
			ProviderToolCallID: "native",
			ToolName:           "Agent",
		}
		if err := s.OnNativeToolEvent(t.Context(), parent.ID, event); err != nil {
			t.Fatal(err)
		}
		if row := db.rows[subagentID(parent.ID, "native")]; row.Depth != 4 {
			t.Fatal(row)
		}
	})
	t.Run("Should support recursive depth and no live cap UT-013 UT-014", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		db.rows["ancestor"] = store.SessionSubagent{
			ID:              "ancestor",
			ChildSessionID:  new("parent"),
			Depth:           5,
			ParentSessionID: "root",
			Status:          "running",
		}
		for i := range 21 {
			req := subagentTestRequest()
			req.IdempotencyKey = string(rune('a' + i))
			row := requireSubagent(t, s, req)
			if row.Depth != 6 {
				t.Fatal(row.Depth)
			}
		}
		for _, opts := range runtime.spawned {
			if opts.TTL != 0 || opts.NotifyCreator || !opts.AutoStopOnParent || opts.SpawnRole != "subagent" {
				t.Fatal(opts)
			}
		}
	})
	t.Run("Should bound queued replay by completion channel UT-059", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, _, runtime := newSubagentTestService(t)
			runtime.spawnBlock = make(chan struct{})
			req := subagentTestRequest()
			done := make(chan error, 1)
			go func() { _, err := s.Delegate(t.Context(), req); done <- err }()
			synctest.Wait()
			replayed := make(chan Subagent, 1)
			go func() {
				row, err := s.Delegate(t.Context(), req)
				if err != nil {
					done <- err
				}
				replayed <- row
			}()
			synctest.Wait()
			select {
			case <-replayed:
				t.Fatal("replay returned while queued")
			default:
			}
			close(runtime.spawnBlock)
			synctest.Wait()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			row := <-replayed
			if row.Status != "running" || len(runtime.spawned) != 1 {
				t.Fatal(row)
			}
		})
	})
	t.Run("Should return wait timeout and upgrade policy UT-030", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			req := subagentTestRequest()
			req.Mode = "wait"
			req.Timeout = time.Second
			row := requireSubagent(t, s, req)
			if !row.WaitTimedOut || db.rows[row.ID].WakePolicy != store.SubagentWakePolicyAlways {
				t.Fatal(row)
			}
		})
	})
}
func TestSubagentDeliveryPlanner(t *testing.T) {
	t.Run("Should not wake a resumed parent for a child settled during an operator stop", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		parent := r.snapshots["parent"].Info
		parent.State, parent.StopCause = StateStopping, CauseUserRequested
		settleTestChild(t, s, r, &row)
		parent.State, parent.StopCause = StateActive, CauseNone
		if err := s.OnParentResumed(t.Context(), "parent"); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Delivery != store.SubagentDeliveryDisposed || len(r.queues) != 0 {
			t.Fatalf("delivery = %q, queued wakes = %d", db.rows[row.ID].Delivery, len(r.queues))
		}
	})
	t.Run("Should suppress a late wake only for an operator stop", func(t *testing.T) {
		t.Parallel()
		row := store.SessionSubagent{Delivery: store.SubagentDeliveryPending}
		parent := subagentSnapshot{Info: &Info{State: StateStopping, StopCause: CauseUserRequested}}
		if got := planSubagentDelivery(&row, parent, false); got != "dispose" {
			t.Fatal(got)
		}
		parent.Info.StopCause = CauseShutdown
		if got := planSubagentDelivery(&row, parent, false); got != store.SubagentDeliveryPending {
			t.Fatal(got)
		}
	})
	t.Run("Should include isolated branch and pull request facts UT-033", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ status, url, suffix string }{{"open", "https://x/pull/7", "Branch run/a-1; PR https://x/pull/7."}, {"unknown", "", "Branch run/a-1; PR status unknown."}, {"none", "", "Branch run/a-1."}} {
			row := store.SessionSubagent{
				ID:        "sub-a",
				Title:     "A",
				Status:    "completed",
				Isolation: "worktree",
				Worktree: &store.SubagentWorktreeState{
					Branch: "run/a-1",
					Facts:  store.SubagentWorktreeFacts{PRStatus: tc.status, PRURL: tc.url},
				},
			}
			if got := subagentWakeText(
				[]store.SessionSubagent{row},
			); !strings.HasPrefix(
				got,
				`Subagent "A" (sub-a) finished: completed. `+tc.suffix,
			) {
				t.Fatal(got)
			}
		}
	})
	t.Parallel()
	for _, tc := range []struct {
		name         string
		active       bool
		queued, live int
		want         string
	}{{"Should keep active work UT-018", true, 0, 0, "working"}, {"Should keep queued work UT-018", false, 1, 0, "working"}, {"Should wait for descendants UT-018", false, 0, 1, "waiting_for_children"}, {"Should expose settled result UT-018", false, 0, 0, "result_available"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := deriveSubagentWorkState(tc.active, tc.queued, tc.live); got != tc.want {
				t.Fatal(got)
			}
		})
	}
	t.Run("Should apply wake policy and disposition UT-022 UT-024 UT-025 UT-026", func(t *testing.T) {
		t.Parallel()
		row := &store.SessionSubagent{
			WakePolicy: store.SubagentWakePolicyAlways, ParentTurnID: "turn", Delivery: "none",
		}
		parent := subagentSnapshot{Info: &Info{State: StateActive}, TurnID: "turn", Active: true}
		if planSubagentDelivery(row, parent, false) != "claim" ||
			planSubagentDelivery(row, parent, true) != "pending" {
			t.Fatal("async route")
		}
		row.WakePolicy = store.SubagentWakePolicySettledOnly
		if planSubagentDelivery(row, parent, false) != "none" {
			t.Fatal("wait route")
		}
		parent.Active = false
		if planSubagentDelivery(row, parent, false) != "claim" {
			t.Fatal("settled wait")
		}
		parent.Info.State = StateStopped
		if planSubagentDelivery(row, parent, false) != "dispose" {
			t.Fatal("stop route")
		}
		row.Delivery = "disposed"
		if planSubagentDelivery(row, parent, false) != "none" {
			t.Fatal("final delivery changed")
		}
	})
	t.Run("Should steer only eligible batches UT-027 UT-057", func(t *testing.T) {
		t.Parallel()
		rows := []store.SessionSubagent{{WakePolicy: store.SubagentWakePolicyAlways}}
		parent := subagentSnapshot{Active: true, CanSteer: true}
		if !canSteerSubagentWake(parent, rows) {
			t.Fatal("missing steer")
		}
		parent.UserSteer = true
		if canSteerSubagentWake(parent, rows) {
			t.Fatal("displaced user")
		}
		parent.UserSteer = false
		rows[0].WakePolicy = store.SubagentWakePolicySettledOnly
		if canSteerSubagentWake(parent, rows) {
			t.Fatal("wait steer")
		}
		rows[0].WakePolicy = store.SubagentWakePolicyAlways
		parent.CanSteer = false
		if canSteerSubagentWake(parent, rows) {
			t.Fatal("unsupported steer")
		}
	})
	t.Run("Should format safe mailbox pointers UT-028", func(t *testing.T) {
		t.Parallel()
		rows := []store.SessionSubagent{{ID: "sub-x", Title: "T", Status: "completed"}}
		if got := subagentWakeText(
			rows,
		); got != "Subagent \"T\" (sub-x) finished: completed.\nCall compozy__subagent_status to read its result." {
			t.Fatal(got)
		}
		rows = append(rows, store.SessionSubagent{ID: "sub-y", Title: "a\"\nb", Status: "failed"})
		got := subagentWakeText(rows)
		if !strings.Contains(got, "\"a' b\"") || !strings.HasSuffix(got, "read each result.") {
			t.Fatal(got)
		}
	})
}

type failingSubagentRosterRead struct {
	store.SubagentStore
	id string
}

func (s failingSubagentRosterRead) GetSubagent(
	ctx context.Context,
	workspace, id string,
) (store.SessionSubagent, error) {
	if id == s.id {
		return store.SessionSubagent{}, errors.New("read failed delegation")
	}
	return s.SubagentStore.GetSubagent(ctx, workspace, id)
}

type failingSubagentChildInfo struct {
	*subagentTestRuntime
	err error
}

func (r failingSubagentChildInfo) subagentChildInfo(context.Context, string) (*Info, error) {
	return nil, r.err
}

type deadlineSubagentResultReader struct {
	subagentRuntime
}

func (r deadlineSubagentResultReader) Result(ctx context.Context, child string) (subagentTurnResult, error) {
	if _, ok := ctx.Deadline(); !ok {
		return subagentTurnResult{}, errors.New("result read has no deadline")
	}
	if err := ctx.Err(); err != nil {
		return subagentTurnResult{}, err
	}
	return r.subagentRuntime.Result(ctx, child)
}

func (h *profileMoveHarness) createRemoteSubagentRoot(t *testing.T) (string, store.SessionStartedBy) {
	t.Helper()
	const id = "sess-target"
	by := store.SessionStartedBy{
		Kind:       "computer",
		ComputerID: "source",
		SessionID:  "sender",
		Title:      "Source parent",
	}
	err := h.manager.CreateRemoteChild(t.Context(), &CreateOpts{
		Workspace:        h.workspaceID,
		AgentName:        "coder",
		Name:             "Review",
		DesiredSessionID: id,
		Type:             SessionTypeSpawned,
		Creator: Creator{
			StartedBy: by,
			Limits:    &store.CreatorLimits{Level: "approve-reads", PathsMode: store.PermissionInherit},
		},
		Lineage: &store.SessionLineage{
			RootSessionID: id,
			Kind:          store.LineageKindSpawn,
			SpawnRole:     store.SubagentSpawnRole,
			SpawnDepth:    1,
			// A grant never limits the folders of its child, so the worktree is the only boundary.
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				WorkspacePathsMode: store.PermissionInherit,
			}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return id, by
}

func TestSubagentLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should renew each stopped delegation deadline after observation and lock contention", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		ctx := testutil.Context(t)
		budget := testutil.Scaled(t, time.Second)
		WithSubagentSettlementBudget(budget)(s)
		s.runtime = deadlineSubagentResultReader{runtime}
		observed := make(chan struct{}, 2)
		s.worktrees = &subagentWorktreeStub{
			facts:   SubagentWorktreeFacts{PRStatus: "unknown"},
			observe: func() { observed <- struct{}{} },
		}
		for _, link := range []struct{ child, parent string }{
			{"leaf", "delegate-parent"},
			{"delegate-parent", "parent"},
		} {
			db.rows[link.child] = store.SessionSubagent{
				ID:              link.child,
				WorkspaceID:     "ws",
				ParentSessionID: link.parent,
				ChildSessionID:  &link.child,
				Origin:          store.SubagentOriginDelegated,
				Status:          store.SubagentStatusRunning,
				Isolation:       SubagentIsolationWorktree,
				Worktree:        &store.SubagentWorktreeState{ID: link.child + "-checkout"},
			}
			runtime.snapshots[link.child] = subagentSnapshot{Info: &Info{
				ID: link.child, WorkspaceID: "ws", State: StateStopped, StopReason: store.StopCompleted,
			}}
			runtime.results[link.child] = link.child + " answer"
		}
		unlock := sync.OnceFunc(s.lock("delegate-parent"))
		defer unlock()
		done := make(chan error, 1)
		go func() { done <- s.OnChildSettled(ctx, "leaf") }()
		select {
		case <-observed:
		case err := <-done:
			t.Fatalf("settlement finished without observing the worktree: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		// Keep the lock past the observation deadline with the real clock.
		timer := time.NewTimer(budget)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		unlock()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for _, id := range []string{"leaf", "delegate-parent"} {
			row := db.rows[id]
			if row.Status != store.SubagentStatusCompleted || row.Result == nil || *row.Result != id+" answer" {
				t.Fatalf("settled %s = %+v, want completed with its answer", id, row)
			}
		}
	})
	t.Run("Should archive a completed subagent with an idle child in one call", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		h := newDeriveHarness(t)
		parent := createSession(t, h.harness)
		child, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Name: "Child", Type: SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole,
				ParentSessionID: parent.ID, RootSessionID: parent.ID, SpawnDepth: 1,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		row := store.SessionSubagent{
			ID: "sub-archive", WorkspaceID: h.workspaceID, ParentSessionID: parent.ID, ParentTurnID: "turn",
			Origin: store.SubagentOriginDelegated, IdempotencyKey: "archive", RequestFingerprint: "archive",
			Title: "Child", Depth: 1, WakePolicy: store.SubagentWakePolicyAlways,
		}
		if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
			t.Fatal(err)
		}
		now := child.Info().CreatedAt
		if _, err := h.db.LinkChild(ctx, row.ID, child.ID, now); err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: row.ID, Status: store.SubagentStatusCompleted, Result: new("retained result"), SettledAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		const wakeID = "archive-wake"
		if _, err := h.db.OpenOrJoinWake(ctx, parent.ID, []string{row.ID}, wakeID); err != nil {
			t.Fatal(err)
		}
		svc, err := NewSubagentService(h.db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetSubagentService(svc)
		gate := make(chan acp.AgentEvent, 1)
		started := make(chan acp.AgentEvent, 1)
		releasePrompt := sync.OnceFunc(func() { close(gate) })
		defer releasePrompt()
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			started <- acp.AgentEvent{
				Type: acp.EventTypeDone, TurnID: req.TurnID, SessionID: proc.handle.SessionID,
				PromptStopReason: acp.PromptStopReasonEndTurn, StopReason: string(acp.PromptStopReasonEndTurn),
			}
			return gate, nil
		}
		events, err := h.manager.Prompt(ctx, child.ID, "Follow-up")
		if err != nil {
			t.Fatal(err)
		}
		var done acp.AgentEvent
		select {
		case done = <-started:
		case <-ctx.Done():
			t.Fatal("follow-up prompt did not start")
		}
		actor := SubagentActor{Kind: SubagentActorOperator}
		if _, err := svc.SetArchived(
			ctx,
			actor,
			h.workspaceID,
			row.ID,
			true,
		); !errors.Is(
			err,
			store.ErrSubagentArchiveRequiresSettled,
		) {
			t.Fatalf("archive with turn in flight = %v", err)
		}
		if !child.IsPrompting() || child.Info().State != StateActive {
			t.Fatal("archive stopped the active turn")
		}
		promptDone := child.currentPromptCompletion()
		gate <- done
		releasePrompt()
		collectEvents(t, events)
		select {
		case <-promptDone:
		case <-ctx.Done():
			t.Fatal("follow-up prompt did not finish")
		}
		if child.IsPrompting() || child.Info().State != StateActive {
			t.Fatal("the child did not settle into an idle, active session")
		}
		archived, err := svc.SetArchived(ctx, actor, h.workspaceID, row.ID, true)
		if err != nil || archived.ArchivedAt == nil {
			t.Fatalf("archive idle child = %#v, %v", archived, err)
		}
		info, err := h.manager.Status(ctx, child.ID)
		if err != nil || info.State != StateStopped || info.ArchivedAt == nil {
			t.Fatalf("child after archive = %#v, %v", info, err)
		}
		_, rows, err := h.db.GetWake(ctx, wakeID)
		if err != nil || len(rows) != 1 || rows[0].Result == nil || *rows[0].Result != "retained result" ||
			rows[0].Delivery != store.SubagentDeliveryClaimed {
			t.Fatalf("parent delivery after archive = %#v, %v", rows, err)
		}
	})

	t.Run("Should stop live descendants when archiving a settled subagent tree with stop", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newProfileMoveHarness(t)
		parent := h.stoppedSource(t, "", "")
		root := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		row := store.SessionSubagent{
			ID: "sub-tree", WorkspaceID: h.workspaceID, ParentSessionID: parent.ID, ParentTurnID: "turn",
			Origin: store.SubagentOriginDelegated, IdempotencyKey: "tree", RequestFingerprint: "tree",
			Title: root.Name, Depth: 1, WakePolicy: store.SubagentWakePolicySettledOnly,
		}
		if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.LinkChild(ctx, row.ID, root.ID, root.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: row.ID, Status: store.SubagentStatusCompleted, SettledAt: root.UpdatedAt,
		}); err != nil {
			t.Fatal(err)
		}
		descendant, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind:            store.LineageKindSpawn,
				ParentSessionID: root.ID,
				RootSessionID:   root.Lineage.RootSessionID,
				SpawnDepth:      root.Lineage.SpawnDepth + 1,
				TTLExpiresAt:    new(h.manager.now().UTC().Add(time.Hour)),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.ArchiveWithChildren(ctx, h.workspaceID, root.ID, ArchiveTreeOptions{}); !errors.Is(
			err, ErrSessionArchiveRequiresStopped,
		) {
			t.Fatalf("archive without stop = %v", err)
		}
		tree, err := h.manager.ArchiveWithChildren(ctx, h.workspaceID, root.ID, ArchiveTreeOptions{Stop: true})
		if err != nil || tree.Root.ArchivedAt == nil || len(tree.Descendants) != 1 {
			t.Fatalf("archive tree = %#v, %v", tree, err)
		}
		info := tree.Descendants[0]
		if info.ID != descendant.ID || info.ArchivedAt == nil || info.State != StateStopped {
			t.Fatalf("archived descendant = %#v", info)
		}
	})
	// Invariant: a delayed settlement update must carry the current failure mark.
	// Owner: subagent roster publication in TestSubagentLifecycle.
	t.Run("Should keep a failure seen when its settlement update arrives late", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newProfileMoveHarness(t)
		parent := h.stoppedSource(t, "", "")
		child := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		svc := registerSubagentDeleteTree(t, h, child).(*subagentService)
		settled, changed, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: child.ID, Status: store.SubagentStatusFailed, ChildActivity: store.SubagentChildActivityStopped,
			Error: new("provider failed"), SettledAt: child.UpdatedAt,
		})
		if err != nil || !changed {
			t.Fatalf("finalize delegation = %t, %v", changed, err)
		}

		updates, cancel, err := svc.SubscribeSubagentRosterUpdates(ctx, parent.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		assertSeen := func() {
			t.Helper()
			select {
			case update, open := <-updates:
				if !open || update.Removed || update.Subagent.ID != settled.ID ||
					!update.Subagent.FailureSeen || update.Subagent.AttentionDismissible {
					t.Fatalf("published stale failure mark: %+v", update)
				}
				if update.Subagent.Status != store.SubagentStatusFailed ||
					!update.Subagent.UpdatedAt.Equal(settled.UpdatedAt) {
					t.Fatalf("mark as seen changed the delegation result: %+v", update)
				}
			case <-time.After(testutil.Scaled(t, 3*time.Second)):
				t.Fatal("roster did not publish the failed delegation")
			}
		}
		if _, err := h.manager.MarkAttentionSeen(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
		assertSeen()
		svc.publish(ctx, &settled)
		assertSeen()
	})
	t.Run("Should refuse to replace child fields after a durable read fails", func(t *testing.T) {
		t.Parallel()
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		svc, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, svc, subagentTestRequest())
		snapshot, err := runtime.Snapshot(ctx, *row.ChildSessionID)
		if err != nil {
			t.Fatal(err)
		}
		settled, _, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: row.ID, Status: store.SubagentStatusCompleted, SettledAt: snapshot.Info.UpdatedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		failure := errors.New("child catalog read failed")
		svc.runtime = failingSubagentChildInfo{runtime, failure}
		if _, err := svc.Get(ctx, row.WorkspaceID, row.ID); !errors.Is(err, failure) {
			t.Fatalf("read failure = %v", err)
		}
		updates, cancel, err := svc.SubscribeSubagentRosterUpdates(ctx, row.ParentSessionID)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		svc.publish(ctx, &settled)
		select {
		case update, open := <-updates:
			if open {
				t.Fatalf("published child fields on a read failure: %#v", update.Subagent.SubagentChildFields)
			}
		case <-ctx.Done():
			t.Fatal("read failure did not close the update stream")
		}
	})
	t.Run("Should refuse lifecycle actions on another parent's subagent", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		ctx := t.Context()
		row := requireSubagent(t, s, subagentTestRequest())
		other := runtime.snapshots["parent"]
		info := *other.Info
		info.ID = "another-parent"
		other.Info = &info
		runtime.snapshots[info.ID] = other
		actor := SubagentActor{Kind: SubagentActorAgent, ID: info.ID, Caller: &SubagentCaller{
			WorkspaceID: row.WorkspaceID, SessionID: info.ID, AgentName: info.AgentName,
		}}
		if _, err := s.SetArchived(ctx, actor, row.WorkspaceID, row.ID, true); !errors.Is(err, ErrSubagentNotFound) {
			t.Fatalf("foreign archive = %v", err)
		}
		if _, err := s.Rename(ctx, actor, row.WorkspaceID, row.ID, "Forbidden"); !errors.Is(err, ErrSubagentNotFound) {
			t.Fatalf("foreign rename = %v", err)
		}
	})

	t.Run("Should rename an active and stopped target without a local roster R11", func(t *testing.T) {
		t.Parallel()
		h := newProfileMoveHarness(t)
		ctx := t.Context()
		id, by := h.createRemoteSubagentRoot(t)
		for _, name := range []string{"Active review", "Stopped review"} {
			if name == "Stopped review" {
				if err := h.manager.Stop(ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			renamed, err := h.manager.Rename(ctx, h.workspaceID, id, name)
			if err != nil || renamed.Name != name {
				t.Fatalf("rename = %#v, %v", renamed, err)
			}
			meta, err := h.manager.readMetaWithContext(ctx, id)
			if err != nil || meta.Name != name || meta.StartedBy != by {
				t.Fatalf("metadata = %#v, %v", meta, err)
			}
			if _, err := h.db.GetSubagentByChild(ctx, id); !errors.Is(err, store.ErrSubagentNotFound) {
				t.Fatalf("local roster = %v", err)
			}
		}
	})
	t.Run("Should persist one title through both rename surfaces", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newProfileMoveHarness(t)
		parent := h.stoppedSource(t, "", "")
		child := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		svc, err := NewSubagentService(h.db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		row := store.SessionSubagent{
			ID: "sub-title", WorkspaceID: h.workspaceID, ParentSessionID: parent.ID, ParentTurnID: "turn",
			Origin: store.SubagentOriginDelegated, IdempotencyKey: "title", RequestFingerprint: "title",
			Title: "Original", Depth: 1, WakePolicy: store.SubagentWakePolicySettledOnly,
		}
		if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.LinkChild(ctx, row.ID, child.ID, child.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		meta, err := h.manager.readMetaWithContext(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		meta.Failure = &store.SessionFailure{Kind: store.FailureProcess, Summary: "Process exited"}
		if err := store.WriteSessionMeta(
			store.SessionMetaFile(filepath.Join(h.manager.homePaths.SessionsDir, child.ID)),
			&meta,
		); err != nil {
			t.Fatal(err)
		}
		if err := h.db.UpdateSessionState(ctx, store.SessionStateUpdate{
			ID:         child.ID,
			State:      string(StateStopped),
			FailureSet: true,
			Failure:    meta.Failure,
			UpdatedAt:  child.UpdatedAt,
		}); err != nil {
			t.Fatal(err)
		}
		actor := SubagentActor{Kind: SubagentActorOperator}
		if _, err := svc.Rename(ctx, actor, h.workspaceID, row.ID, "  "); !errors.Is(err, ErrValidation) {
			t.Fatalf("blank title = %v", err)
		}
		renamed, err := svc.Rename(ctx, actor, h.workspaceID, row.ID, "  Review   changes ")
		if err != nil || renamed.Title != "Review changes" || !renamed.AttentionDismissible {
			t.Fatalf("subagent rename = %#v, %v", renamed, err)
		}
		info, err := h.manager.Status(ctx, child.ID)
		if err != nil || info.Name != "Review changes" {
			t.Fatalf("child after subagent rename = %#v, %v", info, err)
		}
		query := store.SubagentListQuery{WorkspaceID: h.workspaceID, ParentSessionID: parent.ID}
		page, err := svc.List(ctx, query)
		if err != nil || !page.ChildFields[row.ID].AttentionDismissible || page.ChildFields[row.ID].FailureSeen {
			t.Fatalf("unseen failure roster fields = %#v, %v", page.ChildFields, err)
		}
		attention, err := h.db.GetSessionAttention(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.DismissSessionAttention(ctx, child.ID, attention.Fence(), child.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		seen, err := svc.Rename(ctx, actor, h.workspaceID, row.ID, "Review failure")
		if err != nil || seen.AttentionDismissible || !seen.FailureSeen {
			t.Fatalf("rename after dismiss = %#v, %v", seen, err)
		}
		page, err = svc.List(ctx, query)
		if err != nil || page.ChildFields[row.ID].AttentionDismissible || !page.ChildFields[row.ID].FailureSeen {
			t.Fatalf("seen failure roster fields = %#v, %v", page.ChildFields, err)
		}
		if _, err := h.manager.Rename(ctx, h.workspaceID, child.ID, "Check tests"); err != nil {
			t.Fatal(err)
		}
		got, err := h.db.GetSubagent(ctx, h.workspaceID, row.ID)
		if err != nil || got.Title != "Check tests" {
			t.Fatalf("roster after session rename = %#v, %v", got, err)
		}
	})

	t.Run("Should finalize once and retain result limit UT-020 UT-032 UT-043", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			s.resultLimit = func(context.Context, string) (int, error) { return 3, nil }
			hook := &subagentTestHook{}
			s.settled = hook
			row := requireSubagent(t, s, subagentTestRequest())
			runtime.results[*row.ChildSessionID] = "界界界界"
			settleTestChild(t, s, runtime, &row)
			if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			got, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || !got.ResultTruncated || *got.Result != "界界界" ||
				got.Hint != "Read the full answer with compozy__session_history on child_session_id, type=agent_message, limit=1." ||
				hook.calls != 1 ||
				db.rows[row.ID].Delivery != "claimed" {
				t.Fatal(got, err, hook.calls)
			}
		})
	})
	t.Run("Should join queued wakes then claim successor UT-023 UT-024", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		first := requireSubagent(t, s, subagentTestRequest())
		req := subagentTestRequest()
		req.IdempotencyKey = "two"
		second := requireSubagent(t, s, req)
		settleTestChild(t, s, runtime, &first)
		settleTestChild(t, s, runtime, &second)
		wake := *db.rows[first.ID].WakeMessageID
		if *db.rows[second.ID].WakeMessageID != wake || len(db.wakes) != 1 ||
			!strings.Contains(db.rewrites[wake], second.ID) {
			t.Fatal(db.wakes, db.rewrites)
		}
		if err := s.OnWakeDispatched(t.Context(), "parent", wake); err != nil {
			t.Fatal(err)
		}
		req.IdempotencyKey = "three"
		third := requireSubagent(t, s, req)
		settleTestChild(t, s, runtime, &third)
		if db.rows[third.ID].Delivery != "pending" {
			t.Fatal(db.rows[third.ID])
		}
		if err := s.OnWakeTurnSettled(t.Context(), "parent", wake, false); err != nil {
			t.Fatal(err)
		}
		if db.rows[third.ID].Delivery != "claimed" || *db.rows[third.ID].WakeMessageID == wake {
			t.Fatal(db.rows[third.ID])
		}
	})
	t.Run("Should acknowledge owned result and cancel empty wake UT-029 UT-035", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		req := subagentTestRequest()
		row := requireSubagent(t, s, req)
		settleTestChild(t, s, runtime, &row)
		foreign := req.Caller
		foreign.SessionID = "foreign"
		runtime.snapshots["foreign"] = runtime.snapshots["parent"]
		if _, err := s.Status(t.Context(), foreign, row.ID); !errors.Is(err, ErrSubagentNotFound) {
			t.Fatal(err)
		}
		got, err := s.Status(t.Context(), req.Caller, row.ID)
		if err != nil || got.Delivery != "acknowledged" || len(runtime.queues) != 0 {
			t.Fatal(got, err)
		}
		if _, err := s.Status(t.Context(), req.Caller, row.ID); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].AcknowledgedTurnID != "turn" {
			t.Fatal(db.rows[row.ID])
		}
	})
	t.Run("Should dispose interrupted deliveries while child continues UT-026 IT-026 service", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		if err := s.OnParentTurnInterrupted(t.Context(), "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		settleTestChild(t, s, runtime, &row)
		if db.rows[row.ID].Delivery != "disposed" || len(runtime.stopped) != 0 || len(runtime.queues) != 0 {
			t.Fatal(db.rows[row.ID])
		}
	})
	t.Run("Should queue failed steer exactly once UT-032", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		snap := runtime.snapshots["parent"]
		snap.CanSteer = true
		runtime.snapshots["parent"] = snap
		runtime.steer = acp.SteerResult{Attempt: acp.SteerAttemptUnsupported}
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, runtime, &row)
		wake := *db.rows[row.ID].WakeMessageID
		if !db.wakes[wake].SteerRequeued || len(runtime.queues) != 1 || len(runtime.stopped) != 0 {
			t.Fatal(db.wakes)
		}
		if err := s.OnSteerOutcome(t.Context(), "parent", wake, false); err != nil {
			t.Fatal(err)
		}
		if len(runtime.queues) != 1 {
			t.Fatal(runtime.queues)
		}
	})
	t.Run("Should reject native cancellation UT-034", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		db.rows["native"] = store.SessionSubagent{ID: "native", Origin: "provider_native"}
		if _, err := s.Cancel(
			t.Context(),
			SubagentActor{Kind: "operator"},
			"native",
			"",
		); !errors.Is(
			err,
			ErrSubagentNotCancelable,
		) {
			t.Fatal(err)
		}
	})
	// Invariant: deleting history preserves an inline result's completed delivery policy.
	t.Run("Should preserve a completed wait result after deleting its child", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		current := db.rows[row.ID]
		current.WakePolicy = store.SubagentWakePolicySettledOnly
		db.rows[row.ID] = current
		settleTestChild(t, s, runtime, &row)
		before := db.rows[row.ID]
		parent := runtime.snapshots[row.ParentSessionID]
		parent.Active = false
		runtime.snapshots[row.ParentSessionID] = parent
		current = before
		current.ChildSessionID = nil
		current.ChildActivity = store.SubagentChildActivityStopped
		db.rows[row.ID] = current
		if err := s.onChildSessionDeleted(t.Context(), &before); err != nil {
			t.Fatal(err)
		}
		if got := db.rows[row.ID]; got.Delivery != store.SubagentDeliveryNone ||
			got.Status != before.Status || got.Result == nil || *got.Result != *before.Result || len(db.wakes) != 0 {
			t.Fatalf("completed wait result changed or woke parent: %+v, %+v", got, db.wakes)
		}
	})
	// Invariant: deletion cannot dispatch a second settled hook when another finalizer won.
	t.Run("Should preserve a concurrent finalizer when child history is deleted", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			hook := &subagentTestHook{}
			s.settled = hook
			row := requireSubagent(t, s, subagentTestRequest())
			before := db.rows[row.ID]
			runtime.snapshots[*row.ChildSessionID] = subagentSnapshot{
				Info: &Info{ID: *row.ChildSessionID, State: StateStopped, StopReason: store.StopAgentCrashed},
			}
			if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if hook.calls != 1 {
				t.Fatalf("initial settled hooks = %d, want 1", hook.calls)
			}
			current := db.rows[row.ID]
			current.ChildSessionID = nil
			current.ChildActivity = store.SubagentChildActivityStopped
			db.rows[row.ID] = current
			if err := s.onChildSessionDeleted(t.Context(), &before); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if hook.calls != 1 {
				t.Fatalf("delete repeated settled hook: %d", hook.calls)
			}
		})
	})
	// Invariant: a settled delegation keeps its terminal outcome while child_activity follows the child session.
	t.Run("Should track child activity after settlement without changing the outcome", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			updates, cancel, err := s.SubscribeSubagentUpdates(t.Context(), "parent")
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			latest := func() (SubagentUpdate, bool) {
				var last SubagentUpdate
				seen := false
				for {
					synctest.Wait()
					select {
					case last = <-updates:
						seen = true
						continue
					default:
					}
					return last, seen
				}
			}
			row := requireSubagent(t, s, subagentTestRequest())
			if db.rows[row.ID].ChildActivity != store.SubagentChildActivityWorking {
				t.Fatal(db.rows[row.ID])
			}
			settleTestChild(t, s, runtime, &row)
			settled := db.rows[row.ID]
			if settled.Status != store.SubagentStatusCompleted ||
				settled.ChildActivity != store.SubagentChildActivityIdle {
				t.Fatal(settled)
			}
			latest()
			child := *row.ChildSessionID
			for _, step := range []struct {
				active bool
				state  State
				want   store.SubagentChildActivity
			}{
				{active: true, state: StateActive, want: store.SubagentChildActivityWorking},
				{state: StateActive, want: store.SubagentChildActivityIdle},
				{state: StateStopped, want: store.SubagentChildActivityStopped},
			} {
				runtime.mu.Lock()
				snap := runtime.snapshots[child]
				info := *snap.Info
				info.State, info.StopReason = step.state, ""
				if step.state == StateStopped {
					info.StopReason = store.StopUserCanceled
				}
				snap.Info, snap.Active = &info, step.active
				runtime.snapshots[child] = snap
				runtime.mu.Unlock()
				if err := s.OnChildSettled(t.Context(), child); err != nil {
					t.Fatal(err)
				}
				got := db.rows[row.ID]
				if got.ChildActivity != step.want || got.Status != settled.Status ||
					got.Delivery != settled.Delivery || !got.SettledAt.Equal(*settled.SettledAt) ||
					*got.Result != *settled.Result {
					t.Fatalf("step %s: row=%+v", step.want, got)
				}
				update, ok := latest()
				if !ok || update.Subagent.ChildActivity != step.want {
					t.Fatalf("step %s: update=%+v published=%v", step.want, update, ok)
				}
				if err := s.OnChildSettled(t.Context(), child); err != nil {
					t.Fatal(err)
				}
				if _, again := latest(); again {
					t.Fatalf("step %s: unchanged activity republished", step.want)
				}
			}
		})
	})
	// Invariant: a deleted child session cannot leave a settled row reporting a
	// live cached activity.
	t.Run("Should record stopped when the child session is gone", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			settleTestChild(t, s, runtime, &row)
			if got := db.rows[row.ID]; got.Status != store.SubagentStatusCompleted ||
				got.ChildActivity != store.SubagentChildActivityIdle {
				t.Fatal(got)
			}
			activityRow := db.rows[row.ID]
			if err := s.recordChildActivity(
				t.Context(),
				&activityRow,
				store.SubagentChildActivityWorking,
			); err != nil {
				t.Fatal(err)
			}
			settled := db.rows[row.ID]
			if settled.Status != store.SubagentStatusCompleted ||
				settled.ChildActivity != store.SubagentChildActivityWorking {
				t.Fatal(settled)
			}
			updates, cancel, err := s.SubscribeSubagentUpdates(t.Context(), "parent")
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			before := len(runtime.publishes)
			child := *row.ChildSessionID
			runtime.mu.Lock()
			delete(runtime.snapshots, child)
			runtime.mu.Unlock()
			if err := s.OnChildSettled(t.Context(), child); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			got := db.rows[row.ID]
			if got.ChildActivity != store.SubagentChildActivityStopped ||
				got.Status != settled.Status ||
				!got.SettledAt.Equal(*settled.SettledAt) ||
				*got.Result != *settled.Result {
				t.Fatalf("row=%+v", got)
			}
			select {
			case update := <-updates:
				if update.Subagent.ChildActivity != store.SubagentChildActivityStopped ||
					update.Subagent.Status != settled.Status {
					t.Fatalf("update=%+v", update)
				}
			default:
				t.Fatal("stopped child activity was not published")
			}
			if len(runtime.publishes) != before+1 {
				t.Fatalf("parent catalog publishes = %d, want %d", len(runtime.publishes), before+1)
			}
		})
	})
	t.Run("Should coalesce progress to latest value UT-060", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			before := len(runtime.publishes)
			updates, cancel, err := s.SubscribeSubagentUpdates(t.Context(), "parent")
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			for range 9 {
				s.OnChildActivity(t.Context(), *row.ChildSessionID, "earlier")
			}
			s.OnChildActivity(t.Context(), *row.ChildSessionID, strings.Repeat("x", 400)+"\nignored")
			synctest.Wait()
			time.Sleep(time.Second)
			synctest.Wait()
			update := <-updates
			if update.Subagent.Progress != strings.Repeat("x", 280) {
				t.Fatalf("progress stream=%#v", update)
			}
			if len(runtime.publishes) != before {
				t.Fatal("progress published a parent catalog upsert")
			}
			if db.writes != 1 || db.rows[row.ID].Progress != strings.Repeat("x", 280) {
				t.Fatal(db.writes, db.rows[row.ID].Progress)
			}
		})
	})
}

type subagentTestHook struct{ calls int }

func (h *subagentTestHook) DispatchSubagentSettled(context.Context, *store.SessionSubagent) error {
	h.calls++
	return nil
}

// Invariant: boot repairs every interrupted boundary from durable inputs; owner: service recovery (IT-031).
func TestSubagentRecovery(t *testing.T) {
	t.Parallel()
	// Invariant: a lost row or failed fact write cannot block unrelated parent wakes or orphan cleanup.
	for _, failure := range []string{"row removed", "fact write failed", "blocked parent"} {
		t.Run("Should continue recovery when deleted child facts have "+failure, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, runtime := newSubagentTestService(t)
				WithSubagentRecoveryRetryDelay(2 * time.Second)(s)
				wt := &subagentWorktreeStub{facts: SubagentWorktreeFacts{PRStatus: "none"}}
				s.worktrees = wt
				parent := runtime.snapshots["parent"]
				parent.Active = false
				runtime.snapshots["parent"] = parent
				other := parent
				info := *parent.Info
				info.ID = "other"
				other.Info = &info
				runtime.snapshots["other"] = other
				for _, parentID := range []string{"parent", "other"} {
					db.rows[parentID] = store.SessionSubagent{
						ID:              parentID,
						WorkspaceID:     "ws",
						ParentSessionID: parentID,
						Title:           parentID,
						Origin:          store.SubagentOriginDelegated,
						Status:          store.SubagentStatusInterrupted,
						ChildActivity:   store.SubagentChildActivityStopped,
						WorkState:       store.SubagentWorkStateResultAvailable,
						WakePolicy:      store.SubagentWakePolicyAlways,
						Delivery:        store.SubagentDeliveryPending,
					}
				}
				row := db.rows["parent"]
				row.Worktree = &store.SubagentWorktreeState{ID: "wt", Branch: "pending-facts"}
				row.Isolation = SubagentIsolationWorktree
				db.rows[row.ID] = row
				if failure == "row removed" {
					wt.observe = func() { delete(db.rows, row.ID) }
				} else {
					db.worktreeFactsErrIDs = map[string]error{row.ID: errors.New("fact write unavailable")}
				}
				db.orphans = []string{"orphan"}
				runtime.snapshots["orphan"] = subagentSnapshot{Info: &Info{ID: "orphan", State: StateActive}}
				ctx := t.Context()
				if failure == "blocked parent" {
					ctx = NewCheckpointResumeFilter("parent").WithContext(ctx)
				}
				if err := s.Recover(ctx); err != nil {
					t.Fatal(err)
				}
				healthy, err := db.GetSubagent(t.Context(), "ws", "other")
				if err != nil {
					t.Fatal(err)
				}
				runtime.mu.Lock()
				queued, orphanStopped := len(runtime.queues), slices.Contains(runtime.stopped, "orphan")
				runtime.mu.Unlock()
				if healthy.Delivery != store.SubagentDeliveryClaimed || queued != 1 || !orphanStopped {
					t.Fatalf("unrelated recovery blocked: row=%+v queues=%d orphanStopped=%v",
						healthy, queued, orphanStopped)
				}
				if failure == "blocked parent" {
					synctest.Wait()
					s.mu.Lock()
					scheduled := s.wakeRetries[row.ParentSessionID]
					s.mu.Unlock()
					got, err := db.GetSubagent(t.Context(), "ws", row.ID)
					if scheduled || err != nil || got.Delivery != store.SubagentDeliveryPending {
						t.Fatalf("blocked batch = %+v, retry = %t, error = %v", got, scheduled, err)
					}
				}
				if failure == "fact write failed" {
					got, err := db.GetSubagent(t.Context(), "ws", row.ID)
					if err != nil || got.Delivery != store.SubagentDeliveryPending {
						t.Fatalf("failed fact write lost pending batch: %+v, %v", got, err)
					}
					synctest.Wait()
					db.mu.Lock()
					delete(db.worktreeFactsErrIDs, row.ID)
					db.mu.Unlock()
					time.Sleep(s.recoveryRetryDelay - time.Nanosecond)
					synctest.Wait()
					got, err = db.GetSubagent(t.Context(), "ws", row.ID)
					runtime.mu.Lock()
					queued = len(runtime.queues)
					runtime.mu.Unlock()
					if err != nil || got.Delivery != store.SubagentDeliveryPending || queued != 1 {
						t.Fatalf("fact recovery ignored the configured retry delay: %+v, queues=%d, %v",
							got, queued, err)
					}
					time.Sleep(time.Nanosecond)
					synctest.Wait()
					got, err = db.GetSubagent(t.Context(), "ws", row.ID)
					if err != nil || got.Delivery != store.SubagentDeliveryClaimed || got.WakeMessageID == nil ||
						got.WorktreeState().Facts.PRStatus != "none" {
						t.Fatalf("transient fact failure did not recover without a parent turn: %+v, %v", got, err)
					}
					runtime.mu.Lock()
					text := runtime.queues[*got.WakeMessageID]
					queued = len(runtime.queues)
					runtime.mu.Unlock()
					if queued != 2 || !strings.Contains(text, "Branch pending-facts") ||
						strings.Contains(text, "PR status unknown") {
						t.Fatalf("retry composed wake before saving checkout facts: queues=%d text=%q", queued, text)
					}
				}
			})
		})
	}

	t.Run("Should recover reservation admission wake and orphan boundaries IT-031 service", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		db.rows["stale"] = store.SessionSubagent{
			ID:              "stale",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			Status:          "queued",
			Origin:          "delegated",
			CreatedAt:       s.now().Add(-5 * time.Minute),
		}
		db.rows["running"] = store.SessionSubagent{
			ID:              "running",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			Status:          "running",
			Origin:          "delegated",
			ChildSessionID:  new("child"),
			PendingTask:     new("task"),
			Role:            "general",
			Delivery:        "none",
		}
		runtime.snapshots["child"] = subagentSnapshot{
			Info:   &Info{ID: "child", State: StateActive},
			Active: true,
			TurnID: "child-turn",
		}
		db.rows["missing-task"] = store.SessionSubagent{
			ID:              "missing-task",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			Status:          "running",
			Origin:          "delegated",
			ChildSessionID:  new("other"),
		}
		runtime.snapshots["other"] = subagentSnapshot{Info: &Info{ID: "other", State: StateActive}, Active: true}
		db.rows["complete"] = store.SessionSubagent{
			ID:              "complete",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			Status:          "completed",
			Origin:          "delegated",
			Delivery:        "claimed",
			WakeMessageID:   new("wake-existing"),
		}
		db.wakes["wake-existing"] = store.SessionSubagentWake{
			WakeMessageID:   "wake-existing",
			ParentSessionID: "parent",
			State:           "open",
			Route:           "queue",
		}
		db.orphans = []string{"orphan"}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if db.rows["stale"].Status != "failed" || db.rows["missing-task"].Status != "failed" ||
			runtime.admitted["running"] != "task" ||
			db.rows["running"].PendingTask != nil ||
			len(runtime.queues) != 1 {
			t.Fatal(db.rows, runtime.admitted, runtime.queues)
		}
		if len(runtime.stopped) != 2 || runtime.stopped[1] != "orphan" {
			t.Fatal(runtime.stopped)
		}
	})
	t.Run("Should fail fresh reservations from the previous run and wake the parent", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		snap := runtime.snapshots["parent"]
		snap.Active, snap.TurnID = false, ""
		runtime.snapshots["parent"] = snap
		db.rows["fresh"] = store.SessionSubagent{
			ID:              "fresh",
			WorkspaceID:     "ws",
			ParentSessionID: "parent",
			ParentTurnID:    "old-turn",
			Status:          "queued",
			Origin:          "delegated",
			WakePolicy:      store.SubagentWakePolicySettledOnly,
			Delivery:        "none",
			CreatedAt:       s.now().Add(-10 * time.Second),
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		row := db.rows["fresh"]
		if row.Status != "failed" || row.WakePolicy != store.SubagentWakePolicyAlways || row.Delivery != "claimed" ||
			len(runtime.queues) != 1 {
			t.Fatal(row, runtime.queues)
		}
	})
	t.Run(
		"Should publish a committed terminal row and preserve newest subscriber state IT-019 IT-032",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, runtime := newSubagentTestService(t)
				updates, cancel, err := s.SubscribeSubagentUpdates(t.Context(), "parent")
				if err != nil {
					t.Fatal(err)
				}
				defer cancel()
				row := requireSubagent(t, s, subagentTestRequest())
				settleTestChild(t, s, runtime, &row)
				synctest.Wait()
				observed := false
				for !observed {
					update := <-updates
					persisted, err := db.GetSubagent(t.Context(), "ws", update.Subagent.ID)
					if err != nil {
						t.Fatal(err)
					}
					if update.Subagent.Status == "completed" {
						if persisted.Status != "completed" {
							t.Fatal("published before commit")
						}
						observed = true
					}
				}
				if len(runtime.publishes) == 0 {
					t.Fatal("parent catalog never published")
				}
			})
		},
	)
}

// Invariant: lifecycle transitions preserve durable meaning and log safe failure context.
// Owner: session service; canonical suite: subagent_service_test.go.
func TestSubagentLifecycleBoundaries(t *testing.T) {
	t.Parallel()
	const rawCause = "wake store unavailable: token=example-secret"
	const safeCause = "wake store unavailable: token=[REDACTED]"
	shortCause := errors.New(rawCause)
	longCause := errors.New(rawCause + " " + strings.Repeat("write failed ", 250))
	for _, tc := range []struct {
		name          string
		ids           []string
		cause         error
		maxBytes      int
		wantID        string
		wantIDs       []string
		wantTruncated int
	}{
		{name: "Should log the known subagent ID", ids: []string{"sub-one"}, cause: shortCause, wantID: "sub-one"},
		{name: "Should log the subagent IDs of a grouped wake", ids: []string{"sub-one", "sub-two"}, cause: shortCause,
			wantIDs: []string{"sub-one", "sub-two"}},
		{name: "Should log the session when the wake has no subagent IDs", cause: shortCause},
		{name: "Should omit the failure log when wake cancellation succeeds"},
		{name: "Should redact and bound a long wake error to the default limit", cause: longCause, wantTruncated: 2048},
		{name: "Should honor the configured wake error limit", cause: longCause, maxBytes: 96, wantTruncated: 96},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			m := &Manager{
				logger:    slog.New(slog.NewJSONHandler(&output, nil)),
				subagents: &subagentWakeCancellationResult{err: tc.cause},
			}
			WithSubagentFailureLogBytes(tc.maxBytes)(m)
			meta, err := json.Marshal(acp.PromptSyntheticMeta{Kind: subagentWakeKind, SubagentIDs: tc.ids})
			if err != nil {
				t.Fatal(err)
			}
			m.publishSubagentWakeCanceled(t.Context(), &store.SessionInputQueueEntry{
				SessionID:       "sess-parent",
				MessageID:       "msg-wake",
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{Metadata: meta},
			})
			if tc.cause == nil {
				if output.Len() != 0 {
					t.Errorf("wake cancellation logged on success: %s", output.Bytes())
				}
				return
			}
			var row struct {
				Message     string   `json:"msg"`
				Level       string   `json:"level"`
				Operation   string   `json:"operation"`
				SessionID   string   `json:"session_id"`
				SubagentID  *string  `json:"subagent_id"`
				SubagentIDs []string `json:"subagent_ids"`
				Error       string   `json:"error"`
			}
			if err := json.Unmarshal(output.Bytes(), &row); err != nil {
				t.Fatal(err)
			}
			if row.Message != "session: subagent transition failed" || row.Level != "ERROR" ||
				row.Operation != "wake_canceled" || row.SessionID != "sess-parent" {
				t.Errorf("unexpected failure log: %s", output.Bytes())
			}
			if tc.wantTruncated == 0 {
				if row.Error != safeCause {
					t.Errorf("cause = %q, want %q", row.Error, safeCause)
				}
			} else if len(row.Error) != tc.wantTruncated || !strings.HasPrefix(row.Error, safeCause+" ") ||
				!strings.HasSuffix(row.Error, diagnostics.TruncationSuffix) {
				t.Errorf("cause = %q, want a redacted cause truncated to %d bytes", row.Error, tc.wantTruncated)
			}
			if (tc.wantID == "" && row.SubagentID != nil) ||
				(tc.wantID != "" && (row.SubagentID == nil || *row.SubagentID != tc.wantID)) ||
				!slices.Equal(row.SubagentIDs, tc.wantIDs) {
				t.Errorf("unexpected subagent correlation: %s", output.Bytes())
			}
		})
	}
	t.Run("Should release only the observed completed turn when idle release is enabled", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			child := &Session{ID: "child", currentTurnID: "first", currentPromptDone: make(chan struct{})}
			manager := &Manager{sessions: map[string]*Session{child.ID: child}}
			service := &subagentService{
				ctx:     t.Context(),
				runtime: managerSubagentRuntime{m: manager},
				launch:  func(run func()) { run() },
			}
			info := &Info{State: StateActive, RuntimeGeneration: child.RuntimeGeneration}
			turn := &subagentTurnResult{TurnID: child.currentTurnID, Completed: true}
			release := service.completedRelease(child.ID, store.SubagentStatusCompleted, info, turn)
			if release == nil {
				t.Fatal("missing completed turn release")
			}
			release()
			manager.supervision.IdleReleaseAfter = time.Hour
			child.currentTurnID = "second"
			turn.TurnID = child.currentTurnID
			release()
			if child.currentPromptDone == nil || child.currentTurnID != "second" {
				t.Fatal("changed the later turn")
			}
		})
	})
	t.Run("Should identify the child and turn when the completion wait expires", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			child := &Session{ID: "child-123", currentTurnID: "turn-456", currentPromptDone: make(chan struct{})}
			manager := &Manager{sessions: map[string]*Session{child.ID: child}}
			manager.supervision.IdleReleaseAfter = time.Hour
			runtime := managerSubagentRuntime{m: manager}
			err := runtime.ReleaseCompleted(t.Context(), child.ID, child.currentTurnID, child.RuntimeGeneration)
			if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), child.ID) ||
				!strings.Contains(err.Error(), child.currentTurnID) {
				t.Fatalf("completion wait error = %v, want the deadline, child ID and turn ID", err)
			}
		})
	})
	for _, tc := range []struct {
		name, status string
		info         Info
		active       bool
	}{
		{"running", "running", Info{State: StateActive}, true},
		{"auth", "waiting", Info{State: StateActive, PendingPermission: true}, true},
		{"input", "waiting", Info{State: StateActive, PendingClarifyCount: 1}, true},
		{"attention", "waiting", Info{State: StateActive, StopVerificationFailed: true}, true},
		{"done", "completed", Info{State: StateActive}, false},
		{"failed", "failed", Info{State: StateStopped, Failure: &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate_limited: retry after 30s"}}, false},
		{"canceled", "canceled", Info{State: StateStopped, StopReason: store.StopUserCanceled}, false},
		{"lost", "interrupted", Info{State: StateStopped}, false},
	} {
		t.Run("Should map "+tc.name+" UT-021 UT-033", func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			if len(runtime.publishes) != 1 {
				t.Fatalf("creation catalog events=%v", runtime.publishes)
			}
			runtime.snapshots[*row.ChildSessionID] = subagentSnapshot{Info: &tc.info, Active: tc.active}
			runtime.results[*row.ChildSessionID] = "last answer"
			if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
				t.Fatal(err)
			}
			wantPublishes := 2
			if tc.status == store.SubagentStatusRunning {
				wantPublishes = 1
			}
			if len(runtime.publishes) != wantPublishes {
				t.Fatalf("catalog events=%v want=%d", runtime.publishes, wantPublishes)
			}
			got := db.rows[row.ID]
			if got.Status != tc.status {
				t.Fatalf("got %s want %s", got.Status, tc.status)
			}
			if tc.status == "failed" &&
				(got.Error == nil || *got.Error != tc.info.Failure.Summary || got.Result == nil || *got.Result != "last answer") {
				t.Fatal(got)
			}
		})
	}
	t.Run("Should fail a subagent whose settling turn ended in a provider error UT-021", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		// The provider error ended the turn but left the child session alive.
		runtime.snapshots[*row.ChildSessionID] = subagentSnapshot{Info: &Info{State: StateActive}}
		runtime.results[*row.ChildSessionID] = "partial answer"
		runtime.turnErrors[*row.ChildSessionID] = "provider rate limited"
		if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
			t.Fatal(err)
		}
		got := db.rows[row.ID]
		if got.Status != "failed" || got.Error == nil || *got.Error != "provider rate limited" ||
			got.Result == nil || *got.Result != "partial answer" {
			t.Fatal(got)
		}
	})
	t.Run("Should leave canceled queued wake pending until parent settles UT-031", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, runtime, &row)
		wake := *db.rows[row.ID].WakeMessageID
		if err := s.OnWakeCanceled(t.Context(), "parent", wake); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Delivery != "pending" || db.wakes[wake].State != "canceled" {
			t.Fatal(db.rows[row.ID], db.wakes[wake])
		}
		if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Delivery != "claimed" || *db.rows[row.ID].WakeMessageID == wake {
			t.Fatal(db.rows[row.ID])
		}
	})
	t.Run("Should cancel descendants first and surface a child stop error UT-034 IT-028 service", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			db.rows["grandchild"] = store.SessionSubagent{
				ID:              "grandchild",
				ParentSessionID: *row.ChildSessionID,
				ChildSessionID:  new("grandchild-session"),
				Origin:          "delegated",
				Status:          "running",
				Delivery:        "none",
			}
			stopErr := testSubagentError()
			runtime.errorStop = stopErr
			s.launch = func(task func()) { task() }
			got, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
			synctest.Wait()
			if !errors.Is(err, stopErr) || got.Status != "cancel_requested" ||
				db.rows[row.ID].Delivery != "disposed" {
				t.Fatal(got, err)
			}
			if db.rows[row.ID].Status != store.SubagentStatusCanceled ||
				db.rows["grandchild"].Status != store.SubagentStatusCanceled {
				t.Fatal(db.rows)
			}
			if len(runtime.stopped) != 2 || runtime.stopped[0] != "grandchild-session" ||
				runtime.stopped[1] != *row.ChildSessionID {
				t.Fatal(runtime.stopped)
			}
			row.Status = "completed"
			db.rows[row.ID] = row.SessionSubagent
			got, err = s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
			if !errors.Is(err, stopErr) || got.Status != "completed" || len(runtime.stopped) != 4 ||
				runtime.stopped[3] != *row.ChildSessionID {
				t.Fatal(got, err, runtime.stopped)
			}
		})
	})
	t.Run("Should let an owning agent cancel without an active turn", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			snap := runtime.snapshots["parent"]
			snap.Active, snap.TurnID = false, ""
			runtime.snapshots["parent"] = snap
			foreign := SubagentActor{
				Kind:   "agent",
				ID:     "other",
				Caller: &SubagentCaller{WorkspaceID: "ws", SessionID: "other"},
			}
			if _, err := s.Cancel(t.Context(), foreign, row.ID, ""); err == nil {
				t.Fatal("foreign caller canceled the row")
			}
			owner := SubagentActor{
				Kind:   "agent",
				ID:     "parent",
				Caller: &SubagentCaller{WorkspaceID: "ws", SessionID: "parent"},
			}
			got, err := s.Cancel(t.Context(), owner, row.ID, "")
			synctest.Wait()
			if err != nil || got.Status != "cancel_requested" ||
				db.rows[row.ID].Status != store.SubagentStatusCanceled {
				t.Fatal(got, err, db.rows[row.ID])
			}
		})
	})
	t.Run("Should mark injected steer delivered without queue UT-057", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		snap := runtime.snapshots["parent"]
		snap.CanSteer = true
		runtime.snapshots["parent"] = snap
		runtime.steer = acp.SteerResult{Attempt: acp.SteerAttemptInjected}
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, runtime, &row)
		if db.rows[row.ID].Delivery != "delivered" || len(runtime.queues) != 0 || len(runtime.stopped) != 0 {
			t.Fatal(db.rows[row.ID])
		}
	})
}

type subagentWakeCancellationResult struct {
	SubagentService
	err error
}

func (s *subagentWakeCancellationResult) OnWakeCanceled(context.Context, string, string) error {
	return s.err
}

func TestSubagentModelValidation(t *testing.T) {
	t.Parallel()
	t.Run("Should bound unavailable models to ten UT-004", func(t *testing.T) {
		t.Parallel()
		options := make([]SubagentModelOption, 12)
		for i := range options {
			options[i].ID = string(rune('a' + i))
		}
		err := validateSubagentModel("gpt-9", "codex", options)
		typed, ok := errors.AsType[*SubagentError](err)
		if !ok || typed.Code != "model_unavailable" ||
			typed.Message != "Model gpt-9 is not available on codex. Available: a, b, c, d, e, f, g, h, i, j." {
			t.Fatal(err)
		}
	})
	t.Run("Should permit default with unavailable catalog UT-005", func(t *testing.T) {
		t.Parallel()
		if err := validateSubagentModel("default", "codex", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// UT-036/UT-037 lifecycle half: native tool identity owns one row and never owns a wake.
func TestSubagentNativeLifecycle(t *testing.T) {
	t.Run("Should reopen completed background work and settle its next result", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		at := s.now()
		launch := NativeSubagentEvent{
			WorkspaceID:        "ws",
			ParentTurnID:       "turn",
			ProviderToolCallID: "toolu_resume",
			ToolName:           "Agent",
			Background:         true,
			At:                 at,
		}
		apply := func(ev NativeSubagentEvent) {
			t.Helper()
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
		}
		apply(launch)
		done := nativeTaskEvent(
			"toolu_resume",
			acp.NativeTaskKindState,
			acp.NativeTaskStatusCompleted,
			new("first answer"),
		)
		done.At = at.Add(time.Second)
		apply(done)
		id := subagentID("parent", "toolu_resume")
		if db.rows[id].Status != "completed" {
			t.Fatal(db.rows[id])
		}
		// A delayed activity frame from before completion cannot reopen the row.
		resume := nativeTaskEvent("toolu_resume", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
		resume.At, resume.sequence = at, 2
		apply(resume)
		if db.rows[id].Status != "completed" {
			t.Fatal(db.rows[id])
		}
		delete(s.nativeKnown, "parent")
		resume.At, resume.sequence = at.Add(2*time.Second), 4
		resume.ParentTurnID = "next-turn"
		snap := runtime.snapshots["parent"]
		snap.TurnID = "next-turn"
		runtime.snapshots["parent"] = snap

		apply(resume)
		row := db.rows[id]
		if row.Status != "running" || row.WorkState != "working" || row.SettledAt != nil || row.Result != nil ||
			row.ParentTurnID != "next-turn" {
			t.Fatal(row)
		}
		stale := launch
		stale.ParentTurnID, stale.Status, stale.sequence = "next-turn", store.SubagentStatusFailed, 3
		stale.At = resume.At
		apply(stale)
		if got := db.rows[id]; got.Status != store.SubagentStatusRunning || got.NativeResumeSeq != 4 {
			t.Fatalf("older tool failure changed the resumed task: %+v", got)
		}
		done.ParentTurnID = "next-turn"
		done.At, done.sequence = at.Add(3*time.Second), 5
		done.Task.Summary = new("second answer")
		apply(done)
		apply(done)
		row = db.rows[id]
		if row.Status != "completed" || row.Result == nil || *row.Result != "second answer" || row.SettledAt == nil ||
			!row.SettledAt.Equal(done.At) ||
			len(runtime.queues) != 0 {
			t.Fatal(row, runtime.queues)
		}
		if err := s.OnParentTurnInterrupted(t.Context(), "parent", "next-turn"); err != nil {
			t.Fatal(err)
		}
		if len(s.nativeKnown["parent"]) != 0 {
			t.Fatal("finished resume retained native call tracking", s.nativeKnown["parent"])
		}
	})

	// Invariant: the launching call's input streams in, so a later event of the same call fills
	// the model and subagent type the first one lacked, without erasing them afterwards.
	t.Run("Should record the model and type a later streamed event names", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			ev := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "streamed",
				ToolName: "Agent", Title: "Map capabilities", SubagentType: "Explore", Status: "in_progress",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
			id := subagentID("parent", ev.ProviderToolCallID)
			if row := db.rows[id]; row.RuntimeModel != "" || row.Role != "Explore" {
				t.Fatal(row)
			}
			ev.Model = "sonnet"
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
			ev.Model, ev.SubagentType = "", ""
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[id]; row.RuntimeModel != "sonnet" || row.Role != "Explore" {
				t.Fatal(row)
			}
		})
	})
	t.Run("Should bind a running task before any usage is reported", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, _ := newSubagentTestService(t)
		apply := func(ev NativeSubagentEvent) {
			t.Helper()
			if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
				t.Fatal(err)
			}
		}
		apply(NativeSubagentEvent{
			WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "usage", ToolName: "Agent", sequence: 1,
		})
		id := subagentID("parent", "usage")
		running := nativeTaskEvent("usage", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
		running.sequence, running.At, running.Task.RunID = 2, s.now(), "0002"
		apply(running)
		if got := db.rows[id]; got.NativeRunID() != "0002" || got.Usage != nil || got.NativeResumeSeq != 0 {
			t.Fatalf("running task = %+v, run = %q", got, got.NativeRunID())
		}
		if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		final := nativeTaskEvent("usage", acp.NativeTaskKindState, acp.NativeTaskStatusKilled, nil)
		final.sequence, final.At, final.Task.RunID = 3, s.now().Add(time.Second), "0003"
		final.Task.Usage = &acp.NativeTaskUsage{TotalTokens: 900}
		apply(final)
		if got := db.rows[id]; got.Usage != nil || got.NativeRunID() != "0002" {
			t.Fatalf("foreign run claimed usage: %+v", got)
		}
		final.sequence, final.Task.RunID, final.Task.Usage = 4, "0002", &acp.NativeTaskUsage{TotalTokens: 14}
		apply(final)
		if got := db.rows[id]; got.Usage == nil || got.Usage.TotalTokens != 14 ||
			got.Status != store.SubagentStatusInterrupted {
			t.Fatalf("matching run lost usage: %+v", got)
		}
	})

	t.Run("Should require active evidence before a new run can settle a named resume", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, _ := newSubagentTestService(t)
		id, at := subagentID("parent", "named"), s.now()
		launch := NativeSubagentEvent{
			WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "named", ToolName: "Agent", sequence: 1,
		}
		if err := s.OnNativeToolEvent(ctx, "parent", launch); err != nil {
			t.Fatal(err)
		}
		if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		frame := func(seq int64, run, status string, tokens int64) {
			t.Helper()
			ev := nativeTaskEvent("named", acp.NativeTaskKindState, status, nil)
			ev.sequence, ev.At, ev.Task.RunID = seq, at.Add(time.Duration(seq)*time.Second), run
			ev.Task.Usage = &acp.NativeTaskUsage{TotalTokens: tokens}
			if status == acp.NativeTaskStatusCompleted {
				ev.Task.Summary = new("answer-" + run)
			}
			if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
				t.Fatal(err)
			}
		}
		frame(2, "0002", acp.NativeTaskStatusRunning, 21)
		frame(3, "0003", acp.NativeTaskStatusCompleted, 900)
		frame(4, "", acp.NativeTaskStatusCompleted, 900)
		if got := db.rows[id]; got.Status != store.SubagentStatusRunning || got.Result != nil ||
			got.NativeRunID() != "0002" || got.Usage == nil || got.Usage.TotalTokens != 21 || db.finalizeCalls != 1 {
			t.Fatalf("unbound answer changed task: %+v, usage = %+v", got, got.Usage)
		}
		frame(5, "0003", acp.NativeTaskStatusRunning, 10)
		frame(6, "0002", acp.NativeTaskStatusCompleted, 900)
		frame(7, "0003", acp.NativeTaskStatusCompleted, 35)
		got := db.rows[id]
		if got.Status != store.SubagentStatusCompleted || got.Result == nil || *got.Result != "answer-0003" ||
			got.NativeRunID() != "0003" || got.Usage == nil || got.Usage.TotalTokens != 35 || db.finalizeCalls != 2 {
			t.Fatalf("replacement task = %+v, usage = %+v", got, got.Usage)
		}
	})

	// The last named counters survive an anonymous resume, but the previous
	// run cannot complete the resumed task. Only newer activity can identify it.
	for _, tc := range []struct {
		name, nextRun string
	}{
		{name: "Should keep the anonymous answer and prior counters after a late named result"},
		{name: "Should accept an identified run after an anonymous resume", nextRun: "0003"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, runtime := newSubagentTestService(t)
			id, at := subagentID("parent", "native"), s.now()
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "native", ToolName: "Agent", sequence: 1,
			}
			apply := func(ev NativeSubagentEvent) {
				t.Helper()
				if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			frame := func(seq int64, when time.Time, turn, run, status string, tokens int64) {
				t.Helper()
				task := acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, ToolCallID: "native", RunID: run, Status: status,
				}
				if tokens > 0 {
					task.Usage = &acp.NativeTaskUsage{TotalTokens: tokens}
				}
				if status == acp.NativeTaskStatusCompleted {
					task.Summary = new("answer-" + run)
				}
				ev, ok, err := NativeSubagentEventFromStored("ws", storedNativeTaskFrame(t, seq, when, turn, task))
				if err != nil || !ok {
					t.Fatalf("decode frame %d = %t, error = %v", seq, ok, err)
				}
				apply(ev)
			}
			apply(launch)
			frame(2, at, "turn", "0002", acp.NativeTaskStatusRunning, 21)
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			start, later := at.Add(time.Second), at.Add(2*time.Second)
			frame(4, start, "turn", "", acp.NativeTaskStatusRunning, 0)
			frame(5, later, "turn", "0002", acp.NativeTaskStatusCompleted, 900)
			// Neither a repeated receipt nor stale activity can change the owner.
			launch.Status, launch.sequence, launch.At = store.SubagentStatusCompleted, 6, later
			apply(launch)
			frame(3, later, "turn", "0003", acp.NativeTaskStatusRunning, 900)
			frame(7, at, "turn", "0003", acp.NativeTaskStatusRunning, 900)
			frame(8, later, "other", "0003", acp.NativeTaskStatusRunning, 900)
			frame(9, later, "turn", "0001", acp.NativeTaskStatusRunning, 900)
			frame(10, later, "turn", "0002", acp.NativeTaskStatusRunning, 900)
			frame(11, later, "turn", "0002", acp.NativeTaskStatusCompleted, 900)
			frame(12, later, "turn", "0003", acp.NativeTaskStatusCompleted, 900)
			if got := db.rows[id]; got.Status != store.SubagentStatusRunning || got.Result != nil ||
				got.NativeResumeSeq != 4 || got.NativeRunID() != "0002" || got.Usage == nil ||
				got.Usage.TotalTokens != 21 || db.finalizeCalls != 1 {
				t.Fatalf("stale evidence changed the resume: %+v, usage = %+v", got, got.Usage)
			}
			wantRun, wantTokens := "0002", int64(21)
			if tc.nextRun != "" {
				frame(13, later, "turn", tc.nextRun, acp.NativeTaskStatusRunning, 0)
				frame(14, later, "turn", "0002", acp.NativeTaskStatusCompleted, 900)
				wantRun, wantTokens = tc.nextRun, 35
			}
			frame(15, later, "turn", tc.nextRun, acp.NativeTaskStatusCompleted, 35)
			frame(16, later, "turn", "0002", acp.NativeTaskStatusCompleted, 900)
			got := db.rows[id]
			if got.Status != store.SubagentStatusCompleted ||
				got.Result == nil ||
				*got.Result != "answer-"+tc.nextRun ||
				got.NativeRunID() != wantRun ||
				got.Usage == nil ||
				got.Usage.TotalTokens != wantTokens ||
				db.finalizeCalls != 2 ||
				len(runtime.queues) != 0 {
				t.Fatalf("resumed task = %+v, usage = %+v, finalizations = %d", got, got.Usage, db.finalizeCalls)
			}
		})
	}

	// A live cancellation report can finish accounting, never settle the interrupted run again.
	t.Run("Should accept only the interrupted run's live final totals", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, db, runtime := newSubagentTestService(t)
			at := s.now()
			id := subagentID("parent", "usage")
			apply := func(ev NativeSubagentEvent) {
				t.Helper()
				if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			apply(NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "usage", ToolName: "Agent", sequence: 1,
			})
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			hook := &subagentTestHook{}
			s.settled = hook
			first := nativeTaskEvent("usage", acp.NativeTaskKindState, acp.NativeTaskStatusStopped, new("stopped"))
			first.sequence, first.At, first.Task.RunID = 2, at.Add(time.Second), "0001"
			first.Task.Usage = &acp.NativeTaskUsage{TotalTokens: 90, ToolUses: 2}
			apply(first)
			synctest.Wait()
			if got := db.rows[id]; got.Status != store.SubagentStatusInterrupted || got.Result != nil ||
				got.Usage == nil || *got.Usage != (store.SubagentUsage{TotalTokens: 90, ToolUses: 2}) || hook.calls != 0 {
				t.Fatalf("first usage after interruption = %+v, hooks = %d", got, hook.calls)
			}

			resume := nativeTaskEvent("usage", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
			resume.sequence, resume.At, resume.Task.RunID = 4, at.Add(2*time.Second), "0002"
			resume.Task.Usage = &acp.NativeTaskUsage{TotalTokens: 10, ToolUses: 1}
			apply(resume)
			s.now = func() time.Time { return at.Add(3 * time.Second) }
			if err := db.UpdateProgress(ctx, id, "last progress", s.now()); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			before := db.rows[id]
			for _, tc := range []struct {
				seq               int64
				turn, run, status string
			}{
				{3, "turn", "0002", acp.NativeTaskStatusKilled},
				{4, "turn", "0002", acp.NativeTaskStatusKilled},
				{5, "other", "0002", acp.NativeTaskStatusKilled},
				{6, "turn", "0001", acp.NativeTaskStatusKilled},
				{7, "turn", "0003", acp.NativeTaskStatusKilled},
				{8, "turn", "0002", acp.NativeTaskStatusRunning},
			} {
				ev := nativeTaskEvent("usage", acp.NativeTaskKindState, tc.status, nil)
				ev.sequence, ev.ParentTurnID, ev.Task.RunID = tc.seq, tc.turn, tc.run
				ev.At = s.now() // Activity at the interruption time cannot resume the row.
				ev.Task.Usage = &acp.NativeTaskUsage{TotalTokens: 999, ToolUses: 99}
				apply(ev)
				if got := db.rows[id]; got.Usage == nil ||
					*got.Usage != (store.SubagentUsage{TotalTokens: 10, ToolUses: 1}) {
					t.Fatalf("rejected frame %+v changed usage: %+v", tc, got.Usage)
				}
			}
			final := nativeTaskEvent("usage", acp.NativeTaskKindState, acp.NativeTaskStatusKilled, new("canceled"))
			final.sequence, final.At, final.Task.RunID = 9, at.Add(4*time.Second), "0002"
			final.Task.Usage = &acp.NativeTaskUsage{TotalTokens: 45, ToolUses: 3}
			apply(final)
			apply(final)
			synctest.Wait()
			got := db.rows[id]
			if got.Usage == nil || *got.Usage != (store.SubagentUsage{TotalTokens: 45, ToolUses: 3}) ||
				got.Status != store.SubagentStatusInterrupted || got.NativeResumeSeq != 4 || got.Result != nil ||
				got.Error != nil || got.Progress != before.Progress || got.SettledAt == nil || !got.SettledAt.Equal(s.now()) ||
				got.Delivery != store.SubagentDeliveryNone || len(runtime.queues) != 0 || db.finalizeCalls != 2 || hook.calls != 1 {
				t.Fatalf(
					"interrupted row = %+v, finalizations = %d, hooks = %d, queues = %v",
					got,
					db.finalizeCalls,
					hook.calls,
					runtime.queues,
				)
			}
		})
	})
	// Invariant: each run keeps its own usage even when a resumed run reports smaller figures.
	t.Run("Should keep a native subagent's running usage", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "usage",
				ToolName: "Agent", Title: "Map capabilities", Status: "in_progress",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			frame := func(runID string, tokens, tools int64) NativeSubagentEvent {
				return NativeSubagentEvent{
					WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "usage",
					Task: &NativeSubagentTask{
						Kind:  acp.NativeTaskKindProgress,
						RunID: runID,
						Usage: &acp.NativeTaskUsage{TotalTokens: tokens, ToolUses: tools},
					},
				}
			}
			id := subagentID("parent", launch.ProviderToolCallID)
			for _, ev := range []NativeSubagentEvent{frame("0001", 900, 4), frame("0001", 100, 1)} {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			if usage := db.rows[id].Usage; usage == nil || usage.TotalTokens != 900 || usage.ToolUses != 4 {
				t.Fatal(usage)
			}
			done := launch
			done.Status, done.Result = "completed", "answer"
			if err := s.OnNativeToolEvent(t.Context(), "parent", done); err != nil {
				t.Fatal(err)
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", frame("0001", 1200, 3)); err != nil {
				t.Fatal(err)
			}
			if usage := db.rows[id].Usage; usage == nil || usage.TotalTokens != 1200 || usage.ToolUses != 4 {
				t.Fatal(usage)
			}
			resumed := frame("0002", 300, 2)
			resumed.At, resumed.sequence = s.now().Add(time.Second), 5
			if err := s.OnNativeToolEvent(t.Context(), "parent", resumed); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[id]; row.Status != store.SubagentStatusRunning || row.Usage == nil ||
				*row.Usage != (store.SubagentUsage{TotalTokens: 300, ToolUses: 2}) {
				t.Fatalf("resumed row = %#v, want 300 tokens and two tool uses", row)
			}
		})
	})
	t.Run("Should settle native work once without a wake", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			hook := &subagentTestHook{}
			s.settled = hook
			ev := NativeSubagentEvent{
				WorkspaceID:        "ws",
				ParentTurnID:       "turn",
				ProviderToolCallID: "native-tool",
				ToolName:           "Agent",
				Title:              "Review the diff (high effort)",
				Model:              "sonnet-5.5",
				Status:             "in_progress",
			}
			for range 2 {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			id := subagentID("parent", ev.ProviderToolCallID)
			row := db.rows[id]
			if len(db.rows) != 1 || row.Origin != "provider_native" || row.ChildSessionID != nil ||
				row.Title != ev.Title ||
				row.RuntimeModel != ev.Model ||
				row.ProviderToolCallID != ev.ProviderToolCallID {
				t.Fatal(row)
			}
			ev.Title = "Survey BRIEF.md risks"
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
			if db.rows[id].Title != ev.Title {
				t.Fatalf("updated title = %q", db.rows[id].Title)
			}
			ev.Status = "completed"
			ev.Result = "native answer"
			for range 2 {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			synctest.Wait()
			row = db.rows[id]
			if row.Status != "completed" || row.Result == nil || *row.Result != ev.Result || row.Delivery != "none" ||
				len(runtime.queues) != 0 ||
				hook.calls != 1 {
				t.Fatal(row, hook.calls)
			}
			ev.ProviderToolCallID = "missing"
			ev.ToolName = ""
			for range 2 {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			if len(db.rows) != 1 || len(s.nativeMisses) != 1 {
				t.Fatal(db.rows, s.nativeMisses)
			}
		})
	})
	// Issue #766: a background launch returns at once; its receipt must not settle the row.
	t.Run("Should run a background launch until the provider ends its turn", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			hook := &subagentTestHook{}
			s.settled = hook
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "toolu_background", ToolName: "Agent",
				Title: "S1 queue core implementation", Status: "in_progress", Background: true,
			}
			foreground := launch
			foreground.ProviderToolCallID, foreground.Background = "toolu_foreground", false
			for _, ev := range []NativeSubagentEvent{launch, foreground} {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			// The receipt carries no background evidence of its own when only the input flagged it.
			receipt := launch
			receipt.Background, receipt.Status = false, "completed"
			receipt.Result = "Async agent launched successfully."
			if err := s.OnNativeToolEvent(t.Context(), "parent", receipt); err != nil {
				t.Fatal(err)
			}
			id := subagentID("parent", launch.ProviderToolCallID)
			if row := db.rows[id]; row.Status != "running" || row.Result != nil || hook.calls != 0 {
				t.Fatal(row, hook.calls)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "other-turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			if db.rows[id].Status != "running" {
				t.Fatal(db.rows[id])
			}
			done := time.Date(2026, 10, 16, 17, 30, 0, 0, time.UTC)
			if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", done); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			row := db.rows[id]
			if row.Status != "completed" || row.Result != nil || row.SettledAt == nil || !row.SettledAt.Equal(done) ||
				row.Delivery != "none" || len(runtime.queues) != 0 || hook.calls != 1 {
				t.Fatal(row, hook.calls)
			}
			// A foreground call that never returned is not completed by the turn's answer.
			if row := db.rows[subagentID("parent", foreground.ProviderToolCallID)]; row.Status != "running" {
				t.Fatal(row)
			}
		})
	})
	// Invariant: each background task settles on its own terminal evidence before the turn ends; a later
	// summary fills a missing result once without another settle, and nothing reopens a terminal row.
	t.Run("Should settle each background task on its own lifecycle before the turn ends", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			hook := &subagentTestHook{}
			s.settled = hook
			for _, call := range []string{"toolu_quick", "toolu_slow", "toolu_fail"} {
				launch := NativeSubagentEvent{
					WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, ToolName: "Agent",
					Status: "in_progress", Background: true,
				}
				if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
					t.Fatal(err)
				}
			}
			apply := func(ev NativeSubagentEvent) {
				t.Helper()
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
			}
			quick, slow, fail := subagentID("parent", "toolu_quick"), subagentID("parent", "toolu_slow"),
				subagentID("parent", "toolu_fail")
			apply(nativeTaskEvent("toolu_quick", acp.NativeTaskKindSpawn, "", nil))
			apply(nativeTaskEvent("toolu_quick", acp.NativeTaskKindState, acp.NativeTaskStatusPaused, nil))
			if row := db.rows[quick]; row.Status != store.SubagentStatusRunning || hook.calls != 0 {
				t.Fatal("paused task left running:", row, hook.calls)
			}
			apply(nativeTaskEvent("toolu_quick", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, nil))
			settled := db.rows[quick]
			if settled.Status != store.SubagentStatusCompleted || settled.Result != nil || settled.SettledAt == nil ||
				hook.calls != 1 || db.rows[slow].Status != store.SubagentStatusRunning {
				t.Fatal("terminal patch did not settle only its task:", settled, hook.calls, db.rows[slow])
			}
			receipt := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "toolu_quick", ToolName: "Agent",
				Status: "completed", Result: "Async agent launched successfully.",
			}
			apply(receipt)
			apply(
				nativeTaskEvent(
					"toolu_quick",
					acp.NativeTaskKindState,
					acp.NativeTaskStatusCompleted,
					new("Found 3 owners"),
				),
			)
			apply(
				nativeTaskEvent(
					"toolu_quick",
					acp.NativeTaskKindState,
					acp.NativeTaskStatusCompleted,
					new("second summary"),
				),
			)
			apply(nativeTaskEvent("toolu_quick", acp.NativeTaskKindProgress, "", new("late progress")))
			time.Sleep(time.Second)
			synctest.Wait()
			row := db.rows[quick]
			if row.Status != store.SubagentStatusCompleted || row.Result == nil || *row.Result != "Found 3 owners" ||
				!row.SettledAt.Equal(
					*settled.SettledAt,
				) || row.Progress != "" || row.Delivery != store.SubagentDeliveryNone ||
				hook.calls != 1 {
				t.Fatal("enrichment changed more than the missing result:", row, hook.calls)
			}
			failed := nativeTaskEvent("toolu_fail", acp.NativeTaskKindState, acp.NativeTaskStatusFailed, new("partial"))
			failed.Task.Error = "tool crashed"
			apply(failed)
			if row := db.rows[fail]; row.Status != store.SubagentStatusFailed || row.Error == nil ||
				*row.Error != "tool crashed" || row.Result == nil || *row.Result != "partial" {
				t.Fatal("failed task:", row)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			// The slow task had no terminal evidence: only it takes the turn-end fallback.
			if row := db.rows[slow]; row.Status != store.SubagentStatusCompleted || row.Result != nil ||
				db.rows[fail].Status != store.SubagentStatusFailed || hook.calls != 3 || len(runtime.queues) != 0 {
				t.Fatal("turn-end fallback:", row, db.rows[fail], hook.calls)
			}
		})
	})
	// Invariant: a stored native summary keeps the configured result allowance, and a cut made before
	// storage is reported as result_truncated through the committed ledger path.
	t.Run("Should keep native summaries up to the result limit and report earlier cuts", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("résumé ", 3000) // > 16 KiB of non-ASCII text, < 60000 characters.
		// Fewer characters than the configured limit, but more bytes than the storage bound.
		oversized := strings.Repeat("é", acp.NativeTaskSummaryMaxBytes/2+5)
		for name, tc := range map[string]struct {
			summary   string
			want      string
			truncated bool
		}{
			"Should keep a summary within the result limit": {summary: long, want: long},
			"Should report a cut made at the storage bound": {
				summary: oversized, want: strings.Repeat("é", acp.NativeTaskSummaryMaxBytes/2), truncated: true,
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				s, db, _ := newSubagentTestService(t)
				s.resultLimit = func(context.Context, string) (int, error) { return 1000000, nil }
				launch := NativeSubagentEvent{
					WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "toolu_long", ToolName: "Agent",
					Status: "in_progress", Background: true,
				}
				if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
					t.Fatal(err)
				}
				observation := &acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, TaskID: "agent-long", ToolCallID: "toolu_long",
					Status: acp.NativeTaskStatusCompleted, Summary: new(tc.summary),
				}
				content, err := transcript.MarshalAgentEvent(acp.AgentEvent{
					Type: acp.EventTypeNativeTask, TurnID: "turn", ToolCallID: "toolu_long",
				}.WithNativeTask(observation))
				if err != nil {
					t.Fatal(err)
				}
				ev, ok, err := NativeSubagentEventFromStored("ws", store.SessionEvent{
					TurnID: "turn", Type: acp.EventTypeNativeTask, Content: content,
				})
				if err != nil || !ok {
					t.Fatal(ok, err)
				}
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
				row := db.rows[subagentID("parent", "toolu_long")]
				if row.Status != store.SubagentStatusCompleted || row.Result == nil || *row.Result != tc.want ||
					row.ResultTruncated != tc.truncated {
					t.Fatalf("row result=%d truncated=%v status=%s", len(*row.Result), row.ResultTruncated, row.Status)
				}
			})
		}
	})
	// Invariant: stopped/killed tasks become canceled; a foreground call keeps its tool result as the outcome;
	// progress feeds the existing coalesced progress owner.
	t.Run("Should cancel stopped tasks and leave foreground outcomes to their tool result", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			s.now = func() time.Time { return time.Now().UTC() }
			for _, call := range []string{"toolu_killed", "toolu_foreground"} {
				launch := NativeSubagentEvent{
					WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, ToolName: "Agent",
					Status: "in_progress", Background: call == "toolu_killed",
				}
				if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
					t.Fatal(err)
				}
			}
			for _, ev := range []NativeSubagentEvent{
				nativeTaskEvent("toolu_foreground", acp.NativeTaskKindProgress, "", new("Reading go.mod")),
				nativeTaskEvent("toolu_foreground", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, new("short")),
				nativeTaskEvent("toolu_killed", acp.NativeTaskKindState, acp.NativeTaskStatusKilled, nil),
			} {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(time.Second)
			synctest.Wait()
			foreground := db.rows[subagentID("parent", "toolu_foreground")]
			if foreground.Status != store.SubagentStatusRunning || foreground.Progress != "Reading go.mod" {
				t.Fatal("foreground row:", foreground)
			}
			if row := db.rows[subagentID("parent", "toolu_killed")]; row.Status != store.SubagentStatusCanceled ||
				row.Result != nil {
				t.Fatal("killed task:", row)
			}
			result := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "toolu_foreground", ToolName: "Agent",
				Status: "completed", Result: "full foreground answer",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", result); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[subagentID("parent", "toolu_foreground")]; row.Status != store.SubagentStatusCompleted ||
				row.Result == nil || *row.Result != "full foreground answer" {
				t.Fatal("foreground result:", row)
			}
		})
	})
	// Invariant: observations never create rows; one that precedes its call waits (bounded) for it, other
	// turns' frames are stale, and observations still uncorrelated at turn end are dropped.
	t.Run("Should hold early observations for their call and drop uncorrelated ones", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			early := nativeTaskEvent(
				"toolu_late_call",
				acp.NativeTaskKindState,
				acp.NativeTaskStatusCompleted,
				new("done early"),
			)
			background := true
			early.Task.Background = &background
			for _, ev := range []NativeSubagentEvent{
				early, nativeTaskEvent("toolu_shell", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, nil),
			} {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			if len(db.rows) != 0 {
				t.Fatal("observation created rows:", db.rows)
			}
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "toolu_late_call", ToolName: "Agent",
				Status: "in_progress",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[subagentID("parent", "toolu_late_call")]; row.Status != store.SubagentStatusCompleted ||
				row.Result == nil || *row.Result != "done early" {
				t.Fatal("early observation was not applied to its call:", row)
			}
			stale := nativeTaskEvent("toolu_late_call", acp.NativeTaskKindState, acp.NativeTaskStatusFailed, new("x"))
			stale.ParentTurnID = "other-turn"
			if err := s.OnNativeToolEvent(t.Context(), "parent", stale); err != nil {
				t.Fatal(err)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if row := db.rows[subagentID("parent", "toolu_late_call")]; row.Status != store.SubagentStatusCompleted ||
				len(db.rows) != 1 || len(s.nativeQueued) != 0 {
				t.Fatal("stale or uncorrelated observation leaked:", row, db.rows, s.nativeQueued)
			}
		})
	})
	t.Run("Should interrupt a background launch when its turn is canceled", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "toolu_background", ToolName: "Agent",
				Status: "completed", Background: true, Result: "Async agent launched successfully.",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnInterrupted(t.Context(), "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[subagentID("parent", launch.ProviderToolCallID)]; row.Status != "interrupted" ||
				row.Result != nil {
				t.Fatal(row)
			}
		})
	})
}

func nativeTaskEvent(call string, kind acp.NativeTaskKind, status string, summary *string) NativeSubagentEvent {
	task := &NativeSubagentTask{Kind: kind, Status: status, Summary: summary}
	if summary != nil {
		task.Progress = *summary
	}
	return NativeSubagentEvent{WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, Task: task}
}

// UT-032/UT-057 and IT-025 service half: asynchronous injection completion owns the single fallback.
func TestSubagentSteerCompletion(t *testing.T) {
	t.Parallel()
	for _, injected := range []bool{true, false} {
		name := "Should deliver successful pending injection"
		if !injected {
			name = "Should queue failed pending injection once"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, runtime := newSubagentTestService(t)
				snap := runtime.snapshots["parent"]
				snap.CanSteer = true
				runtime.snapshots["parent"] = snap
				completion := make(chan error, 1)
				runtime.steer = acp.SteerResult{Attempt: acp.SteerAttemptPendingInjection, Completion: completion}
				row := requireSubagent(t, s, subagentTestRequest())
				settleTestChild(t, s, runtime, &row)
				if injected {
					completion <- nil
				} else {
					completion <- testSubagentError()
				}
				close(completion)
				synctest.Wait()
				current := db.rows[row.ID]
				wake := db.wakes[*current.WakeMessageID]
				if injected {
					if current.Delivery != "delivered" || len(runtime.queues) != 0 {
						t.Fatal(current)
					}
				} else {
					if !wake.SteerRequeued || wake.Route != "queue" || len(runtime.queues) != 1 {
						t.Fatal(wake)
					}
					if err := s.OnSteerOutcome(t.Context(), "parent", wake.WakeMessageID, false); err != nil {
						t.Fatal(err)
					}
					if err := s.OnSteerOutcome(t.Context(), "parent", wake.WakeMessageID, true); err != nil {
						t.Fatal(err)
					}
					if db.rows[row.ID].Delivery != store.SubagentDeliveryClaimed ||
						db.wakes[wake.WakeMessageID].State != store.SubagentWakeStateOpen {
						t.Fatal("late steering callback settled the queued fallback", db.rows[row.ID])
					}
					if len(runtime.queues) != 1 {
						t.Fatal(runtime.queues)
					}
				}
			})
		})
	}
}

// IT-031 database boundary: recovery consumes persisted tasks and stale reservations against real SQLite.
// The runtime fixture is the I/O boundary; the port, constraints and transactions are production code.
func TestSubagentDatabaseRecovery(t *testing.T) {
	t.Run("Should recover a delegated admission and wake only from top-level events", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		child := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
		rt := managerSubagentRuntime{h.manager}
		row := &store.SessionSubagent{ID: "delegation", ChildSessionID: &child.ID, ParentSessionID: "parent"}
		input := acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "wake", Text: "do the work"}.
			WithMessageID(row.ID).WithPromptOrigin(&acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindSession, SessionID: row.ParentSessionID, WorkspaceID: h.workspaceID, Hop: 1,
		})
		done := acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "wake"}
		recordReplyEvent(t, h, child, input.WithProviderToolMetadata("nested", "", ""))
		recordReplyEvent(t, h, child, done.WithProviderToolMetadata("nested", "", ""))
		if admitted, err := rt.HasAdmission(t.Context(), row); err != nil || admitted {
			t.Fatalf("nested admission = %t, %v", admitted, err)
		}
		if completed, err := rt.WakeTurnCompleted(t.Context(), child.ID, "wake"); err != nil || completed {
			t.Fatalf("nested completion = %t, %v", completed, err)
		}
		recordReplyEvent(t, h, child, input)
		recordReplyEvent(t, h, child, done)
		if admitted, err := rt.HasAdmission(t.Context(), row); err != nil || !admitted {
			t.Fatalf("delegated admission = %t, %v", admitted, err)
		}
		if completed, err := rt.WakeTurnCompleted(t.Context(), child.ID, "wake"); err != nil || !completed {
			t.Fatalf("wake completion = %t, %v", completed, err)
		}
	})
	t.Run("Should recover committed cancellation totals without reopening interrupted work", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		parent := createSession(t, h.harness)
		t.Cleanup(func() { reportSessionStop(t, h.harness, parent.ID) })
		at := h.manager.now().UTC().Add(-time.Minute)
		row, _, err := h.db.ReserveSubagent(ctx, &store.SessionSubagent{
			ID: "native", WorkspaceID: h.workspaceID, ParentSessionID: parent.ID, ParentTurnID: "turn",
			Origin: store.SubagentOriginProviderNative, ProviderToolCallID: "call", IdempotencyKey: "call",
			RequestFingerprint: "native:call", Title: "Task", Depth: 1, Status: store.SubagentStatusRunning,
			WakePolicy: store.SubagentWakePolicySettledOnly, CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, changed, err := h.db.BindNativeSubagentRun(
			ctx,
			row.ID,
			"turn",
			"0002",
			1,
			nil,
			at,
		); err != nil ||
			!changed {
			t.Fatalf("bound = %t, error = %v", changed, err)
		}
		stopped, changed, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: row.ID, Status: store.SubagentStatusInterrupted, SettledAt: at.Add(time.Second),
		})
		if err != nil || !changed || stopped.SettledAt == nil {
			t.Fatalf("interrupted = %+v, changed = %t, error = %v", stopped, changed, err)
		}
		// Both reports commit after interruption but were stamped before or at settlement.
		for _, task := range []acp.NativeTaskObservation{
			{Status: acp.NativeTaskStatusKilled, Usage: &acp.NativeTaskUsage{TotalTokens: 42, ToolUses: 1}},
			{Status: acp.NativeTaskStatusStopped, Usage: &acp.NativeTaskUsage{TotalTokens: 27, ToolUses: 3}},
		} {
			task.Kind, task.RunID, task.ToolCallID = acp.NativeTaskKindState, "0002", "call"
			task.Summary = new("cancellation summary")
			stamp := *stopped.SettledAt
			if task.Status == acp.NativeTaskStatusKilled {
				stamp = stamp.Add(-time.Millisecond)
			}
			frame := storedNativeTaskFrame(t, 0, stamp, "turn", task)
			frame.AgentName = parent.Info().AgentName
			if err := parent.recorderHandle().Record(ctx, frame); err != nil {
				t.Fatal(err)
			}
		}
		if before, err := h.db.GetSubagent(ctx, h.workspaceID, row.ID); err != nil || before.Usage != nil {
			t.Fatalf("unexpected live projection before restart: %+v, error = %v", before, err)
		}
		restarted, _, _ := newSubagentTestService(t)
		restarted.store, restarted.runtime, restarted.now = h.db, managerSubagentRuntime{h.manager}, h.manager.now
		for range 2 {
			if err := restarted.recoverNativeResults(ctx); err != nil {
				t.Fatal(err)
			}
			got, err := h.db.GetSubagent(ctx, h.workspaceID, row.ID)
			if err != nil || got.Usage == nil || *got.Usage != (store.SubagentUsage{TotalTokens: 42, ToolUses: 3}) ||
				got.Status != store.SubagentStatusInterrupted || got.Result != nil || got.SettledAt == nil ||
				!got.SettledAt.Equal(
					*stopped.SettledAt,
				) || got.Delivery != stopped.Delivery || got.NativeResumeSeq != 0 {
				t.Fatalf("recovered cancellation = %+v, usage = %+v, error = %v", got, got.Usage, err)
			}
		}
	})

	t.Run("Should reconcile durable admissions and stale reservations", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		parent := createSession(t, h.harness)
		child := createSession(t, h.harness)
		s, _, runtime := newSubagentTestService(t)
		s.store = h.db
		runtime.snapshots[parent.ID] = runtime.snapshots["parent"]
		snapshot := runtime.snapshots[parent.ID]
		info := *snapshot.Info
		info.ID = parent.ID
		info.WorkspaceID = h.workspaceID
		snapshot.Info = &info
		runtime.snapshots[parent.ID] = snapshot
		runtime.snapshots[child.ID] = subagentSnapshot{
			Info:   &Info{ID: child.ID, WorkspaceID: h.workspaceID, State: StateActive},
			Active: true,
		}
		stale := store.SessionSubagent{
			ID:                 "sub-stale",
			WorkspaceID:        h.workspaceID,
			ParentSessionID:    parent.ID,
			ParentTurnID:       "turn",
			Origin:             "delegated",
			IdempotencyKey:     "stale",
			RequestFingerprint: "stale",
			Title:              "Stale",
			Role:               "general",
			Depth:              1,
			Status:             "queued",
			WorkState:          "working",
			WakePolicy:         store.SubagentWakePolicyAlways,
			Delivery:           "none",
			PendingTask:        new("task"),
			CreatedAt:          s.now().Add(-5 * time.Minute),
		}
		if _, _, err := h.db.ReserveSubagent(t.Context(), &stale); err != nil {
			t.Fatal(err)
		}
		running := stale
		running.ID = "sub-running"
		running.IdempotencyKey = "running"
		running.RequestFingerprint = "running"
		running.CreatedAt = s.now()
		running.PendingTask = new("recover task")
		if _, _, err := h.db.ReserveSubagent(t.Context(), &running); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.LinkChild(t.Context(), running.ID, child.ID, s.now()); err != nil {
			t.Fatal(err)
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := h.db.GetSubagent(t.Context(), h.workspaceID, stale.ID)
		if err != nil || got.Status != "failed" || got.Error == nil || *got.Error != "delegation interrupted" {
			t.Fatal(got, err)
		}
		got, err = h.db.GetSubagent(t.Context(), h.workspaceID, running.ID)
		if err != nil || got.PendingTask != nil || runtime.admitted[running.ID] != "recover task" ||
			got.Status != "running" {
			t.Fatal(got, err)
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(runtime.admitted) != 1 {
			t.Fatal(runtime.admitted)
		}
	})
}

// UT-003/UT-005/UT-017: provider availability reports exact constraints, separate from model advisories.
// Owner: session target resolution; the service suite owns these caller-visible errors.
func TestSubagentProviderAvailability(t *testing.T) {
	t.Run("Should bound capability models without restricting delegate targets UT-017", func(t *testing.T) {
		t.Parallel()
		models := make([]modelcatalog.Model, 0, 1222)
		for _, provider := range []string{"available", "absent"} {
			for i := range 611 {
				models = append(models, modelcatalog.Model{ProviderID: provider, ModelID: fmt.Sprintf("model-%03d", i)})
			}
		}
		h := newHarness(t, WithModelCatalog(modelCatalogStub{models: models}))
		h.cfg.Providers["available"] = compozyconfig.ProviderConfig{
			Command: "go", AuthMode: compozyconfig.ProviderAuthModeNone,
			Models: compozyconfig.ProviderModelsConfig{Default: "model-610"},
		}
		h.cfg.Providers["absent"] = compozyconfig.ProviderConfig{
			Command: "compozy-test-nonexistent-provider", AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
		}
		runtime := managerSubagentRuntime{h.manager}
		parent := &Info{WorkspaceID: h.workspaceID, AgentName: "coder", Provider: "available", Model: "model-609"}
		_, options, err := runtime.Capabilities(t.Context(), parent)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, option := range options {
			if option.Provider != "available" && option.Provider != "absent" {
				continue
			}
			found++
			if option.ModelsTotal != 611 || !option.ModelsTruncated {
				t.Fatal(option)
			}
			if option.Provider == "absent" {
				if option.CanDelegate || len(option.Models) != 0 {
					t.Fatal(option)
				}
			} else if !option.CanDelegate || len(option.Models) != 40 || option.Models[0].ID != "model-609" || option.Models[1].ID != "model-610" || option.Models[2].ID != "model-000" {
				t.Fatal(option)
			}
		}
		if found != 2 {
			t.Fatalf("found %d providers", found)
		}
		target, err := runtime.Resolve(t.Context(), parent, SubagentTarget{Model: "model-600"})
		if err != nil || target.Model != "model-600" {
			t.Fatal(target, err)
		}
		for _, total := range []int{0, 1, 40, 41} {
			full := SubagentProviderOption{CanDelegate: true}
			for i := range total {
				full.Models = append(full.Models, SubagentModelOption{ID: fmt.Sprint(i)})
			}
			preview := subagentCapabilityModels(full, "0", "0")
			if len(preview.Models) != min(total, 40) || preview.ModelsTotal != total ||
				preview.ModelsTruncated != (total > 40) {
				t.Fatal(preview)
			}
		}
	})

	t.Parallel()
	h := newHarness(t)
	runtime := managerSubagentRuntime{h.manager}
	cfg := compozyconfig.DefaultWithHome(h.homePaths)
	cfg.Providers["absent"] = compozyconfig.ProviderConfig{
		Command:  "compozy-test-nonexistent-provider",
		AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
	}
	cfg.Providers["unauthenticated"] = compozyconfig.ProviderConfig{
		Command:  "go",
		AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
		CredentialSlots: []compozyconfig.ProviderCredentialSlot{
			{
				Name:      "api_key",
				TargetEnv: "TEST_API_KEY",
				SecretRef: "env:COMPOZY_SUBAGENT_TEST_MISSING_CREDENTIAL",
				Required:  true,
			},
		},
	}
	cfg.Providers["available"] = compozyconfig.ProviderConfig{
		Command:  "go",
		AuthMode: compozyconfig.ProviderAuthModeNone,
	}
	for _, tc := range []struct {
		name       string
		available  bool
		constraint string
	}{
		{"absent", false, "Provider is not installed."},
		{"unauthenticated", false, "Provider is not authenticated."},
		{"available", true, "Model catalog unavailable; the agent default model will be used."},
	} {
		t.Run("Should report "+tc.name, func(t *testing.T) {
			option, err := runtime.providerOption(t.Context(), &cfg, tc.name)
			if err != nil || option.CanDelegate != tc.available || len(option.Constraints) != 1 ||
				option.Constraints[0] != tc.constraint {
				t.Fatal(option, err)
			}
		})
	}
	_, err := runtime.providerOption(t.Context(), &cfg, "nope")
	typed, ok := errors.AsType[*SubagentError](err)
	if !ok || typed.Code != "provider_unavailable" {
		t.Fatal(err)
	}
}

// IT-031: explicitly stopped parents cannot receive a stale open wake on restart.
// Owner: service recovery, with the runtime boundary supplied by this suite's fixture.
func TestSubagentRecoveryStoppedParent(t *testing.T) {
	t.Run("Should dispose wakes after an explicit parent stop", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, runtime, &row)
		wake := *db.rows[row.ID].WakeMessageID
		snap := runtime.snapshots["parent"]
		snap.Info.State = StateStopped
		snap.Info.StopReason = store.StopUserCanceled
		snap.Active = false
		runtime.snapshots["parent"] = snap
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Delivery != "disposed" || db.wakes[wake].State != "canceled" {
			t.Fatal(db.rows[row.ID], db.wakes[wake])
		}
	})
}

// Invariant: concurrent denial replays preserve the same capability error and release serialization state.
// Owner: session delegation lifecycle; canonical service suite.
func TestSubagentConcurrentDenial(t *testing.T) {
	t.Run("Should return capability denial to every waiting replay", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			runtime.spawnBlock = make(chan struct{})
			runtime.spawnErr = ErrSubagentCapabilityDenied
			results := make(chan error, 2)
			go func() { _, err := s.Delegate(t.Context(), subagentTestRequest()); results <- err }()
			synctest.Wait()
			go func() { _, err := s.Delegate(t.Context(), subagentTestRequest()); results <- err }()
			synctest.Wait()
			close(runtime.spawnBlock)
			synctest.Wait()
			for range 2 {
				if err := <-results; !errors.Is(err, ErrSubagentCapabilityDenied) {
					t.Fatal(err)
				}
			}
			if len(db.rows) != 0 || len(s.parents) != 0 || len(s.flights) != 0 {
				t.Fatal("denied delegation retained state")
			}
		})
	})
}

type blockingSubagentSettledHook struct{ entered, release chan struct{} }

var _ SubagentSettledDispatcher = (*blockingSubagentSettledHook)(nil)

func (h *blockingSubagentSettledHook) DispatchSubagentSettled(ctx context.Context, _ *store.SessionSubagent) error {
	close(h.entered)
	select {
	case <-h.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Invariant: observe-only hooks cannot serialize parent delivery or status reads.
// Owner: session publication; canonical service suite.
func TestSubagentObserveHook(t *testing.T) {
	t.Run("Should allow status while the settled hook is blocked", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, _, runtime := newSubagentTestService(t)
			hook := &blockingSubagentSettledHook{entered: make(chan struct{}), release: make(chan struct{})}
			s.settled = hook
			row := requireSubagent(t, s, subagentTestRequest())
			settleTestChild(t, s, runtime, &row)
			<-hook.entered
			status, err := s.Status(t.Context(), subagentTestRequest().Caller, row.ID)
			if err != nil || status.Delivery != store.SubagentDeliveryAcknowledged {
				t.Fatal(status, err)
			}
			close(hook.release)
			synctest.Wait()
		})
	})
}

// Invariant: an in-flight steer owns an immutable batch, and channel-less acceptance completes at turn settlement.
// Owner: service delivery; canonical UT-057 and IT-025 service suite.
func TestSubagentPendingSteerBatch(t *testing.T) {
	for _, withCompletion := range []bool{true, false} {
		name := "Should isolate a later result until completion"
		if !withCompletion {
			name = "Should settle channel-less injection at turn completion without a duplicate"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, r := newSubagentTestService(t)
				snap := r.snapshots["parent"]
				snap.CanSteer = true
				r.snapshots["parent"] = snap
				completion := make(chan error, 1)
				r.steer = acp.SteerResult{Attempt: acp.SteerAttemptPendingInjection}
				if withCompletion {
					r.steer.Completion = completion
				}
				first := requireSubagent(t, s, subagentTestRequest())
				req := subagentTestRequest()
				req.IdempotencyKey = "second"
				second := requireSubagent(t, s, req)
				settleTestChild(t, s, r, &first)
				firstWake := *db.rows[first.ID].WakeMessageID
				settleTestChild(t, s, r, &second)
				if db.rows[second.ID].Delivery != store.SubagentDeliveryPending || len(r.queues) != 0 {
					t.Fatal(db.rows, r.queues)
				}
				if db.wakes[firstWake].State != store.SubagentWakeStateDispatched {
					t.Fatal(db.wakes)
				}
				snap.Active = false
				r.snapshots["parent"] = snap
				if withCompletion {
					completion <- nil
					close(completion)
					synctest.Wait()
				} else if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
					t.Fatal(err)
				}
				if db.rows[first.ID].Delivery != store.SubagentDeliveryDelivered {
					t.Fatal(db.rows[first.ID])
				}
				if db.rows[second.ID].WakeMessageID == nil || *db.rows[second.ID].WakeMessageID == firstWake ||
					len(r.queues) != 1 {
					t.Fatal(db.rows[second.ID], r.queues)
				}
			})
		})
	}
}

// Invariant: provider errors are bounded across batches; cancellation waits for the next settled turn.
// Owner: session wake state machine.
func TestSubagentWakeFailureLimit(t *testing.T) {
	t.Run("Should keep a wake retryable while the parent's input queue is full", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			r.queueFull = 1
			row := requireSubagent(t, s, subagentTestRequest())
			snap := r.snapshots["parent"]
			snap.Active, snap.TurnID = false, ""
			r.snapshots["parent"] = snap
			settleTestChild(t, s, r, &row)
			unlock := s.lock("parent")
			deferred, queued := db.rows[row.ID], len(r.queues)
			unlock()
			if deferred.Delivery != store.SubagentDeliveryPending || queued != 0 {
				t.Fatal(deferred, queued)
			}
			time.Sleep(subagentWakeRetryDelay * subagentWakeDeferRetrySteps)
			synctest.Wait()
			unlock = s.lock("parent")
			current, queued := db.rows[row.ID], len(r.queues)
			attempts := db.wakes[*current.WakeMessageID].Attempts
			unlock()
			if current.Delivery != store.SubagentDeliveryClaimed || queued != 1 || attempts != 0 {
				t.Fatal(current, queued, attempts)
			}
		})
	})
	t.Run("Should deliver a result again after the store refused its wake", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			r.queueErrs = []error{errors.New("disk I/O error"), errors.New("disk I/O error")}
			row := requireSubagent(t, s, subagentTestRequest())
			snap := r.snapshots["parent"]
			snap.Active, snap.TurnID = false, ""
			r.snapshots["parent"] = snap
			settleTestChild(t, s, r, &row)
			// The second consecutive failure doubles the delay.
			time.Sleep(s.recoveryRetryDelay + 2*s.recoveryRetryDelay)
			synctest.Wait()
			unlock := s.lock("parent")
			current, queued := db.rows[row.ID], len(r.queues)
			unlock()
			if current.Delivery != store.SubagentDeliveryClaimed || queued != 1 {
				t.Fatalf("delivery = %q with %d queued wakes, want the retried wake", current.Delivery, queued)
			}
		})
	})
	t.Run("Should deliver a claimed result again after its wake could not be read", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			snap := r.snapshots["parent"]
			snap.Active, snap.TurnID = false, ""
			r.snapshots["parent"] = snap
			db.readWakeErrs = []error{errors.New("disk I/O error")}
			settleTestChild(t, s, r, &row)
			time.Sleep(s.recoveryRetryDelay)
			synctest.Wait()
			unlock := s.lock("parent")
			queued := len(r.queues)
			unlock()
			if queued != 1 {
				t.Fatalf("queued wakes = %d, want the result of the claimed row", queued)
			}
		})
	})
	t.Run("Should name a joined result again after its queued wake refused the text", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			first := requireSubagent(t, s, subagentTestRequest())
			req := subagentTestRequest()
			req.IdempotencyKey = "two"
			second := requireSubagent(t, s, req)
			snap := r.snapshots["parent"]
			snap.Active, snap.TurnID = false, ""
			r.snapshots["parent"] = snap
			settleTestChild(t, s, r, &first)
			db.rewriteErrs = []error{errors.New("disk I/O error")}
			settleTestChild(t, s, r, &second)
			time.Sleep(s.recoveryRetryDelay)
			synctest.Wait()
			unlock := s.lock("parent")
			texts := slices.Collect(maps.Values(r.queues))
			unlock()
			if len(texts) != 1 || !strings.Contains(texts[0], first.ID) || !strings.Contains(texts[0], second.ID) {
				t.Fatalf("queued wakes = %q, want one that names both results", texts)
			}
		})
	})
	t.Run("Should space the retries of a failure that persists", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, _, r := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			snap := r.snapshots["parent"]
			snap.Active, snap.TurnID = false, ""
			r.snapshots["parent"] = snap
			const refusals = 1000
			r.queueErrs = slices.Repeat([]error{errors.New("disk I/O error")}, refusals)
			settleTestChild(t, s, r, &row)
			time.Sleep(10 * time.Minute)
			synctest.Wait()
			unlock := s.lock("parent")
			attempts := refusals - len(r.queueErrs)
			unlock()
			if attempts < 10 || attempts > 20 {
				t.Fatalf("deliveries in ten minutes = %d, want about one each minute", attempts)
			}
		})
	})
	t.Run("Should abandon after three failures without immediately retrying", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			var logs strings.Builder
			s.logger = slog.New(slog.NewTextHandler(&logs, nil))
			row := requireSubagent(t, s, subagentTestRequest())
			settleTestChild(t, s, r, &row)
			for attempt := 1; attempt <= 3; attempt++ {
				wake := *db.rows[row.ID].WakeMessageID
				if err := s.OnWakeDispatched(t.Context(), "parent", wake); err != nil {
					t.Fatal(err)
				}
				// Both lifecycle orderings must produce the same delayed successor.
				if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
					t.Fatal(err)
				}
				if err := s.OnWakeFailed(t.Context(), "parent", wake); err != nil {
					t.Fatal(err)
				}
				want := store.SubagentDeliveryPending
				if attempt == 3 {
					want = store.SubagentDeliveryDisposed
				}
				unlock := s.lock("parent")
				current, queueCount := db.rows[row.ID], len(r.queues)
				unlock()
				if current.Delivery != want || queueCount != attempt {
					t.Fatal(current, queueCount)
				}
				if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
					t.Fatal(err)
				}
				unlock = s.lock("parent")
				queueCount = len(r.queues)
				unlock()
				if queueCount != attempt {
					t.Fatal("turn settlement bypassed retry backoff", queueCount)
				}
				synctest.Wait()
				time.Sleep(subagentWakeRetryDelay*time.Duration(attempt) - time.Nanosecond)
				synctest.Wait()
				unlock = s.lock("parent")
				queueCount = len(r.queues)
				unlock()
				if queueCount != attempt {
					t.Fatal("retry ran before its attempt-scaled backoff", queueCount, attempt)
				}
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				if len(r.queues) != min(attempt+1, 3) {
					t.Fatal("retry did not run at its deadline", len(r.queues), attempt)
				}
			}
			if len(r.queues) != 3 || strings.Count(logs.String(), "subagent.wake_abandoned") != 1 {
				t.Fatal(r.queues, logs.String())
			}
		})
	})
}

// Invariant: interrupted native work stops contributing live children, and terminal-first calls produce results.
// Owner: session native lifecycle and recovery.
func TestSubagentNativeRecoveryEdges(t *testing.T) {
	for _, tc := range []struct {
		name, resumeTurn, runID string
		resultsOnly             bool
	}{
		{name: "Should let stop finish and preserve a newer turn during native recovery", resumeTurn: "next-turn"},
		{name: "Should preserve a same-turn resume with a new run ID", resumeTurn: "turn", runID: "0002"},
		{name: "Should preserve a same-turn resume without run IDs", resumeTurn: "turn"},
		{name: "Should preserve a resumed run while replaying the previous result", resumeTurn: "turn", resultsOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, r := newSubagentTestService(t)
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "native", ToolName: "Agent",
			}
			if err := s.OnNativeToolEvent(ctx, "parent", launch); err != nil {
				t.Fatal(err)
			}
			if tc.resultsOnly {
				launch.Status = store.SubagentStatusCompleted
				if err := s.OnNativeToolEvent(ctx, "parent", launch); err != nil {
					t.Fatal(err)
				}
			}
			id := subagentID("parent", "native")
			// A second recovery can finish between listing rows and reading the first event.
			rows := []store.SessionSubagent{db.rows[id]}
			snap := r.snapshots["parent"]
			snap.TurnID = tc.resumeTurn
			snap.Active = tc.resultsOnly || tc.resumeTurn != "turn"
			r.snapshots["parent"] = snap
			event := acp.AgentEvent{Type: acp.EventTypeNativeTask, TurnID: "turn", ToolCallID: "native"}.WithNativeTask(
				&acp.NativeTaskObservation{Kind: acp.NativeTaskKindState, TaskID: "native", ToolCallID: "native",
					Status: acp.NativeTaskStatusCompleted, Summary: new("previous run")})
			content, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			r.nativeTasks = []store.SessionEvent{{Sequence: 1, TurnID: "turn", Type: event.Type, Content: content}}
			// Model a recorder that cannot return until the parent lifecycle callback finishes.
			var callbackErr error
			r.beforeNativeRead = func() error {
				r.beforeNativeRead = nil
				callbackErr = runSubagentLifecycleDuringRead(t, func() error {
					if !tc.resultsOnly {
						if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
							return err
						}
					}
					resume := nativeTaskEvent("native", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
					resume.ParentTurnID, resume.At = tc.resumeTurn, s.now().Add(time.Second)
					resume.Task.RunID, resume.sequence = tc.runID, 2
					return s.OnNativeToolEvent(ctx, "parent", resume)
				})
				return callbackErr
			}
			// Recovery logs isolated read errors. Fail only after it has released the parent lock.
			err = s.recoverNativeRows(ctx)
			if err := errors.Join(err, callbackErr); err != nil {
				t.Fatal(err)
			}
			if r.nativeTurnReads != 1 {
				t.Fatalf("reads = %d, want one", r.nativeTurnReads)
			}
			if tc.resultsOnly {
				err = s.replayNativeResults(ctx, rows)
			} else {
				err = s.recoverNative(ctx, rows)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := db.rows[id]; r.nativeTurnReads != 2 || got.Status != store.SubagentStatusRunning ||
				got.ParentTurnID != tc.resumeTurn || got.Result != nil || got.SettledAt != nil {
				t.Fatalf("stale recovery changed the live run: %+v, reads = %d", got, r.nativeTurnReads)
			}
			done := nativeTaskEvent(
				"native",
				acp.NativeTaskKindState,
				acp.NativeTaskStatusCompleted,
				new("latest answer"),
			)
			done.ParentTurnID, done.Task.RunID, done.At = tc.resumeTurn, tc.runID, s.now().Add(2*time.Second)
			done.sequence = 3
			if err := s.OnNativeToolEvent(ctx, "parent", done); err != nil {
				t.Fatal(err)
			}
			if got := db.rows[id]; got.Status != store.SubagentStatusCompleted || got.Result == nil ||
				*got.Result != "latest answer" {
				t.Fatalf("resumed run did not own its result: %+v", got)
			}
		})
	}
	t.Run("Should report cancellation of the native listing", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newSubagentTestService(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := s.recoverNativeRows(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("recovery = %v, want cancellation", err)
		}
	})
	// Invariant: one row's projection failure does not stop independent rows or hide its error.
	t.Run("Should apply independent native rows after a replay failure", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		var rows []store.SessionSubagent
		for index, call := range []string{"broken", "healthy"} {
			launch := NativeSubagentEvent{WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call,
				ToolName: "Agent", Status: "in_progress", Background: true}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, db.rows[subagentID("parent", call)])
			event := acp.AgentEvent{Type: acp.EventTypeNativeTask, TurnID: "turn", ToolCallID: call}.WithNativeTask(
				&acp.NativeTaskObservation{Kind: acp.NativeTaskKindState, TaskID: call, ToolCallID: call,
					Status: acp.NativeTaskStatusCompleted, Summary: new("saved answer")})
			content, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			runtime.nativeTasks = append(runtime.nativeTasks, store.SessionEvent{
				Sequence: int64(index + 1), TurnID: "turn", Type: acp.EventTypeNativeTask,
				Content: content, Timestamp: s.now().Add(time.Second),
			})
		}
		failure := errors.New("row read unavailable")
		s.store = &countingNativeSubagentStore{SubagentStore: db, failID: rows[0].ID, lookupErr: failure}
		if err := s.replayNativeResults(t.Context(), rows); !errors.Is(err, failure) ||
			!strings.Contains(err.Error(), rows[0].ID) {
			t.Fatalf("replay error = %v, want the failed row and original cause", err)
		}
		if row := db.rows[rows[1].ID]; row.Status != store.SubagentStatusCompleted ||
			row.Result == nil || *row.Result != "saved answer" {
			t.Fatalf("independent row = %+v, want committed terminal result", row)
		}
	})

	newInactiveTurn := func(t *testing.T, calls ...string) (
		*subagentService, *memorySubagents, *subagentTestRuntime, []store.SessionSubagent,
	) {
		t.Helper()
		s, db, runtime := newSubagentTestService(t)
		var rows []store.SessionSubagent
		for _, call := range calls {
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, ToolName: "Agent",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, db.rows[subagentID("parent", call)])
		}
		snap := runtime.snapshots["parent"]
		snap.Active = false
		runtime.snapshots["parent"] = snap
		return s, db, runtime, rows
	}

	taskFrame := func(t *testing.T, seq int64, call, status string, summary *string, at time.Time) store.SessionEvent {
		t.Helper()
		return storedNativeTaskFrame(t, seq, at, "turn", acp.NativeTaskObservation{
			Kind: acp.NativeTaskKindState, ToolCallID: call, Status: status, Summary: summary,
		})
	}

	t.Run("Should neither complete nor interrupt a run rebound during the transcript read", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, runtime, rows := newInactiveTurn(t, "answered", "unfinished")
		bind := func(run string, seq int64) error {
			for _, row := range rows {
				ev := nativeTaskEvent(row.ProviderToolCallID, acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
				ev.sequence, ev.At, ev.Task.RunID = seq, s.now(), run
				if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
					return err
				}
			}
			return nil
		}
		if err := bind("0002", 1); err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			rows[i] = db.rows[rows[i].ID]
		}
		runtime.nativeTasks = []store.SessionEvent{
			storedNativeTaskFrame(t, 2, s.now(), "turn", acp.NativeTaskObservation{
				Kind: acp.NativeTaskKindState, ToolCallID: "answered", Status: acp.NativeTaskStatusCompleted,
				RunID: "0002", Summary: new("previous run"), Usage: &acp.NativeTaskUsage{TotalTokens: 70},
			}),
		}
		runtime.beforeNativeRead = func() error {
			return runSubagentLifecycleDuringRead(t, func() error { return bind("0003", 3) })
		}
		if err := s.recoverNative(ctx, rows); err != nil {
			t.Fatal(err)
		}
		for _, listed := range rows {
			got := db.rows[listed.ID]
			if listed.NativeRunID() != "0002" || got.NativeRunID() != "0003" ||
				got.Status != store.SubagentStatusRunning || got.NativeResumeSeq != 0 ||
				got.Result != nil || got.SettledAt != nil || got.Usage != nil {
				t.Fatalf("stale projection on %s: run = %q, row = %+v", listed.ID, got.NativeRunID(), got)
			}
		}
		if runtime.nativeTurnReads != 1 || db.finalizeCalls != 0 {
			t.Fatalf("reads = %d, finalizations = %d", runtime.nativeTurnReads, db.finalizeCalls)
		}
	})

	t.Run("Should publish the parent catalog only when replay resumes a native task", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, runtime, rows := newInactiveTurn(t, "native")
		if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		id := rows[0].ID
		at := *db.rows[id].SettledAt
		before := len(runtime.publishes)
		for i, timestamp := range []time.Time{at, at.Add(time.Second), at.Add(time.Second)} {
			runtime.nativeTasks = []store.SessionEvent{
				taskFrame(t, 11, "native", acp.NativeTaskStatusRunning, nil, timestamp),
			}
			if err := s.replayNativeResults(ctx, []store.SessionSubagent{db.rows[id]}); err != nil {
				t.Fatal(err)
			}
			if i == 0 && len(runtime.publishes) != before {
				t.Fatal("rejected resume published a parent update")
			}
		}
		if got := runtime.publishes[before:]; len(got) != 1 || got[0] != "parent" ||
			db.rows[id].NativeResumeSeq != 11 {
			t.Fatalf("catalog updates = %v, resume sequence = %d", got, db.rows[id].NativeResumeSeq)
		}
	})

	t.Run("Should retry a live resume already visible to the unfinalized listing", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, runtime, rows := newInactiveTurn(t, "resumed")
		id, at := rows[0].ID, s.now()
		if _, _, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: id, Status: store.SubagentStatusCompleted, SettledAt: at,
		}); err != nil {
			t.Fatal(err)
		}
		resume := nativeTaskEvent("resumed", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
		resume.At, resume.sequence = at.Add(time.Second), 1
		runtime.nativeTasks = []store.SessionEvent{
			taskFrame(t, 1, "resumed", acp.NativeTaskStatusRunning, nil, resume.At),
		}
		failure := errors.New("temporary interruption failure")
		db.finalizeErrIDs = map[string]error{id: failure}
		var callbackErr error
		runtime.beforeNativeRead = func() error {
			runtime.beforeNativeRead = nil
			callbackErr = runSubagentLifecycleDuringRead(t, func() error {
				if err := s.OnNativeToolEvent(ctx, "parent", resume); err != nil {
					return err
				}
				if err := s.OnParentTurnSettled(ctx, "parent", "turn"); !errors.Is(err, failure) {
					return fmt.Errorf("live settlement = %v, want transient interruption failure", err)
				}
				return nil
			})
			if callbackErr == nil {
				db.finalizeErrIDs = nil
			}
			return callbackErr
		}
		err := s.recoverNativeRows(ctx)
		if err := errors.Join(err, callbackErr); err != nil {
			t.Fatal(err)
		}
		if runtime.nativeTurnReads != 2 || db.rows[id].Status != store.SubagentStatusInterrupted {
			t.Fatalf("reads = %d, recovered row = %+v", runtime.nativeTurnReads, db.rows[id])
		}
	})

	// The list must contain the resumed owner before this pass can recover it.
	for _, tc := range []struct {
		name                                    string
		before, wasRunning, sameTime, completed bool
	}{
		{name: "Should retry the failed interruption of an already listed resume", before: true},
		{name: "Should project only evidence following the listed resume", before: true, completed: true},
		{name: "Should recover a replacement visible to the query", before: true, wasRunning: true},
		{name: "Should leave a same-turn replacement after the snapshot untouched", wasRunning: true},
		{name: "Should fence a later resume with identical progress time and no run ID", wasRunning: true, sameTime: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, runtime, rows := newInactiveTurn(t, "native")
			id, at := rows[0].ID, s.now()
			resume := nativeTaskEvent("native", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
			resume.At, resume.sequence = at.Add(time.Second), 2
			if !tc.wasRunning {
				if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.sameTime {
				if err := db.UpdateProgress(ctx, id, "previous run", resume.At); err != nil {
					t.Fatal(err)
				}
			}
			old := acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "native"}.
				WithProviderToolMetadata("", "Agent", "completed")
			old.Raw = []byte(`{"status":"completed","rawOutput":"obsolete answer"}`)
			content, err := transcript.MarshalAgentEvent(old)
			if err != nil {
				t.Fatal(err)
			}
			committed := []store.SessionEvent{
				{Sequence: 1, TurnID: "turn", Type: old.Type, Content: content, Timestamp: at},
				taskFrame(t, 2, "native", acp.NativeTaskStatusRunning, nil, resume.At),
			}
			if tc.completed {
				// The launching tool can repeat its receipt after the resume.
				receipt := committed[0]
				receipt.Sequence, receipt.Timestamp = 3, resume.At.Add(time.Millisecond)
				committed = append(
					committed,
					receipt,
					taskFrame(
						t,
						4,
						"native",
						acp.NativeTaskStatusCompleted,
						new("current answer"),
						at.Add(2*time.Second),
					),
				)
			}
			failure := errors.New("live interruption unavailable")
			s.store = &nativeListingStore{SubagentStore: db, before: tc.before, transition: func() error {
				return runSubagentLifecycleDuringRead(t, func() error {
					if tc.sameTime {
						if err := db.UpdateProgress(
							ctx,
							id,
							"updated after snapshot",
							at.Add(3*time.Second),
						); err != nil {
							return err
						}
					}
					if tc.wasRunning {
						if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
							return err
						}
					}
					// Commit during this listing. The earlier results scan must
					// still see the interruption without the resume.
					if got := db.rows[id]; got.Status != store.SubagentStatusInterrupted || got.NativeResumeSeq != 0 {
						return fmt.Errorf(
							"unexpected owner before live resume: %s at %d",
							got.Status,
							got.NativeResumeSeq,
						)
					}
					runtime.nativeTasks = committed
					if err := s.OnNativeToolEvent(ctx, "parent", resume); err != nil {
						return err
					}
					if tc.before && tc.wasRunning {
						if err := db.UpdateProgress(
							ctx,
							id,
							"updated before snapshot",
							at.Add(4*time.Second),
						); err != nil {
							return err
						}
						if _, _, err := db.UpdateSubagentUsage(
							ctx,
							id,
							"",
							store.SubagentUsage{TotalTokens: 33},
							at.Add(5*time.Second),
						); err != nil {
							return err
						}
					}
					db.finalizeErrIDs = map[string]error{id: failure}
					err := s.OnParentTurnSettled(ctx, "parent", "turn")
					db.finalizeErrIDs = nil
					if !errors.Is(err, failure) {
						return fmt.Errorf("live interruption = %v, want transient failure", err)
					}
					return nil
				})
			}}
			if err := s.recoverNativeRows(ctx); err != nil {
				t.Fatal(err)
			}
			got := db.rows[id]
			if got.NativeResumeSeq != resume.sequence {
				t.Fatalf("resume boundary = %d, want %d", got.NativeResumeSeq, resume.sequence)
			}
			// One old terminal transition plus at most one settlement for the listed run.
			wantFinalizations := 1
			if tc.before {
				wantFinalizations++
			}
			if db.finalizeCalls != wantFinalizations {
				t.Fatalf(
					"finalizations = %d, want %d without replaying the old answer",
					db.finalizeCalls,
					wantFinalizations,
				)
			}
			switch {
			case !tc.before:
				if got.Status != store.SubagentStatusRunning || got.Result != nil || got.SettledAt != nil {
					t.Fatalf("newer owner was changed: %+v", got)
				}
			case tc.completed:
				if got.Status != store.SubagentStatusCompleted || got.Result == nil || *got.Result != "current answer" {
					t.Fatalf("expected the resumed result only: %+v", got)
				}
			case got.Status != store.SubagentStatusInterrupted || got.Result != nil:
				t.Fatalf("expected the listed owner to be interrupted without an old answer: %+v", got)
			}
		})
	}

	// An interruption can only be superseded by newer active evidence. In
	// particular, an abandoned task's usage cannot leak through a summary.
	t.Run("Should leave interrupted rows untouched without an accepted resume", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, db, runtime, rows := newInactiveTurn(t, "absent", "terminal", "stale", "older-run", "repeated")
			at := s.now()
			if _, _, err := db.UpdateSubagentUsage(
				ctx,
				rows[3].ID,
				"0002",
				store.SubagentUsage{TotalTokens: 7},
				at,
			); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			resume := nativeTaskEvent("repeated", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
			resume.sequence, resume.At = 1, at.Add(time.Second)
			if err := s.OnNativeToolEvent(ctx, "parent", resume); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			hook := &subagentTestHook{}
			s.settled = hook
			later := at.Add(time.Second)
			for i, frame := range []struct {
				call, status, run string
				when              time.Time
			}{
				{"repeated", acp.NativeTaskStatusRunning, "", later},
				{"terminal", acp.NativeTaskStatusCompleted, "", later},
				{"stale", acp.NativeTaskStatusRunning, "", at},
				{"stale", acp.NativeTaskStatusCompleted, "", later},
				{"older-run", acp.NativeTaskStatusRunning, "0001", later},
				{"older-run", acp.NativeTaskStatusCompleted, "0003", later},
			} {
				task := acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, ToolCallID: frame.call, Status: frame.status,
					RunID: frame.run, Usage: &acp.NativeTaskUsage{TotalTokens: 900},
				}
				runtime.nativeTasks = append(
					runtime.nativeTasks,
					storedNativeTaskFrame(t, int64(i+1), frame.when, "turn", task),
				)
			}
			finalized, writes := db.finalizeCalls, db.writes
			if err := s.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if runtime.nativeTurnReads != 1 || db.finalizeCalls != finalized || db.writes != writes || hook.calls != 0 {
				t.Fatalf("reads = %d, finalizations = %d, writes = %d, hooks = %d", runtime.nativeTurnReads,
					db.finalizeCalls-finalized, db.writes-writes, hook.calls)
			}
			for _, row := range rows {
				got := db.rows[row.ID]
				if got.Status != store.SubagentStatusInterrupted || got.Result != nil || got.SettledAt == nil ||
					!got.SettledAt.Equal(at) {
					t.Fatalf("changed interruption: %+v", got)
				}
				if row.ProviderToolCallID == "older-run" {
					if got.Usage == nil || got.Usage.TotalTokens != 7 {
						t.Fatalf("stale run changed existing usage: %+v", got.Usage)
					}
				} else if got.Usage != nil {
					t.Fatalf("unexpected usage for %s: %+v", row.ProviderToolCallID, got.Usage)
				}
			}
		})
	})

	t.Run("Should isolate final usage from rejected and superseding replay frames", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, db, runtime, rows := newInactiveTurn(t, "stopped", "resumed", "unknown")
			at := s.now()
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			for _, row := range rows[:2] {
				if _, changed, err := db.ResumeNativeSubagent(
					ctx,
					row.ID,
					"turn",
					"0002",
					3,
					at.Add(time.Second),
				); err != nil ||
					!changed {
					t.Fatalf("resume %s = %t, error = %v", row.ID, changed, err)
				}
			}
			stop := at.Add(2 * time.Second)
			s.now = func() time.Time { return stop }
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			hook := &subagentTestHook{}
			s.settled = hook
			later := stop.Add(time.Second)
			for i, f := range []struct {
				call, turn, run, status string
				when                    time.Time
				tokens                  int64
			}{
				{"stopped", "turn", "0002", acp.NativeTaskStatusKilled, later, 900},
				{"stopped", "turn", "0002", acp.NativeTaskStatusRunning, stop, 900},
				{"stopped", "turn", "0002", acp.NativeTaskStatusStopped, stop, 52},
				{"stopped", "other", "0002", acp.NativeTaskStatusCompleted, at, 900},
				{"stopped", "turn", "0003", acp.NativeTaskStatusStopped, at, 900},
				{"stopped", "other", "0002", acp.NativeTaskStatusStopped, later, 900},
				{"stopped", "turn", "0001", acp.NativeTaskStatusRunning, later, 900},
				{"stopped", "turn", "0003", acp.NativeTaskStatusKilled, later, 900},
				{"stopped", "turn", "", acp.NativeTaskStatusStopped, later, 900},
				{"stopped", "turn", "0002", acp.NativeTaskStatusCompleted, later, 63},
				{"stopped", "turn", "0002", acp.NativeTaskStatusStopped, later, 42},
				{"unknown", "turn", "0002", acp.NativeTaskStatusKilled, later, 900},
				{"resumed", "turn", "0002", acp.NativeTaskStatusKilled, later, 900},
				{"resumed", "turn", "0001", acp.NativeTaskStatusRunning, later, 900},
				{"resumed", "turn", "0009", acp.NativeTaskStatusCompleted, later, 900},
				{"resumed", "turn", "0003", acp.NativeTaskStatusRunning, later, 11},
				{"resumed", "turn", "0009", acp.NativeTaskStatusStopped, later, 900},
			} {
				task := acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, ToolCallID: f.call, RunID: f.run, Status: f.status,
					Usage: &acp.NativeTaskUsage{TotalTokens: f.tokens}, Summary: new("unrelated result"),
				}
				frame := storedNativeTaskFrame(t, int64(i+3), f.when, f.turn, task)
				runtime.nativeTasks = append(runtime.nativeTasks, frame)
			}
			finalized, published, settlements := db.finalizeCalls, len(runtime.publishes), runtime.settles
			if err := s.recoverNativeResults(ctx); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if got := db.rows[rows[0].ID]; got.Status != store.SubagentStatusInterrupted || got.NativeResumeSeq != 3 ||
				got.Usage == nil || got.Usage.TotalTokens != 63 || got.Result != nil || got.SettledAt == nil ||
				!got.SettledAt.Equal(stop) {
				t.Fatalf("interrupted task = %+v, usage = %+v", got, got.Usage)
			}
			if got := db.rows[rows[1].ID]; got.Status != store.SubagentStatusRunning || got.NativeRunID() != "0003" ||
				got.Usage == nil || got.Usage.TotalTokens != 11 || got.Result != nil {
				t.Fatalf("valid resume = %+v, usage = %+v", got, got.Usage)
			}
			if got := db.rows[rows[2].ID]; got.Usage != nil || got.NativeRunID() != "" {
				t.Fatalf("unproven summary claimed an unknown run: %+v", got)
			}
			if runtime.nativeTurnReads != 1 || db.finalizeCalls != finalized || runtime.settles != settlements ||
				len(runtime.publishes) != published+1 || hook.calls != 0 || len(runtime.queues) != 0 {
				t.Fatalf("reads = %d, finalizations = %d, settlements = %d, publishes = %d, hooks = %d, queues = %v",
					runtime.nativeTurnReads, db.finalizeCalls-finalized, runtime.settles-settlements,
					len(runtime.publishes)-published, hook.calls, runtime.queues)
			}
			// The following unfinalized pass may see only the foreign summary.
			runtime.nativeTasks = runtime.nativeTasks[len(runtime.nativeTasks)-1:]
			if err := s.recoverNative(ctx, []store.SessionSubagent{db.rows[rows[1].ID]}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if got := db.rows[rows[1].ID]; got.Status != store.SubagentStatusInterrupted || got.Result != nil ||
				got.NativeRunID() != "0003" || got.Usage == nil || got.Usage.TotalTokens != 11 {
				t.Fatalf("foreign summary changed the resumed run: %+v, usage = %+v", got, got.Usage)
			}
		})
	})

	// Compaction must distinguish the first ID of a resumed run from an
	// immediately named resume. Compare each recorded history with live ingest.
	priorUsage := &store.SubagentUsage{TotalTokens: 100, ToolUses: 9}
	anonymous := acp.NativeTaskObservation{Kind: acp.NativeTaskKindProgress, Usage: &acp.NativeTaskUsage{ToolUses: 4}}
	named := acp.NativeTaskObservation{
		Kind:   acp.NativeTaskKindState,
		RunID:  "0002",
		Status: acp.NativeTaskStatusRunning,
	}
	for _, tc := range []struct {
		name                       string
		frames                     []acp.NativeTaskObservation
		stale, foreign, unreported bool
		want                       *store.SubagentUsage
	}{
		{
			name:   "Should preserve unbound peaks when anonymous progress precedes the first ID",
			frames: []acp.NativeTaskObservation{anonymous, named}, want: priorUsage,
		},
		{
			name: "Should merge each peak through repeated activity after first binding",
			frames: []acp.NativeTaskObservation{
				anonymous, named, {Kind: acp.NativeTaskKindProgress, RunID: "0002", Usage: &acp.NativeTaskUsage{ToolUses: 12}},
			},
			want: &store.SubagentUsage{TotalTokens: 100, ToolUses: 12},
		},
		{
			name:   "Should preserve unbound peaks when neither activity reports counters",
			frames: []acp.NativeTaskObservation{{Kind: acp.NativeTaskKindProgress}, named}, want: priorUsage,
		},
		{
			name:   "Should keep usage unknown when neither activity reports counters",
			frames: []acp.NativeTaskObservation{{Kind: acp.NativeTaskKindProgress}, named}, unreported: true,
		},
		{name: "Should clear unbound peaks for an immediately named resume", frames: []acp.NativeTaskObservation{named}},
		{
			name: "Should discard superseded peaks on active replacement",
			frames: []acp.NativeTaskObservation{
				anonymous, named, {Kind: acp.NativeTaskKindProgress, RunID: "0003", Usage: &acp.NativeTaskUsage{TotalTokens: 7}},
			},
			want: &store.SubagentUsage{TotalTokens: 7},
		},
		{
			name: "Should discard anonymous peaks separated by settlement",
			frames: []acp.NativeTaskObservation{
				anonymous, {Kind: acp.NativeTaskKindState, Status: acp.NativeTaskStatusStopped}, named,
			},
		},
		{
			name:   "Should ignore activity at the interruption time before a named resume",
			frames: []acp.NativeTaskObservation{anonymous, named}, stale: true,
		},
		{
			name:   "Should not bind activity from another turn to a named resume",
			frames: []acp.NativeTaskObservation{anonymous, named}, foreign: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, runtime, rows := newInactiveTurn(t, "live", "replayed")
			if !tc.unreported {
				for _, row := range rows {
					if _, _, err := db.UpdateSubagentUsage(ctx, row.ID, "", *priorUsage, s.now()); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			for i, task := range tc.frames {
				seq := int64(i + 1)
				turn, at := "turn", s.now().Add(time.Duration(seq)*time.Second)
				if i == 0 && tc.stale {
					at = s.now()
				}
				if i == 0 && tc.foreign {
					turn = "other"
				}
				task.ToolCallID = "replayed"
				frame := storedNativeTaskFrame(t, seq, at, turn, task)
				runtime.nativeTasks = append(runtime.nativeTasks, frame)
				ev, ok, err := NativeSubagentEventFromStored("ws", frame)
				if err != nil || !ok {
					t.Fatalf("decode activity = %t, error = %v", ok, err)
				}
				ev.ProviderToolCallID = "live"
				if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.recoverNativeResults(ctx); err != nil {
				t.Fatal(err)
			}
			wantRun := tc.frames[len(tc.frames)-1].RunID
			for _, row := range rows {
				got := db.rows[row.ID]
				if got.Status != store.SubagentStatusRunning || got.NativeRunID() != wantRun ||
					got.ParentTurnID != "turn" ||
					(got.Usage == nil) != (tc.want == nil) ||
					(got.Usage != nil && *got.Usage != *tc.want) {
					t.Fatalf("%s = %s, run = %q, turn = %q, usage = %+v, want %+v",
						row.ProviderToolCallID, got.Status, got.NativeRunID(), got.ParentTurnID, got.Usage, tc.want)
				}
			}
		})
	}

	t.Run("Should keep the resumed ID and first answer across repeated notifications", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, runtime, rows := newInactiveTurn(t, "native")
		if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		at := s.now().Add(time.Second)
		for i, task := range []acp.NativeTaskObservation{
			{Kind: acp.NativeTaskKindProgress, Usage: &acp.NativeTaskUsage{ToolUses: 4}},
			{Kind: acp.NativeTaskKindState, RunID: "0002", Status: acp.NativeTaskStatusRunning},
			{Kind: acp.NativeTaskKindProgress},
			{Kind: acp.NativeTaskKindState, RunID: "0002", Status: acp.NativeTaskStatusCompleted},
			{Kind: acp.NativeTaskKindState, RunID: "0002", Status: acp.NativeTaskStatusCompleted, Summary: new("answer")},
			{Kind: acp.NativeTaskKindState, RunID: "0002", Status: acp.NativeTaskStatusCompleted, Summary: new("duplicate"),
				Usage: &acp.NativeTaskUsage{TotalTokens: 55}},
		} {
			task.ToolCallID = "native"
			frame := storedNativeTaskFrame(t, int64(i+1), at.Add(time.Duration(i)*time.Second), "turn", task)
			runtime.nativeTasks = append(runtime.nativeTasks, frame)
		}
		if err := s.recoverNativeResults(ctx); err != nil {
			t.Fatal(err)
		}
		got := db.rows[rows[0].ID]
		if got.NativeRunID() != "0002" || got.NativeResumeSeq != 3 || got.Result == nil || *got.Result != "answer" ||
			got.Usage == nil || *got.Usage != (store.SubagentUsage{TotalTokens: 55, ToolUses: 4}) || db.finalizeCalls != 2 ||
			got.SettledAt == nil || !got.SettledAt.Equal(at.Add(3*time.Second)) {
			t.Fatalf("recovery = %+v, usage = %+v, finalizations = %d", got, got.Usage, db.finalizeCalls)
		}
	})

	// A provider can omit the ID on a resumed lifecycle while accounting
	// still belongs to its previous named run. Exercise both recovery scans.
	for _, tc := range []struct {
		name             string
		projectedThrough int64
		replacement      bool
		withUsage        bool
		finalUsage       bool
	}{
		{name: "Should replay an anonymous resume and answer after an identified interruption"},
		{name: "Should inherit stopped counters before an anonymous resume", finalUsage: true},
		{name: "Should reset stopped counters when a replacement binds", finalUsage: true, replacement: true},
		{name: "Should finish a projected anonymous resume without changing the prior usage", projectedThrough: 4},
		{name: "Should reject late prior activity when enriching a settled anonymous resume", projectedThrough: 14},
		{name: "Should recover a new named run after late prior activity", replacement: true},
		{
			name:             "Should recover the projected replacement without its earlier counters",
			projectedThrough: 13, replacement: true,
		},
		{
			name:             "Should keep the projected replacement's reported peak",
			projectedThrough: 13, replacement: true, withUsage: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, runtime, rows := newInactiveTurn(t, "native")
			id, at := rows[0].ID, s.now()
			prior := store.SubagentUsage{TotalTokens: 21, ToolUses: 2}
			if _, _, err := db.UpdateSubagentUsage(ctx, id, "0002", prior, at); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}

			start := at.Add(2 * time.Second)
			end := start.Add(time.Second)
			frame := func(seq int64, when time.Time, turn, run, status string, summary *string, tokens int64) {
				t.Helper()
				task := acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, ToolCallID: "native", Status: status, RunID: run, Summary: summary,
				}
				if tokens > 0 {
					task.Usage = &acp.NativeTaskUsage{TotalTokens: tokens, ToolUses: 9}
				}
				stored := storedNativeTaskFrame(t, seq, when, turn, task)
				runtime.nativeTasks = append(runtime.nativeTasks, stored)
				if seq < 4 || seq > tc.projectedThrough {
					return
				}
				ev, ok, err := NativeSubagentEventFromStored("ws", stored)
				if err != nil || !ok {
					t.Fatalf("decode frame %d = %t, error = %v", seq, ok, err)
				}
				if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			running, completed := acp.NativeTaskStatusRunning, acp.NativeTaskStatusCompleted
			earlier := start.Add(-time.Second)
			if tc.finalUsage {
				frame(2, earlier, "turn", "0002", acp.NativeTaskStatusStopped, nil, 42)
			}
			frame(3, end, "turn", "", completed, new("earlier sequence"), 900)
			frame(4, start, "turn", "", running, nil, 800)
			frame(5, earlier, "turn", "", completed, new("earlier time"), 900)
			frame(6, end, "other", "", completed, new("foreign turn"), 900)
			frame(7, earlier, "turn", "0003", running, nil, 900)
			frame(8, end, "other", "0003", running, nil, 900)
			frame(9, end, "turn", "0001", completed, new("older run"), 900)
			frame(10, end, "turn", "0002", running, nil, 900)
			frame(11, end, "turn", "0002", completed, new("prior run"), 900)
			frame(12, end, "turn", "0003", completed, new("unproven replacement"), 900)
			wantRun, wantSeq, wantUsage := "0002", int64(4), prior
			if tc.finalUsage {
				wantUsage = store.SubagentUsage{TotalTokens: 42, ToolUses: 9}
			}
			answerRun := ""
			if tc.replacement {
				peak := int64(0)
				if tc.withUsage {
					peak = 42
				}
				frame(13, end, "turn", "0003", running, nil, peak)
				frame(14, end, "turn", "0002", completed, new("late prior run"), 900)
				answerRun, wantRun, wantSeq = "0003", "0003", 13
				wantUsage = store.SubagentUsage{TotalTokens: max(peak, 35), ToolUses: 9}
			} else if tc.projectedThrough == 14 {
				frame(14, end, "turn", "", completed, nil, 35)
			}
			frame(15, end, "turn", answerRun, completed, new("current answer"), 35)
			frame(16, end, "turn", "0002", completed, new("duplicate prior run"), 900)
			for pass := 1; pass <= 2; pass++ {
				if err := s.recoverNativeRows(ctx); err != nil {
					t.Fatal(err)
				}
				got := db.rows[id]
				if got.Status != store.SubagentStatusCompleted ||
					got.Result == nil ||
					*got.Result != "current answer" ||
					got.NativeResumeSeq != wantSeq ||
					got.SettledAt == nil ||
					!got.SettledAt.Equal(end) ||
					got.NativeRunID() != wantRun ||
					got.Usage == nil ||
					*got.Usage != wantUsage ||
					db.finalizeCalls != 2 ||
					runtime.nativeTurnReads != pass {
					t.Fatalf("pass %d: row = %+v, usage = %+v, finalizations = %d, reads = %d",
						pass, got, got.Usage, db.finalizeCalls, runtime.nativeTurnReads)
				}
			}
		})
	}

	t.Run("Should require the bound run when the resume activity was trimmed", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, db, runtime, rows := newInactiveTurn(t, "native")
		if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
			t.Fatal(err)
		}
		id, start := rows[0].ID, s.now().Add(time.Second)
		if _, changed, err := db.ResumeNativeSubagent(ctx, id, "turn", "0003", 4, start); err != nil || !changed {
			t.Fatalf("resume = %t, error = %v", changed, err)
		}
		end := start.Add(time.Second)
		runtime.nativeTasks = []store.SessionEvent{
			taskFrame(t, 5, "native", acp.NativeTaskStatusCompleted, new("anonymous"), end),
			storedNativeTaskFrame(t, 6, end, "turn", acp.NativeTaskObservation{
				Kind: acp.NativeTaskKindState, ToolCallID: "native", RunID: "0003",
				Status: acp.NativeTaskStatusCompleted, Summary: new("identified"),
			}),
		}
		if err := s.recoverNativeRows(ctx); err != nil {
			t.Fatal(err)
		}
		if got := db.rows[id]; got.Status != store.SubagentStatusCompleted || got.Result == nil ||
			*got.Result != "identified" || got.NativeRunID() != "0003" || got.Usage != nil {
			t.Fatalf("trimmed resume recovered the wrong result: %+v", got)
		}
	})

	// A restart can happen on either side of projecting a committed resume.
	for _, tc := range []struct {
		name     string
		ingested bool
	}{
		{name: "Should recover a committed resume after a crash before live ingest"},
		{name: "Should recover the current summary after restart without the resume frame", ingested: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, _, rows := newInactiveTurn(t, "native")
			at := s.now()
			if err := s.OnParentTurnInterrupted(ctx, "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			resume := taskFrame(t, 11, "native", acp.NativeTaskStatusRunning, nil, at.Add(time.Second))
			if tc.ingested {
				ev, ok, err := NativeSubagentEventFromStored("ws", resume)
				if err != nil || !ok {
					t.Fatalf("decode committed resume = %v, %v", ok, err)
				}
				if err := s.OnNativeToolEvent(ctx, "parent", ev); err != nil {
					t.Fatal(err)
				}
				if got := db.rows[rows[0].ID]; got.NativeResumeSeq != resume.Sequence ||
					got.Status != store.SubagentStatusRunning {
					t.Fatalf("resume did not retain its committed event: %+v", got)
				}
			}
			restarted, _, runtime := newSubagentTestService(t)
			restarted.store = db
			snap := runtime.snapshots["parent"]
			snap.Active = false
			runtime.snapshots["parent"] = snap
			receipt := acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "native"}.
				WithProviderToolMetadata("", "Agent", "completed")
			receipt.Raw = []byte(`{"status":"completed","rawOutput":"launch receipt"}`)
			content, err := transcript.MarshalAgentEvent(receipt)
			if err != nil {
				t.Fatal(err)
			}
			// The old answer shares the resume timestamp. Only sequence determines ownership.
			runtime.nativeTasks = []store.SessionEvent{
				taskFrame(t, 10, "native", acp.NativeTaskStatusCompleted, new("old answer"), resume.Timestamp),
				{
					Sequence:  12,
					TurnID:    "turn",
					Type:      receipt.Type,
					Timestamp: at.Add(2 * time.Second),
					Content:   content,
				},
				taskFrame(t, 13, "native", acp.NativeTaskStatusCompleted, new("current answer"), at.Add(3*time.Second)),
			}
			if !tc.ingested {
				runtime.nativeTasks = slices.Insert(runtime.nativeTasks, 1, resume)
			}
			if err := restarted.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			got := db.rows[rows[0].ID]
			if runtime.nativeTurnReads != 1 {
				t.Fatalf("transcript reads = %d, want one", runtime.nativeTurnReads)
			}
			if got.Status != store.SubagentStatusCompleted || got.Result == nil || *got.Result != "current answer" ||
				got.NativeResumeSeq != resume.Sequence || db.finalizeCalls != 2 {
				t.Fatalf("restarted row = %+v, finalizations = %d", got, db.finalizeCalls)
			}
		})
	}

	t.Run("Should use one ownership read per row and carry each committed task outcome forward", func(t *testing.T) {
		t.Parallel()
		s, db, runtime, rows := newInactiveTurn(t, "unfinished", "finished")
		at := s.now()
		runtime.nativeTasks = []store.SessionEvent{
			taskFrame(t, 1, "unfinished", acp.NativeTaskStatusRunning, nil, at),
			taskFrame(t, 2, "finished", acp.NativeTaskStatusRunning, nil, at),
			taskFrame(t, 3, "finished", acp.NativeTaskStatusCompleted, nil, at.Add(time.Second)),
			taskFrame(t, 4, "finished", acp.NativeTaskStatusCompleted, new("later summary"), at.Add(2*time.Second)),
		}
		counted := &countingNativeSubagentStore{SubagentStore: db}
		s.store = counted
		if err := s.recoverNative(t.Context(), rows); err != nil {
			t.Fatal(err)
		}
		unfinished, finished := db.rows[rows[0].ID], db.rows[rows[1].ID]
		if unfinished.Status != store.SubagentStatusInterrupted || finished.Status != store.SubagentStatusCompleted ||
			finished.Result == nil || *finished.Result != "later summary" {
			t.Fatalf("unfinished = %+v, finished = %+v", unfinished, finished)
		}
		if counted.rowLookups != len(rows) || db.finalizeCalls != len(rows) {
			t.Fatalf(
				"row reads = %d, finalizations = %d, want one of each per row",
				counted.rowLookups,
				db.finalizeCalls,
			)
		}
	})

	// Recovery needs a confirmed owner even when the transcript has no evidence.
	transient := errors.New("ownership temporarily unavailable")
	persistent := errors.New("ownership still unavailable")
	for _, tc := range []struct {
		name            string
		first, second   error
		changed, cancel bool
		reads           int
	}{
		{name: "Should retry an unavailable owner and interrupt only after success", first: transient, reads: 2},
		{name: "Should preserve a changed owner on retry", first: transient, changed: true, reads: 2},
		{name: "Should retain both ownership failures and stop after one retry", first: transient, second: persistent, reads: 2},
		{name: "Should skip a missing owner without retry", first: store.ErrSubagentNotFound, reads: 1},
		{name: "Should skip an owner removed before retry", first: transient, second: store.ErrSubagentNotFound, reads: 2},
		{name: "Should honor cancellation before retry", first: transient, cancel: true, reads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s, db, _, rows := newInactiveTurn(t, "native")
			id := rows[0].ID
			counted := &countingNativeSubagentStore{SubagentStore: db}
			counted.onLookup = func(attempt int) error {
				if attempt == 1 {
					if tc.cancel {
						cancel()
					}
					return tc.first
				}
				if tc.changed {
					row := db.rows[id]
					row.ParentTurnID = "later"
					db.rows[id] = row
				}
				return tc.second
			}
			s.store = counted
			err := s.recoverNative(ctx, rows)
			switch {
			case tc.cancel:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("recovery error = %v, want cancellation", err)
				}
			case errors.Is(tc.second, persistent):
				if !errors.Is(err, transient) || !errors.Is(err, persistent) || !strings.Contains(err.Error(), id) {
					t.Fatalf("missing row or ownership failures: %v", err)
				}
			case err != nil:
				t.Fatal(err)
			}
			want := store.SubagentStatusRunning
			if tc.reads == 2 && tc.second == nil && !tc.changed {
				want = store.SubagentStatusInterrupted
			}
			if got := db.rows[id]; counted.rowLookups != tc.reads || got.Status != want ||
				tc.changed && got.ParentTurnID != "later" {
				t.Fatalf("ownership reads = %d, want %d, row = %+v, want %s", counted.rowLookups, tc.reads, got, want)
			}
		})
	}

	// Invariant: an inactive turn releases every independently verified sibling.
	for _, tc := range []struct {
		name                    string
		failRead, failInterrupt bool
	}{
		{name: "Should settle the parent after every unfinished sibling is interrupted"},
		{name: "Should interrupt siblings after an ownership read fails", failRead: true},
		{name: "Should interrupt later siblings when the first interruption fails", failInterrupt: true},
		{name: "Should retain both row failures while interrupting a healthy sibling", failRead: true, failInterrupt: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			s, db, runtime, rows := newInactiveTurn(t, "answered", "first", "last")
			answer := acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "answered"}.
				WithProviderToolMetadata("", "Agent", "completed")
			answer.Raw = []byte(`{"status":"completed","rawOutput":"saved answer"}`)
			content, err := transcript.MarshalAgentEvent(answer)
			if err != nil {
				t.Fatal(err)
			}
			runtime.nativeTasks = []store.SessionEvent{
				{Sequence: 1, TurnID: "turn", Type: answer.Type, Content: content},
			}
			readErr, interruptErr := errors.New("ownership read unavailable"), errors.New("interruption unavailable")
			if tc.failRead {
				s.store = &countingNativeSubagentStore{
					SubagentStore: db,
					failID:        rows[0].ID,
					lookupErr:     readErr,
				}
			}
			if tc.failInterrupt {
				db.finalizeErrIDs = map[string]error{rows[1].ID: interruptErr}
			}
			err = s.recoverNative(ctx, rows)
			if tc.failRead && (!errors.Is(err, readErr) || !strings.Contains(err.Error(), rows[0].ID)) {
				t.Fatalf("missing unreadable row and read failure: %v", err)
			}
			if tc.failInterrupt && (!errors.Is(err, interruptErr) || !strings.Contains(err.Error(), rows[1].ID)) {
				t.Fatalf("missing interrupted row and write failure: %v", err)
			}
			if !tc.failRead && !tc.failInterrupt && err != nil {
				t.Fatal(err)
			}
			answered := db.rows[rows[0].ID]
			if tc.failRead {
				if answered.Status != store.SubagentStatusRunning || answered.Result != nil {
					t.Fatalf("unverified row changed: %+v", answered)
				}
			} else if answered.Status != store.SubagentStatusCompleted ||
				answered.Result == nil || *answered.Result != "saved answer" {
				t.Fatalf("committed result changed: %+v", answered)
			}
			wantFirst, wantSettles := store.SubagentStatusInterrupted, 1
			if tc.failInterrupt {
				wantFirst = store.SubagentStatusRunning
			}
			if tc.failInterrupt || tc.failRead {
				wantSettles = 0
			}
			first, last := db.rows[rows[1].ID], db.rows[rows[2].ID]
			if first.Status != wantFirst || last.Status != store.SubagentStatusInterrupted ||
				runtime.settles != wantSettles {
				t.Fatalf("first = %s, last = %s, parent settlements = %d", first.Status, last.Status, runtime.settles)
			}
		})
	}

	t.Run("Should stop interrupting native rows when recovery is canceled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s, db, runtime, rows := newInactiveTurn(t, "first", "last")
		runtime.publishParent = func(context.Context, string) { cancel() }
		if err := s.recoverNative(ctx, rows); !errors.Is(err, context.Canceled) {
			t.Fatalf("recovery error = %v, want cancellation", err)
		}
		first, last := db.rows[rows[0].ID], db.rows[rows[1].ID]
		if first.Status != store.SubagentStatusInterrupted || last.Status != store.SubagentStatusRunning ||
			runtime.settles != 0 {
			t.Fatalf("first = %s, last = %s, parent settlements = %d", first.Status, last.Status, runtime.settles)
		}
	})

	// Invariant: another turn cannot background or settle a native call; owner: native lifecycle.
	for _, status := range []string{"in_progress", "failed", "task"} {
		t.Run("Should reject foreign-turn native state "+status, func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "foreground",
				ToolName: "Agent", Status: "in_progress",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			foreign := launch
			foreign.ParentTurnID, foreign.Background, foreign.Status = "other-turn", true, status
			foreign.Result, foreign.Error = "foreign result", "foreign failure"
			if status == "task" {
				foreign.Task = &NativeSubagentTask{Kind: acp.NativeTaskKindSpawn, Background: new(true)}
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", foreign); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[subagentID("parent", launch.ProviderToolCallID)]; row.Status != store.SubagentStatusRunning {
				t.Fatalf("foreign event settled native work: %#v", row)
			}
			launch.Status, launch.Result = "completed", "own answer"
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			row := db.rows[subagentID("parent", launch.ProviderToolCallID)]
			if row.Status != store.SubagentStatusCompleted || row.Result == nil || *row.Result != "own answer" ||
				row.Error != nil || row.ParentTurnID != "turn" || len(runtime.queues) != 0 {
				t.Fatalf("foreign event displaced own result: %#v", row)
			}
		})
	}
	// Invariant: a missing turn on a late tool result retains call ownership and metadata enrichment.
	t.Run("Should accept an empty-turn foreground result for its persisted call", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		ev := NativeSubagentEvent{
			WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "foreground", ToolName: "Agent",
		}
		if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
			t.Fatal(err)
		}
		ev.ParentTurnID, ev.Status, ev.Result, ev.Title, ev.Model = "", "completed", "own answer", "Late title", "sonnet-5.5"
		if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
			t.Fatal(err)
		}
		row := db.rows[subagentID("parent", ev.ProviderToolCallID)]
		if row.ParentTurnID != "turn" || row.Status != store.SubagentStatusCompleted ||
			row.Result == nil || *row.Result != ev.Result || row.Title != ev.Title || row.RuntimeModel != ev.Model {
			t.Fatal(row)
		}
	})
	// Invariant: matching terminal evidence enriches retired calls without a second settlement or tracking.
	for _, edge := range []string{"settled", "interrupted", "stopped"} {
		t.Run("Should enrich a retired native result after "+edge, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, runtime := newSubagentTestService(t)
				hook := &subagentRecordingHook{}
				s.settled = hook
				s.resultLimit = func(context.Context, string) (int, error) { return 4, nil }
				launch := NativeSubagentEvent{
					WorkspaceID:        "ws",
					ParentTurnID:       "turn",
					ProviderToolCallID: "retired",
					ToolName:           "Agent",
					Background:         true,
				}
				if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
					t.Fatal(err)
				}
				if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", time.Time{}); err != nil {
					t.Fatal(err)
				}
				var err error
				switch edge {
				case "settled":
					err = s.OnParentTurnSettled(t.Context(), "parent", "turn")
				case "interrupted":
					err = s.OnParentTurnInterrupted(t.Context(), "parent", "turn")
				case "stopped":
					err = s.OnParentStopped(t.Context(), "parent")
				}
				if err != nil {
					t.Fatal(err)
				}
				before := db.rows[subagentID("parent", launch.ProviderToolCallID)]
				settles := runtime.settles
				launch.ParentTurnID = ""
				if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
					t.Fatal(err)
				}
				for _, turn := range []string{"other-turn", ""} {
					foreign := nativeTaskEvent(
						launch.ProviderToolCallID,
						acp.NativeTaskKindState,
						acp.NativeTaskStatusCompleted,
						new("wrong answer"),
					)
					foreign.ParentTurnID = turn
					if err := s.OnNativeToolEvent(t.Context(), "parent", foreign); err != nil {
						t.Fatal(err)
					}
				}
				conflict := nativeTaskEvent(
					launch.ProviderToolCallID,
					acp.NativeTaskKindState,
					acp.NativeTaskStatusFailed,
					new("wrong outcome"),
				)
				if err := s.OnNativeToolEvent(t.Context(), "parent", conflict); err != nil {
					t.Fatal(err)
				}
				if row := db.rows[before.ID]; row.Result != nil || row.Status != before.Status {
					t.Fatalf("unmatched task enriched retired work: %#v", row)
				}
				for range 2 {
					if err := s.OnNativeToolEvent(
						t.Context(),
						"parent",
						nativeTaskEvent(
							launch.ProviderToolCallID,
							acp.NativeTaskKindState,
							acp.NativeTaskStatusCompleted,
							new("late answer"),
						),
					); err != nil {
						t.Fatal(err)
					}
				}
				synctest.Wait()
				row := db.rows[before.ID]
				if row.Result == nil || *row.Result != "late" || !row.ResultTruncated || row.Status != before.Status ||
					!row.SettledAt.Equal(
						*before.SettledAt,
					) || row.Delivery != before.Delivery || runtime.settles != settles ||
					len(
						runtime.queues,
					) != 0 || len(hook.recorded()) != 1 || len(s.nativeKnown["parent"]) != 0 || len(s.nativeQueued["parent"]) != 0 {
					t.Fatalf("late summary lost or resettled retired work: %#v", row)
				}
			})
		})
	}
	for _, turn := range []string{"turn", "resumed-turn"} {
		t.Run("Should recover a committed resume beyond an existing answer in "+turn, func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			at := s.now()
			launch := NativeSubagentEvent{
				WorkspaceID:        "ws",
				ParentTurnID:       "turn",
				ProviderToolCallID: "saved-resume",
				ToolName:           "Agent",
				Background:         true,
				At:                 at,
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			done := nativeTaskEvent(
				launch.ProviderToolCallID,
				acp.NativeTaskKindState,
				acp.NativeTaskStatusCompleted,
				new("old answer"),
			)
			done.At = at.Add(time.Second)
			done.Task.RunID = "0001"
			done.Task.Usage = &acp.NativeTaskUsage{TotalTokens: 1200, ToolUses: 5}
			if err := s.OnNativeToolEvent(t.Context(), "parent", done); err != nil {
				t.Fatal(err)
			}
			for i, task := range []*acp.NativeTaskObservation{
				{RunID: "0002", Kind: acp.NativeTaskKindProgress, Usage: &acp.NativeTaskUsage{TotalTokens: 300, ToolUses: 2}},
				{RunID: "0002", Kind: acp.NativeTaskKindState, Status: acp.NativeTaskStatusRunning},
				{RunID: "0001", Kind: acp.NativeTaskKindProgress, Usage: &acp.NativeTaskUsage{TotalTokens: 2000, ToolUses: 8}},
				{RunID: "0002", Kind: acp.NativeTaskKindState, Status: acp.NativeTaskStatusCompleted, Summary: new("new answer")},
			} {
				task.TaskID, task.ToolCallID = "saved-resume", launch.ProviderToolCallID
				content, err := transcript.MarshalAgentEvent(
					acp.AgentEvent{
						Type:       acp.EventTypeNativeTask,
						ToolCallID: launch.ProviderToolCallID,
						TurnID:     turn,
					}.WithNativeTask(
						task,
					),
				)
				if err != nil {
					t.Fatal(err)
				}
				runtime.nativeTasks = append(
					runtime.nativeTasks,
					store.SessionEvent{
						Sequence:  int64(i + 1),
						TurnID:    turn,
						Type:      acp.EventTypeNativeTask,
						Timestamp: at.Add(time.Duration(i+2) * time.Second),
						Content:   content,
					},
				)
			}
			if err := s.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			row := db.rows[subagentID("parent", launch.ProviderToolCallID)]
			if row.Usage == nil || *row.Usage != (store.SubagentUsage{TotalTokens: 300, ToolUses: 2}) {
				t.Fatalf("replayed usage = %#v, want 300 tokens and two tool uses", row.Usage)
			}
			if row.Result == nil || *row.Result != "new answer" || row.ParentTurnID != turn ||
				row.Status != store.SubagentStatusCompleted {
				t.Fatal(row)
			}
		})
	}

	t.Run("Should retain a saved terminal summary when later activity is stale", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		at := s.now()
		launch := NativeSubagentEvent{
			WorkspaceID:        "ws",
			ParentTurnID:       "turn",
			ProviderToolCallID: "stale-active",
			ToolName:           "Agent",
			Background:         true,
			At:                 at,
		}
		if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
			t.Fatal(err)
		}
		done := nativeTaskEvent(launch.ProviderToolCallID, acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, nil)
		done.At = at.Add(2 * time.Second)
		if err := s.OnNativeToolEvent(t.Context(), "parent", done); err != nil {
			t.Fatal(err)
		}
		for i, task := range []*acp.NativeTaskObservation{
			{Kind: acp.NativeTaskKindState, Status: acp.NativeTaskStatusCompleted, Summary: new("saved answer")},
			{Kind: acp.NativeTaskKindProgress, Description: "late activity"},
		} {
			content, err := transcript.MarshalAgentEvent(
				acp.AgentEvent{
					Type:       acp.EventTypeNativeTask,
					ToolCallID: launch.ProviderToolCallID,
					TurnID:     "turn",
				}.WithNativeTask(
					task,
				),
			)
			if err != nil {
				t.Fatal(err)
			}
			runtime.nativeTasks = append(
				runtime.nativeTasks,
				store.SessionEvent{
					Sequence:  int64(i + 1),
					TurnID:    "turn",
					Type:      acp.EventTypeNativeTask,
					Content:   content,
					Timestamp: at.Add(time.Duration(3-i) * time.Second),
				},
			)
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		row := db.rows[subagentID("parent", launch.ProviderToolCallID)]
		if row.Result == nil || *row.Result != "saved answer" || row.Status != store.SubagentStatusCompleted {
			t.Fatal(row)
		}
	})

	t.Run("Should keep settled native tracking retired after a late update", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			counted := &countingNativeSubagentStore{SubagentStore: db}
			s.store = counted
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "native",
				ToolName: "Agent", Status: "in_progress", Background: true,
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
				t.Fatal(err)
			}
			late := launch
			late.ParentTurnID, late.Status, late.Title = "other-turn", "completed", "Late title"
			if err := s.OnNativeToolEvent(t.Context(), "parent", late); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentTurnSettled(t.Context(), "parent", "other-turn"); err != nil {
				t.Fatal(err)
			}
			before := counted.lookups
			if err := s.OnNativeToolEvent(t.Context(), "parent", NativeSubagentEvent{
				WorkspaceID: "ws", ProviderToolCallID: "native", Progress: "late heartbeat",
			}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if counted.lookups != before {
				t.Fatalf("retired native heartbeat read storage: %d additional reads", counted.lookups-before)
			}
			if row := db.rows[subagentID("parent", "native")]; row.Status != store.SubagentStatusCompleted ||
				row.ParentTurnID != "turn" || row.Title != "Late title" {
				t.Fatalf("late metadata update changed terminal ownership: %#v", row)
			}
		})
	})
	// Invariant: later tool updates retain the persisted turn's background completion and interruption scope.
	for _, tc := range []struct {
		name, rowTurn, eventTurn string
	}{
		{"Should retain the persisted turn after a different-turn update", "turn", "other-turn"},
		{"Should retain the persisted turn after an empty-turn update", "turn", ""},
		{"Should retain an empty persisted turn after a named-turn update", "", "other-turn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, r := newSubagentTestService(t)
				launch := NativeSubagentEvent{
					WorkspaceID: "ws", ParentTurnID: tc.rowTurn, ProviderToolCallID: "native",
					ToolName: "Agent", Status: "in_progress", Background: true,
				}
				if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
					t.Fatal(err)
				}
				update := launch
				update.ParentTurnID, update.Status, update.Background = tc.eventTurn, "completed", false
				if err := s.OnNativeToolEvent(t.Context(), "parent", update); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					if err := s.OnParentTurnInterrupted(t.Context(), "parent", "other-turn"); err != nil {
						t.Fatal(err)
					}
				}
				if row := db.rows[subagentID("parent", "native")]; row.ParentTurnID != tc.rowTurn ||
					row.Status != store.SubagentStatusRunning {
					t.Fatalf("unrelated interruption changed native work: %#v", row)
				}
				for range 2 {
					if err := s.OnNativeTurnDone(t.Context(), "parent", tc.rowTurn, time.Time{}); err != nil {
						t.Fatal(err)
					}
				}
				row := db.rows[subagentID("parent", "native")]
				if row.Status != store.SubagentStatusCompleted || row.ParentTurnID != tc.rowTurn ||
					row.Delivery != store.SubagentDeliveryNone || row.Result != nil || len(r.queues) != 0 {
					t.Fatalf("persisted turn lost background completion: %#v, wakes: %#v", row, r.queues)
				}
			})
		})
	}
	t.Run("Should interrupt a resume recovered after its parent turn disappeared", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		at := s.now()
		launch := NativeSubagentEvent{
			WorkspaceID:        "ws",
			ParentTurnID:       "turn",
			ProviderToolCallID: "crash-resume",
			ToolName:           "Agent",
			Background:         true,
			At:                 at,
		}
		if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
			t.Fatal(err)
		}
		done := nativeTaskEvent(launch.ProviderToolCallID, acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, nil)
		done.At = at.Add(time.Second)
		if err := s.OnNativeToolEvent(t.Context(), "parent", done); err != nil {
			t.Fatal(err)
		}
		content, err := transcript.MarshalAgentEvent(
			acp.AgentEvent{
				Type:       acp.EventTypeNativeTask,
				ToolCallID: launch.ProviderToolCallID,
				TurnID:     "turn",
			}.WithNativeTask(
				&acp.NativeTaskObservation{
					Kind:       acp.NativeTaskKindState,
					TaskID:     "crash-resume",
					ToolCallID: launch.ProviderToolCallID,
					Status:     acp.NativeTaskStatusRunning,
				},
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		runtime.nativeTasks = []store.SessionEvent{
			{
				Sequence:  1,
				TurnID:    "turn",
				Type:      acp.EventTypeNativeTask,
				Timestamp: at.Add(2 * time.Second),
				Content:   content,
			},
		}
		snap := runtime.snapshots["parent"]
		snap.Active = false
		runtime.snapshots["parent"] = snap
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if row := db.rows[subagentID("parent", launch.ProviderToolCallID)]; row.Status != store.SubagentStatusInterrupted {
			t.Fatal(row)
		}
	})

	t.Run("Should recover a saved summary before a later turn fallback", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		at := s.now()
		launch := NativeSubagentEvent{
			WorkspaceID:        "ws",
			ParentTurnID:       "turn",
			ProviderToolCallID: "fallback-summary",
			ToolName:           "Agent",
			Background:         true,
			At:                 at,
		}
		if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
			t.Fatal(err)
		}
		content, err := transcript.MarshalAgentEvent(
			acp.AgentEvent{
				Type:       acp.EventTypeNativeTask,
				ToolCallID: launch.ProviderToolCallID,
				TurnID:     "turn",
			}.WithNativeTask(
				&acp.NativeTaskObservation{
					Kind:       acp.NativeTaskKindState,
					TaskID:     "agent-fallback",
					ToolCallID: launch.ProviderToolCallID,
					Status:     acp.NativeTaskStatusCompleted,
					Summary:    new("saved answer"),
				},
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		runtime.nativeTasks = []store.SessionEvent{
			{
				Sequence:  1,
				TurnID:    "turn",
				Type:      acp.EventTypeNativeTask,
				Timestamp: at.Add(time.Second),
				Content:   content,
			},
		}
		if err := s.OnNativeTurnDone(t.Context(), "parent", "turn", at.Add(2*time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		row := db.rows[subagentID("parent", launch.ProviderToolCallID)]
		if row.Result == nil || *row.Result != "saved answer" {
			t.Fatal(row)
		}
	})

	t.Run("Should recover only the resumed run summary after its completion patch", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		at := s.now()
		launch := NativeSubagentEvent{
			WorkspaceID:        "ws",
			ParentTurnID:       "turn",
			ProviderToolCallID: "resumed",
			ToolName:           "Agent",
			Background:         true,
			At:                 at,
		}
		if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
			t.Fatal(err)
		}
		events := []NativeSubagentEvent{
			nativeTaskEvent("resumed", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, new("first answer")),
			nativeTaskEvent("resumed", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil),
			nativeTaskEvent("resumed", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, nil),
			nativeTaskEvent("resumed", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, new("second answer")),
		}
		for i, ev := range events {
			ev.At = at.Add(time.Duration(i+1) * time.Second)
			ev.sequence = int64(i + 1)
			if i < len(events)-1 {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			content, err := transcript.MarshalAgentEvent(
				acp.AgentEvent{
					Type:       acp.EventTypeNativeTask,
					ToolCallID: "resumed",
					TurnID:     "turn",
				}.WithNativeTask(
					&acp.NativeTaskObservation{
						Kind:       ev.Task.Kind,
						TaskID:     "agent-resumed",
						ToolCallID: "resumed",
						Status:     ev.Task.Status,
						Summary:    ev.Task.Summary,
					},
				),
			)
			if err != nil {
				t.Fatal(err)
			}
			runtime.nativeTasks = append(
				runtime.nativeTasks,
				store.SessionEvent{
					Sequence:  int64(i + 1),
					TurnID:    "turn",
					Type:      acp.EventTypeNativeTask,
					Timestamp: ev.At,
					Content:   content,
				},
			)
		}
		id := subagentID("parent", "resumed")
		if db.rows[id].Result != nil {
			t.Fatal(db.rows[id])
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if row := db.rows[id]; row.Result == nil || *row.Result != "second answer" || row.SettledAt == nil ||
			!row.SettledAt.Equal(at.Add(3*time.Second)) {
			t.Fatal(row)
		}
	})

	// Invariant: a delayed cancellation only retires its own turn's native tracking; owner: native lifecycle.
	t.Run("Should preserve newer native tracking after delayed interruption", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			old := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: "old",
				ToolName: "Agent", Status: "in_progress", Background: true,
			}
			newer := old
			newer.ParentTurnID, newer.ProviderToolCallID = "next-turn", "newer"
			queued := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "next-turn", ProviderToolCallID: "queued",
				Task: &NativeSubagentTask{
					Kind: acp.NativeTaskKindState, Status: acp.NativeTaskStatusCompleted,
					Summary: new("queued result"),
				},
			}
			for _, ev := range []NativeSubagentEvent{old, newer, queued} {
				if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := s.OnParentTurnInterrupted(t.Context(), "parent", "turn"); err != nil {
					t.Fatal(err)
				}
			}
			if row := db.rows[subagentID("parent", "old")]; row.Status != store.SubagentStatusInterrupted {
				t.Fatal(row)
			}
			launch := newer
			launch.ProviderToolCallID = "queued"
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[subagentID("parent", "queued")]; row.Status != store.SubagentStatusCompleted ||
				row.Result == nil || *row.Result != "queued result" {
				t.Fatalf("newer turn lost queued task evidence: %#v", row)
			}
			if err := s.OnNativeTurnDone(t.Context(), "parent", "next-turn", time.Time{}); err != nil {
				t.Fatal(err)
			}
			if row := db.rows[subagentID("parent", "newer")]; row.Status != store.SubagentStatusCompleted {
				t.Fatalf("newer turn lost background tracking: %#v", row)
			}
		})
	})
	for _, edge := range []string{"settled", "interrupted", "stopped", "recovery", "terminal-first"} {
		t.Run("Should finalize native work at "+edge, func(t *testing.T) {
			t.Parallel()
			s, db, r := newSubagentTestService(t)
			ev := NativeSubagentEvent{
				WorkspaceID:        "ws",
				ParentTurnID:       "turn",
				ProviderToolCallID: "native",
				ToolName:           "Agent",
				Status:             "in_progress",
			}
			if edge == "terminal-first" {
				ev.Status = "completed"
				ev.Result = "answer"
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
			snap := r.snapshots["parent"]
			snap.Active = false
			r.snapshots["parent"] = snap
			var err error
			switch edge {
			case "settled":
				err = s.OnParentTurnSettled(t.Context(), "parent", "turn")
			case "interrupted":
				err = s.OnParentTurnInterrupted(t.Context(), "parent", "turn")
			case "stopped":
				err = s.OnParentStopped(t.Context(), "parent")
			case "recovery":
				err = s.Recover(t.Context())
			}
			row := db.rows[subagentID("parent", "native")]
			want := store.SubagentStatusInterrupted
			if edge == "terminal-first" {
				want = store.SubagentStatusCompleted
			}
			if err != nil || row.Status != want || row.Delivery != store.SubagentDeliveryNone || len(r.queues) != 0 {
				t.Fatal(row, err, r.queues)
			}
		})
	}
	// Invariant: committed task observations win over boot interruption and fill a missing result once,
	// scoped to the row's parent turn and call.
	t.Run("Should replay committed task observations at recovery", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		for _, call := range []string{"toolu_ledger", "toolu_fallback", "toolu_unobserved"} {
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, ToolName: "Agent",
				Status: "in_progress", Background: true,
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
		}
		// The turn-end fallback settled this row before its summary was projected.
		fallback := db.rows[subagentID("parent", "toolu_fallback")]
		if _, _, err := db.FinalizeSubagent(t.Context(), store.SubagentFinalize{
			ID: fallback.ID, Status: store.SubagentStatusCompleted, SettledAt: s.now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		committed := func(sequence int64, turn, call, status, summary string) store.SessionEvent {
			event := acp.AgentEvent{
				Type: acp.EventTypeNativeTask, TurnID: turn, ToolCallID: call,
			}.WithNativeTask(&acp.NativeTaskObservation{
				Kind: acp.NativeTaskKindState, TaskID: call, ToolCallID: call, Status: status, Summary: new(summary),
			})
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			return store.SessionEvent{Sequence: sequence, TurnID: turn, Type: event.Type, Content: payload}
		}
		r.nativeTasks = []store.SessionEvent{
			committed(1, "turn", "toolu_ledger", acp.NativeTaskStatusFailed, "ledger failure"),
			committed(2, "turn", "toolu_fallback", acp.NativeTaskStatusCompleted, "ledger summary"),
			committed(3, "other-turn", "toolu_unobserved", acp.NativeTaskStatusCompleted, "wrong turn"),
		}
		snap := r.snapshots["parent"]
		snap.Active = false
		r.snapshots["parent"] = snap
		for range 2 {
			if err := s.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		for call, want := range map[string]struct{ status, result string }{
			"toolu_ledger":     {store.SubagentStatusFailed, "ledger failure"},
			"toolu_fallback":   {store.SubagentStatusCompleted, "ledger summary"},
			"toolu_unobserved": {store.SubagentStatusInterrupted, ""},
		} {
			row := db.rows[subagentID("parent", call)]
			if row.Status != want.status || (row.Result == nil) != (want.result == "") ||
				row.Result != nil && *row.Result != want.result || row.Delivery != store.SubagentDeliveryNone {
				t.Fatal(call, row)
			}
		}
	})
	// Invariant: recovery exhausts the turn's committed observations and every missing-result candidate page
	// before classifying a row as lacking terminal evidence.
	t.Run("Should replay terminal evidence beyond the first event and candidate pages", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		launch := func(call string) {
			t.Helper()
			ev := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, ToolName: "Agent",
				Status: "in_progress", Background: true,
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
				t.Fatal(err)
			}
		}
		committed := func(sequence int64, call string, kind acp.NativeTaskKind, status, summary string) store.SessionEvent {
			event := acp.AgentEvent{Type: acp.EventTypeNativeTask, TurnID: "turn", ToolCallID: call}.WithNativeTask(
				&acp.NativeTaskObservation{
					Kind: kind, TaskID: call, ToolCallID: call, Status: status, Summary: new(summary),
				},
			)
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			return store.SessionEvent{Sequence: sequence, TurnID: "turn", Type: event.Type, Content: payload}
		}
		launch("toolu_late")
		launch("toolu_old")
		// The older row settled first; newer rows without any evidence fill more than one candidate page.
		settledAt := s.now().UTC().Add(-time.Hour)
		finalize := func(call string, at time.Time) {
			t.Helper()
			if _, _, err := db.FinalizeSubagent(t.Context(), store.SubagentFinalize{
				ID: subagentID("parent", call), Status: store.SubagentStatusCompleted, SettledAt: at,
			}); err != nil {
				t.Fatal(err)
			}
		}
		finalize("toolu_old", settledAt)
		for i := range nativeTaskReplayRowPage + 3 {
			call := fmt.Sprintf("toolu_silent_%03d", i)
			launch(call)
			finalize(call, settledAt.Add(time.Duration(i+1)*time.Second))
		}
		var sequence int64
		for range nativeTaskReplayEventPage + 5 {
			sequence++
			r.nativeTasks = append(r.nativeTasks,
				committed(sequence, "toolu_sibling", acp.NativeTaskKindProgress, "", "sibling progress"))
		}
		r.nativeTasks = append(r.nativeTasks,
			committed(sequence+1, "toolu_late", acp.NativeTaskKindState, acp.NativeTaskStatusFailed, "late failure"),
			committed(sequence+2, "toolu_old", acp.NativeTaskKindState, acp.NativeTaskStatusCompleted, "old summary"))
		snap := r.snapshots["parent"]
		snap.Active = false
		r.snapshots["parent"] = snap
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		late, old := db.rows[subagentID("parent", "toolu_late")], db.rows[subagentID("parent", "toolu_old")]
		if late.Status != store.SubagentStatusFailed || late.Result == nil || *late.Result != "late failure" {
			t.Fatal("terminal evidence beyond the first event page was missed:", late)
		}
		if old.Status != store.SubagentStatusCompleted || old.Result == nil || *old.Result != "old summary" {
			t.Fatal("older candidate beyond the first page was starved:", old)
		}
	})
	// Invariant: a foreground call's committed tool result is its full answer and settles the row before the
	// shorter task summary; a summary settles a foreground row only when no tool result was committed.
	t.Run("Should recover a foreground row from its committed tool result before the task summary", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		for _, call := range []string{"toolu_answered", "toolu_summary_only"} {
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: "turn", ProviderToolCallID: call, ToolName: "Agent",
				Status: "in_progress",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
		}
		stored := func(sequence int64, event acp.AgentEvent) store.SessionEvent {
			t.Helper()
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			return store.SessionEvent{Sequence: sequence, TurnID: "turn", Type: event.Type, Content: payload}
		}
		summary := func(call string) acp.AgentEvent {
			return acp.AgentEvent{Type: acp.EventTypeNativeTask, TurnID: "turn", ToolCallID: call}.WithNativeTask(
				&acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, TaskID: call, ToolCallID: call,
					Status: acp.NativeTaskStatusCompleted, Summary: new("short summary"),
				},
			)
		}
		answer := acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "toolu_answered"}.
			WithProviderToolMetadata("", "Agent", "completed")
		answer.Raw = []byte(`{"status":"completed","rawOutput":"the full answer"}`)
		r.nativeTasks = []store.SessionEvent{
			stored(1, summary("toolu_answered")),
			stored(2, answer),
			stored(3, summary("toolu_summary_only")),
		}
		snap := r.snapshots["parent"]
		snap.Active = false
		r.snapshots["parent"] = snap
		// A progress tick during the transcript read does not transfer ownership.
		r.beforeNativeRead = func() error {
			id := subagentID("parent", "toolu_answered")
			return db.UpdateProgress(t.Context(), id, "working", s.now().Add(time.Second))
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if db.finalizeCalls != 2 {
			t.Fatalf("finalize calls = %d, want one per result with no redundant interruption", db.finalizeCalls)
		}
		for call, want := range map[string]string{
			"toolu_answered":     "the full answer",
			"toolu_summary_only": "short summary",
		} {
			row := db.rows[subagentID("parent", call)]
			if row.Status != store.SubagentStatusCompleted || row.Result == nil || *row.Result != want {
				t.Fatal(call, row)
			}
		}
	})
	// Invariant: result recovery reads a parent's transcript once per candidate page across distinct turns.
	t.Run("Should read each parent once across turns when recovering missing results", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		calls := []string{"toolu_a", "toolu_b", "toolu_c"}
		for i, call := range calls {
			turn := fmt.Sprintf("turn-%d", i)
			launch := NativeSubagentEvent{
				WorkspaceID: "ws", ParentTurnID: turn, ProviderToolCallID: call, ToolName: "Agent",
				Status: "in_progress", Background: true,
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			if _, _, err := db.FinalizeSubagent(t.Context(), store.SubagentFinalize{
				ID: subagentID("parent", call), Status: store.SubagentStatusCompleted, SettledAt: s.now().UTC(),
			}); err != nil {
				t.Fatal(err)
			}
			event := acp.AgentEvent{Type: acp.EventTypeNativeTask, TurnID: turn, ToolCallID: call}.WithNativeTask(
				&acp.NativeTaskObservation{
					Kind: acp.NativeTaskKindState, TaskID: call, ToolCallID: call,
					Status: acp.NativeTaskStatusCompleted, Summary: new(call + " summary"),
				},
			)
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			r.nativeTasks = append(r.nativeTasks,
				store.SessionEvent{Sequence: int64(i + 1), TurnID: turn, Type: event.Type, Content: payload})
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if r.nativeTurnReads != 1 {
			t.Fatalf("turn transcript reads = %d, want 1", r.nativeTurnReads)
		}
		for _, call := range calls {
			row := db.rows[subagentID("parent", call)]
			if row.Result == nil || *row.Result != call+" summary" {
				t.Fatal(call, row)
			}
		}
	})
}

func TestSubagentRecoveryIsolation(t *testing.T) {
	t.Run("Should dispose a sent wake when its parent disappears before the second snapshot", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		if err := s.OnWakeDispatched(t.Context(), "parent", wake.WakeMessageID); err != nil {
			t.Fatal(err)
		}
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: "wake-turn"},
		}
		r.afterSnapshot = func(snap subagentSnapshot) error {
			if snap.Info.ID == "parent" {
				r.mu.Lock()
				delete(r.snapshots, "parent")
				r.mu.Unlock()
			}
			return nil
		}
		if err := s.recoverWake(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		if db.wakes[wake.WakeMessageID].State != store.SubagentWakeStateCanceled ||
			db.rows[row.ID].Delivery != store.SubagentDeliveryDisposed || len(r.queues) != 0 {
			t.Fatalf("orphan delivery = %+v, wake = %+v, queues = %v", db.rows[row.ID], db.wakes, r.queues)
		}
	})
	for _, state := range []State{StateActive, StateStopping} {
		t.Run("Should keep a running wake dispatched while the parent is "+string(state), func(t *testing.T) {
			t.Parallel()
			s, db, r := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			settleTestChild(t, s, r, &row)
			wake := db.wakes[*db.rows[row.ID].WakeMessageID]
			if err := s.OnWakeDispatched(t.Context(), "parent", wake.WakeMessageID); err != nil {
				t.Fatal(err)
			}
			// The first snapshot still sees the previous turn. Dispatch starts the
			// consuming turn before the queue reports the sent input.
			parent := r.snapshots["parent"]
			info := *parent.Info
			info.State = state
			parent.Info, parent.TurnID = &info, "wake-turn"
			r.parentAtWakeInput = &parent
			r.wakeInputs = map[string]store.SessionInputQueueEntry{
				wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: parent.TurnID},
			}
			if err := s.recoverWake(t.Context(), wake); err != nil {
				t.Fatal(err)
			}
			if err := s.OnParentResumed(t.Context(), "parent"); err != nil {
				t.Fatal(err)
			}
			if db.wakes[wake.WakeMessageID].State != store.SubagentWakeStateDispatched ||
				db.rows[row.ID].Delivery != store.SubagentDeliveryClaimed || len(r.queues) != 1 {
				t.Fatalf("running wake was retried: %+v, %+v", db.wakes, db.rows[row.ID])
			}
			if err := s.OnWakeTurnSettled(t.Context(), "parent", wake.WakeMessageID, false); err != nil {
				t.Fatal(err)
			}
			if db.rows[row.ID].Delivery != store.SubagentDeliveryDelivered || len(r.queues) != 1 {
				t.Fatalf("settled delivery = %+v, queues = %v", db.rows[row.ID], r.queues)
			}
		})
	}
	t.Run("Should honor settlement during the parent snapshot without reopening the wake", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		if err := s.OnWakeDispatched(t.Context(), "parent", wake.WakeMessageID); err != nil {
			t.Fatal(err)
		}
		parent := r.snapshots["parent"]
		parent.TurnID = "wake-turn"
		r.parentAtWakeInput = &parent
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: parent.TurnID},
		}
		r.afterSnapshot = func(snap subagentSnapshot) error {
			if snap.TurnID != parent.TurnID {
				return nil
			}
			return runSubagentLifecycleDuringRead(t, func() error {
				return s.OnWakeTurnSettled(t.Context(), "parent", wake.WakeMessageID, false)
			})
		}
		if err := s.recoverWake(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		if db.wakes[wake.WakeMessageID].State != store.SubagentWakeStateSettled ||
			db.rows[row.ID].Delivery != store.SubagentDeliveryDelivered || len(r.queues) != 1 {
			t.Fatalf("settlement was lost: %+v, %+v", db.wakes, db.rows[row.ID])
		}
	})
	t.Run("Should settle an inactive turn even while its ID is still visible", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		parent := r.snapshots["parent"]
		parent.Active = false
		r.snapshots["parent"] = parent
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: parent.TurnID},
		}
		r.completedWakeTurns = map[string]bool{parent.TurnID: true}
		if err := s.recoverWake(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		if db.wakes[wake.WakeMessageID].State != store.SubagentWakeStateSettled ||
			db.rows[row.ID].Delivery != store.SubagentDeliveryDelivered || len(r.queues) != 1 {
			t.Fatalf("inactive wake was stranded: %+v, %+v", db.wakes, db.rows[row.ID])
		}
	})
	t.Run("Should preserve the claimed wake and the cause when turn lookup fails", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: "earlier-turn"},
		}
		r.wakeTurnErr = testSubagentError()
		err := s.recoverWake(t.Context(), wake)
		if !errors.Is(err, r.wakeTurnErr) || !strings.Contains(err.Error(), "earlier-turn") {
			t.Fatalf("completion error = %v", err)
		}
		if db.rows[row.ID].Delivery != store.SubagentDeliveryClaimed || len(r.queues) != 1 {
			t.Fatalf("delivery after lookup failed = %+v, queues = %v", db.rows[row.ID], r.queues)
		}
	})
	t.Run("Should reconcile a completed wake while a later parent turn is active", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: "earlier-turn"},
		}
		r.completedWakeTurns = map[string]bool{"earlier-turn": true}
		if err := s.recoverWake(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		if got := db.rows[row.ID]; got.Delivery != store.SubagentDeliveryDelivered || len(r.queues) != 1 {
			t.Fatalf("recovered delivery = %+v, queues = %v", got, r.queues)
		}
	})
	t.Run("Should ignore a stale recovery snapshot after the parent acknowledged the wake", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		req := subagentTestRequest()
		row := requireSubagent(t, s, req)
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		if _, err := s.Status(t.Context(), req.Caller, row.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.recoverWake(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		if got := db.rows[row.ID]; got.Delivery != store.SubagentDeliveryAcknowledged || len(r.queues) != 0 {
			t.Fatalf("acknowledged delivery = %+v, queues = %v", got, r.queues)
		}
	})
	t.Run("Should keep sent wake inputs and continue after orphan failures", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			wake.InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: "wake-turn"},
		}
		r.completedWakeTurns = map[string]bool{"wake-turn": true}
		db.orphans = []string{"bad-orphan", "another-orphan"}
		r.errorStop = testSubagentError()
		snap := r.snapshots["parent"]
		snap.Active = false
		r.snapshots["parent"] = snap
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(r.stopped) != 2 || len(r.queues) != 1 || db.rows[row.ID].Delivery != store.SubagentDeliveryDelivered {
			t.Fatal(r.stopped, r.queues, db.rows[row.ID])
		}
	})
	t.Run("Should keep a sent wake whose turn never completed retryable", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wakeID := *db.rows[row.ID].WakeMessageID
		if err := s.OnWakeDispatched(t.Context(), "parent", wakeID); err != nil {
			t.Fatal(err)
		}
		r.wakeInputs = map[string]store.SessionInputQueueEntry{
			db.wakes[wakeID].InputEntryID: {Status: store.SessionInputQueueStatusSent, TurnID: "interrupted"},
		}
		snap := r.snapshots["parent"]
		info := *snap.Info
		info.State, info.StopReason = StateStopped, store.StopAgentCrashed
		snap.Info, snap.Active, snap.TurnID = &info, false, ""
		r.snapshots["parent"] = snap
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		// A crashed parent accepts durable queue entries. Recovery claims the
		// pending row for a single successor before the runtime resumes.
		retry := db.rows[row.ID]
		if db.wakes[wakeID].State != store.SubagentWakeStateCanceled ||
			retry.Delivery != store.SubagentDeliveryClaimed || retry.WakeMessageID == nil || *retry.WakeMessageID == wakeID {
			t.Fatal(db.wakes[wakeID], retry)
		}
		successor := *retry.WakeMessageID
		requireSuccessor := func() {
			t.Helper()
			got := db.rows[row.ID]
			if got.Delivery != store.SubagentDeliveryClaimed || got.WakeMessageID == nil ||
				*got.WakeMessageID != successor || len(db.wakes) != 2 ||
				db.wakes[successor].State != store.SubagentWakeStateOpen ||
				db.wakes[successor].InputEntryID == "" || r.queues[successor] == "" {
				t.Fatalf("expected one claimed successor, got %+v, wakes = %+v", got, db.wakes)
			}
		}
		requireSuccessor()
		info.State, info.StopReason = StateActive, ""
		r.snapshots["parent"] = snap
		for range 2 {
			if err := s.OnParentResumed(t.Context(), "parent"); err != nil {
				t.Fatal(err)
			}
			requireSuccessor()
		}
		if err := s.OnWakeDispatched(t.Context(), "parent", successor); err != nil {
			t.Fatal(err)
		}
		if err := s.OnWakeTurnSettled(t.Context(), "parent", successor, false); err != nil {
			t.Fatal(err)
		}
		if got := db.rows[row.ID]; got.Delivery != store.SubagentDeliveryDelivered || len(db.wakes) != 2 {
			t.Fatalf("successor failed to deliver once: %+v, wakes = %+v", got, db.wakes)
		}
	})
	for _, status := range []string{store.SessionInputQueueStatusFailed, store.SessionInputQueueStatusCanceled} {
		t.Run("Should release a recovered "+status+" wake", func(t *testing.T) {
			t.Parallel()
			s, db, r := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			settleTestChild(t, s, r, &row)
			wake := db.wakes[*db.rows[row.ID].WakeMessageID]
			if err := s.OnWakeDispatched(t.Context(), "parent", wake.WakeMessageID); err != nil {
				t.Fatal(err)
			}
			r.wakeInputs = map[string]store.SessionInputQueueEntry{wake.InputEntryID: {Status: status}}
			if err := s.recoverWake(t.Context(), wake); err != nil {
				t.Fatal(err)
			}
			if status == store.SessionInputQueueStatusFailed {
				if db.rows[row.ID].Delivery != store.SubagentDeliveryPending ||
					db.wakes[wake.WakeMessageID].Attempts != 1 ||
					len(r.queues) != 1 {
					t.Fatal(db.rows, db.wakes, r.queues)
				}
			} else if db.rows[row.ID].WakeMessageID == nil || *db.rows[row.ID].WakeMessageID == wake.WakeMessageID || len(r.queues) != 2 {
				t.Fatal(db.rows, r.queues)
			}
		})
	}
}

// An orphaned delegation is a row that reached running without ever linking a
// child session: the start failed after the reservation and the failure
// settlement was lost to storage contention. Nothing can resume it.
func orphanedDelegationRow() store.SessionSubagent {
	return store.SessionSubagent{
		ID:              "orphan",
		WorkspaceID:     "ws",
		ParentSessionID: "parent",
		ParentTurnID:    "turn",
		Origin:          store.SubagentOriginDelegated,
		Status:          store.SubagentStatusRunning,
		WakePolicy:      store.SubagentWakePolicyAlways,
		Delivery:        store.SubagentDeliveryPending,
		StartedAt:       new(time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)),
	}
}

func TestRecoverFinalizesOrphanedDelegation(t *testing.T) {
	t.Run("Should settle an orphaned delegation the recovery can never resume", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)
		db.rows["orphan"] = orphanedDelegationRow()

		if err := s.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}

		row := db.rows["orphan"]
		if row.Status != store.SubagentStatusFailed {
			t.Fatalf("status = %q, want %q", row.Status, store.SubagentStatusFailed)
		}
		if row.SettledAt == nil {
			t.Fatal("settled_at = nil, want the recovery instant")
		}
		if row.Error == nil || !strings.Contains(*row.Error, "delegation interrupted") {
			t.Fatalf("error = %v, want the delegation-interrupted summary", row.Error)
		}
	})
}

func TestRecoverWakesParentAfterCallerCancellation(t *testing.T) {
	policies := []store.SubagentWakePolicy{store.SubagentWakePolicyAlways, store.SubagentWakePolicySettledOnly}
	for _, policy := range policies {
		t.Run("Should wake the parent after recovery cancellation with "+policy.String(), func(t *testing.T) {
			t.Parallel()
			s, db, r := newSubagentTestService(t)
			row := orphanedDelegationRow()
			row.WakePolicy = policy
			db.rows[row.ID] = row
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r.publishParent = func(context.Context, string) { cancel() }

			if err := s.failRecovered(ctx, &row, ""); err != nil {
				t.Fatalf("failRecovered() error = %v", err)
			}
			settled := db.rows[row.ID]
			if settled.Status != store.SubagentStatusFailed || settled.WakePolicy != store.SubagentWakePolicyAlways {
				t.Fatalf("row = %+v, want failed with an unconditional wake", settled)
			}
			if len(db.wakes) != 1 || len(r.queues) != 1 {
				t.Fatalf("wakes = %+v queues = %+v, want one recovery wake", db.wakes, r.queues)
			}
		})
	}
}

func TestRecoverFinalizesOrphanedIsolatedDelegation(t *testing.T) {
	t.Run("Should settle an orphaned isolated delegation and wake the parent", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)
		// The isolated recovery path compensates through the worktree service, which the
		// daemon always wires; an empty stub means the reservation never got a worktree.
		s.worktrees = &subagentWorktreeStub{}
		row := orphanedDelegationRow()
		row.Isolation = SubagentIsolationWorktree
		db.rows["orphan"] = row

		if err := s.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}

		settled := db.rows["orphan"]
		if settled.Status != store.SubagentStatusFailed {
			t.Fatalf("status = %q, want %q", settled.Status, store.SubagentStatusFailed)
		}
		if settled.WakePolicy != store.SubagentWakePolicyAlways {
			t.Fatalf("wake policy = %q, want the parent woken for an orphaned isolated lane", settled.WakePolicy)
		}
		if settled.SettledAt == nil {
			t.Fatal("settled_at = nil, want the recovery instant")
		}
	})
}

// A rollback that fails cannot keep the row running until the next boot: the
// row still settles and the parent still wakes, while the checkout keeps its
// pending cleanup so recoverIsolationCleanup retries it.
func TestRecoverSettlesOrphanedIsolationWhenCompensationFails(t *testing.T) {
	t.Run("Should settle an orphaned isolated row when the worktree compensation fails", func(t *testing.T) {
		t.Parallel()

		s, db, r := newSubagentTestService(t)
		s.worktrees = &subagentWorktreeStub{lookupErr: errors.New("worktree lookup unavailable")}
		var logs strings.Builder
		s.logger = slog.New(slog.NewTextHandler(&logs, nil))
		row := orphanedDelegationRow()
		row.Isolation = SubagentIsolationWorktree
		row.WakePolicy = store.SubagentWakePolicySettledOnly
		db.rows["orphan"] = row

		if err := s.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}

		settled := db.rows["orphan"]
		if settled.Status != store.SubagentStatusFailed {
			t.Fatalf("status = %q, want %q even when the rollback failed", settled.Status, store.SubagentStatusFailed)
		}
		if settled.WakePolicy != store.SubagentWakePolicyAlways {
			t.Fatalf(
				"wake policy = %q, want %q for a failed orphan",
				settled.WakePolicy,
				store.SubagentWakePolicyAlways,
			)
		}
		if got := settled.WorktreeState().Cleanup; got != "pending" {
			t.Fatalf("worktree cleanup = %q, want %q for recoverIsolationCleanup to retry", got, "pending")
		}
		if len(db.wakes) != 1 || len(r.queues) != 1 {
			t.Fatalf("wakes = %+v queues = %+v, want one planned wake", db.wakes, r.queues)
		}
		// Both failures surface: the settle result is not allowed to swallow the
		// compensation error that made the fallback necessary.
		if !strings.Contains(logs.String(), "orphaned_isolation_compensation") ||
			!strings.Contains(logs.String(), "worktree lookup unavailable") {
			t.Fatalf("logs = %q, want the compensation error reported", logs.String())
		}
	})
}

// A checkout is only collectable when the row is marked pending, so a fallback
// that cannot write the marker must not finalize the delegation.
func TestRecoverKeepsOrphanRunningWhenCleanupMarkerFails(t *testing.T) {
	t.Run("Should keep the orphan running when the cleanup marker cannot be written", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)
		row := orphanedDelegationRow()
		row.Isolation = SubagentIsolationWorktree
		db.rows["orphan"] = row
		markerErr := errors.New("cleanup marker unavailable")
		db.worktreeCleanupErr = markerErr

		if err := s.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}

		if got := db.rows["orphan"].Status; got != store.SubagentStatusRunning {
			t.Fatalf("status = %q, want the row left for the next boot", got)
		}
	})
}

func TestRecoverSkipsInFlightOrphan(t *testing.T) {
	t.Run("Should skip an orphan whose delegation is still in flight", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)
		db.rows["orphan"] = orphanedDelegationRow()
		s.mu.Lock()
		s.flights["orphan"] = &subagentFlight{}
		s.mu.Unlock()

		if err := s.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}

		if row := db.rows["orphan"]; row.Status != store.SubagentStatusRunning {
			t.Fatalf("status = %q, want the live delegation untouched", row.Status)
		}
	})
}

// failWakePolicyOnce makes the first settlement fail its wake-policy upgrade
// after the terminal write already landed, forcing the orphaned fallback to
// settle the row a second time.
type failWakePolicyOnce struct {
	store.SubagentStore
	mu    sync.Mutex
	calls int
}

func (d *failWakePolicyOnce) UpgradeWakePolicy(
	ctx context.Context,
	id string,
) (store.SessionSubagent, error) {
	d.mu.Lock()
	d.calls++
	fail := d.calls == 1
	d.mu.Unlock()
	if fail {
		return store.SessionSubagent{}, errors.New("wake policy store unavailable")
	}
	return d.SubagentStore.UpgradeWakePolicy(ctx, id)
}

// The fallback settles again when the first settlement already made the row
// terminal but lost the wake. Settling twice must still leave one wake and one
// delivery: the status guard skips the second publish and the wake join reuses
// the pending message.
func TestRecoverSettlesOrphanedIsolationOnceWhenTailFails(t *testing.T) {
	t.Run("Should settle an orphaned isolated row once when the settlement tail fails", func(t *testing.T) {
		t.Parallel()

		s, db, r := newSubagentTestService(t)
		s.worktrees = &subagentWorktreeStub{}
		row := orphanedDelegationRow()
		row.Isolation = SubagentIsolationWorktree
		row.WakePolicy = store.SubagentWakePolicySettledOnly
		db.rows["orphan"] = row
		failing := &failWakePolicyOnce{SubagentStore: db}
		s.store = failing

		if err := s.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}

		settled := db.rows["orphan"]
		if settled.Status != store.SubagentStatusFailed || settled.WakePolicy != store.SubagentWakePolicyAlways {
			t.Fatalf("row = %+v, want a settled row with the parent woken", settled)
		}
		if failing.calls != 2 {
			t.Fatalf("wake policy calls = %d, want the fallback to settle a second time", failing.calls)
		}
		if len(db.wakes) != 1 || len(r.queues) != 1 {
			t.Fatalf("wakes = %+v queues = %+v, want exactly one wake and one delivery", db.wakes, r.queues)
		}
		if len(r.publishes) != 1 {
			t.Fatalf("parent publishes = %d, want one terminal publication", len(r.publishes))
		}
	})
}

// A terminal write that loses writer admission must be retried: surfacing it once
// leaves the delegation running forever with no settlement. The retry has to
// outlive the caller budget that the first attempt already spent.
func TestFinalizeSubagentRetryOutlivesExpiredCallerContext(t *testing.T) {
	t.Run("Should retry a terminal write past the expired caller context", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)
		db.rows["orphan"] = orphanedDelegationRow()
		db.finalizeFailures = 1
		s.store = slowFinalizeSubagents{SubagentStore: db}

		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		<-ctx.Done()

		settled, changed, err := s.finalizeSubagentWithRetry(ctx, store.SubagentFinalize{
			ID:        "orphan",
			Status:    store.SubagentStatusFailed,
			WorkState: store.SubagentWorkStateResultAvailable,
			SettledAt: time.Date(2026, 10, 8, 0, 1, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatalf("finalizeSubagentWithRetry() error = %v", err)
		}
		if !changed || settled.Status != store.SubagentStatusFailed {
			t.Fatalf("settled = %+v changed = %v, want a failed terminal write", settled, changed)
		}
		if stored := db.rows["orphan"]; stored.Status != store.SubagentStatusFailed {
			t.Fatalf("stored row = %+v, want a failed terminal write", stored)
		}
	})
}

func TestFinalizeSubagentRetriesWriterContention(t *testing.T) {
	t.Run("Should retry a terminal write that lost writer admission", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)
		db.rows["orphan"] = orphanedDelegationRow()
		db.finalizeFailures = 2

		settled, changed, err := s.finalizeSubagentWithRetry(t.Context(), store.SubagentFinalize{
			ID:        "orphan",
			Status:    store.SubagentStatusFailed,
			WorkState: store.SubagentWorkStateResultAvailable,
			Error:     new("delegation interrupted"),
			SettledAt: time.Date(2026, 10, 8, 0, 1, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatalf("finalizeSubagentWithRetry() error = %v", err)
		}
		if !changed {
			t.Fatal("changed = false, want the terminal write to apply")
		}
		if settled.Status != store.SubagentStatusFailed {
			t.Fatalf("status = %q, want %q", settled.Status, store.SubagentStatusFailed)
		}
		if want := 3; db.finalizeCalls != want {
			t.Fatalf("finalize calls = %d, want %d after two contention failures", db.finalizeCalls, want)
		}
	})
}

// Invariant: each transition that ends a delegation outlives one refused write and the caller.
// Owner: session subagent settlement.
func TestSubagentSettlementOutlivesRefusedWrites(t *testing.T) {
	t.Run("Should settle a child whose tool call ended after its first prompt", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r.afterAdmit = cancel
			db.markFailures = 1
			row, err := s.Delegate(ctx, subagentTestRequest())
			if err != nil {
				t.Fatalf("Delegate() error = %v, want the running child", err)
			}
			settleTestChild(t, s, r, &row)
			if status := db.rows[row.ID].Status; status != store.SubagentStatusCompleted {
				t.Fatalf("status = %q, want the settled child", status)
			}
		})
	})
	t.Run("Should settle an available result after a refused terminal write", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			db.finalizeFailures = 1
			settleTestChild(t, s, r, &row)
			if status := db.rows[row.ID].Status; status != store.SubagentStatusCompleted {
				t.Fatalf("status = %q, want the settled child", status)
			}
		})
	})
	t.Run("Should cancel a delegation after a refused terminal write", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			db.finalizeFailures = 1
			if _, err := s.Cancel(t.Context(), SubagentActor{Kind: SubagentActorOperator}, row.ID, ""); err != nil {
				t.Fatalf("Cancel() error = %v", err)
			}
			if status := db.rows[row.ID].Status; status != store.SubagentStatusCanceled {
				t.Fatalf("status = %q, want canceled", status)
			}
		})
	})
}

// A permanent store error is not contention and must surface immediately.
func TestFinalizeSubagentDoesNotRetryPermanentErrors(t *testing.T) {
	t.Run("Should surface a permanent store error without retrying", func(t *testing.T) {
		t.Parallel()

		s, db, _ := newSubagentTestService(t)

		_, _, err := s.finalizeSubagentWithRetry(t.Context(), store.SubagentFinalize{
			ID:        "missing",
			Status:    store.SubagentStatusFailed,
			SettledAt: time.Date(2026, 10, 8, 0, 1, 0, 0, time.UTC),
		})
		if !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("error = %v, want the missing-row error", err)
		}
		if want := 1; db.finalizeCalls != want {
			t.Fatalf("finalize calls = %d, want %d", db.finalizeCalls, want)
		}
	})
}

// slowFinalizeSubagents makes each terminal write spend fake time, so a retry
// can outlive the caller's cleanup context without slowing the suite down.
type slowFinalizeSubagents struct {
	store.SubagentStore
	delay time.Duration
}

func (d slowFinalizeSubagents) FinalizeSubagent(
	ctx context.Context,
	in store.SubagentFinalize,
) (store.SessionSubagent, bool, error) {
	time.Sleep(d.delay)
	if err := ctx.Err(); err != nil {
		return store.SessionSubagent{}, false, err
	}
	return d.SubagentStore.FinalizeSubagent(ctx, in)
}

func publishContextProbe(r *subagentTestRuntime) (published *int, publishErr *error) {
	published, publishErr = new(int), new(error)
	r.publishParent = func(ctx context.Context, _ string) {
		*published++
		*publishErr = ctx.Err()
	}
	return published, publishErr
}

// The retry owns a 30 s budget while the caller's cleanup context lasts 5 s.
// Publishing the settled row on that spent context silently drops the parent
// catalog refresh, so the publication needs a bounded context of its own.
func TestFailDelegationPublishesTerminalWithLiveContext(t *testing.T) {
	t.Run("Should publish a failed delegation on a live context", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			db.rows["orphan"] = orphanedDelegationRow()
			db.finalizeFailures = 2
			s.store = slowFinalizeSubagents{SubagentStore: db, delay: 3 * time.Second}
			published, publishErr := publishContextProbe(r)

			orphanRow := db.rows["orphan"]
			if _, err := s.failDelegation(t.Context(), &orphanRow, "", testSubagentError()); err != nil {
				t.Fatalf("failDelegation() error = %v", err)
			}
			if *published != 1 {
				t.Fatalf("PublishParent calls = %d, want 1", *published)
			}
			if *publishErr != nil {
				t.Fatalf("PublishParent context error = %v, want a live publication context", *publishErr)
			}
		})
	})
}

func TestFailIsolatedDelegationPublishesTerminalWithLiveContext(t *testing.T) {
	t.Run("Should publish a failed isolated delegation on a live context", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			s, db, r := newSubagentTestService(t)
			row := orphanedDelegationRow()
			row.Isolation = SubagentIsolationWorktree
			row.Worktree = &store.SubagentWorktreeState{ID: "wt-1", BaseSHA: "base"}
			db.rows["orphan"] = row
			db.finalizeFailures = 2
			s.worktrees = &subagentWorktreeStub{worktree: SubagentWorktree{ID: "wt-1"}}
			s.store = slowFinalizeSubagents{SubagentStore: db, delay: 3 * time.Second}
			published, publishErr := publishContextProbe(r)

			cause := testSubagentError()
			orphanRow := db.rows["orphan"]
			if _, err := s.failIsolatedDelegation(t.Context(), &orphanRow, "", cause); !errors.Is(err, cause) {
				t.Fatalf("failIsolatedDelegation() error = %v, want %v", err, cause)
			}
			if *published != 1 {
				t.Fatalf("PublishParent calls = %d, want 1", *published)
			}
			if *publishErr != nil {
				t.Fatalf("PublishParent context error = %v, want a live publication context", *publishErr)
			}
		})
	})
}

func TestSubagentUserSteerSlot(t *testing.T) {
	t.Run("Should queue without displacing user steer UT-057", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		var logs strings.Builder
		s.logger = slog.New(slog.NewTextHandler(&logs, nil))
		snap := r.snapshots["parent"]
		snap.CanSteer = true
		snap.UserSteer = true
		r.snapshots["parent"] = snap
		r.steer = acp.SteerResult{Attempt: acp.SteerAttemptInjected}
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, r, &row)
		wake := db.wakes[*db.rows[row.ID].WakeMessageID]
		if wake.Route != store.SubagentWakeRouteQueue || len(r.queues) != 1 ||
			!strings.Contains(logs.String(), "steer_slot_taken") {
			t.Fatal(wake, r.queues, logs.String())
		}
	})
}

type countingNativeSubagentStore struct {
	store.SubagentStore
	lookups    int
	failID     string
	rowLookups int
	lookupErr  error
	onLookup   func(int) error
}

func (s *countingNativeSubagentStore) GetSubagent(ctx context.Context, ws, id string) (store.SessionSubagent, error) {
	s.lookups++
	s.rowLookups++
	if s.onLookup != nil {
		if err := s.onLookup(s.rowLookups); err != nil {
			return store.SessionSubagent{}, err
		}
	}
	if id == s.failID && s.lookupErr != nil {
		return store.SessionSubagent{}, s.lookupErr
	}
	return s.SubagentStore.GetSubagent(ctx, ws, id)
}

func (s *countingNativeSubagentStore) GetSubagentByChild(
	ctx context.Context,
	id string,
) (store.SessionSubagent, error) {
	s.lookups++
	return s.SubagentStore.GetSubagentByChild(ctx, id)
}

// Invariant: inner native chunks do not hit the store per chunk or recursively finalize, and diagnostic deduplication is bounded.
// Owner: native ingest hot path.
func TestSubagentNativeInnerEvents(t *testing.T) {
	t.Run("Should process inner chunks without database reads and bound stitch misses", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		counted := &countingNativeSubagentStore{SubagentStore: db}
		s.store = counted
		if err := s.OnNativeToolEvent(
			t.Context(),
			"parent",
			NativeSubagentEvent{
				WorkspaceID:        "ws",
				ParentTurnID:       "turn",
				ToolName:           "Agent",
				ProviderToolCallID: "known",
				Status:             "in_progress",
			},
		); err != nil {
			t.Fatal(err)
		}
		before := counted.lookups
		for range 2048 {
			if err := s.OnNativeToolEvent(
				t.Context(),
				"parent",
				NativeSubagentEvent{WorkspaceID: "ws", ProviderToolCallID: "known"},
			); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 2048 {
			if err := s.OnNativeToolEvent(
				t.Context(),
				"parent",
				NativeSubagentEvent{WorkspaceID: "ws", ProviderToolCallID: fmt.Sprintf("unknown-%d", i)},
			); err != nil {
				t.Fatal(err)
			}
		}
		if counted.lookups != before || len(s.nativeMisses) > 1024 {
			t.Fatal(counted.lookups, before, len(s.nativeMisses))
		}
	})
	// The timer can span an interruption and a same-turn resume of the same row.
	for _, tc := range []struct {
		name            string
		nested, current bool
	}{
		{name: "Should discard pending task progress after a resume"},
		{name: "Should discard pending nested progress after a resume", nested: true},
		{name: "Should keep new progress when a stale heartbeat arrives last", current: true},
		{name: "Should publish new nested progress after a resume", nested: true, current: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, _ := newSubagentTestService(t)
				apply := func(ev NativeSubagentEvent) {
					t.Helper()
					if err := s.OnNativeToolEvent(t.Context(), "parent", ev); err != nil {
						t.Fatal(err)
					}
				}
				apply(NativeSubagentEvent{
					WorkspaceID: "ws", ParentTurnID: "turn", ToolName: "Agent", ProviderToolCallID: "native",
					sequence: 1,
				})
				progress := func(seq int64, text string, nested bool) NativeSubagentEvent {
					if nested {
						return NativeSubagentEvent{
							WorkspaceID: "ws", ProviderToolCallID: "native", Progress: text, sequence: seq,
						}
					}
					ev := nativeTaskEvent("native", acp.NativeTaskKindProgress, "", &text)
					ev.sequence = seq
					return ev
				}
				apply(progress(2, "previous", tc.nested))
				synctest.Wait()
				if err := s.OnParentTurnInterrupted(t.Context(), "parent", "turn"); err != nil {
					t.Fatal(err)
				}
				resume := nativeTaskEvent("native", acp.NativeTaskKindState, acp.NativeTaskStatusRunning, nil)
				resume.sequence, resume.At = 4, s.now().Add(time.Millisecond)
				apply(resume)
				want, writes := "", db.writes
				if tc.current {
					want, writes = "current", writes+1
					apply(progress(5, want, tc.nested))
					apply(progress(3, "delayed", true))
				}
				time.Sleep(time.Second)
				synctest.Wait()
				got := db.rows[subagentID("parent", "native")]
				if got.Status != store.SubagentStatusRunning || got.NativeResumeSeq != 4 ||
					got.Progress != want || db.writes != writes {
					t.Fatalf(
						"flushed row = %+v, writes = %d, want progress %q and %d writes",
						got,
						db.writes,
						want,
						writes,
					)
				}
			})
		})
	}
	// Invariant: nested native events are the row's heartbeat: coalesced progress and updated_at, status unchanged.
	t.Run("Should record coalesced heartbeat progress for nested events", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, _ := newSubagentTestService(t)
			s.now = func() time.Time { return time.Now().UTC() }
			// The coalescing goroutine writes after earlier reads, so reads take the store lock.
			read := func(id string) (int, store.SessionSubagent) {
				db.mu.Lock()
				defer db.mu.Unlock()
				return db.writes, db.rows[id]
			}
			launch := NativeSubagentEvent{
				WorkspaceID:        "ws",
				ParentTurnID:       "turn",
				ToolName:           "Agent",
				ProviderToolCallID: "known",
				Status:             "in_progress",
			}
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			id := subagentID("parent", "known")
			_, created := read(id)
			time.Sleep(time.Minute)
			for _, line := range []string{"Read main.go", "", "Edit main.go\nmore"} {
				nested := NativeSubagentEvent{WorkspaceID: "ws", ProviderToolCallID: "known", Progress: line}
				if err := s.OnNativeToolEvent(t.Context(), "parent", nested); err != nil {
					t.Fatal(err)
				}
			}
			synctest.Wait()
			if writes, _ := read(id); writes != 0 {
				t.Fatal("heartbeat wrote before the coalescing window", writes)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			writes, got := read(id)
			if writes != 1 || got.Progress != "Edit main.go" || got.Status != store.SubagentStatusRunning ||
				!got.UpdatedAt.After(created.UpdatedAt) {
				t.Fatal(writes, got)
			}
			launch.Status = "completed"
			if err := s.OnNativeToolEvent(t.Context(), "parent", launch); err != nil {
				t.Fatal(err)
			}
			nested := NativeSubagentEvent{WorkspaceID: "ws", ProviderToolCallID: "known", Progress: "late"}
			if err := s.OnNativeToolEvent(t.Context(), "parent", nested); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if writes, got := read(id); writes != 1 || got.Progress != "Edit main.go" {
				t.Fatal("terminal native row recorded heartbeat", writes, got)
			}
		})
	})
}

type faultySubagentAdmission struct {
	*subagentTestRuntime
	bad string
}

func (r faultySubagentAdmission) HasAdmission(ctx context.Context, row *store.SessionSubagent) (bool, error) {
	if row.ID == r.bad {
		return false, errors.New("corrupt child transcript")
	}
	return r.subagentTestRuntime.HasAdmission(ctx, row)
}

func TestSubagentRecoveryCorruptChild(t *testing.T) {
	t.Run("Should recover healthy children despite one corrupt transcript", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		bad := requireSubagent(t, s, subagentTestRequest())
		req := subagentTestRequest()
		req.IdempotencyKey = "healthy"
		healthy := requireSubagent(t, s, req)
		rows := []Subagent{bad, healthy}
		for index := range rows {
			row := &rows[index]
			snap := r.snapshots[*row.ChildSessionID]
			snap.Active = false
			r.snapshots[*row.ChildSessionID] = snap
		}
		s.runtime = faultySubagentAdmission{subagentTestRuntime: r, bad: bad.ID}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if db.rows[healthy.ID].Status != store.SubagentStatusCompleted ||
			db.rows[bad.ID].Status != store.SubagentStatusRunning {
			t.Fatal(db.rows)
		}
	})
	t.Run("Should keep a shutdown child pending until its checkout permits a restart", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		child := *row.ChildSessionID
		r.snapshots[child] = subagentSnapshot{
			Info: &Info{ID: child, State: StateStopped, StopReason: store.StopShutdown},
		}
		root := t.TempDir()
		filter := CheckpointResumeFilter{lookup: func(context.Context, string) (string, error) {
			return root, nil
		}}
		filter.blockCheckout(root, "other-session")
		if err := s.Recover(filter.WithContext(t.Context())); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Status != store.SubagentStatusRunning || r.snapshots[child].Info.State != StateStopped {
			t.Fatalf("blocked child = %+v, row = %+v", r.snapshots[child], db.rows[row.ID])
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if r.snapshots[child].Info.State != StateActive {
			t.Fatal("recovery did not resume the pending child")
		}
	})
	t.Run("Should interrupt an unresumable shutdown child without disposing its result", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		r.snapshots[*row.ChildSessionID] = subagentSnapshot{
			Info: &Info{ID: *row.ChildSessionID, State: StateStopped, StopReason: store.StopShutdown},
		}
		r.errorResume = errors.New("provider cannot resume")
		if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Status != store.SubagentStatusRunning {
			t.Fatal(db.rows[row.ID])
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if db.rows[row.ID].Status != store.SubagentStatusInterrupted ||
			db.rows[row.ID].Delivery != store.SubagentDeliveryClaimed {
			t.Fatal(db.rows[row.ID])
		}
	})
}

// N2: cancellation finalizes the row, then retires the child session before returning.
// Owner: service cancellation; canonical subagent service suite.
type cancelStopRuntime struct {
	*subagentTestRuntime
	onStop  func(context.Context, string)
	stopErr error
}

func (r cancelStopRuntime) Stop(ctx context.Context, id string) error {
	if r.onStop != nil {
		r.onStop(ctx, id)
	}
	if r.stopErr != nil {
		return r.stopErr
	}
	return r.subagentTestRuntime.Stop(ctx, id)
}

// cancelReadBarrier signals the first row read of a Cancel so a test can link
// the child while Cancel waits for the parent lock.
type cancelReadBarrier struct {
	store.SubagentStore
	read chan struct{}
	once *sync.Once
}

func (b cancelReadBarrier) GetSubagentByID(ctx context.Context, id string) (store.SessionSubagent, error) {
	row, err := b.SubagentStore.GetSubagentByID(ctx, id)
	b.once.Do(func() { close(b.read) })
	return row, err
}

// admitRaceStore runs onRead once, right after delegation's pre-admission
// row check, to land a cancel in the window before Admit.
type admitRaceStore struct {
	store.SubagentStore
	onRead func(store.SessionSubagent)
	once   *sync.Once
}

func (a admitRaceStore) GetSubagentByID(ctx context.Context, id string) (store.SessionSubagent, error) {
	row, err := a.SubagentStore.GetSubagentByID(ctx, id)
	a.once.Do(func() { a.onRead(row) })
	return row, err
}

func TestSubagentCancelLifetime(t *testing.T) {
	t.Run("Should not restart a child canceled between the admission check and Admit", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		s.store = admitRaceStore{SubagentStore: db, once: &sync.Once{}, onRead: func(row store.SessionSubagent) {
			canceled := db.rows[row.ID]
			canceled.Status, canceled.Delivery = store.SubagentStatusCanceled, store.SubagentDeliveryDisposed
			db.rows[row.ID] = canceled
			runtime.mu.Lock()
			runtime.stopped = append(runtime.stopped, *row.ChildSessionID)
			runtime.mu.Unlock()
		}}
		got, err := s.Delegate(t.Context(), subagentTestRequest())
		if err != nil || got.Status != store.SubagentStatusCanceled || len(runtime.admitted) != 0 {
			t.Fatal(got, err, runtime.admitted)
		}
	})
	t.Run("Should stop a child linked while cancel waits for the parent lock", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			child := *row.ChildSessionID
			reserved := db.rows[row.ID]
			reserved.Status, reserved.ChildSessionID = store.SubagentStatusQueued, nil
			db.rows[row.ID] = reserved
			read := make(chan struct{})
			s.store = cancelReadBarrier{SubagentStore: db, read: read, once: &sync.Once{}}
			unlock := s.lock("parent")
			done := make(chan error, 1)
			go func() {
				_, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
				done <- err
			}()
			<-read
			if _, err := db.LinkChild(t.Context(), row.ID, child, s.now()); err != nil {
				t.Fatal(err)
			}
			unlock()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if !slices.Contains(runtime.stopped, child) || db.rows[row.ID].Status != store.SubagentStatusCanceled {
				t.Fatal(runtime.stopped, db.rows[row.ID])
			}
		})
	})
	t.Run("Should stop the residual child of a row that settled while cancel waited", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			read := make(chan struct{})
			s.store = cancelReadBarrier{SubagentStore: db, read: read, once: &sync.Once{}}
			unlock := s.lock("parent")
			type cancelResult struct {
				out SubagentCancelOutcome
				err error
			}
			done := make(chan cancelResult, 1)
			go func() {
				out, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
				done <- cancelResult{out: out, err: err}
			}()
			<-read
			settled := db.rows[row.ID]
			settled.Status = store.SubagentStatusCompleted
			db.rows[row.ID] = settled
			unlock()
			result := <-done
			synctest.Wait()
			if result.err != nil {
				t.Fatal(result.err)
			}
			out := result.out
			if out.Status != store.SubagentStatusCompleted ||
				db.rows[row.ID].Delivery == store.SubagentDeliveryDisposed {
				t.Fatal(out, db.rows[row.ID])
			}
			if !slices.Contains(runtime.stopped, *row.ChildSessionID) {
				t.Fatal("residual child session was not stopped", runtime.stopped)
			}
		})
	})
	t.Run("Should stop the child with a bounded context that survives request cancellation", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		runtime.terminationBudget = 30 * time.Second
		var stopCtx context.Context
		var stopCtxErr error
		s.runtime = cancelStopRuntime{
			subagentTestRuntime: runtime,
			onStop: func(ctx context.Context, _ string) {
				stopCtx, stopCtxErr = ctx, ctx.Err()
				if got := db.rows[row.ID].Status; got != store.SubagentStatusCanceled {
					t.Errorf("row status at stop = %q, want canceled", got)
				}
			},
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		out, err := s.Cancel(ctx, SubagentActor{Kind: "operator"}, row.ID, "")
		if err != nil || out.Status != "cancel_requested" ||
			db.rows[row.ID].Status != store.SubagentStatusCanceled ||
			db.rows[row.ID].Delivery != store.SubagentDeliveryDisposed {
			t.Fatal(out, db.rows[row.ID], err)
		}
		if stopCtx == nil {
			t.Fatal("child session was not stopped")
		}
		if stopCtxErr != nil {
			t.Fatal("stop inherited request cancellation", stopCtxErr)
		}
		deadline, ok := stopCtx.Deadline()
		if !ok {
			t.Fatal("stop context has no deadline")
		}
		// A shorter bound would return before the cooperative ladder reaches
		// forced termination.
		if remaining := time.Until(deadline); remaining < 25*time.Second {
			t.Fatalf("stop deadline in %s, want the 30s termination budget", remaining)
		}
		if !slices.Contains(runtime.stopped, *row.ChildSessionID) {
			t.Fatal(runtime.stopped)
		}
	})
}

func TestSubagentCancelStopsChild(t *testing.T) {
	t.Run("Should stop settled bound children concurrently and spare a takeover", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		for _, id := range []string{"one", "two", "taken"} {
			db.rows[id] = store.SessionSubagent{
				ID:              id,
				WorkspaceID:     "ws",
				ParentSessionID: "parent",
				ChildSessionID:  &id,
				Origin:          store.SubagentOriginDelegated,
				Status:          store.SubagentStatusCompleted,
			}
			runtime.snapshots[id] = subagentSnapshot{
				Info: &Info{ID: id, WorkspaceID: "ws", State: StateActive, Lineage: &store.SessionLineage{
					Kind:             store.LineageKindSpawn,
					SpawnRole:        store.SubagentSpawnRole,
					ParentSessionID:  "parent",
					AutoStopOnParent: id != "taken",
				}},
			}
		}
		started := make(chan string, 3)
		release := make(chan struct{})
		var wg sync.WaitGroup
		s.launch = wg.Go
		defer func() {
			close(release)
			wg.Wait()
			if len(started) != 0 {
				t.Error("unexpected additional stop")
			}
		}()
		s.runtime = cancelStopRuntime{
			subagentTestRuntime: runtime,
			stopErr:             errors.New("child stop failed"),
			onStop: func(ctx context.Context, id string) {
				if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || id == "taken" {
					t.Errorf("invalid stop for %s: %v", id, ctx.Err())
				}
				started <- id
				select {
				case <-release:
				case <-ctx.Done():
					t.Error("stop was not concurrent")
				}
			},
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := s.OnParentStopped(ctx, "parent"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("missing concurrent child stop")
			}
		}
	})
	t.Run("Should retire a shared child even after the delegation context ends", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		s.runtime = cancelStopRuntime{subagentTestRuntime: runtime, onStop: func(ctx context.Context, _ string) {
			if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
				t.Errorf("stop context = %v", ctx)
			}
		}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		row := store.SessionSubagent{Status: store.SubagentStatusCanceled}
		if _, err := s.stopCanceledDelegation(
			ctx,
			&row,
			&row,
			"child",
		); err != nil ||
			!slices.Equal(runtime.stopped, []string{"child"}) {
			t.Fatal(err, runtime.stopped)
		}
	})
	for _, edge := range []string{"cancel", "parent stop"} {
		t.Run("Should freeze descendants through a terminal intermediary on "+edge, func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			root := requireSubagent(t, s, subagentTestRequest())
			terminal := db.rows[root.ID]
			terminal.ID, terminal.ParentSessionID = "terminal", *root.ChildSessionID
			terminal.ChildSessionID = new("terminal-session")
			terminal.Status = store.SubagentStatusCompleted
			terminal.SettledAt = new(s.now().Add(-time.Minute))
			terminal.Result = new("retained result")
			db.rows[terminal.ID] = terminal
			live := db.rows[root.ID]
			live.ID, live.ParentSessionID = "nested", *terminal.ChildSessionID
			live.ChildSessionID = new("nested-session")
			db.rows[live.ID] = live
			runtime.snapshots[*terminal.ChildSessionID] = subagentSnapshot{
				Info: &Info{ID: *terminal.ChildSessionID, State: StateStopped},
			}
			s.runtime = cancelStopRuntime{
				subagentTestRuntime: runtime,
				onStop: func(context.Context, string) {
					if got := db.rows[live.ID].Status; got != store.SubagentStatusCanceled {
						t.Errorf("descendant status at stop = %q, want canceled", got)
					}
				},
			}
			var err error
			if edge == "cancel" {
				_, err = s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, root.ID, "")
			} else {
				s.launch = func(task func()) { task() }
				err = s.OnParentStopped(t.Context(), *root.ChildSessionID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := db.rows[live.ID].Status; got != store.SubagentStatusCanceled {
				t.Fatalf("descendant status = %q, want canceled", got)
			}
			if got := db.rows[terminal.ID]; got.Status != terminal.Status ||
				got.Result == nil || *got.Result != *terminal.Result ||
				got.SettledAt == nil || !got.SettledAt.Equal(*terminal.SettledAt) {
				t.Fatalf("terminal result changed: %+v", got)
			}
		})
	}

	t.Run("Should stop the child session of a live subagent", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		child := *row.ChildSessionID
		out, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
		if err != nil || out.Status != "cancel_requested" ||
			db.rows[row.ID].Status != store.SubagentStatusCanceled {
			t.Fatal(out, err, db.rows[row.ID])
		}
		if !slices.Contains(runtime.stopped, child) {
			t.Fatalf("child session %s was not stopped: %v", child, runtime.stopped)
		}
		if snap := runtime.snapshots[child]; snap.Active || snap.Info == nil || snap.Info.State != StateStopped {
			t.Fatalf("child snapshot = %+v", snap)
		}
	})
	t.Run("Should accept a child session that is already retired", func(t *testing.T) {
		t.Parallel()
		for _, stopErr := range []error{ErrSessionNotActive, ErrSessionNotFound} {
			s, db, runtime := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			s.runtime = cancelStopRuntime{subagentTestRuntime: runtime, stopErr: stopErr}
			out, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
			if err != nil || out.Status != "cancel_requested" ||
				db.rows[row.ID].Status != store.SubagentStatusCanceled {
				t.Fatal(stopErr, out, err, db.rows[row.ID])
			}
		}
	})
	t.Run("Should stop the residual child of a terminal row", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settledAt := s.now().Add(-time.Minute)
		settled := db.rows[row.ID]
		settled.Status, settled.SettledAt = store.SubagentStatusCompleted, &settledAt
		db.rows[row.ID] = settled
		out, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
		if err != nil || out.Status != store.SubagentStatusCompleted {
			t.Fatal(out, err)
		}
		if !slices.Contains(runtime.stopped, *row.ChildSessionID) {
			t.Fatalf("residual child session was not stopped: %v", runtime.stopped)
		}
		if got := db.rows[row.ID]; got.Status != store.SubagentStatusCompleted ||
			got.SettledAt == nil || !got.SettledAt.Equal(settledAt) {
			t.Fatalf("terminal row changed by cancel: %+v", got)
		}
	})
	t.Run("Should stop the child when descendant cleanup fails", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		descendant := db.rows[row.ID]
		descendant.ID = "grandchild"
		descendant.ParentSessionID = *row.ChildSessionID
		descendant.ChildSessionID = new("grandchild-session")
		db.rows[descendant.ID] = descendant
		cleanupErr := errors.New("descendant cleanup unavailable")
		db.finalizeErrIDs = map[string]error{"grandchild": cleanupErr}
		var stoppedIDs []string
		s.launch = func(task func()) { task() }
		s.runtime = cancelStopRuntime{
			subagentTestRuntime: runtime,
			onStop:              func(_ context.Context, id string) { stoppedIDs = append(stoppedIDs, id) },
		}

		out, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "")
		if !errors.Is(err, cleanupErr) || out.Status != "cancel_requested" {
			t.Fatalf("Cancel() = %+v, %v; want the cleanup error surfaced", out, err)
		}
		if !slices.Contains(stoppedIDs, *row.ChildSessionID) {
			t.Fatalf("child stop was not attempted after a cleanup error: %v", stoppedIDs)
		}
	})
}

// N3/N6: pending steering is retriable after interruption and tracking ends with the wake.
// Owner: service delivery; extends the canonical steer-batch invariant.
func TestSubagentPendingSteerInterruption(t *testing.T) {
	t.Run("Should retain steering until the last batch member is disposed", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		settleTestChild(t, s, runtime, &row)
		wake := *db.rows[row.ID].WakeMessageID
		other := db.rows[row.ID]
		other.ID = "other-member"
		db.rows[other.ID] = other
		s.steerTurns = map[string]string{wake: "turn"}
		for _, id := range []string{row.ID, other.ID} {
			if err := s.dispose(
				t.Context(),
				store.SubagentDisposeFilter{ParentSessionID: "parent", IDs: []string{id}},
			); err != nil {
				t.Fatal(err)
			}
			_, tracked := s.steerTurns[wake]
			if tracked != (id == row.ID) {
				t.Fatal("steering tracking must follow remaining claimed members", id, tracked)
			}
		}
	})
	for _, edge := range []string{"interrupt", "stop", "cancel-wake", "injected", "fallback"} {
		t.Run("Should release pending steer tracking on "+edge, func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			snap := runtime.snapshots["parent"]
			snap.CanSteer = true
			runtime.snapshots["parent"] = snap
			runtime.steer = acp.SteerResult{Attempt: acp.SteerAttemptPendingInjection}
			row := requireSubagent(t, s, subagentTestRequest())
			settleTestChild(t, s, runtime, &row)
			wake := *db.rows[row.ID].WakeMessageID
			if len(s.steerTurns) != 1 {
				t.Fatal(s.steerTurns)
			}
			var err error
			switch edge {
			case "interrupt":
				err = s.OnParentTurnInterrupted(t.Context(), "parent", "turn")
			case "stop":
				err = s.OnParentStopped(t.Context(), "parent")
			case "cancel-wake":
				err = s.OnWakeCanceled(t.Context(), "parent", wake)
			case "injected":
				err = s.OnSteerOutcome(t.Context(), "parent", wake, true)
			case "fallback":
				err = s.OnSteerOutcome(t.Context(), "parent", wake, false)
			}
			if err != nil || len(s.steerTurns) != 0 {
				t.Fatal(s.steerTurns, err)
			}
			if edge == "interrupt" {
				if db.rows[row.ID].Delivery != store.SubagentDeliveryPending || len(runtime.queues) != 0 {
					t.Fatal(db.rows, runtime.queues)
				}
				snap.Active = false
				runtime.snapshots["parent"] = snap
				if err := s.OnParentTurnSettled(t.Context(), "parent", "turn"); err != nil {
					t.Fatal(err)
				}
				current := db.rows[row.ID]
				if current.Delivery != store.SubagentDeliveryClaimed || current.WakeMessageID == nil ||
					*current.WakeMessageID == wake ||
					len(runtime.queues) != 1 {
					t.Fatal(current, runtime.queues)
				}
			}
		})
	}
}

// Invariant: isolated delegation owns one retained checkout and compensates only unadmitted work.
// Owner: session subagent service; canonical delegate, recovery and lifecycle suite (UT-020–037).
func TestSubagentIsolatedWorktree(t *testing.T) {
	t.Parallel()
	t.Run("Should validate isolation and include it in replay identity UT-025", func(t *testing.T) {
		t.Parallel()
		for _, input := range []SubagentRequest{{Isolation: "copy"}, {Isolation: "shared", BaseRef: "main"}} {
			input.Task = "work"
			input.Caller.ToolCallID = "call"
			_, err := normalizeSubagentRequest(input)
			if !errors.Is(err, ErrSubagentInvalidRequest) {
				t.Fatalf("validation = %v", err)
			}
			if input.Isolation == "copy" && err.Error() != "isolation must be shared or worktree." {
				t.Fatal(err)
			}
			if input.BaseRef != "" && err.Error() != `base_ref requires isolation "worktree".` {
				t.Fatal(err)
			}
		}
		req := subagentTestRequest()
		req.Isolation = "worktree"
		req.BaseRef = "  "
		got, err := normalizeSubagentRequest(req)
		if err != nil || got.BaseRef != "" {
			t.Fatal(got, err)
		}
	})
	t.Run(
		"Should provision once bind the child and include delivery instructions UT-020 UT-023 UT-024 UT-027",
		func(t *testing.T) {
			t.Parallel()
			s, db, r := newSubagentTestService(t)
			w := &subagentWorktreeStub{
				worktree: SubagentWorktree{ID: "wt-a", Branch: "run/a", BaseRef: "origin/main", BaseSHA: "sha"},
			}
			s.worktrees = w
			req := subagentTestRequest()
			req.Isolation = "worktree"
			req.BaseRef = "origin/main"
			row := requireSubagent(t, s, req)
			again := requireSubagent(t, s, req)
			if row.ID != again.ID || len(w.requests) != 1 || w.requests[0].SubagentID != row.ID ||
				w.requests[0].BaseRef != "origin/main" {
				t.Fatal(row, again, w.requests)
			}
			if r.spawned[0].IsolatedWorktreeID != "wt-a" || r.spawned[0].Subagent.WorktreeID != "wt-a" {
				t.Fatal(r.spawned)
			}
			if !strings.HasPrefix(r.admitted[row.ID], "[You are working in an isolated worktree on branch run/a") ||
				!strings.Contains(r.admitted[row.ID], "based on origin/main.") ||
				!strings.Contains(r.admitted[row.ID], "compozy worktree deliver") {
				t.Fatal(r.admitted)
			}
			persisted, err := db.GetSubagentByID(t.Context(), row.ID)
			if err != nil || persisted.WorktreeState().BaseSHA != "sha" {
				t.Fatal(persisted, err)
			}
			req.BaseRef = "other"
			if _, err := s.Delegate(t.Context(), req); !errors.Is(err, ErrSubagentInvalidRequest) {
				t.Fatal(err)
			}
		},
	)
	t.Run("Should pass the omitted base and describe the resolved caller SHA UT-020 UT-023", func(t *testing.T) {
		t.Parallel()
		s, _, runtime := newSubagentTestService(t)
		wt := &subagentWorktreeStub{
			worktree: SubagentWorktree{ID: "wt", Branch: "run/default", BaseRef: "caller-sha", BaseSHA: "caller-sha"},
		}
		s.worktrees = wt
		req := subagentTestRequest()
		req.Isolation = "worktree"
		row := requireSubagent(t, s, req)
		if len(wt.requests) != 1 || wt.requests[0].BaseRef != "" ||
			!strings.Contains(runtime.admitted[row.ID], "based on caller-sha.") {
			t.Fatal(wt.requests, runtime.admitted)
		}
	})
	t.Run("Should leave shared delegates on the inherited checkout UT-022", func(t *testing.T) {
		t.Parallel()
		s, _, r := newSubagentTestService(t)
		w := &subagentWorktreeStub{}
		s.worktrees = w
		row := requireSubagent(t, s, subagentTestRequest())
		if row.Isolation != "shared" || len(w.requests) != 0 || r.spawned[0].IsolatedWorktreeID != "" {
			t.Fatal(row, w.requests, r.spawned)
		}
	})
	t.Run("Should remove a failed provision reservation UT-028", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		w := &subagentWorktreeStub{provisionErr: &ErrSubagentIsolationFailed{Cause: "base_ref_not_found"}}
		s.worktrees = w
		req := subagentTestRequest()
		req.Isolation = "worktree"
		_, err := s.Delegate(t.Context(), req)
		detail, ok := errors.AsType[*SubagentError](err)
		if !ok || detail.Code != "isolation_failed" || len(db.rows) != 0 || w.rollbacks != 0 {
			t.Fatal(err, db.rows, w.rollbacks)
		}
	})
	for _, retain := range []bool{false, true} {
		name := "Should rollback spawn failure UT-029"
		if retain {
			name = "Should retain changed checkout during rollback UT-030"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, db, r := newSubagentTestService(t)
			w := &subagentWorktreeStub{worktree: SubagentWorktree{ID: "wt", BaseSHA: "sha"}, retained: retain}
			s.worktrees = w
			r.spawnErr = testSubagentError()
			req := subagentTestRequest()
			req.Isolation = "worktree"
			if _, err := s.Delegate(t.Context(), req); !errors.Is(err, r.spawnErr) {
				t.Fatal(err)
			}
			row, err := db.GetSubagentByID(t.Context(), subagentID("parent", "call"))
			if err != nil || row.Status != "failed" || row.WorktreeState().Cleanup != "done" {
				t.Fatal(row, err)
			}
			if retain && (w.rollbacks != 0 || row.Error == nil || !strings.Contains(*row.Error, "worktree_retained")) {
				t.Fatal(row, w.rollbacks)
			}
			if !retain && w.rollbacks != 1 {
				t.Fatal(w.rollbacks)
			}
		})
	}
	t.Run("Should recover the exact unlinked spawn identity and retry cleanup UT-030", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		w := &subagentWorktreeStub{
			worktree:      SubagentWorktree{ID: "wt", BaseSHA: "sha"},
			errorRollback: testSubagentError(),
		}
		s.worktrees = w
		req, err := normalizeSubagentRequest(subagentTestRequest())
		if err != nil {
			t.Fatal(err)
		}
		req.Isolation = "worktree"
		row, _, err := s.store.ReserveSubagent(t.Context(), s.delegationRow(req, SubagentTarget{}, 0, "fingerprint"))
		if err != nil {
			t.Fatal(err)
		}
		w.lookupErr = testSubagentError()
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		pending, err := db.GetSubagentByID(t.Context(), row.ID)
		if err != nil || pending.WorktreeState().Cleanup != "pending" {
			t.Fatal(pending, err)
		}
		w.lookupErr = nil
		child := subagentChildSessionID(row.ParentSessionID, row.ID)
		r.snapshots[child] = subagentSnapshot{
			Info:   &Info{ID: child, WorkspaceID: "ws", State: StateActive},
			Active: true,
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		current, err := db.GetSubagentByID(t.Context(), row.ID)
		if err != nil || current.WorktreeState().ID != "wt" || current.WorktreeState().Cleanup != "pending" {
			t.Fatal(current, err)
		}
		if !slices.Contains(r.stopped, child) {
			t.Fatalf("recovery did not stop spawn identity %s: %v", child, r.stopped)
		}
		w.errorRollback = nil
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		current, err = db.GetSubagentByID(t.Context(), row.ID)
		if err != nil || current.WorktreeState().Cleanup != "done" {
			t.Fatal(current, err)
		}
	})
	t.Run("Should persist settlement facts without removing admitted checkout UT-031 UT-035", func(t *testing.T) {
		t.Parallel()
		s, db, r := newSubagentTestService(t)
		w := &subagentWorktreeStub{
			worktree: SubagentWorktree{ID: "wt", Branch: "run/a", BaseSHA: "sha"},
			facts: SubagentWorktreeFacts{
				HeadSHA:      "head",
				CommitsAhead: new(1),
				DirtyFiles:   new(0),
				PRStatus:     "unknown",
			},
		}
		s.worktrees = w
		req := subagentTestRequest()
		req.Isolation = "worktree"
		row := requireSubagent(t, s, req)
		settleTestChild(t, s, r, &row)
		current, err := db.GetSubagentByID(t.Context(), row.ID)
		if err != nil || current.WorktreeState().Facts.PRStatus != "unknown" ||
			current.WorktreeState().Facts.CommitsAhead == nil ||
			*current.WorktreeState().Facts.CommitsAhead != 1 ||
			w.rollbacks != 0 {
			t.Fatal(current, err, w.rollbacks)
		}
	})
	t.Run("Should release the parent lock while observing git and forge UT-037", func(t *testing.T) {
		t.Parallel()
		s, _, r := newSubagentTestService(t)
		entered, release := make(chan struct{}), make(chan struct{})
		w := &subagentWorktreeStub{worktree: SubagentWorktree{ID: "wt"}, observe: func() { close(entered); <-release }}
		s.worktrees = w
		req := subagentTestRequest()
		req.Isolation = "worktree"
		row := requireSubagent(t, s, req)
		siblingReq := subagentTestRequest()
		siblingReq.Caller.ToolCallID = "sibling"
		sibling := requireSubagent(t, s, siblingReq)
		r.mu.Lock()
		snap := r.snapshots[*row.ChildSessionID]
		snap.Active = false
		r.snapshots[*row.ChildSessionID] = snap
		r.mu.Unlock()
		done := make(chan error, 1)
		go func() { done <- s.OnChildSettled(t.Context(), *row.ChildSessionID) }()
		<-entered
		acquired := make(chan error, 1)
		go func() { _, err := s.Status(t.Context(), req.Caller, sibling.ID); acquired <- err }()
		select {
		case err := <-acquired:
			if err != nil {
				close(release)
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			close(release)
			t.Fatal("observer held parent lock")
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

// Invariant: only unadmitted children are stopped and compensated at boot; durable admission wins.
// Owner: subagent service recovery; canonical suite (UT-030).
func TestSubagentIsolationRecoveryMatrix(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"reserved", "unassociated", "associated", "linked-reserved", "dispatch_committed", "indeterminate", "admitted", "admitted-no-worktree"} {
		t.Run("Should recover "+state, func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			wt := &subagentWorktreeStub{}
			s.worktrees = wt
			req, err := normalizeSubagentRequest(subagentTestRequest())
			if err != nil {
				t.Fatal(err)
			}
			req.Isolation = "worktree"
			row, _, err := s.store.ReserveSubagent(
				t.Context(),
				s.delegationRow(req, SubagentTarget{}, 0, "fingerprint"),
			)
			if err != nil {
				t.Fatal(err)
			}
			if state != "reserved" && state != "admitted-no-worktree" {
				wt.worktree = SubagentWorktree{ID: "wt", BaseSHA: "base"}
			}
			if state != "reserved" && state != "unassociated" {
				associateSubagentWorktree(&row, wt.worktree)
				if err := db.AssociateSubagentWorktree(t.Context(), &row); err != nil {
					t.Fatal(err)
				}
			}
			linked := state == "linked-reserved" || state == "dispatch_committed" || state == "indeterminate" ||
				(state == "admitted" || state == "admitted-no-worktree")
			if linked {
				child := subagentChildSessionID(row.ParentSessionID, row.ID)
				runtime.snapshots[child] = subagentSnapshot{
					Info:   &Info{ID: child, WorkspaceID: "ws", State: StateActive},
					Active: true,
				}
				row, err = db.LinkChild(t.Context(), row.ID, child, time.Now())
				if err != nil {
					t.Fatal(err)
				}
			}
			db.committedAdmission = state == "dispatch_committed" || state == "indeterminate"
			if state == "admitted" || state == "admitted-no-worktree" {
				runtime.admitted[row.ID] = "task"
			}
			if err := s.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetSubagentByID(t.Context(), row.ID)
			if err != nil {
				t.Fatal(err)
			}
			retain := db.committedAdmission || (state == "admitted" || state == "admitted-no-worktree")
			if got.WorktreeState().Cleanup != "done" {
				t.Fatal("cleanup not completed", got)
			}
			if retain {
				if wt.rollbacks != 0 || len(runtime.stopped) != 0 || got.Status != store.SubagentStatusRunning {
					t.Fatal(got, wt.rollbacks, runtime.stopped)
				}
			} else {
				if got.Status != store.SubagentStatusFailed {
					t.Fatal(got)
				}
				if state != "reserved" && wt.rollbacks != 1 {
					t.Fatal(wt.rollbacks)
				}
				if linked && !slices.Contains(runtime.stopped, *row.ChildSessionID) {
					t.Fatal(runtime.stopped)
				}
			}
		})
	}
}

// Invariant: all settled outcomes and stop cascades preserve admitted worktrees and snapshot facts.
// Owner: subagent lifecycle; canonical suite (UT-031, UT-035).
func TestSubagentIsolationRetention(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"completed", "failed", "canceled", "cascade", "deleted", "deleted recovery"} {
		t.Run("Should retain checkout after "+outcome, func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			s.launch = func(run func()) { run() }
			wt := &subagentWorktreeStub{
				worktree: SubagentWorktree{ID: "wt", Branch: "first-branch"},
				facts:    SubagentWorktreeFacts{PRStatus: "none"},
			}
			s.worktrees = wt
			hook := &subagentRecordingHook{}
			s.settled = hook
			req := subagentTestRequest()
			req.Isolation = "worktree"
			row := requireSubagent(t, s, req)
			wantHooks := 1
			switch outcome {
			case "deleted", "deleted recovery":
				if err := runtime.Stop(t.Context(), *row.ChildSessionID); err != nil {
					t.Fatal(err)
				}
				before := db.rows[row.ID]
				if outcome == "deleted" {
					observed := s.observeSettledWorktree(t.Context(), &before)
					before = *observed
				}
				current := db.rows[row.ID]
				current.Status = store.SubagentStatusInterrupted
				current.ChildActivity = store.SubagentChildActivityStopped
				current.ChildSessionID = nil
				current.Delivery = store.SubagentDeliveryPending
				db.rows[row.ID] = current
				if outcome == "deleted" {
					if err := s.onChildSessionDeleted(t.Context(), &before); err != nil {
						t.Fatal(err)
					}
				} else {
					wantHooks = 0 // Recovery does not replay best-effort settled hooks.
					// Both rows must carry facts before the shared parent wake is composed.
					second := current
					second.ID += "-second"
					second.Title = "Second deleted child"
					checkout := current.WorktreeState()
					checkout.ID, checkout.Branch = "wt-second", "second-branch"
					second.Worktree = &checkout
					db.rows[second.ID] = second
					parent := runtime.snapshots["parent"]
					parent.Active = false
					runtime.snapshots["parent"] = parent
					if err := s.Recover(t.Context()); err != nil {
						t.Fatal(err)
					}
					secondRow := db.rows[second.ID]
					if len(runtime.queues) != 1 || secondRow.WorktreeState().Facts.PRStatus != "none" {
						t.Fatalf("batched recovery lost checkout facts: %+v, %+v", runtime.queues, secondRow)
					}
					for _, text := range runtime.queues {
						if !strings.Contains(text, "first-branch") || !strings.Contains(text, "second-branch") ||
							strings.Contains(text, "PR status unknown") {
							t.Fatalf("wake composed before all checkout facts were saved: %s", text)
						}
					}
				}
			case "failed":
				runtime.turnErrors[*row.ChildSessionID] = "failed turn"
				settleTestChild(t, s, runtime, &row)
			case "completed":
				settleTestChild(t, s, runtime, &row)
			case "canceled":
				if _, err := s.Cancel(t.Context(), SubagentActor{Kind: "operator"}, row.ID, "cancel"); err != nil {
					t.Fatal(err)
				}
				if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
					t.Fatal(err)
				}
			case "cascade":
				s.launch = func(task func()) { task() }
				if err := s.OnParentStopped(t.Context(), "parent"); err != nil {
					t.Fatal(err)
				}
				if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
					t.Fatal(err)
				}
			}
			got, err := db.GetSubagentByID(t.Context(), row.ID)
			if err != nil || wt.rollbacks != 0 || got.WorktreeState().ID != "wt" ||
				got.WorktreeState().Facts.PRStatus != "none" {
				t.Fatal(got, err, wt.rollbacks)
			}
			// The once-only settled hook carries the final worktree facts, including after a cancel.
			if rows := hook.recorded(); len(rows) != wantHooks ||
				(wantHooks > 0 && rows[0].WorktreeState().Facts.PRStatus != "none") {
				t.Fatalf("settled hooks = %d %+v, want %d carrying final facts", len(rows), rows, wantHooks)
			}
		})
	}
}

type subagentRecordingHook struct {
	mu   sync.Mutex
	rows []store.SessionSubagent
}

func (h *subagentRecordingHook) DispatchSubagentSettled(_ context.Context, row *store.SessionSubagent) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.rows = append(h.rows, *row)
	return nil
}

func (h *subagentRecordingHook) recorded() []store.SessionSubagent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.rows)
}

// Invariant: a shared delegation keeps the idempotency fingerprint it had before isolation existed, so a
// retry of a pre-upgrade delegation replays its original result; worktree requests hash their isolation.
// Owner: session subagent delegate suite (review: old delegation retries).
func TestSubagentFingerprintCompatibility(t *testing.T) {
	t.Parallel()
	type legacyRequest struct {
		Caller         SubagentCaller
		Task           string
		Title          string
		Role           string
		Target         SubagentTarget
		Mode           string
		Timeout        time.Duration
		IdempotencyKey string
		PermissionMode compozyconfig.PermissionMode
		Narrowing      *SubagentPermissionNarrowing
	}
	base := SubagentRequest{
		Task: "review billing", Title: "Review", Role: "general", Mode: SubagentModeAsync,
		IdempotencyKey: "key-1", Target: SubagentTarget{Agent: "claude"},
	}
	t.Run("Should hash a shared request exactly as before isolation", func(t *testing.T) {
		t.Parallel()
		shared := base
		shared.Isolation = subagentIsolationShared
		got, err := subagentFingerprint(shared)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(struct {
			legacyRequest
			Timeout int64
		}{
			Task: base.Task, Title: base.Title, Role: base.Role, Target: base.Target, Mode: base.Mode,
			IdempotencyKey: base.IdempotencyKey,
		}, json.Deterministic(true), json.FormatNilSliceAsNull(true))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(payload)
		if want := hex.EncodeToString(sum[:]); got != want {
			t.Fatalf("shared fingerprint = %s, want the pre-isolation %s", got, want)
		}
	})
	t.Run("Should distinguish worktree requests by isolation and base", func(t *testing.T) {
		t.Parallel()
		shared, err := subagentFingerprint(base)
		if err != nil {
			t.Fatal(err)
		}
		isolated := base
		isolated.Isolation = SubagentIsolationWorktree
		worktree, err := subagentFingerprint(isolated)
		if err != nil {
			t.Fatal(err)
		}
		isolated.BaseRef = "origin/main"
		based, err := subagentFingerprint(isolated)
		if err != nil {
			t.Fatal(err)
		}
		if shared == worktree || worktree == based {
			t.Fatalf("fingerprints shared=%s worktree=%s based=%s must differ", shared, worktree, based)
		}
	})
	t.Run("Should omit empty runtime_policy as byte-identical legacy JSON", func(t *testing.T) {
		t.Parallel()
		raw, err := json.Marshal(
			SubagentTarget{Agent: "claude"},
			json.Deterministic(true),
			json.FormatNilSliceAsNull(true),
		)
		if err != nil {
			t.Fatal(err)
		}
		const wantLiteral = `{"Agent":"claude","Provider":"","Model":"","ReasoningEffort":"","Speed":"","ACPOptions":null}`
		if string(raw) != wantLiteral {
			t.Fatalf("marshaled target = %s, want %s", raw, wantLiteral)
		}
		emptyPolicy, err := subagentFingerprint(base)
		if err != nil {
			t.Fatal(err)
		}
		explicitInherit := base
		explicitInherit.Target.RuntimePolicy = RuntimePolicyInherit
		inheritPolicy, err := subagentFingerprint(explicitInherit)
		if err != nil {
			t.Fatal(err)
		}
		if emptyPolicy == inheritPolicy {
			t.Fatalf("explicit inherit must remain distinct from omitted policy")
		}
	})
	t.Run("Should ignore observe-only labels", func(t *testing.T) {
		t.Parallel()
		without, err := subagentFingerprint(base)
		if err != nil {
			t.Fatal(err)
		}
		with := base
		with.Labels = map[string]string{"team": "runtime"}
		got, err := subagentFingerprint(with)
		if err != nil || got != without {
			t.Fatalf("fingerprint = %q, %v; want %q", got, err, without)
		}
	})
}

func TestSubagentCapabilitiesOmitDisabledProviders(t *testing.T) {
	t.Parallel()

	t.Run("Should omit disabled providers from capabilities", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		setHarnessProviderEnabled(t, h, "codex", false)
		runtime := managerSubagentRuntime{h.manager}
		parent := &Info{WorkspaceID: h.workspaceID, AgentName: "coder", Provider: "claude"}
		_, options, err := runtime.Capabilities(t.Context(), parent)
		if err != nil {
			t.Fatalf("Capabilities() error = %v", err)
		}
		for _, option := range options {
			if option.Provider == "codex" {
				t.Fatalf("Capabilities() listed disabled codex: %#v", option)
			}
		}
	})

	t.Run("Should refuse a disabled target with provider_disabled before probing it", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.cfg.Providers["absent"] = compozyconfig.ProviderConfig{
			Command: "compozy-test-nonexistent-provider", AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
		}
		setHarnessProviderEnabled(t, h, "absent", false)
		setHarnessProviderEnabled(t, h, "codex", false)
		runtime := managerSubagentRuntime{h.manager}
		parent := &Info{WorkspaceID: h.workspaceID, AgentName: "coder", Provider: "claude"}
		for _, provider := range []string{"codex", "absent"} {
			_, err := runtime.Resolve(t.Context(), parent, SubagentTarget{Provider: provider})
			detail, ok := errors.AsType[*SubagentError](err)
			if !ok || detail.Code != "provider_disabled" || !errors.Is(err, compozyconfig.ErrProviderDisabled) {
				t.Fatalf("Resolve(%s) error = %v, want a provider_disabled subagent error", provider, err)
			}
		}
	})

	t.Run("Should expose resolved model, reasoning_effort, and speed per agent in capabilities", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		workspace.Config.Providers["codex"] = compozyconfig.ProviderConfig{
			Command: "go", AuthMode: compozyconfig.ProviderAuthModeNone,
			Models: compozyconfig.ProviderModelsConfig{Default: "gpt-default"},
		}
		workspace.Agents = []compozyconfig.AgentDef{
			{
				Name:            "reviewer",
				Provider:        "codex",
				Model:           "gpt-review",
				ReasoningEffort: "high",
				AgentRuntimeDefaults: &compozyconfig.AgentRuntimeDefaults{
					Speed: "fast",
				},
				Prompt: "Review.",
			},
		}
		h.resolver.upsert(&workspace)
		runtime := managerSubagentRuntime{h.manager}
		agents, _, err := runtime.Capabilities(
			t.Context(),
			&Info{WorkspaceID: h.workspaceID, AgentName: "reviewer", Provider: "codex"},
		)
		if err != nil {
			t.Fatalf("Capabilities() error = %v", err)
		}
		if len(agents) != 1 || agents[0].Provider != "codex" || agents[0].Model != "gpt-review" ||
			agents[0].ReasoningEffort != "high" || agents[0].Speed != "fast" {
			t.Fatalf("agents = %+v", agents)
		}
	})
}

func TestSideSubagentDelegation(t *testing.T) {
	t.Parallel()
	t.Run("Should keep delegation within the active side turn and wake only the side", func(t *testing.T) {
		t.Parallel()
		s, db, runtime := newSubagentTestService(t)
		parent := runtime.snapshots["parent"]
		parent.Info.Lineage = &store.SessionLineage{
			Kind:            store.LineageKindSide,
			ParentSessionID: "main",
			RootSessionID:   "main",
			SpawnDepth:      1,
			PermissionPolicy: store.FreezePermissionPolicy(
				store.SessionPermissionPolicy{Tools: []string{"read"}, ToolsMode: store.PermissionList},
			),
		}
		req := subagentTestRequest()
		req.PermissionMode = compozyconfig.PermissionModeApproveAll
		if _, err := s.Delegate(t.Context(), req); !errors.Is(err, ErrSpawnPermissionDenied) {
			t.Fatalf("side permission escalation = %v", err)
		}
		row := requireSubagent(t, s, subagentTestRequest())
		if len(runtime.spawned) != 1 || row.ChildSessionID == nil {
			t.Fatalf("side delegation = %+v, spawns = %d", row, len(runtime.spawned))
		}
		spawn := runtime.spawned[0]
		if spawn.ParentSessionID != parent.Info.ID || spawn.SpawnRole != store.SubagentSpawnRole ||
			spawn.Permissions != compozyconfig.PermissionModeApproveReads || spawn.NotifyCreator ||
			!slices.Equal(spawn.PermissionPolicy.Tools, parent.Info.Lineage.PermissionPolicy.Thaw().Tools) {
			t.Fatalf("side spawn = %+v", spawn)
		}
		parent.Active = false
		runtime.snapshots["parent"] = parent
		if err := s.OnParentTurnSettled(t.Context(), parent.Info.ID, parent.TurnID); err != nil {
			t.Fatal(err)
		}
		if len(runtime.stopped) != 0 || db.rows[row.ID].Status != store.SubagentStatusRunning {
			t.Fatalf("side turn canceled its child = %+v", db.rows[row.ID])
		}
		runtime.results[*row.ChildSessionID] = "review complete"
		settleTestChild(t, s, runtime, &row)
		if len(db.wakes) != 1 || len(runtime.queues) != 1 {
			t.Fatalf("wakes = %+v, queue = %+v", db.wakes, runtime.queues)
		}
		for _, wake := range db.wakes {
			if wake.ParentSessionID != parent.Info.ID {
				t.Fatalf("wake target = %q", wake.ParentSessionID)
			}
		}
	})

	t.Run(
		"Should retire nested live delegates even if their last settlement recorded stopped activity",
		func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			runtime.snapshots["parent"].Info.Lineage = &store.SessionLineage{
				Kind:            store.LineageKindSide,
				ParentSessionID: "main",
			}
			parent := "parent"
			for _, id := range []string{"first", "nested"} {
				db.rows[id] = store.SessionSubagent{
					ID:              id,
					WorkspaceID:     "ws",
					ParentSessionID: parent,
					ChildSessionID:  &id,
					Origin:          store.SubagentOriginDelegated,
					Status:          store.SubagentStatusCompleted,
					ChildActivity:   store.SubagentChildActivityStopped,
				}
				runtime.snapshots[id] = subagentSnapshot{Info: &Info{
					ID:          id,
					WorkspaceID: "ws",
					State:       StateActive,
					Lineage: &store.SessionLineage{
						Kind:            store.LineageKindSpawn,
						SpawnRole:       store.SubagentSpawnRole,
						ParentSessionID: parent,
					},
				}}
				parent = id
			}
			s.launch = func(task func()) { task() }
			if err := s.OnParentStopped(t.Context(), "parent"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(runtime.stopped, []string{"nested", "first"}) {
				t.Fatalf("stopped = %v", runtime.stopped)
			}
		},
	)

	for _, failed := range []string{"child", "parent"} {
		t.Run("Should isolate a failed "+failed+" snapshot and still stop a verified sibling", func(t *testing.T) {
			t.Parallel()
			s, db, runtime := newSubagentTestService(t)
			runtime.snapshots["parent"].Info.Lineage = &store.SessionLineage{
				Kind:            store.LineageKindSide,
				ParentSessionID: "main",
			}
			for _, id := range []string{"child", "sibling"} {
				db.rows[id] = store.SessionSubagent{
					ID:              id,
					WorkspaceID:     "ws",
					ParentSessionID: "parent",
					ChildSessionID:  &id,
					Origin:          store.SubagentOriginDelegated,
					Status:          store.SubagentStatusCompleted,
				}
				runtime.snapshots[id] = subagentSnapshot{Info: &Info{
					ID:          id,
					WorkspaceID: "ws",
					State:       StateActive,
					Lineage: &store.SessionLineage{
						Kind:            store.LineageKindSpawn,
						SpawnRole:       store.SubagentSpawnRole,
						ParentSessionID: "parent",
					},
				}}
			}
			failure := errors.New("cannot read queued inputs")
			var once sync.Once
			runtime.afterSnapshot = func(snapshot subagentSnapshot) error {
				var err error
				if snapshot.Info.ID == failed {
					once.Do(func() { err = failure })
				}
				return err
			}
			s.launch = func(task func()) { task() }
			err := s.OnParentStopped(t.Context(), "parent")
			if err != nil || !slices.Equal(runtime.stopped, []string{"sibling"}) {
				t.Fatalf("stop = %v, %v", runtime.stopped, err)
			}
		})
	}
	t.Run("Should publish side changes when a delegate needs attention and when it settles", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "attention")
		events, cancel, err := h.manager.SubscribeSessionCatalogEvents(ctx, CatalogScope{
			ReadScope: store.ReadScope{ProfileID: side.ProfileID}, WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		s, _, runtime := newSubagentTestService(t)
		parent := runtime.snapshots["parent"]
		parent.Info.ID, parent.Info.WorkspaceID, parent.Info.ProfileID = side.ID, h.workspaceID, side.ProfileID
		parent.Info.Lineage = side.Info().Lineage
		runtime.snapshots[side.ID] = parent
		runtime.publishParent = managerSubagentRuntime{m: h.manager}.PublishParent
		requireSideEvent := func() {
			t.Helper()
			count := len(events)
			if count == 0 {
				t.Fatal("missing side event")
			}
			for range count {
				event := <-events
				if event.Name != CatalogEventNameSide || event.SessionID != main.ID || event.SideSessionID != side.ID {
					t.Fatalf("side event = %+v", event)
				}
			}
		}
		req := subagentTestRequest()
		req.Caller.SessionID, req.Caller.WorkspaceID = side.ID, h.workspaceID
		row := requireSubagent(t, s, req)
		requireSideEvent()
		child := runtime.snapshots[*row.ChildSessionID].Info
		child.WorkspaceID, child.ProfileID = h.workspaceID, side.ProfileID
		child.Lineage = &store.SessionLineage{
			Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole, ParentSessionID: side.ID,
		}
		for _, pending := range []bool{true, false} {
			child.PendingPermission = pending
			if err := s.OnChildSettled(ctx, child.ID); err != nil {
				t.Fatal(err)
			}
			requireSideEvent()
		}
		settleTestChild(t, s, runtime, &row)
		requireSideEvent()
		s.launch = func(task func()) { task() }
		if err := s.OnParentStopped(ctx, side.ID); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(runtime.stopped, []string{child.ID}) || len(runtime.queues) != 0 {
			t.Fatalf("stopped = %v, pending wakes = %v", runtime.stopped, runtime.queues)
		}
	})

	t.Run("Should admit only subagent spawns and refuse adoption under a side", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "delegate")
		ctx := t.Context()
		other := h.newDeriveSource(t)
		if _, err := h.manager.AdoptSession(
			ctx,
			h.workspaceID,
			other.ID,
			side.ID,
		); !errors.Is(
			err,
			ErrSideFixedParent,
		) {
			t.Fatalf("adoption = %v", err)
		}
		stream := make(chan acp.AgentEvent)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
		out, err := h.manager.Prompt(ctx, side.ID, "delegate")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { close(stream); collectEvents(t, out) }()
		if _, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID: side.ID, AgentName: "coder", TTL: time.Minute,
		}); !errors.Is(err, ErrSideSpawnUnsupported) {
			t.Fatalf("worker spawn = %v", err)
		}
		opts := subagentSpawnOptions(&store.SessionSubagent{
			ID: "review", Title: "Review", ParentSessionID: side.ID, ParentTurnID: side.CurrentTurnID(),
			Role: "general", Isolation: subagentIsolationShared,
		}, SubagentTarget{Agent: "coder"}, "", store.SessionPermissionPolicy{})
		child, err := h.manager.Spawn(ctx, &opts)
		if err != nil {
			t.Fatal(err)
		}
		info := child.Info()
		if info.WorkspaceID != side.WorkspaceID || info.ProfileID != side.ProfileID ||
			!isSubagentLineage(info.Lineage) || info.Lineage.Kind != store.LineageKindSpawn ||
			info.Lineage.ParentSessionID != side.ID || info.Lineage.RootSessionID != source.ID {
			t.Fatalf("side child = %+v", info)
		}
	})
}

func TestSideBoundaryAtStartup(t *testing.T) {
	t.Parallel()
	t.Run("Should derive side instructions from lineage without changing the creation profile", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		side := h.openSide(t, h.newDeriveSource(t), "boundary")
		meta := side.Meta()
		if meta.CreationProfile == nil ||
			!strings.Contains(meta.CreationProfile.PromptOverlay, "compozy__subagent_delegate") {
			t.Fatal("new side lacks delegation instructions")
		}
		ws, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for _, stored := range []string{sideBoundary, sideBoundaryV2} {
			profile := *meta.CreationProfile
			profile.PromptOverlay = stored + "\n\nPreserve this policy."
			meta.CreationProfile = &profile
			before, err := profile.Ref()
			if err != nil {
				t.Fatal(err)
			}
			for _, kind := range []store.LineageKind{store.LineageKindSide, store.LineageKindRoot} {
				meta.Lineage = &store.SessionLineage{Kind: kind}
				spec, err := sessionStartSpecFromMeta(&meta, &ws, ws.RootDir)
				if err != nil {
					t.Fatal(err)
				}
				want := "Preserve this policy."
				if kind == store.LineageKindSide {
					want = sideBoundaryV2 + "\n\n" + want
				}
				if spec.promptOverlay != want {
					t.Fatalf("overlay for %q = %q", kind, spec.promptOverlay)
				}
				after, err := meta.CreationProfile.Ref()
				if err != nil || after != before || spec.creationProfile.PromptOverlay != profile.PromptOverlay {
					t.Fatalf("creation profile changed at startup = %s, %v", after, err)
				}
			}
		}
	})
}

type journalOwnedSubagents struct{ store.SubagentStore }

func (journalOwnedSubagents) SourceDelegations(context.Context) ([]store.SourceDelegation, error) {
	return []store.SourceDelegation{
		{SubagentID: "remote", Attached: 1, Phase: "running"},
		{SubagentID: "uncertain", Attached: 1, Phase: "starting"},
		{SubagentID: "orphan", Attached: 0, Phase: "admitting"},
		{SubagentID: "fallback", Attached: 0, Phase: "admitting"},
	}, nil
}
func (journalOwnedSubagents) TargetDelegations(context.Context) ([]store.TargetDelegation, error) {
	return []store.TargetDelegation{{SessionID: "owned", Phase: "starting"}}, nil
}
func (journalOwnedSubagents) ListOrphanSubagentSessions(context.Context) ([]string, error) {
	return []string{"owned"}, nil
}

func TestRemoteJournalRecovery(t *testing.T) {
	t.Parallel()
	s, db, _ := newSubagentTestService(t)
	s.store = journalOwnedSubagents{db}
	s.worktrees = &subagentWorktreeStub{}
	local := orphanedDelegationRow()
	local.ID = "fallback"
	local.Isolation = SubagentIsolationWorktree
	local.Status = store.SubagentStatusQueued
	local.CreatedAt = s.now().Add(-time.Minute)
	local.StartedAt = nil
	local.PlacementJSON = `{"reason":"all_full"}`
	db.rows[local.ID] = local
	for _, id := range []string{"remote", "uncertain", "orphan"} {
		row := orphanedDelegationRow()
		row.ID = id
		if id == "uncertain" {
			row.Status = store.SubagentStatusQueued
			row.StartedAt = nil
			row.RemoteJSON = `{"start":"unknown"}`
		}
		db.rows[id] = row
	}
	if err := s.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := db.rows[local.ID]; got.Status != store.SubagentStatusFailed || got.SettledAt == nil ||
		got.RemoteJSON != "" {
		t.Fatalf("UT-050: detached wait did not settle locally: %+v", got)
	}
	if db.rows["remote"].Status != store.SubagentStatusRunning ||
		db.rows["uncertain"].Status != store.SubagentStatusQueued ||
		db.rows["orphan"].Status != store.SubagentStatusFailed {
		t.Fatal("UT-018: local recovery crossed a journal boundary")
	}
}

func TestRemoteSlotWait(t *testing.T) {
	t.Parallel()
	s, db, _ := newSubagentTestService(t)
	row := orphanedDelegationRow()
	row.WakePolicy = store.SubagentWakePolicySettledOnly
	row.RemoteJSON = `{"waiting_for":"slot"}`
	db.rows[row.ID] = row
	current, err := s.wait(t.Context(), &row, time.Minute)
	if err != nil || current.WaitTimedOut || current.WakePolicy != store.SubagentWakePolicyAlways {
		t.Fatalf("remote wait: %+v %v", current, err)
	}
}

func TestRemoteTerminalDelivery(t *testing.T) {
	t.Parallel()
	s, db, _ := newSubagentTestService(t)
	row := orphanedDelegationRow()
	row.Status = store.SubagentStatusInterrupted
	row.RemoteJSON = `{"connection":"removed"}`
	now := time.Now().UTC()
	row.SettledAt = &now
	row.CreatedAt = now.Add(-time.Minute)
	db.rows[row.ID] = row
	old := row
	old.CreatedAt = now.Add(-time.Hour)
	s.RemoteChanged(t.Context(), &old)
	if len(db.wakes) != 0 {
		t.Fatal("late reply woke a replacement")
	}
	s.RemoteChanged(t.Context(), &row)
	if len(db.wakes) != 1 || db.rows[row.ID].WakeMessageID == nil {
		t.Fatal("UT-019: missing wake after removal")
	}
}

type failFirstRosterRead struct {
	store.SubagentStore
	failed bool
}

func (db *failFirstRosterRead) GetSubagentByID(ctx context.Context, id string) (store.SessionSubagent, error) {
	if !db.failed {
		db.failed = true
		return store.SessionSubagent{}, context.DeadlineExceeded
	}
	return db.SubagentStore.GetSubagentByID(ctx, id)
}

func TestRemoteResultDelivery(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"idle", "waiting", "disposed", "replaced"} {
		t.Run("Should retry one failed terminal read with the parent "+scenario+" (R16)", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, db, runtime := newSubagentTestService(t)
				s.store = &failFirstRosterRead{SubagentStore: db}
				hook := &subagentRecordingHook{}
				s.settled = hook
				parent := runtime.snapshots["parent"]
				parent.Active = scenario == "waiting"
				runtime.snapshots["parent"] = parent
				row := orphanedDelegationRow()
				row.Status = store.SubagentStatusCompleted
				row.RemoteJSON = `{"start":"confirmed"}`
				row.Result = new("answer")
				row.SettledAt = new(time.Now().UTC())
				if parent.Active {
					row.WakePolicy = store.SubagentWakePolicySettledOnly
				}
				db.rows[row.ID] = row
				s.RemoteChanged(t.Context(), &row)
				synctest.Wait()
				// The retry goroutine still runs, so the store lock orders this access with its reads and writes.
				db.mu.Lock()
				wakes := len(db.wakes)
				db.mu.Unlock()
				if wakes != 0 || len(hook.recorded()) != 0 {
					t.Fatal("published before reconciling the row")
				}
				wantWakes, wantHooks := 0, 1
				switch scenario {
				case "idle":
					wantWakes = 1
				case "disposed":
					row.Delivery = store.SubagentDeliveryDisposed
				case "replaced":
					row.SettledAt = new(row.SettledAt.Add(time.Second))
					row.Delivery = store.SubagentDeliveryAcknowledged
					wantHooks = 0
				}
				db.mu.Lock()
				db.rows[row.ID] = row
				db.mu.Unlock()
				time.Sleep(3 * s.recoveryRetryDelay)
				synctest.Wait()
				if len(db.wakes) != wantWakes || len(hook.recorded()) != wantHooks || len(s.wakeRetries) != 0 {
					t.Fatalf("wakes %d, hooks %d, retries %d", len(db.wakes), len(hook.recorded()), len(s.wakeRetries))
				}
			})
		})
	}
	t.Run("Should acknowledge a synchronous result before the turn ends (UT-048)", func(t *testing.T) {
		t.Parallel()
		s, db, _ := newSubagentTestService(t)
		row := orphanedDelegationRow()
		row.Status = store.SubagentStatusCompleted
		row.RemoteJSON = `{"start":"confirmed"}`
		row.Result = new("answer")
		row.SettledAt = new(time.Now().UTC())
		row.WakePolicy = store.SubagentWakePolicySettledOnly
		db.rows[row.ID] = row
		s.RemoteChanged(t.Context(), &row)
		got, err := s.wait(t.Context(), &row, time.Minute)
		if err != nil || got.Delivery != store.SubagentDeliveryAcknowledged || len(db.wakes) != 0 {
			t.Fatalf("delivery %q, wakes %d: %v", got.Delivery, len(db.wakes), err)
		}
	})
	t.Run("Should release both parents when the remote children wait for a slot (IT-018)", func(t *testing.T) {
		t.Parallel()
		type peer struct {
			m   *Manager
			s   *subagentService
			db  *memorySubagents
			rt  *subagentTestRuntime
			end func()
		}
		var peers [2]peer
		for i := range peers {
			p := &peers[i]
			p.m = &Manager{now: time.Now, agentLimit: newAgentLimit(1), sessions: map[string]*Session{
				"parent": {ID: "parent", State: StateActive, currentTurnID: "turn"},
			}}
			p.s, p.db, p.rt = newSubagentTestService(t)
			p.end = p.m.TrackSlotWait("parent")
		}
		for i := range peers {
			p, target := &peers[i], peers[1-i].m
			_, _, err := target.TryDelegationSlot(t.Context(), "computer:peer", "", 1)
			if _, limited := errors.AsType[*AgentLimitError](err); !limited {
				t.Fatalf("expected the remote hard limit: %v", err)
			}
			row := orphanedDelegationRow()
			row.WakePolicy = store.SubagentWakePolicySettledOnly
			row.RemoteJSON = `{"waiting_for":"slot"}`
			p.db.rows[row.ID] = row
			got, err := p.s.wait(t.Context(), &row, time.Second)
			if err != nil || got.WaitTimedOut || got.WakePolicy != store.SubagentWakePolicyAlways {
				t.Fatalf("wait: %v", err)
			}
			p.end()
		}
		for i := range peers {
			p := &peers[i]
			p.m.sessions["parent"].currentTurnID = ""
			snapshot := p.rt.snapshots["parent"]
			snapshot.Active = false
			p.rt.snapshots["parent"] = snapshot
		}
		for i := range peers {
			s, db := peers[i].s, peers[i].db
			target := peers[1-i].m
			_, release, err := target.TryDelegationSlot(t.Context(), "computer:peer", "", 1)
			if err != nil {
				t.Fatal(err)
			}
			if target.AgentSlotAvailable() {
				t.Fatal("the child did not occupy the slot")
			}
			release()
			row := db.rows["orphan"]
			row.Status = store.SubagentStatusCompleted
			row.SettledAt = new(time.Now().UTC())
			row.RemoteJSON = `{"start":"confirmed"}`
			db.rows[row.ID] = row
			s.RemoteChanged(t.Context(), &row)
			s.RemoteUpdated(t.Context(), &row)
			if len(db.wakes) != 1 {
				t.Fatalf("wakes %d", len(db.wakes))
			}
		}
	})
}

func TestRemotePriorReplay(t *testing.T) {
	t.Parallel()
	s, db, _ := newSubagentTestService(t)
	prior := orphanedDelegationRow()
	prior.RemoteJSON = `{"checkout":"/repo","code_return":{"state":"returned","head_sha":"abc123",` +
		`"ref":"refs/compozy/subagents/orphan"}}`
	prior.Worktree = &store.SubagentWorktreeState{Branch: "wrong-branch"}
	db.rows[prior.ID] = prior
	req := subagentTestRequest()
	req.PriorSubagentID = prior.ID
	req.Isolation = SubagentIsolationWorktree
	original := req
	fp, _, found, err := s.priorReplay(t.Context(), &req, "next")
	if err != nil || found || req.BaseRef != "abc123" {
		t.Fatalf("UT-056: base %q: %v", req.BaseRef, err)
	}
	db.rows["next"] = store.SessionSubagent{ID: "next", WorkspaceID: prior.WorkspaceID, RequestFingerprint: fp}
	delete(db.rows, prior.ID)
	if _, _, found, err := s.priorReplay(t.Context(), &original, "next"); err != nil || !found {
		t.Fatalf("replay: %v", err)
	}
	prior.RemoteJSON = `{"code_return":{"state":"failed"}}`
	db.rows[prior.ID] = prior
	if err := s.resolvePriorDelegation(t.Context(), &original); !errors.Is(err, ErrPriorCodeNotReturned) {
		t.Fatalf("missing code: %v", err)
	}
	original.BaseRef = "explicit"
	if err := s.resolvePriorDelegation(t.Context(), &original); err != nil || original.BaseRef != "explicit" {
		t.Fatalf("override: %v", err)
	}
}

func TestRemoteChildInteraction(t *testing.T) {
	t.Parallel()
	active := &Info{State: StateActive}
	steps := []struct {
		info               *Info
		quota, descendants bool
		waiting            string
	}{
		{&Info{State: StateActive, PendingPermission: true}, false, false, "approval"},
		{active, false, false, ""},
		{&Info{State: StateActive, PendingClarifyCount: 1}, false, false, "question"},
		{active, false, false, ""},
		{active, true, false, "quota"},
		{active, false, true, "subagents"},
		{&Info{State: StateActive, EndedEarlyTurnID: "interrupted"}, false, false, ""},
		{&Info{State: StateStopped, PendingPermissionCount: 1}, false, false, ""},
	}
	for _, step := range steps {
		snapshot := subagentSnapshot{Info: step.info, WaitingForQuota: step.quota}
		got := remoteWaitState(&snapshot, step.descendants)
		if got.WaitingFor != step.waiting || (got.Status == store.SubagentStatusWaiting) != (step.waiting != "") {
			t.Fatalf("IT-026, UT-048: got %+v, want %q", got, step.waiting)
		}
	}
}

func TestRemoteRefRecovery(t *testing.T) {
	t.Parallel()
	const id = "sub-0123456789abcdef"
	const ref = "refs/compozy/subagents/" + id
	root, home := t.TempDir(), t.TempDir()
	runner, err := worktree.NewRealGitRunner(10 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string { return runMoveRecoveryGit(t, runner, root, args...) }
	git("init", "-b", "main")
	git(
		"-c",
		"user.name=Tester",
		"-c",
		"user.email=test@example.test",
		"-c",
		"commit.gpgsign=false",
		"commit",
		"--allow-empty",
		"-m",
		"returned",
	)
	head := git("rev-parse", "HEAD")
	service := worktree.NewService(
		nil,
		runner,
		worktree.WithWorkspaceResolver(moveRecoveryResolver{worktree.Workspace{ID: "ws", Root: root}}),
	)
	t.Cleanup(service.Close)
	t.Run(
		"Should keep the prior commit until the queued worktree exists and sweep abandoned pins UT-056",
		func(t *testing.T) {
			ctx := t.Context()
			const pins = "refs/compozy/delegations/"
			head := git(
				"-c",
				"user.name=Tester",
				"-c",
				"user.email=test@example.test",
				"commit-tree",
				"HEAD^{tree}",
				"-p",
				"HEAD",
				"-m",
				"remote-only",
			)
			s, db, _ := newSubagentTestService(t)
			trees := WithSubagentFiles(home, func() *worktree.Service { return service })
			trees(s)
			req := subagentTestRequest()
			req.Isolation, req.PriorSubagentID = SubagentIsolationWorktree, id
			prior := orphanedDelegationRow()
			prior.ID = id
			prior.RemoteJSON = fmt.Sprintf(
				`{"checkout":"/gone","code_return":{"state":"returned","head_sha":%q,"ref":%q}}`,
				head,
				ref,
			)
			db.rows[id] = prior
			git("update-ref", ref, head)
			if err := s.resolvePriorDelegation(ctx, &req); err != nil {
				t.Fatal(err)
			}
			release, err := s.pinPrior(ctx, &req, "default", "next")
			if err != nil {
				t.Fatal(err)
			}
			finish := s.trackFlight("next")
			defer finish()
			delete(db.rows, id)
			if err := removeRemoteRef(ctx, service, "ws", "default", id, head); err != nil {
				t.Fatal(err)
			}
			s.sweepUnownedFiles(ctx, nil)
			if git("for-each-ref", "--format=%(objectname)", pins) != head || git("for-each-ref", ref) != "" {
				t.Fatal("the queued start lost its independent pin")
			}
			child := t.TempDir()
			git("worktree", "add", "--detach", child, req.BaseRef)
			release()
			finish()
			if git("for-each-ref", pins) != "" || runMoveRecoveryGit(t, runner, child, "rev-parse", "HEAD") != head {
				t.Fatal("the worktree must own the commit after start")
			}
			if _, err := s.pinPrior(ctx, &req, "default", "abandoned"); err != nil {
				t.Fatal(err)
			}
			restarted, _, _ := newSubagentTestService(t)
			trees(restarted)
			if err := restarted.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(filepath.Join(home, "subagents"))
			if err != nil || len(entries) != 0 || git("for-each-ref", pins) != "" {
				t.Fatalf("orphaned pin: %v %v", entries, err)
			}
		},
	)
	t.Run("Should remove abandoned prior folders with a missing marker or project root", func(t *testing.T) {
		home := t.TempDir()
		root := filepath.Join(home, "missing")
		trees := worktree.NewService(
			nil,
			runner,
			worktree.WithWorkspaceResolver(moveRecoveryResolver{worktree.Workspace{ID: "ws", Root: root}}),
		)
		t.Cleanup(trees.Close)
		s, _, _ := newSubagentTestService(t)
		WithSubagentFiles(home, func() *worktree.Service { return trees })(s)
		owner := priorOwner{Workspace: "ws", Profile: "default", Parent: "parent", ID: "next"}
		raw, err := json.Marshal(owner)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeRefOwner(s.files.root, priorPrefix+"gone", priorMarker, raw); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(s.files.root, priorPrefix+"empty"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(s.files.root)
		if err != nil || len(entries) != 0 {
			t.Fatalf("orphaned folders: %v %v", entries, err)
		}
	})
	t.Run("Should remove the ref from the project after the parent worktree disappears", func(t *testing.T) {
		child := t.TempDir()
		git("worktree", "add", "--detach", child, head)
		runMoveRecoveryGit(t, runner, child, "update-ref", ref, head)
		git("worktree", "remove", child)
		if err := removeRemoteRef(t.Context(), service, "ws", "default", id, head); err != nil {
			t.Fatal(err)
		}
		if git("for-each-ref", "--format=%(refname)", ref) != "" {
			t.Fatal("orphaned return ref")
		}
	})
	t.Run("Should retry a parent cascade after restart without the original row or journal", func(t *testing.T) {
		if err := TrackRemoteRef(home, id, "ws", "default", head); err != nil {
			t.Fatal(err)
		}
		git("update-ref", ref, head)
		path := filepath.Join(home, "subagents", id, "files")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		s, _, _ := newSubagentTestService(t)
		WithSubagentFiles(home, func() *worktree.Service { return nil })(s)
		if err := s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil || git("rev-parse", ref) != head {
			t.Fatalf("lost cleanup record: %v", err)
		}
		restarted, _, _ := newSubagentTestService(t)
		WithSubagentFiles(home, func() *worktree.Service { return service })(restarted)
		if err := restarted.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(
			filepath.Dir(path),
		); !errors.Is(err, os.ErrNotExist) ||
			git("for-each-ref", "--format=%(refname)", ref) != "" {
			t.Fatalf("orphaned ref or files: %v", err)
		}
	})
}
