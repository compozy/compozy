package automation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	globalseed "github.com/compozy/compozy/internal/testutil/storeseed/global"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/jonboulle/clockwork"
)

var automationTestStoreSeed *globalseed.Seed

func TestMain(m *testing.M) {
	os.Exit(runAutomationTests(m))
}

func runAutomationTests(m *testing.M) (code int) {
	seed, err := globalseed.New(context.Background())
	if err != nil {
		reportAutomationTestMainError("create store seed: %v", err)
		return 1
	}
	defer func() {
		if err := seed.Close(); err != nil {
			reportAutomationTestMainError("close store seed: %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()
	automationTestStoreSeed = seed
	return m.Run()
}

func reportAutomationTestMainError(format string, args ...any) {
	if _, err := fmt.Fprintf(os.Stderr, "automation tests: "+format+"\n", args...); err != nil {
		panic(err)
	}
}

func TestCloneAutomationModels(t *testing.T) {
	t.Parallel()

	t.Run("Should deep clone jobs", func(t *testing.T) {
		t.Parallel()

		job := Job{
			Schedule: &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"},
			Task: &JobTaskConfig{
				Title: "Legacy",
			},
			LoopTarget: &LoopTarget{
				Inputs:       map[string]any{"nested": map[string]any{"value": "original"}},
				InputMapping: map[string]string{"topic": "input.topic"},
			},
		}

		cloned := CloneJob(job)
		cloned.Schedule.Interval = "2h"
		cloned.Task.Title = "Changed"
		clonedNested, ok := cloned.LoopTarget.Inputs["nested"].(map[string]any)
		if !ok {
			t.Fatalf(
				"CloneJob().LoopTarget.Inputs[nested] type = %T, want map[string]any",
				cloned.LoopTarget.Inputs["nested"],
			)
		}
		clonedNested["value"] = "changed"
		cloned.LoopTarget.InputMapping["topic"] = "input.changed"
		sourceNested, ok := job.LoopTarget.Inputs["nested"].(map[string]any)
		if !ok {
			t.Fatalf(
				"job.LoopTarget.Inputs[nested] type = %T, want map[string]any",
				job.LoopTarget.Inputs["nested"],
			)
		}

		if job.Schedule.Interval != "1h" || job.Task.Title != "Legacy" ||
			sourceNested["value"] != "original" ||
			job.LoopTarget.InputMapping["topic"] != "input.topic" {
			t.Fatalf("CloneJob() mutated source job: %#v", job)
		}
	})

	t.Run("Should deep clone triggers", func(t *testing.T) {
		t.Parallel()

		trigger := Trigger{
			Filter: map[string]string{"data.agent_name": "reviewer"},
			LoopTarget: &LoopTarget{
				Inputs: map[string]any{"items": []any{"original"}},
			},
		}

		cloned := CloneTrigger(trigger)
		cloned.Filter["data.agent_name"] = "writer"
		clonedItems, ok := cloned.LoopTarget.Inputs["items"].([]any)
		if !ok {
			t.Fatalf(
				"CloneTrigger().LoopTarget.Inputs[items] type = %T, want []any",
				cloned.LoopTarget.Inputs["items"],
			)
		}
		clonedItems[0] = "changed"
		sourceItems, ok := trigger.LoopTarget.Inputs["items"].([]any)
		if !ok {
			t.Fatalf(
				"trigger.LoopTarget.Inputs[items] type = %T, want []any",
				trigger.LoopTarget.Inputs["items"],
			)
		}

		if trigger.Filter["data.agent_name"] != "reviewer" ||
			sourceItems[0] != "original" {
			t.Fatalf("CloneTrigger() mutated source trigger: %#v", trigger)
		}
	})
}

func TestManagerStartSyncsConfigDefinitionsAndPreservesDynamicEntries(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Jobs: []compozyconfig.AutomationJob{
			managerConfigJob(AutomationScopeWorkspace, "config-job", h.workspaceRoot, ScheduleSpec{
				Mode:     ScheduleModeEvery,
				Interval: "1h",
			}),
		},
		Triggers: []compozyconfig.AutomationTrigger{
			managerConfigTrigger(AutomationScopeWorkspace, "config-trigger", h.workspaceRoot, "session.stopped"),
		},
	}

	dynamicJob, err := h.db.CreateJob(h.ctx, testJob(AutomationScopeGlobal, "dynamic-job", ""))
	if err != nil {
		t.Fatalf("CreateJob(dynamic) error = %v", err)
	}
	dynamicTrigger := Trigger{
		ID:        "trigger-dynamic-session-stopped",
		ProfileID: store.DefaultProfileID,
		Scope:     AutomationScopeGlobal,
		Name:      "dynamic-trigger",
		AgentName: "reviewer",
		Prompt:    `Review session {{ index .Data "session_id" }}`,
		Event:     "session.stopped",
		Enabled:   true,
		Retry:     DefaultRetryConfig(),
		FireLimit: DefaultFireLimitConfig(),
		Source:    JobSourceDynamic,
	}
	dynamicTrigger, err = h.db.CreateTrigger(h.ctx, dynamicTrigger)
	if err != nil {
		t.Fatalf("CreateTrigger(dynamic) error = %v", err)
	}

	manager := h.newManager(t, cfg)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})
	jobs, err := manager.Jobs(h.ctx)
	if err != nil {
		t.Fatalf("manager.Jobs() error = %v", err)
	}
	if got, want := len(jobs), 2; got != want {
		t.Fatalf("len(jobs) = %d, want %d", got, want)
	}
	if findJobByID(jobs, dynamicJob.ID) == nil {
		t.Fatalf("jobs missing dynamic job %q", dynamicJob.ID)
	}

	configJob, err := manager.resolveConfigJob(h.ctx, cfg.Jobs[0])
	if err != nil {
		t.Fatalf("resolveConfigJob() error = %v", err)
	}
	gotConfigJob := findJobByID(jobs, configJob.ID)
	if gotConfigJob == nil {
		t.Fatalf("jobs missing config job %q", configJob.ID)
		return
	}
	if got, want := gotConfigJob.Source, JobSourceConfig; got != want {
		t.Fatalf("config job source = %q, want %q", got, want)
	}
	if got, want := gotConfigJob.WorkspaceID, h.workspace.ID; got != want {
		t.Fatalf("config job workspace_id = %q, want %q", got, want)
	}

	triggers, err := manager.Triggers(h.ctx)
	if err != nil {
		t.Fatalf("manager.Triggers() error = %v", err)
	}
	if got, want := len(triggers), 2; got != want {
		t.Fatalf("len(triggers) = %d, want %d", got, want)
	}
	if findTriggerByID(triggers, dynamicTrigger.ID) == nil {
		t.Fatalf("triggers missing dynamic trigger %q", dynamicTrigger.ID)
	}

	configTrigger, err := manager.resolveConfigTrigger(h.ctx, cfg.Triggers[0])
	if err != nil {
		t.Fatalf("resolveConfigTrigger() error = %v", err)
	}
	gotConfigTrigger := findTriggerByID(triggers, configTrigger.ID)
	if gotConfigTrigger == nil {
		t.Fatalf("triggers missing config trigger %q", configTrigger.ID)
		return
	}
	if got, want := gotConfigTrigger.Source, JobSourceConfig; got != want {
		t.Fatalf("config trigger source = %q, want %q", got, want)
	}
	if got, want := gotConfigTrigger.WorkspaceID, h.workspace.ID; got != want {
		t.Fatalf("config trigger workspace_id = %q, want %q", got, want)
	}
}

func TestManagerStartPreservesCallerContextValuesInRuntimeContext(t *testing.T) {
	t.Parallel()

	type contextKey string

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	const key contextKey = "trace"
	startCtx := context.WithValue(h.ctx, key, "automation-runtime")

	if err := manager.Start(startCtx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	if got, want := manager.runtimeCtx.Value(key), any("automation-runtime"); got != want {
		t.Fatalf("manager.runtimeCtx.Value(%q) = %#v, want %#v", key, got, want)
	}
	if err := manager.runtimeCtx.Err(); err != nil {
		t.Fatalf("manager.runtimeCtx.Err() = %v, want nil", err)
	}
}

func TestManagerStartUpdatesConfigDefinitionsAndPreservesEnabledOverlays(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Jobs: []compozyconfig.AutomationJob{
			managerConfigJob(AutomationScopeWorkspace, "config-job", h.workspaceRoot, ScheduleSpec{
				Mode:     ScheduleModeEvery,
				Interval: "45m",
			}),
		},
		Triggers: []compozyconfig.AutomationTrigger{
			managerConfigTrigger(AutomationScopeWorkspace, "config-trigger", h.workspaceRoot, "session.stopped"),
		},
	}

	manager := h.newManager(t, cfg)

	oldJobRaw := cfg.Jobs[0]
	oldJobRaw.Prompt = "old prompt"
	oldJobRaw.Schedule = ScheduleSpec{
		Mode:     ScheduleModeEvery,
		Interval: "30m",
	}
	oldJob, err := manager.resolveConfigJob(h.ctx, oldJobRaw)
	if err != nil {
		t.Fatalf("resolveConfigJob(old) error = %v", err)
	}
	if _, err := h.db.CreateJob(h.ctx, oldJob); err != nil {
		t.Fatalf("CreateJob(old config) error = %v", err)
	}
	if _, err := h.db.SetJobEnabledOverlay(h.ctx, JobEnabledOverlay{
		JobID:           oldJob.ID,
		EnabledOverride: false,
	}); err != nil {
		t.Fatalf("SetJobEnabledOverlay() error = %v", err)
	}

	oldTriggerRaw := cfg.Triggers[0]
	oldTriggerRaw.Prompt = `old trigger {{ index .Data "session_id" }}`
	oldTriggerRaw.Filter = map[string]string{"data.agent_name": "old-agent"}
	oldTrigger, err := manager.resolveConfigTrigger(h.ctx, oldTriggerRaw)
	if err != nil {
		t.Fatalf("resolveConfigTrigger(old) error = %v", err)
	}
	if _, err := h.db.CreateTrigger(h.ctx, oldTrigger); err != nil {
		t.Fatalf("CreateTrigger(old config) error = %v", err)
	}
	if _, err := h.db.SetTriggerEnabledOverlay(h.ctx, TriggerEnabledOverlay{
		TriggerID:       oldTrigger.ID,
		EnabledOverride: false,
	}); err != nil {
		t.Fatalf("SetTriggerEnabledOverlay() error = %v", err)
	}

	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	updatedJob, err := h.db.GetJob(h.ctx, oldJob.ID)
	if err != nil {
		t.Fatalf("GetJob(updated config) error = %v", err)
	}
	if got, want := updatedJob.Prompt, cfg.Jobs[0].Prompt; got != want {
		t.Fatalf("updated job prompt = %q, want %q", got, want)
	}
	if updatedJob.Schedule == nil || updatedJob.Schedule.Interval != cfg.Jobs[0].Schedule.Interval {
		t.Fatalf("updated job schedule = %#v, want interval %q", updatedJob.Schedule, cfg.Jobs[0].Schedule.Interval)
	}
	if !updatedJob.Enabled {
		t.Fatal("updated config job enabled default = false, want true")
	}

	effectiveJobs, err := manager.Jobs(h.ctx)
	if err != nil {
		t.Fatalf("manager.Jobs() error = %v", err)
	}
	effectiveJob := findJobByID(effectiveJobs, oldJob.ID)
	if effectiveJob == nil || effectiveJob.Enabled {
		t.Fatalf("effective config job = %#v, want enabled overlay false", effectiveJob)
	}

	updatedTrigger, err := h.db.GetTrigger(h.ctx, oldTrigger.ID)
	if err != nil {
		t.Fatalf("GetTrigger(updated config) error = %v", err)
	}
	if got, want := updatedTrigger.Prompt, cfg.Triggers[0].Prompt; got != want {
		t.Fatalf("updated trigger prompt = %q, want %q", got, want)
	}
	if got, want := updatedTrigger.Filter["data.agent_name"], cfg.Triggers[0].Filter["data.agent_name"]; got != want {
		t.Fatalf("updated trigger filter = %q, want %q", got, want)
	}
	if !updatedTrigger.Enabled {
		t.Fatal("updated config trigger enabled default = false, want true")
	}

	effectiveTriggers, err := manager.Triggers(h.ctx)
	if err != nil {
		t.Fatalf("manager.Triggers() error = %v", err)
	}
	effectiveTrigger := findTriggerByID(effectiveTriggers, oldTrigger.ID)
	if effectiveTrigger == nil || effectiveTrigger.Enabled {
		t.Fatalf("effective config trigger = %#v, want enabled overlay false", effectiveTrigger)
	}
}

func TestManagerStatusReportsCountsAndNextFire(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	nextFire := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	syncTime := time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Jobs: []compozyconfig.AutomationJob{
			managerConfigJob(AutomationScopeWorkspace, "enabled-job", h.workspaceRoot, ScheduleSpec{
				Mode: ScheduleModeAt,
				Time: nextFire.Format(time.RFC3339),
			}),
			func() compozyconfig.AutomationJob {
				job := managerConfigJob(AutomationScopeWorkspace, "disabled-job", h.workspaceRoot, ScheduleSpec{
					Mode:     ScheduleModeEvery,
					Interval: "2h",
				})
				job.Enabled = false
				return job
			}(),
		},
		Triggers: []compozyconfig.AutomationTrigger{
			managerConfigTrigger(AutomationScopeWorkspace, "enabled-trigger", h.workspaceRoot, "session.stopped"),
			func() compozyconfig.AutomationTrigger {
				trigger := managerConfigTrigger(
					AutomationScopeWorkspace,
					"disabled-trigger",
					h.workspaceRoot,
					"ext.test.completed",
				)
				trigger.Enabled = false
				trigger.Filter = nil
				return trigger
			}(),
		},
	}

	manager := h.newManager(
		t,
		cfg,
		WithManagerNow(func() time.Time { return syncTime }),
		WithDispatcherOptions(WithDispatcherMaxConcurrent(2)),
		WithSchedulerOptions(WithSchedulerStopTimeout(time.Second)),
		WithTriggerEngineOptions(WithTriggerEngineWebhookFreshnessWindow(2*time.Minute)),
	)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	status, err := manager.Status(h.ctx)
	if err != nil {
		t.Fatalf("manager.Status() error = %v", err)
	}
	if !status.Running {
		t.Fatal("status.Running = false, want true")
	}
	if !status.SchedulerRunning {
		t.Fatal("status.SchedulerRunning = false, want true")
	}
	if got, want := status.Jobs, (ResourceStatus{Total: 2, Enabled: 1}); got != want {
		t.Fatalf("status.Jobs = %#v, want %#v", got, want)
	}
	if got, want := status.Triggers, (ResourceStatus{Total: 2, Enabled: 1}); got != want {
		t.Fatalf("status.Triggers = %#v, want %#v", got, want)
	}
	if got, want := len(status.ScheduledJobs), 1; got != want {
		t.Fatalf("len(status.ScheduledJobs) = %d, want %d", got, want)
	}
	if status.NextFire == nil {
		t.Fatal("status.NextFire = nil, want non-nil")
	}
	if got := status.NextFire.UTC(); got.Sub(nextFire) > time.Second || nextFire.Sub(got) > time.Second {
		t.Fatalf("status.NextFire = %s, want about %s", got.Format(time.RFC3339), nextFire.Format(time.RFC3339))
	}
	if got, want := status.LastSync.JobsSynced, 2; got != want {
		t.Fatalf("status.LastSync.JobsSynced = %d, want %d", got, want)
	}
	if got, want := status.LastSync.TriggersSynced, 2; got != want {
		t.Fatalf("status.LastSync.TriggersSynced = %d, want %d", got, want)
	}
	if got, want := status.LastSync.SyncedAt, syncTime; got != want {
		t.Fatalf("status.LastSync.SyncedAt = %s, want %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
	}
}

func TestManagerObserversHandleNilManagerAndAgentEvents(t *testing.T) {
	t.Parallel()

	t.Run("Should tolerate nil session and hook managers", func(t *testing.T) {
		t.Parallel()

		var sessionObserver managerSessionObserver
		sessionObserver.OnSessionCreated(testutil.Context(t), nil)
		sessionObserver.OnSessionStopped(testutil.Context(t), nil)
		sessionObserver.OnAgentEvent(testutil.Context(t), "agent.event", map[string]any{"k": "v"})

		var hookSink managerHookTelemetrySink
		if err := hookSink.WriteHookRecord(testutil.Context(t), "sess", hookspkg.HookRunRecord{}); err != nil {
			t.Fatalf("WriteHookRecord(nil manager) error = %v", err)
		}
	})
}

