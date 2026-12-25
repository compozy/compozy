//go:build integration

package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBAutomationPersistenceSurvivesReopen(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dbPath := filepath.Join(t.TempDir(), GlobalDatabaseName)

	first, err := OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB(first) error = %v", err)
	}

	workspaceID := registerWorkspaceForGlobalTests(t, first, "automation-reopen-workspace", t.TempDir())
	job, err := first.CreateJob(
		ctx,
		automationJobForTest(
			automation.AutomationScopeWorkspace,
			"persisted-job",
			workspaceID,
			automation.JobSourceConfig,
		),
	)
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	trigger, err := first.CreateTrigger(
		ctx,
		automationWebhookTriggerForTest(
			automation.AutomationScopeWorkspace,
			"persisted-trigger",
			workspaceID,
			automation.JobSourceConfig,
		),
	)
	if err != nil {
		t.Fatalf("CreateTrigger() error = %v", err)
	}
	if _, err := first.SetJobEnabledOverlay(ctx, JobEnabledOverlay{JobID: job.ID, EnabledOverride: false}); err != nil {
		t.Fatalf("SetJobEnabledOverlay() error = %v", err)
	}
	if _, err := first.SetTriggerEnabledOverlay(
		ctx,
		TriggerEnabledOverlay{TriggerID: trigger.ID, EnabledOverride: false},
	); err != nil {
		t.Fatalf("SetTriggerEnabledOverlay() error = %v", err)
	}

	runStartedAt := time.Date(2026, 4, 10, 19, 0, 0, 0, time.UTC)
	run, err := first.CreateRun(ctx, automationRunForJob(job.ID, automation.RunCompleted, 1, runStartedAt))
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	if err := first.Close(ctx); err != nil {
		t.Fatalf("Close(first) error = %v", err)
	}

	second, err := OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB(second) error = %v", err)
	}
	t.Cleanup(func() {
		if err := second.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(second) error = %v", err)
		}
	})

	jobs, err := second.ListJobs(ctx, JobListQuery{ReadScope: automationAllProfiles})
	if err != nil {
		t.Fatalf("ListJobs() error = %v", err)
	}
	if got, want := len(jobs.Jobs), 1; got != want {
		t.Fatalf("len(jobs) = %d, want %d", got, want)
	}

	reloadedTrigger, err := second.GetTriggerByWebhookID(ctx, trigger.WebhookID)
	if err != nil {
		t.Fatalf("GetTriggerByWebhookID() error = %v", err)
	}
	if got, want := reloadedTrigger.ID, trigger.ID; got != want {
		t.Fatalf("trigger.ID = %q, want %q", got, want)
	}

	jobOverlay, err := second.GetJobEnabledOverlay(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJobEnabledOverlay() error = %v", err)
	}
	if jobOverlay.EnabledOverride {
		t.Fatal("GetJobEnabledOverlay().EnabledOverride = true, want false")
	}
	triggerOverlay, err := second.GetTriggerEnabledOverlay(ctx, trigger.ID)
	if err != nil {
		t.Fatalf("GetTriggerEnabledOverlay() error = %v", err)
	}
	if triggerOverlay.EnabledOverride {
		t.Fatal("GetTriggerEnabledOverlay().EnabledOverride = true, want false")
	}

	storedRun, err := second.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if storedRun.StartedAt == nil || !storedRun.StartedAt.Equal(runStartedAt) {
		t.Fatalf("GetRun().StartedAt = %#v, want %v", storedRun.StartedAt, runStartedAt)
	}
}

