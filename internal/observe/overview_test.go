package observe

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type overviewFixture struct {
	observer *Observer
	registry *globaldb.GlobalDB
	now      time.Time
	actor    actor.Identity
}

func newOverviewFixture(t *testing.T) *overviewFixture {
	t.Helper()
	ctx := observeTestContext(t)

	home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(home); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	if err := observeTestGlobalSeed.Clone(home.DatabaseFile); err != nil {
		t.Fatalf("global store seed Clone() error = %v", err)
	}
	registry, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(observeTestContext(t)); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	now := time.Now().UTC()
	observer, err := New(
		ctx,
		WithHomePaths(home),
		WithRegistry(registry),
		WithNow(func() time.Time { return now }),
		WithSessionSource(&stubSessionSource{}),
		WithRetentionConfig(RetentionConfig{Enabled: true, RetentionDays: 7, SweepInterval: time.Hour}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	return &overviewFixture{
		observer: observer,
		registry: registry,
		now:      now,
		actor:    actor.Identity{Kind: actor.KindHuman, Ref: "tester"},
	}
}

func (f *overviewFixture) query() OverviewQuery {
	return OverviewQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		Actor:     f.actor,
	}
}

func (f *overviewFixture) seedLoopRun(t *testing.T, id, workspaceID, loopName string) {
	t.Helper()
	seedObserveLoopRun(t, f.registry, id, store.DefaultProfileID, workspaceID, loopName, f.now.Add(-24*time.Hour))
}

func (f *overviewFixture) seedLoopExecution(t *testing.T, exec *execution.Execution) {
	t.Helper()
	seedObserveLoopExecution(t, f.registry, exec, f.now)
}

func (f *overviewFixture) seedFinishedSession(t *testing.T, id, workspaceID string, endedAt time.Time) {
	t.Helper()
	if err := f.registry.RegisterSession(observeTestContext(t), &store.SessionInfo{
		ID:            id,
		ProfileID:     store.DefaultProfileID,
		Name:          id,
		AgentName:     "coder",
		Provider:      "claude",
		WorkspaceID:   workspaceID,
		SessionType:   "user",
		State:         string(session.StateStopped),
		RuntimeStatus: store.SessionRuntimeUnbound,
		CreatedAt:     endedAt.Add(-15 * time.Minute),
		UpdatedAt:     endedAt,
	}); err != nil {
		t.Fatalf("RegisterSession(%q) error = %v", id, err)
	}
}

func (f *overviewFixture) seedUsage(
	t *testing.T,
	day string,
	agent string,
	tokens int64,
	status string,
	source string,
) {
	f.seedUsageForProfile(t, store.DefaultProfileID, day, agent, tokens, status, source)
}

func (f *overviewFixture) seedUsageForProfile(
	t *testing.T,
	profileID string,
	day string,
	agent string,
	tokens int64,
	status string,
	source string,
) {
	t.Helper()
	update := store.TokenUsageDailyUpdate{
		ProfileID:   profileID,
		Day:         day,
		AgentName:   agent,
		TotalTokens: new(tokens),
		CostStatus:  status,
		CostSource:  source,
		UpdatedAt:   f.now,
	}
	if status == "estimated" {
		update.CostAmount = new(float64(tokens) / 1000)
		update.CostCurrency = new("USD")
	}
	if err := f.registry.UpsertTokenUsageDaily(observeTestContext(t), update); err != nil {
		t.Fatalf("UpsertTokenUsageDaily(%s/%s) error = %v", day, agent, err)
	}
}

func (f *overviewFixture) seedEvent(t *testing.T, id string, timestamp time.Time) {
	t.Helper()
	if err := f.registry.WriteEventSummary(observeTestContext(t), store.EventSummary{
		ProfileID:   store.DefaultProfileID,
		ID:          id,
		SessionID:   "sess-overview",
		AgentName:   "coder",
		WorkspaceID: "ws-overview",
		Type:        "message",
		Outcome:     "info",
		Timestamp:   timestamp,
	}); err != nil {
		t.Fatalf("WriteEventSummary(%q) error = %v", id, err)
	}
}

func TestQueryObserveOverviewValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should reject an unsupported usage window", func(t *testing.T) {
		t.Parallel()
		observer := &Observer{}
		query := OverviewQuery{
			ReadScope:       store.ReadScope{AllProfiles: true},
			Actor:           actor.Identity{Kind: actor.KindHuman, Ref: "tester"},
			UsageWindowDays: 13,
		}
		_, err := observer.QueryObserveOverview(observeTestContext(t), query)
		if err == nil || !strings.Contains(err.Error(), "unsupported usage window 13") {
			t.Fatalf("QueryObserveOverview(window 13) error = %v, want unsupported usage window 13", err)
		}
	})
}

