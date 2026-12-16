package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (g *ObserveRepo) queryTokenUsageDays(
	ctx context.Context,
	query store.OverviewDayQuery,
) (days []store.TokenUsageDay, err error) {
	statement, args := store.BuildWhereQuery(
		`SELECT day, CAST(SUM(input_tokens) AS INTEGER),
			CAST(SUM(output_tokens) AS INTEGER), CAST(SUM(total_tokens) AS INTEGER)
		FROM token_usage_daily`,
		` GROUP BY day ORDER BY day`,
		store.StringCompareClause("day", ">=", query.SinceDay),
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.StringClause("workspace_id", strings.TrimSpace(query.WorkspaceID)),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query token usage by day: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "token usage by day") }()
	for rows.Next() {
		var day store.TokenUsageDay
		if scanErr := rows.Scan(&day.Day, &day.InputTokens, &day.OutputTokens, &day.TotalTokens); scanErr != nil {
			return nil, fmt.Errorf("store: scan token usage by day: %w", scanErr)
		}
		days = append(days, day)
	}
	return days, rows.Err()
}

func (g *ObserveRepo) queryTokenUsageAgents(
	ctx context.Context,
	query store.OverviewDayQuery,
) (totals []store.TokenUsageAgentTotal, err error) {
	statement, args := store.BuildWhereQuery(
		`SELECT agent_name, CAST(SUM(total_tokens) AS INTEGER)
		FROM token_usage_daily`,
		` GROUP BY agent_name ORDER BY SUM(total_tokens) DESC, agent_name`,
		store.StringCompareClause("day", ">=", query.SinceDay),
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.StringClause("workspace_id", strings.TrimSpace(query.WorkspaceID)),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query token usage by agent: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "token usage by agent") }()
	for rows.Next() {
		var total store.TokenUsageAgentTotal
		if scanErr := rows.Scan(&total.AgentName, &total.TotalTokens); scanErr != nil {
			return nil, fmt.Errorf("store: scan token usage by agent: %w", scanErr)
		}
		total.AgentName = strings.TrimSpace(total.AgentName)
		totals = append(totals, total)
	}
	return totals, rows.Err()
}

func (g *ObserveRepo) queryTokenUsageProfiles(
	ctx context.Context,
	query store.OverviewDayQuery,
) (totals []store.TokenUsageProfileTotal, err error) {
	statement, args := store.BuildWhereQuery(
		`SELECT p.id, p.name, p.color, COALESCE(p.icon, ''), COALESCE(p.emoji, ''),
			p.state = 'archived', CAST(SUM(u.total_tokens) AS INTEGER)
		FROM token_usage_daily u JOIN profiles p ON p.id = u.profile_id`,
		` GROUP BY p.id, p.name, p.color, p.icon, p.emoji, p.state
		ORDER BY SUM(u.total_tokens) DESC, p.name, p.id`,
		store.StringCompareClause("u.day", ">=", query.SinceDay),
		store.ReadScopeClause("u.profile_id", query.ReadScope),
		store.StringClause("u.workspace_id", strings.TrimSpace(query.WorkspaceID)),
		store.ActiveWorkspaceClause("u.workspace_id", query.WorkspaceID),
	)
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query token usage by profile: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "token usage by profile") }()
	for rows.Next() {
		var total store.TokenUsageProfileTotal
		if scanErr := rows.Scan(
			&total.ProfileID,
			&total.ProfileName,
			&total.Color,
			&total.Icon,
			&total.Emoji,
			&total.Archived,
			&total.TotalTokens,
		); scanErr != nil {
			return nil, fmt.Errorf("store: scan token usage by profile: %w", scanErr)
		}
		totals = append(totals, total)
	}
	return totals, rows.Err()
}