func TestGlobalDBRunWindowQueriesSurviveReopen(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dbPath := filepath.Join(t.TempDir(), GlobalDatabaseName)

	first, err := OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB(first) error = %v", err)
	}

	workspaceID := registerWorkspaceForGlobalTests(t, first, "automation-window-workspace", t.TempDir())
	job, err := first.CreateJob(
		ctx,
		automationJobForTest(
			automation.AutomationScopeWorkspace,
			"window-job",
			workspaceID,
			automation.JobSourceDynamic,
		),
	)
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	base := time.Date(2026, 4, 10, 21, 0, 0, 0, time.UTC)
	for _, startedAt := range []time.Time{
		base.Add(-50 * time.Minute),
		base.Add(-10 * time.Minute),
		base.Add(-5 * time.Minute),
	} {
		if _, err := first.CreateRun(
			ctx,
			automationRunForJob(job.ID, automation.RunCompleted, 1, startedAt),
		); err != nil {
			t.Fatalf("CreateRun(%v) error = %v", startedAt, err)
		}
	}

	if err := first.Close(ctx); err != nil {
		t.Fatalf("Close(first) error = %v", err)
	}

	second, err := OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB(second) error = %v", err)
	}
	t.Cleanup(func() {
		if err := second.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(second) error = %v", err)
		}
	})

	count, err := second.CountRuns(ctx, RunQuery{ReadScope: automationAllProfiles,
		JobID: job.ID,
		Since: base.Add(-15 * time.Minute),
		Until: base,
	})
	if err != nil {
		t.Fatalf("CountRuns() error = %v", err)
	}
	if got, want := count, int64(2); got != want {
		t.Fatalf("CountRuns() = %d, want %d", got, want)
	}

	runs, err := second.ListRuns(ctx, RunQuery{ReadScope: automationAllProfiles,
		JobID: job.ID,
		Since: base.Add(-15 * time.Minute),
		Until: base,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if got, want := len(runs), 2; got != want {
		t.Fatalf("len(runs) = %d, want %d", got, want)
	}
}

func TestGlobalDBAutomationRunReservation(t *testing.T) {
	t.Parallel()
	t.Run("Should reserve at most the fire limit across independent database handles", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dbPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		first, err := OpenGlobalDB(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}
		t.Cleanup(func() {
			if err := first.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(first) error = %v", err)
			}
		})

		job, err := first.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeGlobal,
				"atomic-fire-limit-job",
				"",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob() error = %v", err)
		}

		second, err := OpenGlobalDB(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(second) error = %v", err)
			}
		})

		now := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
		window := time.Hour
		statuses := []automation.RunStatus{
			automation.RunScheduled,
			automation.RunRunning,
			automation.RunDelegated,
			automation.RunCompleted,
			automation.RunFailed,
		}
		reservations := []automation.RunReservation{
			{
				Run: automation.Run{
					ID:        "run-atomic-fire-limit-first",
					JobID:     job.ID,
					Status:    automation.RunScheduled,
					Attempt:   1,
					StartedAt: new(now),
				},
				Since:           now.Add(-window),
				Until:           now,
				Window:          window,
				Limit:           1,
				CountedStatuses: statuses,
			},
			{
				Run: automation.Run{
					ID:        "run-atomic-fire-limit-second",
					JobID:     job.ID,
					Status:    automation.RunScheduled,
					Attempt:   1,
					StartedAt: new(now),
				},
				Since:           now.Add(-window),
				Until:           now,
				Window:          window,
				Limit:           1,
				CountedStatuses: statuses,
			},
		}

		type outcome struct {
			result automation.RunReservationResult
			err    error
		}
		start := make(chan struct{})
		outcomes := make(chan outcome, len(reservations))
		for index, db := range []*GlobalDB{first, second} {
			reservation := reservations[index]
			go func() {
				<-start
				result, reserveErr := db.ReserveRun(ctx, reservation)
				outcomes <- outcome{result: result, err: reserveErr}
			}()
		}
		close(start)

		var (
			reservedCount int
			rejected      automation.RunReservationResult
		)
		for range reservations {
			got := <-outcomes
			if got.err != nil {
				t.Fatalf("ReserveRun() error = %v", got.err)
			}
			if got.result.Reserved {
				reservedCount++
				continue
			}
			rejected = got.result
		}
		if got, want := reservedCount, 1; got != want {
			t.Fatalf("reserved count = %d, want %d", got, want)
		}
		if got, want := rejected.Count, int64(1); got != want {
			t.Fatalf("rejected.Count = %d, want %d", got, want)
		}
		if got, want := rejected.RetryAt, now.Add(window); !got.Equal(want) {
			t.Fatalf("rejected.RetryAt = %s, want %s", got, want)
		}

		runs, err := first.ListRuns(ctx, automation.RunQuery{ReadScope: automationAllProfiles,
			JobID: job.ID,
			Since: now.Add(-window),
			Until: now,
		})
		if err != nil {
			t.Fatalf("ListRuns() error = %v", err)
		}
		if got, want := len(runs), 1; got != want {
			t.Fatalf("len(ListRuns()) = %d, want %d", got, want)
		}

		casJob, err := first.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeGlobal,
				"atomic-existing-reservation-job",
				"",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob(existing reservation) error = %v", err)
		}
		existing, err := first.CreateRun(ctx, automation.Run{
			ID:        "run-atomic-existing-reservation",
			JobID:     casJob.ID,
			Status:    automation.RunScheduled,
			Attempt:   1,
			StartedAt: new(now),
		})
		if err != nil {
			t.Fatalf("CreateRun(existing reservation) error = %v", err)
		}
		existingReservation := automation.RunReservation{
			Run:             existing,
			ExistingRunID:   existing.ID,
			ExpectedStatus:  automation.RunScheduled,
			ExpectedAttempt: 1,
			Since:           now.Add(-window),
			Until:           now,
			Window:          window,
			Limit:           1,
			CountedStatuses: statuses,
		}

		start = make(chan struct{})
		outcomes = make(chan outcome, 2)
		for _, db := range []*GlobalDB{first, second} {
			go func() {
				<-start
				result, reserveErr := db.ReserveRun(ctx, existingReservation)
				outcomes <- outcome{result: result, err: reserveErr}
			}()
		}
		close(start)

		reservedCount = 0
		conflictCount := 0
		for range 2 {
			got := <-outcomes
			switch {
			case got.err == nil && got.result.Reserved:
				reservedCount++
			case errors.Is(got.err, automation.ErrRunReservationConflict):
				conflictCount++
			default:
				t.Fatalf("ReserveRun(existing) = (%#v, %v), want one reservation or conflict", got.result, got.err)
			}
		}
		if got, want := reservedCount, 1; got != want {
			t.Fatalf("existing reserved count = %d, want %d", got, want)
		}
		if got, want := conflictCount, 1; got != want {
			t.Fatalf("existing conflict count = %d, want %d", got, want)
		}

		activated, err := first.GetRun(ctx, existing.ID)
		if err != nil {
			t.Fatalf("GetRun(activated) error = %v", err)
		}
		if got, want := activated.Status, automation.RunRunning; got != want {
			t.Fatalf("activated.Status = %q, want %q", got, want)
		}
	})
}

