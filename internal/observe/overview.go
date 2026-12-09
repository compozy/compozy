package observe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// OverviewStore is the aggregate persistence capability behind the home overview.
type OverviewStore interface {
	UpsertTokenUsageDaily(ctx context.Context, update store.TokenUsageDailyUpdate) error
	ListTokenUsageByDay(ctx context.Context, query store.OverviewDayQuery) ([]store.TokenUsageDay, error)
	ListTokenUsageByAgent(ctx context.Context, query store.OverviewDayQuery) ([]store.TokenUsageAgentTotal, error)
	ListTokenUsageByProfile(ctx context.Context, query store.OverviewDayQuery) ([]store.TokenUsageProfileTotal, error)
	SumTokenUsageCost(ctx context.Context, query store.OverviewDayQuery) ([]store.TokenUsageCostGroup, error)
	CountLoopExecutionOutcomesByDay(
		ctx context.Context,
		query store.OverviewSinceQuery,
	) ([]store.TaskRunOutcomeDay, error)
	SummarizeFinishedSessions(
		ctx context.Context,
		query globaldb.FinishedSessionSummaryQuery,
	) (globaldb.FinishedSessionSummary, error)
	CountEventsByHourWeekday(
		ctx context.Context,
		query store.OverviewSinceQuery,
	) ([]store.EventHourWeekdayBucket, error)
	LatestEventSummaryAt(ctx context.Context, query store.OverviewWorkspaceQuery) (time.Time, error)
	CountHookDispatchesSince(ctx context.Context, query store.OverviewSinceQuery) (store.HookDispatchCounts, error)
	LongestUserSessionSince(ctx context.Context, query store.OverviewSinceQuery) (*store.LongestSessionSample, error)
	GetSchedulerPause(ctx context.Context) (globaldb.SchedulerPauseState, error)
}

var _ OverviewStore = (*globaldb.GlobalDB)(nil)

// QueryObserveOverview composes the home overview read model (global by default,
// optionally workspace-scoped).
func (o *Observer) QueryObserveOverview(ctx context.Context, query OverviewQuery) (OverviewView, error) {
	if ctx == nil {
		return OverviewView{}, errors.New("observe: overview context is required")
	}
	if err := query.Validate(); err != nil {
		return OverviewView{}, err
	}
	overviewStore, ok := o.registry.(OverviewStore)
	if !ok {
		return OverviewView{}, errors.New("observe: overview store is not configured")
	}

	now := o.now()
	parts, err := o.fetchOverviewParts(ctx, overviewStore, query, now)
	if err != nil {
		return OverviewView{}, err
	}
	outcomeDays := zeroFilledOutcomeDays(parts.rawOutcomes, now, overviewOutcomeWindowDays)

	return OverviewView{
		GeneratedAt: now.UTC(),
		Attention:   parts.attention,
		Today:       overviewToday(outcomeDays, parts.finishedToday, store.LocalDay(now)),
		Outcomes:    overviewOutcomes(outcomeDays, overviewOutcomeWindowDays),
		Usage:       parts.usage,
		Pulse:       parts.pulse,
		System: OverviewSystem{
			HookRunsToday:     parts.hooks.Runs,
			HookFailuresToday: parts.hooks.Failures,
			RetentionDays:     o.retention.RetentionDays,
		},
		Freshness:      parts.freshness,
		SchedulerPause: schedulerPauseHealthFromState(parts.schedulerPause),
	}, nil
}

// overviewParts holds the independently-fetched pieces of one overview read.
type overviewParts struct {
	attention      OverviewAttention
	rawOutcomes    []store.TaskRunOutcomeDay
	finishedToday  globaldb.FinishedSessionSummary
	usage          OverviewUsage
	pulse          OverviewPulse
	hooks          store.HookDispatchCounts
	freshness      OverviewFreshness
	schedulerPause globaldb.SchedulerPauseState
}

// fetchOverviewParts fans the independent store reads out over one errgroup so
// their round-trips overlap; each goroutine writes a distinct field.
func (o *Observer) fetchOverviewParts(
	ctx context.Context,
	overviewStore OverviewStore,
	query OverviewQuery,
	now time.Time,
) (overviewParts, error) {
	todayStart := store.LocalDayStart(now, 0)
	var parts overviewParts
	group, gctx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		parts.attention, err = o.overviewAttention(gctx, query)
		return err
	})
	group.Go(func() error {
		return fetchOverviewWorkParts(gctx, overviewStore, query, now, todayStart, &parts)
	})
	group.Go(func() (err error) {
		parts.usage, err = o.overviewUsage(gctx, overviewStore, query, now)
		return err
	})
	group.Go(func() (err error) {
		parts.pulse, err = o.overviewPulse(gctx, overviewStore, query, now)
		return err
	})
	group.Go(func() (err error) {
		parts.freshness, err = o.overviewFreshness(gctx, overviewStore, query.ReadScope, query.WorkspaceID, now)
		return err
	})
	group.Go(func() error {
		return fetchOverviewSystemParts(gctx, overviewStore, query, todayStart, &parts)
	})
	if err := group.Wait(); err != nil {
		return overviewParts{}, err
	}
	return parts, nil
}

