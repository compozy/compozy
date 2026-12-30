//go:build integration

package automation

import (
	"context"
	"errors"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/jonboulle/clockwork"
)

func TestManagerIntegrationAcceptedSuggestionDispatchesThroughScheduler(t *testing.T) {
	t.Parallel()

	h := newManagerResourceHarness(t)
	fakeClock := clockwork.NewFakeClockAt(time.Date(2026, 7, 20, 7, 59, 0, 0, time.UTC))
	manager := h.newManager(
		t,
		integrationAutomationConfig(),
		WithResourceDefinitions(h.jobStore, h.triggerStore, h.actor, nil),
		WithManagerNow(fakeClock.Now),
		WithDispatcherOptions(WithDispatcherNow(fakeClock.Now)),
		WithSchedulerOptions(WithSchedulerClock(fakeClock)),
	)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	suggestions, err := manager.ListSuggestions(
		h.ctx,
		storepkg.ReadScope{ProfileID: storepkg.DefaultProfileID},
		h.workspace.ID,
		SuggestionStatusPending,
	)
	if err != nil {
		t.Fatalf("manager.ListSuggestions() error = %v", err)
	}
	var daily Suggestion
	for _, suggestion := range suggestions {
		if suggestion.Payload.Name == "Daily workspace briefing" {
			daily = suggestion
			break
		}
	}
	if daily.ID == "" {
		t.Fatalf("manager.ListSuggestions() = %#v, want daily workspace briefing", suggestions)
	}
	accepted, err := manager.AcceptSuggestion(
		h.ctx,
		daily.ProfileID,
		h.workspace.ID,
		daily.ID,
		SuggestionAcceptanceOptions{},
	)
	if err != nil {
		t.Fatalf("manager.AcceptSuggestion() error = %v", err)
	}
	if got, want := accepted.Job.ID, suggestionJobID(daily.ProfileID, daily.WorkspaceID, daily.DedupKey); got != want {
		t.Fatalf("accepted Job ID = %q, want %q", got, want)
	}
	state, err := manager.schedulerSnapshot().State(accepted.Job.ID)
	if err != nil {
		t.Fatalf("scheduler.State() error = %v", err)
	}
	wantNextRun := time.Date(2026, 7, 20, 8, 0, 0, 0, time.UTC)
	if state.NextRun == nil || !state.NextRun.Equal(wantNextRun) {
		t.Fatalf("scheduler.State().NextRun = %v, want %v", state.NextRun, wantNextRun)
	}

	waitForTimers(t, fakeClock, 1)
	fakeClock.Advance(time.Minute)
	waitUntil(t, 2*time.Second, 25*time.Millisecond, func() bool {
		runs, listErr := h.db.ListRuns(h.ctx, RunQuery{
			ReadScope: storepkg.ReadScope{ProfileID: accepted.Job.ProfileID},
			JobID:     accepted.Job.ID,
		})
		if listErr != nil {
			t.Fatalf("ListRuns() error = %v", listErr)
		}
		return len(runs) == 1 && runs[0].Status == RunCompleted
	})
	runs, err := h.db.ListRuns(h.ctx, RunQuery{
		ReadScope: storepkg.ReadScope{ProfileID: accepted.Job.ProfileID},
		JobID:     accepted.Job.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if got, want := runs[0].Status, RunCompleted; got != want {
		t.Fatalf("ListRuns()[0].Status = %q, want %q; run = %#v", got, want, runs[0])
	}
	detail, err := h.db.GetRun(h.ctx, runs[0].ID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got, want := detail.ProfileID, accepted.Job.ProfileID; got != want {
		t.Fatalf("GetRun().ProfileID = %q, want %q", got, want)
	}
	if got := len(h.sessions.creator.promptCalls()); got != 1 {
		t.Fatalf("len(Prompt calls) = %d, want 1", got)
	}
}

func TestManagerIntegrationRetiredTaskTargetIsRejectedOnCreate(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, integrationAutomationConfig())
	if err := manager.Start(h.ctx); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("manager.Shutdown() error = %v", err)
		}
	})

	_, err := manager.CreateJob(h.ctx, Job{
		Scope:       AutomationScopeWorkspace,
		Name:        "retired-task-backed",
		WorkspaceID: h.workspace.ID,
		Schedule: &ScheduleSpec{
			Mode:     ScheduleModeEvery,
			Interval: "1h",
		},
		Task: &JobTaskConfig{
			Title:       "Retired automation task",
			Description: "Task targets are retired.",
		},
		Enabled:   true,
		Retry:     DefaultRetryConfig(),
		FireLimit: DefaultFireLimitConfig(),
	})
	if !errors.Is(err, ErrAutomationTargetRetired) {
		t.Fatalf("manager.CreateJob(job.task) error = %v, want ErrAutomationTargetRetired", err)
	}
}