func TestManagerSetEnabledForConfigBackedDefinitionsUsesOverlaysOnly(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Jobs: []compozyconfig.AutomationJob{
			managerConfigJob(AutomationScopeWorkspace, "config-job", h.workspaceRoot, ScheduleSpec{
				Mode:     ScheduleModeEvery,
				Interval: "1h",
			}),
		},
		Triggers: []compozyconfig.AutomationTrigger{
			managerConfigTrigger(AutomationScopeWorkspace, "config-trigger", h.workspaceRoot, "session.stopped"),
		},
	}

	manager := h.newManager(t, cfg)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	configJob, err := manager.resolveConfigJob(h.ctx, cfg.Jobs[0])
	if err != nil {
		t.Fatalf("resolveConfigJob() error = %v", err)
	}
	configTrigger, err := manager.resolveConfigTrigger(h.ctx, cfg.Triggers[0])
	if err != nil {
		t.Fatalf("resolveConfigTrigger() error = %v", err)
	}

	updatedJob, err := manager.SetJobEnabled(h.ctx, configJob.ID, false)
	if err != nil {
		t.Fatalf("SetJobEnabled() error = %v", err)
	}
	if updatedJob.Enabled {
		t.Fatalf("SetJobEnabled() returned enabled=%v, want false", updatedJob.Enabled)
	}

	updatedTrigger, err := manager.SetTriggerEnabled(h.ctx, configTrigger.ID, false)
	if err != nil {
		t.Fatalf("SetTriggerEnabled() error = %v", err)
	}
	if updatedTrigger.Enabled {
		t.Fatalf("SetTriggerEnabled() returned enabled=%v, want false", updatedTrigger.Enabled)
	}

	storedJob, err := h.db.GetJob(h.ctx, configJob.ID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if !storedJob.Enabled {
		t.Fatal("stored config job enabled default = false, want true")
	}
	jobOverlay, err := h.db.GetJobEnabledOverlay(h.ctx, configJob.ID)
	if err != nil {
		t.Fatalf("GetJobEnabledOverlay() error = %v", err)
	}
	if jobOverlay.EnabledOverride {
		t.Fatal("job overlay enabled_override = true, want false")
	}

	storedTrigger, err := h.db.GetTrigger(h.ctx, configTrigger.ID)
	if err != nil {
		t.Fatalf("GetTrigger() error = %v", err)
	}
	if !storedTrigger.Enabled {
		t.Fatal("stored config trigger enabled default = false, want true")
	}
	triggerOverlay, err := h.db.GetTriggerEnabledOverlay(h.ctx, configTrigger.ID)
	if err != nil {
		t.Fatalf("GetTriggerEnabledOverlay() error = %v", err)
	}
	if triggerOverlay.EnabledOverride {
		t.Fatal("trigger overlay enabled_override = true, want false")
	}

	status, err := manager.Status(h.ctx)
	if err != nil {
		t.Fatalf("manager.Status() error = %v", err)
	}
	if got, want := status.Jobs.Enabled, 0; got != want {
		t.Fatalf("status.Jobs.Enabled = %d, want %d", got, want)
	}
	if got, want := status.Triggers.Enabled, 0; got != want {
		t.Fatalf("status.Triggers.Enabled = %d, want %d", got, want)
	}
	if got := len(status.ScheduledJobs); got != 0 {
		t.Fatalf("len(status.ScheduledJobs) = %d, want 0 after disabling config job", got)
	}

	if _, err := manager.SetJobEnabled(h.ctx, configJob.ID, true); err != nil {
		t.Fatalf("SetJobEnabled(re-enable) error = %v", err)
	}
	if _, err := manager.SetTriggerEnabled(h.ctx, configTrigger.ID, true); err != nil {
		t.Fatalf("SetTriggerEnabled(re-enable) error = %v", err)
	}
	if _, err := h.db.GetJobEnabledOverlay(h.ctx, configJob.ID); err == nil {
		t.Fatal("GetJobEnabledOverlay() error = nil after re-enable, want overlay removed")
	}
	if _, err := h.db.GetTriggerEnabledOverlay(h.ctx, configTrigger.ID); err == nil {
		t.Fatal("GetTriggerEnabledOverlay() error = nil after re-enable, want overlay removed")
	}
}

func TestManagerObserversAndRunsRouteTriggerEvents(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Triggers: []compozyconfig.AutomationTrigger{
			func() compozyconfig.AutomationTrigger {
				trigger := managerConfigTrigger(
					AutomationScopeWorkspace,
					"session-created",
					h.workspaceRoot,
					"session.created",
				)
				trigger.Filter = map[string]string{"data.agent_name": "reviewer"}
				return trigger
			}(),
			managerConfigTrigger(AutomationScopeWorkspace, "session-stopped", h.workspaceRoot, "session.stopped"),
			func() compozyconfig.AutomationTrigger {
				trigger := managerConfigTrigger(
					AutomationScopeWorkspace,
					"hook-completed",
					h.workspaceRoot,
					"hook.test-hook.completed",
				)
				trigger.Filter = map[string]string{"data.hook_outcome": "applied"}
				return trigger
			}(),
			managerConfigTrigger(AutomationScopeWorkspace, "extension", h.workspaceRoot, "ext.test.completed"),
		},
	}

	manager := h.newManager(t, cfg)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	h.sessions.setStatus(&session.Info{
		ID:          "sess-hook",
		Name:        "hook-session",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Type:        session.SessionTypeUser,
	})

	sessionObserver := manager.SessionObserver()
	sessionObserver.OnSessionCreated(h.ctx, &session.Session{
		ID:          "sess-created",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Workspace:   h.workspace.RootDir,
		Type:        session.SessionTypeUser,
		State:       session.StateActive,
	})
	sessionObserver.OnSessionStopped(h.ctx, &session.Session{
		ID:          "sess-stopped",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Workspace:   h.workspace.RootDir,
		Type:        session.SessionTypeUser,
		State:       session.StateStopped,
	})
	sessionObserver.OnAgentEvent(h.ctx, "sess-created", acp.AgentEvent{})

	if err := manager.HookTelemetrySink().WriteHookRecord(h.ctx, "sess-hook", hookspkg.HookRunRecord{
		HookName:   "test-hook",
		Event:      hookspkg.HookSessionPostStop,
		Source:     hookspkg.HookSourceConfig,
		Mode:       hookspkg.HookModeSync,
		Outcome:    hookspkg.HookRunOutcomeApplied,
		RecordedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("WriteHookRecord() error = %v", err)
	}
	if _, err := manager.triggerEngineSnapshot().Fire(h.ctx, ActivationEnvelope{
		Kind:        "ext.test.completed",
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Source:      ActivationSourceObserver,
		Data:        map[string]any{},
	}); err != nil {
		t.Fatalf("Fire() error = %v", err)
	}

	joinOwnedRuns(t, manager)
	if got, want := h.sessions.promptCount(), 4; got != want {
		t.Fatalf("Prompt() call count = %d, want %d", got, want)
	}

	runs, err := manager.Runs(h.ctx, RunQuery{ReadScope: store.ReadScope{AllProfiles: true}})
	if err != nil {
		t.Fatalf("manager.Runs() error = %v", err)
	}
	if got, want := len(runs), 4; got != want {
		t.Fatalf("len(runs) = %d, want %d", got, want)
	}
}

func TestManagerSessionEventRuns(t *testing.T) {
	t.Parallel()

	newEventManager := func(t *testing.T, h *managerHarness, event string, options ...Option) *Manager {
		t.Helper()
		manager := h.newManager(t, compozyconfig.AutomationConfig{
			Triggers: []compozyconfig.AutomationTrigger{
				managerConfigTrigger(AutomationScopeWorkspace, "session-event", h.workspaceRoot, event),
			},
		}, options...)
		if err := manager.Start(h.ctx); err != nil {
			t.Fatalf("manager.Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("manager.Shutdown() error = %v", err)
			}
		})
		return manager
	}

	t.Run("Should resume a queued event exactly once after shutdown during a drain", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		var gate admission.Gate
		gate.Drain()
		manager := newEventManager(t, h, sessionEventCreated, WithDispatcherOptions(WithDispatcherWorkAdmission(&gate)))
		result, err := manager.triggerEngineSnapshot().FireSessionCreated(h.ctx, &session.Session{
			ID: "source", WorkspaceID: h.workspace.ID, Workspace: h.workspace.RootDir, AgentName: "reviewer",
		})
		if err != nil || len(result.Runs) != 1 || !isPendingEvent(result.Runs[0]) {
			t.Fatalf("queued event = %+v, error = %v", result, err)
		}
		id := result.Runs[0].ID
		if run, err := manager.GetRun(h.ctx, id); err != nil || run.Metadata[pendingEventKey] != nil {
			t.Fatalf("public history exposes a pending envelope: %+v, error = %v", run, err)
		}
		if err := manager.Shutdown(h.ctx); err != nil {
			t.Fatal(err)
		}
		if got := h.sessions.promptCount(); got != 0 {
			t.Fatalf("prompts during drain = %d", got)
		}
		gate.Undrain()
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		joinOwnedRuns(t, manager)
		runs := listManagerRuns(t, h, manager)
		if len(runs) != 1 || runs[0].Status != RunCompleted || runs[0].ID != id || runs[0].StartedAt == nil ||
			h.sessions.promptCount() != 1 {
			t.Fatalf("resumed runs = %+v, prompts = %d", runs, h.sessions.promptCount())
		}
	})

	for _, tc := range []struct {
		name  string
		event string
		fire  func(session.Notifier, context.Context, *session.Session)
	}{
		{
			name:  "Should return from a created session before the triggered turn ends",
			event: sessionEventCreated,
			fire:  session.Notifier.OnSessionCreated,
		},
		{
			name:  "Should return from a stopped session before the triggered turn ends",
			event: sessionEventStopped,
			fire:  session.Notifier.OnSessionStopped,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newManagerHarness(t)
			release := make(chan struct{})
			h.sessions = newManagerSessionStub(sessionAttemptPlan{promptRelease: release})
			manager := newEventManager(t, h, tc.event)
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				// The context of the source session ends with its operation.
				ctx, cancel := context.WithCancel(h.ctx)
				defer cancel()
				tc.fire(manager.SessionObserver(), ctx, &session.Session{
					ID:          "sess-source",
					AgentName:   "reviewer",
					WorkspaceID: h.workspace.ID,
					Workspace:   h.workspace.RootDir,
				})
			}()
			waitForAutomationSignal(t, returned, "the session observer")
			close(release)
			joinOwnedRuns(t, manager)
			if runs := listManagerRuns(t, h, manager); len(runs) != 1 || runs[0].Status != RunCompleted {
				t.Fatalf("runs = %#v, want one completed run", runs)
			}
		})
	}

	hookRecord := hookspkg.HookRunRecord{HookName: "audit", Outcome: hookspkg.HookRunOutcomeApplied}

	t.Run("Should end a chain of sessions that start the same hook automation", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		release := make(chan struct{})
		plans := make([]sessionAttemptPlan, 4)
		for index := range plans {
			plans[index] = sessionAttemptPlan{
				workspaceID: h.workspace.ID, promptStarted: make(chan struct{}, 1), promptRelease: release,
			}
		}
		h.sessions = newManagerSessionStub(plans...)
		h.sessions.setStatus(&session.Info{ID: "sess-source", WorkspaceID: h.workspace.ID})
		manager := newEventManager(t, h, hookCompletionEvent(hookRecord.HookName))
		// Tool and turn hooks of a session use contexts that carry no nesting level.
		sources := []string{"sess-source", "sess-1", "sess-2"}
		for index, source := range sources {
			if err := manager.HookTelemetrySink().WriteHookRecord(h.ctx, source, hookRecord); err != nil {
				t.Fatalf("WriteHookRecord(%s) error = %v", source, err)
			}
			waitForAutomationSignal(t, plans[index].promptStarted, "the run of "+source)
		}
		if err := manager.HookTelemetrySink().WriteHookRecord(h.ctx, "sess-3", hookRecord); err != nil {
			t.Fatalf("WriteHookRecord(sess-3) error = %v", err)
		}
		close(release)
		joinOwnedRuns(t, manager)
		if got, want := len(listManagerRuns(t, h, manager)), len(sources); got != want {
			t.Fatalf("runs = %d, want %d before the nesting limit", got, want)
		}
	})

	t.Run("Should not read the session of a hook without a ready automation", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		h.sessions.setStatus(&session.Info{ID: "sess-source", WorkspaceID: h.workspace.ID})
		manager := newEventManager(t, h, hookCompletionEvent(hookRecord.HookName))
		fire := func(record hookspkg.HookRunRecord) {
			t.Helper()
			if err := manager.HookTelemetrySink().WriteHookRecord(h.ctx, "sess-source", record); err != nil {
				t.Fatalf("WriteHookRecord() error = %v", err)
			}
			joinOwnedRuns(t, manager)
		}
		fire(hookspkg.HookRunRecord{HookName: "unrelated", Outcome: hookspkg.HookRunOutcomeApplied})
		if got := h.sessions.statusReadCount(); got != 0 {
			t.Fatalf("session reads for an unrelated hook = %d, want 0", got)
		}
		// The run after the limit learns the hold. Later events stay cheap until the limit has room.
		for range DefaultFireLimitConfig().Max + 3 {
			fire(hookRecord)
		}
		if got, want := h.sessions.statusReadCount(), DefaultFireLimitConfig().Max+1; got != want {
			t.Fatalf("session reads = %d, want %d", got, want)
		}
		if got, want := h.sessions.promptCount(), DefaultFireLimitConfig().Max; got != want {
			t.Fatalf("Prompt() call count = %d, want %d", got, want)
		}
	})
}

func TestManagerDisabledWebhookReturnsDistinctRejection(t *testing.T) {
	h := newManagerHarness(t)
	t.Setenv("COMPOZY_TEST_DISABLED_WEBHOOK_SECRET", "disabled-secret")
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Triggers: []compozyconfig.AutomationTrigger{
			func() compozyconfig.AutomationTrigger {
				trigger := managerConfigTrigger(
					AutomationScopeWorkspace,
					"disabled-webhook",
					h.workspaceRoot,
					"webhook",
				)
				trigger.EndpointSlug = "disabled-delivery"
				trigger.WebhookSecretRef = "env:COMPOZY_TEST_DISABLED_WEBHOOK_SECRET"
				trigger.Enabled = false
				return trigger
			}(),
		},
	}

	manager := h.newManager(t, cfg)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	trigger, err := manager.resolveConfigTrigger(h.ctx, cfg.Triggers[0])
	if err != nil {
		t.Fatalf("resolveConfigTrigger() error = %v", err)
	}
	endpoint, err := FormatWebhookEndpoint(trigger.EndpointSlug, trigger.WebhookID)
	if err != nil {
		t.Fatalf("FormatWebhookEndpoint() error = %v", err)
	}

	payload := []byte(`{"payload":"deploy"}`)
	timestamp := time.Now().UTC()
	_, err = manager.HandleWebhook(h.ctx, WebhookRequest{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Endpoint:    endpoint,
		DeliveryID:  "delivery-disabled-unsigned",
		Timestamp:   timestamp,
		Signature:   "sha256=" + strings.Repeat("0", 64),
		Payload:     payload,
	})
	if !errors.Is(err, ErrWebhookSignatureInvalid) {
		t.Fatalf("HandleWebhook(disabled invalid signature) error = %v, want ErrWebhookSignatureInvalid", err)
	}
	signature, err := SignWebhookPayload("disabled-secret", timestamp, payload)
	if err != nil {
		t.Fatalf("SignWebhookPayload() error = %v", err)
	}
	_, err = manager.HandleWebhook(h.ctx, WebhookRequest{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Endpoint:    endpoint,
		DeliveryID:  "delivery-disabled-1",
		Timestamp:   timestamp,
		Signature:   signature,
		Payload:     payload,
	})
	if !errors.Is(err, ErrWebhookTriggerDisabled) {
		t.Fatalf("HandleWebhook(disabled) error = %v, want ErrWebhookTriggerDisabled", err)
	}
	if got := h.sessions.promptCount(); got != 0 {
		t.Fatalf("Prompt() call count = %d, want 0", got)
	}
}

