package globaldb

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// sessionInstanceThreadMembers walks the tree the catalog renders, seeded with
// always-on main ids. A hierarchy child of a member joins the thread. A
// continuation joins when its source is a member other than a main: its tree
// parent is then that source's tree parent, already in the thread. A fork, and a
// continuation of a main, are new top-level sessions and stay outside. UNION
// visits each member once, so a malformed cycle terminates.
// ponytail: a continuation whose source row was deleted is not followed through
// session_derivations receipts; it stays outside the thread.
var sessionInstanceThreadMembers = fmt.Sprintf(`WITH RECURSIVE instance_thread(id, seed) AS (
 SELECT CAST(value AS TEXT), 1 FROM json_each(?)
 UNION
 SELECT child.id, 0 FROM instance_thread
 JOIN sessions AS child ON child.parent_session_id = instance_thread.id
 WHERE child.lineage_kind NOT IN ('%[1]s', '%[2]s')
  OR (child.lineage_kind = '%[1]s' AND instance_thread.seed = 0)
) SELECT id FROM instance_thread`,
	store.LineageKindContinue,
	store.LineageKindFork,
)

// sessionInstanceThreadCandidatesQuery keeps the candidate ids that are thread members.
var sessionInstanceThreadCandidatesQuery = fmt.Sprintf(
	"SELECT CAST(value AS TEXT) FROM json_each(?) WHERE CAST(value AS TEXT) IN (%s)",
	sessionInstanceThreadMembers,
)

// appendSessionInstanceThreadFilter applies the catalog's instance_threads mode.
func appendSessionInstanceThreadFilter(
	where []string, args []any, query store.SessionCatalogPageQuery,
) ([]string, []any, error) {
	if query.Facets == nil || query.Facets.InstanceThreads == store.SessionInstanceThreadsInclude {
		return where, args, nil
	}
	mode := query.Facets.InstanceThreads
	mainIDs := nonEmptyIDs(query.Facets.InstanceThreadMainIDs)
	if len(mainIDs) == 0 {
		if mode == store.SessionInstanceThreadsOnly {
			return append(where, "0"), args, nil
		}
		return where, args, nil
	}
	encoded, err := json.Marshal(mainIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("store: encode instance thread mains: %w", err)
	}
	operator := "IN"
	if mode == store.SessionInstanceThreadsExclude {
		operator = "NOT IN"
	}
	where = append(where, "id "+operator+" ("+sessionInstanceThreadMembers+")")
	return where, append(args, string(encoded)), nil
}

// InstanceThreadSessionIDs returns the candidates that belong to a thread seeded by mainIDs.
func (g *SessionRepo) InstanceThreadSessionIDs(
	ctx context.Context, mainIDs []string, candidateIDs []string,
) (ids []string, err error) {
	if err := g.checkReady(ctx, "instance thread sessions"); err != nil {
		return nil, err
	}
	mains, candidates := nonEmptyIDs(mainIDs), nonEmptyIDs(candidateIDs)
	if len(mains) == 0 || len(candidates) == 0 {
		return nil, nil
	}
	encodedMains, err := json.Marshal(mains)
	if err != nil {
		return nil, fmt.Errorf("store: encode instance thread mains: %w", err)
	}
	encodedCandidates, err := json.Marshal(candidates)
	if err != nil {
		return nil, fmt.Errorf("store: encode instance thread candidates: %w", err)
	}
	// dynamic-sql: the thread walk is shared with the catalog page filters.
	rows, err := g.readDB.QueryContext(ctx, sessionInstanceThreadCandidatesQuery,
		string(encodedCandidates), string(encodedMains))
	if err != nil {
		return nil, fmt.Errorf("store: query instance thread sessions: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinCleanupError(&err, fmt.Errorf("store: close instance thread sessions: %w", closeErr))
		}
	}()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan instance thread session: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate instance thread sessions: %w", err)
	}
	return ids, nil
}

func nonEmptyIDs(values []string) []string {
	ids := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			ids = append(ids, value)
		}
	}
	return ids
}

var _ store.SessionInstanceThreadReader = (*SessionRepo)(nil)
