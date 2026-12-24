package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

// The trace reads times and labels only. Each statement selects bounded JSON fields in SQL, so a
// tool output never becomes a Go value. A long command or error is in a content blob, and
// restoreToolText reads that blob to label the call.
//
// dynamic-sql: these statements share the tool key and the event types, so they stay constants of
// this owner. All values stay bound.

// traceToolKey is the tool lifecycle key of internal/transcript/projector.go. The index
// idx_events_tool_call stores the same expression, so change both together.
const traceToolKey = `COALESCE(
  CASE WHEN json_valid(e.content) THEN COALESCE(
    NULLIF(trim(e.content ->> '$.tool_call_id'), ''), NULLIF(trim(e.content ->> '$.toolCallId'), '')
  ) END, e.turn_id || ':' || e.id)`

// A turn starts at one of these events. A late tool result belongs to an earlier call, so it does
// not start the turn that received it.
const traceTurnTypes = `'user_message', 'synthetic_reentry', 'agent_message', 'thought', 'plan', 'tool_call',
  'usage', 'done', 'error', 'session.restart_interrupted', 'session.restart_skipped'`

const traceTurnStateTypes = `'usage', 'done', 'error', 'session.restart_interrupted', 'session.restart_skipped'`

const traceHeadColumns = `SELECT e.sequence, e.turn_id, e.type, COALESCE(t.turn_id, '') AS owner,
  CASE WHEN e.type IN ('tool_call', 'tool_result') THEN ` + traceToolKey + ` ELSE '' END AS call_id
FROM events AS e LEFT JOIN transcript_entries AS t ON t.entry_key = e.transcript_entry_key
WHERE e.archived = 0 AND e.sequence >= ? AND e.sequence < ? AND e.turn_id <> ''
  AND e.type IN ('tool_result', ` + traceTurnTypes + `)
ORDER BY e.sequence `

// traceInputChars and traceErrorChars are the limits of 'input' and 'error' in traceToolFacts.
const (
	traceInputChars = 1024
	traceErrorChars = 4096
)

const traceToolFacts = `CASE WHEN json_valid(e.content) THEN json_object(
  'canonical', substr(e.content ->> '$.canonical_tool_id', 1, 256),
  'provider', substr(e.content ->> '$.provider_tool_name', 1, 256),
  'name', substr(e.content ->> '$.tool_name', 1, 256),
  'title', substr(e.content ->> '$.title', 1, 1024),
  'category', substr(e.content ->> '$.tool_category', 1, 64),
  'kind', substr(e.content ->> '$.tool_kind', 1, 64),
  'strength', CAST(e.content ->> '$.tool_identity_strength' AS INTEGER),
  'target', substr(e.content ->> '$.tool_target', 1, 1024),
  'input', substr(COALESCE(
    e.content ->> '$.tool_input.command', e.content ->> '$.tool_input.file_path',
    e.content ->> '$.tool_input.path', e.content ->> '$.tool_input.pattern',
    e.content ->> '$.tool_input.query', e.content ->> '$.tool_input.url'), 1, 1024),
  'async', COALESCE(e.content ->> '$.provider_tool_async', 0) = 1,
  'failed', COALESCE(e.content ->> '$.tool_error', 0) = 1
    OR trim(COALESCE(e.content ->> '$.error', '')) <> ''
    OR trim(COALESCE(e.content ->> '$.tool_result.error', '')) <> '',
  'output', COALESCE(json_type(e.content, '$.tool_result'), 'null') <> 'null',
  'error', substr(COALESCE(
    NULLIF(trim(e.content ->> '$.tool_result.error'), ''), e.content ->> '$.error'), 1, 4096)
) ELSE '{}' END`

// traceToolRows searches idx_events_tool_call for each wanted call, so its cost follows the page and
// not the turn. The literal event types and the archived term let SQLite use that partial index.
const traceToolRows = `WITH wanted AS MATERIALIZED (
  SELECT value ->> 0 AS turn_id, value ->> 1 AS call_id FROM json_each(?)
)
SELECT w.turn_id, w.call_id, e.sequence, e.timestamp, e.content_encoding, ` + traceToolFacts + ` AS facts
FROM wanted AS w
CROSS JOIN transcript_entries AS t ON t.kind = 'assistant' AND t.turn_id = w.turn_id
CROSS JOIN events AS e ON e.transcript_entry_key = t.entry_key
  AND ` + traceToolKey + ` = w.call_id AND e.sequence >= ?
WHERE e.type = ? AND e.type IN ('tool_call', 'tool_result') AND e.archived = 0
ORDER BY e.sequence`

