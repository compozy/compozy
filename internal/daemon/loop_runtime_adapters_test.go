package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/gate"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolruntime"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

func TestLoopCreationProfile(t *testing.T) {
	t.Parallel()

	t.Run("Should retain profile ownership in the immutable creation identity", func(t *testing.T) {
		t.Parallel()

		profile := profileFromPolicyResolution(
			new(session.CreateOpts{ProfileID: "profile-marketing", CWD: "/workspace"}),
			&loopSessionPolicyResolution{
				workspace: workspacepkg.ResolvedWorkspace{Workspace: workspacepkg.Workspace{ID: "workspace-1"}},
				agent: compozyconfig.ResolvedAgent{
					Name: "reviewer", Provider: "codex", Model: "gpt-5", Permissions: "workspace-write",
				},
			},
		)
		if profile.ProfileID != "profile-marketing" {
			t.Fatalf("profileFromPolicyResolution().ProfileID = %q, want profile-marketing", profile.ProfileID)
		}
		if _, err := profile.Ref(); err != nil {
			t.Fatalf("profileFromPolicyResolution().Ref() error = %v", err)
		}
	})
}

func TestLoopCancellationSessionControllerShouldTreatMissingSessionsAsStopped(t *testing.T) {
	t.Parallel()

	operationErr := errors.New("session operation failed")
	tests := []struct {
		name    string
		err     error
		wantErr error
	}{
		{
			name: "Should accept a missing session as already stopped",
			err:  fmt.Errorf("missing prompt session: %w", session.ErrSessionNotFound),
		},
		{
			name: "Should accept an inactive session as already stopped",
			err:  fmt.Errorf("inactive prompt session: %w", session.ErrSessionNotActive),
		},
		{
			name:    "Should propagate process stop failures",
			err:     operationErr,
			wantErr: operationErr,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sessions := &loopActionBinderSessionManager{stopErr: test.err}
			controller := loopCancellationSessionController{sessions: sessions}
			err := controller.StopLoopSession(t.Context(), "sess-cancel", "operator request")
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("session cancellation error = %v, want %v", err, test.wantErr)
			}

			sessions.mu.Lock()
			defer sessions.mu.Unlock()
			if !slices.Equal(sessions.stopIDs, []string{"sess-cancel"}) {
				t.Fatalf("StopWithCause session ids = %#v, want one exact session", sessions.stopIDs)
			}
			if !slices.Equal(sessions.stopCauses, []session.StopCause{session.CauseUserRequested}) {
				t.Fatalf("StopWithCause causes = %#v, want user requested", sessions.stopCauses)
			}
			if !slices.Equal(sessions.stopDetails, []string{"operator request"}) {
				t.Fatalf("StopWithCause details = %#v, want exact operator detail", sessions.stopDetails)
			}
		})
	}
}

func TestLoopActionToolWorkspaceRootResolverShouldRequireReadyWorktrees(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve a ready worktree in the requested workspace", func(t *testing.T) {
		t.Parallel()

		worktrees := &recordingTaskBridgeWorktrees{getItem: &worktreepkg.Worktree{
			ID: "wt-ready", WorkspaceID: "ws-loop", Path: "/worktrees/ready", State: worktreepkg.StateReady,
		}}
		resolver := &loopActionToolWorkspaceRootResolver{worktrees: worktrees}

		root, release, err := resolver.AcquireActionToolWorkspaceRoot(
			t.Context(),
			looppkg.ActionToolWorkspaceRootRequest{
				WorkspaceID: "ws-loop",
				Environment: dsl.EnvironmentSpec{Mode: dsl.EnvironmentWorktree, WorktreeRef: "ready-ref"},
			},
		)
		if err != nil {
			t.Fatalf("AcquireActionToolWorkspaceRoot() error = %v", err)
		}
		t.Cleanup(release)
		if got, want := root, "/worktrees/ready"; got != want {
			t.Fatalf("AcquireActionToolWorkspaceRoot() = %q, want %q", got, want)
		}
		if len(worktrees.usageCalls) != 1 || worktrees.usageCalls[0] != (taskBridgeWorktreeUsageCall{
			workspaceID: "ws-loop", ref: "ready-ref",
		}) {
			t.Fatalf("AcquireUsage() calls = %#v, want workspace-scoped ready-ref", worktrees.usageCalls)
		}
		release()
		if worktrees.usageReleases != 1 {
			t.Fatalf("usage releases = %d, want 1", worktrees.usageReleases)
		}
	})

	t.Run("Should preserve typed missing and non-ready worktree errors", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name      string
			worktrees *recordingTaskBridgeWorktrees
			wantErr   error
		}{
			{
				name:      "Should preserve a missing worktree lookup error",
				worktrees: &recordingTaskBridgeWorktrees{getErr: worktreepkg.ErrNotFound},
				wantErr:   worktreepkg.ErrNotFound,
			},
			{
				name: "Should reject a worktree that is not ready",
				worktrees: &recordingTaskBridgeWorktrees{getItem: &worktreepkg.Worktree{
					ID: "wt-pending", WorkspaceID: "ws-loop", State: worktreepkg.StatePending,
				}},
				wantErr: worktreepkg.ErrNotReady,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				resolver := &loopActionToolWorkspaceRootResolver{worktrees: tt.worktrees}
				_, _, err := resolver.AcquireActionToolWorkspaceRoot(
					t.Context(),
					looppkg.ActionToolWorkspaceRootRequest{
						WorkspaceID: "ws-loop",
						Environment: dsl.EnvironmentSpec{
							Mode: dsl.EnvironmentWorktree, WorktreeRef: "pending-ref",
						},
					},
				)
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("AcquireActionToolWorkspaceRoot() error = %v, want %v", err, tt.wantErr)
				}
			})
		}
	})
}

