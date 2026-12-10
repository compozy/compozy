package globaldb

import (
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// The numeric branches match store.SessionCatalogAttentionRank. Needs-you rows
// lead, followed by unseen finished rows and then sessions with no attention.
const sessionCatalogAttentionRankExpression = `(CASE
	WHEN (stop_verification_failed = 1 AND state <> 'stopped')
		OR pending_permission_count > 0
		OR pending_clarify_count > 0
		OR (trim(COALESCE(failure_kind, '')) IN ('` + string(store.FailurePermission) + `', '` +
	string(store.FailureProviderAuth) + `') AND state <> 'stopped')
		OR (state = 'stopped'
			AND trim(COALESCE(failure_kind, '')) <> ''
			AND trim(COALESCE(failure_kind, '')) <> '` + string(store.FailureCanceled) + `'
			AND failure_seen_at IS NULL)
		OR (state = 'stopped' AND later_returned_at IS NOT NULL)
		OR (state = 'active'
			AND ended_early_turn_id <> ''
			AND trim(COALESCE(stall_state, '')) <> '` + store.SessionStallStateDetected + `'
			AND trim(COALESCE(json_extract(
				CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END,
				'$.turn_id'
			), '')) = '')
		THEN 0
	WHEN state = 'active'
		AND trim(COALESCE(stall_state, '')) <> '` + store.SessionStallStateDetected + `'
		AND trim(COALESCE(json_extract(
			CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END,
			'$.turn_id'
		), '')) = ''
		AND last_settled_revision > last_seen_revision
		THEN 1
	ELSE 2
END)`

const sessionCatalogDisplayTitleExpression = `(CASE WHEN trim(COALESCE(name, '')) <> ''
 AND trim(name) <> id AND trim(name) <> trim(agent_name)
 THEN trim(name) ELSE 'New session' END)`

const sessionCatalogNameExpression = "compozy_unicode_lower(" + sessionCatalogDisplayTitleExpression + ")"

// This expression follows session.CanonicalBadge precedence for durable snapshots.
// Health/supervision are runtime overlays and are applied by the manager before paging.
func sessionCatalogBadgeSQL(prefix string) string {
	return `(CASE
 WHEN ` + prefix + `stop_verification_failed = 1 AND ` + prefix + `state <> 'stopped' THEN 'needs-attention'
 WHEN ` + prefix + `state = 'stopped' AND trim(COALESCE(` + prefix + `failure_kind, ''))
 NOT IN ('', '` + string(store.FailureCanceled) + `') THEN (CASE WHEN ` + prefix + `failure_seen_at IS NULL THEN 'failed'
 WHEN ` + prefix + `later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN ` + prefix + `pending_permission_count > 0
 OR trim(COALESCE(` + prefix + `failure_kind, '')) IN ('` + string(store.FailurePermission) + `', '` +
		string(store.FailureProviderAuth) + `') THEN 'waiting-for-auth'
 WHEN ` + prefix + `pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN ` + prefix + `state = 'stopped' AND ` + prefix + `later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN ` + prefix + `state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(` + prefix + `stall_state, '')) = '` + store.SessionStallStateDetected + `' THEN 'hung'
 WHEN ` + prefix + `state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(` + prefix + `activity_json) THEN ` + prefix + `activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN ` + prefix + `state = 'active' AND ` + prefix + `ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN ` + prefix + `state = 'active' AND ` + prefix + `last_settled_revision > ` + prefix + `last_seen_revision THEN 'done'
 WHEN ` + prefix + `state = 'active' THEN 'idle'
 ELSE 'unknown' END)`
}

var (
	sessionCatalogBadgeExpression          = sessionCatalogBadgeSQL("")
	sessionCatalogQualifiedBadgeExpression = sessionCatalogBadgeSQL("sessions.")
)

const sessionCatalogAttentionOrderClause = " ORDER BY " + sessionCatalogAttentionRankExpression +
	" ASC, COALESCE(attention_changed_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC"

func sessionCatalogAttentionCursorClause(
	position store.SessionCatalogPosition,
	primary string,
	secondary string,
	created string,
) (string, []any) {
	clause := `(` + sessionCatalogAttentionRankExpression + ` > ? OR
		(` + sessionCatalogAttentionRankExpression + ` = ? AND
			(COALESCE(attention_changed_at, updated_at) < ? OR
			(COALESCE(attention_changed_at, updated_at) = ? AND updated_at < ?) OR
			(COALESCE(attention_changed_at, updated_at) = ? AND updated_at = ? AND created_at < ?) OR
			(COALESCE(attention_changed_at, updated_at) = ? AND updated_at = ? AND created_at = ? AND id < ?))))`
	rank := int(position.AttentionRank)
	return clause, []any{
		rank,
		rank, primary,
		primary, secondary,
		primary, secondary, created,
		primary, secondary, created, strings.TrimSpace(position.ID),
	}
}
