package sessiondb

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const (
	sessionEventColumns         = "id, sequence, turn_id, type, agent_name, content, archived, timestamp, content_encoding"
	sessionEventMetadataColumns = "id, sequence, turn_id, type, agent_name, timestamp"
)

// Tool boundaries split replies. Keep provider attribution without reading content blobs.
const sessionReplyColumns = `id, sequence, turn_id, type, agent_name,
CASE WHEN type IN ('tool_call', 'tool_result') AND json_valid(content) THEN (
  SELECT json_group_object(key, value) FROM json_each(events.content)
  WHERE key COLLATE NOCASE IN ('schema', 'type', 'parent_tool_call_id')
) ELSE content END AS content, archived, timestamp,
CASE WHEN type IN ('tool_call', 'tool_result') THEN 0 ELSE content_encoding END AS content_encoding`

func sessionEventProjection(query store.EventQuery) string {
	if query.ReplayShape {
		return sessionReplayShapeColumns
	}
	if query.ToolBoundariesOnly {
		return sessionReplyColumns
	}
	return sessionEventColumns
}

type eventQueryPlan struct {
	statement string
	args      []any
	reverse   bool
}

// dynamic-sql: selected projection, optional event predicates, cursor bounds, and reverse-limit paging change shape.
func buildEventQuerySQL(columns string, query store.EventQuery) (eventQueryPlan, error) {
	projection := strings.TrimSpace(columns)
	if projection == "" {
		return eventQueryPlan{}, fmt.Errorf("store: session event query projection is required")
	}
	if err := query.Validate(); err != nil {
		return eventQueryPlan{}, err
	}

	baseQuery := "SELECT " + projection + " FROM events"
	if query.BeforeSequence > 0 && !query.Since.IsZero() && !query.Until.IsZero() {
		// A bounded sequence cursor must advance without sorting the whole time window again.
		baseQuery += " INDEXED BY idx_events_sequence"
	}
	where, args := eventQueryFilters(query)
	baseQuery = store.AppendWhere(baseQuery, where)
	if query.Limit == 0 {
		return eventQueryPlan{statement: baseQuery + " ORDER BY sequence ASC", args: args}, nil
	}

	// Let SQLite stop at the newest matching rows without sorting their payloads again.
	reverse := query.AfterSequence == 0 && !query.Forward
	order := " ORDER BY sequence ASC LIMIT ?"
	if reverse {
		order = " ORDER BY sequence DESC LIMIT ?"
	}
	return eventQueryPlan{statement: baseQuery + order, args: append(args, query.Limit), reverse: reverse}, nil
}

func eventQueryFilters(query store.EventQuery) ([]string, []any) {
	where, args := store.BuildClauses(
		store.StringClause("id", query.ID),
		store.StringClause("type", query.Type),
		store.StringClause("agent_name", query.AgentName),
		store.StringClause("turn_id", query.TurnID),
		store.TimeClause("timestamp", ">=", query.Since),
		store.TimeClause("timestamp", "<", query.Until),
		store.Int64Clause("sequence", ">", max(query.AfterSequence, query.SequenceFloor)),
		store.Int64Clause("sequence", "<", query.BeforeSequence),
	)
	if len(query.Types) > 0 {
		where = append(where, "type IN ("+strings.TrimSuffix(strings.Repeat("?,", len(query.Types)), ",")+")")
		for _, kind := range query.Types {
			args = append(args, strings.TrimSpace(kind))
		}
	}
	if query.ExcludeTurnID != "" {
		where = append(where, "turn_id <> ?")
		args = append(args, query.ExcludeTurnID)
	}
	if query.TopLevelOnly {
		where = append(where, `NOT EXISTS (
			SELECT 1 FROM json_each(CASE WHEN json_valid(content) THEN content ELSE '{}' END)
			WHERE key COLLATE NOCASE = 'parent_tool_call_id' AND type = 'text' AND trim(value) <> ''
		)`)
	}
	switch query.Archive {
	case store.EventArchiveUnarchived:
		where = append(where, "archived = ?")
		args = append(args, 0)
	case store.EventArchiveArchived:
		where = append(where, "archived = ?")
		args = append(args, 1)
	}
	return where, args
}
