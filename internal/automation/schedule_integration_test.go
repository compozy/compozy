//go:build integration

package automation

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/jonboulle/clockwork"
)

func TestSchedulerIntegrationFastScheduleDispatchesThroughDispatcher(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	creator := newRecordingSessionCreator()
	dispatcher := newTestDispatcher(t, creator, db)
	scheduler := newTestScheduler(t, dispatcher)

	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "integration-schedule", ""))
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	job.Schedule = &ScheduleSpec{
		Mode:     ScheduleModeEvery,
		Interval: "1s",
	}

	if _, err := scheduler.Register(ctx, job); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if err := scheduler.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	waitUntil(t, 4*time.Second, 25*time.Millisecond, func() bool {
		runs, err := db.ListRuns(ctx, RunQuery{
			ReadScope: store.ReadScope{ProfileID: job.ProfileID},
			JobID:     job.ID,
		})
		if err != nil {
			t.Fatalf("ListRuns() error = %v", err)
		}
		return len(runs) > 0 && runs[0].Status == RunCompleted
	})

	runs, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		JobID:     job.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if len(runs) == 0 {
		t.Fatal("ListRuns() = 0 runs, want at least one")
	}
	if runs[0].WorkspaceID == nil || *runs[0].WorkspaceID != job.WorkspaceID || runs[0].Attribution != "recorded" {
		t.Fatalf("scheduled source attribution = %#v", runs[0])
	}
	if got, want := runs[0].Status, RunCompleted; got != want {
		t.Fatalf("runs[0].Status = %q, want %q", got, want)
	}
	if got := len(creator.createCalls()); got == 0 {
		t.Fatal("Create() call count = 0, want at least one")
	}
}

func TestSchedulerIntegrationShutdownCancelsInflightDispatch(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)

	promptStarted := make(chan struct{}, 1)
	promptRelease := make(chan struct{})
	creator := newRecordingSessionCreator(sessionAttemptPlan{
		promptStarted: promptStarted,
		promptRelease: promptRelease,
	})
	dispatcher := newTestDispatcher(t, creator, db)
	scheduler := newTestScheduler(t, dispatcher)

	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "integration-shutdown", ""))
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	job.Schedule = &ScheduleSpec{
		Mode:     ScheduleModeEvery,
		Interval: "1s",
	}

	if _, err := scheduler.Register(ctx, job); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if err := scheduler.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	select {
	case <-promptStarted:
	case <-time.After(4 * time.Second):
		t.Fatal("scheduled dispatch did not reach Prompt() in time")
	}

	stopCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := scheduler.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	waitUntil(t, 4*time.Second, 25*time.Millisecond, func() bool {
		runs, err := db.ListRuns(ctx, RunQuery{
			ReadScope: store.ReadScope{ProfileID: job.ProfileID},
			JobID:     job.ID,
		})
		if err != nil {
			t.Fatalf("ListRuns() error = %v", err)
		}
		return len(runs) > 0 && runs[0].Status == RunCancelled
	})

	runs, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		JobID:     job.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if len(runs) == 0 {
		t.Fatal("ListRuns() = 0 runs, want at least one")
	}
	if got, want := runs[0].Status, RunCancelled; got != want {
		t.Fatalf("runs[0].Status = %q, want %q", got, want)
	}
	if runs[0].StartedAt == nil {
		t.Fatal("runs[0].StartedAt = nil, want populated")
	}
	if runs[0].EndedAt == nil {
		t.Fatal("runs[0].EndedAt = nil, want populated")
	}
}

func TestSchedulerIntegrationRestartDowntimeRunsCatchUpExactlyOnce(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dbPath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
	db, err := globaldb.OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := db.Close(context.Background()); closeErr != nil {
			t.Fatalf("Close() error = %v", closeErr)
		}
	})

	baseTime := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	fakeClock := clockwork.NewFakeClockAt(baseTime)
	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "restart-catch-up", ""))
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	job.Schedule = &ScheduleSpec{
		Mode:                ScheduleModeEvery,
		Interval:            "1m",
		CatchUpPolicy:       SchedulerCatchUpPolicyRunOnce,
		MisfireGraceSeconds: 10 * 60,
	}
	job, err = db.UpdateJob(ctx, job)
	if err != nil {
		t.Fatalf("UpdateJob() error = %v", err)
	}
	if _, err := db.SaveSchedulerState(ctx, SchedulerState{
		JobID:               job.ID,
		NextRunAt:           new(baseTime.Add(time.Minute)),
		ScheduleHash:        scheduleHash(job.Schedule),
		CatchUpPolicy:       SchedulerCatchUpPolicyRunOnce,
		MisfireGraceSeconds: 10 * 60,
		UpdatedAt:           baseTime,
	}); err != nil {
		t.Fatalf("SaveSchedulerState() error = %v", err)
	}

	fakeClock.Advance(5 * time.Minute)
	dispatcher := newStubScheduleDispatcher()
	scheduler := newTestScheduler(
		t,
		dispatcher,
		WithSchedulerClock(fakeClock),
		WithSchedulerStore(db),
	)
	if _, err := scheduler.Register(ctx, job); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pending, err := db.GetSchedulerState(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pending.NextRunAt == nil || !pending.NextRunAt.Equal(fakeClock.Now()) ||
		pending.LastScheduledAt != nil || pending.LastFireID != "" {
		t.Fatalf("catch-up must remain pending until the claim: %+v", pending)
	}
	if err := scheduler.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	dispatcher.waitForDispatchCount(t, 1, 2*time.Second)
	dispatcher.waitForCompletionCount(t, 1, 2*time.Second)
	dispatcher.assertDispatchCount(t, 1)

	runs, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		JobID:     job.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if got, want := len(runs), 1; got != want {
		t.Fatalf("len(ListRuns()) = %d, want %d", got, want)
	}
	if runs[0].ScheduledAt == nil || !runs[0].ScheduledAt.Equal(fakeClock.Now()) ||
		runs[0].FireID != scheduledFireID(job.ID, fakeClock.Now()) {
		t.Fatalf("expected one claim for the latest missed fire, got %+v", runs[0])
	}
}

