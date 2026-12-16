package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const eventSummaryContentPayloadKey = "payload"

var eventSummaryRedactFields = redact.NewJSONFieldSet([]string{
	"body", "command", "content", "description", "detail", watchEventsContentErrorKey,
	"message", "output", eventSummaryContentPayloadKey, loopRunEventPayloadKeyReason, "result", "stderr", "stdout",
	loopRunEventPayloadKeySummary, loopRunEventPayloadKeyText, loopRunEventPayloadKeyTitle,
})

const queryLimitClause = " LIMIT ?"

// WriteEventSummary stores a lightweight cross-session summary entry.
func (g *ObserveRepo) WriteEventSummary(ctx context.Context, summary store.EventSummary) error {
	return g.WriteEventSummaries(ctx, []store.EventSummary{summary})
}

// WriteEventSummaries stores related observability summaries in one transaction.
func (g *ObserveRepo) WriteEventSummaries(
	ctx context.Context,
	summaries []store.EventSummary,
) (err error) {
	if err := g.checkReady(ctx, "write event summary"); err != nil {
		return err
	}
	prepared := make([]store.EventSummary, len(summaries))
	for index := range summaries {
		prepared[index] = summaries[index]
		if err := g.prepareEventSummary(ctx, &prepared[index]); err != nil {
			return err
		}
	}
	if len(prepared) == 0 {
		return nil
	}

	return g.telemetry.Write(ctx, prepared, func(ctx context.Context) error {
		for _, summary := range prepared {
			if err := g.validateEventSummaryOwner(ctx, summary); err != nil {
				return err
			}
		}
		return nil
	})
}

