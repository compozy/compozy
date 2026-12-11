package sessiondb

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const (
	sessionEventColumns         = "id, sequence, turn_id, type, agent_name, content, archived, timestamp"
	sessionEventMetadataColumns = "id, sequence, turn_id, type, agent_name, timestamp"
)

func sessionEventProjection(query store.EventQuery) string {
	if query.ReplayShape {
		return sessionReplayShapeColumns
	}
	return sessionEventColumns
}

// dynamic-sql: selected projection, optional event predicates, cursor bounds, and reverse-limit paging change shape.
func buildEventQuerySQL(columns string, query store.EventQuery) (string, []any, error) {
	projection := strings.TrimSpace(columns)
	if projection == "" {
		return "", nil, fmt.Errorf("store: session event query projection is required")
	}
	if err := query.Validate(); err != nil {
		return "", nil, err
	}

	baseQuery := "SELECT " + projection + " FROM events"
	if query.BeforeSequence > 0 && !query.Since.IsZero() && !query.Until.IsZero() {
		// A bounded sequence cursor must advance without sorting the whole time window again.
		baseQuery += " INDEXED BY idx_events_sequence"
	}
	where, args := eventQueryFilters(query)
	baseQuery = store.AppendWhere(baseQuery, where)
	if query.Limit <= 0 {
		return baseQuery + sessionEventsOrderASCClause, args, nil
	}

	if query.AfterSequence > 0 || query.Forward {
		return baseQuery + " ORDER BY sequence ASC LIMIT ?", append(args, query.Limit), nil
	}

	return "SELECT " + projection +
			" FROM (" + baseQuery + " ORDER BY sequence DESC LIMIT ?) AS recent_events" +
			" ORDER BY sequence ASC",
		append(args, query.Limit),
		nil
}

func eventQueryFilters(query store.EventQuery) ([]string, []any) {
	where, args := store.BuildClauses(
		store.StringClause("id", query.ID),
		store.StringClause("type", query.Type),
		store.StringClause("agent_name", query.AgentName),
		store.StringClause("turn_id", query.TurnID),
		store.TimeClause("timestamp", ">=", query.Since),
		store.TimeClause("timestamp", "<", query.Until),
		store.Int64Clause("sequence", ">", query.AfterSequence),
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