func TestManagerIntegrationManualTriggerSurvivesCallerCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should survive caller cancellation after prompt starts", func(t *testing.T) {
		t.Parallel()

		promptStarted := make(chan struct{}, 1)
		promptRelease := make(chan struct{})

		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(sessionAttemptPlan{
			sessionID:     "sess-trigger-cancel",
			promptStarted: promptStarted,
			promptRelease: promptRelease,
		})

		manager := h.newManager(t, integrationAutomationConfig())
		if err := manager.Start(h.ctx); err != nil {
			t.Fatalf("manager.Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("manager.Shutdown() error = %v", err)
			}
		})

		job, err := manager.CreateJob(h.ctx, Job{
			Scope:       AutomationScopeWorkspace,
			Name:        "manual-trigger-cancel",
			AgentName:   "researcher",
			WorkspaceID: h.workspace.ID,
			Prompt:      "Run the accepted automation.",
			Schedule: &ScheduleSpec{
				Mode:     ScheduleModeEvery,
				Interval: "1h",
			},
			Enabled:   true,
			Retry:     DefaultRetryConfig(),
			FireLimit: DefaultFireLimitConfig(),
		})
		if err != nil {
			t.Fatalf("manager.CreateJob() error = %v", err)
		}

		triggerCtx, cancel := context.WithCancel(h.ctx)
		runCh := make(chan Run, 1)
		errCh := make(chan error, 1)
		go func() {
			run, triggerErr := manager.TriggerJob(triggerCtx, job.ID)
			runCh <- run
			errCh <- triggerErr
		}()

		select {
		case <-promptStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("automation session did not reach Prompt() in time")
		}

		runs, err := h.db.ListRuns(h.ctx, RunQuery{
			ReadScope: storepkg.ReadScope{ProfileID: job.ProfileID},
			JobID:     job.ID,
		})
		if err != nil {
			t.Fatalf("ListRuns() error = %v", err)
		}
		if got, want := len(runs), 1; got != want {
			t.Fatalf("len(runs) = %d, want %d", got, want)
		}
		if got, want := runs[0].Status, RunRunning; got != want {
			t.Fatalf("runs[0].Status = %q, want %q", got, want)
		}

		cancel()
		close(promptRelease)

		var completedRun Run
		select {
		case completedRun = <-runCh:
		case <-time.After(2 * time.Second):
			t.Fatal("manager.TriggerJob() did not return after prompt release")
		}
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("manager.TriggerJob() error = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("manager.TriggerJob() error channel did not return")
		}
		if got, want := completedRun.Status, RunCompleted; got != want {
			t.Fatalf("completedRun.Status = %q, want %q", got, want)
		}
	})
}

func TestManagerIntegrationManualTriggerHonorsCallerDeadline(t *testing.T) {
	t.Parallel()

	t.Run("Should stop manual trigger when caller deadline expires", func(t *testing.T) {
		t.Parallel()

		promptStarted := make(chan struct{}, 1)
		promptRelease := make(chan struct{})

		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(sessionAttemptPlan{
			sessionID:     "sess-trigger-deadline",
			promptStarted: promptStarted,
			promptRelease: promptRelease,
		})

		manager := h.newManager(t, integrationAutomationConfig())
		if err := manager.Start(h.ctx); err != nil {
			t.Fatalf("manager.Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("manager.Shutdown() error = %v", err)
			}
		})

		job, err := manager.CreateJob(h.ctx, Job{
			Scope:       AutomationScopeWorkspace,
			Name:        "manual-trigger-deadline",
			AgentName:   "researcher",
			WorkspaceID: h.workspace.ID,
			Prompt:      "Run until the deadline expires.",
			Schedule: &ScheduleSpec{
				Mode:     ScheduleModeEvery,
				Interval: "1h",
			},
			Enabled:   true,
			Retry:     DefaultRetryConfig(),
			FireLimit: DefaultFireLimitConfig(),
		})
		if err != nil {
			t.Fatalf("manager.CreateJob() error = %v", err)
		}

		triggerCtx, cancel := context.WithTimeout(h.ctx, 100*time.Millisecond)
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			_, triggerErr := manager.TriggerJob(triggerCtx, job.ID)
			errCh <- triggerErr
		}()

		select {
		case <-promptStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("automation session did not reach Prompt() in time")
		}

		select {
		case err := <-errCh:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("manager.TriggerJob() error = %v, want context deadline exceeded", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("manager.TriggerJob() did not return after caller deadline")
		}

		close(promptRelease)
	})
}

