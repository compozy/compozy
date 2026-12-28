package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	// visibleEventSummaryPredicate hides the rows of a deleted scope. The table alias is e.
	visibleEventSummaryPredicate = `NOT EXISTS (SELECT 1 FROM main.telemetry_deleted_scopes AS d
			  WHERE (d.kind = 'profile' AND d.scope_id = e.profile_id)
			     OR (d.kind = 'workspace' AND d.scope_id = e.workspace_id))
			AND NOT EXISTS (SELECT 1 FROM main.telemetry_deleted_sessions ds WHERE ds.session_id = e.session_id)`

	eventSummaryPageColumns = `SELECT e.seq, e.id, e.profile_id, event_profile.name, event_profile.color,
		COALESCE(event_profile.icon, ''), COALESCE(event_profile.emoji, ''), event_profile.state = 'archived',
		e.session_id, e.workspace_id, e.worktree_id, e.type, e.agent_name, e.provider, e.outcome, e.content_json,
		e.task_id, e.run_id, e.workflow_id, e.claim_token_hash, e.lease_until, e.coordinator_session_id,
		e.scheduler_reason, e.hook_event, e.hook_name, e.actor_kind, e.actor_id, e.release_reason,
		e.parent_session_id, e.root_session_id, e.spawn_depth, e.summary, e.timestamp`

	// eventSummaryFloorQuery returns NULL when no row reaches the lower time bound.
	eventSummaryFloorQuery = `SELECT MIN(seq) FROM telemetry.event_summaries INDEXED BY idx_summaries_timestamp
		WHERE timestamp >= ?`
)

// eventSummaryIndex names the index that delivers one page. An empty name selects the primary key.
type eventSummaryIndex struct {
	name string
	// selective marks a filter that keeps few rows, so the read needs no other bound.
	selective bool
	// byType marks the type index, which orders the rows of one type only.
	byType bool
}

// eventSummaryPageStatement selects the rows of one page before it joins their owners. The indexes
// deliver the sequence order, so SQLite stops at the limit and never sorts the retained history.
// floor is a sequence that no matching row is below. Zero means that the floor is not known.
func eventSummaryPageStatement(query store.EventSummaryQuery, floor int64) (string, []any) {
	limit := query.Limit
	if limit <= 0 {
		limit = store.DefaultEventSummaryLimit
	}
	// The row above the largest page proves that the page is not the complete result.
	limit = min(limit, store.MaxEventSummaryLimit+1)
	order := " ORDER BY seq DESC"
	if query.ReadsForward() {
		order = " ORDER BY seq ASC"
	}
	index := eventSummaryPageIndex(query)
	where, args := eventSummaryPageFilters(query, floor)
	types := eventRegistryNamesForQuery(query)

	var page string
	if index.byType && strings.TrimSpace(query.Type) == "" {
		// One branch for each type keeps the order of the index. An IN list needs a sort.
		branches := make([]string, 0, len(types))
		branchArgs := make([]any, 0, len(types)*(len(args)+2)+1)
		for _, eventType := range types {
			branchWhere := append(slices.Clone(where), "type = ?")
			branches = append(branches, "SELECT seq FROM ("+eventSummaryPageBranch(index, branchWhere, order)+")")
			branchArgs = append(branchArgs, args...)
			branchArgs = append(branchArgs, eventType, limit)
		}
		page = "SELECT seq FROM (" + strings.Join(branches, " UNION ALL ") + ")" + order + queryLimitClause
		args = branchArgs
	} else {
		if len(types) > 0 {
			where, args = appendNamesClause(where, args, "type", types)
		}
		page = eventSummaryPageBranch(index, where, order)
	}
	args = append(args, limit)

	rowOrder := " ORDER BY e.timestamp ASC, e.seq ASC"
	if query.ReadsForward() || query.SequenceOrder {
		rowOrder = " ORDER BY e.seq ASC"
	}
	// CROSS JOIN keeps the page first. After ANALYZE, SQLite can still scan a small profiles table
	// for each event. Use the profile primary key for each owner lookup.
	return eventSummaryPageColumns + ` FROM (` + page + `) AS page
		CROSS JOIN telemetry.event_summaries AS e ON e.seq = page.seq
		CROSS JOIN main.profiles AS event_profile INDEXED BY sqlite_autoindex_profiles_1
			ON event_profile.id = e.profile_id` + rowOrder, args
}

// eventSummaryPageBranch reads the physical table, because a view cannot carry an index name.
func eventSummaryPageBranch(index eventSummaryIndex, where []string, order string) string {
	source := "SELECT e.seq AS seq FROM telemetry.event_summaries AS e"
	if index.name != "" {
		source += " INDEXED BY " + index.name
	}
	visible := append(slices.Clone(where), visibleEventSummaryPredicate)
	return store.AppendWhere(source, visible) + order + queryLimitClause
}

