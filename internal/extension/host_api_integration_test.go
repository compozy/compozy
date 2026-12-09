//go:build integration

package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	observepkg "github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	taskpkg "github.com/compozy/compozy/internal/task"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/worktree"
)

func withHostAPIHooks(hooks *hookspkg.Hooks) hostAPITestEnvOption {
	return func(cfg *hostAPITestEnvConfig) {
		cfg.hooks = hooks
	}
}

func (d *hostAPIFakeDriver) promptCalls() []acp.PromptRequest {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]acp.PromptRequest(nil), d.promptLog...)
}

func TestHostAPIIntegrationSessionLifecycleThroughHostAPI(t *testing.T) {
	t.Run("Should project the prompt-selected runtime through session status", func(t *testing.T) {
		env := newHostAPITestEnv(t)
		env.grant(
			"ext-integration",
			[]string{"sessions/create", "sessions/prompt", "sessions/status", "sessions/events"},
			[]string{"session.write", "session.read"},
		)

		createResult, err := env.call(t, "ext-integration", "sessions/create", map[string]string{
			"agent":     "coder",
			"workspace": env.workspaceID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/create) error = %v", err)
		}

		var created hostAPISessionCreateResult
		decodeResult(t, createResult, &created)
		if created.SessionID == "" {
			t.Fatal("sessions/create session_id = empty, want non-empty")
		}
		prompt, err := env.submitPromptWithRuntime(
			t,
			"ext-integration",
			created.SessionID,
			"integration prompt",
			&apicontract.PromptRuntimeSelectionPayload{Provider: "fake-alt"},
		)
		if err != nil {
			t.Fatalf("submitPrompt() error = %v", err)
		}
		if prompt.TurnID == "" {
			t.Fatal("sessions/prompt turn_id = empty, want non-empty")
		}

		statusResult, err := env.call(t, "ext-integration", "sessions/status", map[string]string{
			"workspace_id": env.workspaceID,
			"session_id":   created.SessionID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/status) error = %v", err)
		}

		var status hostAPISessionStatus
		decodeResult(t, statusResult, &status)
		if status.State == "" {
			t.Fatal("sessions/status state = empty, want non-empty")
		}
		if status.Runtime.Effective == nil || status.Runtime.Effective.Provider != "fake-alt" {
			t.Fatalf(
				"sessions/status runtime = %#v effective = %#v, want effective fake-alt provider",
				status.Runtime,
				status.Runtime.Effective,
			)
		}

		eventsResult, err := env.call(t, "ext-integration", "sessions/events", map[string]any{
			"workspace_id": env.workspaceID,
			"session_id":   created.SessionID,
			"turn_id":      prompt.TurnID,
			"limit":        10,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/events) error = %v", err)
		}

		var events []hostAPISessionEvent
		decodeResult(t, eventsResult, &events)
		if len(events) == 0 {
			t.Fatal("sessions/events len = 0, want prompt events")
		}
	})
}

func TestHostAPIIntegrationSecondResourceSessionInvalidatesOlderNonce(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/snapshot"},
		[]string{"resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	firstNonce := "nonce-first"
	env.activateResourceSession(t, "ext-resources", firstNonce)
	if _, err := env.callResource(t, "ext-resources", firstNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	secondNonce := "nonce-second"
	env.activateResourceSession(t, "ext-resources", secondNonce)

	if _, err := env.callResource(t, "ext-resources", secondNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace v2", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("second Handle(resources/snapshot) error = %v", err)
	}

	_, err := env.callResource(t, "ext-resources", firstNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "stale workspace search", "extension"),
			},
		},
	})
	assertRPCErrorCode(t, err, 409)
}

