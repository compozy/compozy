package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const sessionCatalogFacetsOperation = "session catalog facets"

// SessionCatalogFacets counts eligible durable badge and approval metadata.
// It never scans rich rows, per-session databases, or health/transcript payloads.
func (g *SessionRepo) SessionCatalogFacets(
	ctx context.Context,
	query store.SessionCatalogPageQuery,
) (result store.SessionCatalogFacetResult, err error) {
	if err := g.checkReady(ctx, sessionCatalogFacetsOperation); err != nil {
		return result, err
	}
	if err := query.Validate(); err != nil {
		return result, err
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, fmt.Errorf("store: begin session catalog facets transaction: %w", err)
	}
	defer func() {
		joinCleanupError(&err, rollbackTx(tx, sessionCatalogFacetsOperation))
	}()

	approvalExclusions := query.ExcludeIDs
	query.ExcludeIDs = append(slices.Clone(query.ExcludeIDs), query.FacetOverlayIDs...)
	result.OverlayMains, err = filterLiveLabelKinds(ctx, tx, &query)
	if err != nil {
		return result, err
	}
	now := store.FormatTimestamp(g.now())
	if query.Labels.Enabled() {
		f, e := buildLabelFilter(ctx, tx, &query, false)
		if e != nil {
			return result, e
		}
		result.Labels.Revision = query.Labels.Revision
		if query.Labels.GroupBy != "" {
			// The summary row contains all distinct bucket totals. No page rows
			// need hydration, and the ordinary chips use this same snapshot.
			summary := query
			summary.Limit, summary.After = 0, nil
			rows, e := f.matchingRows(ctx, tx, summary, now)
			if e != nil {
				return result, e
			}
			var page store.SessionCatalogPage
			if _, e = f.cut(rows, summary, &page); e != nil {
				return result, e
			}
			result.Labels.Buckets = page.Labels.Buckets
		}
		if query.Folder != "" {
			query.LabelEligible, err = f.folderMembers(ctx, tx, query)
			if err != nil {
				return result, err
			}
			// The partition already applies to badges, approvals and Later.
			query.Folder = ""
		}
		result.Labels.Eligible = make(map[string]bool, len(query.LabelEligible))
		for _, id := range query.LabelEligible {
			result.Labels.Eligible[id] = true
		}
	} else if query.Folder != "" && len(query.FacetOverlayIDs) > 0 {
		members, e := readSessionCatalogFolderOverlay(ctx, tx, query)
		if e != nil {
			return result, e
		}
		result.Labels.Eligible = make(map[string]bool, len(query.FacetOverlayIDs))
		for _, id := range query.FacetOverlayIDs {
			_, filed := members[id]
			result.Labels.Eligible[id] = filed != (query.Folder == store.SessionCatalogRootFolder)
		}
	}
	query.Badges = nil
	query.Columns = nil
	query.AttentionOnly = false
	query.Search = ""
	approvalQuery := query
	approvalQuery.ExcludeIDs = approvalExclusions
	if err := readSessionBadgeFacets(ctx, tx, query, now, &result); err != nil {
		return result, err
	}
	if err := addTerminalApprovalFacets(ctx, tx, approvalQuery, now, &result); err != nil {
		return result, err
	}
	if result.Later, err = sessionCatalogLaterCount(ctx, tx, query, now); err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("store: commit session catalog facets transaction: %w", err)
	}
	return result, nil
}

func readSessionBadgeFacets(
	ctx context.Context,
	tx *sql.Tx,
	query store.SessionCatalogPageQuery,
	now string,
	result *store.SessionCatalogFacetResult,
) (err error) {
	where, args, err := sessionCatalogPageFilters(query, now)
	if err != nil {
		return err
	}
	// dynamic-sql: catalog scope and exclusion slices share the owning page filters.
	var statement strings.Builder
	source, sourceArgs, err := sessionCatalogBoardSource(query.RepositoryKeys, query.DefaultBranches)
	if err != nil {
		return err
	}
	selection := "SELECT workspace_id, profile_id, board_badge, " +
		sessionCatalogBoardColumnExpression + ", COUNT(1) FROM " + source
	statement.WriteString(store.AppendWhere(selection, where))
	statement.WriteString(" GROUP BY workspace_id, profile_id, 3, 4 ORDER BY workspace_id")
	args = append(sourceArgs, args...)

	rows, err := tx.QueryContext(ctx, statement.String(), args...)
	if err != nil {
		return fmt.Errorf("store: query session catalog facets: %w", err)
	}
	defer func() {
		err = joinRowsCloseError(rows, err, sessionCatalogFacetsOperation)
	}()
	return scanSessionBadgeFacets(rows, result)
}

