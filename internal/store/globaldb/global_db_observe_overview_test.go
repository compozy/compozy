package globaldb

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func seedOverviewLoopRun(
	t *testing.T,
	globalDB *GlobalDB,
	loopRunID string,
	workspaceID string,
) {
	t.Helper()
	createdAt := store.FormatTimestamp(time.Now().Add(-48 * time.Hour))
	if _, err := globalDB.db.ExecContext(
		testutil.Context(t),
		`INSERT INTO loop_runs (
			id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json
		) VALUES (?, ?, ?, ?, 'running', ?, '{}')`,
		loopRunID, store.DefaultProfileID, workspaceID, "loop-"+loopRunID, createdAt,
	); err != nil {
		t.Fatalf("seed loop run %q error = %v", loopRunID, err)
	}
}

func seedOverviewExecution(
	t *testing.T,
	globalDB *GlobalDB,
	execID string,
	loopRunID string,
	workspaceID string,
	status execution.Status,
	kind execution.Kind,
	endedAt time.Time,
) {
	t.Helper()
	exec := &execution.Execution{
		ID:          execID,
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: workspaceID,
		LoopRunID:   loopRunID,
		Kind:        kind,
		Attempt:     1,
		Status:      status,
		QueuedAt:    time.Now().Add(-47 * time.Hour).UTC(),
		EndedAt:     endedAt,
	}
	if kind != execution.KindCoordinator {
		gen := int64(1)
		itemIdx := int64(0)
		nodeID := "node-" + execID
		exec.Generation = &gen
		exec.NodeID = &nodeID
		exec.ItemIndex = &itemIdx
		if kind == execution.KindGoalSegment {
			goalEpoch := int64(1)
			exec.GoalControlEpoch = &goalEpoch
		}
	}
	seedLoopExecutionForTest(testutil.Context(t), t, globalDB, exec)
}

func seedOverviewSession(
	t *testing.T,
	globalDB *GlobalDB,
	sessionID string,
	workspaceID string,
	agentName string,
	sessionType string,
	createdAt time.Time,
	updatedAt time.Time,
) {
	t.Helper()
	seedOverviewSessionWithState(
		t, globalDB, sessionID, workspaceID, agentName, sessionType, "stopped", createdAt, updatedAt,
	)
}

