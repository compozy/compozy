package globaldb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// FinishedSessionSummaryQuery scopes finished-session counts for overview reads.
type FinishedSessionSummaryQuery struct {
	ReadScope       actor.ReadScope
	WorkspaceID     string
	AllWorkspaces   bool
	WorkspaceIDs    []string
	EndedSince      time.Time
	TZOffsetMinutes *int
}

// FinishedSessionDay aggregates finished normal sessions for one daemon-local date.
type FinishedSessionDay struct {
	Date     string
	Finished int64
}

// FinishedSessionSummary reports daily finished-session buckets for the requested scope.
type FinishedSessionSummary struct {
	Days []FinishedSessionDay
}

// UpsertTokenUsageDaily merges one turn of token usage into the daily rollup bucket.
func (g *ObserveRepo) UpsertTokenUsageDaily(ctx context.Context, update store.TokenUsageDailyUpdate) error {
	if err := g.checkReady(ctx, "upsert token usage daily"); err != nil {
		return err
	}
	if err := update.Validate(); err != nil {
		return err
	}
	params := g.tokenUsageDailyParams(update)
	if err := g.writeBackground(ctx, "upsert token usage daily", func(ctx context.Context, tx *store.WriteTx) error {
		return sqlcgen.New(tx).UpsertTokenUsageDaily(ctx, params)
	}); err != nil {
		return fmt.Errorf("store: upsert token usage daily for day %q: %w", update.Day, err)
	}
	return nil
}

func (g *ObserveRepo) tokenUsageDailyParams(update store.TokenUsageDailyUpdate) sqlcgen.UpsertTokenUsageDailyParams {
	if update.UpdatedAt.IsZero() {
		update.UpdatedAt = g.now()
	}
	if update.Turns <= 0 {
		update.Turns = 1
	}
	return sqlcgen.UpsertTokenUsageDailyParams{
		ProfileID:    strings.TrimSpace(update.ProfileID),
		Day:          strings.TrimSpace(update.Day),
		WorkspaceID:  strings.TrimSpace(update.WorkspaceID),
		AgentName:    strings.TrimSpace(update.AgentName),
		InputTokens:  overviewTokenDelta(update.InputTokens),
		OutputTokens: overviewTokenDelta(update.OutputTokens),
		TotalTokens:  overviewTokenDelta(update.TotalTokens),
		TotalCost:    nullableObserveFloat64(update.CostAmount),
		CostCurrency: nullableObserveStringPointer(update.CostCurrency),
		CostStatus:   update.CostStatus,
		CostSource:   update.CostSource,
		TurnCount:    update.Turns,
		UpdatedAt:    store.FormatTimestamp(update.UpdatedAt),
	}
}