const traceOpenCalls = `SELECT turn_id, call_id
FROM (
  SELECT t.turn_id, ` + traceToolKey + ` AS call_id, e.type
  FROM json_each(?) AS w
  CROSS JOIN transcript_entries AS t ON t.kind = 'assistant' AND t.turn_id = w.value
  CROSS JOIN events AS e ON e.transcript_entry_key = t.entry_key
  WHERE e.type IN ('tool_call', 'tool_result') AND e.archived = 0
)
GROUP BY turn_id, call_id HAVING SUM(type = 'tool_result') = 0`

const traceTurnsWithCalls = `SELECT w.value FROM json_each(?) AS w WHERE EXISTS (
  SELECT 1 FROM transcript_entries AS t
  CROSS JOIN events AS e ON e.transcript_entry_key = t.entry_key
  WHERE t.kind = 'assistant' AND t.turn_id = w.value
    AND e.type IN ('tool_call', 'tool_result') AND e.archived = 0
)`

// traceTurnsInRange finds the turns that announced a call in a time range. A call starts at its first
// tool_call event. A call without one starts at its first tool_result event, and the type order puts it last.
const traceTurnsInRange = `SELECT DISTINCT turn_id
FROM (
  SELECT t.turn_id, e.timestamp,
    ROW_NUMBER() OVER (PARTITION BY t.turn_id, ` + traceToolKey + ` ORDER BY e.type, e.sequence) AS place
  FROM json_each(?) AS w
  CROSS JOIN transcript_entries AS t ON t.kind = 'assistant' AND t.turn_id = w.value
  CROSS JOIN events AS e ON e.transcript_entry_key = t.entry_key
  WHERE e.type IN ('tool_call', 'tool_result') AND e.archived = 0
)
WHERE place = 1 AND timestamp >= ? AND (? = '' OR timestamp < ?)`

// SQLite takes the timestamp from the row that has the minimum sequence.
const traceTurnStarts = `SELECT e.turn_id, MIN(e.sequence), e.timestamp
FROM json_each(?) AS w CROSS JOIN events AS e INDEXED BY idx_events_turn ON e.turn_id = w.value
WHERE e.type IN (` + traceTurnTypes + `) AND e.archived = 0
GROUP BY e.turn_id`

const traceTurnStates = `SELECT turn_id, sequence, timestamp, type, reason, tokens
FROM (
  SELECT e.turn_id, e.sequence, e.timestamp, e.type,
    CASE WHEN json_valid(e.content) THEN COALESCE(
      NULLIF(e.content ->> '$.prompt_stop_reason', ''), e.content ->> '$.stop_reason') END AS reason,
    CASE WHEN json_valid(e.content) THEN CAST(e.content ->> '$.usage.TotalTokens' AS INTEGER) END AS tokens,
    CASE WHEN json_valid(e.content) THEN e.content ->> '$.parent_tool_call_id' END AS parent
  FROM json_each(?) AS w CROSS JOIN events AS e INDEXED BY idx_events_turn ON e.turn_id = w.value
  WHERE e.type IN (` + traceTurnStateTypes + `) AND e.archived = 0
)
WHERE COALESCE(parent, '') = ''
ORDER BY sequence`

const traceTurnTotals = `SELECT turn_id, total_tokens FROM token_usage
WHERE turn_id IN (SELECT value FROM json_each(?)) AND total_tokens IS NOT NULL`

// traceKey identifies one call by the turn that announced it. A turn without a call has no call ID.
type traceKey struct {
	turn string
	call string
}

type traceHead struct {
	sequence int64
	turn     string
	kind     string
	key      traceKey
}

func (r *traceReader) heads(ctx context.Context, from, to int64, limit int, newest bool) ([]traceHead, error) {
	order := "ASC LIMIT ?"
	if newest {
		order = "DESC LIMIT ?"
	}
	heads := make([]traceHead, 0, min(limit, traceMaxChunk))
	err := r.each(ctx, "trace events", traceHeadColumns+order, func(rows *sql.Rows) error {
		var head traceHead
		if err := rows.Scan(&head.sequence, &head.turn, &head.kind, &head.key.turn, &head.key.call); err != nil {
			return err
		}
		heads = append(heads, head)
		return nil
	}, from, to, limit)
	return heads, err
}

type traceToolFactsJSON struct {
	Canonical string `json:"canonical"`
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Category  string `json:"category"`
	Kind      string `json:"kind"`
	Strength  int64  `json:"strength"`
	Target    string `json:"target"`
	Input     string `json:"input"`
	Async     int    `json:"async"`
	Failed    int    `json:"failed"`
	Output    int    `json:"output"`
	Error     string `json:"error"`
}

