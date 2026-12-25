package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
)

func (g *WatchEventsRepo) readObserveWatchEventsCursor(
	ctx context.Context,
	query normalizedWatchEventsQuery,
) (int64, error) {
	if len(query.kinds) == 0 {
		return 0, nil
	}
	if err := g.summaryPublications.wait(ctx, query.readScope, query.workspaceID); err != nil {
		return 0, err
	}
	// dynamic-sql: caller-selected observability event kinds require a variable-width IN list.
	placeholders, kindArgs := sqlInPlaceholders(query.kinds)
	scopeSQL, scopeArgs := watchEventsScopeClause("profile_id", query.readScope)
	workspaceClause := "workspace_id = ?"
	if query.workspaceID != "" {
		workspaceClause = "workspace_id <> '' AND workspace_id = ?"
	}
	args := append([]any{query.workspaceID}, scopeArgs...)
	args = append(args, kindArgs...)
	// #nosec G202 -- IN placeholders are generated from normalized kind count; values are parameterized.
	var seq int64
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT rowid
		   FROM event_summaries
		  WHERE `+workspaceClause+`
		    AND `+scopeSQL+`
		    AND type IN (`+placeholders+`)
		  ORDER BY rowid DESC
		  LIMIT 1`,
		args...,
	).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: read %s watch-events cursor: %w", looppkg.WatchEventsObserveStream, err)
	}
	return seq, nil
}

func (g *WatchEventsRepo) readObserveWatchEvents(
	ctx context.Context,
	query normalizedWatchEventsQuery,
) ([]looppkg.WatchEvent, error) {
	if len(query.kinds) == 0 {
		return nil, nil
	}
	if err := g.summaryPublications.wait(ctx, query.readScope, query.workspaceID); err != nil {
		return nil, err
	}
	// dynamic-sql: caller-selected observability event kinds require a variable-width IN list.
	placeholders, kindArgs := sqlInPlaceholders(query.kinds)
	scopeSQL, scopeArgs := watchEventsScopeClause("profile_id", query.readScope)
	workspaceClause := "workspace_id = ?"
	if query.workspaceID != "" {
		workspaceClause = "workspace_id <> '' AND workspace_id = ?"
	}
	args := append([]any{query.workspaceID}, scopeArgs...)
	args = append(args, query.streams[looppkg.WatchEventsObserveStream])
	args = append(args, kindArgs...)
	args = append(args, store.FormatTimestamp(query.since), query.limit)
	// #nosec G202 -- IN placeholders are generated from normalized kind count; values are parameterized.
	rows, err := g.readDB.QueryContext(
		ctx,
		`SELECT
			rowid,
			type,
			workspace_id,
			run_id,
			workflow_id,
			coordinator_session_id,
			agent_name,
			provider,
			content_json,
			timestamp
		   FROM event_summaries
		  WHERE `+workspaceClause+`
		    AND `+scopeSQL+`
		    AND rowid > ?
		    AND type IN (`+placeholders+`)
		    AND +timestamp >= ?
		  ORDER BY rowid ASC
		  LIMIT ?`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("store: read observe watch-events: %w", err)
	}
	events := make([]looppkg.WatchEvent, 0)
	for rows.Next() {
		event, scanErr := scanObserveWatchEvent(rows)
		if scanErr != nil {
			return nil, joinRowsCloseError(rows, scanErr, "observe watch-events query")
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, joinRowsCloseError(
			rows,
			fmt.Errorf("store: iterate observe watch-events: %w", err),
			"observe watch-events query",
		)
	}
	if err := joinRowsCloseError(rows, nil, "observe watch-events query"); err != nil {
		return nil, err
	}
	return events, nil
}

func scanObserveWatchEvent(row rowScanner) (looppkg.WatchEvent, error) {
	var (
		event        looppkg.WatchEvent
		payloadRaw   string
		timestampRaw string
		workflowID   string
		agentName    string
		provider     string
	)
	if err := row.Scan(
		&event.Seq,
		&event.Kind,
		&event.WorkspaceID,
		&event.RunID,
		&workflowID,
		&event.SessionID,
		&agentName,
		&provider,
		&payloadRaw,
		&timestampRaw,
	); err != nil {
		return looppkg.WatchEvent{}, fmt.Errorf("store: scan observe watch-event: %w", err)
	}
	payload, err := decodeWatchEventPayload(payloadRaw)
	if err != nil {
		return looppkg.WatchEvent{}, err
	}
	addObservePayloadDefault(payload, watchEventsPayloadWorkflowIDKey, workflowID)
	addObservePayloadDefault(payload, watchEventsPayloadAgentNameKey, agentName)
	addObservePayloadDefault(payload, watchEventsPayloadProviderKey, provider)
	addObservePayloadDefault(payload, watchEventsPayloadSessionIDKey, event.SessionID)
	at, err := store.ParseTimestamp(timestampRaw)
	if err != nil {
		return looppkg.WatchEvent{}, fmt.Errorf("store: parse observe watch-event timestamp: %w", err)
	}
	event.Stream = looppkg.WatchEventsObserveStream
	event.LedgerKind = strings.TrimSpace(event.Kind)
	event.Payload = payload
	event.At = formatWatchEventAt(at)
	return event, nil
}

func addObservePayloadDefault(payload map[string]any, key string, value string) {
	if _, ok := payload[key]; ok {
		return
	}
	payload[key] = strings.TrimSpace(value)
}