func TestLoopActionSessionBinderShouldApplyPolicyGate(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the run-agent binding without a queued input owner", func(t *testing.T) {
		t.Parallel()
		var runID string
		sessions := loopPromptResultSessionManager{
			events:   []acp.AgentEvent{{Text: "done"}},
			onPrompt: func(ctx context.Context) { runID = session.ManagedRunID(ctx) },
		}
		binder := loopActionSessionBinder{sessions: sessions}
		binding := looppkg.ActionSessionBinding{SessionID: "sess-loop", LoopRunID: "loop-run"}
		_, err := binder.PromptActionSession(t.Context(), binding, looppkg.ActionPromptRequest{Message: "Open a tab"})
		if err != nil || runID != string(binding.LoopRunID) {
			t.Fatalf("PromptActionSession() Loop = %q, %v", runID, err)
		}
	})

	t.Run("Should bind run-agent sessions with workspace policy and allowed tools", func(t *testing.T) {
		t.Parallel()

		allowedTools := []string{
			string(toolspkg.ToolIDLoopStatus),
			string(toolspkg.ToolIDLoopRun),
		}
		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name:        "task-worker",
			Provider:    "mock",
			Prompt:      "Handle the loop node.",
			Tools:       append([]string(nil), allowedTools...),
			Permissions: string(compozyconfig.PermissionModeDenyAll),
		}})
		sessions := &loopActionBinderSessionManager{sessionID: "sess-loop-policy"}

		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		binding, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID:  looppkg.WorkspaceID("ws-loop"),
			LoopRunID:    looppkg.RunID("loop-run-policy"),
			Agent:        "task-worker",
			Handle:       "execute_task",
			AllowedTools: []string{allowedTools[1], allowedTools[0], allowedTools[0]},
			Runtime: &looppkg.RuntimeSpec{
				Provider: "codex", Model: "gpt-5.6-terra", Reasoning: "high",
				ACPOptions: []looppkg.ACPOptionSelection{{ID: "thinking", BoolValue: new(true)}},
			},
			ContractBlock: "Follow the loop contract.",

			ProvenanceParentSessionID: "sess-orchestrator",
		})
		if err != nil {
			t.Fatalf("BindActionSession() error = %v", err)
		}
		if got, want := binding.SessionID, "sess-loop-policy"; got != want {
			t.Fatalf("binding.SessionID = %q, want %q", got, want)
		}
		createCall := sessions.singleCreateCall(t)

		if got, want := createCall.Permissions, compozyconfig.PermissionModeDenyAll; got != want {
			t.Fatalf("CreateOpts.Permissions = %q, want %q", got, want)
		}
		if got := createCall.RuntimeMode; got != "" {
			t.Fatalf("CreateOpts.RuntimeMode = %q, want normal action runtime", got)
		}
		if got, want := createCall.Workspace, "ws-loop"; got != want {
			t.Fatalf("CreateOpts.Workspace = %q, want %q", got, want)
		}
		if len(createCall.ACPOptions) != 1 || createCall.ACPOptions[0].ID != "thinking" ||
			createCall.ACPOptions[0].BoolValue == nil || !*createCall.ACPOptions[0].BoolValue {
			t.Fatalf("CreateOpts.ACPOptions = %#v, want thinking=true", createCall.ACPOptions)
		}

		if createCall.ProvenanceParentSessionID != "" {
			t.Fatalf(
				"ephemeral CreateOpts.ProvenanceParentSessionID = %q, want empty",
				createCall.ProvenanceParentSessionID,
			)
		}
		wantAllowed := []string{
			string(toolspkg.ToolIDLoopRun),
			string(toolspkg.ToolIDLoopStatus),
		}
		if !slices.Equal(createCall.AllowedToolsOverride, wantAllowed) {
			t.Fatalf(
				"CreateOpts.AllowedToolsOverride = %#v, want %#v",
				createCall.AllowedToolsOverride,
				wantAllowed,
			)
		}
		wantDenied := loopActionTerminalTools()
		if !slices.Equal(createCall.DeniedToolsOverride, wantDenied) {
			t.Fatalf(
				"CreateOpts.DeniedToolsOverride = %#v, want %#v",
				createCall.DeniedToolsOverride,
				wantDenied,
			)
		}
		if createCall.Provider != "codex" || createCall.Model != "gpt-5.6-terra" ||
			createCall.ReasoningEffort != "high" {
			t.Fatalf("CreateOpts runtime = %#v, want codex/gpt-5.6-terra@high", createCall)
		}
		if binding.AppliedRuntime.Provider != createCall.Provider ||
			binding.AppliedRuntime.Model != createCall.Model ||
			binding.AppliedRuntime.Reasoning != createCall.ReasoningEffort {
			t.Fatalf(
				"binding AppliedRuntime = %#v, want final CreateOpts runtime",
				binding.AppliedRuntime,
			)
		}
		if len(binding.AppliedRuntime.ACPOptions) != 1 ||
			binding.AppliedRuntime.ACPOptions[0].ID != "thinking" ||
			binding.AppliedRuntime.ACPOptions[0].BoolValue == nil ||
			!*binding.AppliedRuntime.ACPOptions[0].BoolValue {
			t.Fatalf(
				"binding AppliedRuntime ACPOptions = %#v, want thinking=true",
				binding.AppliedRuntime.ACPOptions,
			)
		}
	})

	t.Run("Should carry provenance in run-owned managed creation options", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name: "task-worker", Provider: "mock", Prompt: "Handle the Goal node.",
		}})
		binder := &loopActionSessionBinder{policyGate: &loopSessionPolicyGate{
			workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
			},
		}}
		_, opts, _, err := binder.resolveRunOwnedBindingProfile(
			t.Context(),
			looppkg.ActionSessionBindRequest{
				ProfileID: store.DefaultProfileID, WorkspaceID: "ws-loop",
				LoopRunID: "loop-run-goal", Agent: "task-worker",
				ProvenanceParentSessionID: "sess-orchestrator",
			},
			goalpkg.SessionBinding{},
			false,
		)
		if err != nil {
			t.Fatalf("resolveRunOwnedBindingProfile() error = %v", err)
		}
		if opts.ProvenanceParentSessionID != "sess-orchestrator" {
			t.Fatalf(
				"CreateOpts.ProvenanceParentSessionID = %q, want sess-orchestrator",
				opts.ProvenanceParentSessionID,
			)
		}
	})

	t.Run("Should report agent runtime when engine runtime is empty", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name: "task-worker", Provider: "mock", Model: "agent-model", Prompt: "Handle the loop node.",
		}})
		sessions := &loopActionBinderSessionManager{sessionID: "sess-loop-agent-runtime"}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				profileNames: loopProfileNameResolverStub{"profile-marketing": "marketing"},
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		binding, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: "ws-loop", Agent: "task-worker", Handle: "execute_task",
		})
		if err != nil {
			t.Fatalf("BindActionSession() error = %v", err)
		}
		if binding.AppliedRuntime.Provider != "mock" || binding.AppliedRuntime.Model != "agent-model" {
			t.Fatalf("AppliedRuntime = %#v, want agent runtime", binding.AppliedRuntime)
		}
	})

	t.Run("Should materialize one worktree for each per-run action instance", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name: "task-worker", Provider: "mock", Prompt: "Handle the loop node.",
		}})
		sessions := &loopActionBinderSessionManager{sessionID: "sess-loop-worktree"}
		worktrees := &recordingTaskBridgeWorktrees{
			materializeFn: func(workspaceID string, request worktreepkg.RunWorktreeRequest) (*worktreepkg.Worktree, error) {
				item := int(request.RunID[len(request.RunID)-1] - '0')
				return &worktreepkg.Worktree{
					ID:          fmt.Sprintf("wt-loop-action-%d", item),
					WorkspaceID: workspaceID,
					Path:        fmt.Sprintf("/worktrees/loop-action-%d", item),
					Origin:      worktreepkg.OriginPerRun,
					RunID:       request.RunID,
					State:       worktreepkg.StateReady,
				}, nil
			},
		}
		binder := &loopActionSessionBinder{
			sessions:  sessions,
			worktrees: worktrees,
			policyGate: &loopSessionPolicyGate{
				profileNames: loopProfileNameResolverStub{"profile-marketing": "marketing"},
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		for itemIndex := range 3 {
			_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
				ProfileID:   "profile-marketing",
				WorkspaceID: "ws-loop",
				LoopRunID:   "loop-run-worktree",
				Generation:  2,
				NodeID:      "review",
				ItemIndex:   itemIndex,
				Agent:       "task-worker",
				Handle:      "review",
				Environment: &dsl.EnvironmentSpec{Mode: dsl.EnvironmentPerRun},
			})
			if err != nil {
				t.Fatalf("BindActionSession(item=%d) error = %v", itemIndex, err)
			}
		}
		if got, want := len(worktrees.materializeCalls), 3; got != want {
			t.Fatalf("MaterializeForRun() calls = %d, want %d", got, want)
		}
		for itemIndex, call := range worktrees.materializeCalls {
			wantRunID := fmt.Sprintf("loop:loop-run-worktree:2:review:%d", itemIndex)
			if call.workspaceID != "ws-loop" || call.request.RunID != wantRunID ||
				call.request.ProfileID != "profile-marketing" {
				t.Fatalf("MaterializeForRun() call[%d] = %#v, want %s", itemIndex, call, wantRunID)
			}
		}
		createCalls := sessions.allCreateCalls()
		if len(createCalls) != 3 {
			t.Fatalf("Create call count = %d, want 3", len(createCalls))
		}
		for itemIndex, createCall := range createCalls {
			wantWorktree := fmt.Sprintf("wt-loop-action-%d", itemIndex)
			wantPath := fmt.Sprintf("/worktrees/loop-action-%d", itemIndex)
			if createCall.Worktree != wantWorktree || createCall.CWD != wantPath {
				t.Fatalf(
					"CreateOpts[%d] environment = worktree %q cwd %q, want %q/%q",
					itemIndex,
					createCall.Worktree,
					createCall.CWD,
					wantWorktree,
					wantPath,
				)
			}
		}
	})

	t.Run("Should reject a worktree reference removed before session binding", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name: "task-worker", Provider: "mock", Prompt: "Handle the loop node.",
		}})
		sessions := &loopActionBinderSessionManager{}
		worktrees := &recordingTaskBridgeWorktrees{getItem: &worktreepkg.Worktree{
			ID: "wt-removed", WorkspaceID: "ws-loop", State: worktreepkg.StateMissing,
		}}
		binder := &loopActionSessionBinder{
			sessions:  sessions,
			worktrees: worktrees,
			policyGate: &loopSessionPolicyGate{
				profileNames: loopProfileNameResolverStub{"profile-marketing": "marketing"},
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: "ws-loop",
			LoopRunID:   "loop-run-removed-ref",
			Generation:  1,
			NodeID:      "review",
			Agent:       "task-worker",
			Environment: &dsl.EnvironmentSpec{
				Mode: dsl.EnvironmentWorktree, WorktreeRef: "removed-loop-ref",
			},
		})
		if !errors.Is(err, worktreepkg.ErrNotReady) || !strings.Contains(err.Error(), "removed-loop-ref") {
			t.Fatalf("BindActionSession() error = %v, want named removed worktree", err)
		}
		if got := sessions.createCount(); got != 0 {
			t.Fatalf("Create() calls = %d, want none", got)
		}
		if len(worktrees.getCalls) != 1 || worktrees.getCalls[0].ref != "removed-loop-ref" {
			t.Fatalf("Get() calls = %#v, want late resolution of removed-loop-ref", worktrees.getCalls)
		}
	})

	t.Run("Should roll back a per-run action worktree when session creation fails", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name: "task-worker", Provider: "mock", Prompt: "Handle the loop node.",
		}})
		wantErr := errors.New("loop session create failed")
		sessions := &loopActionBinderSessionManager{createErr: wantErr}
		worktrees := &recordingTaskBridgeWorktrees{materialized: &worktreepkg.Worktree{
			ID:          "wt-loop-failure",
			WorkspaceID: "ws-loop",
			Path:        "/worktrees/loop-failure",
			Origin:      worktreepkg.OriginPerRun,
			RunID:       "loop:loop-run-failure:1:review:0",
			State:       worktreepkg.StateReady,
		}}
		binder := &loopActionSessionBinder{
			sessions:  sessions,
			worktrees: worktrees,
			policyGate: &loopSessionPolicyGate{
				profileNames: loopProfileNameResolverStub{"profile-marketing": "marketing"},
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: "ws-loop",
			LoopRunID:   "loop-run-failure",
			Generation:  1,
			NodeID:      "review",
			Agent:       "task-worker",
			Handle:      "review",
			Environment: &dsl.EnvironmentSpec{Mode: dsl.EnvironmentPerRun},
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("BindActionSession() error = %v, want %v", err, wantErr)
		}
		if got, want := len(worktrees.rollbackCalls), 1; got != want {
			t.Fatalf("RollbackRunMaterialization() calls = %d, want %d", got, want)
		}
		if got := worktrees.rollbackCalls[0]; got.worktreeID != "wt-loop-failure" ||
			got.runID != "loop:loop-run-failure:1:review:0" {
			t.Fatalf("RollbackRunMaterialization() call = %#v, want exact execution instance", got)
		}
	})

	t.Run("Should propagate allowed-tools widening failures without a session binding", func(t *testing.T) {
		t.Parallel()

		readTool := string(toolspkg.ToolIDLoopStatus)
		updateTool := string(toolspkg.ToolIDLoopRun)
		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name:     "task-worker",
			Provider: "mock",
			Prompt:   "Handle the loop node.",
			Tools:    []string{readTool},
		}})
		wideningErr := fmt.Errorf(
			"%w: allowed_tools includes %q which widens agent profile",
			session.ErrValidation,
			updateTool,
		)
		sessions := &loopActionBinderSessionManager{createErr: wideningErr}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID:   looppkg.WorkspaceID("ws-loop"),
			Agent:         "task-worker",
			Handle:        "execute_task",
			AllowedTools:  []string{updateTool},
			ContractBlock: "Follow the loop contract.",
		})
		if !errors.Is(err, session.ErrValidation) {
			t.Fatalf("BindActionSession() error = %v, want session.ErrValidation", err)
		}
		if !strings.Contains(err.Error(), updateTool) {
			t.Fatalf("BindActionSession() error = %v, want rejected tool id", err)
		}
		if got, want := sessions.createCount(), 1; got != want {
			t.Fatalf("Create call count = %d, want %d validation attempt", got, want)
		}
	})

	t.Run("Should fail deterministically when the target agent cannot resolve", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, nil)
		sessions := &loopActionBinderSessionManager{sessionID: "unused"}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: looppkg.WorkspaceID("ws-loop"),
			Agent:       "missing-worker",
			Handle:      "execute_task",
		})
		if !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
			t.Fatalf("BindActionSession() error = %v, want ErrAgentNotAvailable", err)
		}
		if got := sessions.createCount(); got != 0 {
			t.Fatalf("Create call count = %d, want 0", got)
		}
	})

	t.Run("Should resolve a registered workspace path without registering it", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name:        "task-worker",
			Provider:    "mock",
			Prompt:      "Handle the loop node.",
			Permissions: string(compozyconfig.PermissionModeDenyAll),
		}})
		workspacePath := resolved.RootDir
		resolveOrRegisterCalled := false
		sessions := &loopActionBinderSessionManager{sessionID: "sess-loop-path"}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byPath:                  map[string]workspacepkg.ResolvedWorkspace{workspacePath: resolved},
					resolveOrRegisterCalled: &resolveOrRegisterCalled,
				},
			},
		}

		opts := session.CreateOpts{
			WorkspacePath: workspacePath,
		}
		_, err := binder.policyGate.applyResolved(t.Context(), &opts, "task-worker", nil)
		if err != nil {
			t.Fatalf("applyResolved() error = %v", err)
		}
		if resolveOrRegisterCalled {
			t.Fatal("ResolveOrRegister() was called for a registered loop workspace path")
		}
		if opts.Permissions != compozyconfig.PermissionModeDenyAll {
			t.Fatalf("resolved CreateOpts = %#v, want registered workspace permissions", opts)
		}
	})
}

// Invariant: a Loop command check runs project code without the credentials of the daemon.
// Owner: daemon command adapter; canonical runtime adapter suite.
func TestLoopGateCommandRunnerShouldKeepDaemonCredentialsOut(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "provider-value")
	t.Setenv("COMPOZY_VAULT_KEY", "vault-master-value")
	t.Setenv("COMPOZY_TEST_LOOP_CHECK_FLAG", "kept")
	runner := loopGateCommandRunner{
		workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: t.TempDir()}},
			},
		},
		processRegistry: toolruntime.NewRegistry(toolruntime.NewMemoryStore()),
	}
	result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
		WorkspaceID: "ws-command", LoopRunID: "loop-command",
		Command: `printf '%s|%s|%s|%s|%s' "${ANTHROPIC_API_KEY-unset}" "${COMPOZY_VAULT_KEY-unset}" ` +
			`"$COMPOZY_TEST_LOOP_CHECK_FLAG" "${PATH:+path}" "${COMPOZY_BIN:+bin}"`,
	})
	if err != nil {
		t.Fatalf("RunCommand() error = %v", err)
	}
	if want := "unset|unset|kept|path|bin"; result.Stdout != want {
		t.Fatalf("check environment = %q, want %q", result.Stdout, want)
	}
}

