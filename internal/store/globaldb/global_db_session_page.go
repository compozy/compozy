package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/store"
)

const (
	sessionCatalogSessionTypeColumn = "session_type"
	sessionCatalogSpawnRoleColumn   = "spawn_role"
	sessionCatalogSortRecent        = "recent"
	sessionCatalogSortCreated       = "created"
	sessionCatalogSortName          = "name"
	sessionCatalogSortNavigator     = "navigator"
	sessionCatalogSortAttention     = "attention"
)

// The phase index can find all hidden targets once, independently of the
// catalog rows. Exclude empty (unassigned) move IDs before the anti-join.
const sessionCatalogVisibleMove = `(sessions.id IS NULL OR sessions.id NOT IN (
 SELECT session_id FROM session_moves
 WHERE session_id <> '' AND role = 'target' AND phase IN ('preparing','prepared')))`

const sessionCatalogVerdictOnlyExpression = `(session_type = 'system' AND EXISTS (
 SELECT 1 FROM session_creation_profiles AS policy
 WHERE policy.profile_ref = sessions.creation_profile_ref
 AND json_extract(policy.profile_json, '$.runtime_mode') = 'verdict-only'))`

// sessionCatalogHierarchyChildExpression is store.HierarchyParentSessionID in SQL: a parented
// session is a child of its parent unless it was continued or forked from it, which names the
// source as provenance and makes the session a new top-level session.
var sessionCatalogHierarchyChildExpression = fmt.Sprintf(
	"(COALESCE(parent_session_id, '') <> '' AND lineage_kind NOT IN ('%s', '%s'))",
	store.LineageKindContinue,
	store.LineageKindFork,
)

// Agent messages wait in the input queue while a session is parked; only parked
// rows pay for the count.
const sessionLaterPendingMessagesExpression = `(CASE WHEN parked_at IS NULL THEN 0 ELSE (
 SELECT COUNT(1) FROM session_input_queue AS later_input
 WHERE later_input.session_id = sessions.id AND later_input.status = 'queued'
 AND later_input.origin_class = 'agent'
 AND later_input.session_generation = sessions.input_generation) END)`

const sessionInfoSelectQuery = `SELECT COALESCE(instance_id, ''), initiator_kind, initiator_id,
 effective_workspace_access,
 id, profile_id, name, agent_name, provider, model,
	reasoning_effort, speed,
	acp_options_json, speed_resolution_json, runtime_status, runtime_transition, runtime_failure,
	runtime_generation, runtime_recovery_json,
	selected_provider, selected_model, selected_reasoning_effort, selected_speed, selected_acp_options_json,
	runtime_selection_revision, workspace_id, worktree_id,
	session_type,
	parent_session_id, root_session_id, spawn_depth, spawn_role, ttl_expires_at,
	auto_stop_on_parent, notify_creator, spawn_budget_json, permission_policy_json,
	lineage_kind, origin_message_id, origin_agent_name,
	state, archived_at, acp_session_id, stop_actor, stop_seq, stop_reason,
	stop_escalated, stop_verification_failed, stop_detail,
	failure_kind, failure_summary, crash_bundle_path,
	subprocess_pid, subprocess_started_at, last_update_at, stall_state, stall_reason,
	activity_json, attached_to, attach_expires_at, transcript_epoch,
	pending_permission_count, pending_clarify_count, attention_revision,
	last_settled_revision, last_seen_revision, last_seen_at, attention_changed_at, ended_early_turn_id,
	soul_snapshot_id, soul_digest, parent_soul_digest,
	parked_at, park_reason, park_until, later_returned_at, ` + sessionLaterPendingMessagesExpression + `,
	failure_seen_at, pinned_at,
	annotation_namespace, annotation_key, annotation_kind, annotation_name, annotation_fold, annotation_intent,
	created_at, updated_at, ` + sessionCatalogVerdictOnlyExpression + `
FROM sessions`

