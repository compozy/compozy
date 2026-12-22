package globaldb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// maxEventSummaryTallyWindows covers the two overview windows across one local midnight.
const maxEventSummaryTallyWindows = 4

type eventSummaryTallyKey struct {
	profileID   string
	workspaceID string
	weekday     int
	hour        int
}

type eventSummaryTally struct {
	sessionEvents int
	hookRuns      int
	hookFailures  int
}

// eventSummaryTallyWindow holds the counts of every row since one lower bound, up to head.
type eventSummaryTallyWindow struct {
	head      int64
	deletions int64
	counts    map[eventSummaryTallyKey]eventSummaryTally
	usedAt    time.Time
}

// eventSummaryTallies counts the telemetry ledger incrementally. The ledger is append-only and
// its sequence grows with each commit, so a refresh reads only the rows above the last head. A
// physical delete changes the deletion generation and discards the counts. Visibility rules stay
// out of the counts: each read applies the current deleted scopes and archived workspaces.
type eventSummaryTallies struct {
	gate    chan struct{}
	windows map[string]*eventSummaryTallyWindow
}

func newEventSummaryTallies() *eventSummaryTallies {
	return &eventSummaryTallies{
		gate:    make(chan struct{}, 1),
		windows: make(map[string]*eventSummaryTallyWindow),
	}
}

const (
	eventSummaryTallySelect = `SELECT profile_id, workspace_id,
		CAST(strftime('%w', at, 'localtime') AS INTEGER), CAST(strftime('%H', at, 'localtime') AS INTEGER),
		SUM(session_events), SUM(hook_runs), SUM(hook_failures), MAX(head)
	FROM (
		SELECT profile_id, workspace_id, MIN(timestamp) AS at, MAX(seq) AS head,
			COUNT(*) FILTER (WHERE session_id <> '') AS session_events,
			COUNT(*) FILTER (WHERE type = 'hook.dispatch.complete') AS hook_runs,
			COUNT(*) FILTER (WHERE type = 'hook.dispatch.complete' AND outcome = 'failure') AS hook_failures
		FROM telemetry.event_summaries WHERE `
	// One local-time conversion for each minute replaces two conversions for each row.
	eventSummaryTallyGroup = ` GROUP BY profile_id, workspace_id, substr(timestamp, 1, 16)
	) GROUP BY 1, 2, 3, 4`
	eventSummaryTallyFill    = eventSummaryTallySelect + `timestamp >= ?` + eventSummaryTallyGroup
	eventSummaryTallyAdvance = eventSummaryTallySelect + `seq > ? AND +timestamp >= ?` + eventSummaryTallyGroup
)

// visibleEventSummaryTallies returns the counts that the query may see, keyed by weekday and hour.
func (g *ObserveRepo) visibleEventSummaryTallies(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (map[[2]int]eventSummaryTally, error) {
	select {
	case g.tallies.gate <- struct{}{}:
		defer func() { <-g.tallies.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	counts, err := g.refreshEventSummaryTallies(ctx, store.FormatTimestamp(query.Since))
	if err != nil {
		return nil, err
	}
	hiddenProfiles, hiddenWorkspaces, err := g.hiddenEventSummaryScopes(ctx, query.WorkspaceID)
	if err != nil {
		return nil, err
	}
	profileID, workspaceID := strings.TrimSpace(query.ReadScope.ProfileID), strings.TrimSpace(query.WorkspaceID)
	visible := make(map[[2]int]eventSummaryTally)
	for key, tally := range counts {
		if (!query.ReadScope.AllProfiles && key.profileID != profileID) ||
			(workspaceID != "" && key.workspaceID != workspaceID) ||
			hiddenProfiles[key.profileID] || hiddenWorkspaces[key.workspaceID] {
			continue
		}
		slot := [2]int{key.weekday, key.hour}
		visible[slot] = visible[slot].add(tally)
	}
	return visible, nil
}

func (t eventSummaryTally) add(other eventSummaryTally) eventSummaryTally {
	return eventSummaryTally{
		sessionEvents: t.sessionEvents + other.sessionEvents,
		hookRuns:      t.hookRuns + other.hookRuns,
		hookFailures:  t.hookFailures + other.hookFailures,
	}
}

// refreshEventSummaryTallies runs under the gate and publishes a window only after a full read.
func (g *ObserveRepo) refreshEventSummaryTallies(
	ctx context.Context,
	since string,
) (counts map[eventSummaryTallyKey]eventSummaryTally, err error) {
	deletions := g.telemetry.DeletionGeneration()
	window := g.tallies.windows[since]
	if window == nil || window.deletions != deletions {
		window = &eventSummaryTallyWindow{
			deletions: deletions,
			counts:    make(map[eventSummaryTallyKey]eventSummaryTally),
		}
	}
	statement, args := eventSummaryTallyFill, []any{since}
	if window.head > 0 {
		statement, args = eventSummaryTallyAdvance, []any{window.head, since}
	}
	// dynamic-sql: the attached telemetry schema exists only on the read pool, outside the sqlc catalog.
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: tally event summaries: %w", err)
	}
	head := window.head
	added := make(map[eventSummaryTallyKey]eventSummaryTally)
	for rows.Next() {
		var key eventSummaryTallyKey
		var tally eventSummaryTally
		var last int64
		if scanErr := rows.Scan(
			&key.profileID, &key.workspaceID, &key.weekday, &key.hour,
			&tally.sessionEvents, &tally.hookRuns, &tally.hookFailures, &last,
		); scanErr != nil {
			return nil, joinRowsCloseError(
				rows,
				fmt.Errorf("store: scan event summary tally: %w", scanErr),
				"event tally",
			)
		}
		added[key] = tally
		head = max(head, last)
	}
	if err := joinRowsCloseError(rows, rows.Err(), "event tally"); err != nil {
		return nil, err
	}
	for key, tally := range added {
		window.counts[key] = window.counts[key].add(tally)
	}
	window.head, window.usedAt = head, time.Now()
	g.tallies.publish(since, window)
	return window.counts, nil
}

func (t *eventSummaryTallies) publish(since string, window *eventSummaryTallyWindow) {
	t.windows[since] = window
	if len(t.windows) <= maxEventSummaryTallyWindows {
		return
	}
	oldest := since
	for key, candidate := range t.windows {
		if candidate.usedAt.Before(t.windows[oldest].usedAt) {
			oldest = key
		}
	}
	delete(t.windows, oldest)
}

// hiddenEventSummaryScopes mirrors the event_summaries read view and ActiveWorkspaceClause.
func (g *ObserveRepo) hiddenEventSummaryScopes(
	ctx context.Context,
	workspaceID string,
) (profiles, workspaces map[string]bool, err error) {
	scopes, err := g.readQueries.ListTelemetryDeletedScopes(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("store: list deleted telemetry scopes: %w", err)
	}
	profiles, workspaces = make(map[string]bool), make(map[string]bool)
	for _, scope := range scopes {
		if scope.Kind == "workspace" {
			workspaces[scope.ScopeID] = true
		} else {
			profiles[scope.ScopeID] = true
		}
	}
	if strings.TrimSpace(workspaceID) != "" {
		return profiles, workspaces, nil
	}
	archived, err := g.readQueries.ListWorkspaces(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("store: list archived workspaces: %w", err)
	}
	for _, workspace := range archived {
		if workspace.ArchivedAt.Valid {
			workspaces[workspace.ID] = true
		}
	}
	return profiles, workspaces, nil
}