func TestLoopGateCommandRunnerShouldExecuteInResolvedWorkspace(t *testing.T) {
	t.Parallel()

	// Invariant: the daemon checkpoints gate ownership before reaping the shell,
	// and a fresh registry cleans a recovered tree without a live callback.
	// Owner: daemon command adapter; canonical runtime adapter suite.
	t.Run("Should checkpoint even a short command before reaping its leader", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		processes := toolruntime.NewMemoryStore()
		runner := loopGateCommandRunner{
			workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{
					"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: root}},
				},
			},
			processRegistry: toolruntime.NewRegistry(processes),
		}
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command", LoopRunID: "loop-command", Command: "exit 3",
		})
		if err != nil || result.ExitCode != 3 {
			t.Fatalf("RunCommand() = %#v, %v; want exit 3", result, err)
		}
		records, err := processes.ListProcessRecords(t.Context(), toolruntime.ProcessQuery{})
		if err != nil || len(records) != 1 || records[0].Owner.RunID != "loop-command" ||
			records[0].ExitCode == nil || *records[0].ExitCode != 3 || records[0].State == toolruntime.ProcessStateRunning {
			t.Fatalf("completed process records = %#v, %v", records, err)
		}
	})

	// Invariant: only an unjoined supervisor can retain retryable ownership;
	// reaped leaders keep terminal cleanup evidence. Owner: daemon adapter suite.
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should preserve cleanup evidence with unjoined supervisor %t", pending), func(t *testing.T) {
			t.Parallel()
			// The supervisor and registry are real; only the cleanup failure at the
			// process-I/O boundary is injected to exercise both completion outcomes.
			//nolint:noctx // Explicit group cleanup and Wait join own this command.
			cmd := exec.Command("sh", "-c", "exit 3")
			statusPath, cleanup, err := prepareLoopGateCommand(t.Context(), cmd)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)
			procutil.ConfigureCommandProcessGroup(cmd)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			joined := make(chan struct{})
			go func() {
				defer close(joined)
				if err := cmd.Wait(); err != nil {
					if _, signaled := errors.AsType[*exec.ExitError](err); !signaled {
						t.Error(err)
					}
				}
			}()
			t.Cleanup(func() {
				if err := procutil.KillCommandProcessGroupAndWait(cmd, time.Second); err != nil {
					t.Error(err)
				}
				testutil.Receive(t, "cleanup evidence supervisor joined", 5*time.Second, joined)
			})
			if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
				t.Fatal(err)
			}
			processes := toolruntime.NewMemoryStore()
			runner := loopGateCommandRunner{processRegistry: toolruntime.NewRegistry(processes)}
			finished := make(chan struct{})
			defer close(finished)
			handle, err := runner.registerCommand(t.Context(), gate.CommandRequest{LoopRunID: "cleanup-evidence"},
				cmd, func() {}, finished)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, "authored exit three", 5*time.Second, func() bool {
				code, ready, err := loopGateCommandExit(statusPath)
				return err == nil && ready && code == 3
			})
			cleanupErr := errors.New("group cleanup failed")
			wantState := toolruntime.ProcessStateFailed
			if pending {
				cleanupErr = errors.Join(cleanupErr, errLoopGateSupervisorUnjoined)
				wantState = toolruntime.ProcessStateInterrupting
			} else {
				if err := procutil.KillCommandProcessGroupAndWait(cmd, time.Second); err != nil {
					t.Fatal(err)
				}
				testutil.Receive(t, "reaped cleanup supervisor", 5*time.Second, joined)
			}
			runner.completeCommand(t.Context(), handle, loopGateCommandResult(3, nil, cleanupErr))
			records, err := processes.ListProcessRecords(t.Context(), toolruntime.ProcessQuery{})
			if err != nil || len(records) != 1 || records[0].State != wantState ||
				records[0].ExitCode == nil || *records[0].ExitCode != 3 {
				t.Fatalf("cleanup records = %#v, %v; want %q with exit 3", records, err, wantState)
			}
			if err := runner.processRegistry.Reconcile(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := toolruntime.NewRegistry(processes).ReconcileBoot(t.Context()); err != nil {
				t.Fatal(err)
			}
			records, err = processes.ListProcessRecords(t.Context(), toolruntime.ProcessQuery{})
			if err != nil || len(records) != 1 || !strings.Contains(records[0].Error, cleanupErr.Error()) ||
				records[0].ExitCode == nil || *records[0].ExitCode != 3 {
				t.Fatalf("recovery erased cleanup evidence: %#v, %v", records, err)
			}
		})
	}

	t.Run("Should recover descendants after the authored shell has already exited", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		// The real command supervisor stays alive as the recovery anchor while
		// its authored child exits and leaves a helper holding the streams.
		cmd := exec.CommandContext(t.Context(), "sh", "-c", `sleep 600 & echo $! > child.pid`)
		cmd.Dir = root
		statusPath, cleanup, err := prepareLoopGateCommand(t.Context(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()
		procutil.ConfigureCommandProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		joined := make(chan struct{})
		go func() {
			defer close(joined)
			if err := cmd.Wait(); err != nil {
				if _, signaled := errors.AsType[*exec.ExitError](err); !signaled {
					t.Error(err)
				}
			}
		}()
		t.Cleanup(func() {
			if err := procutil.KillCommandProcessGroupAndWait(cmd, time.Second); err != nil {
				t.Error(err)
			}
			testutil.Receive(t, "recovery anchor joined", 5*time.Second, joined)
		})
		if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		processes := toolruntime.NewMemoryStore()
		registry := toolruntime.NewRegistry(processes)
		if _, err := registry.Register(t.Context(), toolruntime.RegisterConfig{
			Source: toolruntime.ProcessSourceSubprocess,
			Owner:  toolruntime.ProcessOwner{RunID: "loop-exited-shell"},
			PID:    cmd.Process.Pid, ProcessGroupID: cmd.Process.Pid,
		}); err != nil {
			t.Fatal(err)
		}
		testutil.Eventually(t, "authored shell exited", 5*time.Second, func() bool {
			_, ready, err := loopGateCommandExit(statusPath)
			return ready && err == nil
		})
		childPID := waitForLoopGateChildPID(t, filepath.Join(root, "child.pid"))
		report, err := toolruntime.NewRegistry(processes).ReconcileBoot(t.Context())
		if err != nil || report.Interrupted != 1 || report.Stale != 0 {
			t.Fatalf("recovery after shell exit = %#v, %v; want owned group cleanup", report, err)
		}
		requireLoopGateProcessGone(t, childPID)
	})

	t.Run("Should recover a registered gate tree after a daemon restart", func(t *testing.T) {
		t.Parallel()
		testLoopGateManualRestartCleanup(t)
	})

	// Invariant: an exit without authored status is infrastructure failure.
	// Owner: daemon command adapter; canonical runtime adapter suite.
	t.Run("Should fail when the supervisor dies before authored completion", func(t *testing.T) {
		t.Parallel()
		testLoopGateSupervisorDeath(t)
	})

	t.Run("Should resolve the run workspace before starting the command", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
			},
		}}
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command",
			Command:     "pwd",
		})
		if err != nil {
			t.Fatalf("RunCommand() error = %v", err)
		}
		if got, want := strings.TrimSpace(result.Stdout), rootDir; got != want {
			t.Fatalf("RunCommand() stdout = %q, want workspace root %q", got, want)
		}
	})

	t.Run("Should keep only the end of a long output and still find a match at its start", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
			},
		}}
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command",
			Contains:    "server ready",
			Command: `echo "server ready"; awk 'BEGIN { for (i = 0; i < 300000; i++) print "line " i }';` +
				` echo "last line"; echo "one warning" >&2`,
		})
		if err != nil || result.ExitCode != 0 {
			t.Fatalf("RunCommand() exit = %d, error = %v; want exit 0", result.ExitCode, err)
		}
		if len(result.Stdout) > loopGateCommandOutputLimit || !strings.HasPrefix(result.Stdout, "line ") ||
			!strings.HasSuffix(result.Stdout, "\nlast line\n") {
			t.Fatalf("RunCommand() kept %d bytes of stdout, want the last complete lines", len(result.Stdout))
		}
		if !result.StdoutTruncated || !result.StdoutContained {
			t.Fatalf("RunCommand() truncated = %t, contained = %t; want both",
				result.StdoutTruncated, result.StdoutContained)
		}
		if result.Stderr != "one warning\n" || result.StderrTruncated {
			t.Fatalf("RunCommand() stderr = %q, truncated = %t; want the complete stream",
				result.Stderr, result.StderrTruncated)
		}
	})

	t.Run("Should find a match that two writes divide and drop a divided line", func(t *testing.T) {
		t.Parallel()

		output := newLoopGateCommandOutput(16, "ready")
		for _, char := range []byte("not ready yet\nline two\nline three\n") {
			if n, err := output.Write([]byte{char}); n != 1 || err != nil {
				t.Fatalf("Write() = %d, %v; want one byte", n, err)
			}
		}
		if kept, truncated, contained := output.snapshot(); kept != "line three\n" || !truncated || !contained {
			t.Fatalf("snapshot() = %q, %t, %t; want the last complete line", kept, truncated, contained)
		}
	})

	t.Run("Should invoke the daemon executable through the command environment", func(t *testing.T) {
		t.Parallel()
		rootDir := t.TempDir()
		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
			},
		}}
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command",
			Command:     `"$COMPOZY_BIN" -test.list '^TestLoopGateCommandRunnerShouldExecuteInResolvedWorkspace$'`,
		})
		if err != nil {
			t.Fatalf("RunCommand() error = %v", err)
		}
		if result.ExitCode != 0 ||
			strings.TrimSpace(result.Stdout) != "TestLoopGateCommandRunnerShouldExecuteInResolvedWorkspace" {
			t.Fatalf("daemon executable command = %#v", result)
		}
	})

	// Invariant: the supervisor preserves normal signal handling in authored
	// foreground commands. Owner: daemon adapter; canonical runtime adapter suite.
	t.Run("Should allow an authored command to interrupt its child with SIGINT", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: root}},
			},
		}}
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command",
			Command:     `sh -c 'kill -INT "$$"; exit 7'; test "$?" -gt 128`,
		})
		if err != nil || result.ExitCode != 0 {
			t.Fatalf("RunCommand(SIGINT) = %#v, %v; want interrupted child", result, err)
		}
	})

	t.Run("Should reap a SIGTERM-ignoring process tree when the gate is interrupted", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		runner := loopGateCommandRunner{
			workspaceResolver: loopActionBinderWorkspaceResolver{byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
			}},
			shutdownGrace: 50 * time.Millisecond,
		}
		errLoopCanceled := errors.New("loop run canceled")
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		type commandOutcome struct {
			result gate.CommandResult
			err    error
		}
		done := make(chan commandOutcome, 1)
		joined := make(chan struct{})
		t.Cleanup(func() {
			cancel(nil)
			testutil.Receive(t, "interrupted gate joined", 10*time.Second, joined)
		})
		go func() {
			defer close(joined)
			result, err := runner.RunCommand(ctx, gate.CommandRequest{
				WorkspaceID: "ws-command",
				// Both the shell and its descendant ignore SIGTERM, so only a process-group SIGKILL
				// (never a single-pid kill) can reap the tree.
				Command: `trap '' TERM; sh -c 'trap "" TERM; while :; do sleep 0.2; done' &` +
					` echo $! > child.pid; wait`,
			})
			done <- commandOutcome{result: result, err: err}
		}()
		childPID := waitForLoopGateChildPID(t, filepath.Join(rootDir, "child.pid"))

		cancel(errLoopCanceled)
		var outcome commandOutcome
		select {
		case outcome = <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("RunCommand() did not return after interruption")
		}
		if !errors.Is(outcome.err, errLoopCanceled) {
			t.Fatalf("RunCommand(interrupted) = %#v, %v; want the interruption cause", outcome.result, outcome.err)
		}
		requireLoopGateProcessGone(t, childPID)
	})

	// Invariant: an out-of-group pipe holder cannot replace an authored exit
	// status with an infrastructure error. Owner: daemon command adapter suite.
	t.Run("Should preserve command status when a detached process holds captured output", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		runner := loopGateCommandRunner{
			workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{
					"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: root}},
				},
			},
			// Exercise a configured drain longer than the old fixed join bound.
			drainTimeout: 3 * time.Second,
		}
		t.Cleanup(func() {
			data, err := os.ReadFile(filepath.Join(root, "detached.pid"))
			if errors.Is(err, os.ErrNotExist) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			pid, err := strconv.Atoi(string(data))
			if err != nil {
				t.Error(err)
				return
			}
			process, err := os.FindProcess(pid)
			if err != nil {
				t.Error(err)
				return
			}
			if err := process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
			requireLoopGateProcessGone(t, pid)
		})
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command",
			Command: `COMPOZY_GATE_DETACHED_HOLDER=1 "$COMPOZY_BIN" ` +
				`-test.run '^TestLoopGateDetachedPipeHolderProcess$'; exit 3`,
		})
		if err != nil || result.ExitCode != 3 {
			t.Fatalf("RunCommand(detached holder) = %#v, %v; want exit 3", result, err)
		}
		if _, err := os.Stat(filepath.Join(root, "detached.pid")); err != nil {
			t.Fatalf("detached pipe holder did not start: %v", err)
		}
	})

	t.Run("Should reap descendants the shell leaves running after it exits", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
			},
		}}
		result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-command",
			Command:     `sleep 60 >/dev/null 2>&1 & echo $! > child.pid`,
		})
		if err != nil || result.ExitCode != 0 {
			t.Fatalf("RunCommand() = %#v, %v; want exit 0", result, err)
		}
		requireLoopGateProcessGone(t, waitForLoopGateChildPID(t, filepath.Join(rootDir, "child.pid")))
	})

	t.Run("Should return when a backgrounded descendant holds the captured streams open", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
			},
		}}
		type commandOutcome struct {
			result  gate.CommandResult
			elapsed time.Duration
			err     error
		}
		done := make(chan commandOutcome, 1)
		ctx, cancel := context.WithCancel(t.Context())
		joined := make(chan struct{})
		t.Cleanup(func() {
			cancel()
			testutil.Receive(t, "output gate joined", 10*time.Second, joined)
		})
		go func() {
			defer close(joined)
			started := time.Now()
			// The backgrounded sleep inherits stdout and stderr without any redirection, so output
			// draining must not be what decides when the gate finishes.
			result, err := runner.RunCommand(ctx, gate.CommandRequest{
				WorkspaceID: "ws-command",
				Command:     `sleep 600 & echo $! > child.pid; echo gate-ready`,
			})
			done <- commandOutcome{result: result, elapsed: time.Since(started), err: err}
		}()

		var outcome commandOutcome
		select {
		case outcome = <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("RunCommand() did not return while a backgrounded descendant held the captured streams")
		}
		if outcome.err != nil || outcome.result.ExitCode != 0 {
			t.Fatalf("RunCommand() = %#v, %v; want exit 0", outcome.result, outcome.err)
		}
		if !strings.Contains(outcome.result.Stdout, "gate-ready") {
			t.Fatalf(
				"RunCommand() stdout = %q, want the output written before the drain was cut",
				outcome.result.Stdout,
			)
		}
		if outcome.elapsed >= 30*time.Second {
			t.Fatalf("RunCommand() took %s, want well under the 600s background sleep", outcome.elapsed)
		}
		requireLoopGateProcessGone(t, waitForLoopGateChildPID(t, filepath.Join(rootDir, "child.pid")))
	})

	t.Run(
		"Should keep the exit code when a backgrounded descendant holds the captured streams open",
		func(t *testing.T) {
			t.Parallel()

			rootDir := t.TempDir()
			runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{
					"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: rootDir}},
				},
			}}
			result, err := runner.RunCommand(t.Context(), gate.CommandRequest{
				WorkspaceID: "ws-command",
				Command:     `sleep 600 & echo $! > child.pid; exit 3`,
			})
			// The drain bound must not replace the command's status with an exec.ErrWaitDelay failure.
			if err != nil || result.ExitCode != 3 {
				t.Fatalf("RunCommand() = %#v, %v; want exit 3", result, err)
			}
			requireLoopGateProcessGone(t, waitForLoopGateChildPID(t, filepath.Join(rootDir, "child.pid")))
		},
	)

	t.Run("Should fail before execution when the workspace cannot be resolved", func(t *testing.T) {
		t.Parallel()

		runner := loopGateCommandRunner{workspaceResolver: loopActionBinderWorkspaceResolver{}}
		_, err := runner.RunCommand(t.Context(), gate.CommandRequest{
			WorkspaceID: "ws-missing",
			Command:     "exit 0",
		})
		if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
			t.Fatalf("RunCommand() error = %v, want ErrWorkspaceNotFound", err)
		}
	})
}