func TestHostAPIIntegrationResourceSnapshotReplacesToolSetAndRemovesStaleTools(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/list", "resources/snapshot"},
		[]string{"resources.read", "resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	sessionNonce := "nonce-replace"
	env.activateResourceSession(t, "ext-resources", sessionNonce)

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "lookup",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("lookup", "lookup workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("second Handle(resources/snapshot) error = %v", err)
	}

	listResult, err := env.callResource(t, "ext-resources", sessionNonce, "resources/list", map[string]any{
		"kind": "tool",
	})
	if err != nil {
		t.Fatalf("Handle(resources/list) error = %v", err)
	}

	var listed []hostAPIResourceRecord
	decodeResult(t, listResult, &listed)
	if got, want := len(listed), 1; got != want {
		t.Fatalf("len(resources/list) = %d, want %d", got, want)
	}
	if got, want := listed[0].ID, "lookup"; got != want {
		t.Fatalf("resources/list[0].ID = %q, want %q", got, want)
	}
}

func TestHostAPIIntegrationExtensionCanCreateTaskAndEnqueueRun(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant(
		"ext-tasks",
		[]string{"tasks/create", "tasks/get", "tasks/runs/enqueue"},
		[]string{"task.write", "task.read"},
	)

	createResult, err := env.callFromWorkspace(t, "ext-tasks", "tasks/create", map[string]any{
		"scope":     taskpkg.ScopeWorkspace,
		"workspace": env.workspaceID,
		"title":     "Extension-created task",
	})
	if err != nil {
		t.Fatalf("Handle(tasks/create) error = %v", err)
	}

	var created apicontract.TaskPayload
	decodeResult(t, createResult, &created)
	if created.ID == "" {
		t.Fatal("tasks/create id = empty, want non-empty")
	}

	enqueueResult, err := env.callFromWorkspace(t, "ext-tasks", "tasks/runs/enqueue", map[string]any{
		"task_id":         created.ID,
		"idempotency_key": "enqueue-int",
	})
	if err != nil {
		t.Fatalf("Handle(tasks/runs/enqueue) error = %v", err)
	}

	var run apicontract.TaskRunPayload
	decodeResult(t, enqueueResult, &run)
	if run.ID == "" {
		t.Fatal("tasks/runs/enqueue id = empty, want non-empty")
	}
	if got, want := run.Status, taskpkg.TaskRunStatusQueued; got != want {
		t.Fatalf("tasks/runs/enqueue status = %q, want %q", got, want)
	}

	storedTask, err := env.registry.GetTask(testutil.Context(t), created.ID)
	if err != nil {
		t.Fatalf("registry.GetTask(%q) error = %v", created.ID, err)
	}
	if got, want := storedTask.CreatedBy.Kind, taskpkg.ActorKindExtension; got != want {
		t.Fatalf("storedTask.CreatedBy.Kind = %q, want %q", got, want)
	}
	if got, want := storedTask.CreatedBy.Ref, "ext-tasks"; got != want {
		t.Fatalf("storedTask.CreatedBy.Ref = %q, want %q", got, want)
	}

	storedRun, err := env.registry.GetTaskRun(testutil.Context(t), run.ID)
	if err != nil {
		t.Fatalf("registry.GetTaskRun(%q) error = %v", run.ID, err)
	}
	if got, want := storedRun.Origin.Kind, taskpkg.OriginKindExtension; got != want {
		t.Fatalf("storedRun.Origin.Kind = %q, want %q", got, want)
	}
	if got, want := storedRun.Origin.Ref, "ext-tasks"; got != want {
		t.Fatalf("storedRun.Origin.Ref = %q, want %q", got, want)
	}

	getResult, err := env.callFromWorkspace(t, "ext-tasks", "tasks/get", map[string]any{"id": created.ID})
	if err != nil {
		t.Fatalf("Handle(tasks/get) error = %v", err)
	}

	var detail apicontract.TaskDetailPayload
	decodeResult(t, getResult, &detail)
	if got, want := len(detail.Runs), 1; got != want {
		t.Fatalf("len(tasks/get.runs) = %d, want %d", got, want)
	}
	if got, want := detail.Runs[0].ID, run.ID; got != want {
		t.Fatalf("tasks/get.runs[0].ID = %q, want %q", got, want)
	}
}

func TestHostAPIIntegrationStartRunAllocatesDedicatedSession(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant(
		"ext-tasks",
		[]string{"tasks/create", "tasks/runs/enqueue", "tasks/runs/start"},
		[]string{"task.write"},
	)

	createResult, err := env.callFromWorkspace(t, "ext-tasks", "tasks/create", map[string]any{
		"scope":     taskpkg.ScopeWorkspace,
		"workspace": env.workspaceID,
		"title":     "Executable extension task",
	})
	if err != nil {
		t.Fatalf("Handle(tasks/create) error = %v", err)
	}

	var created apicontract.TaskPayload
	decodeResult(t, createResult, &created)

	enqueueResult, err := env.callFromWorkspace(t, "ext-tasks", "tasks/runs/enqueue", map[string]any{
		"task_id":         created.ID,
		"idempotency_key": "enqueue-start-int",
	})
	if err != nil {
		t.Fatalf("Handle(tasks/runs/enqueue) error = %v", err)
	}

	var queued apicontract.TaskRunPayload
	decodeResult(t, enqueueResult, &queued)

	startResult, err := env.callFromWorkspace(t, "ext-tasks", "tasks/runs/start", map[string]any{
		"id":              queued.ID,
		"idempotency_key": "start-start-int",
	})
	if err != nil {
		t.Fatalf("Handle(tasks/runs/start) error = %v", err)
	}

	var started apicontract.TaskRunPayload
	decodeResult(t, startResult, &started)
	if got, want := started.Status, taskpkg.TaskRunStatusRunning; got != want {
		t.Fatalf("tasks/runs/start status = %q, want %q", got, want)
	}
	if started.SessionID == "" {
		t.Fatal("tasks/runs/start session_id = empty, want non-empty")
	}

	info, err := env.sessions.Status(testutil.Context(t), started.SessionID)
	if err != nil {
		t.Fatalf("sessions.Status(%q) error = %v", started.SessionID, err)
	}
	if got, want := info.WorkspaceID, env.workspaceID; got != want {
		t.Fatalf("session.WorkspaceID = %q, want %q", got, want)
	}
	if got, want := info.Type, session.SessionTypeSystem; got != want {
		t.Fatalf("session.Type = %q, want %q", got, want)
	}
	if got, want := info.State, session.StateActive; got != want {
		t.Fatalf("session.State = %q, want %q", got, want)
	}
}

func TestHostAPIIntegrationTaskReadAndAggregateSurfaces(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant(
		"ext-reader",
		[]string{
			"tasks",
			"tasks/get",
			"tasks/runs/get",
			"tasks/timeline",
			"tasks/tree",
			"tasks/dashboard",
			"tasks/inbox",
		},
		[]string{"task.read"},
	)

	actor := mustExtensionTaskActorContext(t, "seed-writer", env.workspaceID)
	root, err := env.tasks.CreateTask(testutil.Context(t), taskpkg.CreateTask{
		ProfileID:   storepkg.DefaultProfileID,
		Scope:       taskpkg.ScopeWorkspace,
		WorkspaceID: env.workspaceID,
		Title:       "Integration root",
	}, actor)
	if err != nil {
		t.Fatalf("tasks.CreateTask(root) error = %v", err)
	}

	child, err := env.tasks.CreateChildTask(testutil.Context(t), root.ID, taskpkg.CreateTask{
		ProfileID:   storepkg.DefaultProfileID,
		Scope:       taskpkg.ScopeWorkspace,
		WorkspaceID: env.workspaceID,
		Title:       "Integration child",
		Owner: &taskpkg.Ownership{
			Kind: taskpkg.OwnerKindExtension,
			Ref:  "ext-reader",
		},
	}, actor)
	if err != nil {
		t.Fatalf("tasks.CreateChildTask(child) error = %v", err)
	}

	approvalTask, err := env.tasks.CreateTask(testutil.Context(t), taskpkg.CreateTask{
		ProfileID:      storepkg.DefaultProfileID,
		Scope:          taskpkg.ScopeWorkspace,
		WorkspaceID:    env.workspaceID,
		Title:          "Integration approval",
		ApprovalPolicy: taskpkg.ApprovalPolicyManual,
		Owner: &taskpkg.Ownership{
			Kind: taskpkg.OwnerKindExtension,
			Ref:  "ext-reader",
		},
	}, actor)
	if err != nil {
		t.Fatalf("tasks.CreateTask(approval) error = %v", err)
	}

	queued, err := env.tasks.EnqueueRun(testutil.Context(t), taskpkg.EnqueueRun{
		TaskID:         child.ID,
		IdempotencyKey: "integration-read-run",
	}, actor)
	if err != nil {
		t.Fatalf("tasks.EnqueueRun() error = %v", err)
	}
	started, err := env.tasks.StartRun(testutil.Context(t), queued.ID, taskpkg.StartRun{
		IdempotencyKey: "integration-read-start",
	}, actor)
	if err != nil {
		t.Fatalf("tasks.StartRun() error = %v", err)
	}

	loopCoordinator, loopCell := seedHostAPIQuarantinedLoopCell(t, env, "ext-reader")

	getResult, err := env.callFromWorkspace(t, "ext-reader", "tasks/get", map[string]any{"id": child.ID})
	if err != nil {
		t.Fatalf("Handle(tasks/get) error = %v", err)
	}
	var detail apicontract.TaskDetailPayload
	decodeResult(t, getResult, &detail)
	if got, want := detail.Task.ID, child.ID; got != want {
		t.Fatalf("tasks/get.task.id = %q, want %q", got, want)
	}

	runDetailResult, err := env.callFromWorkspace(
		t,
		"ext-reader",
		"tasks/runs/get",
		map[string]any{"id": started.ID},
	)
	if err != nil {
		t.Fatalf("Handle(tasks/runs/get) error = %v", err)
	}
	var runDetail apicontract.TaskRunDetailPayload
	decodeResult(t, runDetailResult, &runDetail)
	if got, want := runDetail.Run.ID, started.ID; got != want {
		t.Fatalf("tasks/runs/get.run.id = %q, want %q", got, want)
	}
	if runDetail.Session == nil || runDetail.Session.SessionID == "" {
		t.Fatal("tasks/runs/get.session = nil/empty, want session link")
	}

	timelineResult, err := env.callFromWorkspace(
		t,
		"ext-reader",
		"tasks/timeline",
		map[string]any{"id": child.ID, "limit": 10},
	)
	if err != nil {
		t.Fatalf("Handle(tasks/timeline) error = %v", err)
	}
	var timeline []apicontract.TaskTimelineItemPayload
	decodeResult(t, timelineResult, &timeline)
	if len(timeline) == 0 {
		t.Fatal("tasks/timeline len = 0, want events")
	}

	treeResult, err := env.callFromWorkspace(t, "ext-reader", "tasks/tree", map[string]any{"id": root.ID})
	if err != nil {
		t.Fatalf("Handle(tasks/tree) error = %v", err)
	}
	var tree apicontract.TaskTreePayload
	decodeResult(t, treeResult, &tree)
	if got, want := tree.Root.Task.ID, root.ID; got != want {
		t.Fatalf("tasks/tree.root.task.id = %q, want %q", got, want)
	}

	dashboardResult, err := env.callFromWorkspace(t, "ext-reader", "tasks/dashboard", map[string]any{
		"scope":     taskpkg.ScopeWorkspace,
		"workspace": env.workspaceID,
	})
	if err != nil {
		t.Fatalf("Handle(tasks/dashboard) error = %v", err)
	}
	var dashboard apicontract.TaskDashboardPayload
	decodeResult(t, dashboardResult, &dashboard)
	if dashboard.Totals.ActiveRuns < 1 {
		t.Fatalf("tasks/dashboard active_runs = %d, want >= 1", dashboard.Totals.ActiveRuns)
	}
	if got, want := dashboard.Totals.TasksTotal, 3; got != want {
		t.Fatalf("tasks/dashboard tasks_total = %d, want calm-default %d", got, want)
	}

	dashboardWorkspaceOnlyResult, err := env.callFromWorkspace(t, "ext-reader", "tasks/dashboard", map[string]any{
		"workspace": env.workspaceID,
	})
	if err != nil {
		t.Fatalf("Handle(tasks/dashboard workspace-only) error = %v", err)
	}
	var dashboardWorkspaceOnly apicontract.TaskDashboardPayload
	decodeResult(t, dashboardWorkspaceOnlyResult, &dashboardWorkspaceOnly)
	if dashboardWorkspaceOnly.Totals.TasksTotal < 1 {
		t.Fatalf("tasks/dashboard workspace-only tasks_total = %d, want >= 1", dashboardWorkspaceOnly.Totals.TasksTotal)
	}

	inboxResult, err := env.callFromWorkspace(t, "ext-reader", "tasks/inbox", map[string]any{
		"scope":     taskpkg.ScopeWorkspace,
		"workspace": env.workspaceID,
		"lane":      apicontract.TaskInboxLaneApprovals,
		"limit":     10,
	})
	if err != nil {
		t.Fatalf("Handle(tasks/inbox) error = %v", err)
	}
	var inbox apicontract.TaskInboxPayload
	decodeResult(t, inboxResult, &inbox)
	if inbox.Page.Total < 1 || len(inbox.Groups) == 0 {
		t.Fatalf("tasks/inbox = %#v, want approval item", inbox)
	}
	if !taskInboxContainsTask(inbox.Groups, approvalTask.ID) {
		t.Fatalf("tasks/inbox groups = %#v, want task %q", inbox.Groups, approvalTask.ID)
	}
	if taskInboxContainsTask(inbox.Groups, loopCell.ID) {
		t.Fatalf("tasks/inbox groups = %#v, want Loop cell %q excluded", inbox.Groups, loopCell.ID)
	}

	overview, err := env.observer.QueryObserveOverview(testutil.Context(t), observepkg.OverviewQuery{
		ReadScope:   storepkg.ReadScope{ProfileID: storepkg.DefaultProfileID},
		TaskScope:   taskpkg.CatalogScopeWorkspace,
		WorkspaceID: env.workspaceID,
		Actor:       taskpkg.ActorIdentity{Kind: taskpkg.ActorKindExtension, Ref: "ext-reader"},
	})
	if err != nil {
		t.Fatalf("observer.QueryObserveOverview() error = %v", err)
	}
	if !overviewAttentionContainsTask(overview.Attention.Items, loopCell.ID) {
		t.Fatalf("observe overview attention = %#v, want Loop cell %q", overview.Attention.Items, loopCell.ID)
	}

	inboxWorkspaceOnlyResult, err := env.callFromWorkspace(t, "ext-reader", "tasks/inbox", map[string]any{
		"workspace": env.workspaceID,
		"lane":      apicontract.TaskInboxLaneApprovals,
		"limit":     10,
	})
	if err != nil {
		t.Fatalf("Handle(tasks/inbox workspace-only) error = %v", err)
	}
	var inboxWorkspaceOnly apicontract.TaskInboxPayload
	decodeResult(t, inboxWorkspaceOnlyResult, &inboxWorkspaceOnly)
	if !taskInboxContainsTask(inboxWorkspaceOnly.Groups, approvalTask.ID) {
		t.Fatalf("tasks/inbox workspace-only groups = %#v, want task %q", inboxWorkspaceOnly.Groups, approvalTask.ID)
	}

	if _, err := env.tasks.CreateTask(testutil.Context(t), taskpkg.CreateTask{
		ProfileID:   storepkg.DefaultProfileID,
		Scope:       taskpkg.ScopeWorkspace,
		WorkspaceID: env.workspaceID,
		Title:       "Newest hidden draft",
		Draft:       true,
	}, actor); err != nil {
		t.Fatalf("tasks.CreateTask(draft) error = %v", err)
	}

	listResult, err := env.callFromWorkspace(t, "ext-reader", "tasks", map[string]any{
		"workspace": env.workspaceID,
		"limit":     1,
	})
	if err != nil {
		t.Fatalf("Handle(tasks) error = %v", err)
	}
	var listedPage apicontract.TasksResponse
	decodeResult(t, listResult, &listedPage)
	listed := listedPage.Tasks
	if got, want := len(listed), 1; got != want {
		t.Fatalf("len(tasks workspace-only) = %d, want %d", got, want)
	}
	if got, want := listedPage.Page.Total, 3; got != want {
		t.Fatalf("tasks workspace-only page.total = %d, want %d", got, want)
	}
	if got, want := listedPage.Page.Limit, 1; got != want {
		t.Fatalf("tasks workspace-only page.limit = %d, want %d", got, want)
	}
	if !listedPage.Page.HasMore || listedPage.Page.NextCursor == "" {
		t.Fatalf("tasks workspace-only page = %#v, want bounded continuation", listedPage.Page)
	}
	if listed[0].Draft {
		t.Fatalf("tasks workspace-only[0] = %#v, want non-draft item", listed[0])
	}

	includeResult, err := env.callFromWorkspace(t, "ext-reader", "tasks", map[string]any{
		"workspace":    env.workspaceID,
		"include_loop": true,
		"limit":        20,
	})
	if err != nil {
		t.Fatalf("Handle(tasks include_loop) error = %v", err)
	}
	var included apicontract.TasksResponse
	decodeResult(t, includeResult, &included)
	assertHostAPILoopCatalogItems(t, included.Tasks, loopCoordinator.ID, loopCell.ID)
	for _, taskID := range []string{loopCoordinator.ID, loopCell.ID} {
		detailResult, detailErr := env.callFromWorkspace(
			t, "ext-reader", "tasks/get", map[string]any{"id": taskID},
		)
		if detailErr != nil {
			t.Fatalf("Handle(tasks/get %q) error = %v", taskID, detailErr)
		}
		var loopDetail apicontract.TaskDetailPayload
		decodeResult(t, detailResult, &loopDetail)
		catalogLoop := hostAPILoopProvenanceForTask(t, included.Tasks, taskID)
		if !reflect.DeepEqual(loopDetail.Task.Loop, catalogLoop) {
			t.Fatalf("tasks/get %q Loop = %#v, want catalog parity %#v", taskID, loopDetail.Task.Loop, catalogLoop)
		}
	}

	runResult, err := env.callFromWorkspace(t, "ext-reader", "tasks", map[string]any{
		"workspace":   env.workspaceID,
		"loop_run_id": "looprun-host-read",
		"limit":       20,
	})
	if err != nil {
		t.Fatalf("Handle(tasks loop_run_id) error = %v", err)
	}
	var runScoped apicontract.TasksResponse
	decodeResult(t, runResult, &runScoped)
	assertHostAPILoopCatalogItems(t, runScoped.Tasks, loopCoordinator.ID, loopCell.ID)

	parentResult, err := env.callFromWorkspace(t, "ext-reader", "tasks", map[string]any{
		"workspace":      env.workspaceID,
		"parent_task_id": loopCoordinator.ID,
		"limit":          20,
	})
	if err != nil {
		t.Fatalf("Handle(tasks parent_task_id) error = %v", err)
	}
	var parentScoped apicontract.TasksResponse
	decodeResult(t, parentResult, &parentScoped)
	if len(parentScoped.Tasks) != 1 || parentScoped.Tasks[0].ID != loopCell.ID {
		t.Fatalf("tasks parent drill-down = %#v, want Loop cell %q", parentScoped.Tasks, loopCell.ID)
	}
}

func seedHostAPIQuarantinedLoopCell(
	t *testing.T,
	env *hostAPITestEnv,
	ownerRef string,
) (taskpkg.Task, taskpkg.Task) {
	t.Helper()
	ctx := testutil.Context(t)
	now := env.currentTime()
	definition, err := dsl.Parse([]byte(
		`{"apiVersion":"compozy.loop/v1","kind":"Loop","meta":{"name":"host-read","version":1},` +
			`"contract":{"goal":"test","definition_of_done":"done","iteration_cap":3,` +
			`"no_progress":{"window":1},"budget":{"tokens":10,"wall_clock_sec":60}},` +
			`"graph":{"nodes":[{"id":"review","class":"action","kind":"transform",` +
			`"params":{"map":{"ok":{"value":true}}}}],"edges":[]}}`,
	))
	if err != nil {
		t.Fatalf("dsl.Parse(host quarantine Loop) error = %v", err)
	}
	resolved, err := looppkg.NewCompiler().Compile(definition)
	if err != nil {
		t.Fatalf("loop.Compile(host quarantine Loop) error = %v", err)
	}
	effective, err := looppkg.ResolveEffectiveConfig(
		resolved,
		looppkg.DefaultLoopDefaults(),
		nil,
		looppkg.LoopConfig{},
	)
	if err != nil {
		t.Fatalf("ResolveEffectiveConfig(host quarantine Loop) error = %v", err)
	}
	snapshot, digest, err := looppkg.BuildExecutedDefinitionSnapshot(resolved, effective)
	if err != nil {
		t.Fatalf("BuildExecutedDefinitionSnapshot(host quarantine Loop) error = %v", err)
	}
	run, err := env.registry.CreateLoopRunForStart(ctx, looppkg.Run{
		ID:                 "looprun-host-read",
		ProfileID:          storepkg.DefaultProfileID,
		WorkspaceID:        looppkg.WorkspaceID(env.workspaceID),
		LoopName:           "host read",
		Status:             looppkg.StatusRunning,
		ReattemptStrategy:  looppkg.ReattemptFailedOnly,
		CreatedAt:          now,
		StartedAt:          now,
		LastProgressAt:     now,
		DefinitionVersion:  resolved.DefinitionVersion,
		DefinitionDigest:   digest,
		DefinitionSnapshot: snapshot,
		StartMetadata:      map[string]any{},
		IterationCap:       3,
		BudgetTokens:       10,
		BudgetWallSec:      60,
		BudgetOnExceeded:   dsl.BudgetExceededHalt,
		Origin:             &looppkg.RunOrigin{Kind: looppkg.RunOriginCatalog},
		Inputs:             map[string]any{"task": "host-read"},
	}, dsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart(host quarantine Loop) error = %v", err)
	}
	loopActor, err := taskpkg.DeriveDaemonActorContext("loop-coordinator", "loop-coordinator")
	if err != nil {
		t.Fatalf("DeriveDaemonActorContext(loop-coordinator) error = %v", err)
	}
	claim, err := env.tasks.ClaimNextRun(ctx, taskpkg.ClaimCriteria{
		Scope: taskpkg.ScopeWorkspace, WorkspaceID: env.workspaceID,
		RunKind: taskpkg.RunKindCoordinator, ClaimerSessionID: "host-loop-quarantine",
		ClaimedBy: &loopActor.Actor, LeaseDuration: time.Minute, Now: now.Add(time.Millisecond),
	}, loopActor)
	if err != nil {
		t.Fatalf("ClaimNextRun(host quarantine coordinator) error = %v", err)
	}
	cellID := looppkg.NodeCellTaskID(run.ID, 2, "review", 0)
	cellMetadata := json.RawMessage(
		`{"loop_run_id":"looprun-host-read","loop_name":"host read",` +
			`"generation":2,"node_id":"review","item_index":0}`,
	)
	quarantineEntry, err := json.Marshal(looppkg.QuarantineEntry{
		NodeID: "review", InputRef: "loop-run:looprun-host-read:node:review:input",
		Episodes: []looppkg.QuarantineEpisode{{
			Generation: 2, QuarantinedAt: now,
			Attempts: []looppkg.NodeAttempt{{
				LoopRunID: run.ID, Generation: 2, NodeID: "review", Attempt: 1,
				Disposition: looppkg.AttemptQuarantined, StartedAt: now,
			}},
		}},
	})
	if err != nil {
		t.Fatalf("json.Marshal(host quarantine entry) error = %v", err)
	}
	if _, err := env.registry.CompleteCoordinatorAndEnqueueNext(
		ctx,
		taskpkg.CoordinatorCompletion{
			RunID: claim.Run.ID, ClaimToken: claim.ClaimToken, Actor: loopActor, Now: now.Add(time.Second),
			Plan: taskpkg.CoordinatorCompletionPlan{
				NodeTasks: []taskpkg.CoordinatorTaskSpec{{
					TaskID: cellID, Title: "Loop cell", Metadata: cellMetadata,
				}},
				NodeRuns: []taskpkg.EnqueueSpec{{
					TaskID: cellID, RunKind: taskpkg.RunKindWorker, LoopRunID: string(run.ID),
					IdempotencyKey: "host-loop-cell", Metadata: cellMetadata,
				}},
				Snapshot: taskpkg.GenerationSnapshot{
					LoopRunID: string(run.ID), Generation: 2,
					Payload: looppkg.GenerationSnapshotPayload{
						GenerationProvenance: &looppkg.GenerationIntent{
							Generation: 2, ParentGeneration: 1, Origin: looppkg.OriginReattempt,
						},
						Outputs: []looppkg.GenerationOutput{{
							Generation: 2, NodeID: "review", Status: "quarantined", Attempt: 1,
						}},
						Controls: []looppkg.NodeControlMutation{{
							Kind: looppkg.NodeControlMutationQuarantine, NodeID: "review",
							QuarantineEntry: quarantineEntry, At: now.Add(time.Second),
						}},
					},
				},
			},
		},
		looppkg.NewStoreFinalizer(),
	); err != nil {
		t.Fatalf("CompleteCoordinatorAndEnqueueNext(host quarantine) error = %v", err)
	}
	coordinator, err := env.registry.GetTask(ctx, fmt.Sprintf("loop.%s.coordinator", run.ID))
	if err != nil {
		t.Fatalf("GetTask(host Loop coordinator) error = %v", err)
	}
	cell, err := env.registry.GetTask(ctx, cellID)
	if err != nil {
		t.Fatalf("GetTask(host quarantined cell) error = %v", err)
	}
	if cell.Status != taskpkg.TaskStatusNeedsAttention || cell.NeedsAttention == nil {
		t.Fatalf("host quarantined cell = %#v, want production needs-attention park", cell)
	}
	cell.Owner = &taskpkg.Ownership{Kind: taskpkg.OwnerKindExtension, Ref: ownerRef}
	if err := env.registry.UpdateTask(ctx, cell, loopActor); err != nil {
		t.Fatalf("UpdateTask(host quarantined cell owner) error = %v", err)
	}
	return coordinator, cell
}

func hostAPILoopProvenanceForTask(
	t testing.TB,
	items []apicontract.TaskCatalogItemPayload,
	taskID string,
) *apicontract.LoopProvenance {
	t.Helper()

	for _, item := range items {
		if item.ID == taskID {
			return item.Loop
		}
	}
	t.Fatalf("tasks Loop items = %#v, missing %q", items, taskID)
	return nil
}

func assertHostAPILoopCatalogItems(
	t testing.TB,
	items []apicontract.TaskCatalogItemPayload,
	coordinatorID string,
	cellID string,
) {
	t.Helper()

	wantRoles := map[string]apicontract.LoopProvenanceRole{
		coordinatorID: apicontract.LoopProvenanceRoleCoordinator,
		cellID:        apicontract.LoopProvenanceRoleCell,
	}
	seen := make(map[string]bool, len(wantRoles))
	for _, item := range items {
		wantRole, ok := wantRoles[item.ID]
		if !ok {
			continue
		}
		if item.Loop == nil || item.Loop.RunID != "looprun-host-read" || item.Loop.Role != wantRole {
			t.Fatalf("tasks Loop item %q provenance = %#v, want run and role %q", item.ID, item.Loop, wantRole)
		}
		seen[item.ID] = true
	}
	for id := range wantRoles {
		if !seen[id] {
			t.Fatalf("tasks Loop items = %#v, missing %q", items, id)
		}
	}
}

func overviewAttentionContainsTask(items []observepkg.OverviewAttentionItem, taskID string) bool {
	for _, item := range items {
		if item.TaskID == taskID {
			return true
		}
	}
	return false
}

func taskInboxContainsTask(groups []apicontract.TaskInboxLaneGroupPayload, taskID string) bool {
	for _, group := range groups {
		for _, item := range group.Items {
			if item.Task.ID == taskID {
				return true
			}
		}
	}
	return false
}

func decodeIntegrationResult(result any, target any) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("json.Marshal(result): %w", err)
	}
	if err := json.Unmarshal(encoded, target); err != nil {
		return fmt.Errorf("json.Unmarshal(result): %w", err)
	}
	return nil
}