// ListTokenUsageByDay returns summed daily token usage inside the rollup window.
func (g *ObserveRepo) ListTokenUsageByDay(
	ctx context.Context,
	query store.OverviewDayQuery,
) ([]store.TokenUsageDay, error) {
	if err := g.checkReady(ctx, "list token usage by day"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	return g.queryTokenUsageDays(ctx, query)
}

// ListTokenUsageByAgent returns summed per-agent token usage inside the rollup window.
func (g *ObserveRepo) ListTokenUsageByAgent(
	ctx context.Context,
	query store.OverviewDayQuery,
) ([]store.TokenUsageAgentTotal, error) {
	if err := g.checkReady(ctx, "list token usage by agent"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}

	return g.queryTokenUsageAgents(ctx, query)
}

// ListTokenUsageByProfile returns owner-labeled usage buckets inside the rollup window.
func (g *ObserveRepo) ListTokenUsageByProfile(
	ctx context.Context,
	query store.OverviewDayQuery,
) ([]store.TokenUsageProfileTotal, error) {
	if err := g.checkReady(ctx, "list token usage by profile"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	return g.queryTokenUsageProfiles(ctx, query)
}

// SumTokenUsageCost returns provenance-grouped cost totals inside the rollup window.
func (g *ObserveRepo) SumTokenUsageCost(
	ctx context.Context,
	query store.OverviewDayQuery,
) ([]store.TokenUsageCostGroup, error) {
	if err := g.checkReady(ctx, "sum token usage cost"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}

	return g.queryTokenUsageCosts(ctx, query)
}

// CountLoopExecutionOutcomesByDay returns terminal worker and goal-segment outcomes per local day.
func (g *ObserveRepo) CountLoopExecutionOutcomesByDay(
	ctx context.Context,
	query store.OverviewSinceQuery,
) ([]store.TaskRunOutcomeDay, error) {
	if err := g.checkReady(ctx, "count loop execution outcomes by day"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}

	return g.queryLoopExecutionOutcomeDays(ctx, query)
}

// SummarizeFinishedSessions returns normal stopped-session counts per daemon-local day.
func (g *ObserveRepo) SummarizeFinishedSessions(
	ctx context.Context,
	query FinishedSessionSummaryQuery,
) (FinishedSessionSummary, error) {
	if err := g.checkReady(ctx, "summarize finished sessions"); err != nil {
		return FinishedSessionSummary{}, err
	}
	if err := query.ReadScope.Validate(); err != nil {
		return FinishedSessionSummary{}, err
	}
	if query.EndedSince.IsZero() {
		return FinishedSessionSummary{}, fmt.Errorf("store: finished session summary requires ended_since")
	}
	if query.TZOffsetMinutes != nil {
		offset := *query.TZOffsetMinutes
		if offset < execution.MinTZOffsetMinutes || offset > execution.MaxTZOffsetMinutes {
			return FinishedSessionSummary{}, fmt.Errorf(
				"%w: tz_offset_minutes must be between %d and %d",
				execution.ErrValidation, execution.MinTZOffsetMinutes, execution.MaxTZOffsetMinutes,
			)
		}
	}

	return g.queryFinishedSessionSummary(ctx, query)
}

// CountEventsByHourWeekday returns hour-by-weekday session event counts inside the window.
func (g *ObserveRepo) CountEventsByHourWeekday(
	ctx context.Context,
	query store.OverviewSinceQuery,
) ([]store.EventHourWeekdayBucket, error) {
	if err := g.checkReady(ctx, "count events by hour and weekday"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}

	return g.queryEventHourWeekdays(ctx, query)
}

// LatestEventSummaryAt returns the newest event summary timestamp, zero when none exist.
func (g *ObserveRepo) LatestEventSummaryAt(
	ctx context.Context,
	query store.OverviewWorkspaceQuery,
) (time.Time, error) {
	if err := g.checkReady(ctx, "latest event summary timestamp"); err != nil {
		return time.Time{}, err
	}
	if err := query.Validate(); err != nil {
		return time.Time{}, err
	}
	return g.queryLatestEventSummaryAt(ctx, query)
}

// CountHookDispatchesSince counts hook dispatch completions and failures inside the window.
func (g *ObserveRepo) CountHookDispatchesSince(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (store.HookDispatchCounts, error) {
	if err := g.checkReady(ctx, "count hook dispatches"); err != nil {
		return store.HookDispatchCounts{}, err
	}
	if err := query.Validate(); err != nil {
		return store.HookDispatchCounts{}, err
	}

	return g.queryHookDispatchCounts(ctx, query)
}

// LongestUserSessionSince returns the longest user session started inside the window, nil when none.
func (g *ObserveRepo) LongestUserSessionSince(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (*store.LongestSessionSample, error) {
	if err := g.checkReady(ctx, "longest user session"); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}

	return g.queryLongestUserSession(ctx, query)
}

// overviewTokenDelta treats a nil delta as a zero contribution; negative deltas
// are rejected upstream by TokenUsageDailyUpdate.Validate.
func overviewTokenDelta(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}