func TestValidatePinnedRuntimeShouldRejectRuntimeDivergence(t *testing.T) {
	t.Parallel()

	t.Run("Should validate requested reasoning independently of provider observation", func(t *testing.T) {
		t.Parallel()
		profile := store.SessionCreationProfile{Provider: "claude", Model: "opus"}
		binding := actionBindingFromGoal(looppkg.ActionSessionBindRequest{}, goalpkg.SessionBinding{
			SessionID: "session", Ownership: goalpkg.BindingOwnershipRunOwned,
		}, looppkg.RuntimeSpec{Provider: profile.Provider, Model: profile.Model})
		binder := &loopActionSessionBinder{sessions: &loopActionBinderSessionManager{
			statusInfo: &session.Info{Provider: "claude", ACPCapsKnown: true,
				ACPCaps: acp.Caps{ConfigOptions: []acp.SessionConfigOption{
					{ID: "reasoning_effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "medium"},
				}},
			},
		}}
		binding, err := binder.projectActionBindingSpeed(t.Context(), binding, nil)
		if err != nil {
			t.Fatal(err)
		}
		if binding.RequestedRuntime.Reasoning != "" || binding.AppliedRuntime.Reasoning != "medium" {
			t.Fatalf("binding runtime = %#v, want empty intent and observed medium", binding)
		}
		if err := validatePinnedRuntime(binding.RequestedRuntime, profile); err != nil {
			t.Fatalf("validatePinnedRuntime(requested) error = %v", err)
		}
		err = validatePinnedRuntime(binding.AppliedRuntime, profile)
		if !errors.Is(err, looppkg.ErrTransitionConflict) {
			t.Fatalf("validatePinnedRuntime(observed) error = %v, want intent mismatch", err)
		}
	})

	profile := store.SessionCreationProfile{
		ProfileID: store.DefaultProfileID,
		Provider:  "claude", Model: "opus", ReasoningEffort: "high",
		ACPOptions: []store.SessionACPOptionSelection{{ID: "thinking", BoolValue: new(true)}},
	}
	cases := []struct {
		name    string
		runtime looppkg.RuntimeSpec
	}{
		{name: "Should reject provider divergence", runtime: looppkg.RuntimeSpec{Provider: "codex"}},
		{name: "Should reject model divergence", runtime: looppkg.RuntimeSpec{Model: "sonnet"}},
		{name: "Should reject reasoning divergence", runtime: looppkg.RuntimeSpec{Reasoning: "max"}},
		{
			name: "Should reject ACP option divergence",
			runtime: looppkg.RuntimeSpec{
				ACPOptions: []looppkg.ACPOptionSelection{{ID: "thinking", BoolValue: new(false)}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := validatePinnedRuntime(tc.runtime, profile)
			reason, reasonMatched := errors.AsType[*looppkg.ReasonError](err)
			if !reasonMatched || reason.Code != looppkg.ReasonCodeContinuousBindingMismatch ||
				!errors.Is(err, looppkg.ErrTransitionConflict) {
				t.Fatalf("validatePinnedRuntime() error = %v, want continuous binding mismatch", err)
			}
		})
	}
}

func TestLoopGateJudgeRunnerShouldApplyPolicyGate(t *testing.T) {
	t.Parallel()

	t.Run("Should force an isolated judge policy and stop the temporary session", func(t *testing.T) {
		t.Parallel()

		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
			Name:        "loop-judge",
			Provider:    "claude",
			Prompt:      "Judge the loop gate.",
			Permissions: string(compozyconfig.PermissionModeApproveAll),
		}})
		sessions := &loopActionBinderSessionManager{
			sessionID: "sess-loop-judge",
			events: []acp.AgentEvent{{
				Type: acp.EventTypeAgentMessage,
				Text: `{"verdict":"pass","evidence":{"checked":true}}`,
			}},
		}

		runner := &loopGateJudgeRunner{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
			executions: newLoopJudgeExecutionRegistry(),
		}

		_, err := runner.Judge(t.Context(), gate.JudgeRequest{
			ParentSessionID: "sess-goal-owner",
			GateID:          "quality-gate",
			CriterionID:     "review",
			LoopRunID:       "loop-run-judge",
			Attempt:         2,
			CorrelationID:   "goal-judge:stable-attempt",
			WorkspaceID:     "ws-loop",
			Agent:           "loop-judge",
			Runtime: looppkg.RuntimeSpec{
				ACPOptions: []looppkg.ACPOptionSelection{{ID: "thinking", BoolValue: new(true)}},
			},
			Rubric: "Review the evidence.",
		})
		if err != nil {
			t.Fatalf("Judge() error = %v", err)
		}
		createCall := sessions.singleCreateCall(t)
		if createCall.ProvenanceParentSessionID != "sess-goal-owner" || createCall.Type != session.SessionTypeSystem {
			t.Fatalf("judge ownership = %#v", createCall)
		}

		if got, want := createCall.Permissions, compozyconfig.PermissionModeDenyAll; got != want {
			t.Fatalf("CreateOpts.Permissions = %q, want %q", got, want)
		}

		if len(createCall.ACPOptions) != 1 || createCall.ACPOptions[0].ID != "thinking" ||
			createCall.ACPOptions[0].BoolValue == nil || !*createCall.ACPOptions[0].BoolValue {
			t.Fatalf("judge CreateOpts.ACPOptions = %#v, want thinking=true", createCall.ACPOptions)
		}
		if got, want := sessions.stopCount(), 1; got != want {
			t.Fatalf("Stop call count = %d, want %d", got, want)
		}
		if got, want := sessions.singleStopID(t), "sess-loop-judge"; got != want {
			t.Fatalf("Stop session ID = %q, want %q", got, want)
		}
		promptCall := sessions.singlePromptCall(t)
		if promptCall.PromptMeta.Judge == nil {
			t.Fatal("PromptOpts.PromptMeta.Judge = nil")
		}
		if got, want := *promptCall.PromptMeta.Judge, (acp.PromptJudgeMeta{
			Role: acp.PromptJudgeRoleAgent, Attempt: 2, CorrelationID: "goal-judge:stable-attempt",
			GateID: "quality-gate", CriterionID: "review",
		}); got != want {
			t.Fatalf("PromptOpts.PromptMeta.Judge = %#v, want %#v", got, want)
		}
	})

	t.Run("Should stop the temporary judge session after malformed output", func(t *testing.T) {
		t.Parallel()

		sessions := &loopActionBinderSessionManager{
			sessionID: "sess-loop-judge-malformed",
			events: []acp.AgentEvent{{
				Type: acp.EventTypeAgentMessage,
				Text: "not-json",
			}},
		}
		runner := loopJudgeRunnerForTest(t, sessions)
		response, err := runner.Judge(t.Context(), loopJudgeRequestForTest())
		if err != nil {
			t.Fatalf("Judge() error = %v", err)
		}
		if response.Raw != "not-json" {
			t.Fatalf("JudgeResponse.Raw = %q, want malformed output preserved", response.Raw)
		}
		if got := sessions.stopCount(); got != 1 {
			t.Fatalf("Stop call count = %d, want 1", got)
		}
	})

	t.Run("Should reject provider tool activity before accepting a parseable verdict", func(t *testing.T) {
		t.Parallel()

		sessions := &loopActionBinderSessionManager{
			sessionID: "sess-loop-judge-tool-leak",
			events: []acp.AgentEvent{
				{
					Type:       acp.EventTypeToolCall,
					ToolCallID: "cursor-read-1",
					Title:      "Read repository files",
				},
				{
					Type: acp.EventTypeAgentMessage,
					Text: `{"verdict":"pass","blocking_issues":[],"evidence":{"checked":true}}`,
				},
			},
		}
		_, err := loopJudgeRunnerForTest(t, sessions).Judge(t.Context(), loopJudgeRequestForTest())
		if err == nil || !strings.Contains(err.Error(), "verdict-only judge attempted tool activity") {
			t.Fatalf("Judge() error = %v, want verdict-only tool activity rejection", err)
		}
		if got, want := sessions.cancelCount(), 1; got != want {
			t.Fatalf("CancelPrompt call count = %d, want %d", got, want)
		}
		if got, want := sessions.stopCount(), 1; got != want {
			t.Fatalf("Stop call count = %d, want %d", got, want)
		}
	})

	t.Run("Should preserve streamed verdict chunks including whitespace", func(t *testing.T) {
		t.Parallel()

		const verdict = `{"verdict":"pass","blocking_issues":[],"evidence":{"candidate_text":"GREEN LIGHT","exact_match":true}}`
		split := strings.IndexByte(verdict, ' ')
		sessions := &loopActionBinderSessionManager{
			sessionID: "sess-loop-judge-chunked-verdict",
			events: []acp.AgentEvent{
				{Type: acp.EventTypeThought, Text: "The candidate satisfies the contract."},
				{Type: acp.EventTypeAgentMessage, Text: verdict[:split]},
				{Type: acp.EventTypeAgentMessage, Text: " "},
				{Type: acp.EventTypeAgentMessage, Text: verdict[split+1:]},
			},
		}
		response, err := loopJudgeRunnerForTest(t, sessions).Judge(
			t.Context(),
			loopJudgeRequestForTest(),
		)
		if err != nil {
			t.Fatalf("Judge() error = %v", err)
		}
		if got := response.Raw; got != verdict {
			t.Fatalf("JudgeResponse.Raw = %q, want streamed verdict %q", got, verdict)
		}
		result := gate.ParseJudgeVerdict("review", dsl.CriterionAgentJudge, response.Raw)
		if !result.Passed || result.Outcome != gate.VerdictOutcomeApproved {
			t.Fatalf("ParseJudgeVerdict() = %#v, want approved", result)
		}
	})

	// Invariant: judge Loop work remains discoverable through revocation until session cleanup completes.
	// Owner: daemon judge execution lifecycle; canonical Loop runtime adapters suite.
	t.Run("Should cancel and join the exact active judge execution", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		released := make(chan struct{})
		stopStarted := make(chan struct{})
		stopReleased := make(chan struct{})
		releaseStop := sync.OnceFunc(func() { close(stopReleased) })
		t.Cleanup(releaseStop)
		sessions := &loopActionBinderSessionManager{
			sessionID:              "sess-loop-judge-clear",
			blockPromptUntilCancel: true,
			promptStarted:          started,
			promptReleased:         released,
			stopStarted:            stopStarted,
			stopReleased:           stopReleased,
		}
		runner := loopJudgeRunnerForTest(t, sessions)
		runner.executions = newLoopJudgeExecutionRegistry()
		req := loopJudgeRequestForTest()
		req.CorrelationID = "judge-attempt-clear"
		req.LoopRunID = "loop-run-judge-clear"
		workSources := loopJudgeWorkSourcesForTest(t, runner, sessions.sessionID, req.LoopRunID)
		assertLoopWork := func(want bool) {
			t.Helper()
			work, err := workSources.loops(t.Context(), sessions.sessionID)
			if err != nil {
				t.Fatalf("judge Loop work: %v", err)
			}
			if want && (len(work) != 1 || work[0].Ref != req.LoopRunID) {
				t.Fatalf("judge Loop work = %#v, want parent %q", work, req.LoopRunID)
			}
			if !want && len(work) != 0 {
				t.Fatalf("finished judge retained Loop work = %#v", work)
			}
		}
		judgeDone := make(chan error, 1)
		judgeCtx, cancelJudge := context.WithCancel(t.Context())
		t.Cleanup(cancelJudge)
		go func() {
			_, err := runner.Judge(judgeCtx, req)
			judgeDone <- err
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("judge prompt did not start")
		}
		assertLoopWork(true)
		if got := runner.executions.loopRunForSession("foreign-session"); got != "" {
			t.Fatalf("foreign session Loop work owner = %q, want none", got)
		}

		revoker := loopGoalPromptLeaseRevoker{judges: runner}
		revoked := make(chan error, 1)
		go func() {
			revoked <- revoker.RevokeGoalPromptLease(
				t.Context(),
				looppkg.GoalPromptLease{JudgeAttemptID: "judge-attempt-clear"},
				string(looppkg.TransitionCauseGoalClear),
			)
		}()
		select {
		case <-stopStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("judge session cleanup did not start")
		}
		assertLoopWork(true)
		releaseStop()
		select {
		case err := <-revoked:
			if err != nil {
				t.Fatalf("RevokeGoalPromptLease() error = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("judge revocation did not join after cleanup")
		}
		select {
		case err := <-judgeDone:
			if err != nil {
				t.Fatalf("Judge() error = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("judge execution did not join after revoke")
		}
		assertLoopWork(false)
		if got, want := sessions.cancelCount(), 1; got != want {
			t.Fatalf("CancelPrompt call count = %d, want %d", got, want)
		}
		if got, want := sessions.stopCount(), 1; got != want {
			t.Fatalf("Stop call count = %d, want %d", got, want)
		}
	})

	t.Run("Should defer revocation until a creating judge can bind", func(t *testing.T) {
		t.Parallel()

		createStarted := make(chan struct{})
		createReleased := make(chan struct{})
		createCanceled := make(chan struct{})
		sessions := &loopActionBinderSessionManager{
			sessionID:      "sess-loop-judge-creating",
			createStarted:  createStarted,
			createReleased: createReleased,
			createCanceled: createCanceled,
		}
		runner := loopJudgeRunnerForTest(t, sessions)
		runner.executions = newLoopJudgeExecutionRegistry()
		req := loopJudgeRequestForTest()
		req.CorrelationID = "judge-attempt-creating"

		judgeDone := make(chan error, 1)
		go func() {
			_, err := runner.Judge(t.Context(), req)
			judgeDone <- err
		}()
		select {
		case <-createStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("judge creation did not start")
		}

		revokeDone := make(chan error, 1)
		go func() {
			revokeDone <- runner.revokeExecution(t.Context(), req.CorrelationID)
		}()
		waitForCondition(t, "judge revocation recorded before bind", func() bool {
			runner.executions.mu.Lock()
			defer runner.executions.mu.Unlock()
			execution := runner.executions.active[req.CorrelationID]
			return execution != nil && execution.revoked
		})
		select {
		case <-createCanceled:
			t.Fatal("judge creation context canceled before the session could bind")
		default:
		}

		close(createReleased)
		select {
		case err := <-revokeDone:
			if err != nil {
				t.Fatalf("revokeExecution() error = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("judge revocation did not join after creation completed")
		}
		select {
		case err := <-judgeDone:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Judge() error = %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("judge execution did not finish after deferred revocation")
		}
		if got := sessions.cancelCount(); got != 0 {
			t.Fatalf("CancelPrompt call count = %d, want 0 before prompt start", got)
		}
		if got := sessions.stopCount(); got != 1 {
			t.Fatalf("Stop call count = %d, want 1 durable cleanup", got)
		}
		if sessions.stopObservedCanceledContext() {
			t.Fatal("Stop context was canceled, want detached cleanup context")
		}
	})

	t.Run("Should surface judge cleanup failure to the revoker", func(t *testing.T) {
		t.Parallel()

		stopErr := errors.New("persist stopped judge session")
		started := make(chan struct{})
		released := make(chan struct{})
		sessions := &loopActionBinderSessionManager{
			sessionID:              "sess-loop-judge-clear-stop-failure",
			stopErr:                stopErr,
			blockPromptUntilCancel: true,
			promptStarted:          started,
			promptReleased:         released,
		}
		runner := loopJudgeRunnerForTest(t, sessions)
		runner.executions = newLoopJudgeExecutionRegistry()
		req := loopJudgeRequestForTest()
		req.CorrelationID = "judge-attempt-clear-stop-failure"
		judgeDone := make(chan error, 1)
		go func() {
			_, err := runner.Judge(t.Context(), req)
			judgeDone <- err
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("judge prompt did not start")
		}

		revoker := loopGoalPromptLeaseRevoker{judges: runner}
		err := revoker.RevokeGoalPromptLease(
			t.Context(),
			looppkg.GoalPromptLease{JudgeAttemptID: req.CorrelationID},
			string(looppkg.TransitionCauseGoalClear),
		)
		if !errors.Is(err, stopErr) {
			t.Fatalf("RevokeGoalPromptLease() error = %v, want judge cleanup failure", err)
		}
		select {
		case err := <-judgeDone:
			if !errors.Is(err, stopErr) {
				t.Fatalf("Judge() error = %v, want judge cleanup failure", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("judge execution did not join after cleanup failure")
		}
	})

	t.Run("Should fence a judge revoked before runtime registration", func(t *testing.T) {
		t.Parallel()

		sessions := &loopActionBinderSessionManager{sessionID: "sess-loop-judge-late"}
		runner := loopJudgeRunnerForTest(t, sessions)
		runner.executions = newLoopJudgeExecutionRegistry()
		release, err := runner.executions.reserve("judge-attempt-revoked-before-begin")
		if err != nil {
			t.Fatalf("reserve judge execution: %v", err)
		}
		defer release()
		revoker := loopGoalPromptLeaseRevoker{judges: runner}
		if err := revoker.RevokeGoalPromptLease(
			t.Context(),
			looppkg.GoalPromptLease{JudgeAttemptID: "judge-attempt-revoked-before-begin"},
			string(looppkg.TransitionCauseGoalClear),
		); err != nil {
			t.Fatalf("RevokeGoalPromptLease() error = %v", err)
		}
		req := loopJudgeRequestForTest()
		req.CorrelationID = "judge-attempt-revoked-before-begin"
		_, err = runner.Judge(t.Context(), req)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Judge() error = %v, want context.Canceled", err)
		}
		if got := sessions.createCount(); got != 0 {
			t.Fatalf("Create call count = %d, want 0", got)
		}
	})

	t.Run("Should release an abandoned revoked reservation", func(t *testing.T) {
		t.Parallel()

		registry := newLoopJudgeExecutionRegistry()
		release, err := registry.reserve("judge-attempt-abandoned")
		if err != nil {
			t.Fatalf("reserve judge execution: %v", err)
		}
		runner := loopJudgeRunnerForTest(t, &loopActionBinderSessionManager{})
		runner.executions = registry
		if err := runner.revokeExecution(t.Context(), "judge-attempt-abandoned"); err != nil {
			t.Fatalf("revokeExecution() error = %v", err)
		}
		release()

		registry.mu.Lock()
		defer registry.mu.Unlock()
		if len(registry.pending) != 0 || len(registry.revoked) != 0 {
			t.Fatalf(
				"registry pending = %d revoked = %d, want no abandoned state",
				len(registry.pending),
				len(registry.revoked),
			)
		}
	})

	t.Run("Should stop with a detached context after prompt cancellation", func(t *testing.T) {
		t.Parallel()

		sessions := &loopActionBinderSessionManager{
			sessionID: "sess-loop-judge-canceled",
			promptErr: context.Canceled,
		}
		runner := loopJudgeRunnerForTest(t, sessions)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := runner.Judge(ctx, loopJudgeRequestForTest())
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Judge() error = %v, want context.Canceled", err)
		}
		if got := sessions.stopCount(); got != 1 {
			t.Fatalf("Stop call count = %d, want 1", got)
		}
		if sessions.stopObservedCanceledContext() {
			t.Fatal("Stop context was canceled, want detached cleanup context")
		}
	})

	t.Run("Should surface a temporary-session cleanup failure", func(t *testing.T) {
		t.Parallel()

		stopErr := errors.New("stop judge session")
		sessions := &loopActionBinderSessionManager{
			sessionID: "sess-loop-judge-stop-failure",
			events: []acp.AgentEvent{{
				Type: acp.EventTypeAgentMessage,
				Text: `{"verdict":"pass","evidence":{"checked":true}}`,
			}},
			stopErr: stopErr,
		}
		_, err := loopJudgeRunnerForTest(t, sessions).Judge(t.Context(), loopJudgeRequestForTest())
		if !errors.Is(err, stopErr) {
			t.Fatalf("Judge() error = %v, want cleanup failure", err)
		}
		if got := sessions.stopCount(); got != 1 {
			t.Fatalf("Stop call count = %d, want 1", got)
		}
	})

	t.Run("Should stop a partially created session when creation reports failure", func(t *testing.T) {
		t.Parallel()

		createErr := errors.New("create judge session")
		sessions := &loopActionBinderSessionManager{
			sessionID:                "sess-loop-judge-partial-create",
			createErr:                createErr,
			returnSessionOnCreateErr: true,
		}
		_, err := loopJudgeRunnerForTest(t, sessions).Judge(t.Context(), loopJudgeRequestForTest())
		if !errors.Is(err, createErr) {
			t.Fatalf("Judge() error = %v, want create failure", err)
		}
		if got := sessions.stopCount(); got != 1 {
			t.Fatalf("Stop call count = %d, want 1", got)
		}
	})
}

func TestCollectLoopPromptResultShouldNotTreatProtocolRawAsStructuredOutput(t *testing.T) {
	t.Parallel()

	t.Run("Should ignore ACP protocol raw and preserve agent text", func(t *testing.T) {
		t.Parallel()

		manager := loopPromptResultSessionManager{
			events: []acp.AgentEvent{{
				Text: "```json\n{\"summary\":\"done\",\"message\":\"loop channel result\"}\n```",
				Raw:  json.RawMessage(`{"session_update":"agent_message_chunk"}`),
			}},
		}
		result, err := collectLoopPromptResult(
			t.Context(),
			manager,
			"sess-loop",
			looppkg.ActionPromptRequest{Message: "loop event probe"},
		)
		if err != nil {
			t.Fatalf("collectLoopPromptResult() error = %v", err)
		}
		if strings.TrimSpace(result.Text) == "" || !strings.Contains(result.Text, `"summary":"done"`) {
			t.Fatalf("collectLoopPromptResult() text = %q, want agent text", result.Text)
		}
		if len(result.Structured) != 0 {
			t.Fatalf("collectLoopPromptResult() structured = %s, want empty protocol raw ignored", result.Structured)
		}
	})

	t.Run("Should concatenate streamed deltas without corrupting JSON string literals", func(t *testing.T) {
		t.Parallel()

		manager := loopPromptResultSessionManager{events: []acp.AgentEvent{
			{Type: acp.EventTypeAgentMessage, Text: `{"status":"completed","summary":"root scripts (dev:`},
			{Type: acp.EventTypeAgentMessage, Text: " "},
			{Type: acp.EventTypeAgentMessage, Text: `server, test) pass",`},
			{Type: acp.EventTypeAgentMessage, Text: `"files_changed":["server/index.ts"]}`},
		}}
		result, err := collectLoopPromptResult(
			t.Context(),
			manager,
			"sess-loop-deltas",
			looppkg.ActionPromptRequest{Message: "loop delta probe"},
		)
		if err != nil {
			t.Fatalf("collectLoopPromptResult() error = %v", err)
		}
		if !json.Valid([]byte(result.Text)) {
			t.Fatalf("collectLoopPromptResult() text = %q, want valid JSON across deltas", result.Text)
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(result.Text), &decoded); err != nil {
			t.Fatalf("unmarshal joined deltas error = %v", err)
		}
		if decoded["summary"] != "root scripts (dev: server, test) pass" {
			t.Fatalf("joined summary = %v, want delta boundary inside the string preserved", decoded["summary"])
		}
	})

	t.Run("Should keep only agent-message chunks when the agent answered", func(t *testing.T) {
		t.Parallel()

		manager := loopPromptResultSessionManager{events: []acp.AgentEvent{
			{Type: acp.EventTypeThought, Text: "Let me inspect {\"name\":\"todo-app\"} first"},
			{Type: acp.EventTypeUserMessage, Text: "kickoff directive"},
			{Type: acp.EventTypeAgentMessage, Text: `{"status":"completed","summary":"shipped"}`},
		}}
		result, err := collectLoopPromptResult(
			t.Context(),
			manager,
			"sess-loop-filter",
			looppkg.ActionPromptRequest{Message: "loop filter probe"},
		)
		if err != nil {
			t.Fatalf("collectLoopPromptResult() error = %v", err)
		}
		if strings.Contains(result.Text, "todo-app") || strings.Contains(result.Text, "kickoff directive") {
			t.Fatalf("collectLoopPromptResult() text = %q, want thought and user chunks excluded", result.Text)
		}
		if !strings.Contains(result.Text, `"status":"completed"`) {
			t.Fatalf("collectLoopPromptResult() text = %q, want the agent answer preserved", result.Text)
		}
	})

	t.Run("Should fall back to every chunk when no agent message arrived", func(t *testing.T) {
		t.Parallel()

		manager := loopPromptResultSessionManager{events: []acp.AgentEvent{
			{Type: acp.EventTypeThought, Text: "only thoughts this turn"},
		}}
		result, err := collectLoopPromptResult(
			t.Context(),
			manager,
			"sess-loop-fallback",
			looppkg.ActionPromptRequest{Message: "loop fallback probe"},
		)
		if err != nil {
			t.Fatalf("collectLoopPromptResult() error = %v", err)
		}
		if !strings.Contains(result.Text, "only thoughts this turn") {
			t.Fatalf("collectLoopPromptResult() text = %q, want fallback to full transcript", result.Text)
		}
	})

	t.Run("Should preserve a reported zero token total", func(t *testing.T) {
		t.Parallel()

		zero := int64(0)
		manager := loopPromptResultSessionManager{events: []acp.AgentEvent{{
			Usage: &acp.TokenUsage{TotalTokens: &zero},
		}}}
		var reported []int64
		result, err := collectLoopPromptResult(
			t.Context(),
			manager,
			"sess-loop",
			looppkg.ActionPromptRequest{
				Message: "loop usage probe",
				UsageReporter: looppkg.ActionUsageReporterFunc(func(tokens int64) {
					reported = append(reported, tokens)
				}),
			},
		)
		if err != nil {
			t.Fatalf("collectLoopPromptResult() error = %v", err)
		}
		if result.TokensUsed != 0 || !result.TokensReported || !slices.Equal(reported, []int64{0}) {
			t.Fatalf("collected usage = %#v reports = %#v, want reported zero", result, reported)
		}
	})
}

type loopActionBinderSessionManager struct {
	mu                       sync.Mutex
	statusInfo               *session.Info
	sessionID                string
	createErr                error
	returnSessionOnCreateErr bool
	createStarted            chan struct{}
	createReleased           chan struct{}
	createCanceled           chan struct{}
	promptErr                error
	cancelErr                error
	stopErr                  error
	stopStarted              chan struct{}
	stopReleased             chan struct{}
	events                   []acp.AgentEvent
	blockPromptUntilCancel   bool
	promptStarted            chan struct{}
	promptReleased           chan struct{}
	promptReleaseOnce        sync.Once
	createCalls              []session.CreateOpts
	promptCalls              []session.PromptOpts
	cancelIDs                []string
	stopIDs                  []string
	stopCauses               []session.StopCause
	stopDetails              []string
	stopSawCanceledContexts  []bool
}

func (m *loopActionBinderSessionManager) Status(context.Context, string) (*session.Info, error) {
	if m.statusInfo != nil {
		return m.statusInfo, nil
	}
	return nil, session.ErrSessionNotFound
}

func (m *loopActionBinderSessionManager) Create(
	ctx context.Context,
	optsInput *session.CreateOpts,
) (*session.Session, error) {
	opts := *optsInput

	m.mu.Lock()
	m.createCalls = append(m.createCalls, opts)
	createErr := m.createErr
	returnSessionOnCreateErr := m.returnSessionOnCreateErr
	started := m.createStarted
	released := m.createReleased
	canceled := m.createCanceled
	m.mu.Unlock()
	if started != nil {
		close(started)
	}
	if released != nil {
		select {
		case <-released:
		case <-ctx.Done():
			if canceled != nil {
				close(canceled)
			}
			return nil, ctx.Err()
		}
	}
	if createErr != nil && !returnSessionOnCreateErr {
		return nil, createErr
	}
	sessionID := strings.TrimSpace(m.sessionID)
	if sessionID == "" {
		sessionID = "sess-loop-action"
	}
	created := &session.Session{
		ID:          sessionID,
		Name:        opts.Name,
		AgentName:   opts.AgentName,
		Model:       opts.Model,
		WorkspaceID: opts.Workspace,
		Workspace:   firstNonEmpty(opts.Workspace, opts.WorkspacePath),

		Type:      opts.Type,
		State:     session.StateActive,
		CreatedAt: time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC),
	}
	return created, createErr
}

func (m *loopActionBinderSessionManager) Prompt(
	ctx context.Context,
	_ string,
	_ string,
) (<-chan acp.AgentEvent, error) {
	m.mu.Lock()
	promptErr := m.promptErr
	configured := append([]acp.AgentEvent(nil), m.events...)
	blockUntilCancel := m.blockPromptUntilCancel
	started := m.promptStarted
	released := m.promptReleased
	m.mu.Unlock()
	if promptErr != nil {
		return nil, promptErr
	}
	if blockUntilCancel {
		events := make(chan acp.AgentEvent)
		if started != nil {
			close(started)
		}
		go func() {
			select {
			case <-released:
			case <-ctx.Done():
			}
			close(events)
		}()
		return events, nil
	}
	events := make(chan acp.AgentEvent, len(configured))
	for _, event := range configured {
		select {
		case events <- event:
		case <-ctx.Done():
			close(events)
			return nil, ctx.Err()
		}
	}
	close(events)
	return events, nil
}

func (m *loopActionBinderSessionManager) PromptWithOpts(
	ctx context.Context,
	_ string,
	opts session.PromptOpts,
) (<-chan acp.AgentEvent, error) {
	m.mu.Lock()
	m.promptCalls = append(m.promptCalls, opts)
	m.mu.Unlock()
	return m.Prompt(ctx, "", opts.Message)
}

func (m *loopActionBinderSessionManager) CancelPrompt(
	_ context.Context,
	id string,
) (session.PromptCancelResult, error) {
	m.mu.Lock()
	m.cancelIDs = append(m.cancelIDs, id)
	released := m.promptReleased
	m.mu.Unlock()
	if released != nil {
		m.promptReleaseOnce.Do(func() { close(released) })
	}
	return session.PromptCancelResult{Outcome: session.PromptCancelOutcomeCanceled}, m.cancelErr
}

func (m *loopActionBinderSessionManager) StopWithCause(
	ctx context.Context,
	id string,
	cause session.StopCause,
	detail string,
) error {
	m.mu.Lock()
	m.stopIDs = append(m.stopIDs, id)
	m.stopCauses = append(m.stopCauses, cause)
	m.stopDetails = append(m.stopDetails, detail)
	m.stopSawCanceledContexts = append(m.stopSawCanceledContexts, ctx.Err() != nil)
	started, released, stopErr := m.stopStarted, m.stopReleased, m.stopErr
	m.mu.Unlock()
	if started != nil {
		close(started)
	}
	if released != nil {
		select {
		case <-released:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return stopErr
}

func (m *loopActionBinderSessionManager) Archive(context.Context, string, string) (*session.Info, error) {
	return &session.Info{}, nil
}

func (m *loopActionBinderSessionManager) singleCreateCall(t *testing.T) session.CreateOpts {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.createCalls) != 1 {
		t.Fatalf("Create call count = %d, want 1", len(m.createCalls))
	}
	return m.createCalls[0]
}

func (m *loopActionBinderSessionManager) createCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.createCalls)
}

func (m *loopActionBinderSessionManager) allCreateCalls() []session.CreateOpts {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]session.CreateOpts(nil), m.createCalls...)
}

