package globaldb

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

// eventSummaryTallyKey selects one hour of one local day. The heat map groups the days by weekday.
type eventSummaryTallyKey struct {
	profileID   string
	workspaceID string
	day         string
	weekday     int
	hour        int
}

type eventSummaryTally struct {
	sessionEvents int
	hookRuns      int
	hookFailures  int
}

type eventSummaryTallyCounts map[eventSummaryTallyKey]eventSummaryTally

// eventSummaryTallies counts the telemetry ledger incrementally. The ledger is append-only and its
// sequence grows with each commit, so a refresh reads only the rows above the last head. The counts
// belong to local days: each window selects its days, and a new day needs no new read. Visibility rules
// stay out of the counts: each read applies the current deleted scopes and archived workspaces.
type eventSummaryTallies struct {
	// gate guards the other fields.
	gate chan struct{}
	// counts holds every row from start up to the sequence head. It is nil before the first read.
	counts eventSummaryTallyCounts
	start  time.Time
	head   int64
	// span is the longest requested window in days. Days that leave it also leave the counts.
	span int
	// sweptBefore is a retention cutoff that the counts do not follow yet.
	sweptBefore time.Time
}

func newEventSummaryTallies() *eventSummaryTallies {
	return &eventSummaryTallies{gate: make(chan struct{}, 1)}
}

const (
	eventSummaryTallySelect = `SELECT profile_id, workspace_id, strftime('%Y-%m-%d', at, 'localtime'),
		CAST(strftime('%w', at, 'localtime') AS INTEGER), CAST(strftime('%H', at, 'localtime') AS INTEGER),
		SUM(session_events), SUM(hook_runs), SUM(hook_failures), MAX(head)
	FROM (
		SELECT profile_id, workspace_id, MIN(timestamp) AS at, MAX(seq) AS head,
			COUNT(*) FILTER (WHERE session_id <> '') AS session_events,
			COUNT(*) FILTER (WHERE type = 'hook.dispatch.complete') AS hook_runs,
			COUNT(*) FILTER (WHERE type = 'hook.dispatch.complete' AND outcome = 'failure') AS hook_failures
		FROM telemetry.event_summaries AS e`
	// One local-time conversion for each minute replaces three conversions for each row.
	eventSummaryTallyGroup = ` AND NOT EXISTS (
            SELECT 1 FROM main.telemetry_deleted_sessions ds WHERE ds.session_id = e.session_id
        )
		GROUP BY profile_id, workspace_id, substr(timestamp, 1, 16)
	) GROUP BY 1, 2, 3, 4, 5`
	eventSummaryTallyFill = eventSummaryTallySelect +
		` INDEXED BY idx_summaries_timestamp WHERE timestamp >= ?` + eventSummaryTallyGroup
	// NOT INDEXED keeps the primary key, which finds the rows above the head.
	eventSummaryTallyAdvance = eventSummaryTallySelect +
		` NOT INDEXED WHERE seq > ? AND timestamp >= ?` + eventSummaryTallyGroup
	// eventSummaryTallyRange counts a part of the time that an earlier read passed already.
	eventSummaryTallyRange = eventSummaryTallySelect +
		` INDEXED BY idx_summaries_timestamp WHERE timestamp >= ? AND timestamp < ? AND seq <= ?` +
		eventSummaryTallyGroup
)

