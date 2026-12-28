package globaldb

import (
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// Navigator preserves the desktop's needs-you/finished/working/rest order.
var sessionCatalogNavigatorBandExpression = `(CASE ` + sessionCatalogBadgeExpression + ` WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 WHEN 'running' THEN 2 ELSE 3 END)`

func sessionCatalogNavigatorCursorClause(
	expr string,
	position store.SessionCatalogPosition,
	primary string,
) (string, []any) {
	band := *position.NavigatorBand
	clause := `(` + expr + ` > ? OR (` + expr + ` = ? AND
 (COALESCE(attention_changed_at, updated_at) < ? OR
 (COALESCE(attention_changed_at, updated_at) = ? AND id > ?))))`
	return clause, []any{band, band, primary, primary, strings.TrimSpace(position.ID)}
}