func (m *loopActionBinderSessionManager) stopCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.stopIDs)
}

func (m *loopActionBinderSessionManager) cancelCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cancelIDs)
}

func (m *loopActionBinderSessionManager) singleStopID(t *testing.T) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.stopIDs) != 1 {
		t.Fatalf("Stop call count = %d, want 1", len(m.stopIDs))
	}
	return m.stopIDs[0]
}

func (m *loopActionBinderSessionManager) stopObservedCanceledContext() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Contains(m.stopSawCanceledContexts, true)
}

type loopActionBinderWorkspaceResolver struct {
	byID                    map[string]workspacepkg.ResolvedWorkspace
	byPath                  map[string]workspacepkg.ResolvedWorkspace
	resolveOrRegisterCalled *bool
}

func (r loopActionBinderWorkspaceResolver) Resolve(
	_ context.Context,
	idOrPath string,
) (workspacepkg.ResolvedWorkspace, error) {
	resolved, ok := r.byID[strings.TrimSpace(idOrPath)]
	if !ok {
		resolved, ok = r.byPath[strings.TrimSpace(idOrPath)]
	}
	if !ok {
		return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
	}
	return resolved, nil
}

func (r loopActionBinderWorkspaceResolver) ResolveForProfile(
	ctx context.Context,
	ref, name string,
) (workspacepkg.ResolvedWorkspace, error) {
	if name != "default" && name != "marketing" {
		return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
	}
	return r.Resolve(ctx, ref)
}