func TestManagerHandleWebhookWithConfigSecretEnv(t *testing.T) {
	h := newManagerHarness(t)
	t.Setenv("COMPOZY_TEST_CONFIG_WEBHOOK_SECRET", "config-super-secret")
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Triggers: []compozyconfig.AutomationTrigger{
			func() compozyconfig.AutomationTrigger {
				trigger := managerConfigTrigger(
					AutomationScopeWorkspace,
					"config-webhook-trigger",
					h.workspaceRoot,
					"webhook",
				)
				trigger.EndpointSlug = "config-deploy-review"
				trigger.WebhookSecretRef = "env:COMPOZY_TEST_CONFIG_WEBHOOK_SECRET"
				trigger.Filter = map[string]string{"data.payload": "deploy"}
				return trigger
			}(),
		},
	}

	manager := h.newManager(t, cfg)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	trigger, err := manager.resolveConfigTrigger(h.ctx, cfg.Triggers[0])
	if err != nil {
		t.Fatalf("resolveConfigTrigger() error = %v", err)
	}
	endpoint, err := FormatWebhookEndpoint(trigger.EndpointSlug, trigger.WebhookID)
	if err != nil {
		t.Fatalf("FormatWebhookEndpoint() error = %v", err)
	}

	payload := []byte(`{"payload":"deploy"}`)
	timestamp := time.Now().UTC()
	signature, err := SignWebhookPayload("config-super-secret", timestamp, payload)
	if err != nil {
		t.Fatalf("SignWebhookPayload() error = %v", err)
	}

	result, err := manager.HandleWebhook(h.ctx, WebhookRequest{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Endpoint:    endpoint,
		DeliveryID:  "delivery-config-1",
		Timestamp:   timestamp,
		Signature:   signature,
		Payload:     payload,
		Data: map[string]any{
			"payload": "deploy",
		},
	})
	if err != nil {
		t.Fatalf("HandleWebhook() error = %v", err)
	}
	if got, want := result.Matched, 1; got != want {
		t.Fatalf("result.Matched = %d, want %d", got, want)
	}
	joinOwnedRuns(t, manager)
	if got, want := h.sessions.promptCount(), 1; got != want {
		t.Fatalf("Prompt() call count = %d, want %d", got, want)
	}
}

func TestManagerSetEnabledForDynamicDefinitionsUpdatesStoredStateAndRuntime(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	dynamicJob, err := h.db.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "dynamic-runtime-job", h.workspace.ID))
	if err != nil {
		t.Fatalf("CreateJob(dynamic) error = %v", err)
	}
	dynamicTrigger, err := h.db.CreateTrigger(h.ctx, Trigger{
		ID:          "trigger-dynamic-runtime",
		ProfileID:   store.DefaultProfileID,
		Scope:       AutomationScopeWorkspace,
		Name:        "dynamic-runtime-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review session {{ index .Data "session_id" }}`,
		Event:       "session.stopped",
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
		Source:      JobSourceDynamic,
	})
	if err != nil {
		t.Fatalf("CreateTrigger(dynamic) error = %v", err)
	}

	jobDisabled, err := manager.SetJobEnabled(h.ctx, dynamicJob.ID, false)
	if err != nil {
		t.Fatalf("SetJobEnabled(false) error = %v", err)
	}
	if jobDisabled.Enabled {
		t.Fatalf("SetJobEnabled(false) returned enabled=%v, want false", jobDisabled.Enabled)
	}
	jobEnabled, err := manager.SetJobEnabled(h.ctx, dynamicJob.ID, true)
	if err != nil {
		t.Fatalf("SetJobEnabled(true) error = %v", err)
	}
	if !jobEnabled.Enabled {
		t.Fatalf("SetJobEnabled(true) returned enabled=%v, want true", jobEnabled.Enabled)
	}

	triggerDisabled, err := manager.SetTriggerEnabled(h.ctx, dynamicTrigger.ID, false)
	if err != nil {
		t.Fatalf("SetTriggerEnabled(false) error = %v", err)
	}
	if triggerDisabled.Enabled {
		t.Fatalf("SetTriggerEnabled(false) returned enabled=%v, want false", triggerDisabled.Enabled)
	}
	triggerEnabled, err := manager.SetTriggerEnabled(h.ctx, dynamicTrigger.ID, true)
	if err != nil {
		t.Fatalf("SetTriggerEnabled(true) error = %v", err)
	}
	if !triggerEnabled.Enabled {
		t.Fatalf("SetTriggerEnabled(true) returned enabled=%v, want true", triggerEnabled.Enabled)
	}

	status, err := manager.Status(h.ctx)
	if err != nil {
		t.Fatalf("manager.Status() error = %v", err)
	}
	if got, want := status.Jobs.Enabled, 1; got != want {
		t.Fatalf("status.Jobs.Enabled = %d, want %d", got, want)
	}
	if got, want := status.Triggers.Enabled, 1; got != want {
		t.Fatalf("status.Triggers.Enabled = %d, want %d", got, want)
	}
	if got, want := len(status.ScheduledJobs), 1; got != want {
		t.Fatalf("len(status.ScheduledJobs) = %d, want %d", got, want)
	}
}

func TestManagerDynamicJobCRUDAndRunHistory(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	job := testJob(AutomationScopeWorkspace, "crud-job", h.workspace.ID)
	job.ProfileID = "  "
	created, err := manager.CreateJob(h.ctx, job)
	if err != nil {
		t.Fatalf("manager.CreateJob() error = %v", err)
	}
	if created.ID == "" {
		t.Fatal("manager.CreateJob() id = empty, want non-empty")
	}
	if created.ProfileID != store.DefaultProfileID {
		t.Fatalf("manager.CreateJob() profile_id = %q, want %q", created.ProfileID, store.DefaultProfileID)
	}
	if got, want := created.Scope, job.Scope; got != want {
		t.Fatalf("created job scope = %q, want %q", got, want)
	}
	if got, want := created.WorkspaceID, h.workspace.ID; got != want {
		t.Fatalf("created job workspace_id = %q, want %q", got, want)
	}
	if got, want := created.Source, JobSourceDynamic; got != want {
		t.Fatalf("created job source = %q, want %q", got, want)
	}
	if got, want := created.AgentName, job.AgentName; got != want {
		t.Fatalf("created job agent_name = %q, want %q", got, want)
	}

	gotJob, err := manager.GetJob(h.ctx, created.ID)
	if err != nil {
		t.Fatalf("manager.GetJob() error = %v", err)
	}
	if gotJob.Name != created.Name {
		t.Fatalf("manager.GetJob() name = %q, want %q", gotJob.Name, created.Name)
	}

	jobs, err := manager.ListJobs(h.ctx, JobListQuery{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		ReadScope:   store.ReadScope{AllProfiles: true},
	})
	if err != nil {
		t.Fatalf("manager.ListJobs() error = %v", err)
	}
	if got, want := len(jobs.Jobs), 1; got != want {
		t.Fatalf("len(manager.ListJobs()) = %d, want %d", got, want)
	}

	updatedInput := created
	updatedInput.Name = "crud-job-updated"
	updatedInput.Prompt = "Summarize the updated state."
	updatedInput.Schedule = &ScheduleSpec{
		Mode:     ScheduleModeEvery,
		Interval: "45m",
	}
	updated, err := manager.UpdateJob(h.ctx, updatedInput)
	if err != nil {
		t.Fatalf("manager.UpdateJob() error = %v", err)
	}
	if got, want := updated.Name, "crud-job-updated"; got != want {
		t.Fatalf("updated job name = %q, want %q", got, want)
	}
	if updated.Schedule == nil || updated.Schedule.Interval != "45m" {
		t.Fatalf("updated job schedule = %#v, want interval 45m", updated.Schedule)
	}

	run, err := manager.TriggerJob(h.ctx, updated.ID)
	if err != nil {
		t.Fatalf("manager.TriggerJob() error = %v", err)
	}
	if got, want := run.JobID, updated.ID; got != want {
		t.Fatalf("run.JobID = %q, want %q", got, want)
	}
	if got, want := h.sessions.promptCount(), 1; got != want {
		t.Fatalf("Prompt() call count = %d, want %d", got, want)
	}

	gotRun, err := manager.GetRun(h.ctx, run.ID)
	if err != nil {
		t.Fatalf("manager.GetRun() error = %v", err)
	}
	if got, want := gotRun.ID, run.ID; got != want {
		t.Fatalf("manager.GetRun() id = %q, want %q", got, want)
	}

	runs, err := manager.ListRuns(h.ctx, RunQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, JobID: updated.ID,
	})
	if err != nil {
		t.Fatalf("manager.ListRuns() error = %v", err)
	}
	if got, want := len(runs), 1; got != want {
		t.Fatalf("len(manager.ListRuns()) = %d, want %d", got, want)
	}

	if err := manager.DeleteJob(h.ctx, updated.ID); err != nil {
		t.Fatalf("manager.DeleteJob() error = %v", err)
	}
	if _, err := manager.GetJob(h.ctx, updated.ID); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("manager.GetJob(deleted) error = %v, want ErrJobNotFound", err)
	}
}

func TestManagerCreateJobRejectsDaemonLifecycleCommands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		prompt          string
		taskDescription string
		wantClass       DaemonLifecycleCommandClass
	}{
		{
			name:      "Should reject the Compozy daemon restart command",
			prompt:    "Run `compozy daemon restart` now.",
			wantClass: DaemonLifecycleCommandClassCompozyDaemon,
		},
		{
			name:      "Should reject the Compozy daemon stop command after persistent flags",
			prompt:    "Run `compozy --output json daemon stop` now.",
			wantClass: DaemonLifecycleCommandClassCompozyDaemon,
		},
		{
			name:      "Should reject a process kill targeting Compozy",
			prompt:    "Execute `pkill -f compozy` if the daemon is unresponsive.",
			wantClass: DaemonLifecycleCommandClassProcessSignal,
		},
		{
			name:      "Should reject a systemd restart targeting Compozy",
			prompt:    "Execute `systemctl restart compozy` after the report.",
			wantClass: DaemonLifecycleCommandClassServiceManager,
		},
		{
			name:      "Should reject a launchd restart targeting Compozy",
			prompt:    "Execute `launchctl kickstart -k gui/$UID/com.compozy.compozy` after the report.",
			wantClass: DaemonLifecycleCommandClassServiceManager,
		},
		{
			name:            "Should reject a direct task description that restarts Compozy",
			prompt:          "",
			taskDescription: "Run `service compozy restart` to recover the daemon.",
			wantClass:       DaemonLifecycleCommandClassServiceManager,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newManagerHarness(t)
			manager := h.newManager(t, compozyconfig.AutomationConfig{
				Enabled:           true,
				Timezone:          DefaultTimezone,
				MaxConcurrentJobs: DefaultMaxConcurrentJobs,
				DefaultFireLimit:  DefaultFireLimitConfig(),
			})
			if err := manager.Start(h.ctx); err != nil {
				t.Fatalf("manager.Start() error = %v", err)
			}
			t.Cleanup(func() {
				if err := manager.Shutdown(testutil.Context(t)); err != nil {
					t.Errorf("manager.Shutdown() error = %v", err)
				}
			})

			job := testJob(AutomationScopeWorkspace, "blocked-lifecycle", h.workspace.ID)
			job.Prompt = tt.prompt
			if tt.taskDescription != "" {
				job.Task = &JobTaskConfig{Description: tt.taskDescription}
			}
			_, err := manager.CreateJob(h.ctx, job)
			if err == nil {
				t.Fatal("manager.CreateJob() error = nil, want lifecycle command rejection")
			}
			if !errors.Is(err, ErrDaemonLifecycleCommandBlocked) {
				t.Fatalf("manager.CreateJob() error = %v, want ErrDaemonLifecycleCommandBlocked", err)
			}

			blockedErr, blockedErrMatched := errors.AsType[*DaemonLifecycleCommandError](err)
			if !blockedErrMatched {
				t.Fatalf("manager.CreateJob() error = %T, want *DaemonLifecycleCommandError", err)
			}
			if blockedErr.Class != tt.wantClass {
				t.Fatalf("manager.CreateJob() blocked class = %q, want %q", blockedErr.Class, tt.wantClass)
			}

			page, err := manager.ListJobs(h.ctx, JobListQuery{
				Scope:       AutomationScopeWorkspace,
				WorkspaceID: h.workspace.ID,
				ReadScope:   store.ReadScope{AllProfiles: true},
			})
			if err != nil {
				t.Fatalf("manager.ListJobs() error = %v", err)
			}
			if len(page.Jobs) != 0 {
				t.Fatalf("manager.ListJobs() jobs = %#v, want no persisted job", page.Jobs)
			}
		})
	}

	t.Run("Should accept lifecycle prose in non-command fields", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		manager := h.newManager(t, compozyconfig.AutomationConfig{
			Enabled:           true,
			Timezone:          DefaultTimezone,
			MaxConcurrentJobs: DefaultMaxConcurrentJobs,
			DefaultFireLimit:  DefaultFireLimitConfig(),
		})
		if err := manager.Start(h.ctx); err != nil {
			t.Fatalf("manager.Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("manager.Shutdown() error = %v", err)
			}
		})

		job := testJob(AutomationScopeWorkspace, "Review compozy daemon restart behavior", h.workspace.ID)
		job.Prompt = "Summarize the supervisor lifecycle design."
		if _, err := manager.CreateJob(h.ctx, job); err != nil {
			t.Fatalf("manager.CreateJob(prose) error = %v", err)
		}
	})
}

func TestManagerUpdateJobRejectsDaemonLifecycleCommands(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	created, err := manager.CreateJob(
		h.ctx,
		testJob(AutomationScopeWorkspace, "safe-before-blocked-update", h.workspace.ID),
	)
	if err != nil {
		t.Fatalf("manager.CreateJob() error = %v", err)
	}

	blocked := created
	blocked.Prompt = "Run `compozy daemon stop` now."
	if _, err := manager.UpdateJob(h.ctx, blocked); !errors.Is(err, ErrDaemonLifecycleCommandBlocked) {
		t.Fatalf("manager.UpdateJob() error = %v, want ErrDaemonLifecycleCommandBlocked", err)
	}

	stored, err := manager.GetJob(h.ctx, created.ID)
	if err != nil {
		t.Fatalf("manager.GetJob() error = %v", err)
	}
	if stored.Prompt != created.Prompt {
		t.Fatalf("stored job prompt = %q, want unchanged %q", stored.Prompt, created.Prompt)
	}
}

func TestManagerOneTimeScheduleInThePast(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	current := time.Date(2026, 4, 12, 11, 0, 0, 0, time.UTC)
	manager := h.newManager(t, compozyconfig.AutomationConfig{}, WithManagerNow(func() time.Time { return current }))
	past := current.Add(-time.Minute).Format(time.RFC3339)
	oneTimeJob := func(at string) Job {
		job := testJob(AutomationScopeWorkspace, "one-time", h.workspace.ID)
		job.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: at}
		return job
	}

	if _, err := manager.CreateJob(h.ctx, oneTimeJob(past)); !errors.Is(err, ErrInvalidScheduleTime) {
		t.Fatalf("CreateJob(past time) error = %v, want ErrInvalidScheduleTime", err)
	}
	created, err := manager.CreateJob(h.ctx, oneTimeJob(current.Add(time.Hour).Format(time.RFC3339)))
	if err != nil {
		t.Fatalf("CreateJob(future time) error = %v", err)
	}
	changed := created
	changed.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: past}
	if _, err := manager.UpdateJob(h.ctx, changed); !errors.Is(err, ErrInvalidScheduleTime) {
		t.Fatalf("UpdateJob(past time) error = %v, want ErrInvalidScheduleTime", err)
	}

	// A job that already ran keeps its time and stays editable.
	current = current.Add(2 * time.Hour)
	renamed := created
	renamed.Name = "one-time-renamed"
	if updated, err := manager.UpdateJob(h.ctx, renamed); err != nil || updated.Name != renamed.Name {
		t.Fatalf("UpdateJob(saved time) = %#v, %v, want the new name", updated, err)
	}
}

