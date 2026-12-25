package globaldb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
)

const (
	watchEventsAllRowsSQL = "1 = 1"

	watchEventsPayloadAgentNameKey            = "agent_name"
	watchEventsPayloadAttemptKey              = "attempt"
	watchEventsPayloadCausationIDKey          = "causation_id"
	watchEventsPayloadCoordinatorSessionIDKey = "coordinator_session_id"
	watchEventsPayloadDecisionKey             = "decision"
	watchEventsPayloadDecisionKindKey         = "decision_kind"
	watchEventsPayloadDirectIDKey             = "direct_id"
	watchEventsPayloadDirectionKey            = "direction"
	watchEventsPayloadDurationMSKey           = "duration_ms"
	watchEventsPayloadErrorKey                = "error"
	watchEventsPayloadJobIDKey                = "job_id"
	watchEventsPayloadMessageIDKey            = "message_id"
	watchEventsPayloadModelKey                = "model"
	watchEventsPayloadProviderKey             = "provider"
	watchEventsPayloadRecordTypeKey           = "record_type"
	watchEventsPayloadSequenceKey             = "sequence"
	watchEventsPayloadSessionIDKey            = "session_id"
	watchEventsPayloadSurfaceKey              = "surface"
	watchEventsPayloadStopReasonKey           = "stop_reason"
	watchEventsPayloadThreadIDKey             = "thread_id"
	watchEventsPayloadTraceIDKey              = "trace_id"
	watchEventsPayloadTurnIDKey               = "turn_id"
	watchEventsPayloadTriggerIDKey            = "trigger_id"
	watchEventsPayloadWillRetryKey            = "will_retry"
	watchEventsPayloadWorkIDKey               = "work_id"
	watchEventsPayloadWorkStateKey            = "work_state"
	watchEventsPayloadWorkflowIDKey           = "workflow_id"
)

type normalizedWatchEventsQuery struct {
	workspaceID string
	readScope   store.ReadScope
	streams     map[string]int64
	kinds       []string
	limit       int
	// since is the lower time limit of ReadMatches. The zero time is before each stored row.
	since time.Time
}

// ReadCursors returns the current max replay cursor for each requested stream.
func (g *WatchEventsRepo) ReadCursors(
	ctx context.Context,
	query looppkg.WatchEventsQuery,
) (map[string]int64, error) {
	if err := g.checkReady(ctx, "read watch-events cursors"); err != nil {
		return nil, err
	}
	normalized, err := normalizeWatchEventsQuery(query)
	if err != nil {
		return nil, err
	}
	cursors := make(map[string]int64, len(normalized.streams))
	for stream := range normalized.streams {
		cursor, err := g.readWatchEventsCursor(ctx, normalized, stream)
		if err != nil {
			return nil, err
		}
		cursors[stream] = cursor
	}
	return cursors, nil
}

// ReadMatches returns replay rows strictly after each stream cursor and not older than the lower
// time limit of the query.
func (g *WatchEventsRepo) ReadMatches(
	ctx context.Context,
	query looppkg.WatchEventsQuery,
) ([]looppkg.WatchEvent, error) {
	if err := g.checkReady(ctx, "read watch-events matches"); err != nil {
		return nil, err
	}
	normalized, err := normalizeWatchEventsQuery(query)
	if err != nil {
		return nil, err
	}
	events := make([]looppkg.WatchEvent, 0)
	for _, stream := range sortedWatchEventStreams(normalized.streams) {
		streamEvents, err := g.readWatchEventsStreamMatches(ctx, normalized, stream)
		if err != nil {
			return nil, err
		}
		events = append(events, streamEvents...)
	}
	return events, nil
}