func TestHostAPIIntegrationUnauthorizedExtensionIsDeniedForEveryMethod(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant("ext-denied", nil, nil)

	session := env.createSession(t)
	tests := []struct {
		method string
		params any
	}{
		{method: "sessions/list", params: map[string]any{"workspace": env.workspaceID}},
		{method: "sessions/create", params: map[string]any{"agent": "coder", "workspace": env.workspaceID}},
		{
			method: "sessions/prompt",
			params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID, "message": "hello"},
		},
		{method: "sessions/stop", params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID}},
		{method: "sessions/status", params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID}},
		{
			method: "sessions/events",
			params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID, "limit": 1},
		},
		{method: "observe/health", params: nil},
		{method: "logs/list", params: map[string]any{"session_id": session.ID, "limit": 1}},
		{method: "skills/list", params: map[string]any{"workspace": env.workspaceID}},
		{method: "automation/jobs", params: map[string]any{"scope": "workspace", "workspace_id": env.workspaceID}},
		{method: "automation/jobs/create", params: map[string]any{
			"name":         "integration-job",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
			"agent_name":   "coder",
			"prompt":       "run integration job",
			"schedule": map[string]any{
				"mode":     "every",
				"interval": "5m",
			},
		}},
		{method: "automation/triggers/fire", params: map[string]any{
			"event":        "ext.github.push",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			_, err := env.call(t, "ext-denied", tt.method, tt.params)
			assertCapabilityDenied(t, err, tt.method)
		})
	}
}