// Invariant: failed scheduled runs in sequence pause a job at its limit. The run that reached the limit holds
// the count that the operator sees.
func TestManagerFailureLimit(t *testing.T) {
	t.Parallel()

	failed := sessionAttemptPlan{createErr: errors.New("provider is down")}
	type fixture struct {
		*managerResourceHarness
		manager *Manager
		clock   *clockwork.FakeClock
		job     Job
	}
	newFixture := func(t *testing.T, limit int, plans ...sessionAttemptPlan) fixture {
		t.Helper()
		h := newManagerResourceHarness(t)
		h.sessions = newManagerSessionStub(plans...)
		clock := clockwork.NewFakeClockAt(time.Date(2026, 7, 20, 8, 0, 0, 0, time.UTC))
		manager := h.startFakeClockManager(t, clock)
		job := testJob(AutomationScopeWorkspace, "failing", h.workspace.ID)
		job.Schedule.Interval = "1h"
		job.FailureLimit = limit
		created, err := manager.CreateJob(h.ctx, job)
		if err != nil {
			t.Fatalf("manager.CreateJob() error = %v", err)
		}
		return fixture{managerResourceHarness: h, manager: manager, clock: clock, job: created}
	}
	fire := func(t *testing.T, f fixture) {
		t.Helper()
		waitForTimers(t, f.clock, 1)
		f.clock.Advance(time.Hour)
	}
	assertEnabled := func(t *testing.T, f fixture, want bool) {
		t.Helper()
		job, err := f.manager.GetJob(f.ctx, f.job.ID)
		if err != nil || job.Enabled != want {
			t.Fatalf("GetJob() = enabled %t, %v, want enabled %t", job.Enabled, err, want)
		}
	}

	t.Run("Should pause a job at its limit and count again when it is on", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 2, failed, failed, failed)
		fire(t, f)
		fire(t, f)
		joinScheduledJobs(t, f.manager)
		assertEnabled(t, f, false)
		runs := listManagerRuns(t, f.managerHarness, f.manager)
		if len(runs) != 2 || runs[0].Metadata[RunFailureStreakMetadataKey] != float64(2) ||
			runs[0].Metadata[RunPausedJobMetadataKey] != true || len(runs[1].Metadata) != 0 {
			t.Fatalf("runs = %#v, want the count and the pause on the second run only", runs)
		}

		if _, err := f.manager.SetJobEnabled(f.ctx, f.job.ID, true); err != nil {
			t.Fatalf("SetJobEnabled(true) error = %v", err)
		}
		fire(t, f)
		waitForTimers(t, f.clock, 1)
		assertEnabled(t, f, true)
	})

	t.Run("Should keep a job without a limit on and mark one run of its series", func(t *testing.T) {
		t.Parallel()

		// The marked run leaves the page of runs that the limit reads.
		count := failureStreakRunLimit + DefaultFailureLimit() + 2
		f := newFixture(t, 0, slices.Repeat([]sessionAttemptPlan{failed}, count)...)
		for range count {
			fire(t, f)
		}
		waitForTimers(t, f.clock, 1)
		assertEnabled(t, f, true)
		runs := listManagerRuns(t, f.managerHarness, f.manager)
		marked := slices.DeleteFunc(slices.Clone(runs), func(run Run) bool { return len(run.Metadata) == 0 })
		if len(runs) != count || len(marked) != 1 ||
			marked[0].Metadata[RunFailureStreakMetadataKey] != float64(DefaultFailureLimit()) ||
			marked[0].Metadata[RunPausedJobMetadataKey] != nil {
			t.Fatalf("marked runs = %#v of %d runs, want one run with the default count", marked, len(runs))
		}
	})

	t.Run("Should count only scheduled failures since the last success", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 3, failed, sessionAttemptPlan{}, failed, failed, failed, failed)
		for range 3 {
			fire(t, f)
		}
		waitForTimers(t, f.clock, 1)
		if _, err := f.manager.TriggerJob(f.ctx, f.job.ID); err == nil {
			t.Fatal("TriggerJob() error = nil, want the provider error")
		}
		fire(t, f)
		waitForTimers(t, f.clock, 1)
		assertEnabled(t, f, true)
		fire(t, f)
		joinScheduledJobs(t, f.manager)
		assertEnabled(t, f, false)
	})

	t.Run("Should not count a run that a daemon restart interrupted", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 2, failed, failed)
		fire(t, f)
		waitForTimers(t, f.clock, 1)
		interrupted := listManagerRuns(t, f.managerHarness, f.manager)[0]
		interrupted.Error = runOrphanedAfterRestart
		if _, err := f.db.UpdateRun(f.ctx, interrupted); err != nil {
			t.Fatalf("UpdateRun() error = %v", err)
		}
		fire(t, f)
		waitForTimers(t, f.clock, 1)
		assertEnabled(t, f, true)
	})
}

func TestManagerDynamicLoopTargetCRUDValidatesLoopStarter(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	starter := &recordingLoopStarter{}
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	}, WithLoopStarter(starter))

	job := testJob(AutomationScopeWorkspace, "crud-loop-job", h.workspace.ID)
	job.AgentName = ""
	job.Prompt = ""
	job.TargetKind = TargetKindLoop
	job.LoopTarget = &LoopTarget{
		WorkspaceID: h.workspace.ID,
		LoopName:    "triage",
		Inputs: map[string]any{
			"tasks": "task-ref",
		},
	}
	createdJob, err := manager.CreateJob(h.ctx, job)
	if err != nil {
		t.Fatalf("manager.CreateJob(loop target) error = %v", err)
	}

	updatedJob := createdJob
	updatedJob.LoopTarget = &LoopTarget{
		WorkspaceID: h.workspace.ID,
		LoopName:    "triage",
		Inputs: map[string]any{
			"tasks": "updated-task-ref",
		},
	}
	if _, err := manager.UpdateJob(h.ctx, updatedJob); err != nil {
		t.Fatalf("manager.UpdateJob(loop target) error = %v", err)
	}
	changedJobTarget := updatedJob
	changedJobTarget.LoopTarget = cloneLoopTarget(updatedJob.LoopTarget)
	changedJobTarget.LoopTarget.LoopName = "triage-v2"
	if _, err := manager.UpdateJob(h.ctx, changedJobTarget); !errors.Is(err, ErrTargetIdentityImmutable) {
		t.Fatalf("manager.UpdateJob(changed target) error = %v, want ErrTargetIdentityImmutable", err)
	}

	trigger := testTrigger(AutomationScopeWorkspace, "crud-loop-trigger", h.workspace.ID)
	trigger.AgentName = ""
	trigger.Prompt = ""
	trigger.WebhookSecretRef = ""
	trigger.TargetKind = TargetKindLoop
	trigger.LoopTarget = &LoopTarget{
		WorkspaceID: h.workspace.ID,
		LoopName:    "deploy",
		InputMapping: map[string]string{
			"title": "{{ .trigger.payload.title }}",
		},
	}
	createdTrigger, err := manager.CreateTrigger(h.ctx, trigger, webhookSecretWrite("secret-v1"))
	if err != nil {
		t.Fatalf("manager.CreateTrigger(loop target) error = %v", err)
	}
	changedTriggerTarget := createdTrigger
	changedTriggerTarget.LoopTarget = cloneLoopTarget(createdTrigger.LoopTarget)
	changedTriggerTarget.LoopTarget.WorkspaceID = "ws-other"
	if _, err := manager.UpdateTrigger(h.ctx, changedTriggerTarget, nil); !errors.Is(err, ErrTargetIdentityImmutable) {
		t.Fatalf("manager.UpdateTrigger(changed target) error = %v, want ErrTargetIdentityImmutable", err)
	}

	validateCalls := starter.validateCallSnapshot()
	if got, want := len(validateCalls), 3; got != want {
		t.Fatalf("len(ValidateLoopTarget calls) = %d, want %d", got, want)
	}
	if got, want := validateCalls[0].Kind, LoopStartKindSchedule; got != want {
		t.Fatalf("ValidateLoopTarget(job create).Kind = %q, want %q", got, want)
	}
	if got, want := validateCalls[1].LoopName, "triage"; got != want {
		t.Fatalf("ValidateLoopTarget(job update).LoopName = %q, want %q", got, want)
	}
	if got, want := validateCalls[2].Kind, LoopStartKindWebhook; got != want {
		t.Fatalf("ValidateLoopTarget(trigger create).Kind = %q, want %q", got, want)
	}
	if got, want := validateCalls[2].InputMapping["title"], "{{ .trigger.payload.title }}"; got != want {
		t.Fatalf("ValidateLoopTarget(trigger create).InputMapping[title] = %q, want %q", got, want)
	}

	// A job whose Loop is gone fails on each fire, so it must accept only the off state.
	starter.validateErr = ErrLoopTargetNotFound
	stopped := updatedJob
	stopped.Enabled = false
	if _, err := manager.UpdateJob(h.ctx, stopped); err != nil {
		t.Fatalf("manager.UpdateJob(off, missing Loop) error = %v", err)
	}
	if _, err := manager.UpdateJob(h.ctx, updatedJob); !errors.Is(err, ErrLoopTargetNotFound) {
		t.Fatalf("manager.UpdateJob(on, missing Loop) error = %v, want ErrLoopTargetNotFound", err)
	}

	starter.validateErr = errors.New("start_kind_not_allowed: schedule not declared")
	rejectedJob := testJob(AutomationScopeWorkspace, "crud-loop-rejected", h.workspace.ID)
	rejectedJob.AgentName = ""
	rejectedJob.Prompt = ""
	rejectedJob.TargetKind = TargetKindLoop
	rejectedJob.LoopTarget = &LoopTarget{
		WorkspaceID: h.workspace.ID,
		LoopName:    "ops",
	}
	if _, err := manager.CreateJob(h.ctx, rejectedJob); err == nil {
		t.Fatal("manager.CreateJob(rejected loop target) error = nil, want validation error")
	} else if !strings.Contains(err.Error(), "start_kind_not_allowed") {
		t.Fatalf("manager.CreateJob(rejected loop target) error = %v, want start_kind_not_allowed", err)
	}
}

func TestManagerDynamicTriggerCRUDWebhookAndExtensionFire(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})
	t.Run("Should reject a padded event on trigger creation", func(t *testing.T) {
		invalidTrigger := Trigger{
			Scope:       AutomationScopeWorkspace,
			Name:        "padded-event",
			AgentName:   "reviewer",
			WorkspaceID: h.workspace.ID,
			Prompt:      "Review the event.",
			Event:       " session.stopped",
			Enabled:     true,
			Retry:       DefaultRetryConfig(),
			FireLimit:   DefaultFireLimitConfig(),
		}
		if _, err := manager.CreateTrigger(h.ctx, invalidTrigger, WebhookSecretWrite{}); err == nil {
			t.Fatal("manager.CreateTrigger(padded event) error = nil, want non-nil")
		} else if !strings.Contains(err.Error(), "surrounding whitespace") {
			t.Fatalf("manager.CreateTrigger(padded event) error = %v, want surrounding whitespace", err)
		}
	})

	webhookTrigger := Trigger{
		ID:           "trigger-webhook-crud",
		Scope:        AutomationScopeWorkspace,
		Name:         "webhook-crud",
		AgentName:    "reviewer",
		WorkspaceID:  h.workspace.ID,
		Prompt:       `Review payload {{ index .Data "payload" }}`,
		Event:        "webhook",
		Filter:       map[string]string{"data.payload": "deploy"},
		Enabled:      true,
		Retry:        DefaultRetryConfig(),
		FireLimit:    DefaultFireLimitConfig(),
		Source:       JobSourceDynamic,
		EndpointSlug: "deploy-review",
	}
	createdWebhook, err := manager.CreateTrigger(h.ctx, webhookTrigger, webhookSecretWrite("secret-v1"))
	if err != nil {
		t.Fatalf("manager.CreateTrigger(webhook) error = %v", err)
	}
	if createdWebhook.WebhookID == "" {
		t.Fatal("manager.CreateTrigger(webhook) webhook_id = empty, want non-empty")
	}

	gotWebhook, err := manager.GetTrigger(h.ctx, createdWebhook.ID)
	if err != nil {
		t.Fatalf("manager.GetTrigger(webhook) error = %v", err)
	}
	if gotWebhook.EndpointSlug != "deploy-review" {
		t.Fatalf("manager.GetTrigger(webhook) endpoint_slug = %q, want deploy-review", gotWebhook.EndpointSlug)
	}

	listedTriggers, err := manager.ListTriggers(h.ctx, TriggerListQuery{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Event:       "webhook",
		ReadScope:   store.ReadScope{AllProfiles: true},
	})
	if err != nil {
		t.Fatalf("manager.ListTriggers(webhook) error = %v", err)
	}
	if got, want := len(listedTriggers.Triggers), 1; got != want {
		t.Fatalf("len(manager.ListTriggers(webhook)) = %d, want %d", got, want)
	}

	storedSecret := h.resolveWebhookSecret(t, createdWebhook.WebhookSecretRef)
	if got, want := storedSecret, "secret-v1"; got != want {
		t.Fatalf("stored webhook secret = %q, want %q", got, want)
	}

	webhookUpdate := createdWebhook
	webhookUpdate.Prompt = `Updated payload {{ index .Data "payload" }}`
	webhookUpdate.EndpointSlug = "deploy-review-updated"
	updatedWebhook, err := manager.UpdateTrigger(h.ctx, webhookUpdate, new(webhookSecretWrite("secret-v2")))
	if err != nil {
		t.Fatalf("manager.UpdateTrigger(webhook) error = %v", err)
	}
	if got, want := updatedWebhook.EndpointSlug, "deploy-review-updated"; got != want {
		t.Fatalf("updated webhook endpoint_slug = %q, want %q", got, want)
	}
	storedSecret = h.resolveWebhookSecret(t, updatedWebhook.WebhookSecretRef)
	if got, want := storedSecret, "secret-v2"; got != want {
		t.Fatalf("updated webhook secret = %q, want %q", got, want)
	}

	endpoint, err := FormatWebhookEndpoint(updatedWebhook.EndpointSlug, updatedWebhook.WebhookID)
	if err != nil {
		t.Fatalf("FormatWebhookEndpoint() error = %v", err)
	}
	timestamp := time.Now().UTC()
	payload := []byte(`{"payload":"deploy"}`)
	signature, err := SignWebhookPayload("secret-v2", timestamp, payload)
	if err != nil {
		t.Fatalf("SignWebhookPayload() error = %v", err)
	}
	webhookResult, err := manager.HandleWebhook(h.ctx, WebhookRequest{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Endpoint:    endpoint,
		DeliveryID:  "delivery-updated",
		Timestamp:   timestamp,
		Signature:   signature,
		Payload:     payload,
		Data: map[string]any{
			"payload": "deploy",
		},
	})
	if err != nil {
		t.Fatalf("manager.HandleWebhook() error = %v", err)
	}
	if got, want := webhookResult.Matched, 1; got != want {
		t.Fatalf("webhook result.Matched = %d, want %d", got, want)
	}
	joinOwnedRuns(t, manager)

	if err := manager.DeleteTrigger(h.ctx, updatedWebhook.ID); err != nil {
		t.Fatalf("manager.DeleteTrigger(webhook) error = %v", err)
	}
	h.assertWebhookSecretMissing(t, updatedWebhook.WebhookSecretRef)

	extensionTrigger := Trigger{
		ID:          "trigger-extension-crud",
		Scope:       AutomationScopeWorkspace,
		Name:        "extension-crud",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review repo {{ index .Data "repo" }}`,
		Event:       "ext.github.push",
		Filter:      map[string]string{"data.repo": "acme/api"},
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
		Source:      JobSourceDynamic,
	}
	createdExtension, err := manager.CreateTrigger(h.ctx, extensionTrigger, WebhookSecretWrite{})
	if err != nil {
		t.Fatalf("manager.CreateTrigger(extension) error = %v", err)
	}
	t.Run("Should reject a padded event on trigger update", func(t *testing.T) {
		paddedUpdate := createdExtension
		paddedUpdate.Event = "ext.github.push "
		if _, err := manager.UpdateTrigger(h.ctx, paddedUpdate, nil); err == nil {
			t.Fatal("manager.UpdateTrigger(padded event) error = nil, want non-nil")
		} else if !strings.Contains(err.Error(), "surrounding whitespace") {
			t.Fatalf("manager.UpdateTrigger(padded event) error = %v, want surrounding whitespace", err)
		}
	})

	fireResult, err := manager.FireExtensionTrigger(h.ctx, ExtensionTriggerRequest{
		Event:       "ext.github.push",
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Payload: map[string]any{
			"repo": "acme/api",
		},
	})
	if err != nil {
		t.Fatalf("manager.FireExtensionTrigger() error = %v", err)
	}
	if got, want := fireResult.Matched, 1; got != want {
		t.Fatalf("extension fire result.Matched = %d, want %d", got, want)
	}
	if got, want := len(fireResult.Runs), 1; got != want {
		t.Fatalf("len(extension fire result.Runs) = %d, want %d", got, want)
	}
	// Extension calls are synchronous: the answer holds the final status of the run.
	if got, want := fireResult.Runs[0].Status, RunCompleted; got != want {
		t.Fatalf("extension fire run.Status = %q, want %q", got, want)
	}

	extensionRuns, err := manager.ListRuns(h.ctx, RunQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, TriggerID: createdExtension.ID,
	})
	if err != nil {
		t.Fatalf("manager.ListRuns(extension) error = %v", err)
	}
	if got, want := len(extensionRuns), 1; got != want {
		t.Fatalf("len(manager.ListRuns(extension)) = %d, want %d", got, want)
	}
}

func TestManagerCRUDRejectsNilContextAndReadOnlyDefinitions(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	}, WithHooks(hookspkg.NewHooks()))
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	configJob := testJob(AutomationScopeWorkspace, "readonly-job", h.workspace.ID)
	configJob.Source = JobSourceConfig
	if _, err := h.db.CreateJob(h.ctx, configJob); err != nil {
		t.Fatalf("CreateJob(config) error = %v", err)
	}

	configTrigger := Trigger{
		ID:          "trigger-readonly",
		ProfileID:   store.DefaultProfileID,
		Scope:       AutomationScopeWorkspace,
		Name:        "readonly-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review {{ index .Data "payload" }}`,
		Event:       "ext.github.push",
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
		Source:      JobSourceConfig,
	}
	if _, err := h.db.CreateTrigger(h.ctx, configTrigger); err != nil {
		t.Fatalf("CreateTrigger(config) error = %v", err)
	}

	nilCtx := nilContextForTests()
	assertContextError := func(name string, err error, want string) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s error = nil, want %q", name, want)
		}
		if err.Error() != want {
			t.Fatalf("%s error = %q, want %q", name, err.Error(), want)
		}
	}

	_, err := manager.CreateJob(nilCtx, testJob(AutomationScopeWorkspace, "nil-job", h.workspace.ID))
	assertContextError("manager.CreateJob(nil)", err, "automation: create job context is required")
	_, err = manager.ListJobs(nilCtx, JobListQuery{})
	assertContextError("manager.ListJobs(nil)", err, "automation: list jobs context is required")
	_, err = manager.GetJob(nilCtx, configJob.ID)
	assertContextError("manager.GetJob(nil)", err, "automation: get job context is required")
	_, err = manager.UpdateJob(nilCtx, configJob)
	assertContextError("manager.UpdateJob(nil)", err, "automation: update job context is required")
	err = manager.DeleteJob(nilCtx, configJob.ID)
	assertContextError("manager.DeleteJob(nil)", err, "automation: delete job context is required")
	_, err = manager.TriggerJob(nilCtx, configJob.ID)
	assertContextError("manager.TriggerJob(nil)", err, "automation: trigger job context is required")
	_, err = manager.SetJobEnabled(nilCtx, configJob.ID, false)
	assertContextError("manager.SetJobEnabled(nil)", err, "automation: set job enabled context is required")

	_, err = manager.CreateTrigger(nilCtx, configTrigger, webhookSecretWrite("secret"))
	assertContextError("manager.CreateTrigger(nil)", err, "automation: create trigger context is required")
	_, err = manager.ListTriggers(nilCtx, TriggerListQuery{})
	assertContextError("manager.ListTriggers(nil)", err, "automation: list triggers context is required")
	_, err = manager.GetTrigger(nilCtx, configTrigger.ID)
	assertContextError("manager.GetTrigger(nil)", err, "automation: get trigger context is required")
	_, err = manager.UpdateTrigger(nilCtx, configTrigger, nil)
	assertContextError("manager.UpdateTrigger(nil)", err, "automation: update trigger context is required")
	err = manager.DeleteTrigger(nilCtx, configTrigger.ID)
	assertContextError("manager.DeleteTrigger(nil)", err, "automation: delete trigger context is required")
	_, err = manager.SetTriggerEnabled(nilCtx, configTrigger.ID, false)
	assertContextError("manager.SetTriggerEnabled(nil)", err, "automation: set trigger enabled context is required")

	_, err = manager.ListRuns(nilCtx, RunQuery{})
	assertContextError("manager.ListRuns(nil)", err, "automation: list runs context is required")
	_, err = manager.GetRun(nilCtx, "run-id")
	assertContextError("manager.GetRun(nil)", err, "automation: get run context is required")
	_, err = manager.Status(nilCtx)
	assertContextError("manager.Status(nil)", err, "automation: status context is required")

	if _, err := manager.CreateJob(h.ctx, configJob); !errors.Is(err, ErrDefinitionReadOnly) {
		t.Fatalf("manager.CreateJob(config) error = %v, want ErrDefinitionReadOnly", err)
	}
	if _, err := manager.UpdateJob(h.ctx, configJob); !errors.Is(err, ErrDefinitionReadOnly) {
		t.Fatalf("manager.UpdateJob(config) error = %v, want ErrDefinitionReadOnly", err)
	}
	if err := manager.DeleteJob(h.ctx, configJob.ID); !errors.Is(err, ErrDefinitionReadOnly) {
		t.Fatalf("manager.DeleteJob(config) error = %v, want ErrDefinitionReadOnly", err)
	}

	if _, err := manager.CreateTrigger(
		h.ctx,
		configTrigger,
		webhookSecretWrite("secret"),
	); !errors.Is(
		err,
		ErrDefinitionReadOnly,
	) {
		t.Fatalf("manager.CreateTrigger(config) error = %v, want ErrDefinitionReadOnly", err)
	}
	if _, err := manager.UpdateTrigger(h.ctx, configTrigger, nil); !errors.Is(err, ErrDefinitionReadOnly) {
		t.Fatalf("manager.UpdateTrigger(config) error = %v, want ErrDefinitionReadOnly", err)
	}
	if err := manager.DeleteTrigger(h.ctx, configTrigger.ID); !errors.Is(err, ErrDefinitionReadOnly) {
		t.Fatalf("manager.DeleteTrigger(config) error = %v, want ErrDefinitionReadOnly", err)
	}

	webhookTrigger := Trigger{
		ID:           "trigger-webhook-missing-secret",
		Scope:        AutomationScopeWorkspace,
		Name:         "missing-secret",
		AgentName:    "reviewer",
		WorkspaceID:  h.workspace.ID,
		Prompt:       `Review {{ index .Data "payload" }}`,
		Event:        "webhook",
		Enabled:      true,
		Retry:        DefaultRetryConfig(),
		FireLimit:    DefaultFireLimitConfig(),
		Source:       JobSourceDynamic,
		EndpointSlug: "missing-secret",
	}
	if _, err := manager.CreateTrigger(
		h.ctx,
		webhookTrigger,
		WebhookSecretWrite{},
	); !errors.Is(
		err,
		ErrWebhookSecretRequired,
	) {
		t.Fatalf("manager.CreateTrigger(webhook missing secret) error = %v, want ErrWebhookSecretRequired", err)
	}
}

