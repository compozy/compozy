package daemon

import (
	"context"
	"testing"

	core "github.com/compozy/compozy/internal/api/core"
	looppkg "github.com/compozy/compozy/internal/loop"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// Invariant: the session tool projection exposes goal_report and goal_get exactly while a Goal
// prompt is bound. The decision is cached per projection epoch, so the transition appears once the
// epoch advances and never from a per-turn refresh. Owner: daemon native Goal availability.
func TestGoalToolProjectionShouldFollowBoundGoalPrompt(t *testing.T) {
	t.Parallel()

	const (
		workspaceID = "ws-goal-projection"
		sessionID   = "sess-goal-projection"
	)
	epoch := mcppkg.NewProjectionEpoch()
	bound := false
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
			return goalpkg.ToolReportTarget{PromptID: "prompt-goal-projection"}, bound, nil
		},
		getSessionGoalFn: func(context.Context, string, string) (*session.GoalSnapshot, error) {
			if !bound {
				return nil, nil
			}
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
	requireGoalTools := func(label string, want bool) {
		t.Helper()
		views := list(label)
		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDGoalGet,
			toolspkg.ToolIDGoalReport,
		} {
			if got := nativeToolViewByID(views, id) != nil; got != want {
				t.Fatalf("%s projection contains %s = %t, want %t", label, id, got, want)
			}
		}
	}

	// Each phase advances the epoch first so the projection observes the transition that the binder
	// owns; an unchanged epoch keeps serving the cached decision.
	requireGoalTools("without a bound prompt", false)
	if decision := goalReportAvailabilityForTest(t, registry, scope); decision.Available {
		t.Fatalf("goal_report availability outside the prompt = %#v, want unavailable", decision)
	}

	bound = true
	epoch.Advance()
	requireGoalTools("with a bound prompt", true)
	if decision := goalReportAvailabilityForTest(t, registry, scope); !decision.Available {
		t.Fatalf("goal_report availability inside the prompt = %#v, want available", decision)
	}

	bound = false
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