func TestHostAPIIntegrationAutomationTriggerFireDispatchesThroughTriggerEngine(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant(
		"ext-automation",
		[]string{"automation/triggers/create", "automation/triggers/fire"},
		[]string{"automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/triggers/create", map[string]any{
		"name":         "review-push",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"agent_name":   "coder",
		"event":        "ext.github.push",
		"prompt":       `Review push to {{ index .Data "repo" }} by {{ index .Data "author" }}`,
	})
	if err != nil {
		t.Fatalf("Handle(automation/triggers/create) error = %v", err)
	}

	var trigger automationpkg.Trigger
	decodeResult(t, createResult, &trigger)
	if trigger.ID == "" {
		t.Fatal("automation/triggers/create id = empty, want non-empty")
	}

	fireResult, err := env.call(t, "ext-automation", "automation/triggers/fire", map[string]any{
		"event":        "ext.github.push",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"payload": map[string]any{
			"repo":   "acme/api",
			"author": "dev@acme.com",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/triggers/fire) error = %v", err)
	}

	var result automationpkg.TriggerResult
	decodeResult(t, fireResult, &result)
	if result.Matched != 1 {
		t.Fatalf("automation/triggers/fire matched = %d, want 1", result.Matched)
	}
	if len(result.Runs) != 1 {
		t.Fatalf("automation/triggers/fire runs = %d, want 1", len(result.Runs))
	}

	prompts := env.driver.promptCalls()
	if len(prompts) == 0 {
		t.Fatal("driver prompt calls = 0, want trigger dispatch prompt")
	}
	if got, want := prompts[len(prompts)-1].Message, "Review push to acme/api by dev@acme.com"; got != want {
		t.Fatalf("last prompt message = %q, want %q", got, want)
	}
}

func TestHostAPIIntegrationAutomationPreFireHookMutatesPrompt(t *testing.T) {
	hooks := hookspkg.NewHooks(
		hookspkg.WithNativeDeclarations([]hookspkg.HookDecl{{
			Name:         "mutate-automation-prompt",
			Event:        hookspkg.HookAutomationJobPreFire,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
		}}),
		hookspkg.WithExecutorResolver(func(decl hookspkg.HookDecl) (hookspkg.Executor, error) {
			return hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.AutomationJobPreFirePayload) (hookspkg.AutomationFirePatch, error) {
					return hookspkg.AutomationFirePatch{Prompt: new(payload.Prompt + " with hook mutation")}, nil
				},
			), nil
		}),
	)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("hooks.Rebuild() error = %v", err)
	}
	t.Cleanup(hooks.Close)

	env := newHostAPITestEnv(t, withHostAPIHooks(hooks))
	env.grant(
		"ext-automation",
		[]string{"automation/jobs/create", "automation/jobs/trigger"},
		[]string{"automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/jobs/create", map[string]any{
		"name":         "hooked-job",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"agent_name":   "coder",
		"prompt":       "Original prompt",
		"schedule": map[string]any{
			"mode":     "every",
			"interval": "5m",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/create) error = %v", err)
	}

	var created automationpkg.Job
	decodeResult(t, createResult, &created)

	if _, err := env.call(
		t,
		"ext-automation",
		"automation/jobs/trigger",
		map[string]any{"id": created.ID},
	); err != nil {
		t.Fatalf("Handle(automation/jobs/trigger) error = %v", err)
	}

	prompts := env.driver.promptCalls()
	if len(prompts) == 0 {
		t.Fatal("driver prompt calls = 0, want job dispatch prompt")
	}
	if got, want := prompts[len(prompts)-1].Message, "Original prompt with hook mutation"; got != want {
		t.Fatalf("last prompt message = %q, want %q", got, want)
	}
}

const promptTestExtension = "ext-prompt-invocation"

func TestHostAPIIntegrationPromptInvocationOrigin(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should stamp sender and enforce its pair budget while preserving replay and legacy prompts",
		func(t *testing.T) {
			t.Parallel()
			env := newPromptAdmissionHostAPIEnv(t)
			sender, target := env.createSession(t), env.createSession(t)
			invocationID, finish := beginPromptHostInvocation(t, env, sender.ID)
			defer finish()

			for index := range 30 {
				params := promptHostAPIParams(target.ID, env.workspaceID, fmt.Sprintf("message-%d", index))
				params.InvocationID = invocationID
				result := submitHostPrompt(t, env, params)
				if result.TurnID == "" {
					t.Fatalf("message %d missing turn identity: %+v", index, result)
				}
			}
			prompt := env.driver.promptCalls()[0]
			if prompt.Meta.Origin == nil || prompt.Meta.Origin.SessionID != sender.ID ||
				prompt.Meta.Origin.Hop != 1 || !strings.Contains(prompt.Message, sender.ID) {
				t.Fatalf("agent origin or sender header missing: %+v %q", prompt.Meta.Origin, prompt.Message)
			}
			params := promptHostAPIParams(target.ID, env.workspaceID, "over-budget")
			params.InvocationID = invocationID
			_, err := env.call(t, promptTestExtension, "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPIRateLimitedCode, "message_rate_limited")
			replay := promptHostAPIParams(target.ID, env.workspaceID, "message-0")
			replay.InvocationID = invocationID
			if result := submitHostPrompt(t, env, replay); !result.Replayed {
				t.Fatalf("receipt replay = %+v", result)
			}
			params.InvocationID = ""
			submitHostPrompt(t, env, params)
			if prompts := env.driver.promptCalls(); len(prompts) != 31 || prompts[30].Meta.Origin != nil {
				t.Fatalf("legacy send changed: %d prompts", len(prompts))
			}
			finish()
			params.InvocationID = invocationID
			_, err = env.call(t, promptTestExtension, "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPINotFoundCode, "invocation_not_found")
		},
	)

	t.Run("Should refuse hop nine from the invoking session's current turn", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		origin, sender, target := env.createSession(t), env.createSession(t), env.createSession(t)
		started := holdHostAPIPrompts(env)
		seed, err := env.sessions.SendPrompt(t.Context(), sender.ID, session.SendPromptOpts{
			Message: "eighth hop", MessageID: "eighth", IdempotencyKey: "eighth",
			Origin: &acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindSession, SessionID: origin.ID, WorkspaceID: env.workspaceID,
				Hop: acp.MaxSessionMessageHops,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		held := testutil.Receive(t, "eighth-hop turn", 5*time.Second, started)
		defer close(held.events)
		if seed.Outcome().TurnID != held.request.TurnID {
			t.Fatalf("seed turn = %q, want %q", seed.Outcome().TurnID, held.request.TurnID)
		}
		invocationID, finish := beginPromptHostInvocation(t, env, sender.ID)
		defer finish()
		params := promptHostAPIParams(target.ID, env.workspaceID, "ninth")
		params.InvocationID = invocationID
		_, err = env.call(t, promptTestExtension, "sessions/prompt", params)
		assertPromptHostError(t, err, HostAPIInvalidParamsCode, "message_hop_limit")
	})

	t.Run("Should stamp operator origin for an active invocation without a session", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		id, finish := beginPromptHostInvocation(t, env, "")
		defer finish()
		params := promptHostAPIParams(target.ID, env.workspaceID, "operator")
		params.InvocationID = id
		submitHostPrompt(t, env, params)
		prompt := env.driver.promptCalls()[0]
		if prompt.Meta.Origin == nil || prompt.Meta.Origin.Kind != acp.PromptOriginKindOperator ||
			prompt.Meta.Origin.SessionID != "" || !strings.Contains(prompt.Message, "Message from the operator") {
			t.Fatalf("operator origin or header missing: %+v %q", prompt.Meta.Origin, prompt.Message)
		}
	})
}

func TestHostAPIIntegrationPromptAdmissionStatus(t *testing.T) {
	t.Parallel()
	t.Run("Should return admission early and read the queued, running, and completed receipt", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		sender, target := env.createSession(t), env.createSession(t)
		invocationID, finish := beginPromptHostInvocation(t, env, sender.ID)
		defer finish()
		started := holdHostAPIPrompts(env)

		active := promptHostAPIParams(target.ID, env.workspaceID, "active")
		active.Wait = extensioncontract.PromptWaitAdmission
		first := submitHostPrompt(t, env, active)
		held := testutil.Receive(t, "active turn", 5*time.Second, started)
		queued := promptHostAPIParams(target.ID, env.workspaceID, "queued")
		queued.InvocationID = invocationID
		queued.Wait, queued.WhenBusy = extensioncontract.PromptWaitAdmission, extensioncontract.PromptWhenBusyQueue
		receipt := submitHostPrompt(t, env, queued)
		if first.Disposition != session.DispositionDirect || first.TurnID != held.request.TurnID ||
			receipt.Disposition != session.DispositionQueued || receipt.QueueEntryID == "" {
			t.Fatalf("unexpected admissions: active=%+v queued=%+v", first, receipt)
		}
		assertHostPromptState(t, env, queued, session.PromptAdmissionQueued, "", receipt.QueueEntryID)
		missing := promptHostAPIParams(target.ID, env.workspaceID, "missing")
		assertHostPromptState(t, env, missing, session.PromptAdmissionUnknown, "", "")
		completeHeldHostPrompt(held)

		next := testutil.Receive(t, "queued turn", 5*time.Second, started)
		if origin := next.request.Meta.Origin; origin == nil || origin.SessionID != sender.ID || !origin.AfterTurnOnly {
			t.Fatalf("queued prompt lost its durable sender or after-turn policy: %+v", origin)
		}
		assertHostPromptState(t, env, queued, session.PromptAdmissionRunning, next.request.TurnID, receipt.QueueEntryID)
		completeHeldHostPrompt(next)
		assertHostPromptState(
			t,
			env,
			queued,
			session.PromptAdmissionCompleted,
			next.request.TurnID,
			receipt.QueueEntryID,
		)
	})

	t.Run("Should reject mode together with when_busy", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		params := promptHostAPIParams(target.ID, env.workspaceID, "conflict")
		params.Mode, params.WhenBusy = "queue", extensioncontract.PromptWhenBusyQueue
		_, err := env.call(t, promptTestExtension, "sessions/prompt", params)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertHostPromptState(t, env, params, session.PromptAdmissionUnknown, "", "")
	})

	t.Run("Should start a stopped target and rebind a released target", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t, session.WithSessionSupervision(
			compozyconfig.SessionSupervisionConfig{IdleReleaseAfter: time.Minute},
		))
		env.driver.canLoad = true
		for _, name := range session.WorkSignalKindValues() {
			kind := session.WorkSignalKind(name)
			if kind != session.WorkSignalAgentProgress {
				env.sessions.SetWorkSignalSources(session.WorkSignalSource{
					Kind: kind, Source: session.SignalSourceFunc(
						func(context.Context, string) ([]session.WorkSignal, error) { return nil, nil },
					),
				})
			}
		}
		target := env.createSession(t)
		for range 3 {
			if err := env.sessions.Supervise(t.Context(), env.advanceTime(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		info, err := env.sessions.Status(t.Context(), target.ID)
		if err != nil || info.RuntimeStatus != session.RuntimeStatusUnbound {
			t.Fatalf("expected released runtime: %+v, %v", info, err)
		}
		params := promptHostAPIParams(target.ID, env.workspaceID, "released")
		params.WhenBusy = extensioncontract.PromptWhenBusyQueue
		if result := submitHostPrompt(t, env, params); result.Disposition != session.DispositionDirect {
			t.Fatalf("released prompt = %+v, want direct", result)
		}
		if err := env.sessions.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		params = promptHostAPIParams(target.ID, env.workspaceID, "stopped")
		params.WhenBusy = extensioncontract.PromptWhenBusyQueue
		if result := submitHostPrompt(t, env, params); result.Disposition != session.DispositionDirect {
			t.Fatalf("stopped prompt = %+v, want direct", result)
		}
	})

	t.Run("Should wait for legacy turn completion", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		started := holdHostAPIPrompts(env)
		params := promptHostAPIParams(target.ID, env.workspaceID, "legacy")
		raw, err := marshalParams(params)
		if err != nil {
			t.Fatal(err)
		}
		type response struct {
			value any
			err   error
		}
		finished := make(chan response, 1)
		ctx := t.Context()
		go func() {
			value, callErr := env.handler.Handle(ctx, promptTestExtension, "sessions/prompt", raw)
			finished <- response{value: value, err: callErr}
		}()
		held := testutil.Receive(t, "legacy turn", 5*time.Second, started)
		assertHostPromptState(t, env, params, session.PromptAdmissionRunning, held.request.TurnID, "")
		select {
		case result := <-finished:
			t.Fatalf("legacy prompt returned while its turn was running: %+v", result)
		default:
		}
		completeHeldHostPrompt(held)
		result := testutil.Receive(t, "legacy prompt response", 5*time.Second, finished)
		if result.err != nil {
			t.Fatal(result.err)
		}
		var receipt hostAPISessionPromptResult
		decodeResult(t, result.value, &receipt)
		if receipt.TurnID != held.request.TurnID {
			t.Fatalf("legacy result = %+v, want turn %q", receipt, held.request.TurnID)
		}
	})
}