func TestManagerWebhookSecretHelpers(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	webhookTrigger := Trigger{
		ID:               "trigger-secret-helpers",
		ProfileID:        store.DefaultProfileID,
		Scope:            AutomationScopeWorkspace,
		Name:             "secret-helpers",
		AgentName:        "reviewer",
		WorkspaceID:      h.workspace.ID,
		Prompt:           `Review {{ index .Data "payload" }}`,
		Event:            "webhook",
		Enabled:          true,
		Retry:            DefaultRetryConfig(),
		FireLimit:        DefaultFireLimitConfig(),
		Source:           JobSourceDynamic,
		EndpointSlug:     "secret-helpers",
		WebhookID:        "wbh_secret-helpers",
		WebhookSecretRef: defaultAutomationWebhookSecretRef("trigger-secret-helpers"),
	}
	if _, err := h.db.CreateTrigger(h.ctx, webhookTrigger); err != nil {
		t.Fatalf("CreateTrigger(webhook) error = %v", err)
	}
	h.putWebhookSecret(t, webhookTrigger.WebhookSecretRef, "stored-secret")

	currentSecret, err := manager.currentWebhookSecret(h.ctx, webhookTrigger)
	if err != nil {
		t.Fatalf("currentWebhookSecret() error = %v", err)
	}
	if got, want := currentSecret, "stored-secret"; got != want {
		t.Fatalf("currentWebhookSecret() = %q, want %q", got, want)
	}

	if err := manager.restoreWebhookSecret(h.ctx, webhookTrigger, "restored-secret"); err != nil {
		t.Fatalf("restoreWebhookSecret(set) error = %v", err)
	}
	restored := h.resolveWebhookSecret(t, webhookTrigger.WebhookSecretRef)
	if got, want := restored, "restored-secret"; got != want {
		t.Fatalf("restored webhook secret = %q, want %q", got, want)
	}

	if err := manager.restoreWebhookSecret(h.ctx, webhookTrigger, ""); err != nil {
		t.Fatalf("restoreWebhookSecret(delete) error = %v", err)
	}
	h.assertWebhookSecretMissing(t, webhookTrigger.WebhookSecretRef)

	(&triggerSessionObserver{}).OnAgentEvent(h.ctx, "sess-ignored", acp.AgentEvent{})
}

func TestManagerUpdateTriggerTransitionsWebhookSecretLifecycle(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	trigger := Trigger{
		ID:          "trigger-transition",
		Scope:       AutomationScopeWorkspace,
		Name:        "transition-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review {{ index .Data "repo" }}`,
		Event:       "ext.github.push",
		Filter:      map[string]string{"data.repo": "acme/api"},
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
		Source:      JobSourceDynamic,
	}
	created, err := manager.CreateTrigger(h.ctx, trigger, WebhookSecretWrite{})
	if err != nil {
		t.Fatalf("manager.CreateTrigger() error = %v", err)
	}

	missingSecretUpdate := created
	missingSecretUpdate.Event = "webhook"
	missingSecretUpdate.Filter = map[string]string{"data.payload": "deploy"}
	missingSecretUpdate.EndpointSlug = "transition-trigger"
	if _, err := manager.UpdateTrigger(h.ctx, missingSecretUpdate, nil); !errors.Is(err, ErrWebhookSecretRequired) {
		t.Fatalf("manager.UpdateTrigger(webhook without secret) error = %v, want ErrWebhookSecretRequired", err)
	}

	stillExtension, err := manager.GetTrigger(h.ctx, created.ID)
	if err != nil {
		t.Fatalf("manager.GetTrigger(after failed update) error = %v", err)
	}
	if got, want := stillExtension.Event, "ext.github.push"; got != want {
		t.Fatalf("trigger event after failed update = %q, want %q", got, want)
	}

	webhookUpdate := created
	webhookUpdate.Event = "webhook"
	webhookUpdate.Filter = map[string]string{"data.payload": "deploy"}
	webhookUpdate.EndpointSlug = "transition-trigger"
	webhookUpdate.Prompt = `Webhook {{ index .Data "payload" }}`
	updatedWebhook, err := manager.UpdateTrigger(h.ctx, webhookUpdate, new(webhookSecretWrite("transition-secret")))
	if err != nil {
		t.Fatalf("manager.UpdateTrigger(webhook) error = %v", err)
	}
	if updatedWebhook.WebhookID == "" {
		t.Fatal("updated webhook trigger webhook_id = empty, want non-empty")
	}

	secret := h.resolveWebhookSecret(t, updatedWebhook.WebhookSecretRef)
	if got, want := secret, "transition-secret"; got != want {
		t.Fatalf("stored webhook secret = %q, want %q", got, want)
	}

	backToExtension := updatedWebhook
	backToExtension.Event = "ext.github.release"
	backToExtension.Filter = map[string]string{"data.repo": "acme/api"}
	backToExtension.EndpointSlug = ""
	backToExtension.WebhookID = ""
	updatedExtension, err := manager.UpdateTrigger(h.ctx, backToExtension, nil)
	if err != nil {
		t.Fatalf("manager.UpdateTrigger(back to extension) error = %v", err)
	}
	if got, want := updatedExtension.Event, "ext.github.release"; got != want {
		t.Fatalf("updated extension trigger event = %q, want %q", got, want)
	}
	h.assertWebhookSecretMissing(t, updatedWebhook.WebhookSecretRef)
}

func TestResolveConfigDefinitionsWrapValidationErrors(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	invalidJob := compozyconfig.AutomationJob{
		Scope:   AutomationScopeGlobal,
		Name:    "invalid-job",
		Enabled: true,
		Schedule: ScheduleSpec{
			Mode: ScheduleModeEvery,
		},
	}
	if _, err := manager.resolveConfigJob(h.ctx, invalidJob); err == nil ||
		!strings.Contains(err.Error(), `automation: resolve config job "invalid-job":`) ||
		!strings.Contains(err.Error(), "job.agent_name is required") {
		t.Fatalf("resolveConfigJob(invalid) error = %v, want wrapped validation context", err)
	}

	invalidTrigger := compozyconfig.AutomationTrigger{
		Scope:   AutomationScopeGlobal,
		Name:    "invalid-trigger",
		Enabled: true,
	}
	if _, err := manager.resolveConfigTrigger(h.ctx, invalidTrigger); err == nil ||
		!strings.Contains(err.Error(), `automation: resolve config trigger "invalid-trigger":`) ||
		!strings.Contains(err.Error(), "trigger.agent_name is required") {
		t.Fatalf("resolveConfigTrigger(invalid) error = %v, want wrapped validation context", err)
	}
}

func TestManagerDynamicCRUDHandlesBlankSourcesAndDuplicateNames(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	jobA := testJob(AutomationScopeWorkspace, "duplicate-job-a", h.workspace.ID)
	jobA.Source = ""
	jobA.Name = "duplicate-job"
	createdJobA, err := manager.CreateJob(h.ctx, jobA)
	if err != nil {
		t.Fatalf("manager.CreateJob(jobA) error = %v", err)
	}
	if got, want := createdJobA.Source, JobSourceDynamic; got != want {
		t.Fatalf("created job source = %q, want %q", got, want)
	}

	jobB := testJob(AutomationScopeWorkspace, "duplicate-job-b", h.workspace.ID)
	jobB.Name = "duplicate-job"
	if _, err := manager.CreateJob(h.ctx, jobB); !errors.Is(err, ErrJobNameTaken) {
		t.Fatalf("manager.CreateJob(duplicate) error = %v, want ErrJobNameTaken", err)
	}

	jobC := testJob(AutomationScopeWorkspace, "duplicate-job-c", h.workspace.ID)
	createdJobC, err := manager.CreateJob(h.ctx, jobC)
	if err != nil {
		t.Fatalf("manager.CreateJob(jobC) error = %v", err)
	}
	jobCUpdate := createdJobC
	jobCUpdate.Name = "duplicate-job"
	if _, err := manager.UpdateJob(h.ctx, jobCUpdate); !errors.Is(err, ErrJobNameTaken) {
		t.Fatalf("manager.UpdateJob(duplicate) error = %v, want ErrJobNameTaken", err)
	}

	triggerA := Trigger{
		ID:          "trigger-duplicate-a",
		Scope:       AutomationScopeWorkspace,
		Name:        "duplicate-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review {{ index .Data "repo" }}`,
		Event:       "ext.github.push",
		Filter:      map[string]string{"data.repo": "acme/api"},
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
	}
	createdTriggerA, err := manager.CreateTrigger(h.ctx, triggerA, WebhookSecretWrite{})
	if err != nil {
		t.Fatalf("manager.CreateTrigger(triggerA) error = %v", err)
	}
	if got, want := createdTriggerA.Source, JobSourceDynamic; got != want {
		t.Fatalf("created trigger source = %q, want %q", got, want)
	}

	triggerB := createdTriggerA
	triggerB.ID = "trigger-duplicate-b"
	if _, err := manager.CreateTrigger(h.ctx, triggerB, WebhookSecretWrite{}); !errors.Is(err, ErrTriggerNameTaken) {
		t.Fatalf("manager.CreateTrigger(duplicate) error = %v, want ErrTriggerNameTaken", err)
	}

	triggerC := createdTriggerA
	triggerC.ID = "trigger-duplicate-c"
	triggerC.Name = "unique-trigger"
	triggerC.Filter = map[string]string{"data.repo": "acme/other"}
	createdTriggerC, err := manager.CreateTrigger(h.ctx, triggerC, WebhookSecretWrite{})
	if err != nil {
		t.Fatalf("manager.CreateTrigger(triggerC) error = %v", err)
	}
	triggerCUpdate := createdTriggerC
	triggerCUpdate.Name = "duplicate-trigger"
	if _, err := manager.UpdateTrigger(h.ctx, triggerCUpdate, nil); !errors.Is(err, ErrTriggerNameTaken) {
		t.Fatalf("manager.UpdateTrigger(duplicate) error = %v, want ErrTriggerNameTaken", err)
	}
}

func TestManagerCRUDBeforeStartUsesPersistenceWithoutRuntime(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	job := testJob(AutomationScopeWorkspace, "prestart-job", h.workspace.ID)
	job.Source = ""
	createdJob, err := manager.CreateJob(h.ctx, job)
	if err != nil {
		t.Fatalf("manager.CreateJob(pre-start) error = %v", err)
	}
	createdJob.Prompt = "Updated before start"
	updatedJob, err := manager.UpdateJob(h.ctx, createdJob)
	if err != nil {
		t.Fatalf("manager.UpdateJob(pre-start) error = %v", err)
	}
	if got, want := updatedJob.Prompt, "Updated before start"; got != want {
		t.Fatalf("updated pre-start job prompt = %q, want %q", got, want)
	}
	if err := manager.DeleteJob(h.ctx, updatedJob.ID); err != nil {
		t.Fatalf("manager.DeleteJob(pre-start) error = %v", err)
	}

	trigger := Trigger{
		ID:          "trigger-prestart",
		Scope:       AutomationScopeWorkspace,
		Name:        "prestart-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review {{ index .Data "repo" }}`,
		Event:       "ext.github.push",
		Filter:      map[string]string{"data.repo": "acme/api"},
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
	}
	createdTrigger, err := manager.CreateTrigger(h.ctx, trigger, WebhookSecretWrite{})
	if err != nil {
		t.Fatalf("manager.CreateTrigger(pre-start) error = %v", err)
	}
	createdTrigger.Prompt = `Updated {{ index .Data "repo" }}`
	updatedTrigger, err := manager.UpdateTrigger(h.ctx, createdTrigger, nil)
	if err != nil {
		t.Fatalf("manager.UpdateTrigger(pre-start) error = %v", err)
	}
	if got, want := updatedTrigger.Prompt, `Updated {{ index .Data "repo" }}`; got != want {
		t.Fatalf("updated pre-start trigger prompt = %q, want %q", got, want)
	}
	if err := manager.DeleteTrigger(h.ctx, updatedTrigger.ID); err != nil {
		t.Fatalf("manager.DeleteTrigger(pre-start) error = %v", err)
	}

	if _, err := manager.HandleWebhook(h.ctx, WebhookRequest{}); !errors.Is(err, ErrManagerNotRunning) {
		t.Fatalf("manager.HandleWebhook(pre-start) error = %v, want ErrManagerNotRunning", err)
	}
	if _, err := manager.FireExtensionTrigger(h.ctx, ExtensionTriggerRequest{
		Event:       "ext.github.push",
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
	}); !errors.Is(err, ErrManagerNotRunning) {
		t.Fatalf("manager.FireExtensionTrigger(pre-start) error = %v, want ErrManagerNotRunning", err)
	}
}