type traceToolRow struct {
	key        traceKey
	referenced bool
	event      transcript.TraceToolEvent
}

// toolRows reads the projected events of some calls in sequence order.
func (r *traceReader) toolRows(
	ctx context.Context, keys []traceKey, from int64, eventType string,
) (map[traceKey][]transcript.TraceToolEvent, error) {
	result := make(map[traceKey][]transcript.TraceToolEvent, len(keys))
	if len(keys) == 0 {
		return result, nil
	}
	pairs := make([][2]string, len(keys))
	for index, key := range keys {
		pairs[index] = [2]string{key.turn, key.call}
	}
	wanted, err := json.Marshal(pairs)
	if err != nil {
		return nil, fmt.Errorf("store: encode trace call ids: %w", err)
	}
	var found []traceToolRow
	err = r.each(ctx, "trace calls", traceToolRows, func(rows *sql.Rows) error {
		var key traceKey
		var sequence, encoding int64
		var timestamp, raw string
		if err := rows.Scan(&key.turn, &key.call, &sequence, &timestamp, &encoding, &raw); err != nil {
			return err
		}
		if err := checkContentEncoding(encoding); err != nil {
			return fmt.Errorf("%w at event sequence %d", err, sequence)
		}
		at, err := store.ParseTimestamp(timestamp)
		if err != nil {
			return err
		}
		var facts traceToolFactsJSON
		if err := json.Unmarshal([]byte(raw), &facts); err != nil {
			return fmt.Errorf("decode trace facts at %d: %w", sequence, err)
		}
		event := transcript.TraceToolEvent{
			Sequence:         sequence,
			At:               at,
			CallID:           key.call,
			Result:           eventType == traceResultType,
			CanonicalTool:    facts.Canonical,
			ProviderTool:     facts.Provider,
			ToolName:         facts.Name,
			Title:            facts.Title,
			Category:         facts.Category,
			ToolKind:         facts.Kind,
			Target:           facts.Target,
			InputTarget:      facts.Input,
			IdentityStrength: facts.Strength,
			Async:            facts.Async != 0,
			Failed:           facts.Failed != 0,
			HasOutput:        facts.Output != 0,
			Error:            facts.Error,
		}
		found = append(found, traceToolRow{key: key, referenced: encoding == contentReferenced, event: event})
		return nil
	}, string(wanted), from, eventType)
	if err != nil {
		return nil, err
	}
	if err := r.restoreToolText(ctx, found); err != nil {
		return nil, err
	}
	for _, row := range found {
		result[row.key] = append(result[row.key], row.event)
	}
	return result, nil
}

// restoreToolText replaces each blob reference with the start of its text. It holds the blobs of
// one query at a time, because one scan can have thousands of calls.
func (r *traceReader) restoreToolText(ctx context.Context, rows []traceToolRow) error {
	type field struct {
		value *string
		limit int
	}
	fields := make(map[contentHash][]field)
	for index := range rows {
		if !rows[index].referenced {
			continue
		}
		event := &rows[index].event
		for _, text := range []field{{&event.InputTarget, traceInputChars}, {&event.Error, traceErrorChars}} {
			if hash, ok := contentReference(*text.value); ok {
				fields[hash] = append(fields[hash], text)
			}
		}
	}
	queries := sqlcgen.New(r.tx)
	for hashes := range slices.Chunk(slices.Collect(maps.Keys(fields)), contentBlobQuerySize) {
		wanted := make(map[contentHash]struct{}, len(hashes))
		for _, hash := range hashes {
			wanted[hash] = struct{}{}
		}
		literals, err := loadContentLiterals(ctx, queries, wanted)
		if err != nil {
			return err
		}
		for hash, literal := range literals {
			var text string
			if err := json.Unmarshal([]byte(`"`+literal+`"`), &text); err != nil {
				return fmt.Errorf("store: decode trace text: %w", err)
			}
			for _, target := range fields[hash] {
				*target.value = firstTraceChars(text, target.limit)
			}
		}
	}
	return nil
}

// firstTraceChars counts characters, as substr does in traceToolFacts, and releases the full text.
func firstTraceChars(text string, limit int) string {
	for index := range text {
		if limit == 0 {
			return strings.Clone(text[:index])
		}
		limit--
	}
	return text
}

