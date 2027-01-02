//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/acp"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestDaemonNativeAutomationToolsIntegrationLifecycleParity(t *testing.T) {
	t.Parallel()

	t.Run("Should walk default native and HTTP history pages over real SQLite without gaps", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager, db := newNativeAutomationIntegrationManager(t, ctx)
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Automation: manager},
			nativeApproveAllPolicyInputs(),
		)
		create := func(id toolspkg.ToolID, input string, key string) string {
			t.Helper()
			result, err := registry.Call(
				ctx,
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(input)},
			)
			if err != nil {
				t.Fatal(err)
			}
			return nativeAutomationResultResourceID(t, result, key)
		}
		jobID := create(
			toolspkg.ToolIDAutomationJobsCreate,
			`{"scope":"global","name":"paged-job","agent_name":"codex","prompt":"review","enabled":false,"schedule":{"mode":"every","interval":"1h"}}`,
			"job",
		)
		triggerID := create(
			toolspkg.ToolIDAutomationTriggersCreate,
			`{"scope":"global","name":"paged-trigger","agent_name":"codex","prompt":"review","enabled":false,"event":"session.stopped"}`,
			"trigger",
		)
		for index := range 106 {
			started := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(index/2) * time.Second)
			run := automationpkg.Run{
				ProfileID: store.DefaultProfileID,
				ID:        fmt.Sprintf("paged-%03d", index),
				Status:    automationpkg.RunCompleted,
				Attempt:   1,
				StartedAt: new(started),
			}
			if index%2 == 0 {
				run.JobID = jobID
			} else {
				run.TriggerID = triggerID
			}
			if _, err := db.CreateRun(ctx, run); err != nil {
				t.Fatal(err)
			}
		}
		handlers := &core.BaseHandlers{Automation: manager}
		router := gin.New()
		router.GET("/runs", handlers.ListAutomationRuns)
		router.GET("/jobs/:id/runs", handlers.AutomationJobRuns)
		router.GET("/triggers/:id/runs", handlers.AutomationTriggerRuns)
		for _, tc := range []struct {
			name  string
			id    toolspkg.ToolID
			input map[string]any
			path  string
			total int
		}{
			{"Should page all history", toolspkg.ToolIDAutomationRunsList, map[string]any{}, "/runs", 106},
			{"Should page job history", toolspkg.ToolIDAutomationJobsHistory, map[string]any{"job_id": jobID}, "/jobs/" + jobID + "/runs", 53},
			{"Should page trigger history", toolspkg.ToolIDAutomationTriggersHistory, map[string]any{"trigger_id": triggerID}, "/triggers/" + triggerID + "/runs", 53},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				for _, transport := range []string{"native", "http"} {
					seen := map[string]bool{}
					cursor := ""
					for {
						var page contract.RunsResponse
						if transport == "native" {
							input := maps.Clone(tc.input)
							input["cursor"] = cursor
							data, err := json.Marshal(input)
							if err != nil {
								t.Fatal(err)
							}
							result, err := registry.Call(
								ctx,
								toolspkg.Scope{Operator: true},
								toolspkg.CallRequest{ToolID: tc.id, Input: data},
							)
							if err != nil {
								t.Fatal(err)
							}
							if err := json.Unmarshal(result.Structured, &page); err != nil {
								t.Fatal(err)
							}
						} else {
							request := httptest.NewRequestWithContext(
								ctx,
								http.MethodGet,
								tc.path+"?cursor="+cursor,
								nil,
							)
							response := httptest.NewRecorder()
							router.ServeHTTP(response, request)
							if response.Code != http.StatusOK {
								t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
							}
							if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
								t.Fatal(err)
							}
						}
						if page.Page == nil || page.Page.Limit != 50 || len(page.Runs) > 50 {
							t.Fatalf("unbounded page: %#v", page.Page)
						}
						for _, run := range page.Runs {
							if seen[run.ID] {
								t.Fatalf("duplicate run %s", run.ID)
							}
							seen[run.ID] = true
							if tc.id == toolspkg.ToolIDAutomationJobsHistory && run.JobID != jobID {
								t.Fatal("foreign job run")
							}
							if tc.id == toolspkg.ToolIDAutomationTriggersHistory && run.TriggerID != triggerID {
								t.Fatal("foreign trigger run")
							}
						}
						if !page.Page.HasMore {
							break
						}
						if page.Page.NextCursor == "" || page.Page.NextCursor == cursor {
							t.Fatal("missing cursor progress")
						}
						cursor = page.Page.NextCursor
						if transport == "native" {
							changed := map[string]any{"cursor": page.Page.NextCursor, "status": "failed"}
							maps.Copy(changed, tc.input)
							data, err := json.Marshal(changed)
							if err != nil {
								t.Fatal(err)
							}
							_, err = registry.Call(
								ctx,
								toolspkg.Scope{Operator: true},
								toolspkg.CallRequest{ToolID: tc.id, Input: data},
							)
							if !errors.Is(err, automationpkg.ErrListCursorInvalid) {
								t.Fatalf("changed-filter cursor error=%v", err)
							}
						}

					}
					if len(seen) != tc.total {
						t.Fatalf("%s returned %d runs, want %d", transport, len(seen), tc.total)
					}
				}
			})
		}
	})

	t.Run("Should reject lifecycle commands before managing valid automation resources", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		manager, _ := newNativeAutomationIntegrationManager(t, ctx)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Automation: manager,
		}, nativeApproveAllPolicyInputs())

		// Rejection precedes creation so the empty-store assertion shares the lifecycle fixture.
		_, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsCreate,
				Input: json.RawMessage(
					`{"scope":"global","name":"blocked-restart","agent_name":"codex","prompt":"Run compozy daemon restart now","schedule":{"mode":"every","interval":"1h"}}`,
				),
			},
		)
		if err == nil {
			t.Fatal("Registry.Call(automation_jobs_create) error = nil, want lifecycle command rejection")
		}
		if !errors.Is(err, automationpkg.ErrDaemonLifecycleCommandBlocked) {
			t.Fatalf("Registry.Call(automation_jobs_create) error = %v, want ErrDaemonLifecycleCommandBlocked", err)
		}

		blockedErr, blockedErrMatched := errors.AsType[*automationpkg.DaemonLifecycleCommandError](err)
		if !blockedErrMatched {
			t.Fatalf("Registry.Call(automation_jobs_create) error = %T, want *DaemonLifecycleCommandError", err)
		}
		if blockedErr.Class != automationpkg.DaemonLifecycleCommandClassCompozyDaemon {
			t.Fatalf(
				"blocked command class = %q, want %q",
				blockedErr.Class,
				automationpkg.DaemonLifecycleCommandClassCompozyDaemon,
			)
		}
		reason, ok := toolspkg.ReasonOf(err)
		if !ok || reason != toolspkg.ReasonAutomationValidationFailed {
			t.Fatalf(
				"Registry.Call(automation_jobs_create) reason = %q, %v, want %q",
				reason,
				ok,
				toolspkg.ReasonAutomationValidationFailed,
			)
		}

		page, listErr := manager.ListJobs(
			ctx,
			automationpkg.JobListQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}},
		)
		if listErr != nil {
			t.Fatalf("manager.ListJobs() error = %v", listErr)
		}
		if len(page.Jobs) != 0 {
			t.Fatalf("manager.ListJobs() jobs = %#v, want no persisted job", page.Jobs)
		}

		jobCreateResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsCreate,
				Input: json.RawMessage(
					`{"scope":"global","name":"integration-daily","agent_name":"codex","prompt":"run integration","schedule":{"mode":"every","interval":"1h"}}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_create) error = %v", err)
		}
		jobID := nativeAutomationResultResourceID(t, jobCreateResult, "job")
		job, err := manager.GetJob(ctx, jobID)
		if err != nil {
			t.Fatalf("manager.GetJob(created) error = %v", err)
		}
		if job.Name != "integration-daily" || job.Source != automationpkg.JobSourceDynamic {
			t.Fatalf("created job = %#v, want dynamic integration job", job)
		}

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsUpdate,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q,"name":"integration-daily-updated"}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_update) error = %v", err)
		}
		job, err = manager.GetJob(ctx, jobID)
		if err != nil {
			t.Fatalf("manager.GetJob(updated) error = %v", err)
		}
		if job.Name != "integration-daily-updated" {
			t.Fatalf("job.Name = %q, want updated name", job.Name)
		}

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsDisable,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_disable) error = %v", err)
		}
		job, err = manager.GetJob(ctx, jobID)
		if err != nil {
			t.Fatalf("manager.GetJob(disabled) error = %v", err)
		}
		if job.Enabled {
			t.Fatal("job.Enabled = true, want false after disable tool")
		}

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsEnable,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_enable) error = %v", err)
		}

		jobRunResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsTrigger,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q,"wait":true}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_trigger) error = %v", err)
		}
		runID := nativeAutomationResultResourceID(t, jobRunResult, nativeAutomationToolsRunKey)
		run, err := manager.GetRun(ctx, runID)
		if err != nil {
			t.Fatalf("manager.GetRun(triggered) error = %v", err)
		}
		if run.JobID != jobID || run.Status != automationpkg.RunCompleted {
			t.Fatalf("triggered run = %#v, want completed run for %q", run, jobID)
		}

		historyResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsHistory,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q,"status":"completed"}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_history) error = %v", err)
		}
		requireNativeStructuredContains(t, historyResult, []byte(runID))

		runsResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationRunsList,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_runs_list) error = %v", err)
		}
		requireNativeStructuredContains(t, runsResult, []byte(runID))

		runGetResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationRunsGet,
				Input:  json.RawMessage(fmt.Sprintf(`{"run_id":%q}`, runID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_runs_get) error = %v", err)
		}
		requireNativeStructuredContains(t, runGetResult, []byte(jobID))

		triggerCreateResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationTriggersCreate,
				Input: json.RawMessage(
					`{"scope":"global","name":"integration-trigger","agent_name":"codex","prompt":"trigger {{ .Kind }}","event":"session.created"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_triggers_create) error = %v", err)
		}
		triggerID := nativeAutomationResultResourceID(t, triggerCreateResult, "trigger")
		trigger, err := manager.GetTrigger(ctx, triggerID)
		if err != nil {
			t.Fatalf("manager.GetTrigger(created) error = %v", err)
		}
		if trigger.Name != "integration-trigger" || trigger.Source != automationpkg.JobSourceDynamic {
			t.Fatalf("created trigger = %#v, want dynamic integration trigger", trigger)
		}

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationTriggersUpdate,
				Input: json.RawMessage(
					fmt.Sprintf(`{"trigger_id":%q,"name":"integration-trigger-updated"}`, triggerID),
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_triggers_update) error = %v", err)
		}
		trigger, err = manager.GetTrigger(ctx, triggerID)
		if err != nil {
			t.Fatalf("manager.GetTrigger(updated) error = %v", err)
		}
		if trigger.Name != "integration-trigger-updated" {
			t.Fatalf("trigger.Name = %q, want updated name", trigger.Name)
		}

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationTriggersDisable,
				Input:  json.RawMessage(fmt.Sprintf(`{"trigger_id":%q}`, triggerID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_triggers_disable) error = %v", err)
		}
		trigger, err = manager.GetTrigger(ctx, triggerID)
		if err != nil {
			t.Fatalf("manager.GetTrigger(disabled) error = %v", err)
		}
		if trigger.Enabled {
			t.Fatal("trigger.Enabled = true, want false after disable tool")
		}

		triggerHistoryResult, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationTriggersHistory,
				Input:  json.RawMessage(fmt.Sprintf(`{"trigger_id":%q}`, triggerID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_triggers_history) error = %v", err)
		}
		requireNativeStructuredContains(t, triggerHistoryResult, []byte(`"runs":[]`))

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationTriggersDelete,
				Input:  json.RawMessage(fmt.Sprintf(`{"trigger_id":%q}`, triggerID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_triggers_delete) error = %v", err)
		}
		if _, err = manager.GetTrigger(ctx, triggerID); !errors.Is(err, automationpkg.ErrTriggerNotFound) {
			t.Fatalf("manager.GetTrigger(deleted) error = %v, want ErrTriggerNotFound", err)
		}

		_, err = registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAutomationJobsDelete,
				Input:  json.RawMessage(fmt.Sprintf(`{"job_id":%q}`, jobID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(automation_jobs_delete) error = %v", err)
		}
		if _, err = manager.GetJob(ctx, jobID); !errors.Is(err, automationpkg.ErrJobNotFound) {
			t.Fatalf("manager.GetJob(deleted) error = %v, want ErrJobNotFound", err)
		}
	})
}