func TestManagerStartWrapsSyncConfigDefinitionFailure(t *testing.T) {
	t.Parallel()

	// Invariant: an unavailable registered project cannot abort healthy config synchronization.
	// Owner: automation manager; canonical config startup suite.
	for _, usePath := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should retain missing project definitions with path=%t and synchronize healthy jobs", usePath),
			func(t *testing.T) {
				t.Parallel()
				h := newManagerHarness(t)
				workspaceRef := h.workspace.ID
				if usePath {
					workspaceRef = h.workspaceRoot
				}
				manager := h.newManager(t, compozyconfig.AutomationConfig{
					Enabled: true, Timezone: DefaultTimezone, MaxConcurrentJobs: DefaultMaxConcurrentJobs,
					DefaultFireLimit: DefaultFireLimitConfig(),
					Jobs: []compozyconfig.AutomationJob{
						managerConfigJob(
							AutomationScopeWorkspace,
							"missing-root",
							workspaceRef,
							ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"},
						),
						managerConfigJob(
							AutomationScopeGlobal,
							"healthy-user",
							"",
							ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"},
						),
					},
				})
				if err := os.RemoveAll(h.workspaceRoot); err != nil {
					t.Fatal(err)
				}
				if err := manager.Start(h.ctx); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := manager.Shutdown(testutil.Context(t)); err != nil {
						t.Error(err)
					}
				})
				jobs, err := manager.store.ListJobDefinitions(h.ctx, JobSourceConfig)
				if err != nil || len(jobs) != 2 {
					t.Fatalf("synchronized jobs = %#v, %v", jobs, err)
				}
			},
		)
	}

	t.Run("Should wrap a missing workspace reference", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		manager := h.newManager(t, compozyconfig.AutomationConfig{
			Enabled:           true,
			Timezone:          DefaultTimezone,
			MaxConcurrentJobs: DefaultMaxConcurrentJobs,
			DefaultFireLimit:  DefaultFireLimitConfig(),
			Jobs: []compozyconfig.AutomationJob{
				managerConfigJob(AutomationScopeWorkspace, "missing-workspace", "", ScheduleSpec{
					Mode:     ScheduleModeEvery,
					Interval: "1h",
				}),
			},
		})

		err := manager.Start(h.ctx)
		if err == nil {
			t.Fatal("manager.Start() error = nil, want non-nil")
		}
		if got := err.Error(); !containsAll(
			got,
			"automation: sync config definitions",
			"workspace reference is required",
		) {
			t.Fatalf("manager.Start() error = %q, want wrapped sync context", got)
		}
	})

	t.Run("Should reject an unregistered path without registering it", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		unregistered := filepath.Join(t.TempDir(), "unregistered")
		if err := os.MkdirAll(unregistered, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", unregistered, err)
		}
		manager := h.newManager(t, compozyconfig.AutomationConfig{
			Enabled:           true,
			Timezone:          DefaultTimezone,
			MaxConcurrentJobs: DefaultMaxConcurrentJobs,
			DefaultFireLimit:  DefaultFireLimitConfig(),
			Jobs: []compozyconfig.AutomationJob{
				managerConfigJob(AutomationScopeWorkspace, "unregistered-workspace", unregistered, ScheduleSpec{
					Mode:     ScheduleModeEvery,
					Interval: "1h",
				}),
			},
		})

		err := manager.Start(h.ctx)
		if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
			t.Fatalf("manager.Start() error = %v, want ErrWorkspaceNotFound", err)
		}
		workspaces, listErr := h.db.ListWorkspaces(h.ctx)
		if listErr != nil {
			t.Fatalf("resolver.List() error = %v", listErr)
		}
		if got, want := len(workspaces), 1; got != want {
			t.Fatalf("registered workspace count = %d, want %d", got, want)
		}
	})
}

func TestManagerTriggerJobReturnsStoredRunOnDispatchFailure(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	h.sessions = newManagerSessionStub(sessionAttemptPlan{promptErr: errors.New("prompt failed")})
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "failing-trigger-job", h.workspace.ID))
	if err != nil {
		t.Fatalf("manager.CreateJob() error = %v", err)
	}

	if _, err := manager.TriggerJob(h.ctx, "job-missing"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("manager.TriggerJob(missing) error = %v, want ErrJobNotFound", err)
	}

	run, err := manager.TriggerJob(h.ctx, job.ID)
	if err == nil {
		t.Fatal("manager.TriggerJob(failing) error = nil, want prompt failure")
	}
	if !strings.Contains(err.Error(), "prompt failed") {
		t.Fatalf("manager.TriggerJob(failing) error = %v, want prompt failure", err)
	}
	if got, want := run.JobID, job.ID; got != want {
		t.Fatalf("failed run job_id = %q, want %q", got, want)
	}
}

func TestManagerSetEnabledBeforeStartUsesPersistenceOnly(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "prestart-enable-job", h.workspace.ID))
	if err != nil {
		t.Fatalf("manager.CreateJob() error = %v", err)
	}
	trigger, err := manager.CreateTrigger(h.ctx, Trigger{
		ID:          "trigger-prestart-enable",
		Scope:       AutomationScopeWorkspace,
		Name:        "prestart-enable-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review {{ index .Data "repo" }}`,
		Event:       "ext.github.push",
		Filter:      map[string]string{"data.repo": "acme/api"},
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
	}, WebhookSecretWrite{})
	if err != nil {
		t.Fatalf("manager.CreateTrigger() error = %v", err)
	}

	disabledJob, err := manager.SetJobEnabled(h.ctx, job.ID, false)
	if err != nil {
		t.Fatalf("manager.SetJobEnabled(false) error = %v", err)
	}
	if disabledJob.Enabled {
		t.Fatal("disabled job enabled = true, want false")
	}
	disabledTrigger, err := manager.SetTriggerEnabled(h.ctx, trigger.ID, false)
	if err != nil {
		t.Fatalf("manager.SetTriggerEnabled(false) error = %v", err)
	}
	if disabledTrigger.Enabled {
		t.Fatal("disabled trigger enabled = true, want false")
	}

	reEnabledJob, err := manager.SetJobEnabled(h.ctx, job.ID, true)
	if err != nil {
		t.Fatalf("manager.SetJobEnabled(true) error = %v", err)
	}
	if !reEnabledJob.Enabled {
		t.Fatal("re-enabled job enabled = false, want true")
	}
	reEnabledTrigger, err := manager.SetTriggerEnabled(h.ctx, trigger.ID, true)
	if err != nil {
		t.Fatalf("manager.SetTriggerEnabled(true) error = %v", err)
	}
	if !reEnabledTrigger.Enabled {
		t.Fatal("re-enabled trigger enabled = false, want true")
	}
}

func TestManagerHelperRollbackAndComparisonCoverage(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
	})

	configJob := managerConfigJob(AutomationScopeWorkspace, "rollback-job", h.workspaceRoot, ScheduleSpec{
		Mode:     ScheduleModeEvery,
		Interval: "1h",
	})
	resolvedConfigJob, err := manager.resolveConfigJob(h.ctx, configJob)
	if err != nil {
		t.Fatalf("resolveConfigJob() error = %v", err)
	}
	if _, err := h.db.CreateJob(h.ctx, resolvedConfigJob); err != nil {
		t.Fatalf("CreateJob(config) error = %v", err)
	}
	if err := manager.rollbackJobEnabled(h.ctx, resolvedConfigJob, false); err != nil {
		t.Fatalf("rollbackJobEnabled(config) error = %v", err)
	}
	if _, err := h.db.GetJobEnabledOverlay(h.ctx, resolvedConfigJob.ID); err != nil {
		t.Fatalf("GetJobEnabledOverlay() error = %v", err)
	}

	dynamicJob, err := h.db.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "rollback-dynamic-job", h.workspace.ID))
	if err != nil {
		t.Fatalf("CreateJob(dynamic) error = %v", err)
	}
	if err := manager.rollbackJobEnabled(h.ctx, dynamicJob, false); err != nil {
		t.Fatalf("rollbackJobEnabled(dynamic) error = %v", err)
	}
	storedDynamicJob, err := h.db.GetJob(h.ctx, dynamicJob.ID)
	if err != nil {
		t.Fatalf("GetJob(dynamic) error = %v", err)
	}
	if storedDynamicJob.Enabled {
		t.Fatal("stored dynamic job enabled = true, want false after rollback helper")
	}

	configTrigger := managerConfigTrigger(
		AutomationScopeWorkspace,
		"rollback-trigger",
		h.workspaceRoot,
		"session.stopped",
	)
	resolvedConfigTrigger, err := manager.resolveConfigTrigger(h.ctx, configTrigger)
	if err != nil {
		t.Fatalf("resolveConfigTrigger() error = %v", err)
	}
	if _, err := h.db.CreateTrigger(h.ctx, resolvedConfigTrigger); err != nil {
		t.Fatalf("CreateTrigger(config) error = %v", err)
	}
	if err := manager.rollbackTriggerEnabled(h.ctx, resolvedConfigTrigger, false); err != nil {
		t.Fatalf("rollbackTriggerEnabled(config) error = %v", err)
	}
	if _, err := h.db.GetTriggerEnabledOverlay(h.ctx, resolvedConfigTrigger.ID); err != nil {
		t.Fatalf("GetTriggerEnabledOverlay() error = %v", err)
	}

	dynamicTrigger, err := h.db.CreateTrigger(h.ctx, Trigger{
		ID:          "trigger-rollback-dynamic",
		ProfileID:   store.DefaultProfileID,
		Scope:       AutomationScopeWorkspace,
		Name:        "rollback-dynamic-trigger",
		AgentName:   "reviewer",
		WorkspaceID: h.workspace.ID,
		Prompt:      `Review session {{ index .Data "session_id" }}`,
		Event:       "session.stopped",
		Enabled:     true,
		Retry:       DefaultRetryConfig(),
		FireLimit:   DefaultFireLimitConfig(),
		Source:      JobSourceDynamic,
	})
	if err != nil {
		t.Fatalf("CreateTrigger(dynamic) error = %v", err)
	}
	if err := manager.rollbackTriggerEnabled(h.ctx, dynamicTrigger, false); err != nil {
		t.Fatalf("rollbackTriggerEnabled(dynamic) error = %v", err)
	}
	storedDynamicTrigger, err := h.db.GetTrigger(h.ctx, dynamicTrigger.ID)
	if err != nil {
		t.Fatalf("GetTrigger(dynamic) error = %v", err)
	}
	if storedDynamicTrigger.Enabled {
		t.Fatal("stored dynamic trigger enabled = true, want false after rollback helper")
	}

	if sameSchedule(nil, nil) != true {
		t.Fatal("sameSchedule(nil, nil) = false, want true")
	}
	if sameSchedule(&ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"}, nil) {
		t.Fatal("sameSchedule(non-nil, nil) = true, want false")
	}
	if !sameSchedule(
		&ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"},
		&ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"},
	) {
		t.Fatal("sameSchedule(equal) = false, want true")
	}
	if !sameStringMap(map[string]string{"a": "b"}, map[string]string{"a": "b"}) {
		t.Fatal("sameStringMap(equal) = false, want true")
	}
	if sameStringMap(map[string]string{"a": "b"}, map[string]string{"a": "c"}) {
		t.Fatal("sameStringMap(different) = true, want false")
	}

	managerSessionObserver{}.OnAgentEvent(h.ctx, "sess-ignored", acp.AgentEvent{})
}

func TestManagerSortHelpersKeepDeterministicOrder(t *testing.T) {
	t.Parallel()

	jobs := []Job{
		{ID: "job-b"},
		{ID: "job-a"},
	}
	sortJobs(jobs)
	if jobs[0].ID != "job-a" || jobs[1].ID != "job-b" {
		t.Fatalf("sortJobs() produced %q, %q; want job-a, job-b", jobs[0].ID, jobs[1].ID)
	}

	triggers := []Trigger{
		{ID: "trigger-b"},
		{ID: "trigger-a"},
	}
	sortTriggers(triggers)
	if triggers[0].ID != "trigger-a" || triggers[1].ID != "trigger-b" {
		t.Fatalf("sortTriggers() produced %q, %q; want trigger-a, trigger-b", triggers[0].ID, triggers[1].ID)
	}
}

type managerHarness struct {
	ctx           context.Context
	homePaths     compozyconfig.HomePaths
	db            *globaldb.GlobalDB
	resolver      workspacepkg.RuntimeResolver
	workspaceRoot string
	workspace     workspacepkg.ResolvedWorkspace
	sessions      *managerSessionStub
}

func newManagerHarness(t *testing.T) *managerHarness {
	t.Helper()

	ctx := testutil.Context(t)
	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	// The harness owns automation behavior, not migration replay. Each test gets
	// its own writable clone and still opens it through the production database API.
	if err := automationTestStoreSeed.Clone(homePaths.DatabaseFile); err != nil {
		t.Fatalf("Clone(global store seed) error = %v", err)
	}
	db, err := globaldb.OpenGlobalDB(ctx, homePaths.DatabaseFile)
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
		workspacepkg.WithLogger(discardAutomationLogger()),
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
	workspace, err := resolver.ResolveOrRegister(ctx, workspaceRoot)
	if err != nil {
		t.Fatalf("ResolveOrRegister(%q) error = %v", workspaceRoot, err)
	}

	return &managerHarness{
		ctx:           ctx,
		homePaths:     homePaths,
		db:            db,
		resolver:      resolver,
		workspaceRoot: workspaceRoot,
		workspace:     workspace,
		sessions:      newManagerSessionStub(),
	}
}

func (h *managerHarness) newManager(t *testing.T, cfg compozyconfig.AutomationConfig, opts ...Option) *Manager {
	t.Helper()

	baseOpts := []Option{
		WithStore(h.db),
		WithSessions(h.sessions),
		WithWorkspaceResolver(h.resolver),
		WithConfig(cfg),
		WithLogger(discardAutomationLogger()),

		WithWebhookSecretStore(h.webhookSecretStore(t)),
	}
	baseOpts = append(baseOpts, opts...)

	manager, err := New(baseOpts...)
	if err != nil {
		t.Fatalf("automation.New() error = %v", err)
	}
	return manager
}

// joinScheduledJobs joins the schedule loops of the manager. Each loop ends when its job has no next run.
func joinScheduledJobs(t *testing.T, manager *Manager) {
	t.Helper()

	scheduler := manager.schedulerSnapshot()
	scheduler.mu.RLock()
	runtime := scheduler.runtime
	scheduler.mu.RUnlock()
	done := make(chan struct{})
	go func() {
		runtime.workers.Wait()
		close(done)
	}()
	waitForAutomationSignal(t, done, "the scheduled jobs of the manager")
}

// joinOwnedRuns joins the event, webhook and manual runs that the manager started.
func joinOwnedRuns(t *testing.T, manager *Manager) {
	t.Helper()

	done := make(chan struct{})
	go func() {
		manager.ownedRuns.Wait()
		close(done)
	}()
	waitForAutomationSignal(t, done, "the runs of the manager")
}

func waitForAutomationSignal(t *testing.T, signal <-chan struct{}, subject string) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", subject)
	}
}

func listManagerRuns(t *testing.T, h *managerHarness, manager *Manager) []Run {
	t.Helper()

	runs, err := manager.ListRuns(h.ctx, RunQuery{ReadScope: store.ReadScope{AllProfiles: true}})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	return runs
}

func (h *managerHarness) webhookSecretStore(t testing.TB) WebhookSecretStore {
	t.Helper()

	lookup := func(key string) (string, bool) {
		value, ok := os.LookupEnv(key)
		return value, ok && strings.TrimSpace(value) != ""
	}
	service, err := vault.NewService(
		h.db,
		vault.NewFileKeyProvider(h.homePaths.HomeDir, lookup),
		vault.WithLookupEnv(lookup),
	)
	if err != nil {
		t.Fatalf("vault.NewService() error = %v", err)
	}
	return service
}

func (h *managerHarness) putWebhookSecret(t testing.TB, ref string, value string) {
	t.Helper()

	if _, err := h.webhookSecretStore(t).PutSecret(h.ctx, ref, "webhook_secret", value); err != nil {
		t.Fatalf("PutSecret(%q) error = %v", ref, err)
	}
}