func newPromptAdmissionHostAPIEnv(t *testing.T, opts ...session.Option) *hostAPITestEnv {
	t.Helper()
	env := newHostAPITestEnv(t, func(cfg *hostAPITestEnvConfig) {
		cfg.sessionOpts = opts
		cfg.promptQueue = true
	})
	env.handler.limiter = newHostAPIRateLimiter(0, 0, env.currentTime)
	env.grant(promptTestExtension, []string{"sessions/prompt", "sessions/prompt/status"},
		[]string{"session.read", "session.write"})
	return env
}

func promptHostAPIParams(sessionID, workspaceID, key string) hostAPISessionPromptParams {
	return hostAPISessionPromptParams{
		SessionID: sessionID, WorkspaceID: workspaceID, Message: key, MessageID: key, IdempotencyKey: key,
	}
}

func beginPromptHostInvocation(t *testing.T, env *hostAPITestEnv, senderID string) (string, func()) {
	t.Helper()
	id, finish, err := env.handler.BeginExtensionToolCall(
		t.Context(), GlobalInstanceKey(promptTestExtension), toolspkg.ExtensionToolCallRequest{SessionID: senderID},
	)
	if err != nil {
		t.Fatal(err)
	}
	return id, finish
}

func submitHostPrompt(t *testing.T, env *hostAPITestEnv, params hostAPISessionPromptParams) hostAPISessionPromptResult {
	t.Helper()
	raw, err := marshalParams(params)
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		value any
		err   error
	}
	responses := make(chan response, 1)
	ctx := t.Context()
	go func() {
		value, callErr := env.handler.Handle(ctx, promptTestExtension, "sessions/prompt", raw)
		responses <- response{value: value, err: callErr}
	}()
	result := testutil.Receive(t, "prompt response", 5*time.Second, responses)
	if result.err != nil {
		t.Fatal(result.err)
	}
	var receipt hostAPISessionPromptResult
	decodeResult(t, result.value, &receipt)
	return receipt
}