func normalizeWatchEventsQuery(query looppkg.WatchEventsQuery) (normalizedWatchEventsQuery, error) {
	if err := query.ReadScope.Validate(); err != nil {
		return normalizedWatchEventsQuery{}, fmt.Errorf(
			"%w: watch-events read scope: %w",
			looppkg.ErrValidation,
			err,
		)
	}
	// An empty workspace is the User scope, which exists only inside one profile.
	workspaceID := strings.TrimSpace(query.WorkspaceID)
	if workspaceID == "" && query.ReadScope.AllProfiles {
		return normalizedWatchEventsQuery{}, fmt.Errorf(
			"%w: workspace_id is required to read watch events of all profiles",
			looppkg.ErrValidation,
		)
	}
	streams := make(map[string]int64, len(query.Streams))
	for stream, cursor := range query.Streams {
		trimmed := strings.TrimSpace(stream)
		switch trimmed {
		case looppkg.WatchEventsLoopStream,
			looppkg.WatchEventsAutomationStream,
			looppkg.WatchEventsObserveStream:
		case "":
			return normalizedWatchEventsQuery{}, fmt.Errorf(
				"%w: watch-events stream is required",
				looppkg.ErrValidation,
			)
		default:
			if _, ok := looppkg.WatchEventsSessionIDFromStream(trimmed); !ok {
				return normalizedWatchEventsQuery{}, fmt.Errorf(
					"%w: watch-events stream is unsupported: %q",
					looppkg.ErrValidation,
					stream,
				)
			}
		}
		if cursor < 0 {
			return normalizedWatchEventsQuery{}, fmt.Errorf(
				"%w: watch-events cursor for %q must be non-negative",
				looppkg.ErrValidation,
				trimmed,
			)
		}
		streams[trimmed] = cursor
	}
	if len(streams) == 0 {
		return normalizedWatchEventsQuery{}, fmt.Errorf("%w: watch-events streams are required", looppkg.ErrValidation)
	}
	kinds := uniqueTrimmedStrings(query.Kinds)
	limit := query.Limit
	if limit <= 0 || limit > looppkg.LoopWatchEventPageLimit {
		limit = looppkg.LoopWatchEventPageLimit
	}
	return normalizedWatchEventsQuery{
		workspaceID: workspaceID,
		readScope:   query.ReadScope,
		streams:     streams,
		kinds:       kinds,
		limit:       limit,
		since:       query.Since.UTC(),
	}, nil
}

// readWatchEventsCursor returns one stream's current replay position for the
// queried workspace and kinds. Every stream cursors on a value that is
// monotonic across the whole stream.
func (g *WatchEventsRepo) readWatchEventsCursor(
	ctx context.Context,
	query normalizedWatchEventsQuery,
	stream string,
) (int64, error) {
	if len(query.kinds) == 0 {
		return 0, nil
	}
	switch stream {
	case looppkg.WatchEventsLoopStream:
		return g.readLoopWatchEventsCursor(ctx, query)
	case looppkg.WatchEventsAutomationStream:
		return g.readAutomationWatchEventsCursor(ctx, query)
	case looppkg.WatchEventsObserveStream:
		return g.readObserveWatchEventsCursor(ctx, query)
	default:
		if _, ok := looppkg.WatchEventsSessionIDFromStream(stream); ok {
			return g.readSessionWatchEventsCursor(ctx, query, stream)
		}
		return 0, fmt.Errorf("%w: watch-events stream is unsupported: %q", looppkg.ErrValidation, stream)
	}
}

func scanWatchEventCursor(row rowScanner, stream string) (int64, error) {
	var cursor int64
	if err := row.Scan(&cursor); err != nil {
		return 0, fmt.Errorf("store: scan watch-events cursor %q: %w", stream, err)
	}
	return cursor, nil
}

func (g *WatchEventsRepo) readWatchEventsStreamMatches(
	ctx context.Context,
	query normalizedWatchEventsQuery,
	stream string,
) ([]looppkg.WatchEvent, error) {
	if len(query.kinds) == 0 {
		return nil, nil
	}
	switch stream {
	case looppkg.WatchEventsLoopStream:
		return g.readLoopWatchEvents(ctx, query)
	case looppkg.WatchEventsAutomationStream:
		return g.readAutomationWatchEvents(ctx, query)
	case looppkg.WatchEventsObserveStream:
		return g.readObserveWatchEvents(ctx, query)
	default:
		if _, ok := looppkg.WatchEventsSessionIDFromStream(stream); ok {
			return g.readSessionWatchEvents(ctx, query, stream)
		}
		return nil, fmt.Errorf("%w: watch-events stream is unsupported: %q", looppkg.ErrValidation, stream)
	}
}

func watchEventsScopeClause(column string, scope store.ReadScope) (string, []any) {
	clauses, args := store.BuildClauses(store.ReadScopeClause(column, scope))
	if len(clauses) == 0 {
		return watchEventsAllRowsSQL, nil
	}
	return clauses[0], args
}

func decodeWatchEventPayload(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(trimmed))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("store: decode watch-event payload: %w", err)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func formatWatchEventAt(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func sortedWatchEventStreams(streams map[string]int64) []string {
	keys := make([]string, 0, len(streams))
	for key := range streams {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func uniqueTrimmedStrings(values []string) []string {
	seen := map[string]struct{}{}
	unique := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		unique = append(unique, trimmed)
	}
	slices.Sort(unique)
	return unique
}

func sqlInPlaceholders(values []string) (string, []any) {
	placeholders := make([]string, len(values))
	args := make([]any, len(values))
	for idx, value := range values {
		placeholders[idx] = "?"
		args[idx] = value
	}
	return strings.Join(placeholders, ", "), args
}