func (h *managerHarness) resolveWebhookSecret(t testing.TB, ref string) string {
	t.Helper()

	value, err := h.webhookSecretStore(t).ResolveRef(h.ctx, ref)
	if err != nil {
		t.Fatalf("ResolveRef(%q) error = %v", ref, err)
	}
	return value
}

func (h *managerHarness) assertWebhookSecretMissing(t testing.TB, ref string) {
	t.Helper()

	_, err := h.webhookSecretStore(t).ResolveRef(h.ctx, ref)
	if !errors.Is(err, vault.ErrSecretNotFound) && !errors.Is(err, vault.ErrMissingSecret) {
		t.Fatalf("ResolveRef(%q) error = %v, want vault missing secret error", ref, err)
	}
}

type managerSessionStub struct {
	mu           sync.Mutex
	creator      *recordingSessionCreator
	statuses     map[string]*session.Info
	statusErrors map[string]error
	statusReads  int
}

func newManagerSessionStub(plans ...sessionAttemptPlan) *managerSessionStub {
	return &managerSessionStub{
		creator:  newRecordingSessionCreator(plans...),
		statuses: make(map[string]*session.Info),
	}
}

func (s *managerSessionStub) Create(ctx context.Context, optsInput *session.CreateOpts) (*session.Session, error) {
	opts := *optsInput

	created, err := s.creator.Create(ctx, &(opts))
	if err != nil {
		return nil, err
	}
	if created != nil {
		s.mu.Lock()
		s.statuses[created.ID] = created.Info()
		s.mu.Unlock()
	}
	return created, nil
}

func (s *managerSessionStub) Prompt(ctx context.Context, id string, msg string) (<-chan acp.AgentEvent, error) {
	return s.creator.Prompt(ctx, id, msg)
}

func (s *managerSessionStub) StopWithCause(
	ctx context.Context,
	id string,
	cause session.StopCause,
	detail string,
) error {
	if err := s.creator.StopWithCause(ctx, id, cause, detail); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	info, ok := s.statuses[id]
	if !ok || info == nil {
		return nil
	}
	next := *info
	next.State = session.StateStopped
	switch cause {
	case session.CauseCompleted:
		next.StopReason = store.StopCompleted
	case session.CauseFailed:
		next.StopReason = store.StopError
	case session.CauseShutdown:
		next.StopReason = store.StopShutdown
	default:
		next.StopReason = store.StopUserCanceled
	}
	next.StopDetail = strings.TrimSpace(detail)
	s.statuses[id] = &next
	return nil
}

func (s *managerSessionStub) statusReadCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusReads
}

func (s *managerSessionStub) Status(_ context.Context, id string) (*session.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.statusReads++
	if err := s.statusErrors[id]; err != nil {
		return nil, err
	}
	info, ok := s.statuses[id]
	if !ok {
		return nil, session.ErrSessionNotFound
	}
	return info, nil
}

func (s *managerSessionStub) setStatus(info *session.Info) {
	if s == nil || info == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statuses[info.ID] = info
}

func (s *managerSessionStub) promptCount() int {
	if s == nil || s.creator == nil {
		return 0
	}
	return len(s.creator.promptCalls())
}

func discardAutomationLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func nilContextForTests() context.Context {
	var ctx context.Context
	return ctx
}

func managerConfigJob(
	scope Scope,
	name string,
	workspace string,
	schedule ScheduleSpec,
) compozyconfig.AutomationJob {
	return compozyconfig.AutomationJob{
		Scope:     scope,
		Name:      name,
		AgentName: "researcher",
		Workspace: workspace,
		Prompt:    "Summarize the latest state.",
		Schedule:  schedule,
		Enabled:   true,
		Retry:     DefaultRetryConfig(),
		FireLimit: DefaultFireLimitConfig(),
		Source:    JobSourceConfig,
	}
}

func managerConfigTrigger(
	scope Scope,
	name string,
	workspace string,
	event string,
) compozyconfig.AutomationTrigger {
	trigger := compozyconfig.AutomationTrigger{
		Scope:     scope,
		Name:      name,
		AgentName: "reviewer",
		Workspace: workspace,
		Prompt:    `Review session {{ index .Data "session_id" }}`,
		Event:     event,
		Enabled:   true,
		Retry:     DefaultRetryConfig(),
		FireLimit: DefaultFireLimitConfig(),
		Source:    JobSourceConfig,
	}
	switch event {
	case "session.stopped":
		trigger.Filter = map[string]string{"data.agent_name": "reviewer"}
	case "ext.test.completed":
		trigger.Filter = nil
	}
	return trigger
}

func webhookSecretWrite(value string) WebhookSecretWrite {
	return WebhookSecretWrite{Value: new(strings.TrimSpace(value))}
}

func findJobByID(jobs []Job, id string) *Job {
	for idx := range jobs {
		if jobs[idx].ID == id {
			return &jobs[idx]
		}
	}
	return nil
}

func findTriggerByID(triggers []Trigger, id string) *Trigger {
	for idx := range triggers {
		if triggers[idx].ID == id {
			return &triggers[idx]
		}
	}
	return nil
}

func TestAutomationGrantCeiling(t *testing.T) {
	t.Parallel()
	t.Run("Should persist only verified operator words and replace authors on executable edits", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		manager := h.newManager(
			t,
			compozyconfig.AutomationConfig{
				Enabled:           true,
				Timezone:          DefaultTimezone,
				MaxConcurrentJobs: DefaultMaxConcurrentJobs,
				DefaultFireLimit:  DefaultFireLimitConfig(),
			},
		)
		operator := workspaceaccess.WithOrigin(h.ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman})
		agent := workspaceaccess.WithOrigin(
			h.ctx,
			workspaceaccess.Origin{
				Kind:    workspaceaccess.ActorAgentSession,
				Level:   "approve-reads",
				Ceiling: workspaceaccess.Unrestricted,
			},
		)
		job := testJob(AutomationScopeWorkspace, "act-author", h.workspace.ID)
		job.Enabled = false
		job.TargetKind, job.DeliveryMode, job.Prompt = TargetKindAgentInstance, DeliveryModeAct, "Email Ana."
		job.AuthoredBy = "agent"
		job.SetAuthorEvidence("", `["forged"]`)
		created, err := manager.CreateJob(operator, job)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := h.db.GetJob(h.ctx, created.ID)
		if err != nil || stored.AuthoredBy != "operator" || stored.AuthorLevel != "" ||
			stored.AuthorWordsJSON() != `["Email Ana."]` {
			t.Fatalf("operator job: %+v %v", stored, err)
		}
		stored.Name = "Renamed"
		renamed, err := manager.UpdateJob(agent, stored)
		if err != nil || renamed.AuthoredBy != "operator" || renamed.AuthorWordsJSON() != stored.AuthorWordsJSON() {
			t.Fatalf("rename: %+v %v", renamed, err)
		}
		renamed.Schedule = &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"}
		renamed.SetAuthorEvidence(renamed.AuthorInstanceID(), `["forged"]`)
		rescheduled, err := manager.UpdateJob(agent, renamed)
		if err != nil || rescheduled.AuthoredBy != "agent" || rescheduled.AuthorLevel != "approve-reads" ||
			rescheduled.AuthorWordsJSON() != stored.AuthorWordsJSON() {
			t.Fatalf("agent time change: %+v %v", rescheduled, err)
		}
		rescheduled.Schedule = &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "2h"}
		renamed, err = manager.UpdateJob(operator, rescheduled)
		if err != nil || renamed.AuthoredBy != jobAuthorOperator ||
			renamed.AuthorWordsJSON() != stored.AuthorWordsJSON() {
			t.Fatalf("operator time change: %+v %v", renamed, err)
		}
		renamed.Prompt = "Email Bob."
		edited, err := manager.UpdateJob(agent, renamed)
		if err != nil {
			t.Fatal(err)
		}
		stored, err = h.db.GetJob(h.ctx, edited.ID)
		if err != nil || stored.AuthoredBy != "agent" || stored.AuthorLevel != "approve-reads" ||
			stored.AuthorWordsJSON() != "[]" ||
			stored.GrantCeiling != workspaceaccess.Unrestricted {
			t.Fatalf("agent job: %+v %v", stored, err)
		}
		stored.DeliveryMode = "check"
		checked, err := manager.UpdateJob(operator, stored)
		if err != nil || checked.AuthoredBy != "" || checked.AuthorLevel != "" || checked.AuthorWordsJSON() != "" {
			t.Fatalf("Check: %+v %v", checked, err)
		}
		migrated := checked
		migrated.DeliveryMode = DeliveryModeAct
		if err := manager.updateJobAuthor(
			operator,
			checked,
			&migrated,
		); err != nil ||
			migrated.AuthorWordsJSON() != "[]" {
			t.Fatalf("mode change attributed an unverified instruction: %+v %v", migrated, err)
		}
		checked.Prompt = "Email Chris."
		authored, err := manager.UpdateJob(operator, checked)
		if err != nil {
			t.Fatal(err)
		}
		authored.DeliveryMode = DeliveryModeAct
		converted, err := manager.UpdateJob(operator, authored)
		if err != nil || converted.AuthoredBy != jobAuthorOperator ||
			converted.AuthorWordsJSON() != `["Email Chris."]` {
			t.Fatalf("Check conversion lost operator words: %+v, %v", converted, err)
		}
	})
	t.Run("Should persist the author ceiling and narrow executable edits", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		manager := h.newManager(
			t,
			compozyconfig.AutomationConfig{
				Enabled:           true,
				Timezone:          DefaultTimezone,
				MaxConcurrentJobs: DefaultMaxConcurrentJobs,
				DefaultFireLimit:  DefaultFireLimitConfig(),
			},
		)
		operator := workspaceaccess.WithOrigin(h.ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman})
		agent := workspaceaccess.WithOrigin(h.ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorAgentSession})
		job := testJob(AutomationScopeWorkspace, "grant-ceiling", h.workspace.ID)
		job.Enabled = false
		created, err := manager.CreateJob(operator, job)
		if err != nil {
			t.Fatal(err)
		}
		if created.GrantCeiling != "unrestricted" {
			t.Fatalf("operator ceiling=%q", created.GrantCeiling)
		}
		created.Name = "Renamed"
		renamed, err := manager.UpdateJob(agent, created)
		if err != nil {
			t.Fatal(err)
		}
		if renamed.GrantCeiling != "unrestricted" {
			t.Fatalf("rename changed ceiling=%q", renamed.GrantCeiling)
		}
		renamed.Prompt = "Execute the edited prompt."
		updated, err := manager.UpdateJob(agent, renamed)
		if err != nil {
			t.Fatal(err)
		}
		persisted, err := h.db.GetJob(h.ctx, updated.ID)
		if err != nil {
			t.Fatal(err)
		}
		if persisted.GrantCeiling != "" {
			t.Fatalf("persisted ceiling=%q", persisted.GrantCeiling)
		}
		opts := (&Dispatcher{}).createOpts(DispatchRequest{Job: &persisted})
		if opts.Origin.Effective("unrestricted") != "" {
			t.Fatal("deferred dispatch widened persisted ceiling")
		}
		persisted, err = manager.UpdateJob(operator, persisted)
		if err != nil {
			t.Fatal(err)
		}
		if persisted.GrantCeiling != "unrestricted" {
			t.Fatalf("operator resave ceiling=%q", persisted.GrantCeiling)
		}
	})
}