func (r loopActionBinderWorkspaceResolver) ResolveOrRegister(
	_ context.Context,
	path string,
) (workspacepkg.ResolvedWorkspace, error) {
	if r.resolveOrRegisterCalled != nil {
		*r.resolveOrRegisterCalled = true
	}
	resolved, ok := r.byPath[strings.TrimSpace(path)]
	if !ok {
		return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
	}
	return resolved, nil
}

func loopActionBinderWorkspace(t *testing.T, agents []compozyconfig.AgentDef) workspacepkg.ResolvedWorkspace {
	t.Helper()
	cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
	cfg.Defaults.Provider = "mock"

	cfg.Providers["mock"] = compozyconfig.ProviderConfig{Command: "mock-acp"}

	return workspacepkg.ResolvedWorkspace{
		ID:          "ws-loop",
		RootDir:     t.TempDir(),
		WorkspaceID: "ws-loop",
		Config:      cfg,
		Agents:      append([]compozyconfig.AgentDef(nil), agents...),
	}
}

type loopPromptResultSessionManager struct {
	events   []acp.AgentEvent
	onPrompt func(context.Context)
}

func (m loopPromptResultSessionManager) Create(context.Context, *session.CreateOpts) (*session.Session, error) {
	return nil, errors.New("unexpected Create call")
}

func (m loopPromptResultSessionManager) Status(context.Context, string) (*session.Info, error) {
	return nil, errors.New("unexpected Status call")
}

func (m loopPromptResultSessionManager) Prompt(
	ctx context.Context,
	_ string,
	_ string,
) (<-chan acp.AgentEvent, error) {
	if m.onPrompt != nil {
		m.onPrompt(ctx)
	}
	events := make(chan acp.AgentEvent, len(m.events))
	for _, event := range m.events {
		select {
		case events <- event:
		case <-ctx.Done():
			close(events)
			return nil, ctx.Err()
		}
	}
	close(events)
	return events, nil
}

func (m loopPromptResultSessionManager) PromptWithOpts(
	ctx context.Context,
	_ string,
	_ session.PromptOpts,
) (<-chan acp.AgentEvent, error) {
	return m.Prompt(ctx, "", "")
}

func (m loopPromptResultSessionManager) CancelPrompt(
	context.Context,
	string,
) (session.PromptCancelResult, error) {
	return session.PromptCancelResult{}, errors.New("unexpected CancelPrompt call")
}

func (m loopPromptResultSessionManager) StopWithCause(
	context.Context,
	string,
	session.StopCause,
	string,
) error {
	return errors.New("unexpected StopWithCause call")
}

func loopJudgeWorkSourcesForTest(
	t *testing.T,
	runner *loopGateJudgeRunner,
	sessionID, runID string,
) sessionWorkSources {
	t.Helper()
	ctx := t.Context()
	registry, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), "compozy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := registry.Close(context.Background()); err != nil {
			t.Errorf("close judge work store: %v", err)
		}
	})
	now := time.Now().UTC()
	if _, err := registry.DB().ExecContext(ctx, `INSERT INTO loop_runs
		(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json, created_at)
		VALUES (?, ?, 'ws-loop', 'judge-work', 'running', ?, '{}', ?)`,
		runID, store.DefaultProfileID, store.FormatTimestamp(now), store.FormatTimestamp(now)); err != nil {
		t.Fatal(err)
	}
	homePaths := testHomePaths(t)
	if err := store.WriteSessionMeta(
		store.SessionMetaFile(filepath.Join(homePaths.SessionsDir, sessionID)),
		&store.SessionMeta{
			ID: sessionID, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-loop",
			AgentName: "loop-judge", Provider: "mock", State: string(session.StateStopped),
			RuntimeStatus: store.SessionRuntimeUnbound, CreatedAt: now, UpdatedAt: now,
		},
	); err != nil {
		t.Fatal(err)
	}
	manager, err := session.NewManager(session.WithHomePaths(homePaths), session.WithLogger(discardLogger()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.Background()); err != nil {
			t.Errorf("shutdown judge work manager: %v", err)
		}
	})
	return sessionWorkSources{
		state: &bootState{registry: registry, loops: &loopRuntime{judges: runner}}, manager: manager,
	}
}

func loopJudgeRunnerForTest(
	t *testing.T,
	sessions *loopActionBinderSessionManager,
) *loopGateJudgeRunner {
	t.Helper()
	resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{{
		Name:        "loop-judge",
		Provider:    "mock",
		Prompt:      "Judge the loop gate.",
		Permissions: string(compozyconfig.PermissionModeApproveAll),
	}})
	return &loopGateJudgeRunner{
		sessions: sessions,
		policyGate: &loopSessionPolicyGate{
			workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
			},
		},
		executions: newLoopJudgeExecutionRegistry(),
	}
}

func loopJudgeRequestForTest() gate.JudgeRequest {
	return gate.JudgeRequest{
		GateID:        "quality-gate",
		CriterionID:   "review",
		Attempt:       1,
		CorrelationID: "goal-judge:test",
		WorkspaceID:   "ws-loop",
		Agent:         "loop-judge",
		Rubric:        "Review the evidence.",
	}
}