func TestSchedulerIntegrationHostSleepCatchUp(t *testing.T) {
	for _, mode := range []ScheduleMode{ScheduleModeEvery, ScheduleModeCron} {
		for _, grace := range []int{0, 600} {
			for _, policy := range []SchedulerCatchUpPolicy{
				SchedulerCatchUpPolicySkipMissed, SchedulerCatchUpPolicyCoalesce,
				SchedulerCatchUpPolicyRunOnce, SchedulerCatchUpPolicyReplay,
			} {
				name := fmt.Sprintf("Should honor %s after host sleep for %s with grace %ds", policy, mode, grace)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					ctx := testutil.Context(t)
					db := openAutomationIntegrationDB(t, ctx)
					base := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
					clock := clockwork.NewFakeClockAt(base)
					var plans []sessionAttemptPlan
					if policy == SchedulerCatchUpPolicyReplay {
						for i := range 5 {
							plans = append(plans, sessionAttemptPlan{sessionID: fmt.Sprintf("missed-%d", i+1)})
						}
					}
					creator := newRecordingSessionCreator(plans...)
					dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(clock.Now))
					scheduler := newTestScheduler(t, dispatcher, WithSchedulerClock(clock), WithSchedulerStore(db))
					job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "host-sleep", ""))
					if err != nil {
						t.Fatal(err)
					}
					job.Schedule = &ScheduleSpec{Mode: mode, CatchUpPolicy: policy, MisfireGraceSeconds: grace}
					if mode == ScheduleModeEvery {
						job.Schedule.Interval = "1m"
					} else {
						job.Schedule.Expr = "* * * * *"
					}
					if _, err := scheduler.Register(ctx, job); err != nil {
						t.Fatal(err)
					}
					if err := scheduler.Start(ctx); err != nil {
						t.Fatal(err)
					}
					waitForTimers(t, clock, 1)
					clock.Advance(5*time.Minute + 30*time.Second)
					next := base.Add(6 * time.Minute)
					waitUntil(t, 5*time.Second, 10*time.Millisecond, func() bool {
						states := scheduler.States()
						return len(states) == 1 && states[0].NextRun != nil && states[0].NextRun.Equal(next)
					})
					runs, err := db.ListRuns(
						ctx,
						RunQuery{ReadScope: store.ReadScope{ProfileID: job.ProfileID}, JobID: job.ID},
					)
					if err != nil {
						t.Fatal(err)
					}
					want := 1
					if policy == SchedulerCatchUpPolicyReplay {
						want = 5
					}
					if len(runs) != want {
						t.Fatalf("runs = %d, want %d", len(runs), want)
					}
					for _, run := range runs {
						if policy == SchedulerCatchUpPolicyReplay {
							if run.ScheduledAt == nil {
								t.Fatal("replayed run has no scheduled instant")
							}
							ordinal := int(run.ScheduledAt.Sub(base) / time.Minute)
							if ordinal < 1 || ordinal > 5 || run.SessionID != fmt.Sprintf("missed-%d", ordinal) {
								t.Fatalf("replay order: scheduled_at=%v session=%s", run.ScheduledAt, run.SessionID)
							}
						}
						if policy == SchedulerCatchUpPolicySkipMissed && grace == 0 {
							if run.Status != RunCancelled ||
								run.Metadata[SchedulerSkipReasonMetadataKey] != string(
									SchedulerSkipReasonGraceExceeded,
								) {
								t.Fatalf("skipped run = %#v", run)
							}
						} else if run.Status != RunCompleted {
							t.Fatalf("run status = %s", run.Status)
						}
					}
					wantCreates := want
					if policy == SchedulerCatchUpPolicySkipMissed && grace == 0 {
						wantCreates = 0
					}
					if got := len(creator.createCalls()); got != wantCreates {
						t.Fatalf("sessions = %d, want %d", got, wantCreates)
					}
					if policy == SchedulerCatchUpPolicyCoalesce || policy == SchedulerCatchUpPolicyRunOnce ||
						(policy == SchedulerCatchUpPolicySkipMissed && grace > 0) {
						if runs[0].ScheduledAt == nil || !runs[0].ScheduledAt.Equal(base.Add(5*time.Minute)) {
							t.Fatalf("scheduled at = %v, want latest missed instant", runs[0].ScheduledAt)
						}
					}
					waitForTimers(t, clock, 1)
					clock.Advance(30 * time.Second)
					waitUntil(t, 5*time.Second, 10*time.Millisecond, func() bool {
						states := scheduler.States()
						return len(states) == 1 && states[0].NextRun != nil &&
							states[0].NextRun.Equal(base.Add(7*time.Minute))
					})
					if got := len(creator.createCalls()); got != wantCreates+1 {
						t.Fatalf("sessions after next tick = %d, want %d", got, wantCreates+1)
					}
				})
			}
		}
	}
}

func waitUntil(t *testing.T, timeout time.Duration, interval time.Duration, fn func() bool) {
	t.Helper()

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if fn() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("condition not met within %s", timeout)
		case <-ticker.C:
		}
	}
}