func scanSessionBadgeFacets(rows *sql.Rows, result *store.SessionCatalogFacetResult) error {
	result.ByWorkspace = make([]store.WorkspaceSessionCatalogFacets, 0)
	profiles := map[string]store.SessionCatalogFacets{}
	for rows.Next() {
		var workspaceID, profileID, badge, column string
		var count int
		if err := rows.Scan(&workspaceID, &profileID, &badge, &column, &count); err != nil {
			return fmt.Errorf("store: scan session catalog facets: %w", err)
		}
		if len(result.ByWorkspace) == 0 || result.ByWorkspace[len(result.ByWorkspace)-1].WorkspaceID != workspaceID {
			result.ByWorkspace = append(
				result.ByWorkspace,
				store.WorkspaceSessionCatalogFacets{WorkspaceID: workspaceID},
			)
		}
		workspace := &result.ByWorkspace[len(result.ByWorkspace)-1]
		addCatalogBadgeCount(&workspace.Facets, badge, count)
		workspace.Facets.Board.Add(column, count)
		addCatalogBadgeCount(&result.Facets, badge, count)
		result.Facets.Board.Add(column, count)
		facets := profiles[profileID]
		addCatalogBadgeCount(&facets, badge, count)
		facets.Board.Add(column, count)
		profiles[profileID] = facets
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate session catalog facets: %w", err)
	}
	result.ByProfile = sortedProfileCatalogFacets(profiles)
	return nil
}

// sessionCatalogLaterCount counts the scope's parked sessions with every other
// filter of the read, so the Later toggle needs no second facets request.
func sessionCatalogLaterCount(
	ctx context.Context, tx *sql.Tx, query store.SessionCatalogPageQuery, now string,
) (int, error) {
	query.Later = store.SessionLaterOnly
	// The Later count covers the whole scope, pinned sessions included.
	query.Pinned = ""
	// The Later shelf is an explicit view, so it counts what the shelf read returns.
	query.ExcludeFinishedAutomation = false
	query.ExcludeAutomation = false
	where, args, err := sessionCatalogPageFilters(query, now)
	if err != nil {
		return 0, err
	}
	// dynamic-sql: catalog scope and exclusion slices share the owning page filters.
	statement := store.AppendWhere("SELECT COUNT(1) FROM sessions", where)
	var count int
	if err := tx.QueryRowContext(ctx, statement, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count session catalog later: %w", err)
	}
	return count, nil
}

// sessionCatalogNeedsYouBadges lists, as SQL literals, the catalog badges addCatalogBadgeCount
// counts as needs-you.
const sessionCatalogNeedsYouBadges = "'waiting-for-auth', 'waiting-for-input', '" + loopNodeOutputFailed +
	"', 'needs-attention'"

func addCatalogBadgeCount(facets *store.SessionCatalogFacets, badge string, count int) {
	facets.All += count
	switch badge {
	case "waiting-for-auth", "waiting-for-input", loopNodeOutputFailed, "needs-attention":
		facets.NeedsYou += count
	case runtimeStatusRunning:
		facets.Working += count
	case "done":
		facets.Finished += count
	case "idle":
		facets.Idle += count
	}
}

var _ store.SessionCatalogFacetReader = (*SessionRepo)(nil)

func sortedProfileCatalogFacets(profiles map[string]store.SessionCatalogFacets) []store.ProfileSessionCatalogFacets {
	result := make([]store.ProfileSessionCatalogFacets, 0, len(profiles))
	for id, facets := range profiles {
		result = append(result, store.ProfileSessionCatalogFacets{ProfileID: id, Facets: facets})
	}
	slices.SortFunc(
		result,
		func(a, b store.ProfileSessionCatalogFacets) int { return strings.Compare(a.ProfileID, b.ProfileID) },
	)
	return result
}

// folderMembers uses the same member or owner placement as the page, including
// live sessions that will replace their durable badges in the manager.
func (f *labelFilter) folderMembers(
	ctx context.Context,
	tx *sql.Tx,
	q store.SessionCatalogPageQuery,
) (ids []string, err error) {
	raw, err := json.Marshal(f.ranks(q.LabelEligible))
	if err != nil {
		return nil, err
	}
	partition, args := labelFolderPartition(q)
	// dynamic-sql: folder placement is shared with matchingRows.
	rows, err := tx.QueryContext(ctx, `SELECT member FROM (
 SELECT value->>'ID' AS member,value->>'Root' AS owner FROM json_each(?))`+partition, append([]any{string(raw)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { joinCleanupError(&err, rows.Close()) }()
	ids = []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
