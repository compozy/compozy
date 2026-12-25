package daemon

import (
	"context"
	"testing"
	"time"

	core "github.com/compozy/compozy/internal/api/core"
	looppkg "github.com/compozy/compozy/internal/loop"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// Invariant: report follows the active prompt while goal_get remains visible until clear.
// Owner: daemon native Goal availability.
func TestGoalToolProjectionShouldFollowBoundGoalPrompt(t *testing.T) {
	t.Parallel()

	t.Run("Should follow the prompt of a project session", func(t *testing.T) {
		t.Parallel()
		requireGoalToolsFollowBoundPrompt(t, "workspace-claim")
	})
	t.Run("Should follow the prompt of a User session", func(t *testing.T) {
		t.Parallel()
		requireGoalToolsFollowBoundPrompt(t, "")
	})
}

func requireGoalToolsFollowBoundPrompt(t *testing.T, workspaceID string) {
	t.Helper()

	const sessionID = "session-claim"
	epoch := mcppkg.NewProjectionEpoch()
	claimStore, owner := newManagedLifecycleClaimStore()
	claimStore.claimed = goalpkg.ClaimedPrompt{
		Checkpoint:    goalpkg.Checkpoint{Phase: "prompting"},
		DispatchToken: "token",
	}
	lifecycle := &loopGoalManagedInputLifecycle{store: claimStore, now: time.Now, binder: &loopActionSessionBinder{
		goalToolsChanged: func() { epoch.Advance() },
	}}
	loopService := &nativeLoopServiceStub{
		findGoalReportTargetFn: func(
			_ context.Context,
			gotWorkspace looppkg.WorkspaceID,
			gotSession string,
		) (goalpkg.ToolReportTarget, bool, error) {
			if string(gotWorkspace) != workspaceID || gotSession != sessionID {
				t.Fatalf("report target scope = %s/%s, want %s/%s",
					gotWorkspace, gotSession, workspaceID, sessionID)
			}
			return goalpkg.ToolReportTarget{
				PromptID: "prompt-goal-projection",
			}, claimStore.checkpoint.Phase == "prompting", nil
		},
		getSessionGoalFn: func(context.Context, string, string) (*session.GoalSnapshot, error) {
			return &session.GoalSnapshot{}, nil
		},
	}
	registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(
		t,
		&daemonNativeToolsDeps{
			Loops:           func() core.LoopService { return loopService },
			ProjectionEpoch: epoch.Current,
		},
		toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()),
		nil,
		toolspkg.WithProjectionGeneration(epoch.Snapshot),
	)
	scope := toolspkg.Scope{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
		AgentName:   "general",
	}
	list := func(label string) []toolspkg.ToolView {
		t.Helper()
		views, err := registry.List(t.Context(), scope)
		if err != nil {
			t.Fatalf("Registry.List(%s) error = %v", label, err)
		}
		return views
	}
	requireGoalTools := func(label string, report bool) {
		t.Helper()
		views := list(label)
		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDGoalGet,
			toolspkg.ToolIDGoalReport,
		} {
			want := id == toolspkg.ToolIDGoalGet || report
			if got := nativeToolViewByID(views, id) != nil; got != want {
				t.Fatalf("%s projection contains %s = %t, want %t", label, id, got, want)
			}
		}
	}

	// A visible Goal survives prompt settlement; only report availability follows the claim.
	requireGoalTools("without a bound prompt", false)
	if decision := goalReportAvailabilityForTest(t, registry, scope); decision.Available {
		t.Fatalf("goal_report availability outside the prompt = %#v, want unavailable", decision)
	}

	if _, err := lifecycle.BeginSubmission(t.Context(), session.ManagedInputClaim{Owner: owner}); err != nil {
		t.Fatalf("BeginSubmission() error = %v", err)
	}
	requireGoalTools("with a bound prompt", true)
	if decision := goalReportAvailabilityForTest(t, registry, scope); !decision.Available {
		t.Fatalf("goal_report availability inside the prompt = %#v, want available", decision)
	}

	claimStore.checkpoint.Phase = "judging"
	epoch.Advance()
	requireGoalTools("after the prompt settles", false)
	if decision := goalReportAvailabilityForTest(t, registry, scope); decision.Available {
		t.Fatalf("goal_report availability after settle = %#v, want unavailable", decision)
	}
}

// goalReportAvailabilityForTest resolves the diagnostic availability of goal_report for one scope.
func goalReportAvailabilityForTest(
	t *testing.T,
	registry *toolspkg.RuntimeRegistry,
	scope toolspkg.Scope,
) toolspkg.Availability {
	t.Helper()
	view, err := registry.DiagnosticGet(t.Context(), scope, toolspkg.ToolIDGoalReport)
	if err != nil {
		t.Fatalf("Registry.DiagnosticGet(goal_report) error = %v", err)
	}
	return view.Availability
}