// Invariant: a cron's durable cursor follows explicit zone changes while upgrades preserve pending work.
func TestSchedulerIntegrationTimezoneReconciliation(t *testing.T) {
	t.Parallel()
	t.Run("Should retain an unstarted legacy reservation when adopting the zone identity", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openAutomationIntegrationDB(t, ctx)
		now := time.Date(2026, 10, 22, 8, 0, 0, 0, time.UTC)
		job := testJob(AutomationScopeGlobal, "legacy-reservation", "")
		job.Schedule = &ScheduleSpec{Mode: ScheduleModeCron, Expr: "30 8 * * *"}
		job, err := db.CreateJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		fireAt := now.Add(-23*time.Hour - 30*time.Minute)
		claim := SchedulerClaim{
			ProfileID:     job.ProfileID,
			JobID:         job.ID,
			RunID:         scheduledRunID(job.ID, fireAt),
			FireID:        scheduledFireID(job.ID, fireAt),
			ScheduledAt:   fireAt,
			ClaimedAt:     fireAt,
			NextRunAt:     new(now.Add(30 * time.Minute)),
			ScheduleHash:  scheduleHash(job.Schedule),
			CatchUpPolicy: SchedulerCatchUpPolicySkipMissed,
		}
		if _, err := db.ClaimScheduledRun(ctx, claim); err != nil {
			t.Fatal(err)
		}
		scheduler := newTestScheduler(
			t,
			newStubScheduleDispatcher(),
			WithSchedulerStore(db),
			WithSchedulerClock(clockwork.NewFakeClockAt(now)),
		)
		if _, err := scheduler.Register(ctx, job); err != nil {
			t.Fatal(err)
		}
		run, err := db.GetRun(ctx, claim.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != RunScheduled || run.FireID != claim.FireID {
			t.Fatalf("legacy reservation changed on identity upgrade: %+v", run)
		}
		state, err := db.GetSchedulerState(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.LastFireID != claim.FireID || state.LastScheduledAt == nil || !state.LastScheduledAt.Equal(fireAt) {
			t.Fatalf("last fire changed on identity upgrade: %+v", state)
		}
	})
	for _, tc := range []struct {
		name       string
		zone       string
		legacy     bool
		overdue    bool
		wantHour   int
		mode       ScheduleMode
		skipMissed bool
	}{
		{name: "Should move an existing cron to the new zone", zone: "America/Sao_Paulo", wantHour: 11},
		{name: "Should preserve the cursor with the same zone", zone: "UTC", wantHour: 8},
		{name: "Should adopt a legacy cursor without moving it", zone: "UTC", legacy: true, wantHour: 8},
		{name: "Should retain legacy catch-up work", zone: "UTC", legacy: true, overdue: true, wantHour: 8},
		{name: "Should retain legacy skip-missed policy", zone: "UTC", legacy: true, overdue: true, skipMissed: true, wantHour: 8},
		{name: "Should preserve interval timing on a zone change", zone: "America/Sao_Paulo", mode: ScheduleModeEvery, wantHour: 8},
		{name: "Should preserve absolute timing on a zone change", zone: "America/Sao_Paulo", mode: ScheduleModeAt, wantHour: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openAutomationIntegrationDB(t, ctx)
			base := time.Date(2026, 10, 22, 8, 0, 0, 0, time.UTC)
			clock := clockwork.NewFakeClockAt(base)
			job := testJob(AutomationScopeGlobal, "timezone-reconcile", "")
			job.Schedule = &ScheduleSpec{
				Mode:          ScheduleModeCron,
				Expr:          "30 8 * * *",
				CatchUpPolicy: SchedulerCatchUpPolicyReplay,
			}
			if tc.skipMissed {
				job.Schedule.CatchUpPolicy = SchedulerCatchUpPolicySkipMissed
			}
			if tc.mode == ScheduleModeEvery {
				job.Schedule = &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "30m"}
			}
			if tc.mode == ScheduleModeAt {
				job.Schedule = &ScheduleSpec{
					Mode: ScheduleModeAt,
					Time: base.Add(30 * time.Minute).Format(time.RFC3339),
				}
			}
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			first := newTestScheduler(t, newStubScheduleDispatcher(), WithSchedulerStore(db), WithSchedulerClock(clock))
			if _, err := first.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
			if err := first.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			before, err := db.GetSchedulerState(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.legacy {
				before.ScheduleHash = scheduleHash(job.Schedule)
				if _, err := db.SaveSchedulerState(ctx, before); err != nil {
					t.Fatal(err)
				}
			}
			if tc.overdue {
				clock.Advance(31 * time.Minute)
			}
			zone, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			restarted := newTestScheduler(
				t,
				newStubScheduleDispatcher(),
				WithSchedulerStore(db),
				WithSchedulerClock(clock),
				WithSchedulerLocation(zone),
			)
			state, err := restarted.Register(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			want := time.Date(2026, 10, 22, tc.wantHour, 30, 0, 0, time.UTC)
			if tc.skipMissed {
				want = want.Add(24 * time.Hour)
			}
			if state.NextRun == nil || !state.NextRun.Equal(want) {
				t.Fatalf("next run = %v, want %s", state.NextRun, want)
			}
			if tc.legacy && !tc.overdue {
				if err := restarted.Stop(ctx); err != nil {
					t.Fatal(err)
				}
				changedZone, err := time.LoadLocation("America/Sao_Paulo")
				if err != nil {
					t.Fatal(err)
				}
				changed := newTestScheduler(
					t,
					newStubScheduleDispatcher(),
					WithSchedulerStore(db),
					WithSchedulerClock(clock),
					WithSchedulerLocation(changedZone),
				)
				state, err := changed.Register(ctx, job)
				if err != nil {
					t.Fatal(err)
				}
				want = want.Add(3 * time.Hour)
				if state.NextRun == nil || !state.NextRun.Equal(want) {
					t.Fatalf("post-upgrade zone edit next run = %v, want %s", state.NextRun, want)
				}
			}
		})
	}
}

// Invariant: a busy gate retains the original fire across restart or retires it
// on schedule replacement. Owner: durable automation scheduler integration suite.
func TestSchedulerIntegrationDeferredFire(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{
		"one-shot restart", "recurring restart", "schedule replacement", "past replacement", "gate release",
		"draining restart", "cancelled restart", "deadline restart", "recurring draining restart",
		"cron zone restart", "legacy cron restart", "starting restart",
	} {
		t.Run("Should preserve fire ownership on "+scenario, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			db, err := globaldb.OpenGlobalDB(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			base := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
			clock := clockwork.NewFakeClockAt(base)
			started, release := make(chan struct{}, 1), make(chan struct{})
			admissionErr := map[string]error{
				"starting restart": admission.ErrStarting,
				"draining restart": admission.ErrDraining, "cancelled restart": context.Canceled,
				"deadline restart": context.DeadlineExceeded, "recurring draining restart": admission.ErrDraining,
			}[scenario]
			creator := newRecordingSessionCreator(
				sessionAttemptPlan{promptStarted: started, promptRelease: release},
				sessionAttemptPlan{createErr: admissionErr},
			)
			dispatcher := newTestDispatcher(
				t,
				creator,
				db,
				WithDispatcherMaxConcurrent(1),
				WithDispatcherNow(clock.Now),
			)
			blocker, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "capacity-holder", ""))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := dispatcher.Dispatch(ctx, DispatchRequest{Kind: DispatchKindSchedule, Job: &blocker})
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			job := testJob(AutomationScopeGlobal, "deferred-job", "")
			fireAt := base.Add(time.Minute)
			job.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: fireAt.Format(time.RFC3339)}
			if scenario == "recurring restart" || scenario == "recurring draining restart" {
				job.Schedule = &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1m"}
			}
			if scenario == "cron zone restart" || scenario == "legacy cron restart" {
				job.Schedule = &ScheduleSpec{Mode: ScheduleModeCron, Expr: "1 12 * * *"}
			}
			job, err = db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			scheduler := newTestScheduler(t, dispatcher, WithSchedulerStore(db), WithSchedulerClock(clock))
			if _, err := scheduler.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Minute)
			if err := scheduler.executeScheduledJob(ctx, job.ID); err != nil {
				t.Fatal(err)
			}
			deferred, err := db.GetSchedulerState(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if deferred.DeferredUntil == nil || deferred.LastScheduledAt == nil ||
				!deferred.LastScheduledAt.Equal(fireAt) {
				t.Fatalf("missing durable deferral: %+v", deferred)
			}
			if scenario == "legacy cron restart" {
				// Model the durable hash written by the previous release before upgrading the scheduler.
				deferred.ScheduleHash = scheduleHash(job.Schedule)
				if _, err := db.SaveSchedulerState(ctx, deferred); err != nil {
					t.Fatal(err)
				}
			}
			originalID := scheduledRunID(job.ID, fireAt)
			if scenario == "schedule replacement" || scenario == "past replacement" {
				job.Schedule = &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1h"}
				if scenario == "past replacement" {
					job.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: base.Format(time.RFC3339)}
				}
				if _, err := scheduler.Update(ctx, job); err != nil {
					t.Fatal(err)
				}
				run, err := db.GetRun(ctx, originalID)
				if err != nil {
					t.Fatal(err)
				}
				if run.Status != RunCancelled {
					t.Fatalf("superseded status = %s", run.Status)
				}
				_, err = db.SetScheduledDeferral(
					ctx,
					SchedulerClaim{JobID: job.ID, FireID: deferred.LastFireID, ScheduleHash: deferred.ScheduleHash},
					deferred.DeferredUntil,
				)
				if !errors.Is(err, ErrScheduledFireAlreadyClaimed) {
					t.Fatalf("stale deferral error = %v", err)
				}
			}
			if scenario == "gate release" {
				if err := scheduler.Start(ctx); err != nil {
					t.Fatal(err)
				}
				waitForTimers(t, clock, 1)
			}
			close(release)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if scenario == "schedule replacement" || scenario == "past replacement" {
				return
			}
			if admissionErr != nil {
				if err := scheduler.executeScheduledJob(ctx, job.ID); err != nil {
					t.Fatal(err)
				}
				run, err := db.GetRun(ctx, originalID)
				if err != nil {
					t.Fatal(err)
				}
				if run.Status != RunScheduled || run.EndedAt != nil || run.Error != "" || run.SessionID != "" {
					t.Fatalf("unstarted fire was consumed by admission failure: %+v", run)
				}
				if err := scheduler.Start(ctx); err != nil {
					t.Fatal(err)
				}
				waitForTimers(t, clock, 1)
				if got := len(creator.createCalls()); got != 2 {
					t.Fatalf("admission retry bypassed deferred timer: create calls = %d", got)
				}
			}
			if scenario != "gate release" {
				if err := scheduler.Stop(ctx); err != nil {
					t.Fatal(err)
				}
				if err := db.Close(ctx); err != nil {
					t.Fatal(err)
				}
				db, err = globaldb.OpenGlobalDB(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				clock = clockwork.NewFakeClockAt(fireAt.Add(10 * time.Minute))
				manager := &Manager{store: db, now: clock.Now, logger: slog.Default()}
				if err := manager.reconcileRuns(ctx); err != nil {
					t.Fatal(err)
				}
				preserved, err := db.GetRun(ctx, originalID)
				if err != nil || preserved.Status != RunScheduled {
					t.Fatalf("restart changed the deferred fire: %+v, %v", preserved, err)
				}
				dispatcher = newTestDispatcher(t, newRecordingSessionCreator(), db, WithDispatcherNow(clock.Now))
				location := time.UTC
				if scenario == "cron zone restart" {
					location, err = time.LoadLocation("America/Sao_Paulo")
					if err != nil {
						t.Fatal(err)
					}
				}
				scheduler = newTestScheduler(
					t,
					dispatcher,
					WithSchedulerStore(db),
					WithSchedulerClock(clock),
					WithSchedulerLocation(location),
				)
				state, err := scheduler.Register(ctx, job)
				if err != nil {
					t.Fatal(err)
				}
				if !state.Registered {
					t.Fatal("deferred fire was discarded on restart")
				}
				if err := scheduler.Start(ctx); err != nil {
					t.Fatal(err)
				}
			}
			waitUntil(t, 3*time.Second, 10*time.Millisecond, func() bool {
				run, err := db.GetRun(ctx, originalID)
				return err == nil && run.Status == RunCompleted
			})
			if err := scheduler.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			runs, err := db.ListRuns(ctx, RunQuery{ReadScope: store.ReadScope{ProfileID: job.ProfileID}, JobID: job.ID})
			if err != nil {
				t.Fatal(err)
			}
			completions := 0
			for _, run := range runs {
				if run.Status == RunCompleted {
					completions++
					if run.ID != originalID {
						t.Fatalf("replacement fire ran: %s", run.ID)
					}
				}
			}
			if completions != 1 {
				t.Fatalf("completed fires = %d", completions)
			}
			state, err := db.GetSchedulerState(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if state.DeferredUntil != nil {
				t.Fatal("completed fire remains deferred")
			}
			if scenario == "cron zone restart" {
				wantNext := time.Date(2026, 4, 10, 15, 1, 0, 0, time.UTC)
				if state.NextRunAt == nil || !state.NextRunAt.Equal(wantNext) {
					t.Fatalf("next run after deferred completion = %v, want %s", state.NextRunAt, wantNext)
				}
			}
		})
	}
}