func TestGlobalDBAutomationLatestRunsBatch(t *testing.T) {
	t.Parallel()
	t.Run("Should load fifty latest runs in one indexed query from two thousand runs", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		base := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
		for index := range 200 {
			job := automationJobForTest(
				automation.AutomationScopeGlobal,
				fmt.Sprintf("batch-%03d", index),
				"",
				automation.JobSourceDynamic,
			)
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			for attempt := range 10 {
				run := automationRunForJob(
					job.ID,
					automation.RunCompleted,
					attempt+1,
					base.Add(time.Duration(attempt)*time.Minute),
				)
				if _, err := db.CreateRun(ctx, run); err != nil {
					t.Fatal(err)
				}
			}
		}
		page, err := db.ListJobs(ctx, JobListQuery{ReadScope: automationAllProfiles, Limit: 50})
		if err != nil || len(page.Jobs) != 50 {
			t.Fatalf("page: %#v, %v", page, err)
		}
		ids := make([]string, 0, len(page.Jobs))
		for _, job := range page.Jobs {
			ids = append(ids, job.ID)
		}
		encoded, err := json.Marshal(ids)
		if err != nil {
			t.Fatal(err)
		}
		query, err := automationLatestRunsSQL(automation.RunOwnerJob)
		if err != nil {
			t.Fatal(err)
		}
		executor := &countingAutomationCatalogExecutor{automationCatalogExecutor: db.db}
		latest, err := readLatestAutomationRuns(ctx, executor, query, automation.RunOwnerJob, string(encoded))
		if err != nil || len(latest) != 50 || executor.reads != 1 {
			t.Fatalf("latest count/reads/error = %d/%d/%v", len(latest), executor.reads, err)
		}
		for _, id := range ids {
			if latest[id].Attempt != 10 {
				t.Fatalf("latest attempt for %q = %d", id, latest[id].Attempt)
			}
		}
		plan := automationCatalogQueryPlan(t, db.db, query, string(encoded))
		if !strings.Contains(plan, "idx_automation_runs_job_latest") ||
			strings.Contains(plan, "USE TEMP B-TREE FOR ORDER BY") {
			t.Fatalf("latest run plan must use ordered index: %s", plan)
		}
	})
}