func eventSummaryPageFilters(query store.EventSummaryQuery, floor int64) ([]string, []any) {
	where, args := store.BuildClauses(
		store.ReadScopeClause("profile_id", query.ReadScope),
		eventSummaryWorkspaceClause(query.WorkspaceID),
		eventSummaryNonEmptyClause("worktree_id", query.WorktreeID),
		eventSummaryNonEmptyClause("session_id", query.SessionID),
		store.StringClause("agent_name", query.AgentName),
		store.StringClause("type", query.Type),
		store.StringClause("task_id", query.TaskID),
		eventSummaryNonEmptyClause("run_id", query.RunID),
		eventSummaryNonEmptyClause("actor_kind", query.ActorKind),
		store.StringClause("actor_id", query.ActorID),
		store.StringClause("provider", query.Provider),
		store.StringClause("outcome", query.Outcome),
		store.Int64Clause("seq", ">", query.AfterSequence),
		store.Int64Clause("seq", "<", query.BeforeSequence),
		store.Int64Clause("seq", ">=", floor),
		store.TimeClause("timestamp", ">=", query.Since),
	)
	if eventSummaryFailuresOnly(query) {
		// Fixed registry outcomes let SQLite use the partial failures index.
		where = append(where, "outcome IN ('failure', 'warning')")
	} else if errorOnlyContradictsOutcome(query) {
		where = append(where, "1 = 0")
	}
	return where, args
}

// eventSummaryPageIndex names the index of the most selective filter. The name keeps the plan
// independent of the statistics of a table that grows by hundreds of thousands of rows each day.
func eventSummaryPageIndex(query store.EventSummaryQuery) eventSummaryIndex {
	workspaceID := strings.TrimSpace(query.WorkspaceID)
	switch {
	case strings.TrimSpace(query.SessionID) != "":
		return eventSummaryIndex{name: "idx_summaries_session", selective: true}
	case strings.TrimSpace(query.RunID) != "":
		return eventSummaryIndex{name: "idx_summaries_run", selective: true}
	case strings.TrimSpace(query.WorktreeID) != "":
		return eventSummaryIndex{name: "idx_summaries_worktree", selective: true}
	case strings.TrimSpace(query.ActorKind) != "" && strings.TrimSpace(query.ActorID) != "":
		return eventSummaryIndex{name: "idx_summaries_actor", selective: true}
	case eventSummaryFailuresOnly(query) && !query.ReadsForward():
		// This index has the time order, so SQLite sorts the failures. They are few.
		return eventSummaryIndex{name: "idx_summaries_failures_timestamp", selective: true}
	case strings.TrimSpace(query.Type) != "" || len(eventRegistryNamesForQuery(query)) > 0:
		return eventSummaryIndex{name: "idx_summaries_type", byType: true}
	case workspaceID != "" && workspaceID != workspaceaccess.UserSelector:
		return eventSummaryIndex{name: "idx_summaries_workspace"}
	case !query.ReadScope.AllProfiles:
		return eventSummaryIndex{name: "idx_summaries_profile_sequence"}
	default:
		return eventSummaryIndex{}
	}
}

// eventSummaryFailuresOnly reports whether each matching row has a failure or warning outcome.
func eventSummaryFailuresOnly(query store.EventSummaryQuery) bool {
	switch eventspkg.Outcome(strings.TrimSpace(query.Outcome)) {
	case "":
		return query.ErrorOnly
	case eventspkg.OutcomeFailure, eventspkg.OutcomeWarning:
		return true
	default:
		return false
	}
}

// eventSummaryFloors keeps the lowest sequence of the last time window. A new row always gets a higher
// sequence and a cleanup only raises the lowest one, so a known floor stays a valid bound. Without it
// each page of a long read counts the complete window again.
type eventSummaryFloors struct {
	mu       sync.Mutex
	since    string
	sequence int64
}

func (f *eventSummaryFloors) lookup(since string) (int64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sequence, f.since == since
}

func (f *eventSummaryFloors) keep(since string, sequence int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since, f.sequence = since, sequence
}

// eventSummaryFloor returns the lowest sequence inside the time window of a recent read. Without it
// a window with fewer rows than the limit makes the read continue to the start of the history.
// The second result is false when the window has no row.
func (g *ObserveRepo) eventSummaryFloor(ctx context.Context, query store.EventSummaryQuery) (int64, bool, error) {
	if query.Since.IsZero() || query.ReadsForward() || eventSummaryPageIndex(query).selective {
		return 0, true, nil
	}
	since := store.FormatTimestamp(query.Since)
	if known, ok := g.floors.lookup(since); ok {
		return known, true, nil
	}
	var floor sql.NullInt64
	// dynamic-sql: the attached telemetry schema exists only on the read pool, outside the sqlc catalog.
	if err := g.readDB.QueryRowContext(ctx, eventSummaryFloorQuery, since).Scan(&floor); err != nil {
		return 0, false, fmt.Errorf("store: read first event summary of the time window: %w", err)
	}
	if floor.Valid {
		g.floors.keep(since, floor.Int64)
	}
	return floor.Int64, floor.Valid, nil
}