// Invariant: a retry cannot erase a prior session or restore a completed attempt.
func TestSchedulerIntegrationRefusedRetry(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a failed fire and advance the schedule when admission refuses its retry", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openAutomationIntegrationDB(t, ctx)
		clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC))
		creator := newRecordingSessionCreator(sessionAttemptPlan{promptErr: errors.New("provider error")})
		retrying := false
		dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(clock.Now),
			WithDispatcherSleep(func(context.Context, time.Duration) error {
				retrying = true
				return nil
			}),
			WithDispatcherLocalExecution(func() error {
				if retrying {
					return account.ErrSignInRequired
				}
				return nil
			}))
		job := testJob(AutomationScopeGlobal, "refused-retry", "")
		job.Schedule = &ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1m"}
		job.Retry = RetryConfig{Strategy: RetryStrategyBackoff, MaxRetries: 1, BaseDelay: "1s"}
		job, err := db.CreateJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		scheduler := newTestScheduler(t, dispatcher, WithSchedulerStore(db), WithSchedulerClock(clock))
		if _, err := scheduler.Register(ctx, job); err != nil {
			t.Fatal(err)
		}
		clock.Advance(time.Minute)
		if err := scheduler.executeScheduledJob(ctx, job.ID); !errors.Is(err, account.ErrSignInRequired) {
			t.Fatalf("dispatch error = %v, want the admission refusal", err)
		}
		run, err := db.GetRun(ctx, scheduledRunID(job.ID, clock.Now()))
		if err != nil || run.Status != RunFailed || run.SessionID == "" || run.EndedAt == nil {
			t.Fatalf("failed fire after refusal = %+v, %v", run, err)
		}
		state, err := scheduler.State(job.ID)
		if err != nil || state.NextRun == nil || !state.NextRun.Equal(clock.Now().Add(time.Minute)) {
			t.Fatalf("schedule after refusal = %+v, %v", state, err)
		}
	})
}