// openCalls returns the calls of some turns that have no result.
func (r *traceReader) openCalls(ctx context.Context, turns []string) ([]traceKey, error) {
	var keys []traceKey
	err := r.eachTurn(ctx, "open trace calls", traceOpenCalls, turns, func(rows *sql.Rows) error {
		var key traceKey
		if err := rows.Scan(&key.turn, &key.call); err != nil {
			return err
		}
		keys = append(keys, key)
		return nil
	})
	return keys, err
}

func (r *traceReader) turnsWithCalls(ctx context.Context, turns []string) (map[string]bool, error) {
	return r.matchingTurns(ctx, "trace turns", traceTurnsWithCalls, turns)
}

// turnsInRange returns the turns that have a call in the time range of the query.
func (r *traceReader) turnsInRange(ctx context.Context, turns []string) (map[string]bool, error) {
	var since, until string
	if !r.query.Since.IsZero() {
		since = store.FormatTimestamp(r.query.Since)
	}
	if !r.query.Until.IsZero() {
		until = store.FormatTimestamp(r.query.Until)
	}
	return r.matchingTurns(ctx, "trace turns in range", traceTurnsInRange, turns, since, until, until)
}

func (r *traceReader) matchingTurns(
	ctx context.Context, label, query string, turns []string, args ...any,
) (map[string]bool, error) {
	found := make(map[string]bool, len(turns))
	err := r.eachTurn(ctx, label, query, turns, func(rows *sql.Rows) error {
		var turn string
		if err := rows.Scan(&turn); err != nil {
			return err
		}
		found[turn] = true
		return nil
	}, args...)
	return found, err
}

type traceStart struct {
	sequence int64
	at       time.Time
}

func (r *traceReader) turnStarts(ctx context.Context, turns []string) (map[string]traceStart, error) {
	starts := make(map[string]traceStart, len(turns))
	err := r.eachTurn(ctx, "trace turn starts", traceTurnStarts, turns, func(rows *sql.Rows) error {
		var turn, timestamp string
		var start traceStart
		if err := rows.Scan(&turn, &start.sequence, &timestamp); err != nil {
			return err
		}
		at, err := store.ParseTimestamp(timestamp)
		if err != nil {
			return err
		}
		start.at = at
		starts[turn] = start
		return nil
	})
	return starts, err
}

// turnFacts reads the state of each started turn at the read snapshot.
func (r *traceReader) turnFacts(
	ctx context.Context, starts map[string]traceStart,
) (map[string]*transcript.TraceTurnFacts, error) {
	turns := slices.Sorted(maps.Keys(starts))
	states := make(map[string][]transcript.TraceTurnEvent, len(turns))
	err := r.eachTurn(ctx, "trace turn states", traceTurnStates, turns, func(rows *sql.Rows) error {
		var turn, timestamp string
		var reason sql.NullString
		var tokens sql.NullInt64
		var state transcript.TraceTurnEvent
		if err := rows.Scan(&turn, &state.Sequence, &timestamp, &state.Type, &reason, &tokens); err != nil {
			return err
		}
		at, err := store.ParseTimestamp(timestamp)
		if err != nil {
			return err
		}
		state.At, state.StopReason, state.Tokens = at, reason.String, nullableInt64Pointer(tokens)
		states[turn] = append(states[turn], state)
		return nil
	})
	if err != nil {
		return nil, err
	}
	stored := make(map[string]*int64, len(turns))
	err = r.eachTurn(ctx, "trace turn tokens", traceTurnTotals, turns, func(rows *sql.Rows) error {
		var turn string
		var total int64
		if err := rows.Scan(&turn, &total); err != nil {
			return err
		}
		stored[turn] = &total
		return nil
	})
	if err != nil {
		return nil, err
	}
	facts := make(map[string]*transcript.TraceTurnFacts, len(turns))
	for _, turn := range turns {
		start := starts[turn]
		facts[turn] = new(transcript.NewTraceTurnFacts(
			turn, start.sequence, start.at, turn == r.active, stored[turn], states[turn],
		))
	}
	return facts, nil
}

func (r *traceReader) eachTurn(
	ctx context.Context, label, query string, turns []string, scan func(*sql.Rows) error, args ...any,
) error {
	if len(turns) == 0 {
		return nil
	}
	ids, err := json.Marshal(turns)
	if err != nil {
		return fmt.Errorf("store: encode %s: %w", label, err)
	}
	return r.each(ctx, label, query, scan, append([]any{string(ids)}, args...)...)
}

func (r *traceReader) each(
	ctx context.Context, label, query string, scan func(*sql.Rows) error, args ...any,
) (err error) {
	rows, err := r.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query %s: %w", label, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close %s: %w", label, closeErr))
		}
	}()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("store: scan %s: %w", label, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate %s: %w", label, err)
	}
	return nil
}