// visibleEventSummaryTallies returns the counts that the query may see, keyed by weekday and hour.
// It selects complete local days: a window starts at the local midnight of its first day.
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
	if err := g.refreshEventSummaryTallies(ctx, store.LocalDayStart(query.Since, 0)); err != nil {
		return nil, err
	}
	hiddenProfiles, hiddenWorkspaces, err := g.hiddenEventSummaryScopes(ctx, query.WorkspaceID)
	if err != nil {
		return nil, err
	}
	profileID, workspaceID := strings.TrimSpace(query.ReadScope.ProfileID), strings.TrimSpace(query.WorkspaceID)
	firstDay := store.LocalDay(query.Since)
	visible := make(map[[2]int]eventSummaryTally)
	for key, tally := range g.tallies.counts {
		if key.day < firstDay ||
			(!query.ReadScope.AllProfiles && key.profileID != profileID) ||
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

func (c eventSummaryTallyCounts) merge(added eventSummaryTallyCounts) {
	for key, tally := range added {
		c[key] = c[key].add(tally)
	}
}

func (c eventSummaryTallyCounts) dropDaysBefore(day string) {
	maps.DeleteFunc(c, func(key eventSummaryTallyKey, _ eventSummaryTally) bool { return key.day < day })
}

// refreshEventSummaryTallies runs under the gate. It makes the counts equal to a complete read of the
// ledger from start, and each step keeps the counts valid when a later step fails.
func (g *ObserveRepo) refreshEventSummaryTallies(ctx context.Context, start time.Time) error {
	tallies := g.tallies
	tallies.follow(g.telemetry.TakeDeletions())
	if tallies.counts == nil {
		// A window without rows also gets a head, so the next refresh does not read all older rows.
		before, err := g.telemetry.EventSummaryHeadSequence(ctx)
		if err != nil {
			return fmt.Errorf("store: read event summary head: %w", err)
		}
		counts, head, err := g.readEventSummaryTallies(ctx, eventSummaryTallyFill, store.FormatTimestamp(start))
		if err != nil {
			return err
		}
		tallies.counts, tallies.start, tallies.head = counts, start, max(before, head)
		tallies.sweptBefore = time.Time{}
		tallies.keepSpan(g.now(), start)
		return nil
	}
	if start.Before(tallies.start) {
		older, _, err := g.readEventSummaryTallies(
			ctx, eventSummaryTallyRange,
			store.FormatTimestamp(start), store.FormatTimestamp(tallies.start), tallies.head,
		)
		if err != nil {
			return err
		}
		tallies.counts.merge(older)
		tallies.start = start
	}
	if err := g.recountSweptEventSummaries(ctx); err != nil {
		return err
	}
	added, head, err := g.readEventSummaryTallies(
		ctx, eventSummaryTallyAdvance, tallies.head, store.FormatTimestamp(tallies.start),
	)
	if err != nil {
		return err
	}
	tallies.counts.merge(added)
	tallies.head = max(tallies.head, head)
	tallies.keepSpan(g.now(), start)
	return nil
}

// follow removes the counts of deleted scopes. A scope that a new registration uses again must not show
// the counts of its deleted rows.
func (t *eventSummaryTallies) follow(deletions telemetrydb.Deletions) {
	if deletions.SweptBefore.After(t.sweptBefore) {
		t.sweptBefore = deletions.SweptBefore
	}
	if deletions.Incomplete {
		t.counts = nil
		return
	}
	for _, scope := range deletions.Scopes {
		if scope.Kind == "session" {
			// Hourly buckets do not keep session IDs. Rebuild them after a session purge.
			t.counts = nil
			return
		}
		if t.head > scope.HeadSequence {
			// The counts passed the deletion, so they can contain rows of the scope that still exist.
			t.counts = nil
			return
		}
		maps.DeleteFunc(t.counts, func(key eventSummaryTallyKey, _ eventSummaryTally) bool {
			if scope.Kind == "workspace" {
				return key.workspaceID == scope.ID
			}
			return key.profileID == scope.ID
		})
	}
}

// recountSweptEventSummaries reads the days up to the retention cutoff again. The sweep deleted most of
// these rows, so the read is small.
func (g *ObserveRepo) recountSweptEventSummaries(ctx context.Context) error {
	tallies := g.tallies
	if !tallies.sweptBefore.After(tallies.start) {
		tallies.sweptBefore = time.Time{}
		return nil
	}
	end := store.LocalDayStart(tallies.sweptBefore, -1)
	left, _, err := g.readEventSummaryTallies(
		ctx, eventSummaryTallyRange,
		store.FormatTimestamp(tallies.start), store.FormatTimestamp(end), tallies.head,
	)
	if err != nil {
		return err
	}
	tallies.counts.dropDaysBefore(store.LocalDay(end))
	tallies.counts.merge(left)
	tallies.sweptBefore = time.Time{}
	return nil
}

// keepSpan removes the days that no window can select again.
func (t *eventSummaryTallies) keepSpan(now, start time.Time) {
	today := store.LocalDayStart(now, 0)
	// A day has 23 or 25 hours when the local time changes.
	t.span = max(t.span, int(math.Round(today.Sub(start).Hours()/24)))
	if oldest := store.LocalDayStart(now, t.span); oldest.After(t.start) {
		t.counts.dropDaysBefore(store.LocalDay(oldest))
		t.start = oldest
	}
}

// readEventSummaryTallies returns the counts of one statement and the last sequence that it counted.
func (g *ObserveRepo) readEventSummaryTallies(
	ctx context.Context,
	statement string,
	args ...any,
) (eventSummaryTallyCounts, int64, error) {
	// dynamic-sql: the attached telemetry schema exists only on the read pool, outside the sqlc catalog.
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: tally event summaries: %w", err)
	}
	counts := make(eventSummaryTallyCounts)
	var head int64
	for rows.Next() {
		var key eventSummaryTallyKey
		var tally eventSummaryTally
		var last int64
		if scanErr := rows.Scan(
			&key.profileID, &key.workspaceID, &key.day, &key.weekday, &key.hour,
			&tally.sessionEvents, &tally.hookRuns, &tally.hookFailures, &last,
		); scanErr != nil {
			return nil, 0, joinRowsCloseError(
				rows,
				fmt.Errorf("store: scan event summary tally: %w", scanErr),
				"event tally",
			)
		}
		counts[key] = tally
		head = max(head, last)
	}
	if err := joinRowsCloseError(rows, rows.Err(), "event tally"); err != nil {
		return nil, 0, err
	}
	return counts, head, nil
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
