package globaldb

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func sessionCatalogOrderClause(q store.SessionCatalogPageQuery) (string, error) {
	sortKey := strings.TrimSpace(q.Sort)
	switch sortKey {
	case sessionCatalogSortNavigator:
		return " ORDER BY " + catalogPageRank(q) + " ASC, COALESCE(attention_changed_at, updated_at) DESC, id ASC", nil
	case sessionListSortActivity:
		return " ORDER BY " + catalogPageActivity(q) + " DESC, updated_at DESC, created_at DESC, id DESC", nil
	case sessionCatalogSortAttention:
		return " ORDER BY " + catalogPageRank(q) +
			" ASC, COALESCE(attention_changed_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC", nil
	case sessionCatalogSortManual:
		return sessionCatalogManualOrderClause, nil
	case sessionCatalogSortName:
		return " ORDER BY " + sessionCatalogNameExpression + " ASC, created_at DESC, id DESC", nil
	case sessionCatalogSortCreated:
		return heartbeatOrderByCreatedDesc, nil
	case sessionCatalogSortRecent:
		return " ORDER BY updated_at DESC, created_at DESC, id DESC", nil
	default:
		return "", fmt.Errorf("store: unsupported session catalog sort %q", sortKey)
	}
}

func sessionCatalogCursorClause(
	q store.SessionCatalogPageQuery,
	position store.SessionCatalogPosition,
) (string, []any) {
	sortKey := q.Sort
	primary := store.FormatTimestamp(position.PrimaryAt)
	secondary := store.FormatTimestamp(position.SecondaryAt)
	created := store.FormatTimestamp(position.CreatedAt)
	if strings.TrimSpace(sortKey) == sessionCatalogSortNavigator {
		return sessionCatalogNavigatorCursorClause(catalogPageRank(q), position, primary)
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
		key := catalogPageActivity(q)
		clause := `(` + key + ` < ? OR
			(` + key + ` = ? AND updated_at < ?) OR
			(` + key + ` = ? AND updated_at = ? AND created_at < ?) OR
			(` + key + ` = ? AND updated_at = ? AND created_at = ? AND id < ?))`
		return clause, []any{
			primary,
			primary, secondary,
			primary, secondary, created,
			primary, secondary, created, strings.TrimSpace(position.ID),
		}
	}
	if strings.TrimSpace(sortKey) == sessionCatalogSortAttention {
		return sessionCatalogAttentionCursorClause(catalogPageRank(q), position, primary, secondary, created)
	}
	clause := `(updated_at < ? OR (updated_at = ? AND created_at < ?) OR
		(updated_at = ? AND created_at = ? AND id < ?))`
	return clause, []any{primary, primary, created, primary, created, strings.TrimSpace(position.ID)}
}

func appendSubagentSessionFilter(where []string, filter string) []string {
	switch filter {
	case store.SubagentsExclude:
		return append(where, "(spawn_role IS NULL OR spawn_role <> 'subagent' OR started_by_kind = 'computer')")
	case store.SubagentsOnly:
		return append(where, "spawn_role = 'subagent'")
	default:
		return where
	}
}
