package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// sessionInstanceThreadWalk walks the tree the catalog renders, seeded with
// always-on main ids. A hierarchy child of a member joins the thread. A
// continuation joins when its source is a member other than a main: its tree
// parent is then that source's tree parent, already in the thread. A fork, and a
// continuation of a main, are new top-level sessions and stay outside. Every step
// stays in the main's workspace and profile: a child a member started in another
// project is an ordinary row of that project, which its drawer could never seed.
// A deleted continuation of a member joins through its retained derivation
// receipt in the member's workspace and profile, so its own continuations in that
// scope keep their place, as the renderer's receipt traversal places them.
// kind is 1 for a seed, 0 for a saved member and 2 for a deleted continuation;
// seed carries the main a member was reached from. seeds is the SQL expression
// for the JSON array of main ids. A walk stops at another seed, so a main nested
// under another main owns its own subtree, as the client's parent walk stops at
// the nearest main. UNION visits each member once per main, so a malformed cycle
// terminates.
func sessionInstanceThreadWalk(seeds string) string {
	return fmt.Sprintf(`WITH RECURSIVE thread_seeds(id) AS (
 SELECT CAST(value AS TEXT) FROM json_each(%[3]s)
), instance_thread(id, seed, kind, ws, profile) AS (
 SELECT thread_seeds.id, thread_seeds.id, 1, main.workspace_id, main.profile_id
 FROM thread_seeds LEFT JOIN sessions AS main ON main.id = thread_seeds.id
 UNION
 SELECT child.id, instance_thread.seed, 0, child.workspace_id, child.profile_id FROM instance_thread
 JOIN sessions AS child ON child.parent_session_id = instance_thread.id
 WHERE child.id NOT IN (SELECT id FROM thread_seeds)
  AND child.workspace_id = instance_thread.ws AND child.profile_id = instance_thread.profile
  AND ((instance_thread.kind <> 2 AND (child.lineage_kind NOT IN ('%[1]s', '%[2]s')
   OR (child.lineage_kind = '%[1]s' AND instance_thread.kind = 0)))
  OR (instance_thread.kind = 2 AND child.lineage_kind = '%[1]s'))
 UNION
 SELECT receipt.child_session_id, instance_thread.seed, 2, receipt.workspace_id, receipt.profile_id
 FROM instance_thread
 JOIN session_derivations AS receipt ON receipt.source_session_id = instance_thread.id
  AND receipt.kind = '%[1]s' AND receipt.child_deleted_at IS NOT NULL
  AND receipt.workspace_id = instance_thread.ws AND receipt.profile_id = instance_thread.profile
 WHERE instance_thread.kind <> 1
  AND NOT EXISTS (SELECT 1 FROM sessions AS live WHERE live.id = receipt.child_session_id)
)`,
		store.LineageKindContinue,
		store.LineageKindFork,
		seeds,
	)
}

// sessionInstanceThreadMembers lists every member of the threads seeded by the bound JSON array.
var sessionInstanceThreadMembers = sessionInstanceThreadWalk("?") + " SELECT id FROM instance_thread"

// sessionInstanceThreadMainQuery seeds the walk with the live always-on mains in the
// session's own workspace and profile and names the main whose thread holds it.
var sessionInstanceThreadMainQuery = sessionInstanceThreadWalk(`(SELECT json_group_array(owner.main_session_id)
 FROM agent_instances AS owner JOIN sessions AS target ON target.id = ?
 WHERE owner.workspace_id = target.workspace_id AND owner.profile_id = target.profile_id
  AND owner.archived_at IS NULL AND COALESCE(owner.main_session_id, '') <> '')`) +
	" SELECT seed FROM instance_thread WHERE id = ? ORDER BY seed LIMIT 1"

// sessionInstanceThreadCandidatesQuery keeps the candidate ids that are thread members, with
// the workspace and profile their thread keeps; a seed whose main session is gone keeps an empty
// scope, which no live row shares. It binds the mains, then the candidates.
// #nosec G202 -- the thread walk is a constant SQL template; candidate and main ids are bound parameters.
var sessionInstanceThreadCandidatesQuery = sessionInstanceThreadWalk("?") + `
 SELECT id, COALESCE(MIN(ws), ''), COALESCE(MIN(profile), '') FROM instance_thread
 WHERE id IN (SELECT CAST(value AS TEXT) FROM json_each(?)) GROUP BY id`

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

// InstanceThreadMembers returns the candidates that belong to a thread seeded by mainIDs.
func (g *SessionRepo) InstanceThreadMembers(
	ctx context.Context, mainIDs []string, candidateIDs []string,
) (members []store.SessionInstanceThreadMember, err error) {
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
		string(encodedMains), string(encodedCandidates))
	if err != nil {
		return nil, fmt.Errorf("store: query instance thread sessions: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinCleanupError(&err, fmt.Errorf("store: close instance thread sessions: %w", closeErr))
		}
	}()
	for rows.Next() {
		var member store.SessionInstanceThreadMember
		if err := rows.Scan(&member.ID, &member.WorkspaceID, &member.ProfileID); err != nil {
			return nil, fmt.Errorf("store: scan instance thread session: %w", err)
		}
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate instance thread sessions: %w", err)
	}
	return members, nil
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

// InstanceThreadMainSessionID names the main session of the always-on thread that
// holds sessionID, walked as the catalog's instance_threads filter walks it and
// seeded with the live instances in the session's workspace and profile. A main
// names itself; a session outside every thread, or unknown, returns "".
func (r *InstanceRepo) InstanceThreadMainSessionID(ctx context.Context, sessionID string) (string, error) {
	if err := r.checkReady(ctx, "instance thread main"); err != nil {
		return "", err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", nil
	}
	var mainID string
	// dynamic-sql: the thread walk is shared with the catalog page filters.
	err := r.readDB.QueryRowContext(ctx, sessionInstanceThreadMainQuery, sessionID, sessionID).Scan(&mainID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: query instance thread main: %w", err)
	}
	return mainID, nil
}

var _ store.SessionInstanceThreadReader = (*SessionRepo)(nil)