// Invariant: a busy SQLite claim backs off without advancing or duplicating the scheduled fire.
func TestSchedulerIntegrationSQLiteContention(t *testing.T) {
	t.Parallel()
	for _, mode := range []ScheduleMode{ScheduleModeAt, ScheduleModeEvery, ScheduleModeCron} {
		t.Run(
			fmt.Sprintf("Should back off failed %s claims and dispatch the original fire once after unlock", mode),
			func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				db := openAutomationIntegrationDB(t, ctx)
				base := time.Date(2026, time.October, 3, 12, 0, 59, 0, time.UTC)
				clock := clockwork.NewFakeClockAt(base)
				creator := newRecordingSessionCreator()
				dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(clock.Now))
				logCounter := &schedulerFailureLogCounter{}
				scheduler := newTestScheduler(
					t,
					dispatcher,
					WithSchedulerStore(db),
					WithSchedulerClock(clock),
					WithSchedulerLogger(
						slog.New(slog.NewTextHandler(logCounter, &slog.HandlerOptions{Level: slog.LevelWarn})),
					),
				)
				job := testJob(AutomationScopeGlobal, "contended-fire", "")
				fireAt := base.Add(time.Second)
				job.Schedule = &ScheduleSpec{Mode: mode}
				switch mode {
				case ScheduleModeAt:
					job.Schedule.Time = fireAt.Format(time.RFC3339)
				case ScheduleModeCron:
					job.Schedule.Expr = "* * * * *"
				case ScheduleModeEvery:
					job.Schedule.Interval = "1m"
					fireAt = base.Add(time.Minute)
				}
				job, err := db.CreateJob(ctx, job)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := scheduler.Register(ctx, job); err != nil {
					t.Fatal(err)
				}
				writer, err := db.DB().Conn(ctx)
				if err != nil {
					t.Fatal(err)
				}
				locked := true
				t.Cleanup(func() {
					if locked {
						if _, err := writer.ExecContext(context.Background(), "ROLLBACK"); err != nil {
							t.Error(err)
						}
					}
					if err := writer.Close(); err != nil {
						t.Error(err)
					}
				})
				if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
					t.Fatal(err)
				}
				if err := scheduler.Start(ctx); err != nil {
					t.Fatal(err)
				}
				waitForTimers(t, clock, 1)
				clock.Advance(fireAt.Sub(base))
				waitUntil(t, 2*time.Second, time.Millisecond, func() bool { return logCounter.count.Load() >= 1 })
				waitForTimers(t, clock, 1)
				if count := logCounter.count.Load(); count != 1 {
					t.Fatalf("failed claims before backoff = %d", count)
				}
				clock.Advance(time.Second)
				waitUntil(t, 2*time.Second, time.Millisecond, func() bool { return logCounter.count.Load() >= 2 })
				waitForTimers(t, clock, 1)
				if count := logCounter.count.Load(); count != 2 {
					t.Fatalf("failed claims after one retry = %d", count)
				}
				if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
					t.Fatal(err)
				}
				locked = false
				clock.Advance(2 * time.Second)
				waitUntil(t, 2*time.Second, time.Millisecond, func() bool { return len(creator.createCalls()) == 1 })
				runs, err := db.ListRuns(
					ctx,
					RunQuery{ReadScope: store.ReadScope{ProfileID: job.ProfileID}, JobID: job.ID},
				)
				if err != nil {
					t.Fatal(err)
				}
				if len(runs) != 1 || runs[0].ID != scheduledRunID(job.ID, fireAt) {
					t.Fatalf("scheduled runs = %#v, want original fire exactly once", runs)
				}
			},
		)
	}
}

type schedulerFailureLogCounter struct{ count atomic.Int32 }

func (w *schedulerFailureLogCounter) Write(data []byte) (int, error) {
	w.count.Add(1)
	return len(data), nil
}

