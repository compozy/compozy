package globaldb

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func sessionCatalogOrderClause(sortKey string) (string, error) {
	switch strings.TrimSpace(sortKey) {
	case sessionCatalogSortNavigator:
		return sessionCatalogNavigatorOrderClause, nil
	case sessionCatalogSortName:
		return " ORDER BY " + sessionCatalogNameExpression + " ASC, created_at DESC, id DESC", nil
	case sessionCatalogSortCreated:
		return heartbeatOrderByCreatedDesc, nil
	case sessionCatalogSortRecent:
		return " ORDER BY updated_at DESC, created_at DESC, id DESC", nil
	case sessionListSortActivity:
		return " ORDER BY COALESCE(last_update_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC", nil
	case sessionCatalogSortAttention:
		return sessionCatalogAttentionOrderClause, nil
	case sessionCatalogSortManual:
		return sessionCatalogManualOrderClause, nil
	default:
		return "", fmt.Errorf("store: unsupported session catalog sort %q", sortKey)
	}
}

func sessionCatalogCursorClause(
	sortKey string,
	position store.SessionCatalogPosition,
) (string, []any) {
	primary := store.FormatTimestamp(position.PrimaryAt)
	secondary := store.FormatTimestamp(position.SecondaryAt)
	created := store.FormatTimestamp(position.CreatedAt)
	if strings.TrimSpace(sortKey) == sessionCatalogSortNavigator {
		return sessionCatalogNavigatorCursorClause(position, primary)
	}
	if strings.TrimSpace(sortKey) == sessionCatalogSortManual {
		return sessionCatalogManualCursorClause(position, created)
	}
	if strings.TrimSpace(sortKey) == sessionCatalogSortName {
		return `(` + sessionCatalogNameExpression + ` > ? OR (` + sessionCatalogNameExpression + ` = ? AND
			(created_at < ? OR (created_at = ? AND id < ?))))`, []any{
			*position.Name, *position.Name, created, created, strings.TrimSpace(position.ID),
		}
	}
	if strings.TrimSpace(sortKey) == sessionCatalogSortCreated {
		return `(created_at < ? OR (created_at = ? AND id < ?))`, []any{
			created,
			created,
			strings.TrimSpace(position.ID),
		}
	}
	if strings.TrimSpace(sortKey) == sessionListSortActivity {
		clause := `(COALESCE(last_update_at, updated_at) < ? OR
			(COALESCE(last_update_at, updated_at) = ? AND updated_at < ?) OR
			(COALESCE(last_update_at, updated_at) = ? AND updated_at = ? AND created_at < ?) OR
			(COALESCE(last_update_at, updated_at) = ? AND updated_at = ? AND created_at = ? AND id < ?))`
		return clause, []any{
			primary,
			primary, secondary,
			primary, secondary, created,
			primary, secondary, created, strings.TrimSpace(position.ID),
		}
	}
	if strings.TrimSpace(sortKey) == sessionCatalogSortAttention {
		return sessionCatalogAttentionCursorClause(position, primary, secondary, created)
	}
	clause := `(updated_at < ? OR (updated_at = ? AND created_at < ?) OR
		(updated_at = ? AND created_at = ? AND id < ?))`
	return clause, []any{primary, primary, created, primary, created, strings.TrimSpace(position.ID)}
}

func appendSubagentSessionFilter(where []string, filter string) []string {
	switch filter {
	case "exclude":
		return append(where, "(spawn_role IS NULL OR spawn_role <> 'subagent')")
	case "only":
		return append(where, "spawn_role = 'subagent'")
	default:
		return where
	}
}