// PageSessions returns one bounded durable-catalog page and a filter-scoped total.
func (g *SessionRepo) PageSessions(
	ctx context.Context,
	query store.SessionCatalogPageQuery,
) (page store.SessionCatalogPage, err error) {
	if err := g.checkReady(ctx, "page sessions"); err != nil {
		return store.SessionCatalogPage{}, err
	}
	if err := query.Validate(); err != nil {
		return store.SessionCatalogPage{}, err
	}
	if query.Labels.Enabled() || query.Sort == "label" {
		return g.pageLabels(ctx, query)
	}
	now := g.now()

	where, args, err := sessionCatalogPageFilters(query, store.FormatTimestamp(now))
	if err != nil {
		return store.SessionCatalogPage{}, err
	}
	singleQuery := query.SkipTotal &&
		(query.Folder == "" || len(query.ExcludeIDs) == 0) &&
		!needsCatalogOverlayMains(&query) &&
		!sessionCatalogPinnedSort(query)
	if singleQuery {
		page.Sessions, err = querySessionCatalogRows(ctx, g.readDB, query, where, args)
		if err != nil {
			return store.SessionCatalogPage{}, err
		}
		clearExpiredSessionAttaches(page.Sessions, now)
		return page, nil
	}

	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.SessionCatalogPage{}, fmt.Errorf("store: begin session catalog page transaction: %w", err)
	}
	defer func() {
		joinCleanupError(&err, rollbackTx(tx, "session catalog page"))
	}()

	if err := readSessionCatalogPageOverlay(ctx, tx, &query, &page); err != nil {
		return store.SessionCatalogPage{}, err
	}
	if !query.SkipTotal {
		if err := countSessionCatalogPage(ctx, tx, query, where, args, &page); err != nil {
			return store.SessionCatalogPage{}, err
		}
	}
	if sessionCatalogPinnedSort(query) {
		page.Sessions, err = queryPinnedSessionCatalogRows(ctx, tx, query, where, args)
	} else {
		page.Sessions, err = querySessionCatalogRows(ctx, tx, query, where, args)
	}
	if err != nil {
		return store.SessionCatalogPage{}, err
	}
	// Reading a page must not acquire the writer or sweep unrelated history.
	// Expired leases are absent in the read projection; attach mutations still
	// own durable lease reclamation.
	clearExpiredSessionAttaches(page.Sessions, now)
	if err := tx.Commit(); err != nil {
		return store.SessionCatalogPage{}, fmt.Errorf("store: commit session catalog page transaction: %w", err)
	}
	return page, nil
}

func readSessionCatalogPageOverlay(
	ctx context.Context,
	tx *sql.Tx,
	query *store.SessionCatalogPageQuery,
	page *store.SessionCatalogPage,
) error {
	if needsCatalogOverlayMains(query) {
		mains, err := readCatalogOverlayMains(ctx, tx, query.ExcludeIDs)
		if err != nil {
			return err
		}
		page.OverlayMains = mains
	}
	if query.Folder != "" && len(query.ExcludeIDs) != 0 {
		members, err := readSessionCatalogFolderOverlay(ctx, tx, *query)
		if err != nil {
			return err
		}
		page.FolderMemberIDs = members
	}
	return nil
}

func clearExpiredSessionAttaches(sessions []store.SessionInfo, now time.Time) {
	for index := range sessions {
		info := &sessions[index]
		if expiry := info.AttachExpiresAtValue(); expiry != nil && !expiry.After(now) {
			info.SetAttach("", nil)
		}
	}
}

func countSessionCatalogPage(
	ctx context.Context,
	tx *sql.Tx,
	query store.SessionCatalogPageQuery,
	where []string,
	args []any,
	page *store.SessionCatalogPage,
) error {
	source, sourceArgs, err := sessionCatalogPageSource(query)
	if err != nil {
		return err
	}
	if sessionCatalogPinnedSort(query) {
		// A pinned page counts pins: the subtrees they carry list with them.
		page.PinnedRootIDs, err = pageSessionCatalogPinnedRoots(ctx, tx, query, where, args)
		if err != nil {
			return err
		}
		page.Total = len(page.PinnedRootIDs)
		return nil
	}
	// Stopped rows can need attention but never count as running. Skip their
	// second badge evaluation while counting the same filtered population.
	badgeExpr := sessionCatalogBadgeExpression
	if len(query.Columns) > 0 {
		badgeExpr = "board_badge"
	}
	countQuery := store.AppendWhere(
		"SELECT COUNT(*), COUNT(*) FILTER (WHERE state <> 'stopped' AND "+badgeExpr+" = '"+
			runtimeStatusRunning+"'), COUNT(*) FILTER (WHERE "+badgeExpr+" IN ("+
			sessionCatalogNeedsYouBadges+")) FROM "+source,
		where,
	)
	// dynamic-sql: page filters and exclusion slices alter the count query structure.
	if err := tx.QueryRowContext(ctx, countQuery, append(sourceArgs, args...)...).
		Scan(&page.Total, &page.Working, &page.NeedsYou); err != nil {
		return fmt.Errorf("store: count session catalog page: %w", err)
	}
	return nil
}

type sessionCatalogRowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func querySessionCatalogRows(
	ctx context.Context,
	exec sessionCatalogRowQuerier,
	query store.SessionCatalogPageQuery,
	baseWhere []string,
	baseArgs []any,
) (sessions []store.SessionInfo, err error) {
	where := append([]string(nil), baseWhere...)
	args := append([]any(nil), baseArgs...)
	if query.After != nil {
		cursorClause, cursorArgs := sessionCatalogCursorClause(query.Sort, *query.After)
		where = append(where, cursorClause)
		args = append(args, cursorArgs...)
	}
	source, sourceArgs, err := sessionCatalogPageSource(query)
	if err != nil {
		return nil, err
	}
	order, err := sessionCatalogOrderClause(query.Sort)
	if err != nil {
		return nil, err
	}
	// Across archive and state boundaries the recency indexes cannot supply
	// the full order. Rank rowids first so SQLite sorts no payload or queue data.
	rankFirst := len(query.Columns) == 0 && query.Archive == store.SessionArchiveInclude && query.State == "" &&
		(query.Sort == sessionCatalogSortRecent || query.Sort == sessionListSortActivity)
	selectQuery := "SELECT rowid FROM sessions"
	if !rankFirst {
		selectQuery = strings.TrimSuffix(sessionInfoSelectQuery, "FROM sessions") + "FROM " + source
	}
	sqlQuery := store.AppendWhere(selectQuery, where) + order
	sqlQuery, args = store.AppendLimit(sqlQuery, append(sourceArgs, args...), query.Limit)
	if rankFirst {
		sqlQuery = sessionInfoSelectQuery + " WHERE rowid IN (" + sqlQuery + ")" + order
	}

	// dynamic-sql: keyset direction, cursor predicates, filters, and limit alter the page query structure.
	rows, err := exec.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query session catalog page: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinCleanupError(&err, fmt.Errorf("store: close session catalog page rows: %w", closeErr))
		}
	}()

	sessions = make([]store.SessionInfo, 0, query.Limit)
	var reader sessionInfoScanner
	for rows.Next() {
		sessionInfo, scanErr := reader.scan(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		sessions = append(sessions, sessionInfo)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate session catalog page: %w", err)
	}
	return sessions, nil
}

func appendSessionCatalogVisibilityFilters(where []string, query store.SessionCatalogPageQuery) []string {
	where = append(where, "session_type <> 'triage'", sessionNotReplaced, sessionSideVisible)
	if query.ExcludeVerdictOnly {
		where = append(where, "NOT "+sessionCatalogVerdictOnlyExpression)
	}
	if query.ExcludeFinishedAutomation {
		where = append(where, "NOT "+sessionCatalogFinishedAutomationExpression)
	}
	if query.ExcludeAutomation {
		where = append(where, "NOT "+sessionCatalogAutomationRunExpression)
	}
	return appendSubagentSessionFilter(where, query.Subagents)
}

// appendSessionWorkspaceIDsFilter narrows to the All projects Project filter; @user selects User rows.
func appendSessionWorkspaceIDsFilter(where []string, args []any, workspaceIDs []string) ([]string, []any, error) {
	if len(workspaceIDs) == 0 {
		return where, args, nil
	}
	ids := append([]string(nil), workspaceIDs...)
	for i, id := range ids {
		if id == workspaceaccess.UserSelector {
			ids[i] = ""
		}
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode session workspace filter: %w", err)
	}
	where = append(where, "workspace_id IN (SELECT CAST(value AS TEXT) FROM json_each(?))")
	return where, append(args, string(encoded)), nil
}

// appendSessionExcludeRootFilter leaves out one session and every session rooted at it.
func appendSessionExcludeRootFilter(where []string, args []any, rootID string) ([]string, []any) {
	rootID = strings.TrimSpace(rootID)
	if rootID == "" {
		return where, args
	}
	where = append(where, "id <> ?", "(root_session_id IS NULL OR root_session_id <> ?)")
	return where, append(args, rootID, rootID)
}

func sessionCatalogPageFilters(
	query store.SessionCatalogPageQuery,
	now string,
) ([]string, []any, error) {
	where, args := store.BuildClauses(
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.SessionWorkspaceClause(query.WorkspaceID),
		store.StringClause("worktree_id", query.WorktreeID),
		store.StringClause("state", query.State),
		store.StringClause(sessionCatalogSessionTypeColumn, query.SessionType),
		store.StringClause("agent_name", query.AgentName),
		store.StringClause("parent_session_id", query.ParentSessionID),
		store.StringClause("root_session_id", query.RootSessionID),
		store.StringClause("lineage_kind", string(query.LineageKind)),
	)
	if query.LabelEligible != nil {
		var filterErr error
		where, args, filterErr = appendSessionFacetSet(where, args, "id", query.LabelEligible, store.SessionFacetIs)
		if filterErr != nil {
			return nil, nil, filterErr
		}
		if len(query.LabelEligible) == 0 {
			where = append(where, "0")
		}
	}
	where = append(where, sessionCatalogVisibleMove)
	where, args = appendSessionAnnotationFilter(where, args, query.AnnotationFilter)
	where, args = appendSessionExcludeRootFilter(where, args, query.ExcludeRootSessionID)
	where, args = appendSessionCatalogFolderFilter(where, args, query)
	where, args, err := appendSessionCatalogListFacets(where, args, &query)
	if err != nil {
		return nil, nil, err
	}
	where, args, err = appendSessionCatalogSearch(where, args, query)
	if err != nil {
		return nil, nil, err
	}
	where, args = appendSessionCatalogBadgeAndColumnFilters(where, args, query)
	where = appendSessionCatalogVisibilityFilters(where, query)
	if query.Resumable {
		where = append(where, sessionListResumableWhere)
		args = append(args, now)
	}
	where, args = appendSessionArchiveFilter(where, args, query.Archive)
	where = appendSessionLaterFilter(where, query.Later)
	where = appendSessionPinnedFilter(where, query.Pinned)
	return appendSessionCatalogExclusions(
		where,
		args,
		query.ExcludeIDs,
		query.ExcludeSessionTypes,
		query.ExcludeSpawnRoles,
	)
}