// Invariant: startup failures settle one fire using configured retries and discard only eligible intermediate failures.
// Owner: durable automation scheduler/dispatcher integration suite.
func TestSchedulerIntegrationStartupFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		cause    error
		kind     store.FailureKind
		retries  int
		attempts int
		failures int
		discards int
		untyped  bool
		accepted bool
	}{
		{name: "Should settle a handshake timeout without retry", cause: context.DeadlineExceeded, attempts: 1, failures: 1},
		{name: "Should settle a cancelled provider startup without retry", cause: context.Canceled, retries: 2, attempts: 1, failures: 1},
		{name: "Should cap handshake timeout retries on one run", cause: context.DeadlineExceeded, retries: 2, attempts: 3, failures: 3, discards: 2},
		{name: "Should complete the same fire after a transient handshake timeout", cause: context.DeadlineExceeded, retries: 2, attempts: 2, failures: 1, discards: 1},
		{name: "Should cap unaccepted startup failure retries", cause: errors.New("invalid provider configuration"), kind: store.FailureStartup, retries: 2, attempts: 3, failures: 3, discards: 2},
		{name: "Should not retry definition failures", cause: errors.New("agent definition not found"), untyped: true, retries: 2, attempts: 1, failures: 1},
		{name: "Should retry package preparation timeouts before acceptance", cause: context.DeadlineExceeded, kind: store.FailureStartup, retries: 2, attempts: 2, failures: 1, discards: 1},
		{name: "Should retry package preparation failure before acceptance", cause: errors.New("package preparation failed"), kind: store.FailureStartup, retries: 2, attempts: 2, failures: 1, discards: 1},
		{name: "Should retry a process crash before acceptance", cause: errors.New("provider exited at spawn"), kind: store.FailureProcess, retries: 2, attempts: 2, failures: 1, discards: 1},
		{name: "Should retry session new protocol errors before acceptance", cause: &acpsdk.RequestError{Code: -32603, Message: "session creation failed"}, kind: store.FailureProtocol, retries: 2, attempts: 2, failures: 1, discards: 1},
		{name: "Should retry handshake errors before acceptance", cause: io.EOF, retries: 2, attempts: 2, failures: 1, discards: 1},
		{name: "Should not retry provider authentication failures", cause: errors.New("sign-in probe failed"), kind: store.FailureProviderAuth, retries: 2, attempts: 1, failures: 1},
		{name: "Should not retry authentication failures joined with a deadline", cause: errors.Join(context.DeadlineExceeded,
			&acpsdk.RequestError{Code: -32000, Message: "authentication required"}), retries: 2, attempts: 1, failures: 1},
		{name: "Should not retry after provider session acceptance", cause: context.DeadlineExceeded, accepted: true, retries: 2, attempts: 1, failures: 1},
		{name: "Should not retry accepted startup failures", cause: errors.New("runtime readiness failed"), kind: store.FailureStartup, accepted: true, retries: 2, attempts: 1, failures: 1},
		{name: "Should not retry accepted protocol failures", cause: errors.New("session configuration failed"), kind: store.FailureProtocol, accepted: true, retries: 2, attempts: 1, failures: 1},
		{name: "Should not retry accepted process failures", cause: errors.New("accepted provider exited"), kind: store.FailureProcess, accepted: true, retries: 2, attempts: 1, failures: 1},
		{name: "Should not retry while failed startup cleanup retains ownership", cause: errors.Join(context.DeadlineExceeded,
			session.ErrRecoveryPersistence), retries: 2, attempts: 1, failures: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openAutomationIntegrationDB(t, ctx)
			clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC))
			kind := tc.kind
			if kind == "" {
				kind = store.FailureHandshake
			}
			startErr := acp.WrapFailure(kind, "ACP startup failed", tc.cause)
			if tc.untyped {
				startErr = tc.cause
			}
			if tc.accepted {
				startErr = acp.WrapAcceptedStart("accepted-provider-session", startErr)
			}
			plans := make([]sessionAttemptPlan, tc.attempts)
			for i := range tc.failures {
				plans[i].createErr = startErr
			}
			creator := newRecordingSessionCreator(plans...)
			var delays []time.Duration
			hooks := &recordingAutomationHooks{}
			dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(clock.Now), WithDispatcherHooks(hooks),
				WithDispatcherSleep(func(_ context.Context, delay time.Duration) error {
					delays = append(delays, delay)
					return nil
				}))
			job := testJob(AutomationScopeGlobal, "startup-failure", "")
			fireAt := clock.Now().Add(time.Minute)
			job.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: fireAt.Format(time.RFC3339)}
			if tc.retries > 0 {
				job.Retry = RetryConfig{Strategy: RetryStrategyBackoff, MaxRetries: tc.retries, BaseDelay: "1s"}
			}
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			scheduler := newTestScheduler(t, dispatcher, WithSchedulerStore(db), WithSchedulerClock(clock))
			if _, err := scheduler.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Minute)
			dispatchErr := scheduler.executeScheduledJob(ctx, job.ID)
			completed := tc.failures < tc.attempts
			if completed && dispatchErr != nil {
				t.Fatalf("dispatch error = %v, want recovery", dispatchErr)
			}
			if !completed && !errors.Is(dispatchErr, tc.cause) {
				t.Fatalf("dispatch error = %v, want startup failure", dispatchErr)
			}
			for range 3 {
				clock.Advance(2 * time.Minute)
				if err := scheduler.executeScheduledJob(ctx, job.ID); !errors.Is(err, ErrScheduledJobNotFound) {
					t.Fatalf("settled fire remains eligible: %v", err)
				}
			}
			runs, err := db.ListRuns(ctx, RunQuery{ReadScope: store.ReadScope{ProfileID: job.ProfileID}, JobID: job.ID})
			if err != nil {
				t.Fatal(err)
			}
			if len(runs) != 1 {
				t.Fatalf("runs = %d, want 1", len(runs))
			}
			run := runs[0]
			wantStatus := RunFailed
			if completed {
				wantStatus = RunCompleted
			}
			if run.ID != scheduledRunID(job.ID, fireAt) || run.Status != wantStatus ||
				run.Attempt != tc.attempts || run.EndedAt == nil || (run.Error == "") != completed {
				t.Fatalf("startup settlement: %+v", run)
			}
			calls := creator.createCalls()
			if got := len(calls); got != tc.attempts {
				t.Fatalf("startup attempts = %d", got)
			}
			for i, call := range calls[:tc.failures] {
				if call.DiscardStartFailureWhen == nil {
					t.Fatalf("attempt %d has no startup retention policy", i+1)
				}
				if got, want := call.DiscardStartFailureWhen(startErr), i < tc.discards; got != want {
					t.Fatalf("attempt %d discards failed start = %t, want %t", i+1, got, want)
				}
			}
			terminalFailures := 0
			for _, failure := range hooks.runFailed {
				if failure.RunID != run.ID {
					t.Fatalf("failure linked to another run: %+v", failure)
				}
				if !failure.WillRetry {
					terminalFailures++
				}
			}
			wantTerminalFailures := 1
			if completed {
				wantTerminalFailures = 0
			}
			if len(hooks.runFailed) != tc.failures || terminalFailures != wantTerminalFailures {
				t.Fatalf("failure hooks = %d, terminal = %d", len(hooks.runFailed), terminalFailures)
			}
			if len(delays) != tc.attempts-1 {
				t.Fatalf("retry delays = %v", delays)
			}
			for i, delay := range delays {
				if want := time.Second << i; delay != want {
					t.Fatalf("retry delay = %s, want %s", delay, want)
				}
			}
			state, err := db.GetSchedulerState(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if state.DeferredUntil != nil || state.NextRunAt != nil {
				t.Fatalf("fire remains pending: %+v", state)
			}
		})
	}
}

