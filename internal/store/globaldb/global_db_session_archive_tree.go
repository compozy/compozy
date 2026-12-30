package globaldb

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// archiveTreeMembersQuery reads one thread from its root through the parent and replacement
// indexes, so the cost follows the thread and not the workspace. The rules are those of
// ListArchiveStoppedMembers, but the root can have a parent and archived members are listed.
// A path holds the ancestors only: a member that is its own ancestor is not expanded and not
// returned. The query is not in sqlc, because sqlc cannot resolve a recursive CTE in a subquery.
// Its parameters are the root, the profile, and the workspace.
const archiveTreeMembersQuery = `WITH RECURSIVE thread(root_id,id,parent_id,in_side,depth,path) AS (
 SELECT root.id AS root_id,root.id AS id,'' AS parent_id,root.lineage_kind = 'side' AS in_side,
  0 AS depth,json_array() AS path FROM sessions root
 WHERE root.id = ?1 AND root.profile_id = ?2
  AND root.workspace_id = ?3
  AND NOT EXISTS (SELECT 1 FROM session_replacements edge WHERE edge.source_session_id = root.id)
 UNION
 SELECT thread.root_id,
  COALESCE((
   WITH RECURSIVE successors(id) AS (
    SELECT edge.child_session_id AS id FROM session_replacements edge WHERE edge.source_session_id = child.id
    UNION
    SELECT edge.child_session_id AS id
    FROM successors CROSS JOIN session_replacements edge ON edge.source_session_id = successors.id
   )
   SELECT successors.id FROM successors
   WHERE NOT EXISTS (SELECT 1 FROM session_replacements edge WHERE edge.source_session_id = successors.id)
  ),child.id),
  thread.id,thread.in_side OR child.lineage_kind = 'side',thread.depth + 1,json_insert(thread.path,'$[#]',thread.id)
 FROM thread CROSS JOIN sessions parent INDEXED BY sqlite_autoindex_sessions_1
 CROSS JOIN sessions child INDEXED BY idx_sessions_parent
  ON child.parent_session_id = parent.id AND child.workspace_id = parent.workspace_id
   AND child.profile_id = parent.profile_id
 WHERE parent.id IN (
   WITH RECURSIVE predecessors(id) AS (
    SELECT thread.id AS id
    UNION
    SELECT edge.source_session_id AS id
    FROM predecessors CROSS JOIN session_replacements edge ON edge.child_session_id = predecessors.id
    WHERE NOT EXISTS (SELECT 1 FROM session_replacements next WHERE next.source_session_id = thread.id)
   )
   SELECT predecessors.id FROM predecessors
  )
  AND child.profile_id = ?2
  AND (?3 = '' OR child.workspace_id = ?3)
  AND child.lineage_kind NOT IN ('continue','fork')
  AND (thread.in_side OR LOWER(TRIM(COALESCE(child.spawn_role,'')))
   NOT IN ('auto-title', 'action-review', 'background'))
  AND NOT EXISTS (SELECT 1 FROM json_each(thread.path) AS visited WHERE visited.value = thread.id)
)
SELECT CAST(thread.root_id AS TEXT) AS root_id,member.id,member.workspace_id,
 CAST(thread.parent_id AS TEXT) AS tree_parent_id,
 CAST(COALESCE(member.name,'') AS TEXT) AS name,member.state,
 CAST(EXISTS(
  SELECT 1 FROM agent_instances a
  WHERE a.main_session_id = member.id AND a.archived_at IS NULL) AS BOOLEAN) AS instance_main,
 CAST(member.pending_credential_count > 0 OR member.pending_permission_count > 0 OR
  member.pending_clarify_count > 0 OR EXISTS(
  SELECT 1 FROM session_pending_interactions i
  WHERE i.session_id = member.id AND i.status IN ('pending','orphaned')) AS BOOLEAN) AS waiting_on_you,
 CAST(EXISTS(
  SELECT 1 FROM session_input_queue q
  WHERE q.session_id = member.id AND q.status IN ('queued','dispatching')) AS BOOLEAN) AS queued_input,
 CAST(member.pinned_at IS NOT NULL AS BOOLEAN) AS pinned,
 CAST(member.parked_at IS NOT NULL AS BOOLEAN) AS later,
 CAST(member.archived_at IS NOT NULL AS BOOLEAN) AS archived,
 CAST(COALESCE(member.spawn_role,'') = 'subagent' AS BOOLEAN) AS subagent
FROM thread CROSS JOIN sessions member INDEXED BY sqlite_autoindex_sessions_1 ON member.id = thread.id
WHERE NOT EXISTS (SELECT 1 FROM json_each(thread.path) AS visited WHERE visited.value = thread.id)
ORDER BY thread.root_id,thread.depth,member.id`

// archiveTreeMember is one member of a projected thread with its place and its archive facts.
type archiveTreeMember struct {
	store.ArchiveStoppedMember
	TreeParentID string
	Archived     bool
}

// archiveTreeMembers reads the projected thread of one root, root first.
func archiveTreeMembers(
	ctx context.Context,
	exec globalSQLExecutor,
	root *store.SessionInfo,
) (members []archiveTreeMember, err error) {
	rows, err := exec.QueryContext(ctx, archiveTreeMembersQuery, root.ID, root.ProfileID, root.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("store: list archive tree members: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close archive tree member rows: %w", closeErr))
		}
	}()
	for rows.Next() {
		var row archiveTreeMember
		if err := rows.Scan(
			&row.RootID, &row.SessionID, &row.WorkspaceID, &row.TreeParentID, &row.Name, &row.State,
			&row.InstanceMain, &row.WaitingOnYou, &row.QueuedInput, &row.Pinned, &row.Later,
			&row.Archived, &row.Subagent,
		); err != nil {
			return nil, fmt.Errorf("store: scan archive tree member: %w", err)
		}
		members = append(members, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate archive tree members: %w", err)
	}
	return members, nil
}

// archiveTreeDescendants reads the sessions of the members below the root.
func archiveTreeDescendants(
	ctx context.Context,
	exec globalSQLExecutor,
	root *store.SessionInfo,
	members []archiveTreeMember,
) ([]store.SessionInfo, error) {
	descendants := make([]store.SessionInfo, 0, len(members))
	for i := range members {
		if members[i].SessionID == root.ID {
			continue
		}
		member, err := sessionInWorkspace(ctx, exec, root.WorkspaceID, members[i].SessionID)
		if err != nil {
			return nil, err
		}
		member.TreeParentID = members[i].TreeParentID
		descendants = append(descendants, member)
	}
	return descendants, nil
}