func newNativeAutomationIntegrationManager(
	t *testing.T,
	ctx context.Context,
	options ...automationpkg.Option,
) (*automationpkg.Manager, *globaldb.GlobalDB) {
	t.Helper()

	homePaths := testHomePaths(t)
	db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Fatalf("GlobalDB.Close() error = %v", err)
		}
	})

	resolver, err := workspacepkg.NewResolver(
		db,
		workspacepkg.WithHomePaths(homePaths),
		workspacepkg.WithLogger(discardLogger()),
		workspacepkg.WithConfigLoader(func(rootDir string) (compozyconfig.Config, error) {
			return compozyconfig.LoadForHome(homePaths, compozyconfig.WithWorkspaceRoot(rootDir))
		}),
	)
	if err != nil {
		t.Fatalf("NewResolver() error = %v", err)
	}
	workspaceRoot := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", workspaceRoot, err)
	}
	if _, err := resolver.ResolveOrRegister(ctx, workspaceRoot); err != nil {
		t.Fatalf("ResolveOrRegister(%q) error = %v", workspaceRoot, err)
	}

	manager, err := automationpkg.New(append([]automationpkg.Option{
		automationpkg.WithDispatcherOptions(automationpkg.WithDispatcherInstanceEvents(db.InstanceEvents(time.Minute))),
		automationpkg.WithStore(db),
		automationpkg.WithSessions(newNativeAutomationSessionManager()),
		automationpkg.WithWorkspaceResolver(resolver),
		automationpkg.WithConfig(compozyconfig.AutomationConfig{
			Enabled:           true,
			Timezone:          automationpkg.DefaultTimezone,
			MaxConcurrentJobs: automationpkg.DefaultMaxConcurrentJobs,
			DefaultFireLimit:  automationpkg.DefaultFireLimitConfig(),
		}),
		automationpkg.WithLogger(discardLogger()),
	}, options...)...)
	if err != nil {
		t.Fatalf("automation.New() error = %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})
	return manager, db
}

func newNativeAutomationSessionManager() *apitest.StubSessionManager {
	var mu sync.Mutex
	statuses := map[string]*session.Info{}
	var seq int
	return &apitest.StubSessionManager{
		CreateFn: func(_ context.Context, optsInput *session.CreateOpts) (*session.Session, error) {
			opts := *optsInput

			mu.Lock()
			defer mu.Unlock()
			seq++
			id := fmt.Sprintf("sess-integration-%d", seq)
			created := &session.Session{
				ID:          id,
				AgentName:   opts.AgentName,
				WorkspaceID: opts.Workspace,
				Workspace:   opts.WorkspacePath,
				Type:        opts.Type,
				State:       session.StateActive,
			}
			statuses[id] = created.Info()
			return created, nil
		},
		PromptFn: func(context.Context, string, string) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent)
			close(events)
			return events, nil
		},
		StopWithCauseFn: func(_ context.Context, id string, cause session.StopCause, detail string) error {
			mu.Lock()
			defer mu.Unlock()
			info := statuses[id]
			if info == nil {
				return nil
			}
			next := *info
			next.State = session.StateStopped
			next.StopDetail = detail
			statuses[id] = &next
			return nil
		},
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			mu.Lock()
			defer mu.Unlock()
			info := statuses[id]
			if info == nil {
				return nil, session.ErrSessionNotFound
			}
			return info, nil
		},
	}
}