func TestSchedulerIntegrationStartupShutdown(t *testing.T) {
	for _, tc := range []struct {
		name        string
		startupErr  error
		reservation bool
		kind        DispatchKind
	}{
		{name: "Should preserve a fire cancelled during typed ACP startup failure"},
		{name: "Should cancel manual startup without failure hooks or retries", kind: DispatchKindManual},
		{name: "Should cancel extension startup without failure hooks or retries", kind: DispatchKindExtension},
		{name: "Should settle an unrelated startup failure during shutdown", startupErr: errors.New("invalid provider configuration")},
		{name: "Should retain reservation delivery diagnostics during shutdown", startupErr: errors.New("reservation store unavailable"), reservation: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openAutomationIntegrationDB(t, ctx)
			clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC))
			dispatchCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			creator := &shutdownStartupCreator{
				recordingSessionCreator: newRecordingSessionCreator(),
				cancel:                  cancel,
				startupErr:              tc.startupErr,
			}
			var runStore RunStore = db
			if tc.reservation {
				runStore = &shutdownReservationStore{RunStore: db, cancel: cancel, err: tc.startupErr}
			}
			hooks := &recordingAutomationHooks{}
			sleeps := 0
			dispatcher := newTestDispatcher(
				t,
				creator,
				runStore,
				WithDispatcherNow(clock.Now),
				WithDispatcherHooks(hooks),
				WithDispatcherSleep(func(context.Context, time.Duration) error { sleeps++; return nil }),
			)
			job := testJob(AutomationScopeGlobal, "shutdown-startup", "")
			fireAt := clock.Now().Add(time.Minute)
			job.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: fireAt.Format(time.RFC3339)}
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind != "" {
				job.Retry = RetryConfig{Strategy: RetryStrategyBackoff, MaxRetries: 2, BaseDelay: "1s"}
				run, err := dispatcher.Dispatch(dispatchCtx, DispatchRequest{Kind: tc.kind, Job: &job})
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("dispatch error = %v", err)
				}
				if run == nil || run.Status != RunCancelled || run.Attempt != 1 || run.EndedAt == nil {
					t.Fatalf("cancelled startup = %+v", run)
				}
				if sleeps != 0 || len(hooks.runFailed) != 0 || len(creator.createCalls()) != 1 {
					t.Fatalf(
						"cancelled startup retried or emitted failure: sleeps=%d hooks=%d",
						sleeps,
						len(hooks.runFailed),
					)
				}
				saved, err := db.GetRun(ctx, run.ID)
				if err != nil {
					t.Fatal(err)
				}
				if saved.Status != RunCancelled {
					t.Fatalf("persisted status = %s", saved.Status)
				}
				return
			}
			scheduler := newTestScheduler(t, dispatcher, WithSchedulerStore(db), WithSchedulerClock(clock))
			if _, err := scheduler.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Minute)
			dispatchErr := scheduler.executeScheduledJob(dispatchCtx, job.ID)
			if tc.startupErr == nil && dispatchErr != nil {
				t.Fatal(dispatchErr)
			}
			if tc.startupErr != nil && !errors.Is(dispatchErr, tc.startupErr) {
				t.Fatalf("startup error lost: %v", dispatchErr)
			}
			id := scheduledRunID(job.ID, fireAt)
			run, err := db.GetRun(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.startupErr != nil {
				wantStatus := RunFailed
				if tc.reservation {
					wantStatus = RunScheduled
				}
				if run.Status != wantStatus || !strings.Contains(run.DeliveryError, tc.startupErr.Error()) ||
					run.DeliveryErrorAt == nil {
					t.Fatalf("unrelated failure was deferred or lost: %+v", run)
				}
				state, err := db.GetSchedulerState(ctx, job.ID)
				if err != nil {
					t.Fatal(err)
				}
				if state.DeferredUntil != nil {
					t.Fatal("unrelated failure remains deferred")
				}
				return
			}
			if run.Status != RunScheduled || run.EndedAt != nil {
				t.Fatalf("shutdown consumed fire: %+v", run)
			}
			state, err := db.GetSchedulerState(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if state.DeferredUntil == nil {
				t.Fatal("shutdown did not defer fire")
			}
			if err := scheduler.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			recovered := newTestDispatcher(t, newRecordingSessionCreator(), db, WithDispatcherNow(clock.Now))
			restarted := newTestScheduler(t, recovered, WithSchedulerStore(db), WithSchedulerClock(clock))
			if _, err := restarted.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Second)
			if err := restarted.executeScheduledJob(ctx, job.ID); err != nil {
				t.Fatal(err)
			}
			run, err = db.GetRun(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != RunCompleted || run.Attempt != 1 {
				t.Fatalf("recovered fire = %+v", run)
			}
			runs, err := db.ListRuns(ctx, RunQuery{ReadScope: store.ReadScope{ProfileID: job.ProfileID}, JobID: job.ID})
			if err != nil {
				t.Fatal(err)
			}
			if len(runs) != 1 {
				t.Fatalf("recovered runs = %d, want 1", len(runs))
			}
		})
	}
}

type shutdownStartupCreator struct {
	*recordingSessionCreator
	cancel     context.CancelFunc
	startupErr error
}

func (c *shutdownStartupCreator) Create(ctx context.Context, opts *session.CreateOpts) (*session.Session, error) {
	if _, err := c.recordingSessionCreator.Create(ctx, opts); err != nil {
		return nil, err
	}
	c.cancel()
	err := c.startupErr
	if err == nil {
		err = ctx.Err()
	}
	return nil, acp.WrapFailure(store.FailureHandshake, "ACP startup failed", err)
}

type shutdownReservationStore struct {
	RunStore
	cancel context.CancelFunc
	err    error
}

func (s *shutdownReservationStore) ReserveRun(context.Context, RunReservation) (RunReservationResult, error) {
	s.cancel()
	return RunReservationResult{}, s.err
}