func (m *loopActionBinderSessionManager) singlePromptCall(t *testing.T) session.PromptOpts {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.promptCalls) != 1 {
		t.Fatalf("PromptWithOpts call count = %d, want 1", len(m.promptCalls))
	}
	return m.promptCalls[0]
}
func TestCollectLoopPromptResultProviderFailures(t *testing.T) {
	t.Parallel()

	for _, response := range []struct {
		name string
		text string
	}{
		{name: "Should reject a canceled prompt with no output"},
		{name: "Should reject a canceled prompt with partial output", text: `{"status":`},
		{name: "Should reject a canceled prompt with complete output", text: `{"status":"ok"}`},
	} {
		t.Run(response.name, func(t *testing.T) {
			t.Parallel()

			sessions := &loopActionBinderSessionManager{
				events: []acp.AgentEvent{
					{Type: acp.EventTypeAgentMessage, Text: response.text},
					{
						Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonCancelled,
						Usage: &acp.TokenUsage{TotalTokens: new(int64(27))},
					},
				},
			}
			result, err := collectLoopPromptResult(
				t.Context(), sessions, "sess-canceled", looppkg.ActionPromptRequest{Message: "Write the handoff"},
			)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled prompt error = %v, want context.Canceled", err)
			}
			if result.Text != "" || result.TokensUsed != 27 || !result.TokensReported {
				t.Fatalf("canceled result = %#v, want retained usage without an action answer", result)
			}
			safe, ok := errors.AsType[looppkg.SafeActionFailureProvider](err)
			if !ok || safe.SafeActionFailure().Code != string(store.FailureCanceled) {
				t.Fatalf("canceled prompt error = %v, want safe cancellation failure", err)
			}
		})
	}

	t.Run("Should preserve valid model response with non-JSON text for output validation", func(t *testing.T) {
		t.Parallel()
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{Type: acp.EventTypeAgentMessage, Text: `not a json object`},
			},
		}
		res, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err != nil {
			t.Fatalf("collectLoopPromptResult() error = %v", err)
		}
		if res.Text != `not a json object` {
			t.Fatalf("res.Text = %q, want 'not a json object'", res.Text)
		}
	})

	t.Run("Should return structured action failure instead of text on provider prompt failure", func(t *testing.T) {
		t.Parallel()
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{
					Type:  acp.EventTypeError,
					Error: "You've hit your usage limit with codex",
					Failure: &store.SessionFailure{
						Kind:    store.FailurePrompt,
						Summary: "You've hit your usage limit with codex",
					},
					Text: "You've hit your usage limit with codex",
				},
			},
		}
		_, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err == nil {
			t.Fatal("collectLoopPromptResult() error = nil, want quota error")
		}
		safeErr, ok := err.(looppkg.SafeActionFailureProvider)
		if !ok {
			t.Fatalf("err is not SafeActionFailureProvider: %T (%v)", err, err)
		}
		failure := safeErr.SafeActionFailure()
		if failure.Code != "quota_exceeded" {
			t.Fatalf("failure.Code = %q, want quota_exceeded", failure.Code)
		}
		if !strings.Contains(failure.Cause, "usage limit") {
			t.Fatalf("failure.Cause = %q, want usage limit", failure.Cause)
		}
	})

	t.Run("Should return structured auth failure on provider auth failure", func(t *testing.T) {
		t.Parallel()
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{
					Type:  acp.EventTypeError,
					Error: "Failed to authenticate: OAuth session expired and could not be refreshed",
					Failure: &store.SessionFailure{
						Kind:    store.FailurePrompt,
						Summary: "Failed to authenticate: OAuth session expired and could not be refreshed",
					},
					Text: "Failed to authenticate: OAuth session expired and could not be refreshed",
				},
			},
		}
		_, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err == nil {
			t.Fatal("collectLoopPromptResult() error = nil, want auth error")
		}
		safeErr, ok := err.(looppkg.SafeActionFailureProvider)
		if !ok {
			t.Fatalf("err is not SafeActionFailureProvider: %T (%v)", err, err)
		}
		failure := safeErr.SafeActionFailure()
		if failure.Code != "provider_auth_failure" {
			t.Fatalf("failure.Code = %q, want provider_auth_failure", failure.Code)
		}
	})

	for _, tc := range []struct{ name, text, code string }{
		{
			"Should report a session limit as an exhausted quota",
			"You've hit your session limit · resets 9:50pm (UTC)", "quota_exceeded",
		},
		{
			"Should trust the class of the ACP layer over the text",
			"Too much traffic; provider_failure_kind=rate_limited; next_action=retry; retry_at=2026-11-10T21:50:00Z",
			"quota_exceeded",
		},
		{
			"Should report the sign-in class of the ACP layer as an auth failure",
			"Session needs a person; provider_failure_kind=not_authenticated; next_action=login",
			"provider_auth_failure",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sessions := &loopActionBinderSessionManager{events: []acp.AgentEvent{{
				Type: acp.EventTypeError, Error: tc.text,
				Failure: &store.SessionFailure{Kind: store.FailurePrompt, Summary: tc.text},
			}}}
			_, err := collectLoopPromptResult(
				t.Context(), sessions, "sess-limited", looppkg.ActionPromptRequest{Message: "hello"},
			)
			safe, ok := errors.AsType[looppkg.SafeActionFailureProvider](err)
			if !ok || safe.SafeActionFailure().Code != tc.code {
				t.Fatalf("collectLoopPromptResult() error = %v, want code %s", err, tc.code)
			}
		})
	}

	t.Run("Should preserve prompt failure for model token limit errors", func(t *testing.T) {
		t.Parallel()
		const diagnostic = "maximum token count exceeded for the model context window"
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{
					Type:  acp.EventTypeError,
					Error: diagnostic,
					Failure: &store.SessionFailure{
						Kind:    store.FailurePrompt,
						Summary: diagnostic,
					},
					Text: diagnostic,
				},
			},
		}
		_, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err == nil {
			t.Fatal("collectLoopPromptResult() error = nil, want prompt error")
		}
		safeErr, ok := err.(looppkg.SafeActionFailureProvider)
		if !ok {
			t.Fatalf("err is not SafeActionFailureProvider: %T (%v)", err, err)
		}
		failure := safeErr.SafeActionFailure()
		if failure.Code != "prompt_failure" {
			t.Fatalf("failure.Code = %q, want prompt_failure", failure.Code)
		}
	})

	t.Run("Should return transport failure on ACP transport or protocol failure", func(t *testing.T) {
		t.Parallel()
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{
					Type: acp.EventTypeError,
					Failure: &store.SessionFailure{
						Kind:    store.FailureTransport,
						Summary: "peer disconnected before response",
					},
					Text: "peer disconnected",
				},
			},
		}
		_, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err == nil {
			t.Fatal("collectLoopPromptResult() error = nil, want transport error")
		}
		safeErr, ok := err.(looppkg.SafeActionFailureProvider)
		if !ok {
			t.Fatalf("err is not SafeActionFailureProvider: %T (%v)", err, err)
		}
		failure := safeErr.SafeActionFailure()
		if failure.Code != "transport_failure" {
			t.Fatalf("failure.Code = %q, want transport_failure", failure.Code)
		}
	})

	t.Run("Should return refusal action failure on model refusal", func(t *testing.T) {
		t.Parallel()
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{
					PromptStopReason: acp.PromptStopReasonRefusal,
					Text:             "I cannot assist with that request",
				},
			},
		}
		_, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err == nil {
			t.Fatal("collectLoopPromptResult() error = nil, want refusal error")
		}
		safeErr, ok := err.(looppkg.SafeActionFailureProvider)
		if !ok {
			t.Fatalf("err is not SafeActionFailureProvider: %T (%v)", err, err)
		}
		failure := safeErr.SafeActionFailure()
		if failure.Code != "model_refusal" {
			t.Fatalf("failure.Code = %q, want model_refusal", failure.Code)
		}
	})

	t.Run("Should preserve first prompt stop reason when multiple stop reasons occur", func(t *testing.T) {
		t.Parallel()
		sessions := &loopActionBinderSessionManager{
			events: []acp.AgentEvent{
				{
					PromptStopReason: acp.PromptStopReasonRefusal,
					Text:             "I cannot assist with that request",
				},
				{
					PromptStopReason: acp.PromptStopReasonEndTurn,
					Text:             "",
				},
			},
		}
		_, err := collectLoopPromptResult(
			t.Context(),
			sessions,
			"sess-1",
			looppkg.ActionPromptRequest{Message: "hello"},
		)
		if err == nil {
			t.Fatal("collectLoopPromptResult() error = nil, want refusal error")
		}
		safeErr, ok := err.(looppkg.SafeActionFailureProvider)
		if !ok {
			t.Fatalf("err is not SafeActionFailureProvider: %T (%v)", err, err)
		}
		failure := safeErr.SafeActionFailure()
		if failure.Code != "model_refusal" {
			t.Fatalf("failure.Code = %q, want model_refusal (first stop reason must be preserved)", failure.Code)
		}
	})
}
func TestLoopActionSessionBinderACPOptionsPropagation(t *testing.T) {
	t.Run("Should filter unconfirmed options without adding inherited selections", func(t *testing.T) {
		t.Parallel()
		binder := &loopActionSessionBinder{sessions: &loopActionBinderSessionManager{
			statusInfo: &session.Info{
				ACPCapsKnown: true,
				ACPOptions: []acp.SessionConfigOptionSelection{
					{ID: "mode", ValueID: "bypassPermissions"},
					{ID: "thinking", BoolValue: new(true)},
				},
				ACPCaps: acp.Caps{ConfigOptions: []acp.SessionConfigOption{
					{ID: "mode", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "bypassPermissions"},
					{ID: "thinking", Kind: acp.SessionConfigOptionKindBoolean, CurrentBool: new(true)},
				}},
			},
		}}
		binding, err := binder.projectActionBindingSpeed(t.Context(), looppkg.ActionSessionBinding{
			SessionID: "session", AppliedRuntime: looppkg.RuntimeSpec{
				ACPOptions: []looppkg.ACPOptionSelection{
					{ID: "thinking", BoolValue: new(true)},
					{ID: "context", ValueID: "large"},
				},
			},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		options := binding.AppliedRuntime.ACPOptions
		if len(options) != 1 || options[0].ID != "thinking" || options[0].BoolValue == nil || !*options[0].BoolValue {
			t.Fatalf("applied options = %#v, want only confirmed requested thinking", options)
		}
	})

	t.Run("Should not report requested Fast when provider support is absent", func(t *testing.T) {
		t.Parallel()
		resolution := &speedpkg.Resolution{
			Requested: speedpkg.SpeedFast,
			Status:    speedpkg.ResolutionUnsupported,
			Reason:    speedpkg.ReasonCapabilityAbsent,
		}
		binder := &loopActionSessionBinder{sessions: &loopActionBinderSessionManager{
			statusInfo: &session.Info{SpeedResolution: resolution},
		}}
		binding, err := binder.projectActionBindingSpeed(t.Context(), looppkg.ActionSessionBinding{
			SessionID: "session", AppliedRuntime: looppkg.RuntimeSpec{Speed: speedpkg.SpeedFast},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if binding.AppliedRuntime.Speed != "" || binding.SpeedResolution.Status != speedpkg.ResolutionUnsupported {
			t.Fatalf("binding = %#v, want unsupported without an applied speed", binding)
		}
	})
	t.Parallel()

	t.Run("Should discard full access mode when loop permissions are restricted", func(t *testing.T) {
		t.Parallel()
		agent := compozyconfig.AgentDef{
			Name: "restricted-worker", Provider: "codex", Prompt: "Work.",
			Permissions: string(compozyconfig.PermissionModeApproveReads),
		}
		agent.SetACPOptions([]compozyconfig.ACPOptionSelection{{ID: "mode", ValueID: "agent-full-access"}})
		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{agent})
		gate := &loopSessionPolicyGate{workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
		}}
		opts := session.CreateOpts{Workspace: "ws-loop"}
		if _, err := gate.applyResolved(t.Context(), &opts, agent.Name, nil); err != nil {
			t.Fatalf("applyResolved() error = %v", err)
		}
		if opts.Permissions != compozyconfig.PermissionModeApproveReads || len(opts.ACPOptions) != 0 {
			t.Fatalf("restricted CreateOpts = %#v, want approve-reads without full access mode", opts)
		}
	})

	t.Run("Should propagate agent default ACP options into session creation opts", func(t *testing.T) {
		t.Parallel()
		agent := compozyconfig.AgentDef{
			Name:     "opt-worker",
			Provider: "mock",
			Model:    "mock-model",
			Prompt:   "Work.",
		}
		agent.SetACPOptions([]compozyconfig.ACPOptionSelection{
			{ID: "thinking", ValueID: "high"},
			{ID: "context_window", ValueID: "1m"},
		})
		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{agent})
		sessions := &loopActionBinderSessionManager{sessionID: "sess-opt"}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: looppkg.WorkspaceID("ws-loop"),
			LoopRunID:   looppkg.RunID("loop-run-opt"),
			Agent:       "opt-worker",
			Handle:      "worker",
		})
		if err != nil {
			t.Fatalf("BindActionSession() error = %v", err)
		}
		createCall := sessions.singleCreateCall(t)
		if len(createCall.ACPOptions) != 2 {
			t.Fatalf("CreateOpts.ACPOptions = %#v, want 2 options", createCall.ACPOptions)
		}
		if createCall.ACPOptions[0].ID != "context_window" || createCall.ACPOptions[0].ValueID != "1m" {
			t.Fatalf("ACPOptions[0] = %#v, want context_window=1m", createCall.ACPOptions[0])
		}
		if createCall.ACPOptions[1].ID != "thinking" || createCall.ACPOptions[1].ValueID != "high" {
			t.Fatalf("ACPOptions[1] = %#v, want thinking=high", createCall.ACPOptions[1])
		}
	})

	t.Run("Should override agent defaults with explicit runtime ACP options by option ID", func(t *testing.T) {
		t.Parallel()
		agent := compozyconfig.AgentDef{
			Name:     "override-worker",
			Provider: "mock",
			Model:    "mock-model",
			Prompt:   "Work.",
		}
		agent.SetACPOptions([]compozyconfig.ACPOptionSelection{
			{ID: "thinking", ValueID: "low"},
			{ID: "fast_mode", BoolValue: new(bool)},
		})
		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{agent})
		sessions := &loopActionBinderSessionManager{sessionID: "sess-override"}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: looppkg.WorkspaceID("ws-loop"),
			LoopRunID:   looppkg.RunID("loop-run-override"),
			Agent:       "override-worker",
			Handle:      "worker",
			Runtime: &looppkg.RuntimeSpec{
				ACPOptions: []dsl.ACPOptionSelection{
					{ID: "thinking", ValueID: "max"},
					{ID: "fast_mode", BoolValue: new(true)},
				},
			},
		})
		if err != nil {
			t.Fatalf("BindActionSession() error = %v", err)
		}
		createCall := sessions.singleCreateCall(t)
		if len(createCall.ACPOptions) != 2 {
			t.Fatalf("CreateOpts.ACPOptions = %#v, want 2 options", createCall.ACPOptions)
		}
		if createCall.ACPOptions[1].ID != "thinking" || createCall.ACPOptions[1].ValueID != "max" {
			t.Fatalf("ACPOptions[1] = %#v, want thinking=max", createCall.ACPOptions[1])
		}
		if createCall.ACPOptions[0].ID != "fast_mode" || createCall.ACPOptions[0].BoolValue == nil ||
			!*createCall.ACPOptions[0].BoolValue {
			t.Fatalf("ACPOptions[0] = %#v, want fast_mode=true", createCall.ACPOptions[0])
		}
	})

	t.Run("Should resolve speed propagation from agent definition", func(t *testing.T) {
		t.Parallel()
		agent := compozyconfig.AgentDef{
			Name:     "speed-worker",
			Provider: "mock",
			Model:    "mock-model",
			Prompt:   "Speedy.",
		}
		agent.SetSpeed(speedpkg.SpeedFast)
		resolved := loopActionBinderWorkspace(t, []compozyconfig.AgentDef{agent})
		sessions := &loopActionBinderSessionManager{sessionID: "sess-speed"}
		binder := &loopActionSessionBinder{
			sessions: sessions,
			policyGate: &loopSessionPolicyGate{
				workspaceResolver: loopActionBinderWorkspaceResolver{
					byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
				},
			},
		}

		_, err := binder.BindActionSession(t.Context(), looppkg.ActionSessionBindRequest{
			WorkspaceID: looppkg.WorkspaceID("ws-loop"),
			LoopRunID:   looppkg.RunID("loop-run-speed"),
			Agent:       "speed-worker",
			Handle:      "speedy",
		})
		if err != nil {
			t.Fatalf("BindActionSession() error = %v", err)
		}
		createCall := sessions.singleCreateCall(t)
		if createCall.Speed != "fast" {
			t.Fatalf("createCall.Speed = %q, want fast", createCall.Speed)
		}
	})
}

