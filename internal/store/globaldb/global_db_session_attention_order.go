package globaldb

import (
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// The numeric branches match store.SessionCatalogAttentionRank. Needs-you rows
// lead, followed by unseen finished rows and then sessions with no attention.
var sessionCatalogAttentionRankExpression = `(CASE ` + sessionCatalogBadgeExpression + ` WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 ELSE 2 END)`

const sessionCatalogDisplayTitleExpression = `(CASE WHEN trim(COALESCE(name, '')) <> ''
 AND trim(name) <> id AND trim(name) <> trim(agent_name)
 THEN trim(name) ELSE 'New session' END)`

const sessionCatalogPrefix = "sessions."

const sessionCatalogNameExpression = "compozy_unicode_lower(" + sessionCatalogDisplayTitleExpression + ")"

// Match the first pending row used by QuotaWaitForSession. Ignore inputs from a prior queue generation.
func stoppedQuotaWaitSQL(owner string) string {
	return `(CASE WHEN ` + owner + `state = 'stopped' THEN COALESCE((
 SELECT json_extract(q.quota_wait_json, '$.attempt') < ` + strconv.Itoa(store.SessionQuotaRefusalLimit) + `
 FROM session_input_queue q WHERE q.session_id = ` + owner + `id
 AND q.session_generation = ` + owner + `input_generation
 AND q.quota_wait_json IS NOT NULL AND q.status IN ('queued','dispatching')
 ORDER BY q.enqueued_at, q.id LIMIT 1), 0) ELSE 0 END)`
}

// This expression follows session.CanonicalBadge precedence for durable snapshots.
// Health/supervision are runtime overlays and are applied by the manager before paging.
func sessionCatalogBadgeSQL(prefix string) string {
	owner := prefix
	if owner == "" {
		owner = sessionCatalogPrefix
	}
	visible := prefix + "blocker_ack_revision < " + prefix + "blocker_revision AND "
	daemonStop := prefix + "state = 'stopped' AND (" + prefix + "stop_reason = 'shutdown' OR (" + prefix +
		"stop_reason = 'user_canceled' AND trim(" + prefix + "stop_actor) = 'daemon' AND trim(" +
		prefix + "stop_detail) = 'daemon stopped by user'))"
	interruption := "(SELECT si.state FROM session_interruptions si " +
		"WHERE si.session_id = " + owner + "id AND si.state NOT IN ('continued','closed'))"
	attention := prefix + "archived_at IS NULL AND " + prefix + "parked_at IS NULL AND (" +
		prefix + "blocker_revision = 0 OR " + prefix + "blocker_ack_revision < " + prefix + "blocker_revision)"
	return `(CASE
 WHEN ` + visible + prefix + `stop_verification_failed = 1 AND ` + prefix + `state <> 'stopped' THEN 'needs-attention'
 WHEN ` + prefix + `state = 'stopped' AND trim(COALESCE(` + prefix + `failure_kind, ''))
 NOT IN ('', '` + string(store.FailureCanceled) + `') THEN (CASE WHEN ` + prefix + `failure_seen_at IS NULL THEN 'failed'
 WHEN ` + visible + prefix + `pending_credential_count > 0 THEN 'waiting-for-auth'
 WHEN ` + prefix + `later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN ` + stoppedQuotaWaitSQL(owner) + ` THEN
 (CASE WHEN ` + prefix + `later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'waiting' END)
 WHEN (` + daemonStop + ` OR ` + prefix + `state <> 'stopped') AND ` + interruption + ` IS NOT NULL THEN
 (CASE ` + interruption + ` WHEN 'asking' THEN CASE WHEN ` + attention + ` THEN 'waiting-for-input' ELSE 'idle' END
 WHEN 'needs_you' THEN CASE WHEN ` + attention + ` THEN 'needs-attention' ELSE 'idle' END
 WHEN 'unchecked' THEN 'idle' ELSE 'waiting' END)
 WHEN ` + visible + `(` + prefix + `pending_credential_count > 0 OR ` + prefix + `pending_permission_count > 0
 OR trim(COALESCE(` + prefix + `failure_kind, '')) IN ('` + string(store.FailurePermission) + `', '` +
		string(store.FailureProviderAuth) + `')
 OR (` + prefix + `state <> 'stopped' AND json_extract(CASE WHEN json_valid(` + prefix + `runtime_recovery_json)
 THEN ` + prefix + `runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN ` + visible + prefix + `pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN ` + prefix + `state = 'stopped' AND ` + prefix + `later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN ` + daemonStop + ` THEN CASE WHEN ` + prefix + `last_settled_revision > ` + prefix + `last_seen_revision THEN 'done' ELSE 'idle' END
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
	sessionCatalogQualifiedBadgeExpression = sessionCatalogBadgeSQL(sessionCatalogPrefix)
)

func sessionCatalogAttentionCursorClause(
	rankExpr string,
	position store.SessionCatalogPosition,
	primary string,
	secondary string,
	created string,
) (string, []any) {
	clause := `(` + rankExpr + ` > ? OR
		(` + rankExpr + ` = ? AND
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