func fetchOverviewWorkParts(
	ctx context.Context,
	overviewStore OverviewStore,
	query OverviewQuery,
	now time.Time,
	todayStart time.Time,
	parts *overviewParts,
) error {
	outcomes, err := overviewStore.CountLoopExecutionOutcomesByDay(ctx, store.OverviewSinceQuery{
		ReadScope:   query.ReadScope,
		WorkspaceID: query.WorkspaceID,
		Since:       store.LocalDayStart(now, overviewOutcomeWindowDays-1),
	})
	if err != nil {
		return fmt.Errorf("observe: query loop execution outcomes: %w", err)
	}
	finished, err := overviewStore.SummarizeFinishedSessions(ctx, finishedSessionSummaryQuery(query, todayStart))
	if err != nil {
		return fmt.Errorf("observe: query finished sessions today: %w", err)
	}
	parts.rawOutcomes = outcomes
	parts.finishedToday = finished
	return nil
}

func fetchOverviewSystemParts(
	ctx context.Context,
	overviewStore OverviewStore,
	query OverviewQuery,
	todayStart time.Time,
	parts *overviewParts,
) error {
	hooks, err := overviewStore.CountHookDispatchesSince(ctx, store.OverviewSinceQuery{
		ReadScope:   query.ReadScope,
		WorkspaceID: query.WorkspaceID,
		Since:       todayStart,
	})
	if err != nil {
		return fmt.Errorf("observe: count hook dispatches today: %w", err)
	}
	pause, err := overviewStore.GetSchedulerPause(ctx)
	if err != nil {
		return fmt.Errorf("observe: read scheduler pause state: %w", err)
	}
	parts.hooks = hooks
	parts.schedulerPause = pause
	return nil
}

func finishedSessionSummaryQuery(query OverviewQuery, since time.Time) globaldb.FinishedSessionSummaryQuery {
	workspaceID := strings.TrimSpace(query.WorkspaceID)
	allWorkspaces := query.AllWorkspaces || (workspaceID == "" && len(query.WorkspaceIDs) == 0)
	return globaldb.FinishedSessionSummaryQuery{
		ReadScope: actor.ReadScope{
			ProfileID:   query.ReadScope.ProfileID,
			AllProfiles: query.ReadScope.AllProfiles,
		},
		WorkspaceID:   workspaceID,
		AllWorkspaces: allWorkspaces,
		WorkspaceIDs:  query.WorkspaceIDs,
		EndedSince:    since,
	}
}

func overviewToday(
	outcomeDays []store.TaskRunOutcomeDay,
	finishedToday globaldb.FinishedSessionSummary,
	today string,
) OverviewToday {
	summary := OverviewToday{}
	for _, day := range outcomeDays {
		if day.Day != today {
			continue
		}
		summary.RunsCompleted = day.Completed
		summary.RunsFailed = day.Failed
	}
	for _, day := range finishedToday.Days {
		if day.Date != today {
			continue
		}
		summary.SessionsFinished += int(day.Finished)
	}
	return summary
}

func overviewOutcomes(days []store.TaskRunOutcomeDay, windowDays int) OverviewOutcomes {
	outcomes := OverviewOutcomes{WindowDays: windowDays, Days: days}
	for _, day := range days {
		outcomes.Completed += day.Completed
		outcomes.Failed += day.Failed
		outcomes.Canceled += day.Canceled
	}
	total := outcomes.Completed + outcomes.Failed + outcomes.Canceled
	if total > 0 {
		outcomes.SuccessPct = 100 * float64(outcomes.Completed) / float64(total)
	}
	return outcomes
}

// zeroFilledOutcomeDays densifies the sparse daily outcome rows into one row per
// daemon-local day across the fixed window so fixed-window chart and CLI consumers
// render the labeled window, not just the days that happened to have terminal runs.
func zeroFilledOutcomeDays(
	counted []store.TaskRunOutcomeDay,
	now time.Time,
	windowDays int,
) []store.TaskRunOutcomeDay {
	byDay := make(map[string]store.TaskRunOutcomeDay, len(counted))
	for _, day := range counted {
		byDay[day.Day] = day
	}
	days := make([]store.TaskRunOutcomeDay, 0, windowDays)
	for offset := windowDays - 1; offset >= 0; offset-- {
		date := store.LocalDay(store.LocalDayStart(now, offset))
		day := store.TaskRunOutcomeDay{Day: date}
		if existing, ok := byDay[date]; ok {
			day = existing
			day.Day = date
		}
		days = append(days, day)
	}
	return days
}