// Invariant: disabled config definitions in an archived workspace survive manager restart/reload.
func TestManagerStartPreservesArchivedWorkspaceDefinitions(t *testing.T) {
	t.Parallel()
	h := newManagerHarness(t)
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Jobs: []compozyconfig.AutomationJob{managerConfigJob(AutomationScopeWorkspace, "archive-job", h.workspaceRoot,
			ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"})},
		Triggers: []compozyconfig.AutomationTrigger{
			managerConfigTrigger(AutomationScopeWorkspace, "archive-trigger", h.workspaceRoot, "session.stopped"),
		},
	}
	manager := h.newManager(t, cfg)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatal(err)
	}
	job, err := manager.resolveConfigJob(h.ctx, cfg.Jobs[0])
	if err != nil {
		t.Fatal(err)
	}
	trigger, err := manager.resolveConfigTrigger(h.ctx, cfg.Triggers[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.SetJobEnabledOverlay(
		h.ctx,
		JobEnabledOverlay{JobID: job.ID, EnabledOverride: false},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.SetTriggerEnabledOverlay(
		h.ctx,
		TriggerEnabledOverlay{TriggerID: trigger.ID, EnabledOverride: false},
	); err != nil {
		t.Fatal(err)
	}
	if err := manager.Shutdown(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.SetWorkspaceArchived(h.ctx, h.workspace.ID, true); err != nil {
		t.Fatal(err)
	}
	cfg.Jobs[0].Prompt = "Reloaded prompt"
	cfg.Triggers[0].Prompt = "Reloaded trigger prompt"
	restarted := h.newManager(t, cfg)
	if err := restarted.Start(h.ctx); err != nil {
		t.Fatalf("restart archived definitions: %v", err)
	}
	t.Cleanup(func() {
		if err := restarted.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	jobs, err := restarted.Jobs(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	gotJob := findJobByID(jobs, job.ID)
	if gotJob == nil || gotJob.Enabled || gotJob.Prompt != cfg.Jobs[0].Prompt {
		t.Fatalf("reloaded job = %#v", gotJob)
	}
	triggers, err := restarted.Triggers(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	gotTrigger := findTriggerByID(triggers, trigger.ID)
	if gotTrigger == nil || gotTrigger.Enabled || gotTrigger.Prompt != cfg.Triggers[0].Prompt {
		t.Fatalf("reloaded trigger = %#v", gotTrigger)
	}
}

func TestManagerSyncRetiredLoopTargets(t *testing.T) {
	t.Parallel()
	for _, unavailable := range []error{ErrLoopTargetUnavailable, ErrLoopTargetNotFound} {
		for _, useResources := range []bool{false, true} {
			t.Run(
				fmt.Sprintf("Should retain saved %v targets with resource storage %t", unavailable, useResources),
				func(t *testing.T) {
					t.Parallel()
					starter := &recordingLoopStarter{validateErr: unavailable}
					var manager *Manager
					var workspaceID string
					if useResources {
						h := newManagerResourceHarness(t)
						workspaceID = h.workspace.ID
						manager = h.newResourceManager(
							t,
							WithLoopStarter(starter),
							WithResourceDefinitions(h.jobStore, h.triggerStore, h.actor, nil),
						)
					} else {
						h := newManagerHarness(t)
						workspaceID = h.workspace.ID
						manager = h.newManager(t, compozyconfig.AutomationConfig{}, WithLoopStarter(starter))
					}
					job := testJob(AutomationScopeGlobal, "saved-loop", "")
					job.AgentName, job.Prompt = "", ""
					job.TargetKind, job.LoopTarget = TargetKindLoop, &LoopTarget{
						WorkspaceID: workspaceID,
						LoopName:    "retained",
					}
					trigger := testTrigger(AutomationScopeGlobal, "saved-loop-trigger", "")
					trigger.AgentName, trigger.Prompt = "", ""
					trigger.Event, trigger.WebhookID, trigger.EndpointSlug, trigger.WebhookSecretRef = "session.stopped", "", "", ""
					trigger.TargetKind, trigger.LoopTarget = TargetKindLoop, job.LoopTarget
					stats, err := manager.SyncManagedDefinitions(
						t.Context(),
						JobSourceConfig,
						[]Job{job},
						[]Trigger{trigger},
					)
					if err != nil || stats.JobsSynced != 1 || stats.TriggersSynced != 1 {
						t.Fatalf("sync = %+v, %v", stats, err)
					}
					// Resource storage projects rows through the resource layer, outside this harness.
					if !useResources {
						savedJob, err := manager.GetJob(t.Context(), job.ID)
						if err != nil || savedJob.LoopTarget == nil || savedJob.LoopTarget.LoopName != "retained" {
							t.Fatalf("saved job = %+v, %v", savedJob, err)
						}
						savedTrigger, err := manager.GetTrigger(t.Context(), trigger.ID)
						if err != nil || savedTrigger.LoopTarget == nil ||
							savedTrigger.LoopTarget.LoopName != "retained" {
							t.Fatalf("saved trigger = %+v, %v", savedTrigger, err)
						}
					}
					if _, err := manager.CreateJob(t.Context(), job); !errors.Is(err, unavailable) {
						t.Fatalf("dynamic job = %v", err)
					}
					if _, err := manager.CreateTrigger(
						t.Context(),
						trigger,
						WebhookSecretWrite{},
					); !errors.Is(
						err,
						unavailable,
					) {
						t.Fatalf("dynamic trigger = %v", err)
					}
					if useResources {
						actor := manager.resourceActorForSource(JobSourceConfig)
						gotJob, err := manager.jobResources.Get(t.Context(), actor, job.ID)
						if err != nil || gotJob.Spec.LoopTarget == nil ||
							gotJob.Spec.LoopTarget.LoopName != "retained" {
							t.Fatalf("retained job=%+v err=%v", gotJob, err)
						}
						gotTrigger, err := manager.triggerResources.Get(t.Context(), actor, trigger.ID)
						if err != nil || gotTrigger.Spec.LoopTarget == nil ||
							gotTrigger.Spec.LoopTarget.LoopName != "retained" {
							t.Fatalf("retained trigger=%+v err=%v", gotTrigger, err)
						}
					} else {
						if got, err := manager.GetJob(
							t.Context(),
							job.ID,
						); err != nil || got.LoopTarget == nil ||
							got.LoopTarget.LoopName != "retained" {
							t.Fatalf("retained job=%+v err=%v", got, err)
						}
						if got, err := manager.GetTrigger(
							t.Context(),
							trigger.ID,
						); err != nil || got.LoopTarget == nil ||
							got.LoopTarget.LoopName != "retained" {
							t.Fatalf("retained trigger=%+v err=%v", got, err)
						}
					}
					malformed := errors.New("unrelated malformed loop")
					starter.validateErr = malformed
					if _, err := manager.SyncManagedDefinitions(
						t.Context(),
						JobSourceConfig,
						[]Job{job},
						nil,
					); !errors.Is(
						err,
						malformed,
					) {
						t.Fatalf("malformed job target = %v", err)
					}
					if _, err := manager.SyncManagedDefinitions(
						t.Context(),
						JobSourceConfig,
						nil,
						[]Trigger{trigger},
					); !errors.Is(err, malformed) {
						t.Fatalf("malformed trigger target = %v", err)
					}
				},
			)
		}
	}
}

func TestManagerStartJob(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		wait time.Duration
	}{
		{name: "Should return admission before the client deadline"},
		{name: "Should bound an explicit wait without canceling the run", wait: time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newManagerHarness(t)
			release := make(chan struct{})
			h.sessions = newManagerSessionStub(sessionAttemptPlan{promptRelease: release})
			manager := h.newManager(t, compozyconfig.AutomationConfig{MaxConcurrentJobs: 1})
			if err := manager.Start(h.ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := manager.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "manual-admission", h.workspace.ID))
			if err != nil {
				t.Fatal(err)
			}
			clientCtx, cancel := context.WithTimeout(h.ctx, 250*time.Millisecond)
			defer cancel()
			run, err := manager.StartJob(clientCtx, job.ID, tc.wait)
			if err != nil {
				t.Fatalf("StartJob() error = %v", err)
			}
			if run.ID == "" || run.SessionID == "" || run.Status != RunRunning {
				t.Fatalf("admission receipt = %#v", run)
			}
			if _, err := manager.StartJob(h.ctx, job.ID, 0); !errors.Is(err, ErrConcurrencyLimitReached) {
				t.Fatalf("second StartJob() error = %v, want concurrency limit", err)
			}
			// Hold the actual run beyond the client's budget rather than sleeping for a full CLI timeout.
			<-clientCtx.Done()
			stored, err := manager.GetRun(h.ctx, run.ID)
			if err != nil || stored.Status != RunRunning {
				t.Fatalf("run after client timeout = %#v, %v", stored, err)
			}
			close(release)
			if err := manager.Shutdown(h.ctx); err != nil {
				t.Fatal(err)
			}
			stored, err = manager.GetRun(h.ctx, run.ID)
			if err != nil || (stored.Status != RunCompleted && stored.Status != RunCancelled) {
				t.Fatalf("run after shutdown = %#v, %v", stored, err)
			}
		})
	}
	t.Run("Should return an admitted receipt when the caller completion deadline expires", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(sessionAttemptPlan{promptRelease: make(chan struct{})})
		manager := h.newManager(t, compozyconfig.AutomationConfig{})
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "caller-wait", h.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(h.ctx, 250*time.Millisecond)
		defer cancel()
		run, err := manager.StartJob(ctx, job.ID, time.Minute)
		if err != nil || run.ID == "" || run.Status != RunRunning {
			t.Fatalf("deadline receipt = %#v, %v", run, err)
		}
		stored, err := manager.GetRun(h.ctx, run.ID)
		if err != nil || stored.Status != RunRunning {
			t.Fatalf("run after wait deadline = %#v, %v", stored, err)
		}
	})
	t.Run("Should cancel unaccepted work when the requesting client disconnects", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		started := make(chan struct{}, 1)
		h.sessions = newManagerSessionStub(sessionAttemptPlan{
			createStarted: started, createRelease: make(chan struct{}),
		})
		manager := h.newManager(t, compozyconfig.AutomationConfig{})
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "cancel-admission", h.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(h.ctx)
		defer cancel()
		result := make(chan error, 1)
		go func() { _, err := manager.StartJob(ctx, job.ID, 0); result <- err }()
		select {
		case <-started:
		case <-h.ctx.Done():
			t.Fatal(h.ctx.Err())
		}
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("StartJob error = %v", err)
		}
		if err := manager.Shutdown(h.ctx); err != nil {
			t.Fatal(err)
		}
		runs, err := manager.ListRuns(h.ctx, RunQuery{
			JobID: job.ID, ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		})
		if err != nil || len(runs) != 1 || runs[0].Status != RunCancelled || runs[0].EndedAt == nil {
			t.Fatalf("unaccepted runs after cancellation = %#v, %v", runs, err)
		}
	})

	t.Run("Should retain the admitted run id across retries", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(
			sessionAttemptPlan{events: []acp.AgentEvent{{Error: "first attempt failed"}}},
			sessionAttemptPlan{},
		)
		manager := h.newManager(t, compozyconfig.AutomationConfig{}, WithDispatcherOptions(
			WithDispatcherSleep(func(context.Context, time.Duration) error { return nil }),
		))
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		definition := testJob(AutomationScopeWorkspace, "stable-manual-retry", h.workspace.ID)
		definition.Retry = DefaultBackoffRetryConfig()
		job, err := manager.CreateJob(h.ctx, definition)
		if err != nil {
			t.Fatal(err)
		}
		run, err := manager.StartJob(h.ctx, job.ID, time.Second)
		if err != nil || run.Status != RunCompleted || run.Attempt != 2 {
			t.Fatalf("retried run = %#v, %v", run, err)
		}
		runs, err := manager.ListRuns(h.ctx, RunQuery{
			JobID: job.ID, ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		})
		if err != nil || len(runs) != 1 || runs[0].ID != run.ID || runs[0].Attempt != 2 {
			t.Fatalf("retry history = %#v, %v", runs, err)
		}
	})
	t.Run("Should keep joining manual dispatch after a shutdown deadline", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		release := make(chan struct{})
		h.sessions = newManagerSessionStub(sessionAttemptPlan{stopRelease: release})
		manager := h.newManager(t, compozyconfig.AutomationConfig{})
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		t.Cleanup(func() { close(release) })
		job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "shutdown-join", h.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.StartJob(h.ctx, job.ID, 0); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			ctx, cancel := context.WithTimeout(h.ctx, time.Millisecond)
			err := manager.Shutdown(ctx)
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Shutdown error = %v", err)
			}
		}
		if err := manager.Start(h.ctx); !errors.Is(err, ErrManagerNotRunning) {
			t.Fatalf("Start during shutdown error = %v", err)
		}
	})

	t.Run("Should return completion when explicitly requested", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		manager := h.newManager(t, compozyconfig.AutomationConfig{})
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "manual-wait", h.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		run, err := manager.StartJob(h.ctx, job.ID, time.Second)
		if err != nil || run.Status != RunCompleted || run.EndedAt == nil {
			t.Fatalf("wait receipt = %#v, %v", run, err)
		}
	})

	t.Run("Should return startup failures before admission", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(sessionAttemptPlan{promptErr: errors.New("prompt refused")})
		manager := h.newManager(t, compozyconfig.AutomationConfig{})
		if err := manager.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		job, err := manager.CreateJob(h.ctx, testJob(AutomationScopeWorkspace, "manual-refusal", h.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		run, err := manager.StartJob(h.ctx, job.ID, 0)
		if err == nil || run.ID == "" || run.Status != RunFailed {
			t.Fatalf("StartJob() = %#v, %v", run, err)
		}
	})
}

func TestManagerReconcilesUnfinishedRunsBeforeScheduling(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		status       RunStatus
		sessionID    string
		sessionState session.State
		orphan       bool
	}{
		{"Should recover a running run with a missing session", RunRunning, "missing", "", true},
		{"Should recover a running run with a stopped session", RunRunning, "stopped", session.StateStopped, true},
		{"Should recover a scheduled admission without a session", RunScheduled, "", "", true},
		{"Should preserve a live running session and self overlap", RunRunning, "live", session.StateActive, false},
		{"Should preserve a starting session and self overlap", RunRunning, "starting", session.StateStarting, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newManagerHarness(t)
			job := testJob(AutomationScopeGlobal, "restart", "")
			job.Enabled = false
			job, err := h.db.CreateJob(h.ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			first := h.newManager(t, compozyconfig.AutomationConfig{})
			if err := first.Start(h.ctx); err != nil {
				t.Fatal(err)
			}
			if err := first.Shutdown(h.ctx); err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
			old, err := h.db.CreateRun(h.ctx, Run{
				ID: "run-before-restart", JobID: job.ID, ProfileID: store.DefaultProfileID,
				SessionID: tc.sessionID, Status: tc.status, Attempt: 1, StartedAt: &at,
				Metadata: map[string]any{"retained": "history"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.sessionState != "" {
				h.sessions.setStatus(&session.Info{ID: tc.sessionID, State: tc.sessionState})
			}
			restarted := h.newManager(
				t,
				compozyconfig.AutomationConfig{},
				WithManagerNow(func() time.Time { return at.Add(time.Minute) }),
			)
			if err := restarted.Start(h.ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := restarted.Shutdown(context.Background()); err != nil {
					t.Error(err)
				}
			})
			saved, err := restarted.GetRun(h.ctx, old.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.orphan {
				if saved.Status != RunFailed || saved.Error != "orphaned_after_restart" || saved.EndedAt == nil ||
					!saved.EndedAt.Equal(
						at.Add(time.Minute),
					) || saved.Metadata["retained"] != "history" || saved.SessionID != old.SessionID {
					t.Fatalf("reconciled run = %#v", saved)
				}
			} else if saved.Status != tc.status || saved.EndedAt != nil {
				t.Fatalf("live run changed: %#v", saved)
			}
			claim, err := h.db.ClaimScheduledRun(h.ctx, SchedulerClaim{
				JobID: job.ID, ProfileID: job.ProfileID, RunID: "run-after-restart", FireID: "fire-after-restart",
				ScheduledAt: at.Add(2 * time.Minute), ClaimedAt: at.Add(2 * time.Minute),
			})
			if err != nil {
				t.Fatal(err)
			}
			if !tc.orphan {
				if !claim.Skipped || claim.SkipReason != SchedulerSkipReasonSelfOverlap {
					t.Fatalf("live claim = %#v", claim)
				}
				return
			}
			if claim.Skipped {
				t.Fatalf("orphan blocked next fire: %#v", claim)
			}
			job.Enabled = true
			run, err := restarted.dispatcher.Dispatch(h.ctx, DispatchRequest{
				Kind: DispatchKindSchedule, Job: &job, ReservedRun: &claim.Run,
			})
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != RunCompleted || h.sessions.promptCount() != 1 {
				t.Fatalf("next fire = %#v", run)
			}
		})
	}
	t.Run("Should preserve uncertain history and recover other runs without blocking startup", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		job := testJob(AutomationScopeGlobal, "uncertain-history", "")
		job.Enabled = false
		job, err := h.db.CreateJob(h.ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"unreadable", "missing"} {
			if _, err := h.db.CreateRun(h.ctx, Run{ID: id, JobID: job.ID, ProfileID: job.ProfileID,
				SessionID: id, Status: RunRunning, Attempt: 1}); err != nil {
				t.Fatal(err)
			}
		}
		h.sessions.statusErrors = map[string]error{"unreadable": errors.New("decode session metadata")}
		m := h.newManager(t, compozyconfig.AutomationConfig{})
		if err := m.Start(h.ctx); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := m.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		uncertain, err := m.GetRun(h.ctx, "unreadable")
		if err != nil || uncertain.Status != RunRunning || uncertain.EndedAt != nil || uncertain.Error != "" {
			t.Fatalf("uncertain history = %#v, %v", uncertain, err)
		}
		recovered, err := m.GetRun(h.ctx, "missing")
		if err != nil || recovered.Status != RunFailed || recovered.Error != "orphaned_after_restart" {
			t.Fatalf("other orphan = %#v, %v", recovered, err)
		}
	})
}

func TestManagerCancelRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		sessionID string
		state     session.State
		status    RunStatus
		refused   bool
	}{
		{"Should cancel a run whose session is missing", "missing", "", RunRunning, false},
		{"Should cancel a run whose session stopped", "stopped", session.StateStopped, RunRunning, false},
		{"Should refuse a live session without changing its row", "live", session.StateActive, RunRunning, true},
		{"Should refuse an admission without a session", "", "", RunScheduled, true},
		{"Should refuse delegated execution", "", "", RunDelegated, true},
		{"Should preserve completed history", "done", session.StateStopped, RunCompleted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newManagerHarness(t)
			job, err := h.db.CreateJob(h.ctx, testJob(AutomationScopeGlobal, "cancel", ""))
			if err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
			run := Run{ID: "run-cancel", JobID: job.ID, ProfileID: job.ProfileID,
				SessionID: tc.sessionID, Status: tc.status, Attempt: 1, StartedAt: &at}
			if tc.status == RunDelegated {
				run.TaskID, run.TaskRunID = "task-delegated", "task-run-delegated"
			}
			run, err = h.db.CreateRun(h.ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			if tc.state != "" {
				h.sessions.setStatus(&session.Info{ID: tc.sessionID, State: tc.state})
			}
			m := h.newManager(
				t,
				compozyconfig.AutomationConfig{},
				WithManagerNow(func() time.Time { return at.Add(time.Minute) }),
			)
			got, err := m.CancelRun(h.ctx, run.ID)
			if tc.refused {
				if !errors.Is(err, ErrRunActive) {
					t.Fatalf("CancelRun error = %v", err)
				}
				saved, err := m.GetRun(h.ctx, run.ID)
				if err != nil {
					t.Fatal(err)
				}
				if saved.Status != tc.status || saved.EndedAt != nil {
					t.Fatalf("refused run changed: %#v", saved)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.status == RunCompleted {
				if got.Status != RunCompleted || got.Error != "" {
					t.Fatalf("terminal run changed: %#v", got)
				}
				return
			}
			if got.Status != RunCancelled || got.Error != "operator_canceled" || got.EndedAt == nil ||
				!got.EndedAt.Equal(at.Add(time.Minute)) {
				t.Fatalf("canceled run = %#v", got)
			}
			again, err := m.CancelRun(h.ctx, run.ID)
			if err != nil || again.Status != RunCancelled || again.Error != got.Error {
				t.Fatalf("repeat cancel = %#v, %v", again, err)
			}
			run.Status = RunCompleted
			if _, err := h.db.UpdateRun(h.ctx, run); !errors.Is(err, ErrRunReservationConflict) {
				t.Fatalf("UpdateRun() error = %v, want reservation conflict", err)
			}
			saved, err := m.GetRun(h.ctx, run.ID)
			if err != nil || saved.Status != RunCancelled {
				t.Fatalf("cancellation lost: %#v, %v", saved, err)
			}
		})
	}
}

// IT-030. The import creates a disabled dynamic definition in its first write.
func TestImportedRoutine(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a paused routine out of the scheduler across restart", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		cfg := compozyconfig.AutomationConfig{Enabled: true, Timezone: DefaultTimezone,
			MaxConcurrentJobs: DefaultMaxConcurrentJobs, DefaultFireLimit: DefaultFireLimitConfig()}
		job := testJob(AutomationScopeGlobal, "imported", "")
		job.Enabled = false
		job.TargetKind = TargetKindAgent
		for turn := range 2 {
			manager := h.newManager(t, cfg)
			if err := manager.Start(h.ctx); err != nil {
				t.Fatal(err)
			}
			if turn == 0 {
				created, err := manager.CreateJob(h.ctx, job)
				if err != nil || created.Enabled {
					t.Fatalf("paused job creation failed: %v", err)
				}
			}
			stored, err := manager.GetJob(h.ctx, job.ID)
			if err != nil || stored.Enabled {
				t.Fatalf("unexpected job state on start %d: %v", turn, err)
			}
			if state, err := manager.schedulerSnapshot().
				State(job.ID); !errors.Is(err, ErrScheduledJobNotFound) ||
				state.Registered {
				t.Errorf("unexpected registration on start %d: %+v, %v", turn, state, err)
			}
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Fatal(err)
			}
		}
	})
}