func TestSchedulerIntegrationSignInAdmission(t *testing.T) {
	t.Parallel()
	// IT-094. Safety Invariant 14: held one-shot fires and skipped recurring fires have different cursors.
	t.Run("Should resume only the held one-shot and the next recurring occurrence", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openAutomationIntegrationDB(t, ctx)
		start := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
		clock := clockwork.NewFakeClockAt(start)
		creator := newRecordingSessionCreator()
		signIn := make(chan struct{})
		check := func() error {
			select {
			case <-signIn:
				return nil
			default:
				return account.ErrSignInRequired
			}
		}
		wait := func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-signIn:
				return nil
			}
		}
		dispatcher := newTestDispatcher(
			t,
			creator,
			db,
			WithDispatcherNow(clock.Now),
			WithDispatcherLocalExecution(check),
		)
		newScheduler := func() *Scheduler {
			return newTestScheduler(t, dispatcher, WithSchedulerStore(db), WithSchedulerClock(clock),
				func(s *Scheduler) { s.localExecution, s.waitForSignIn = check, wait })
		}
		scheduler := newScheduler()
		oneShotTime := start.Add(time.Minute)
		create := func(name string, schedule ScheduleSpec) Job {
			t.Helper()
			job := testJob(AutomationScopeGlobal, name, "")
			job.Schedule = &schedule
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := scheduler.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
			return job
		}
		oneShot := create("hold", ScheduleSpec{Mode: ScheduleModeAt, Time: oneShotTime.Format(time.RFC3339)})
		recurring := create("skip", ScheduleSpec{Mode: ScheduleModeEvery, Interval: "1m"})
		if err := scheduler.Start(ctx); err != nil {
			t.Fatal(err)
		}
		waitForTimers(t, clock, 2)
		history := func(job Job) []Run {
			t.Helper()
			runs, err := db.ListRuns(ctx, RunQuery{ReadScope: store.ReadScope{ProfileID: job.ProfileID}, JobID: job.ID})
			if err != nil {
				t.Fatal(err)
			}
			return runs
		}
		for minute := 1; minute <= 3; minute++ {
			clock.Advance(time.Minute)
			waitUntil(t, 2*time.Second, 5*time.Millisecond, func() bool { return len(history(recurring)) == minute })
			waitForTimers(t, clock, 1)
		}
		for _, run := range history(recurring) {
			if run.Status != RunCancelled ||
				run.Metadata[SchedulerSkipReasonMetadataKey] != string(SchedulerSkipReasonSignInRequired) {
				t.Fatalf("recurring run while gated = %#v", run)
			}
		}
		waitUntil(t, 2*time.Second, 5*time.Millisecond, func() bool {
			held, err := db.GetSchedulerState(ctx, oneShot.ID)
			if err != nil {
				t.Fatal(err)
			}
			return held.HeldForSignIn
		})
		held, err := db.GetSchedulerState(ctx, oneShot.ID)
		if err != nil || held.NextRunAt == nil || !held.NextRunAt.Equal(oneShotTime) ||
			len(history(oneShot)) != 0 || len(creator.createCalls()) != 0 {
			t.Fatalf("one-shot was consumed before sign-in: %+v, %v", held, err)
		}
		if err := scheduler.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		// An account token can sign in at boot, before the replacement checks its schedule.
		close(signIn)
		scheduler = newScheduler()
		for _, job := range []Job{oneShot, recurring} {
			if _, err := scheduler.Register(ctx, job); err != nil {
				t.Fatal(err)
			}
		}
		if err := scheduler.Start(ctx); err != nil {
			t.Fatal(err)
		}
		waitForTimers(t, clock, 1)
		waitUntil(t, 2*time.Second, 5*time.Millisecond, func() bool {
			runs := history(oneShot)
			return len(runs) == 1 && runs[0].Status == RunCompleted
		})
		if count := len(history(recurring)); count != 3 {
			t.Fatalf("recurring work caught up on sign-in: %d recorded runs", count)
		}
		clock.Advance(time.Minute)
		waitUntil(t, 2*time.Second, 5*time.Millisecond, func() bool {
			runs := history(recurring)
			return len(runs) == 4 && runs[0].Status == RunCompleted
		})
		if len(history(oneShot)) != 1 || len(creator.createCalls()) != 2 {
			t.Fatal("sign-in replayed a skipped occurrence or the one-shot")
		}
	})
}

// IT-010. A full dispatcher leaves the reading pending. A later claim cannot steal live work.
func TestPrecheckCapacityAndCrashRecovery(t *testing.T) {
	t.Parallel()
	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	job := testJob(AutomationScopeGlobal, "precheck-recovery", "")
	job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
	job.Precheck = &Precheck{Kind: "http", RunOnFirst: true, With: []byte(`{"url":"https://example.org"}`)}
	job, err := db.CreateJob(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	reads := 0
	checks := &SourceChecks{
		Store:    db,
		Now:      func() time.Time { return now },
		Slots:    make(chan struct{}, 1),
		Settings: config.DefaultAutomationPrechecks,
		Read: func(context.Context, PrecheckOwner, jsontext.Value, bool) (source.Result, error) {
			reads++
			return source.Result{State: []byte("1"), Items: []source.Item{{Key: "one", Title: "original"}}}, nil
		},
	}
	sink := &templateSink{}
	d := newTestDispatcher(
		t,
		newRecordingSessionCreator(),
		db,
		WithPrechecker(checks),
		WithDispatcherInstanceEvents(sink),
		WithDispatcherMaxConcurrent(1),
		WithDispatcherNow(checks.Now),
	)
	reserve := func() Run {
		t.Helper()
		run, err := db.CreateRun(ctx, Run{JobID: job.ID, ProfileID: job.ProfileID, Status: RunScheduled, Attempt: 1,
			WorkspaceID: new(""), Attribution: "recorded", StartedAt: new(now), ScheduledAt: new(now)})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	dispatch := func(run Run) (*Run, error) {
		return d.Dispatch(ctx, DispatchRequest{Kind: DispatchKindSchedule, Job: &job, ReservedRun: &run})
	}
	first := reserve()
	if !d.tryAcquire() {
		t.Fatal("empty dispatcher refused the slot")
	}
	_, err = dispatch(first)
	d.release()
	if !errors.Is(err, ErrConcurrencyLimitReached) || reads != 1 {
		t.Fatalf("capacity: %v reads=%d", err, reads)
	}
	if pending, err := checks.Poll(ctx, jobOwner(&job), "other"); err != nil || pending.Result != "pending" {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	m := &Manager{store: db, dispatcher: d, now: checks.Now, logger: d.logger}
	if err := m.reconcileRuns(ctx); err != nil {
		t.Fatal(err)
	}
	second := reserve()
	if run, err := dispatch(
		second,
	); err != nil || run.Status != RunCompleted || len(sink.delivered) != 1 ||
		reads != 1 {
		t.Fatalf("handover: %+v %v reads=%d deliveries=%d", run, err, reads, len(sink.delivered))
	}
	if err := m.reconcileRuns(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := dispatch(reserve()); err != nil || len(sink.delivered) != 1 {
		t.Fatalf("repeat: %v events=%d", err, len(sink.delivered))
	}
	now = now.Add(time.Minute)
	interrupted := reserve()
	if _, err := checks.Poll(ctx, jobOwner(&job), interrupted.ID); err != nil {
		t.Fatal(err)
	}
	interrupted.Status = RunRunning
	interrupted.Metadata = map[string]any{"instance_event_id": "event-one"}
	if _, err := db.UpdateRun(ctx, interrupted); err != nil {
		t.Fatal(err)
	}
	if err := m.reconcileRuns(ctx); err != nil {
		t.Fatal(err)
	}
	recovered, err := db.GetRun(ctx, interrupted.ID)
	if err != nil || recovered.Status != RunCompleted {
		t.Fatalf("receipt recovery: %+v %v", recovered, err)
	}
	pos, err := db.AutomationPosition(ctx, "job", job.ID)
	if err != nil || pos.PendingRunID != "" || pos.PendingItems != "" {
		t.Fatalf("position: %+v %v", pos, err)
	}
}