func appendSessionCatalogExclusions(
	where []string, args []any, ids, types, roles []string,
) ([]string, []any, error) {
	where, args, err := appendSessionCatalogExclusion(where, args, "id", ids)
	if err != nil {
		return nil, nil, err
	}
	where, args, err = appendSessionCatalogExclusion(where, args, sessionCatalogSessionTypeColumn, types)
	if err != nil {
		return nil, nil, err
	}
	return appendSessionCatalogExclusion(where, args, sessionCatalogSpawnRoleColumn, roles)
}

func appendSessionCatalogBadgeAndColumnFilters(
	where []string, args []any, query store.SessionCatalogPageQuery,
) ([]string, []any) {
	if query.AttentionOnly {
		where = append(
			where,
			sessionCatalogBadgeExpression+" IN ('needs-attention', 'waiting-for-auth', 'waiting-for-input', 'failed')",
		)
	}
	if len(query.Badges) > 0 {
		placeholders := make([]string, len(query.Badges))
		for index, badge := range query.Badges {
			placeholders[index] = "?"
			args = append(args, badge)
		}
		where = append(where, sessionCatalogBadgeExpression+" IN ("+strings.Join(placeholders, ",")+")")
	}
	if query.HideChildren {
		where = append(where, "NOT "+sessionCatalogHierarchyChildExpression)
	}
	if len(query.Columns) > 0 {
		placeholders := make([]string, len(query.Columns))
		for index, column := range query.Columns {
			placeholders[index] = "?"
			args = append(args, column)
		}
		where = append(where, sessionCatalogBoardColumnExpression+" IN ("+strings.Join(placeholders, ",")+")")
	}
	return where, args
}

func appendSessionArchiveFilter(
	where []string,
	args []any,
	filter store.SessionArchiveFilter,
) ([]string, []any) {
	switch filter {
	case store.SessionArchiveExclude:
		where = append(where, "archived_at IS NULL")
	case store.SessionArchiveOnly:
		where = append(where, "archived_at IS NOT NULL")
	}
	return where, args
}

func appendSessionLaterFilter(where []string, filter store.SessionLaterFilter) []string {
	switch filter {
	case store.SessionLaterExclude:
		return append(where, "parked_at IS NULL")
	case store.SessionLaterOnly:
		return append(where, "parked_at IS NOT NULL")
	default:
		return where
	}
}

func appendSessionCatalogExclusion(
	where []string,
	args []any,
	column string,
	values []string,
) ([]string, []any, error) {
	expression, caseFold, err := sessionCatalogExclusionExpression(column)
	if err != nil {
		return nil, nil, err
	}
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if caseFold {
			value = strings.ToLower(value)
		}
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	if len(normalized) == 0 {
		return where, args, nil
	}
	if len(normalized) == 1 {
		where = append(where, expression+" <> ?")
		args = append(args, normalized[0])
		return where, args, nil
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode session catalog %s exclusions: %w", column, err)
	}
	where = append(where, expression+" NOT IN (SELECT CAST(value AS TEXT) FROM json_each(?))")
	args = append(args, string(encoded))
	return where, args, nil
}

func sessionCatalogExclusionExpression(column string) (string, bool, error) {
	switch column {
	case "id":
		return "id", false, nil
	case sessionCatalogSessionTypeColumn:
		return "lower(COALESCE(session_type, ''))", true, nil
	case sessionCatalogSpawnRoleColumn:
		return "lower(COALESCE(spawn_role, ''))", true, nil
	default:
		return "", false, fmt.Errorf("store: unsupported session catalog exclusion column %q", column)
	}
}

var _ store.SessionCatalogPager = (*SessionRepo)(nil)
