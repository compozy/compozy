package globaldb

import (
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func sessionTerminalApprovalFacetStatement(where []string) string {
	eligible := store.AppendWhere("SELECT id, workspace_id, profile_id FROM sessions", where)
	var statement strings.Builder
	statement.WriteString(`SELECT eligible.workspace_id, eligible.profile_id, COUNT(1) AS approval_count
 FROM session_pending_interactions AS interactions
 JOIN (`)
	statement.WriteString(eligible)
	// The active-status predicate exposes the existing partial index to SQLite.
	statement.WriteString(`) AS eligible ON eligible.id = interactions.session_id
 WHERE interactions.kind = 'permission' AND interactions.status = 'pending'
 AND interactions.status IN ('pending', 'orphaned')
 AND instr(COALESCE(json_extract(interactions.payload_json, '$.tool_id'), ''), 'compozy__terminal_') = 1
 GROUP BY eligible.workspace_id, eligible.profile_id ORDER BY eligible.workspace_id`)
	return statement.String()
}