func TestQueryObserveOverviewComposition(t *testing.T) {
	t.Parallel()

	t.Run("Should compose an honest empty overview", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)

		view, err := fixture.observer.QueryObserveOverview(observeTestContext(t), fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}

		if view.Attention.Total != 0 || len(view.Attention.Items) != 0 {
			t.Fatalf("Attention = %+v, want empty", view.Attention)
		}
		if view.Today != (OverviewToday{}) {
			t.Fatalf("Today = %+v, want zeros", view.Today)
		}
		if len(view.Outcomes.Days) != overviewOutcomeWindowDays ||
			view.Outcomes.WindowDays != overviewOutcomeWindowDays {
			t.Fatalf(
				"Outcomes.Days = %d, want %d zero-filled days",
				len(view.Outcomes.Days),
				overviewOutcomeWindowDays,
			)
		}
		if view.Outcomes.Completed != 0 || view.Outcomes.Failed != 0 ||
			view.Outcomes.Canceled != 0 || view.Outcomes.SuccessPct != 0 {
			t.Fatalf("Outcomes = %+v, want empty totals", view.Outcomes)
		}
		if view.Usage.EstimatedCost != nil || view.Usage.CostStatus != string(modelcatalog.CostStatusUnknown) {
			t.Fatalf("Usage cost = %+v/%q, want nil/unknown", view.Usage.EstimatedCost, view.Usage.CostStatus)
		}
		if view.Usage.WindowDays != 30 || !view.Usage.Truncated || view.Usage.RetentionDays != 7 {
			t.Fatalf("Usage window = %+v, want default 30 truncated by retention 7", view.Usage)
		}
		if len(view.Pulse.Buckets) != 168 {
			t.Fatalf("Pulse buckets = %d, want 168 zero-filled", len(view.Pulse.Buckets))
		}
		if view.Pulse.Busiest != nil || view.Pulse.LongestSession != nil {
			t.Fatalf("Pulse insights = %+v, want omitted", view.Pulse)
		}
		if view.Freshness.Status != freshnessStatusEmpty {
			t.Fatalf("Freshness.Status = %q, want empty", view.Freshness.Status)
		}
		if view.System.RetentionDays != 7 {
			t.Fatalf("System.RetentionDays = %d, want 7", view.System.RetentionDays)
		}
		if view.SchedulerPause.Paused {
			t.Fatalf("SchedulerPause = %+v, want unpaused", view.SchedulerPause)
		}
	})

	t.Run("Should compose today counters and outcomes from loop executions and finished sessions", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)
		ctx := observeTestContext(t)

		today := store.LocalDayStart(fixture.now, 0).Add(2 * time.Hour)
		yesterday := store.LocalDayStart(fixture.now, 1).Add(2 * time.Hour)

		fixture.seedLoopRun(t, "loop-run-a", "", "nightly-review")
		fixture.seedLoopExecution(t, &execution.Execution{
			ID: "exec-a1", LoopRunID: "loop-run-a", Kind: execution.KindWorker,
			Status: execution.StatusCompleted, EndedAt: today,
		})
		fixture.seedLoopExecution(t, &execution.Execution{
			ID: "exec-a2", LoopRunID: "loop-run-a", Kind: execution.KindWorker,
			Status: execution.StatusCompleted, EndedAt: today.Add(time.Minute),
		})
		fixture.seedLoopExecution(t, &execution.Execution{
			ID: "exec-a3", LoopRunID: "loop-run-a", Kind: execution.KindWorker,
			Status: execution.StatusFailed, EndedAt: today.Add(2 * time.Minute),
		})
		fixture.seedLoopExecution(t, &execution.Execution{
			ID: "exec-a4", LoopRunID: "loop-run-a", Kind: execution.KindGoalSegment,
			Status: execution.StatusCompleted, EndedAt: yesterday,
		})
		// Coordinator executions are control-plane scaffolding and excluded from action outcomes.
		fixture.seedLoopExecution(t, &execution.Execution{
			ID: "exec-coord", LoopRunID: "loop-run-a", Kind: execution.KindCoordinator,
			Status: execution.StatusCompleted, EndedAt: today.Add(3 * time.Minute),
		})
		fixture.seedFinishedSession(t, "sess-finished-today", "", today.Add(4*time.Minute))

		view, err := fixture.observer.QueryObserveOverview(ctx, fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}

		want := OverviewToday{RunsCompleted: 2, RunsFailed: 1, SessionsFinished: 1}
		if view.Today != want {
			t.Fatalf("Today = %+v, want %+v", view.Today, want)
		}
		if view.Outcomes.Completed != 3 || view.Outcomes.Failed != 1 || view.Outcomes.Canceled != 0 {
			t.Fatalf("Outcomes totals = %+v, want 3 completed, 1 failed", view.Outcomes)
		}
		if view.Outcomes.SuccessPct != 75 {
			t.Fatalf("Outcomes.SuccessPct = %v, want 75", view.Outcomes.SuccessPct)
		}
		if len(view.Outcomes.Days) != overviewOutcomeWindowDays {
			t.Fatalf(
				"Outcomes.Days = %d, want %d zero-filled buckets",
				len(view.Outcomes.Days),
				overviewOutcomeWindowDays,
			)
		}
	})

	t.Run("Should aggregate usage totals and roll the agent share tail into other", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)

		day := store.LocalDay(fixture.now)
		agents := []struct {
			name   string
			tokens int64
		}{
			{"writer", 500}, {"researcher", 300}, {"ops", 120}, {"publisher", 50}, {"scout", 30},
		}
		for _, agent := range agents {
			fixture.seedUsage(t, day, agent.name, agent.tokens, "estimated", "models_dev")
		}

		query := fixture.query()
		query.UsageWindowDays = 7
		view, err := fixture.observer.QueryObserveOverview(observeTestContext(t), query)
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}

		if view.Usage.TotalTokens != 1000 {
			t.Fatalf("Usage.TotalTokens = %d, want 1000", view.Usage.TotalTokens)
		}
		if view.Usage.Truncated {
			t.Fatal("Usage.Truncated = true, want false for window 7 within retention 7")
		}
		if view.Usage.EstimatedCost == nil || view.Usage.CostStatus != "estimated" || view.Usage.CostCurrency != "USD" {
			t.Fatalf(
				"Usage cost = %+v %q %q, want estimated USD total",
				view.Usage.EstimatedCost, view.Usage.CostStatus, view.Usage.CostCurrency,
			)
		}
		if len(view.Usage.AgentShare) != 4 {
			t.Fatalf("AgentShare = %+v, want top 3 plus other", view.Usage.AgentShare)
		}
		last := view.Usage.AgentShare[3]
		if last.AgentName != "other" || last.Tokens != 80 {
			t.Fatalf("AgentShare tail = %+v, want other with 80 tokens", last)
		}
	})

	t.Run("Should preserve profile ownership in usage breakdown rows", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)
		day := store.LocalDay(fixture.now)
		const (
			profileA = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
			profileB = "01ARZ3NDEKTSV4RRFFQ69G5FAW"
		)
		seedObserveProfile(t, fixture.registry, profileA, fixture.now)
		seedObserveProfile(t, fixture.registry, profileB, fixture.now)
		fixture.seedUsageForProfile(t, profileA, day, "writer", 125, "included", "none")
		fixture.seedUsageForProfile(t, profileB, day, "writer", 275, "included", "none")

		view, err := fixture.observer.QueryObserveOverview(observeTestContext(t), fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}
		if len(view.Usage.Profiles) != 2 {
			t.Fatalf("Usage.Profiles = %#v, want two profile rows", view.Usage.Profiles)
		}
		byProfile := make(map[string]int64, len(view.Usage.Profiles))
		var profileTokens int64
		for _, profile := range view.Usage.Profiles {
			if profile.ProfileName != profile.ProfileID || profile.Color != "#8E8EB5" || profile.Icon != "circle" {
				t.Fatalf("Usage profile owner = %#v, want seeded owner metadata", profile)
			}
			byProfile[profile.ProfileID] = profile.Tokens
			profileTokens += profile.Tokens
		}
		if byProfile[profileA] != 125 || byProfile[profileB] != 275 {
			t.Fatalf("Usage.Profiles = %#v, want profile token totals", view.Usage.Profiles)
		}
		if profileTokens != view.Usage.TotalTokens {
			t.Fatalf("profile tokens = %d, want overview total %d", profileTokens, view.Usage.TotalTokens)
		}

		for profileID, wantTokens := range map[string]int64{profileA: 125, profileB: 275} {
			query := fixture.query()
			query.ReadScope = store.ReadScope{ProfileID: profileID}
			scoped, err := fixture.observer.QueryObserveOverview(observeTestContext(t), query)
			if err != nil {
				t.Fatalf("QueryObserveOverview(%s) error = %v", profileID, err)
			}
			if len(scoped.Usage.Profiles) != 1 || scoped.Usage.Profiles[0].ProfileID != profileID ||
				scoped.Usage.Profiles[0].Tokens != wantTokens || scoped.Usage.TotalTokens != wantTokens {
				t.Fatalf("scoped usage for %s = %#v, want only %d tokens", profileID, scoped.Usage, wantTokens)
			}
		}
	})

	t.Run("Should degrade usage cost to unknown across mixed provenance groups", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)

		day := store.LocalDay(fixture.now)
		fixture.seedUsage(t, day, "writer", 100, "estimated", "models_dev")
		fixture.seedUsage(t, day, "native", 50, "included", "none")

		view, err := fixture.observer.QueryObserveOverview(observeTestContext(t), fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}
		if view.Usage.EstimatedCost != nil || view.Usage.CostStatus != "unknown" {
			t.Fatalf(
				"Usage cost = %+v %q, want nil/unknown for mixed provenance",
				view.Usage.EstimatedCost, view.Usage.CostStatus,
			)
		}
		if view.Usage.TotalTokens != 150 {
			t.Fatalf("Usage.TotalTokens = %d, want tokens preserved at 150", view.Usage.TotalTokens)
		}
	})

	t.Run("Should surface the busiest pulse bucket and current freshness", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)

		slot := store.LocalDayStart(fixture.now, 1).Add(14 * time.Hour)
		local := slot.In(time.Local)
		fixture.seedEvent(t, "evt-1", slot)
		fixture.seedEvent(t, "evt-2", slot.Add(5*time.Minute))
		fixture.seedEvent(t, "evt-3", slot.Add(26*time.Hour))

		view, err := fixture.observer.QueryObserveOverview(observeTestContext(t), fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}
		if view.Pulse.Busiest == nil {
			t.Fatal("Pulse.Busiest = nil, want the seeded slot")
		}
		if view.Pulse.Busiest.Weekday != int(local.Weekday()) || view.Pulse.Busiest.Hour != local.Hour() {
			t.Fatalf(
				"Pulse.Busiest = %+v, want weekday %d hour %d",
				view.Pulse.Busiest, int(local.Weekday()), local.Hour(),
			)
		}
		if view.Pulse.Busiest.Events != 2 {
			t.Fatalf("Pulse.Busiest.Events = %d, want 2", view.Pulse.Busiest.Events)
		}
		if view.Freshness.Status == freshnessStatusEmpty {
			t.Fatal("Freshness.Status = empty, want a non-empty status with seeded events")
		}
	})

	t.Run("Should surface scheduler pause state in overview", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)
		ctx := observeTestContext(t)

		if _, err := fixture.registry.SetSchedulerPaused(ctx, "human:tester", "maintenance"); err != nil {
			t.Fatalf("SetSchedulerPaused() error = %v", err)
		}
		pausedView, err := fixture.observer.QueryObserveOverview(ctx, fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview(paused) error = %v", err)
		}
		if !pausedView.SchedulerPause.Paused || pausedView.SchedulerPause.PausedBy != "human:tester" ||
			pausedView.SchedulerPause.Reason != "maintenance" {
			t.Fatalf("SchedulerPause = %+v, want paused by human:tester for maintenance", pausedView.SchedulerPause)
		}

		if _, err := fixture.registry.SetSchedulerResumed(ctx); err != nil {
			t.Fatalf("SetSchedulerResumed() error = %v", err)
		}
		resumedView, err := fixture.observer.QueryObserveOverview(ctx, fixture.query())
		if err != nil {
			t.Fatalf("QueryObserveOverview(resumed) error = %v", err)
		}
		if resumedView.SchedulerPause.Paused {
			t.Fatalf("SchedulerPause = %+v, want resumed", resumedView.SchedulerPause)
		}
	})

	t.Run("Should capture an empty attention snapshot when acknowledgement profile is set", func(t *testing.T) {
		t.Parallel()
		fixture := newOverviewFixture(t)
		query := fixture.query()
		query.AcknowledgementProfileID = store.DefaultProfileID

		view, err := fixture.observer.QueryObserveOverview(observeTestContext(t), query)
		if err != nil {
			t.Fatalf("QueryObserveOverview() error = %v", err)
		}
		if view.Attention.Snapshot == "" {
			t.Fatal("Attention.Snapshot = empty, want captured snapshot id")
		}
		if view.Attention.Total != 0 || len(view.Attention.Items) != 0 {
			t.Fatalf("Attention = %+v, want empty items", view.Attention)
		}
	})
}