func integrationAutomationConfig() compozyconfig.AutomationConfig {
	return compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Suggestions: compozyconfig.AutomationSuggestionsConfig{
			PendingCap: DefaultSuggestionPendingCap,
		},
	}
}

// IT-018 exercises confirmation, the resource kernel and recovery on a fresh manager.
func TestManagerIntegrationRoutineSuggestion(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the edited day after restart and suppress dismissed routines", func(t *testing.T) {
		t.Parallel()
		h := newManagerResourceHarness(t)
		profile := storepkg.DefaultProfileID
		scope := storepkg.ReadScope{ProfileID: profile}
		ctx := workspaceaccess.WithOrigin(h.ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman})
		now := time.Now().UTC()
		input := RoutineInput{
			ProfileID:   profile,
			WorkspaceID: h.workspace.ID,
			InstanceID:  "instance",
			AgentName:   "coder",
			Now:         now,
			Store:       h.db,
			Runner:      &routineFixtureRunner{answer: routineFixtureAnswer},
		}
		for i, id := range []string{"a", "b"} {
			input.Messages = append(
				input.Messages,
				RoutineMessage{
					ProfileID:   profile,
					WorkspaceID: h.workspace.ID,
					SessionID:   id,
					MessageID:   "request-" + id,
					Text:        "Prepare the weekly project report.",
					OccurredAt:  now.Add(-time.Duration(i) * 7 * 24 * time.Hour),
				},
			)
		}
		emit := func(want int) {
			t.Helper()
			got, err := SuggestRoutines(ctx, input)
			if err != nil || got != want {
				t.Fatalf("created %d routines, want %d: %v", got, want, err)
			}
		}
		pending := func() Suggestion {
			t.Helper()
			rows, err := h.db.ListSuggestions(ctx, scope, h.workspace.ID, SuggestionStatusPending)
			if err != nil || len(rows) != 1 {
				t.Fatalf("pending = %+v, %v", rows, err)
			}
			return rows[0]
		}
		emit(1)
		s := pending()
		if len(s.Evidence) != 2 || s.Evidence[0].MessageID != "request-a" || s.Evidence[1].MessageID != "request-b" ||
			s.Payload.DeliveryMode != DeliveryModeAct {
			t.Fatalf("proposal = %+v", s)
		}
		m := h.newResourceManager(t)
		if err := m.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if m != nil {
				if err := m.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			}
		}()
		edit := cloneJob(s.Payload)
		edit.Schedule.Expr = "0 9 * * 3"
		accepted, err := m.AcceptSuggestion(
			ctx,
			profile,
			h.workspace.ID,
			s.ID,
			SuggestionAcceptanceOptions{Operator: true, Job: &edit},
		)
		if err != nil {
			t.Fatal(err)
		}
		assertJob := func() {
			t.Helper()
			page, err := m.ListJobs(
				ctx,
				JobListQuery{ReadScope: scope, Scope: AutomationScopeWorkspace, WorkspaceID: h.workspace.ID},
			)
			if err != nil || len(page.Jobs) != 1 || page.Jobs[0].ID != accepted.Job.ID ||
				page.Jobs[0].Schedule.Expr != edit.Schedule.Expr ||
				page.Jobs[0].AuthoredBy != "operator" {
				t.Fatalf("scheduled jobs = %+v, %v", page.Jobs, err)
			}
		}
		assertJob()
		for i := range input.Messages {
			input.Messages[i].Text = "Review the weekly application error logs."
		}
		emit(1)
		dismissed := pending()
		if _, err := m.DismissSuggestion(ctx, profile, h.workspace.ID, dismissed.ID); err != nil {
			t.Fatal(err)
		}
		if err := m.Shutdown(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
		m = nil
		restarted := h.newResourceManager(t)
		if err := restarted.Start(h.ctx); err != nil {
			t.Fatal(err)
		}
		m = restarted
		assertJob()
		emit(0)
		rows, err := h.db.ListSuggestions(ctx, scope, h.workspace.ID, SuggestionStatusPending)
		if err != nil || len(rows) != 0 {
			t.Fatalf("dismissed proposal returned: %+v, %v", rows, err)
		}
	})
}
