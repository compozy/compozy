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

const (
	eventSummaryContentPayloadKey = "payload"
	eventDetailKey                = "detail"
)

var eventSummaryRedactFields = redact.NewJSONFieldSet([]string{
	"body", "command", "content", "description", eventDetailKey, watchEventsContentErrorKey,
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

// ListEventSummaries returns one bounded page of the global event summaries that match the query.
// The newest rows by arrival win the page. They leave in event-time order, and a forward or a
// sequence-ordered read leaves in arrival order.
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

	floor, found, err := g.eventSummaryFloor(ctx, query)
	if err != nil {
		return nil, err
	}
	if !found {
		return []store.EventSummary{}, nil
	}

	// dynamic-sql: optional event filters, the index of the most selective filter and the limit shape the query.
	sqlQuery, args := eventSummaryPageStatement(query, floor)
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

func eventRegistryNamesForQuery(query store.EventSummaryQuery) []string {
	component := strings.TrimSpace(query.Component)
	if component == "" {
		return nil
	}
	return eventspkg.NamesForComponent(component)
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