func (g *ObserveRepo) prepareEventSummary(ctx context.Context, summary *store.EventSummary) error {
	userSession, err := g.populateEventSummaryProjections(ctx, summary)
	if err != nil {
		return err
	}
	redactEventSummary(summary)
	if userSession {
		err = summary.ValidateUserSession()
	} else {
		err = summary.Validate()
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(summary.ID) == "" {
		generatedID, err := store.NewID("sum")
		if err != nil {
			return fmt.Errorf("store: generate event summary id: %w", err)
		}
		summary.ID = generatedID
	}
	if summary.Timestamp.IsZero() {
		summary.Timestamp = g.now()
	}
	summary.EventCorrelation = summary.Normalize()
	return nil
}

func redactEventSummary(summary *store.EventSummary) {
	if summary == nil {
		return
	}
	summary.Summary = redact.String(summary.Summary)
	content := summary.ContentValue()
	if len(content) == 0 {
		return
	}
	if redacted, ok := redact.ProcessEngine().RedactJSONStringWithFieldSet(
		string(content),
		eventSummaryRedactFields,
		nil,
		nil,
	); ok {
		summary.SetContent(json.RawMessage(redacted))
		return
	}
	summary.SetContent(bytes.Clone(content))
}

// ListEventSummaries returns global event summaries filtered by the supplied options.
func (g *ObserveRepo) ListEventSummaries(
	ctx context.Context,
	query store.EventSummaryQuery,
) (summaries []store.EventSummary, err error) {
	if err := g.validateEventSummaryQuery(ctx, query); err != nil {
		return nil, err
	}
	if err := g.summaryPublications.wait(ctx, query.ReadScope, query.WorkspaceID); err != nil {
		return nil, err
	}

	// dynamic-sql: optional event/memory filters, registry-derived IN lists, UNION inclusion, and limit shape the query.
	eventQuery := `SELECT 0 AS source_rank, event_summaries.seq AS source_sequence,
		event_summaries.id, event_summaries.profile_id,
		event_profile.name AS profile_name,
		event_profile.color AS profile_color,
		COALESCE(event_profile.icon, '') AS profile_icon,
		COALESCE(event_profile.emoji, '') AS profile_emoji,
		event_profile.state = 'archived' AS profile_archived,
		session_id, workspace_id, worktree_id,` +
		` type, agent_name, provider, outcome, content_json, task_id, run_id, workflow_id, claim_token_hash,` +
		` lease_until, coordinator_session_id,
		scheduler_reason, hook_event, hook_name, actor_kind, actor_id, release_reason,
		parent_session_id, root_session_id, spawn_depth, summary, timestamp
		FROM event_summaries
		JOIN profiles AS event_profile ON event_profile.id = event_summaries.profile_id`
	eventWhere, args := store.BuildClauses(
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
		store.Int64Clause("event_summaries.seq", ">", query.AfterSequence),
		store.TimeClause("timestamp", ">=", query.Since),
	)
	eventWhere, args = appendEventRegistryClauses(eventWhere, args, "type", query)
	eventQuery = store.AppendWhere(eventQuery, eventWhere)

	sqlQuery := eventSummaryListQuery(
		eventQuery,
		query.Limit,
		query.AfterSequence > 0 || query.Forward,
		query.SequenceOrder,
	)
	if query.Limit > 0 {
		args = append(args, query.Limit)
	}

	rows, err := g.readDB.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query event summaries: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close event summary rows: %w", closeErr))
		}
	}()

	summaries = make([]store.EventSummary, 0)
	for rows.Next() {
		summary, scanErr := scanEventSummary(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		summaries = append(summaries, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate event summaries: %w", err)
	}

	return summaries, nil
}

func appendEventRegistryClauses(
	where []string,
	args []any,
	column string,
	query store.EventSummaryQuery,
) ([]string, []any) {
	if shouldApplyErrorOnlyClause(query) {
		// Fixed registry outcomes let SQLite use the partial failures index.
		where = append(where, "outcome IN ('failure', 'warning')")
	} else if errorOnlyContradictsOutcome(query) {
		where = append(where, "1 = 0")
	}
	if names := eventRegistryNamesForQuery(query); len(names) > 0 {
		where, args = appendNamesClause(where, args, column, names)
	}
	return where, args
}

func eventRegistryNamesForQuery(query store.EventSummaryQuery) []string {
	component := strings.TrimSpace(query.Component)
	if component == "" {
		return nil
	}
	return eventspkg.NamesForComponent(component)
}

func shouldApplyErrorOnlyClause(query store.EventSummaryQuery) bool {
	return query.ErrorOnly && strings.TrimSpace(query.Outcome) == ""
}

func errorOnlyContradictsOutcome(query store.EventSummaryQuery) bool {
	if !query.ErrorOnly {
		return false
	}
	switch eventspkg.Outcome(strings.TrimSpace(query.Outcome)) {
	case "", eventspkg.OutcomeFailure, eventspkg.OutcomeWarning:
		return false
	default:
		return true
	}
}

func appendNamesClause(where []string, args []any, column string, names []string) ([]string, []any) {
	if len(names) == 0 {
		where = append(where, "1 = 0")
		return where, args
	}
	where = append(where, sqlInClause(column, len(names)))
	for _, name := range names {
		args = append(args, name)
	}
	return where, args
}

func sqlInClause(column string, count int) string {
	if count <= 0 {
		return "1 = 0"
	}
	placeholders := make([]string, count)
	for index := range placeholders {
		placeholders[index] = "?"
	}
	return column + " IN (" + strings.Join(placeholders, ", ") + ")"
}

// populateEventSummaryProjections fills session-owned fields from the session catalog and reports
// whether the catalog records the session in the User scope.
func (g *ObserveRepo) populateEventSummaryProjections(
	ctx context.Context,
	summary *store.EventSummary,
) (bool, error) {
	summary.WorkspaceID = strings.TrimSpace(summary.WorkspaceID)
	summary.Provider = strings.TrimSpace(summary.Provider)
	summary.Outcome = strings.TrimSpace(summary.Outcome)
	if strings.TrimSpace(summary.Outcome) == "" {
		summary.Outcome = string(eventspkg.OutcomeFor(summary.Type))
	}
	if strings.TrimSpace(summary.SessionID) == "" {
		return false, nil
	}

	row, err := g.readQueries.GetEventSummarySessionProjection(ctx, strings.TrimSpace(summary.SessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: resolve event summary projections: %w", err)
	}
	workspaceID := strings.TrimSpace(row.WorkspaceID)
	provider := strings.TrimSpace(row.Provider)
	worktreeID := ""
	if row.WorktreeID.Valid {
		worktreeID = strings.TrimSpace(row.WorktreeID.String)
	}
	if err := confirmEventSummaryProjection("workspace_id", summary.WorkspaceID, workspaceID); err != nil {
		return false, err
	}
	if err := confirmEventSummaryProjection("provider", summary.Provider, provider); err != nil {
		return false, err
	}
	if err := confirmEventSummaryProjection("worktree_id", summary.WorktreeID, worktreeID); err != nil {
		return false, err
	}
	summary.WorkspaceID = workspaceID
	summary.Provider = provider
	summary.WorktreeID = worktreeID
	return workspaceID == "", nil
}

func confirmEventSummaryProjection(field, supplied, projected string) error {
	if supplied == "" || supplied == projected {
		return nil
	}
	return fmt.Errorf("store: event summary %s conflicts with session projection", field)
}

func eventSummaryListQuery(combinedQuery string, limit int, forward bool, sequenceOrder bool) string {
	baseSelect := `SELECT source_sequence, id, profile_id, profile_name, profile_color, profile_icon, profile_emoji,
		profile_archived, session_id, workspace_id, worktree_id, type, agent_name, provider, outcome, content_json,` +
		` task_id, run_id, workflow_id, claim_token_hash, lease_until, coordinator_session_id,` +
		` scheduler_reason, hook_event,
		hook_name, actor_kind, actor_id, release_reason, parent_session_id, root_session_id,
		spawn_depth, summary, timestamp`
	if forward {
		query := baseSelect + ` FROM (` + combinedQuery + `) ORDER BY source_sequence ASC`
		if limit > 0 {
			query += queryLimitClause
		}
		return query
	}
	if sequenceOrder {
		query := combinedQuery + ` ORDER BY source_sequence DESC`
		if limit > 0 {
			query += queryLimitClause
		}
		return baseSelect + ` FROM (` + query + `) ORDER BY source_sequence ASC`
	}
	if limit <= 0 {
		return baseSelect + ` FROM (` + combinedQuery + `) ORDER BY timestamp ASC, source_rank ASC, source_sequence ASC`
	}
	return baseSelect + ` FROM (` + combinedQuery + ` ORDER BY timestamp DESC, source_rank DESC, source_sequence DESC
		LIMIT ?) AS recent_summaries ORDER BY timestamp ASC, source_rank ASC, source_sequence ASC`
}

func (g *ObserveRepo) validateEventSummaryQuery(
	ctx context.Context,
	query store.EventSummaryQuery,
) error {
	if err := g.checkReady(ctx, "list event summaries"); err != nil {
		return err
	}
	return query.Validate()
}

func eventSummaryNonEmptyClause(column, value string) store.Clause {
	return store.NonEmptyStringClause(column, value)
}

func eventSummaryWorkspaceClause(value string) store.Clause {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == workspaceaccess.UserSelector {
		return store.SessionWorkspaceClause(value)
	}
	return store.NonEmptyStringClause("workspace_id", trimmed)
}

// SweepObservability removes global observability rows older than cutoff.