func assertHostPromptState(
	t *testing.T, env *hostAPITestEnv, params hostAPISessionPromptParams,
	state session.PromptAdmissionState, turnID, entryID string,
) {
	t.Helper()
	want := extensioncontract.SessionPromptStatusResult{State: state, TurnID: turnID, QueueEntryID: entryID}
	testutil.Eventually(t, fmt.Sprintf("prompt receipt %+v", want), 5*time.Second, func() bool {
		value, err := env.call(
			t,
			promptTestExtension,
			"sessions/prompt/status",
			extensioncontract.SessionPromptStatusParams{
				SessionID: params.SessionID, WorkspaceID: params.WorkspaceID, IdempotencyKey: params.IdempotencyKey,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		var result extensioncontract.SessionPromptStatusResult
		decodeResult(t, value, &result)
		return result == want
	})
}

func assertPromptHostError(t *testing.T, err error, code int, reason string) {
	t.Helper()
	rpcErr, ok := errors.AsType[*subprocess.RPCError](err)
	if !ok || rpcErr.Code != code {
		t.Fatalf("RPC error = %v, want %d", err, code)
	}
	var data map[string]string
	decodeResult(t, rpcErr.Data, &data)
	if data["code"] != reason {
		t.Fatalf("RPC data = %+v, want code %q", data, reason)
	}
}

type heldHostAPIPrompt struct {
	request acp.PromptRequest
	events  chan acp.AgentEvent
}

func holdHostAPIPrompts(env *hostAPITestEnv) <-chan heldHostAPIPrompt {
	started := make(chan heldHostAPIPrompt, 4)
	env.driver.promptHook = func(_ context.Context, request acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		held := heldHostAPIPrompt{request: request, events: make(chan acp.AgentEvent, 1)}
		started <- held
		return held.events, nil
	}
	return started
}

func completeHeldHostPrompt(held heldHostAPIPrompt) {
	held.events <- acp.AgentEvent{
		Type: acp.EventTypeDone, TurnID: held.request.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn,
	}
	close(held.events)
}

// IT-026. The Host API admission suite owns the refusal and the session facts exposed to providers.
func TestHostAPIIntegrationStopActorAdmission(t *testing.T) {
	t.Parallel()
	env := newPromptAdmissionHostAPIEnv(t)
	env.grant(
		promptTestExtension,
		[]string{"sessions/prompt", "sessions/prompt/status", "sessions/stop", "sessions/list"},
		[]string{"session.read", "session.write"},
	)
	target, sender := env.createSession(t), env.createSession(t)
	ctx := t.Context()
	if err := env.sessions.Stop(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	assertHostStopFacts(t, env, target.ID, "human", 1)
	guarded := promptHostAPIParams(target.ID, env.workspaceID, "stop-actor-refuse")
	guarded.RefuseIfStoppedBy = []string{"human"}
	guarded.WhenBusy = extensioncontract.PromptWhenBusyQueue
	_, err := env.call(t, promptTestExtension, "sessions/prompt", guarded)
	assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_stopped")
	assertHostPromptState(t, env, guarded, session.PromptAdmissionUnknown, "", "")
	if calls := env.driver.promptCalls(); len(calls) != 0 {
		t.Fatalf("refusal started a prompt: %+v", calls)
	}

	restart := promptHostAPIParams(target.ID, env.workspaceID, "stop-actor-restart")
	submitHostPrompt(t, env, restart)
	assertHostStopFacts(t, env, target.ID, "human", 1)
	if err := env.sessions.Stop(session.WithActingSession(ctx, sender.ID), target.ID); err != nil {
		t.Fatal(err)
	}
	assertHostStopFacts(t, env, target.ID, "agent_session", 2)
	allowed := promptHostAPIParams(target.ID, env.workspaceID, "stop-actor-allow")
	allowed.RefuseIfStoppedBy = guarded.RefuseIfStoppedBy
	allowed.WhenBusy = extensioncontract.PromptWhenBusyQueue
	if result := submitHostPrompt(t, env, allowed); result.TurnID == "" {
		t.Fatalf("agent-stopped session did not start: %+v", result)
	}
	_, err = env.call(t, promptTestExtension, "sessions/stop", map[string]string{
		"workspace_id": env.workspaceID, "session_id": target.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertHostStopFacts(t, env, target.ID, "extension:"+promptTestExtension, 3)
}

func assertHostStopFacts(t *testing.T, env *hostAPITestEnv, id, actor string, seq int64) {
	t.Helper()
	infos, err := env.registry.ListSessions(t.Context(), storepkg.SessionListQuery{
		ID: id, ReadScope: storepkg.ReadScope{ProfileID: storepkg.DefaultProfileID},
	})
	if err != nil || len(infos) != 1 || infos[0].StopActor != actor || infos[0].StopSeq != seq {
		t.Fatalf("durable stop facts = %+v, %v; want %s at %d", infos, err, actor, seq)
	}
	value, err := env.call(t, promptTestExtension, "sessions/list", map[string]string{"workspace": env.workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	var summaries []hostAPISessionSummary
	decodeResult(t, value, &summaries)
	for _, summary := range summaries {
		if summary.ID == id && summary.StoppedBy == actor && summary.StopSeq == seq {
			return
		}
	}
	t.Fatalf("sessions/list = %+v; want %s stopped by %s at %d", summaries, id, actor, seq)
}

// IT-010. Drive the persistent session lifecycle and observe provider notification routing and coalescing.
func TestHostAPIIntegrationSessionChangedLifecycle(t *testing.T) {
	t.Parallel()
	env := newPromptAdmissionHostAPIEnv(t)
	target := env.createSession(t)
	started := holdHostAPIPrompts(env)
	capture := &sessionNoticeProcess{
		frames:    make(chan extensioncontract.SessionChangedNotification, 32),
		blockNext: make(chan sessionNoticeGate, 1),
	}
	manager := startSessionNoticeManager(t, env, capture)
	annotateNoticeSession(t, env, target.ID, "subscriber")

	params := promptHostAPIParams(target.ID, env.workspaceID, "session-changed")
	params.Wait = extensioncontract.PromptWaitAdmission
	submitHostPrompt(t, env, params)
	held := testutil.Receive(t, "running prompt", 5*time.Second, started)
	first := nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
		return frame.Activity == "working" && frame.Turn != nil
	})
	if first.Turn.ID != held.request.TurnID || first.Turn.State != "running" {
		t.Fatalf("started notice = %+v, want turn %s", first, held.request.TurnID)
	}
	completeHeldHostPrompt(held)
	nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
		return frame.Activity == "idle" && frame.Turn != nil && frame.Turn.State == "completed"
	})

	block := sessionNoticeGate{entered: make(chan struct{}), release: make(chan struct{})}
	capture.blockNext <- block
	env.sessions.PublishSessionCatalogChanged(t.Context(), target.ID)
	testutil.Receive(t, "blocked subscriber", 5*time.Second, block.entered)
	for range 50 {
		env.sessions.PublishSessionCatalogChanged(t.Context(), target.ID)
	}
	if err := env.sessions.Stop(t.Context(), target.ID); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	pending := len(manager.sessionChanges.pending)
	manager.mu.Unlock()
	close(block.release)
	if pending != 1 {
		t.Fatalf("coalescing retained %d pending notices for one session", pending)
	}
	stopped := nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
		return frame.Activity == "stopped" && frame.StopSeq == 1
	})
	if stopped.StoppedBy != "human" || stopped.Turn == nil || stopped.Turn.ID != first.Turn.ID {
		t.Fatalf("stopped notice = %+v", stopped)
	}
	if _, err := env.sessions.Archive(t.Context(), env.workspaceID, target.ID); err != nil {
		t.Fatal(err)
	}
	nextSessionNotice(
		t,
		capture,
		func(frame extensioncontract.SessionChangedNotification) bool { return frame.Archived },
	)
	if err := env.sessions.Delete(t.Context(), target.ID); err != nil {
		t.Fatal(err)
	}
	deleted := nextSessionNotice(
		t,
		capture,
		func(frame extensioncontract.SessionChangedNotification) bool { return frame.Deleted },
	)
	if deleted.Turn == nil || deleted.Turn.ID != first.Turn.ID || deleted.StopSeq != 1 {
		t.Fatalf("deleted notice = %+v", deleted)
	}
	assertSessionSubscriberScope(t, env, manager)
}

type sessionNoticeGate struct {
	entered chan struct{}
	release chan struct{}
}

type sessionNoticeProcess struct {
	processHandle
	frames    chan extensioncontract.SessionChangedNotification
	blockNext chan sessionNoticeGate
}

func (p *sessionNoticeProcess) Notify(ctx context.Context, method string, params any) error {
	if method != "sessions/changed" {
		return fmt.Errorf("unexpected notification method %s", method)
	}
	frame, ok := params.(extensioncontract.SessionChangedNotification)
	if !ok {
		return fmt.Errorf("unexpected notification payload %T", params)
	}
	select {
	case gate := <-p.blockNext:
		close(gate.entered)
		select {
		case <-gate.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	default:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case p.frames <- frame:
		return nil
	}
}

func startSessionNoticeManager(t *testing.T, env *hostAPITestEnv, capture *sessionNoticeProcess) *Manager {
	t.Helper()
	manager := NewManager(nil)
	ctx, cancel := context.WithCancel(t.Context())
	manager.started, manager.lifecycleCtx = true, ctx
	manager.extensions = map[string]*managedExtension{
		"subscriber": {
			key: GlobalInstanceKey("subscriber"), active: true, process: capture,
			info:       ExtensionInfo{Capabilities: CapabilitiesConfig{Provides: []string{"session.subscriber"}}},
			initialize: &subprocess.InitializeResponse{ImplementedMethods: []string{"sessions/changed"}},
		},
		"no-subscription": {
			key: GlobalInstanceKey("no-subscription"), active: true,
			process:    &sessionNoticeProcess{frames: make(chan extensioncontract.SessionChangedNotification, 8)},
			initialize: &subprocess.InitializeResponse{ImplementedMethods: []string{"sessions/changed"}},
		},
	}
	env.sessions.SetExtensionSessionCatalogObserver(func(event session.CatalogEvent) {
		manager.QueueSessionChange(env.sessions, event)
	})
	t.Cleanup(func() {
		env.sessions.SetExtensionSessionCatalogObserver(nil)
		cancel()
		manager.wg.Wait()
	})
	return manager
}

func annotateNoticeSession(t *testing.T, env *hostAPITestEnv, id, namespace string) {
	t.Helper()
	if err := env.registry.CompareAndSetSessionAnnotation(t.Context(), storepkg.SessionAnnotationUpdate{
		SessionID: id, WorkspaceID: env.workspaceID, ProfileID: storepkg.DefaultProfileID, Namespace: namespace,
		Annotation: &storepkg.SessionAnnotation{Namespace: namespace, Key: "roster", Kind: "member", Name: id},
	}); err != nil {
		t.Fatal(err)
	}
}

func nextSessionNotice(
	t *testing.T, p *sessionNoticeProcess, match func(extensioncontract.SessionChangedNotification) bool,
) extensioncontract.SessionChangedNotification {
	t.Helper()
	for {
		frame := testutil.Receive(t, "session change notification", 5*time.Second, p.frames)
		if match(frame) {
			return frame
		}
	}
}

func assertSessionSubscriberScope(t *testing.T, env *hostAPITestEnv, manager *Manager) {
	t.Helper()
	for _, namespace := range []string{"other-namespace", "no-subscription"} {
		other := env.createSession(t)
		annotateNoticeSession(t, env, other.ID, namespace)
		env.sessions.PublishSessionCatalogChanged(t.Context(), other.ID)
	}
	manager.wg.Wait()
	for _, provider := range manager.extensions {
		select {
		case unexpected := <-noticeFrames(t, provider.process):
			t.Fatalf("unscoped notification = %+v", unexpected)
		default:
		}
	}
}

func noticeFrames(t *testing.T, process processHandle) <-chan extensioncontract.SessionChangedNotification {
	t.Helper()
	p, ok := process.(*sessionNoticeProcess)
	if !ok {
		t.Fatalf("unexpected session subscriber process %T", process)
	}
	return p.frames
}

// IT-009. This Host API boundary exercises production checkout operations against real Git and SQLite.
func TestHostAPIIntegrationExtensionWorktreeFacts(t *testing.T) {
	t.Parallel()
	env, service, git := setupHostWorktreeFacts(t)
	item, err := service.Create(t.Context(), env.workspaceID, worktree.CreateOptions{
		ProfileID: storepkg.DefaultProfileID, Name: "extension-checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	target := extensioncontract.WorktreesRemoveParams{WorkspaceID: env.workspaceID, WorktreeID: item.ID}
	seedWorktreeOwner(t, env, item)
	assertWorktreeRefusal(t, env, target, "worktree_session_active")
	setHostWorktreeSessionState(t, env, item, string(session.StateStopped))
	assertWorktreeRefusal(t, env, target, "worktree_session_bound")
	if _, err := env.registry.SetSessionArchived(
		t.Context(),
		env.workspaceID,
		"worktree-owner-"+item.ID,
		true,
	); err != nil {
		t.Fatal(err)
	}
	assertUnreadableWorktreeRefusal(t, env, git, item, target)
	if err := os.WriteFile(filepath.Join(item.Path, "member.txt"), []byte("member work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertWorktreeRefusal(t, env, target, "worktree_dirty_requires_force")
	_, err = env.call(t, "checkout-provider", "worktrees/remove", map[string]any{
		"workspace_id": env.workspaceID, "worktree_id": item.ID, "force": true,
	})
	assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	git(item.Path, "add", "member.txt")
	git(item.Path, "commit", "-m", "member")
	assertWorktreeRefusal(t, env, target, "worktree_unpushed_requires_force")

	git(item.Path, "push", "origin", "HEAD:refs/heads/"+item.Branch)
	assertHostWorktreeFacts(t, env, item)
	target.LandedIn = &extensioncontract.WorktreeLandedIn{SessionID: "missing-landing-session"}
	assertWorktreeRefusal(t, env, target, "worktree_safety_check_failed")
	target.LandedIn.SessionID = "landing-session"
	assertWorktreeRefusal(t, env, target, "worktree_unmerged")
	git(env.workspace.RootDir, "merge", "--ff-only", item.Branch)
	value, err := env.call(t, "checkout-provider", "worktrees/remove", target)
	if err != nil || value != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
		t.Fatalf("remove landed worktree = %+v, error = %v", value, err)
	}
	if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed working copy remains: %v", err)
	}
}

func setupHostWorktreeFacts(t *testing.T) (*hostAPITestEnv, *worktree.Service, func(string, ...string) string) {
	t.Helper()
	env := newHostAPITestEnv(t)
	runner, err := worktree.NewRealGitRunner(0)
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		stdout, stderr, err := runner.Run(t.Context(), dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, stderr)
		}
		return strings.TrimSpace(string(stdout))
	}
	root, remote := env.workspace.RootDir, t.TempDir()
	git(root, "init", "-b", "main")
	git(root, "config", "user.name", "Compozy Integration")
	git(root, "config", "user.email", "integration@compozy.test")
	git(root, "commit", "--allow-empty", "-m", "initial")
	git(remote, "init", "--bare", "-b", "main")
	git(root, "remote", "add", "origin", remote)
	git(root, "push", "-u", "origin", "main")
	service := worktree.NewService(env.registry.WorktreeStore(), runner,
		worktree.WithWorkspaceResolver(hostWorktreeResolver{
			workspace: worktree.Workspace{ID: env.workspaceID, Root: root, Name: env.workspace.Name},
		}),
		worktree.WithConfig(compozyconfig.DefaultWorktreesConfig(), t.TempDir()),
		worktree.WithSessionGuard(hostWorktreeGuard{env: env}),
	)
	t.Cleanup(service.Close)
	WithHostAPIWorktrees(service, env.registry)(env.handler)
	env.grant(
		"checkout-provider",
		[]string{"worktrees/get", "worktrees/remove"},
		[]string{"session.read", "session.write"},
	)
	return env, service, git
}

type hostWorktreeResolver struct{ workspace worktree.Workspace }

func (r hostWorktreeResolver) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	return r.workspace, nil
}

func (r hostWorktreeResolver) ListWorktreeWorkspaces(context.Context) ([]worktree.Workspace, error) {
	return []worktree.Workspace{r.workspace}, nil
}

type hostWorktreeGuard struct{ env *hostAPITestEnv }

func (g hostWorktreeGuard) HasActiveSession(ctx context.Context, workspace, id string) (bool, error) {
	return g.env.registry.HasActiveWorktreeSession(ctx, workspace, id)
}

func (g hostWorktreeGuard) HasUnarchivedSession(ctx context.Context, workspace, id string) (bool, error) {
	return g.env.registry.HasUnarchivedWorktreeSession(ctx, workspace, id)
}

func (g hostWorktreeGuard) LandingSessionWorktree(ctx context.Context, workspace, profile, id string) (string, error) {
	rows, err := g.env.registry.ListSessions(ctx, storepkg.SessionListQuery{
		ID: id, WorkspaceID: workspace, ReadScope: storepkg.ReadScope{ProfileID: profile},
	})
	if err != nil {
		return "", err
	}
	if len(rows) != 1 {
		return "", worktree.ErrNotFound
	}
	return rows[0].WorktreeID, nil
}

func seedWorktreeOwner(t *testing.T, env *hostAPITestEnv, item *worktree.Worktree) {
	t.Helper()
	lead := storepkg.SessionInfo{
		ID: "landing-session", ProfileID: storepkg.DefaultProfileID, WorkspaceID: env.workspaceID,
		State: string(session.StateActive), SessionType: string(session.SessionTypeUser), AgentName: "coder",
	}
	owner := lead
	owner.ID, owner.WorktreeID = "worktree-owner-"+item.ID, item.ID
	owner.InitiatorKind, owner.InitiatorID = "extension", "checkout-provider"
	owner.Annotation = &storepkg.SessionAnnotation{
		Namespace: owner.InitiatorID,
		Key:       "group",
		Kind:      "member",
		Name:      "worker",
	}
	owner.AnnotationIntent = fmt.Sprintf(`{"intent":{"worktree_id":%q}}`, item.ID)
	for _, info := range []*storepkg.SessionInfo{&lead, &owner} {
		if err := env.registry.RegisterSession(t.Context(), info); err != nil {
			t.Fatal(err)
		}
	}
}

func setHostWorktreeSessionState(t *testing.T, env *hostAPITestEnv, item *worktree.Worktree, state string) {
	t.Helper()
	if err := env.registry.UpdateSessionState(t.Context(), storepkg.SessionStateUpdate{
		ID: "worktree-owner-" + item.ID, State: state,
	}); err != nil {
		t.Fatalf("update %s session state: %v", item.ID, err)
	}
}

func assertHostWorktreeFacts(t *testing.T, env *hostAPITestEnv, item *worktree.Worktree) {
	t.Helper()
	value, err := env.call(t, "checkout-provider", "worktrees/get", extensioncontract.WorktreesGetParams{
		WorkspaceID: env.workspaceID, WorktreeID: item.ID,
	})
	facts, ok := value.(extensioncontract.WorktreesGetResult)
	if err != nil || !ok || facts.Ahead != 1 || facts.ChangedFiles != 0 || !facts.ExistsOnRemote ||
		facts.BaseCommit != item.CreatedHead || facts.Branch != item.Branch {
		t.Fatalf("checkout facts = %+v, error = %v", value, err)
	}
}

func assertWorktreeRefusal(
	t *testing.T, env *hostAPITestEnv, target extensioncontract.WorktreesRemoveParams, code string,
) {
	t.Helper()
	_, err := env.call(t, "checkout-provider", "worktrees/remove", target)
	assertPromptHostError(t, err, HostAPIInvalidParamsCode, code)
}

// IT-009. Existing safe removal allows a committed, published branch when landed_in is omitted.
func TestHostAPIIntegrationWorktreeRemovalWithoutLanding(t *testing.T) {
	t.Parallel()
	env, service, git := setupHostWorktreeFacts(t)
	item, err := service.Create(t.Context(), env.workspaceID, worktree.CreateOptions{
		ProfileID: storepkg.DefaultProfileID, Name: "published-checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	git(item.Path, "commit", "--allow-empty", "-m", "published but unmerged")
	git(item.Path, "push", "origin", "HEAD:refs/heads/"+item.Branch)
	seedWorktreeOwner(t, env, item)
	setHostWorktreeSessionState(t, env, item, string(session.StateStopped))
	if _, err := env.registry.SetSessionArchived(
		t.Context(),
		env.workspaceID,
		"worktree-owner-"+item.ID,
		true,
	); err != nil {
		t.Fatal(err)
	}
	target := extensioncontract.WorktreesRemoveParams{WorkspaceID: env.workspaceID, WorktreeID: item.ID}
	env.grant("different-provider", []string{"worktrees/remove"}, []string{"session.write"})
	_, err = env.call(t, "different-provider", "worktrees/remove", target)
	assertPromptHostError(t, err, HostAPINotFoundCode, "worktree_not_found")
	value, err := env.call(t, "checkout-provider", "worktrees/remove", target)
	if err != nil || value != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
		t.Fatalf("remove published worktree = %+v, error = %v", value, err)
	}
	if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed working copy remains: %v", err)
	}
}

func assertUnreadableWorktreeRefusal(
	t *testing.T, env *hostAPITestEnv, git func(string, ...string) string,
	item *worktree.Worktree, target extensioncontract.WorktreesRemoveParams,
) {
	t.Helper()
	git(item.Path, "read-tree", "HEAD")
	index := filepath.Join(item.GitDir, "index")
	original, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, []byte("corrupt index"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertWorktreeRefusal(t, env, target, "worktree_status_unreadable")
	if err := os.WriteFile(index, original, 0o600); err != nil {
		t.Fatal(err)
	}
}
