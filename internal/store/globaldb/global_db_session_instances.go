package globaldb

import (
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// Only current, authorized mains can match the small relation shared with live rows.
func catalogInstanceSource(q store.SessionCatalogPageQuery, source string, args []any) (string, []any, error) {
	if len(q.InstanceSignals) == 0 {
		return source, args, nil
	}
	values := make(map[string][6]string, len(q.InstanceSignals))
	for id, s := range q.InstanceSignals {
		var at string
		if s.ReportAt != nil {
			at = store.FormatTimestamp(*s.ReportAt)
		}
		values[id] = [6]string{s.InstanceID, s.ProfileID, s.WorkspaceID, s.AgentName, s.Column, at}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode catalog instances: %w", err)
	}
	// The inner relation avoids a second set of bindings for board and cursor expressions.
	return `(WITH signals AS MATERIALIZED (
 SELECT key AS main, value->>0 AS binding, value->>1 AS profile, value->>2 AS workspace,
 value->>3 AS agent, value->>4 AS col, value->>5 AS report FROM json_each(?)
 )
 SELECT sessions.*, CASE WHEN signals.col IS NULL THEN NULL
 WHEN signals.col = 'needs_you' THEN 'needs_you'
 WHEN trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END,
 '$.turn_id'), '')) <> '' THEN 'working' ELSE signals.col END AS instance_column,
 signals.report AS instance_report_at
 FROM ` + source + ` LEFT JOIN signals ON signals.main = sessions.id
 AND signals.binding = sessions.instance_id AND signals.profile = sessions.profile_id
 AND signals.workspace = sessions.workspace_id AND signals.agent = sessions.agent_name
 ) AS sessions`, append([]any{string(data)}, args...), nil
}

func catalogPageBadge(q store.SessionCatalogPageQuery) string {
	base := sessionCatalogBadgeExpression
	if len(q.Columns) > 0 {
		base = "board_badge"
	}
	return catalogInstanceBadgeSQL(q, base)
}

func catalogInstanceBadgeSQL(q store.SessionCatalogPageQuery, base string) string {
	if len(q.InstanceSignals) == 0 {
		return base
	}
	return `(CASE instance_column WHEN 'needs_you' THEN 'needs-attention'
 WHEN 'working' THEN 'running' WHEN 'waiting' THEN 'waiting' WHEN 'done' THEN 'idle'
 ELSE ` + base + ` END)`
}

func catalogPageColumn(q store.SessionCatalogPageQuery) string {
	if len(q.InstanceSignals) == 0 {
		return sessionCatalogBoardColumnExpression
	}
	return "COALESCE(instance_column, " + sessionCatalogBoardColumnExpression + ")"
}

func catalogPageRank(q store.SessionCatalogPageQuery) string {
	base := sessionCatalogAttentionRankExpression
	if q.Sort == sessionCatalogSortNavigator {
		base = sessionCatalogNavigatorBandExpression
	}
	if len(q.InstanceSignals) == 0 {
		return base
	}
	idle := "2"
	if q.Sort == sessionCatalogSortNavigator {
		idle = "3"
	}
	return "(CASE WHEN instance_column IS NULL THEN " + base +
		" WHEN instance_column = 'needs_you' THEN 0 WHEN instance_column = 'working' THEN 2 ELSE " + idle + " END)"
}

func catalogPageActivity(q store.SessionCatalogPageQuery) string {
	const base = "COALESCE(last_update_at, updated_at)"
	if len(q.InstanceSignals) == 0 {
		return base
	}
	return "MAX(" + base + ", COALESCE(instance_report_at, ''))"
}