func (g *ObserveRepo) queryTokenUsageCosts(
	ctx context.Context,
	query store.OverviewDayQuery,
) (groups []store.TokenUsageCostGroup, err error) {
	statement, args := store.BuildWhereQuery(
		`SELECT cost_status, cost_source, COALESCE(cost_currency, ''),
			CAST(SUM(COALESCE(total_cost, 0)) AS REAL),
			CAST(SUM(CASE WHEN total_cost IS NULL THEN 1 ELSE 0 END) AS INTEGER), COUNT(1)
		FROM token_usage_daily`,
		` GROUP BY cost_status, cost_source, COALESCE(cost_currency, '')`,
		store.StringCompareClause("day", ">=", query.SinceDay),
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.StringClause("workspace_id", strings.TrimSpace(query.WorkspaceID)),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query token usage cost: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "token usage cost") }()
	for rows.Next() {
		var group store.TokenUsageCostGroup
		if scanErr := rows.Scan(
			&group.CostStatus, &group.CostSource, &group.CostCurrency, &group.TotalCost,
			&group.RowsWithoutCost, &group.RowsTotal,
		); scanErr != nil {
			return nil, fmt.Errorf("store: scan token usage cost: %w", scanErr)
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

func (g *ObserveRepo) queryLoopExecutionOutcomeDays(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (days []store.TaskRunOutcomeDay, err error) {
	statement, args := store.BuildAndQuery(
		`SELECT CAST(date(e.ended_at, 'localtime') AS TEXT),
			CAST(SUM(CASE WHEN e.status = 'completed' THEN 1 ELSE 0 END) AS INTEGER),
			CAST(SUM(CASE WHEN e.status = 'failed' THEN 1 ELSE 0 END) AS INTEGER),
			CAST(SUM(CASE WHEN e.status = 'canceled' THEN 1 ELSE 0 END) AS INTEGER)
		FROM loop_executions e
		WHERE e.ended_at IS NOT NULL AND e.ended_at >= ?
			AND e.status IN ('completed', 'failed', 'canceled')
			AND e.kind IN ('worker', 'goal_segment')`,
		` GROUP BY date(e.ended_at, 'localtime') ORDER BY 1`,
		store.ReadScopeClause("e.profile_id", query.ReadScope),
		store.StringClause("e.workspace_id", strings.TrimSpace(query.WorkspaceID)),
		store.ActiveWorkspaceClause("e.workspace_id", query.WorkspaceID),
	)
	args = append([]any{store.FormatTimestamp(query.Since)}, args...)
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query loop execution outcomes by day: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "loop execution outcomes") }()
	for rows.Next() {
		var day store.TaskRunOutcomeDay
		if scanErr := rows.Scan(&day.Day, &day.Completed, &day.Failed, &day.Canceled); scanErr != nil {
			return nil, fmt.Errorf("store: scan loop execution outcomes: %w", scanErr)
		}
		days = append(days, day)
	}
	return days, rows.Err()
}

func (g *ObserveRepo) queryFinishedSessionSummary(
	ctx context.Context,
	query FinishedSessionSummaryQuery,
	loc *time.Location,
) (summary FinishedSessionSummary, err error) {
	readScope := store.ReadScope{
		ProfileID:   query.ReadScope.ProfileID,
		AllProfiles: query.ReadScope.AllProfiles,
	}
	where, args := store.BuildClauses(store.ReadScopeClause("sessions.profile_id", readScope))
	workspaceID := normalizeExecutionWorkspaceSelector(query.WorkspaceID)
	switch {
	case len(query.WorkspaceIDs) > 0:
		placeholders, wsArgs := sqlInPlaceholders(uniqueWorkspaceScopeIDs(query.WorkspaceIDs))
		where = append(where, "sessions.workspace_id IN ("+placeholders+")")
		args = append(args, wsArgs...)
	case !query.AllWorkspaces:
		where = append(where, "sessions.workspace_id = ?")
		args = append(args, workspaceID)
	default:
		wsWhere, wsArgs := store.BuildClauses(store.ActiveWorkspaceClause("sessions.workspace_id", ""))
		where = append(where, wsWhere...)
		args = append(args, wsArgs...)
	}
	extra := ""
	if len(where) > 0 {
		extra = " AND " + strings.Join(where, " AND ")
	}
	// #nosec G202 -- predicates are fixed templates or '?' placeholders with bound args.
	statement := `SELECT CAST(sessions.updated_at AS TEXT)
		FROM sessions
		WHERE sessions.state = 'stopped'
			AND sessions.updated_at >= ?
			AND sessions.session_type <> 'triage'
			AND LOWER(TRIM(COALESCE(sessions.spawn_role, ''))) NOT IN ('auto-title', 'verification')
			AND NOT (` + sessionCatalogVerdictOnlyExpression + `)` + extra + `
		ORDER BY sessions.updated_at ASC`
	queryArgs := make([]any, 0, len(args)+1)
	queryArgs = append(queryArgs, store.FormatTimestamp(query.EndedSince))
	queryArgs = append(queryArgs, args...)
	rows, err := g.readDB.QueryContext(ctx, statement, queryArgs...)
	if err != nil {
		return FinishedSessionSummary{}, fmt.Errorf("store: query finished sessions by day: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "finished sessions by day") }()
	counts := make(map[string]int64)
	for rows.Next() {
		var updatedAtRaw string
		if scanErr := rows.Scan(&updatedAtRaw); scanErr != nil {
			return FinishedSessionSummary{}, fmt.Errorf("store: scan finished session timestamp: %w", scanErr)
		}
		updatedAt, parseErr := parseSummaryTimestamp(updatedAtRaw)
		if parseErr != nil {
			return FinishedSessionSummary{}, fmt.Errorf("store: parse finished session updated_at: %w", parseErr)
		}
		counts[updatedAt.In(loc).Format("2006-01-02")]++
	}
	if err := rows.Err(); err != nil {
		return FinishedSessionSummary{}, err
	}
	if len(counts) == 0 {
		return FinishedSessionSummary{}, nil
	}
	keys := make([]string, 0, len(counts))
	for dateKey := range counts {
		keys = append(keys, dateKey)
	}
	slices.Sort(keys)
	summary.Days = make([]FinishedSessionDay, 0, len(keys))
	for _, dateKey := range keys {
		summary.Days = append(summary.Days, FinishedSessionDay{Date: dateKey, Finished: counts[dateKey]})
	}
	return summary, nil
}

func (g *ObserveRepo) queryEventHourWeekdays(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (buckets []store.EventHourWeekdayBucket, err error) {
	statement, args := store.BuildAndQuery(
		`SELECT CAST(strftime('%w', timestamp, 'localtime') AS INTEGER),
			CAST(strftime('%H', timestamp, 'localtime') AS INTEGER), COUNT(1)
		FROM event_summaries WHERE timestamp >= ? AND session_id <> ''`,
		` GROUP BY 1, 2 ORDER BY 1, 2`,
		store.ReadScopeClause("profile_id", query.ReadScope),
		eventSummaryNonEmptyClause("workspace_id", query.WorkspaceID),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	args = append([]any{store.FormatTimestamp(query.Since)}, args...)
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query events by hour and weekday: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "event pulse") }()
	for rows.Next() {
		var bucket store.EventHourWeekdayBucket
		if scanErr := rows.Scan(&bucket.Weekday, &bucket.Hour, &bucket.Events); scanErr != nil {
			return nil, fmt.Errorf("store: scan event pulse: %w", scanErr)
		}
		buckets = append(buckets, bucket)
	}
	return buckets, rows.Err()
}

func (g *ObserveRepo) queryLatestEventSummaryAt(
	ctx context.Context,
	query store.OverviewWorkspaceQuery,
) (time.Time, error) {
	// Use ORDER BY + LIMIT 1 instead of MAX(timestamp): event_summaries is a TEMP VIEW
	// with a deleted-scope anti-join, which blocks SQLite's min/max index optimization
	// and otherwise forces a full index scan across every retained summary row.
	statement, args := store.BuildWhereQuery(
		"SELECT timestamp FROM event_summaries",
		" ORDER BY timestamp DESC, seq DESC LIMIT 1",
		store.ReadScopeClause("profile_id", query.ReadScope),
		eventSummaryNonEmptyClause("workspace_id", query.WorkspaceID),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	var latest string
	if err := g.readDB.QueryRowContext(ctx, statement, args...).Scan(&latest); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, nil
		}
		return time.Time{}, fmt.Errorf("store: query latest event summary timestamp: %w", err)
	}
	if strings.TrimSpace(latest) == "" {
		return time.Time{}, nil
	}
	parsed, err := store.ParseTimestamp(latest)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse latest event summary timestamp: %w", err)
	}
	return parsed, nil
}

func (g *ObserveRepo) queryHookDispatchCounts(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (store.HookDispatchCounts, error) {
	statement, args := store.BuildAndQuery(
		`SELECT COUNT(1), CAST(COALESCE(SUM(CASE WHEN outcome = 'failure' THEN 1 ELSE 0 END), 0) AS INTEGER)
		FROM event_summaries WHERE type = 'hook.dispatch.complete' AND timestamp >= ?`,
		"",
		store.ReadScopeClause("profile_id", query.ReadScope),
		eventSummaryNonEmptyClause("workspace_id", query.WorkspaceID),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	args = append([]any{store.FormatTimestamp(query.Since)}, args...)
	var counts store.HookDispatchCounts
	if err := g.readDB.QueryRowContext(ctx, statement, args...).Scan(&counts.Runs, &counts.Failures); err != nil {
		return store.HookDispatchCounts{}, fmt.Errorf("store: count hook dispatches: %w", err)
	}
	return counts, nil
}

func (g *ObserveRepo) queryLongestUserSession(
	ctx context.Context,
	query store.OverviewSinceQuery,
) (*store.LongestSessionSample, error) {
	statement, args := store.BuildAndQuery(
		`SELECT id, agent_name, created_at,
			CAST(MAX(0, CAST(strftime('%s', CASE WHEN state = 'active' THEN ? ELSE updated_at END) AS INTEGER) -
			CAST(strftime('%s', created_at) AS INTEGER)) AS INTEGER)
		FROM sessions WHERE session_type = 'user' AND created_at >= ?`,
		` ORDER BY 4 DESC, created_at DESC LIMIT 1`,
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.StringClause("workspace_id", strings.TrimSpace(query.WorkspaceID)),
		store.ActiveWorkspaceClause("workspace_id", query.WorkspaceID),
	)
	args = append([]any{store.FormatTimestamp(g.now()), store.FormatTimestamp(query.Since)}, args...)
	row := g.readDB.QueryRowContext(ctx, statement, args...)
	var sample store.LongestSessionSample
	var startedAt string
	if err := row.Scan(&sample.SessionID, &sample.AgentName, &startedAt, &sample.RuntimeSeconds); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("store: query longest user session: %w", err)
	}
	parsed, err := store.ParseTimestamp(startedAt)
	if err != nil {
		return nil, fmt.Errorf("store: parse longest session start: %w", err)
	}
	sample.AgentName = strings.TrimSpace(sample.AgentName)
	sample.StartedAt = parsed
	return &sample, nil
}

func uniqueWorkspaceScopeIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := normalizeExecutionWorkspaceSelector(value)
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		unique = append(unique, trimmed)
	}
	return unique
}