func TestGlobalDBAutomationScheduledClaimContention(t *testing.T) {
	t.Parallel()
	t.Run("Should wait for a competing writer without partially claiming the fire", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		job, err := db.CreateJob(ctx, automationJobForTest(
			automation.AutomationScopeGlobal, "contended-scheduler", "", automation.JobSourceDynamic,
		))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
		claim := automation.SchedulerClaim{
			ProfileID: job.ProfileID, JobID: job.ID, RunID: "run-contended", FireID: "fire-contended",
			ScheduledAt: now, ClaimedAt: now, ScheduleHash: "schedule-v1",
		}
		writer, err := db.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		claimCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		_, claimErr := db.ClaimScheduledRun(claimCtx, claim)
		if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(claimErr, context.DeadlineExceeded) {
			t.Fatalf("contended claim error = %v, want context deadline", claimErr)
		}
		if _, err := db.GetRun(ctx, claim.RunID); !errors.Is(err, automation.ErrRunNotFound) {
			t.Fatalf("cancelled claim persisted a run: %v", err)
		}
		if _, err := db.GetSchedulerState(ctx, job.ID); !errors.Is(err, automation.ErrSchedulerStateNotFound) {
			t.Fatalf("cancelled claim advanced the schedule: %v", err)
		}
		result, err := db.ClaimScheduledRun(ctx, claim)
		if err != nil || result.Run.ID != claim.RunID || result.State.LastFireID != claim.FireID {
			t.Fatalf("claim after writer released = %#v, %v", result, err)
		}
	})
}

func TestGlobalDBAutomationTriggerUpdateContention(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the trigger while waiting for a competing writer", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		trigger, err := db.CreateTrigger(ctx, automationWebhookTriggerForTest(
			automation.AutomationScopeGlobal, "contended-trigger", "", automation.JobSourceDynamic,
		))
		if err != nil {
			t.Fatal(err)
		}
		updated := trigger
		updated.Name = "updated-trigger"
		writer, err := db.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		updateCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		_, updateErr := db.UpdateTrigger(updateCtx, updated)
		if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(updateErr, context.DeadlineExceeded) {
			t.Fatalf("contended update error = %v, want context deadline", updateErr)
		}
		persisted, err := db.GetTrigger(ctx, trigger.ID)
		if err != nil || persisted.Name != trigger.Name {
			t.Fatalf("cancelled update changed trigger: %#v, %v", persisted, err)
		}
		persisted, err = db.UpdateTrigger(ctx, updated)
		if err != nil || persisted.Name != updated.Name {
			t.Fatalf("update after writer released = %#v, %v", persisted, err)
		}
	})
}

func TestGlobalDBAutomationAttributionMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should derive only source evidence and preserve every historical row", func(t *testing.T) {
		t.Parallel()
		stream := MigrationStream()
		entries, err := fs.ReadDir(stream.FS, stream.Dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".sql") && entry.Name() < "00148" {
				names = append(names, entry.Name())
			}
		}
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		previous, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefix(t, names...))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		for _, stmt := range []string{
			`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,prompt,enabled,retry,fire_limit,source,target_kind,loop_inputs,loop_input_mapping,created_at,updated_at) VALUES ('source','00000000000000000000000000','global','source','general','test',1,'{}','{}','dynamic','agent','{}','{}','2026-10-21T00:00:00Z','2026-10-21T00:00:00Z')`,
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('ws-source','/source','Source','2026-10-21T00:00:00Z','2026-10-21T00:00:00Z')`,
			`INSERT INTO automation_jobs(id,profile_id,scope,workspace_id,name,agent_name,prompt,enabled,retry,fire_limit,source,target_kind,loop_inputs,loop_input_mapping,created_at,updated_at) VALUES ('project-source','00000000000000000000000000','workspace','ws-source','project-source','general','test',1,'{}','{}','dynamic','agent','{}','{}','2026-10-21T00:00:00Z','2026-10-21T00:00:00Z')`,
			`INSERT INTO automation_runs(id,job_id,status) VALUES ('known','source','scheduled'),('orphan','deleted','scheduled'),('project','project-source','scheduled')`,
		} {
			if _, err := previous.ExecContext(ctx, stmt); err != nil {
				t.Fatal(err)
			}
		}
		if err := previous.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		known, err := db.GetRun(ctx, "known")
		if err != nil {
			t.Fatal(err)
		}
		if known.WorkspaceID == nil || *known.WorkspaceID != "" || known.Attribution != "derived" {
			t.Fatalf("known = %#v", known)
		}
		project, err := db.GetRun(ctx, "project")
		if err != nil {
			t.Fatal(err)
		}
		if project.WorkspaceID == nil || *project.WorkspaceID != "ws-source" || project.Attribution != "derived" {
			t.Fatalf("project attribution = %#v", project)
		}
		orphan, err := db.GetRun(ctx, "orphan")
		if err != nil {
			t.Fatal(err)
		}
		if orphan.WorkspaceID != nil || orphan.Attribution != "unknown" {
			t.Fatalf("orphan = %#v", orphan)
		}
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}