func nativeAutomationResultResourceID(t *testing.T, result toolspkg.ToolResult, key string) string {
	t.Helper()

	var payload map[string]struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(result.Structured, &payload); err != nil {
		t.Fatalf("json.Unmarshal(%s) error = %v", result.Structured, err)
	}
	resource, ok := payload[key]
	if !ok {
		t.Fatalf("structured result = %s, want %q resource", result.Structured, key)
	}
	if resource.ID == "" {
		t.Fatalf("structured result = %s, want non-empty %s.id", result.Structured, key)
	}
	return resource.ID
}

func TestNativeAutomationUserAliasesIntegration(t *testing.T) {
	t.Parallel()
	for _, alias := range []string{"user", workspaceaccess.UserSelector} {
		t.Run("Should persist canonical User jobs and triggers from "+alias, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			manager, _ := newNativeAutomationIntegrationManager(t, ctx)
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{Automation: manager},
				nativeApproveAllPolicyInputs(),
			)
			scope := toolspkg.Scope{Operator: true}
			result, err := registry.Call(
				ctx,
				scope,
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDAutomationJobsCreate,
					Input: json.RawMessage(
						fmt.Sprintf(
							`{"scope":%q,"name":"personal-job","agent_name":"codex","prompt":"review","schedule":{"mode":"every","interval":"1h"}}`,
							alias,
						),
					),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			job, err := manager.GetJob(ctx, nativeAutomationResultResourceID(t, result, "job"))
			if err != nil || job.Scope != automationpkg.AutomationScopeGlobal || job.WorkspaceID != "" {
				t.Fatalf("job = %#v, %v", job, err)
			}
			result, err = registry.Call(
				ctx,
				scope,
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDAutomationTriggersCreate,
					Input: json.RawMessage(
						fmt.Sprintf(
							`{"scope":%q,"name":"personal-trigger","agent_name":"codex","prompt":"review","event":"session.stopped"}`,
							alias,
						),
					),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			trigger, err := manager.GetTrigger(ctx, nativeAutomationResultResourceID(t, result, "trigger"))
			if err != nil || trigger.Scope != automationpkg.AutomationScopeGlobal || trigger.WorkspaceID != "" {
				t.Fatalf("trigger = %#v, %v", trigger, err)
			}
			for _, id := range []toolspkg.ToolID{toolspkg.ToolIDAutomationJobsList, toolspkg.ToolIDAutomationTriggersList} {
				if _, err := registry.Call(
					ctx,
					scope,
					toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(fmt.Sprintf(`{"scope":%q}`, alias))},
				); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestScheduledAutomationJobsParity(t *testing.T) {
	t.Parallel()
	t.Run("Should share exact filters and expiration across native tools and HTTP", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var clock atomic.Int64
		clock.Store(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Unix())
		manager, db := newNativeAutomationIntegrationManager(
			t,
			ctx,
			automationpkg.WithManagerNow(func() time.Time { return time.Unix(clock.Load(), 0).UTC() }),
		)
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Automation: manager},
			nativeApproveAllPolicyInputs(),
		)
		call := func(tool toolspkg.ToolID, input string) toolspkg.ToolResult {
			t.Helper()
			result, err := registry.Call(
				ctx,
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: tool, Input: json.RawMessage(input)},
			)
			if err != nil {
				t.Fatal(err)
			}
			return result
		}
		instance, _, err := db.Instances().
			AdmitCreate(ctx, agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE agent_instances SET state='active' WHERE id=?", instance.ID); err != nil {
			t.Fatal(err)
		}
		h := &core.BaseHandlers{Automation: manager}
		router := gin.New()
		router.GET("/jobs", h.ListAutomationJobs)
		router.POST("/jobs", h.CreateAutomationJob)
		router.POST("/triggers", h.CreateAutomationTrigger)
		router.PATCH("/jobs/:id", h.UpdateAutomationJob)
		router.POST("/jobs/:id/trigger", h.TriggerAutomationJob)
		request := func(method, path, body string, want int) []byte {
			t.Helper()
			req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != want {
				t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body.String())
			}
			return response.Body.Bytes()
		}
		refused := request(
			http.MethodPost,
			"/triggers",
			`{"scope":"global","name":"incoming","agent_name":"coder","target_kind":"agent_instance","event":"webhook","delivery_mode":"act"}`,
			http.StatusBadRequest,
		)
		if !strings.Contains(string(refused), "act_mode_requires_schedule") {
			t.Fatalf("trigger error: %s", refused)
		}
		const definition = `{"scope":"global","name":"daily","agent_name":"coder","target_kind":"agent_instance","required_reads":[{"id":"thread","tool":"mcp__mail__get_thread","expected_args":{"threadId":"A"}}],"schedule":{"mode":"cron","expr":"0 9 * * *","timezone":"America/New_York"},"expires_at":"2031-01-01T00:00:00Z"}`
		request(
			http.MethodPost,
			"/jobs",
			strings.Replace(definition, "America/New_York", "Bad/Location", 1),
			http.StatusUnprocessableEntity,
		)
		request(
			http.MethodPost,
			"/jobs",
			strings.NewReplacer("daily", "abc", "coder", "coder-extra").Replace(definition),
			http.StatusCreated,
		)
		legacy := call(toolspkg.ToolIDAutomationJobsCreate, definition)
		var resultJob contract.JobResponse
		if err := json.Unmarshal(
			legacy.Structured,
			&resultJob,
		); err != nil || resultJob.Job.Warning != automationpkg.DeliveryModeWarning ||
			resultJob.Job.DeliveryMode != "check" {
			t.Fatalf("legacy job: %s %v", legacy.Structured, err)
		}
		jobID := nativeAutomationResultResourceID(t, legacy, "job")
		act := request(
			http.MethodPatch,
			"/jobs/"+jobID,
			`{"delivery_mode":"act","prompt":"Prepare the report."}`,
			http.StatusOK,
		)
		var acting contract.JobResponse
		if err := json.Unmarshal(
			act,
			&acting,
		); err != nil || acting.Job.DeliveryMode != "act" || acting.Job.JobAuthorPayload == nil ||
			acting.Job.AuthoredBy != "operator" ||
			strings.Contains(string(act), "author_words_json") {
			t.Fatalf("Act job: %s %v", act, err)
		}
		if stored, err := manager.GetJob(
			ctx,
			jobID,
		); err != nil || len(stored.RequiredReads) != 1 ||
			stored.RequiredReads[0].ExpectedArgs["threadId"] != "A" {
			t.Fatalf("created reads %+v: %v", stored.RequiredReads, err)
		}
		call(
			toolspkg.ToolIDAutomationJobsUpdate,
			fmt.Sprintf(
				`{"job_id":%q,"delivery_mode":"report_always","required_reads":[{"id":"thread","tool":"mcp__mail__*","expected_args":{"threadId":"B"},"require_complete":true}]}`,
				jobID,
			),
		)
		path := "/jobs/" + jobID
		request(
			http.MethodPatch,
			path,
			`{"required_reads":[{"id":"thread","tool":"mcp__mail__read","expected_args":{"threadId":123}}]}`,
			http.StatusUnprocessableEntity,
		)
		request(http.MethodPatch, path, `{"respect_quiet_window":false}`, http.StatusOK)
		native := call(toolspkg.ToolIDAutomationJobsList, `{"target":"agent_instance","agent_name":"coder","limit":1}`)
		for _, data := range [][]byte{native.Structured, request(http.MethodGet, "/jobs?target=agent_instance&agent_name=coder&limit=1", "", http.StatusOK)} {
			var page contract.JobsResponse
			if err := json.Unmarshal(
				data,
				&page,
			); err != nil || len(page.Jobs) != 1 || page.Page.Total != 1 ||
				page.Page.HasMore {
				t.Fatalf("page: %s %v", data, err)
			}
			job := page.Jobs[0]
			if len(job.RequiredReads) != 1 || job.RequiredReads[0].ExpectedArgs["threadId"] != "B" ||
				job.RequiredReads[0].Tool != "mcp__mail__*" ||
				job.ID != jobID ||
				job.DeliveryMode != "report_always" ||
				job.Schedule == nil ||
				job.Schedule.Timezone != "America/New_York" ||
				job.RespectQuietWindow == nil ||
				*job.RespectQuietWindow {
				t.Fatalf("job: %+v", job)
			}
		}
		call(toolspkg.ToolIDAutomationJobsTrigger, fmt.Sprintf(`{"job_id":%q,"wait":true}`, jobID))
		request(http.MethodPost, path+"/trigger?wait=true", "", http.StatusOK)
		var count int
		if err := db.DB().
			QueryRowContext(ctx, "SELECT count(*) FROM agent_instance_events WHERE instance_id=? AND job_id=?", instance.ID, jobID).
			Scan(&count); err != nil ||
			count != 2 {
			t.Fatalf("deliveries: %d %v", count, err)
		}
		request(http.MethodPatch, path, `{"required_reads":[]}`, http.StatusOK)
		if stored, err := manager.GetJob(ctx, jobID); err != nil || len(stored.RequiredReads) != 0 {
			t.Fatalf("cleared reads %+v: %v", stored.RequiredReads, err)
		}
		if err := db.DB().
			QueryRowContext(ctx, `SELECT count(*) FROM agent_instance_events WHERE instance_id=? AND job_id=? AND json_extract(required_reads,'$[0].expected_args.threadId')='B'`, instance.ID, jobID).
			Scan(&count); err != nil ||
			count != 2 {
			t.Fatalf("event snapshots %d: %v", count, err)
		}
		foreign, err := manager.ListJobs(
			ctx,
			automationpkg.JobListQuery{
				ReadScope: store.ReadScope{ProfileID: "foreign"},
				AgentName: "coder",
				Target:    "agent_instance",
			},
		)
		if err != nil || foreign.Total != 0 {
			t.Fatalf("foreign page: %+v %v", foreign, err)
		}
		clock.Store(time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC).Unix())
		data := request(http.MethodPost, path+"/trigger", "", http.StatusConflict)
		var failure contract.ErrorPayload
		if err := json.Unmarshal(data, &failure); err != nil || failure.Code != "automation_job_expired" {
			t.Fatalf("expired: %s %v", data, err)
		}
	})
}