// Loop policy resolution owns selecting the resource layer before resolving an Agent.
func TestLoopSessionPolicyProfile(t *testing.T) {
	t.Parallel()
	for _, byPath := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should resolve the owning Profile policy with path %t", byPath), func(t *testing.T) {
			t.Parallel()
			scoped := loopActionBinderWorkspace(
				t,
				[]compozyconfig.AgentDef{
					{Name: "profile-worker", Provider: "mock", Prompt: "Work", Permissions: "deny-all"},
				},
			)
			scoped.ProfileID = "profile-engineering"
			resolver := &loopPolicyProfileWorkspaceResolver{scoped: scoped}
			gate := &loopSessionPolicyGate{
				workspaceResolver: resolver,
				profileNames:      loopProfileNameResolverStub{"profile-engineering": "engineering"},
			}
			opts := session.CreateOpts{ProfileID: "profile-engineering", Workspace: "ws-loop"}
			if byPath {
				opts.Workspace = ""
				opts.WorkspacePath = scoped.RootDir
			}
			result, err := gate.applyResolved(t.Context(), &opts, "profile-worker", nil)
			if err != nil {
				t.Fatal(err)
			}
			if result.workspace.ProfileID != opts.ProfileID || opts.Permissions != compozyconfig.PermissionModeDenyAll {
				t.Fatalf(
					"wrong profile or policy: workspace=%q permissions=%q",
					result.workspace.ProfileID,
					opts.Permissions,
				)
			}
		})
	}
	t.Run("Should refuse an unknown Profile even when the Agent exists globally", func(t *testing.T) {
		t.Parallel()
		resolved := loopActionBinderWorkspace(
			t,
			[]compozyconfig.AgentDef{{Name: "profile-worker", Provider: "mock", Prompt: "Work"}},
		)
		gate := &loopSessionPolicyGate{
			workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{"ws-loop": resolved},
			},
			profileNames: loopProfileNameResolverStub{},
		}
		opts := session.CreateOpts{ProfileID: "profile-missing", Workspace: "ws-loop"}
		if _, err := gate.applyResolved(
			t.Context(),
			&opts,
			"profile-worker",
			nil,
		); err == nil ||
			!strings.Contains(err.Error(), "profile not found") {
			t.Fatalf("error = %v, want profile not found", err)
		}
	})
}

type loopPolicyProfileWorkspaceResolver struct {
	loopActionBinderWorkspaceResolver
	scoped workspacepkg.ResolvedWorkspace
}

func (r *loopPolicyProfileWorkspaceResolver) ResolveForProfile(
	_ context.Context,
	ref, name string,
) (workspacepkg.ResolvedWorkspace, error) {
	if name != "engineering" || (ref != "ws-loop" && ref != r.scoped.RootDir) {
		return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
	}
	return r.scoped, nil
}

// Invariant: ongoing leases and admitted waits are fresh, but reads cannot renew expired evidence.
// Owner: daemon Loop supervision adapter; canonical runtime adapters suite.
func TestSessionLoopWorkFreshness(t *testing.T) {
	t.Parallel()
	t.Run("Should bound ongoing and waiting work by durable evidence", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
		work := looppkg.SessionWork{
			RunID:      "run",
			Status:     looppkg.StatusRunning,
			Since:      now.Add(-time.Hour),
			LeaseUntil: now.Add(time.Minute),
		}
		signal := sessionLoopWorkSignal(work)
		if !signal.ValidUntil.Equal(work.LeaseUntil) || signal.AttentionReason != "" {
			t.Fatalf("ongoing lease = %#v", signal)
		}
		work.LeaseUntil = now.Add(-time.Second)
		signal = sessionLoopWorkSignal(work)
		if !signal.ValidUntil.Before(now) || !signal.StaleAttention {
			t.Fatalf("expired lease renewed: %#v", signal)
		}
		deadline := now.Add(time.Hour)
		work.Waits = []looppkg.NodeWait{{ClaimState: looppkg.WaitClaimWaiting, ResumeAt: &deadline}}
		if signal = sessionLoopWorkSignal(
			work,
		); !signal.ValidUntil.Equal(
			deadline.Add(2 * defaultLoopMaintenanceInterval),
		) {
			t.Fatalf("wait freshness = %#v", signal)
		}
		work.NeedsAttention = true
		if signal = sessionLoopWorkSignal(work); signal.AttentionReason == "" {
			t.Fatal("quarantine lost attention")
		}
	})
}

func TestCreateOptionsFromProfileKeepsGrantCeiling(t *testing.T) {
	t.Parallel()
	for _, ceiling := range []string{"", workspaceaccess.Unrestricted} {
		t.Run("Should carry the persisted loop run ceiling "+ceiling+" into a pinned recreation", func(t *testing.T) {
			t.Parallel()
			opts := createOptionsFromProfile(
				looppkg.ActionSessionBindRequest{GrantCeiling: ceiling, LoopRunID: "run-origin"},
				store.SessionCreationProfile{ProfileID: "profile-a", AgentName: "coder", WorkspaceID: "ws-a"},
			)
			if opts.Origin.ID != "run-origin" || opts.Origin.Kind != workspaceaccess.ActorAutomation ||
				opts.Origin.Ceiling != ceiling {
				t.Fatalf("Origin = %#v, want automation origin with ceiling %q (USW BR-9)", opts.Origin, ceiling)
			}
		})
	}
}

func waitForLoopGateChildPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data))); parseErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("gate command child pid was not written to %s", path)
	return 0
}

func requireLoopGateProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if loopGateProcessReaped(t, pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("gate command descendant pid %d survived; want its process group reaped", pid)
}

// Recovery owns cleanup here: the old execution has no adapter waiter that
// could accidentally reap descendants on behalf of the fresh registry.
func testLoopGateManualRestartCleanup(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	//nolint:noctx // The test explicitly owns group termination and joins Wait.
	cmd := exec.Command("sh", "-c",
		`trap '' TERM; sh -c 'trap "" TERM; echo $$ > child.pid; while :; do sleep 1; done' & wait`)
	cmd.Dir = root
	_, cleanup, err := prepareLoopGateCommand(t.Context(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		if err := cmd.Wait(); err != nil {
			if _, signaled := errors.AsType[*exec.ExitError](err); !signaled {
				t.Error(err)
			}
		}
	}()
	t.Cleanup(func() {
		if err := procutil.KillCommandProcessGroupAndWait(cmd, time.Second); err != nil {
			t.Error(err)
		}
		testutil.Receive(t, "manual recovery supervisor joined", 5*time.Second, joined)
	})
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		t.Fatal(err)
	}
	processes := toolruntime.NewMemoryStore()
	if _, err := toolruntime.NewRegistry(processes).Register(t.Context(), toolruntime.RegisterConfig{
		Source: toolruntime.ProcessSourceSubprocess,
		Owner:  toolruntime.ProcessOwner{RunID: "loop-command"},
		PID:    cmd.Process.Pid, ProcessGroupID: cmd.Process.Pid,
	}); err != nil {
		t.Fatal(err)
	}
	childPID := waitForLoopGateChildPID(t, filepath.Join(root, "child.pid"))
	report, err := toolruntime.NewRegistry(processes).ReconcileBoot(t.Context())
	if err != nil || report.Interrupted != 1 || report.Stale != 0 {
		t.Fatalf("boot reconciliation = %#v, %v; want owned group cleanup", report, err)
	}
	requireLoopGateProcessGone(t, childPID)
	if err := procutil.WaitForProcessGroupIDExit(cmd.Process.Pid, time.Second); err != nil {
		t.Fatalf("gate group survived restart recovery: %v", err)
	}
}

func testLoopGateSupervisorDeath(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	processes := toolruntime.NewMemoryStore()
	runner := loopGateCommandRunner{
		workspaceResolver: loopActionBinderWorkspaceResolver{
			byID: map[string]workspacepkg.ResolvedWorkspace{
				"ws-command": {Workspace: workspacepkg.Workspace{ID: "ws-command", RootDir: root}},
			},
		},
		processRegistry: toolruntime.NewRegistry(processes),
	}
	ctx, cancel := context.WithCancel(t.Context())
	type commandOutcome struct {
		result gate.CommandResult
		err    error
	}
	finished := make(chan commandOutcome, 1)
	done := make(chan struct{})
	var record toolruntime.ProcessRecord
	t.Cleanup(func() {
		cancel()
		if record.ProcessGroupID > 0 {
			if err := procutil.KillProcessGroupIDAndWait(record.ProcessGroupID, time.Second); err != nil {
				t.Errorf("cleanup gate group: %v", err)
			}
		}
		testutil.Receive(t, "gate cleanup joined", 10*time.Second, done)
	})
	go func() {
		defer close(done)
		result, err := runner.RunCommand(ctx, gate.CommandRequest{
			WorkspaceID: "ws-command", LoopRunID: "loop-command",
			Command: `trap '' TERM; sh -c 'trap "" TERM; echo ready > child-ready; while :; do sleep 1; done' & wait`,
		})
		finished <- commandOutcome{result: result, err: err}
	}()
	testutil.Eventually(t, "registered gate and resistant descendant", 5*time.Second, func() bool {
		records, err := processes.ListProcessRecords(t.Context(), toolruntime.ProcessQuery{})
		if err != nil || len(records) != 1 {
			return false
		}
		record = records[0]
		_, err = os.Stat(filepath.Join(root, "child-ready"))
		return err == nil
	})
	process, err := os.FindProcess(record.PID)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	outcome := testutil.Receive(t, "gate completion", 10*time.Second, finished)
	if !errors.Is(outcome.err, errLoopGateSupervisorExited) {
		t.Fatalf("RunCommand() = %#v, %v; want lost supervisor error", outcome.result, outcome.err)
	}
	if err := procutil.WaitForProcessGroupIDExit(record.ProcessGroupID, time.Second); err != nil {
		t.Fatalf("gate group survived restart recovery: %v", err)
	}
}

// TestLoopGateDetachedPipeHolderProcess runs only in the authored command's
// helper process. Its child deliberately escapes the gate group while inheriting
// stdout/stderr; the parent test owns that child's explicit cleanup.
func TestLoopGateDetachedPipeHolderProcess(_ *testing.T) {
	if os.Getenv("COMPOZY_GATE_DETACHED_HOLDER") != "1" {
		return
	}
	//nolint:noctx // The subprocess must survive this helper's intentional exit.
	cmd := exec.Command("sh", "-c", "exec sleep 600")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile("detached.pid", []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		if killErr := cmd.Process.Kill(); killErr != nil {
			fmt.Fprintln(os.Stderr, killErr)
		}
		if _, waitErr := cmd.Process.Wait(); waitErr != nil {
			fmt.Fprintln(os.Stderr, waitErr)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