func seedOverviewSessionWithState(
	t *testing.T,
	globalDB *GlobalDB,
	sessionID string,
	workspaceID string,
	agentName string,
	sessionType string,
	state string,
	createdAt time.Time,
	updatedAt time.Time,
) {
	t.Helper()
	if _, err := globalDB.db.ExecContext(
		testutil.Context(t),
		`INSERT INTO sessions (
			id, profile_id, agent_name, workspace_id, session_type, state, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID, store.DefaultProfileID, agentName, workspaceID, sessionType, state,
		store.FormatTimestamp(createdAt), store.FormatTimestamp(updatedAt),
	); err != nil {
		t.Fatalf("seed session %q error = %v", sessionID, err)
	}
}

func seedOverviewEvent(
	t *testing.T,
	globalDB *GlobalDB,
	eventID string,
	eventType string,
	sessionID string,
	workspaceID string,
	outcome string,
	timestamp time.Time,
) {
	t.Helper()
	summary := store.EventSummary{
		ID:          eventID,
		ProfileID:   store.DefaultProfileID,
		SessionID:   sessionID,
		Type:        eventType,
		AgentName:   "coder",
		WorkspaceID: workspaceID,
		Outcome:     outcome,
		Timestamp:   timestamp,
	}
	if err := globalDB.WriteEventSummary(testutil.Context(t), summary); err != nil {
		t.Fatalf("WriteEventSummary(%q) error = %v", eventID, err)
	}
}

func TestObserveOverviewTokenUsageDaily(t *testing.T) {
	t.Parallel()
	t.Run("Should cancel a contended token write before the native busy timeout", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		writer, err := db.DB().Conn(ctx)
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
		writeCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		started := time.Now()
		writeErr := db.RecordTokenUsage(
			writeCtx,
			store.TokenStatsUpdate{
				SessionID:  "session-canceled",
				AgentName:  "writer",
				CostStatus: "unknown",
				CostSource: "none",
			},
			store.TokenUsageDailyUpdate{
				ProfileID:  store.DefaultProfileID,
				Day:        "2026-10-09",
				AgentName:  "writer",
				CostStatus: "unknown",
				CostSource: "none",
			},
		)
		elapsed := time.Since(started)
		if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(writeErr, context.DeadlineExceeded) || elapsed > time.Second {
			t.Fatalf("contended token write = %v after %s, want prompt context cancellation", writeErr, elapsed)
		}
		stats, err := db.ListTokenStats(ctx, store.TokenStatsQuery{SessionID: "session-canceled"})
		if err != nil || len(stats) != 0 {
			t.Fatalf("canceled token write persisted stats: %#v, %v", stats, err)
		}
	})

	t.Run("Should attribute usage by owner despite mixed credential sources [IT-021]", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		foreignProfileID := "uuuuuuuuuuuuuuuuuuuuuuuuuu"
		if _, err := globalDB.DB().ExecContext(ctx, `
			INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, 'usage-foreign', '#8E8EB5', 'circle', 'active', ?)`,
			foreignProfileID,
			store.FormatTimestamp(time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)),
		); err != nil {
			t.Fatalf("insert foreign profile error = %v", err)
		}
		day := "2026-08-21"
		foreignTokens := int64(20)
		defaultTokens := int64(10)
		for _, update := range []store.TokenUsageDailyUpdate{
			{
				ProfileID: foreignProfileID, Day: day, AgentName: "profile-credential", TotalTokens: &foreignTokens,
				CostStatus: store.TokenCostStatusIncluded, CostSource: store.TokenCostSourceNone,
			},
			{
				ProfileID: store.DefaultProfileID, Day: day, AgentName: "user-credential", TotalTokens: &defaultTokens,
				CostStatus: store.TokenCostStatusIncluded, CostSource: store.TokenCostSourceNone,
			},
		} {
			if err := globalDB.UpsertTokenUsageDaily(ctx, update); err != nil {
				t.Fatalf("UpsertTokenUsageDaily(%q) error = %v", update.ProfileID, err)
			}
		}

		scoped, err := globalDB.ListTokenUsageByDay(ctx, store.OverviewDayQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, SinceDay: day,
		})
		if err != nil {
			t.Fatalf("ListTokenUsageByDay(scoped) error = %v", err)
		}
		if len(scoped) != 1 || scoped[0].TotalTokens != 10 {
			t.Fatalf("ListTokenUsageByDay(scoped) = %+v, want 10 tokens", scoped)
		}
		aggregate, err := globalDB.ListTokenUsageByDay(ctx, store.OverviewDayQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day,
		})
		if err != nil {
			t.Fatalf("ListTokenUsageByDay(aggregate) error = %v", err)
		}
		if len(aggregate) != 1 || aggregate[0].TotalTokens != 30 {
			t.Fatalf("ListTokenUsageByDay(aggregate) = %+v, want 30 tokens", aggregate)
		}
		breakdown, err := globalDB.ListTokenUsageByProfile(ctx, store.OverviewDayQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day,
		})
		if err != nil {
			t.Fatalf("ListTokenUsageByProfile(aggregate) error = %v", err)
		}
		if len(breakdown) != 2 || breakdown[0].ProfileName != "usage-foreign" ||
			breakdown[0].TotalTokens != 20 || breakdown[1].ProfileName != "default" ||
			breakdown[1].TotalTokens != 10 {
			t.Fatalf("ListTokenUsageByProfile(aggregate) = %+v, want labeled 20+10 buckets", breakdown)
		}
	})

	t.Run("Should add token usage into one daily bucket across upserts", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)

		day := "2026-07-20"
		for range 2 {
			if err := globalDB.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
				ProfileID:    store.DefaultProfileID,
				Day:          day,
				WorkspaceID:  "ws-usage",
				AgentName:    "writer",
				InputTokens:  new(int64(100)),
				OutputTokens: new(int64(40)),
				TotalTokens:  new(int64(140)),
				CostAmount:   new(float64(0.5)),
				CostCurrency: new(string("USD")),
				CostStatus:   "estimated",
				CostSource:   "models_dev",
				Turns:        1,
				UpdatedAt:    time.Now(),
			}); err != nil {
				t.Fatalf("UpsertTokenUsageDaily() error = %v", err)
			}
		}

		days, err := globalDB.ListTokenUsageByDay(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day},
		)
		if err != nil {
			t.Fatalf("ListTokenUsageByDay() error = %v", err)
		}
		if len(days) != 1 {
			t.Fatalf("ListTokenUsageByDay() len = %d, want 1", len(days))
		}
		if days[0].Day != day || days[0].TotalTokens != 280 || days[0].InputTokens != 200 {
			t.Fatalf("ListTokenUsageByDay() = %+v, want additive bucket for %s", days[0], day)
		}

		groups, err := globalDB.SumTokenUsageCost(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day},
		)
		if err != nil {
			t.Fatalf("SumTokenUsageCost() error = %v", err)
		}
		if len(groups) != 1 || groups[0].CostStatus != "estimated" || groups[0].TotalCost != 1.0 {
			t.Fatalf("SumTokenUsageCost() = %+v, want one estimated group totalling 1.0", groups)
		}
	})

	t.Run("Should roll back token_stats when the daily rollup write fails", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)

		// Force the second statement of RecordTokenUsage (the daily rollup insert) to
		// abort, so the whole transaction — including the token_stats upsert — must roll back.
		// A non-TEMP trigger lives in this unique DB's schema, so it applies to whichever
		// pooled connection RecordTokenUsage acquires (a TEMP trigger would be connection-local).
		if _, err := globalDB.db.ExecContext(ctx,
			`CREATE TRIGGER fail_token_usage_daily BEFORE INSERT ON token_usage_daily `+
				`BEGIN SELECT RAISE(ABORT, 'forced daily rollup failure'); END;`,
		); err != nil {
			t.Fatalf("create abort trigger error = %v", err)
		}
		t.Cleanup(func() {
			if _, err := globalDB.db.ExecContext(
				testutil.Context(t), `DROP TRIGGER IF EXISTS fail_token_usage_daily`,
			); err != nil {
				t.Errorf("drop abort trigger error = %v", err)
			}
		})

		err := globalDB.RecordTokenUsage(ctx,
			store.TokenStatsUpdate{
				SessionID: "sess-atomic", AgentName: "writer",
				TotalTokens: new(int64(140)), CostStatus: "unknown", CostSource: "none",
				UpdatedAt: time.Now(),
			},
			store.TokenUsageDailyUpdate{
				ProfileID: store.DefaultProfileID,
				Day:       "2026-07-24", AgentName: "writer",
				TotalTokens: new(int64(140)), CostStatus: "unknown", CostSource: "none",
				UpdatedAt: time.Now(),
			},
		)
		if err == nil {
			t.Fatal("RecordTokenUsage() error = nil, want the forced daily rollup failure")
		}

		stats, err := globalDB.ListTokenStats(ctx, store.TokenStatsQuery{SessionID: "sess-atomic", Limit: 10})
		if err != nil {
			t.Fatalf("ListTokenStats() error = %v", err)
		}
		if len(stats) != 0 {
			t.Fatalf("token_stats rows = %d, want 0 (RecordTokenUsage must roll back both writes)", len(stats))
		}

		daily, err := globalDB.ListTokenUsageByDay(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: "2026-07-24"},
		)
		if err != nil {
			t.Fatalf("ListTokenUsageByDay() error = %v", err)
		}
		if len(daily) != 0 {
			t.Fatalf("token_usage_daily rows = %d, want 0 (neither write may persist)", len(daily))
		}
	})

	t.Run("Should degrade cost provenance to unknown on mixed provenance upserts", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)

		day := "2026-07-21"
		if err := globalDB.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID,
			Day:       day, AgentName: "writer",
			TotalTokens:  new(int64(100)),
			CostAmount:   new(float64(0.5)),
			CostCurrency: new(string("USD")),
			CostStatus:   "estimated", CostSource: "models_dev",
			UpdatedAt: time.Now(),
		}); err != nil {
			t.Fatalf("UpsertTokenUsageDaily(estimated) error = %v", err)
		}
		if err := globalDB.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID,
			Day:       day, AgentName: "writer",
			TotalTokens: new(int64(50)),
			CostStatus:  "included", CostSource: "none",
			UpdatedAt: time.Now(),
		}); err != nil {
			t.Fatalf("UpsertTokenUsageDaily(included) error = %v", err)
		}

		groups, err := globalDB.SumTokenUsageCost(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day},
		)
		if err != nil {
			t.Fatalf("SumTokenUsageCost() error = %v", err)
		}
		if len(groups) != 1 || groups[0].CostStatus != "unknown" || groups[0].RowsWithoutCost != 1 {
			t.Fatalf("SumTokenUsageCost() = %+v, want one unknown group without cost", groups)
		}
		days, err := globalDB.ListTokenUsageByDay(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day},
		)
		if err != nil {
			t.Fatalf("ListTokenUsageByDay() error = %v", err)
		}
		if len(days) != 1 || days[0].TotalTokens != 150 {
			t.Fatalf("ListTokenUsageByDay() = %+v, want tokens preserved at 150", days)
		}
	})

	t.Run("Should bound usage listings by since day and workspace", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)

		seedRow := func(day string, workspaceID string, agent string, tokens int64) {
			t.Helper()
			if err := globalDB.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
				ProfileID: store.DefaultProfileID,
				Day:       day, WorkspaceID: workspaceID, AgentName: agent,
				TotalTokens: new(tokens),
				CostStatus:  "unknown", CostSource: "none",
				UpdatedAt: time.Now(),
			}); err != nil {
				t.Fatalf("UpsertTokenUsageDaily(%s) error = %v", day, err)
			}
		}
		seedRow("2026-07-01", "ws-a", "writer", 10)
		seedRow("2026-07-10", "ws-a", "writer", 20)
		seedRow("2026-07-10", "ws-b", "researcher", 40)

		days, err := globalDB.ListTokenUsageByDay(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: "2026-07-05"},
		)
		if err != nil {
			t.Fatalf("ListTokenUsageByDay() error = %v", err)
		}
		if len(days) != 1 || days[0].TotalTokens != 60 {
			t.Fatalf("ListTokenUsageByDay(all workspaces) = %+v, want one day summing 60", days)
		}

		scoped, err := globalDB.ListTokenUsageByAgent(ctx, store.OverviewDayQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			SinceDay:    "2026-07-05",
			WorkspaceID: "ws-b",
		})
		if err != nil {
			t.Fatalf("ListTokenUsageByAgent() error = %v", err)
		}
		if len(scoped) != 1 || scoped[0].AgentName != "researcher" || scoped[0].TotalTokens != 40 {
			t.Fatalf("ListTokenUsageByAgent(ws-b) = %+v, want researcher 40", scoped)
		}
	})

	t.Run("Should sweep token usage daily rows older than the cutoff day", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)

		cutoff := time.Now()
		oldDay := store.LocalDay(store.LocalDayStart(cutoff, 3))
		currentDay := store.LocalDay(cutoff)
		for _, day := range []string{oldDay, currentDay} {
			if err := globalDB.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
				ProfileID: store.DefaultProfileID,
				Day:       day, AgentName: "writer",
				TotalTokens: new(int64(10)),
				CostStatus:  "unknown", CostSource: "none",
				UpdatedAt: cutoff,
			}); err != nil {
				t.Fatalf("UpsertTokenUsageDaily(%s) error = %v", day, err)
			}
		}

		result, err := globalDB.SweepObservability(ctx, cutoff)
		if err != nil {
			t.Fatalf("SweepObservability() error = %v", err)
		}
		if result.DeletedTokenUsageDaily != 1 {
			t.Fatalf("SweepObservability() DeletedTokenUsageDaily = %d, want 1", result.DeletedTokenUsageDaily)
		}
		days, err := globalDB.ListTokenUsageByDay(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: oldDay},
		)
		if err != nil {
			t.Fatalf("ListTokenUsageByDay() error = %v", err)
		}
		if len(days) != 1 || days[0].Day != currentDay {
			t.Fatalf("ListTokenUsageByDay() = %+v, want only %s to survive", days, currentDay)
		}
	})

	t.Run("Should preserve rollup rows across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		path := t.TempDir() + "/" + GlobalDatabaseName
		copyCurrentSchemaGlobalDBSeed(t, path)

		first, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}
		if err := first.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID,
			Day:       "2026-07-22", AgentName: "writer",
			TotalTokens: new(int64(77)),
			CostStatus:  "unknown", CostSource: "none",
			UpdatedAt: time.Now(),
		}); err != nil {
			t.Fatalf("UpsertTokenUsageDaily() error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Errorf("Close(reopen) error = %v", err)
			}
		})
		days, err := reopened.ListTokenUsageByDay(
			ctx,
			store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: "2026-07-22"},
		)
		if err != nil {
			t.Fatalf("ListTokenUsageByDay(reopen) error = %v", err)
		}
		if len(days) != 1 || days[0].TotalTokens != 77 {
			t.Fatalf("ListTokenUsageByDay(reopen) = %+v, want preserved 77 tokens", days)
		}
	})
}

func TestObserveOverviewExecutionAndSessionBuckets(t *testing.T) {
	t.Parallel()

	t.Run("Should bucket terminal worker and goal-segment outcomes by daemon-local day", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)

		now := time.Now()
		today := store.LocalDayStart(now, 0).Add(2 * time.Hour)
		yesterday := store.LocalDayStart(now, 1).Add(3 * time.Hour)
		outside := store.LocalDayStart(now, 20)

		seedOverviewLoopRun(t, globalDB, "loop-out-1", "")
		seedOverviewExecution(t, globalDB, "exec-1", "loop-out-1", "", execution.StatusCompleted,
			execution.KindWorker, today)
		seedOverviewExecution(t, globalDB, "exec-2", "loop-out-1", "", execution.StatusFailed,
			execution.KindGoalSegment, today)
		seedOverviewExecution(t, globalDB, "exec-3", "loop-out-1", "", execution.StatusCanceled,
			execution.KindWorker, yesterday)
		seedOverviewExecution(t, globalDB, "exec-4", "loop-out-1", "", execution.StatusCompleted,
			execution.KindCoordinator, today)
		seedOverviewExecution(t, globalDB, "exec-5", "loop-out-1", "", execution.StatusCompleted,
			execution.KindWorker, outside)
		seedOverviewExecution(t, globalDB, "exec-6", "loop-out-1", "", execution.StatusRunning,
			execution.KindWorker, time.Time{})

		days, err := globalDB.CountLoopExecutionOutcomesByDay(ctx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(now, 13),
		})
		if err != nil {
			t.Fatalf("CountLoopExecutionOutcomesByDay() error = %v", err)
		}
		if len(days) != 2 {
			t.Fatalf("CountLoopExecutionOutcomesByDay() days = %+v, want 2 buckets", days)
		}
		if days[0].Day != store.LocalDay(yesterday) || days[0].Canceled != 1 {
			t.Fatalf("CountLoopExecutionOutcomesByDay()[0] = %+v, want yesterday canceled bucket", days[0])
		}
		if days[1].Day != store.LocalDay(today) || days[1].Completed != 1 || days[1].Failed != 1 {
			t.Fatalf("CountLoopExecutionOutcomesByDay()[1] = %+v, want today completed+failed", days[1])
		}
	})

	t.Run("Should scope execution outcomes by workspace", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		workspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-scope")

		now := time.Now()
		endedAt := store.LocalDayStart(now, 0).Add(time.Hour)
		seedOverviewLoopRun(t, globalDB, "loop-global", "")
		seedOverviewLoopRun(t, globalDB, "loop-scoped", workspaceID)
		seedOverviewExecution(t, globalDB, "exec-global", "loop-global", "", execution.StatusCompleted,
			execution.KindWorker, endedAt)
		seedOverviewExecution(t, globalDB, "exec-scoped", "loop-scoped", workspaceID, execution.StatusCompleted,
			execution.KindWorker, endedAt)

		all, err := globalDB.CountLoopExecutionOutcomesByDay(ctx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(now, 1),
		})
		if err != nil {
			t.Fatalf("CountLoopExecutionOutcomesByDay(all) error = %v", err)
		}
		if len(all) != 1 || all[0].Completed != 2 {
			t.Fatalf("CountLoopExecutionOutcomesByDay(all) = %+v, want 2 completed", all)
		}

		scoped, err := globalDB.CountLoopExecutionOutcomesByDay(ctx, store.OverviewSinceQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			WorkspaceID: workspaceID,
			Since:       store.LocalDayStart(now, 1),
		})
		if err != nil {
			t.Fatalf("CountLoopExecutionOutcomesByDay(scoped) error = %v", err)
		}
		if len(scoped) != 1 || scoped[0].Completed != 1 {
			t.Fatalf("CountLoopExecutionOutcomesByDay(scoped) = %+v, want 1 completed", scoped)
		}
	})

	t.Run("Should summarize only normal finished sessions inside the window", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "overview-finished", t.TempDir())

		now := time.Now()
		finishedToday := store.LocalDayStart(now, 0).Add(4 * time.Hour)
		startedToday := store.LocalDayStart(now, 0).Add(time.Hour)
		oldEnded := store.LocalDayStart(now, 2).Add(2 * time.Hour)

		seedOverviewSession(t, globalDB, "sess-finished", workspaceID, "writer", "user", startedToday, finishedToday)
		seedOverviewSessionWithState(
			t, globalDB, "sess-active", workspaceID, "writer", "user", "active", startedToday, finishedToday,
		)
		seedOverviewSession(t, globalDB, "sess-triage", workspaceID, "writer", "triage", startedToday, finishedToday)
		seedOverviewSession(t, globalDB, "sess-old", workspaceID, "writer", "user", oldEnded.Add(-time.Hour), oldEnded)
		if _, err := globalDB.db.ExecContext(
			ctx,
			`INSERT INTO sessions (
				id, profile_id, agent_name, workspace_id, session_type, spawn_role, state, created_at, updated_at
			) VALUES ('sess-autotitle', ?, 'writer', ?, 'agent', 'auto-title', 'stopped', ?, ?)`,
			store.DefaultProfileID,
			workspaceID,
			store.FormatTimestamp(startedToday),
			store.FormatTimestamp(finishedToday),
		); err != nil {
			t.Fatalf("seed auto-title session error = %v", err)
		}

		summary, err := globalDB.SummarizeFinishedSessions(ctx, FinishedSessionSummaryQuery{
			ReadScope:     actor.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			EndedSince:    store.LocalDayStart(now, 0),
		})
		if err != nil {
			t.Fatalf("SummarizeFinishedSessions() error = %v", err)
		}
		if len(summary.Days) != 1 || summary.Days[0].Finished != 1 || summary.Days[0].Date != store.LocalDay(now) {
			t.Fatalf("SummarizeFinishedSessions() = %+v, want one finished session today", summary)
		}

		scoped, err := globalDB.SummarizeFinishedSessions(ctx, FinishedSessionSummaryQuery{
			ReadScope:   actor.ReadScope{AllProfiles: true},
			WorkspaceID: workspaceID,
			EndedSince:  store.LocalDayStart(now, 0),
		})
		if err != nil {
			t.Fatalf("SummarizeFinishedSessions(scoped) error = %v", err)
		}
		if len(scoped.Days) != 1 || scoped.Days[0].Finished != 1 || scoped.Days[0].Date != store.LocalDay(now) {
			t.Fatalf("SummarizeFinishedSessions(scoped) = %+v, want one finished session today", scoped)
		}
	})

	t.Run("Should bucket finished sessions by IANA timezone across 14-day DST transitions", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "overview-finished-tz", t.TempDir())

		// America/New_York DST fall-back is 2026-11-01 02:00 EDT -> 01:00 EST:
		// 2026-10-30T04:30:00Z is 2026-10-30 00:30 EDT (must NOT shift to 2026-10-29 under EST offset).
		// 2026-11-02T05:30:00Z is 2026-11-02 00:30 EST.
		// America/New_York DST spring-forward is 2026-03-08 02:00 EST -> 03:00 EDT:
		// 2026-03-07T05:30:00Z is 2026-03-07 00:30 EST; 2026-03-09T04:30:00Z is 2026-03-09 00:30 EDT.
		beforeFallBack := time.Date(2026, 10, 30, 4, 30, 0, 0, time.UTC)
		afterFallBack := time.Date(2026, 11, 2, 5, 30, 0, 0, time.UTC)
		beforeSpring := time.Date(2026, 3, 7, 5, 30, 0, 0, time.UTC)
		afterSpring := time.Date(2026, 3, 9, 4, 30, 0, 0, time.UTC)

		seedOverviewSession(
			t, globalDB, "sess-finished-spring-pre", workspaceID, "writer", "user",
			beforeSpring.Add(-time.Hour), beforeSpring,
		)
		seedOverviewSession(
			t, globalDB, "sess-finished-spring-post", workspaceID, "writer", "user",
			afterSpring.Add(-time.Hour), afterSpring,
		)
		seedOverviewSession(
			t, globalDB, "sess-finished-fall-pre", workspaceID, "writer", "user",
			beforeFallBack.Add(-time.Hour), beforeFallBack,
		)
		seedOverviewSession(
			t, globalDB, "sess-finished-fall-post", workspaceID, "writer", "user",
			afterFallBack.Add(-time.Hour), afterFallBack,
		)

		fallBack, err := globalDB.SummarizeFinishedSessions(ctx, FinishedSessionSummaryQuery{
			ReadScope:   actor.ReadScope{AllProfiles: true},
			WorkspaceID: workspaceID,
			EndedSince:  time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC),
			TimeZone:    "America/New_York",
		})
		if err != nil {
			t.Fatalf("SummarizeFinishedSessions(fall-back NY) error = %v", err)
		}
		if len(fallBack.Days) != 2 ||
			fallBack.Days[0].Date != "2026-10-30" || fallBack.Days[0].Finished != 1 ||
			fallBack.Days[1].Date != "2026-11-02" || fallBack.Days[1].Finished != 1 {
			t.Fatalf("SummarizeFinishedSessions(fall-back NY) = %+v, want [2026-10-30:1, 2026-11-02:1]",
				fallBack.Days)
		}

		spring, err := globalDB.SummarizeFinishedSessions(ctx, FinishedSessionSummaryQuery{
			ReadScope:   actor.ReadScope{AllProfiles: true},
			WorkspaceID: workspaceID,
			EndedSince:  time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
			TimeZone:    "America/New_York",
		})
		if err != nil {
			t.Fatalf("SummarizeFinishedSessions(spring NY) error = %v", err)
		}
		if len(spring.Days) < 2 ||
			spring.Days[0].Date != "2026-03-07" || spring.Days[0].Finished != 1 ||
			spring.Days[1].Date != "2026-03-09" || spring.Days[1].Finished != 1 {
			t.Fatalf("SummarizeFinishedSessions(spring NY) = %+v, want [2026-03-07:1, 2026-03-09:1, ...]",
				spring.Days)
		}

		// Also confirm negative-offset boundary shift (2026-10-30T04:30:00Z -> 2026-10-29 in America/Los_Angeles).
		pacific, err := globalDB.SummarizeFinishedSessions(ctx, FinishedSessionSummaryQuery{
			ReadScope:   actor.ReadScope{AllProfiles: true},
			WorkspaceID: workspaceID,
			EndedSince:  time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC),
			TimeZone:    "America/Los_Angeles",
		})
		if err != nil {
			t.Fatalf("SummarizeFinishedSessions(LA) error = %v", err)
		}
		if len(pacific.Days) != 2 || pacific.Days[0].Date != "2026-10-29" || pacific.Days[1].Date != "2026-11-01" {
			t.Fatalf("SummarizeFinishedSessions(LA) = %+v, want [2026-10-29, 2026-11-01]", pacific.Days)
		}

		for _, invalid := range []string{"Invalid/Zone", "Local", "UTC+5"} {
			if _, err := globalDB.SummarizeFinishedSessions(ctx, FinishedSessionSummaryQuery{
				ReadScope:   actor.ReadScope{AllProfiles: true},
				WorkspaceID: workspaceID,
				EndedSince:  beforeFallBack.Add(-24 * time.Hour),
				TimeZone:    invalid,
			}); err == nil {
				t.Fatalf("SummarizeFinishedSessions(%q) error = nil, want validation error", invalid)
			}
		}
	})
}

func TestObserveOverviewEventAndSessionAggregates(t *testing.T) {
	t.Parallel()

	t.Run("Should count session events by hour and weekday with workspace filter", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		workspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-pulse")

		now := time.Now()
		slot := store.LocalDayStart(now, 1).Add(14 * time.Hour)
		local := slot.In(time.Local)
		otherWorkspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-pulse-other")
		seedOverviewEvent(t, globalDB, "evt-pulse-1", "message", "sess-overview-pulse", workspaceID, "info", slot)
		seedOverviewEvent(
			t, globalDB,
			"evt-pulse-2", "message", "sess-overview-pulse", workspaceID, "info", slot.Add(10*time.Minute),
		)
		seedOverviewEvent(
			t, globalDB,
			"evt-pulse-3", "message", "sess-overview-pulse-other", otherWorkspaceID, "info", slot,
		)
		if err := globalDB.WriteEventSummary(ctx, store.EventSummary{
			ID:        "evt-pulse-settings",
			ProfileID: store.DefaultProfileID,
			Type:      eventspkg.SettingsChanged,
			Outcome:   string(eventspkg.OutcomeFor(eventspkg.SettingsChanged)),
			Timestamp: slot,
		}); err != nil {
			t.Fatalf("WriteEventSummary(settings) error = %v", err)
		}

		buckets, err := globalDB.CountEventsByHourWeekday(ctx, store.OverviewSinceQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			WorkspaceID: workspaceID,
			Since:       store.LocalDayStart(now, 13),
		})
		if err != nil {
			t.Fatalf("CountEventsByHourWeekday() error = %v", err)
		}
		if len(buckets) != 1 {
			t.Fatalf("CountEventsByHourWeekday() = %+v, want a single bucket", buckets)
		}
		if buckets[0].Weekday != int(local.Weekday()) || buckets[0].Hour != local.Hour() || buckets[0].Events != 2 {
			t.Fatalf(
				"CountEventsByHourWeekday() = %+v, want weekday %d hour %d events 2",
				buckets[0], int(local.Weekday()), local.Hour(),
			)
		}

		allBuckets, err := globalDB.CountEventsByHourWeekday(ctx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(now, 13),
		})
		if err != nil {
			t.Fatalf("CountEventsByHourWeekday(all) error = %v", err)
		}
		if len(allBuckets) != 1 || allBuckets[0].Events != 3 {
			t.Fatalf("CountEventsByHourWeekday(all) = %+v, want 3 session events", allBuckets)
		}
	})

	t.Run("Should count hook dispatch completions and failures", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		hookWorkspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-hooks")

		now := time.Now()
		at := store.LocalDayStart(now, 0).Add(time.Hour)
		seedOverviewEvent(
			t, globalDB,
			"evt-hook-1", "hook.dispatch.complete", "sess-overview-hooks", hookWorkspaceID, "success", at,
		)
		seedOverviewEvent(
			t, globalDB,
			"evt-hook-2", "hook.dispatch.complete", "sess-overview-hooks", hookWorkspaceID,
			"failure", at.Add(time.Minute),
		)
		seedOverviewEvent(
			t, globalDB,
			"evt-hook-3", "hook.dispatch.start", "sess-overview-hooks", hookWorkspaceID, "info", at,
		)

		counts, err := globalDB.CountHookDispatchesSince(ctx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(now, 0),
		})
		if err != nil {
			t.Fatalf("CountHookDispatchesSince() error = %v", err)
		}
		if counts.Runs != 2 || counts.Failures != 1 {
			t.Fatalf("CountHookDispatchesSince() = %+v, want 2 runs and 1 failure", counts)
		}
	})

	t.Run("Should follow new, hidden, and deleted events across repeated reads", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		const keptSession, hiddenSession = "sess-overview-kept", "sess-overview-hidden"
		keptWorkspaceID := registerSessionForGlobalTests(t, globalDB, keptSession)
		hiddenWorkspaceID := registerSessionForGlobalTests(t, globalDB, hiddenSession)
		now := time.Now()
		since := store.LocalDayStart(now, 13)
		assertCounts := func(step, workspaceID string, wantEvents int, wantHooks store.HookDispatchCounts) {
			t.Helper()
			query := store.OverviewSinceQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceID, Since: since,
			}
			buckets, err := globalDB.CountEventsByHourWeekday(ctx, query)
			if err != nil {
				t.Fatalf("%s: CountEventsByHourWeekday() error = %v", step, err)
			}
			events := 0
			for _, bucket := range buckets {
				events += bucket.Events
			}
			hooks, err := globalDB.CountHookDispatchesSince(ctx, query)
			if err != nil {
				t.Fatalf("%s: CountHookDispatchesSince() error = %v", step, err)
			}
			if events != wantEvents || hooks != wantHooks {
				t.Fatalf("%s: events = %d, hooks = %+v, want %d and %+v", step, events, hooks, wantEvents, wantHooks)
			}
		}

		assertCounts("empty ledger", "", 0, store.HookDispatchCounts{})
		recent, expiring := store.LocalDayStart(now, 1), store.LocalDayStart(now, 5)
		seedOverviewEvent(t, globalDB, "evt-kept-1", "message", keptSession, keptWorkspaceID, "info", expiring)
		seedOverviewEvent(
			t, globalDB,
			"evt-hidden-1", "hook.dispatch.complete", hiddenSession, hiddenWorkspaceID, "failure", recent,
		)
		assertCounts("first rows", "", 2, store.HookDispatchCounts{Runs: 1, Failures: 1})

		seedOverviewEvent(
			t, globalDB,
			"evt-kept-2", "hook.dispatch.complete", keptSession, keptWorkspaceID, "success", recent,
		)
		seedOverviewEvent(
			t, globalDB,
			"evt-kept-outside", "message", keptSession, keptWorkspaceID, "info", since.Add(-time.Hour),
		)
		assertCounts("appended rows", "", 3, store.HookDispatchCounts{Runs: 2, Failures: 1})

		if _, err := globalDB.db.ExecContext(
			ctx, `UPDATE sessions SET state = 'stopped' WHERE id = ?`, hiddenSession,
		); err != nil {
			t.Fatalf("stop hidden session error = %v", err)
		}
		if _, err := globalDB.SetWorkspaceArchived(ctx, hiddenWorkspaceID, true); err != nil {
			t.Fatalf("SetWorkspaceArchived() error = %v", err)
		}
		assertCounts("archived workspace", "", 2, store.HookDispatchCounts{Runs: 1})
		assertCounts(
			"explicit archived workspace", hiddenWorkspaceID, 1, store.HookDispatchCounts{Runs: 1, Failures: 1},
		)

		if _, err := globalDB.db.ExecContext(
			ctx, `INSERT INTO telemetry_deleted_scopes(kind, scope_id) VALUES ('workspace', ?)`, hiddenWorkspaceID,
		); err != nil {
			t.Fatalf("hide workspace telemetry error = %v", err)
		}
		assertCounts("deleted workspace before purge", hiddenWorkspaceID, 0, store.HookDispatchCounts{})

		if _, err := globalDB.SweepObservability(ctx, store.LocalDayStart(now, 3)); err != nil {
			t.Fatalf("SweepObservability() error = %v", err)
		}
		assertCounts("retention sweep", "", 1, store.HookDispatchCounts{Runs: 1})
	})

	t.Run("Should keep the counted days across midnights and cleanups", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		const keptSession, otherSession = "sess-overview-days", "sess-overview-days-other"
		keptWorkspaceID := registerSessionForGlobalTests(t, globalDB, keptSession)
		otherWorkspaceID := registerSessionForGlobalTests(t, globalDB, otherSession)
		base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
		noon := func(day int) time.Time { return store.LocalDayStart(base, -day).Add(12 * time.Hour) }
		var clock atomic.Int64
		globalDB.now = func() time.Time { return noon(int(clock.Load())) }

		seed := func(id string, at time.Time) {
			t.Helper()
			seedOverviewEvent(t, globalDB, id, "hook.dispatch.complete", keptSession, keptWorkspaceID, "success", at)
		}
		// A row that disappears without a cleanup proves which counts come from an earlier read.
		forget := func(id string) {
			t.Helper()
			if _, err := globalDB.telemetry.DB().ExecContext(
				ctx, `DELETE FROM event_summaries WHERE id = ?`, id,
			); err != nil {
				t.Fatalf("delete %s error = %v", id, err)
			}
		}
		assertWindow := func(step string, days, want int) {
			t.Helper()
			query := store.OverviewSinceQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, Since: store.LocalDayStart(globalDB.now(), days-1),
			}
			hooks, err := globalDB.CountHookDispatchesSince(ctx, query)
			if err != nil {
				t.Fatalf("%s: CountHookDispatchesSince() error = %v", step, err)
			}
			buckets, err := globalDB.CountEventsByHourWeekday(ctx, query)
			if err != nil {
				t.Fatalf("%s: CountEventsByHourWeekday() error = %v", step, err)
			}
			events := 0
			for _, bucket := range buckets {
				events += bucket.Events
			}
			if hooks.Runs != want || events != want {
				t.Fatalf("%s: %d days have %d hooks and %d events, want %d", step, days, hooks.Runs, events, want)
			}
		}

		assertWindow("today without a row", 1, 0)
		seed("evt-day-minus-10", noon(-10))
		seed("evt-day-minus-5", noon(-5))
		seed("evt-day-minus-1", noon(-1))
		seed("evt-day-0", noon(0))
		assertWindow("today", 1, 1)
		assertWindow("longer window after today", 14, 4)

		forget("evt-day-minus-5")
		clock.Store(1)
		seed("evt-day-1", noon(1))
		assertWindow("today after midnight", 1, 1)
		assertWindow("window after midnight", 14, 5)
		clock.Store(5)
		assertWindow("window without the oldest day", 14, 4)

		seed("evt-day-minus-1-late", noon(-1).Add(3*time.Hour))
		assertWindow("late row", 14, 5)
		forget("evt-day-0")
		if _, err := globalDB.SweepObservability(ctx, noon(-1).Add(time.Hour)); err != nil {
			t.Fatalf("SweepObservability() error = %v", err)
		}
		assertWindow("sweep inside a day", 14, 3)

		seedOverviewEvent(
			t, globalDB, "evt-other", "hook.dispatch.complete", otherSession, otherWorkspaceID, "success", noon(5),
		)
		assertWindow("second workspace", 14, 4)
		if err := globalDB.DeleteWorkspaceObservability(ctx, otherWorkspaceID); err != nil {
			t.Fatalf("DeleteWorkspaceObservability() error = %v", err)
		}
		seedOverviewEvent(
			t,
			globalDB,
			"evt-other-again",
			"hook.dispatch.complete",
			otherSession,
			otherWorkspaceID,
			"success",
			noon(5),
		)
		assertWindow("workspace with new rows after its cleanup", 14, 4)

		// A failed cleanup can have removed rows, so the counts come from the ledger again.
		if _, err := globalDB.telemetry.DeleteScope(ctx, "unknown", "scope"); err == nil {
			t.Fatal("DeleteScope(unknown) error = nil, want an unsupported scope")
		}
		assertWindow("complete read after a failed cleanup", 14, 3)
	})

	t.Run("Should report the latest event summary timestamp", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		latestWorkspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-latest")

		empty, err := globalDB.LatestEventSummaryAt(ctx, store.OverviewWorkspaceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
		})
		if err != nil {
			t.Fatalf("LatestEventSummaryAt(empty) error = %v", err)
		}
		if !empty.IsZero() {
			t.Fatalf("LatestEventSummaryAt(empty) = %v, want zero", empty)
		}

		latest := time.Now().Add(-5 * time.Minute).UTC().Truncate(time.Second)
		seedOverviewEvent(
			t, globalDB,
			"evt-latest-1", "message", "sess-overview-latest", latestWorkspaceID, "info", latest.Add(-time.Hour),
		)
		seedOverviewEvent(t, globalDB, "evt-latest-2", "message", "sess-overview-latest",
			latestWorkspaceID, "info", latest)

		for _, workspaceID := range []string{"", latestWorkspaceID} {
			observed, err := globalDB.LatestEventSummaryAt(ctx, store.OverviewWorkspaceQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceID,
			})
			if err != nil {
				t.Fatalf("LatestEventSummaryAt(%q) error = %v", workspaceID, err)
			}
			if !observed.Equal(latest) {
				t.Fatalf("LatestEventSummaryAt(%q) = %v, want %v", workspaceID, observed, latest)
			}
		}
	})

	t.Run("Should return the longest user session inside the window", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		workspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-longest")

		now := time.Now()
		start := store.LocalDayStart(now, 2).Add(9 * time.Hour)
		seedOverviewSession(t, globalDB, "sess-long", workspaceID, "writer", "user", start, start.Add(2*time.Hour))
		seedOverviewSession(t, globalDB, "sess-short", workspaceID, "researcher", "user", start,
			start.Add(10*time.Minute))
		seedOverviewSession(t, globalDB, "sess-spawned", workspaceID, "spawned", "agent", start,
			start.Add(6*time.Hour))

		longest, err := globalDB.LongestUserSessionSince(ctx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(now, 13),
		})
		if err != nil {
			t.Fatalf("LongestUserSessionSince() error = %v", err)
		}
		if longest == nil {
			t.Fatal("LongestUserSessionSince() = nil, want the writer session")
		}
		if longest.SessionID != "sess-long" || longest.AgentName != "writer" {
			t.Fatalf("LongestUserSessionSince() = %+v, want sess-long by writer", longest)
		}
		if longest.RuntimeSeconds != int64((2 * time.Hour).Seconds()) {
			t.Fatalf("LongestUserSessionSince() runtime = %d, want 7200", longest.RuntimeSeconds)
		}

		none, err := globalDB.LongestUserSessionSince(ctx, store.OverviewSinceQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			WorkspaceID: "ws-elsewhere",
			Since:       store.LocalDayStart(now, 13),
		})
		if err != nil {
			t.Fatalf("LongestUserSessionSince(scoped) error = %v", err)
		}
		if none != nil {
			t.Fatalf("LongestUserSessionSince(scoped) = %+v, want nil", none)
		}
	})

	t.Run("Should measure active user session runtime against now", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		// The pre-registered session is dated 2026-04-03; inject a now far enough
		// ahead that it falls outside the 13-day window and cannot compete.
		now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
		globalDB.now = func() time.Time { return now }
		workspaceID := registerSessionForGlobalTests(t, globalDB, "sess-overview-active")

		start := now.Add(-90 * time.Minute)
		// Active session: updated_at is stale, so runtime must measure against now, not updated_at.
		seedOverviewSessionWithState(t, globalDB, "sess-active", workspaceID, "writer", "user", "active",
			start, start.Add(5*time.Minute))

		longest, err := globalDB.LongestUserSessionSince(ctx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(now, 13),
		})
		if err != nil {
			t.Fatalf("LongestUserSessionSince() error = %v", err)
		}
		if longest == nil || longest.SessionID != "sess-active" {
			t.Fatalf("LongestUserSessionSince() = %+v, want sess-active", longest)
		}
		if longest.RuntimeSeconds != int64((90 * time.Minute).Seconds()) {
			t.Fatalf("RuntimeSeconds = %d, want 5400 (now - start, not updated_at)", longest.RuntimeSeconds)
		}
	})
}

func TestOverviewExcludesArchivedWorkspaceUsage(t *testing.T) {
	t.Parallel()
	t.Run("Should exclude archived usage while retaining explicit history", func(t *testing.T) {
		ctx := t.Context()
		db := openTestGlobalDB(t)
		id := registerWorkspaceForGlobalTests(t, db, "completed", t.TempDir())
		day := store.LocalDay(time.Now())
		tokens := int64(123)
		if err := db.UpsertTokenUsageDaily(ctx, store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID, WorkspaceID: id, AgentName: "general", Day: day,
			TotalTokens: &tokens, Turns: 1, UpdatedAt: time.Now(), CostStatus: "unknown", CostSource: "none",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetWorkspaceArchived(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		query := store.OverviewDayQuery{ReadScope: store.ReadScope{AllProfiles: true}, SinceDay: day}
		rows, err := db.ListTokenUsageByDay(ctx, query)
		if err != nil || len(rows) != 0 {
			t.Fatalf("aggregate rows=%v err=%v", rows, err)
		}
		query.WorkspaceID = id
		rows, err = db.ListTokenUsageByDay(ctx, query)
		if err != nil || len(rows) != 1 || rows[0].TotalTokens != tokens {
			t.Fatalf("history rows=%v err=%v", rows, err)
		}
	})
}
