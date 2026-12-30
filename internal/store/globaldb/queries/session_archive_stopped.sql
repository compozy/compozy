-- name: ListArchiveStoppedMembers :many
-- Read every candidate thread, with visible replacement successors at their predecessors' positions.
-- LIMIT -1 keeps the edges as one materialized list, because sqlc cannot parse AS MATERIALIZED. With the
-- fixed join order, statistics from a small table cannot make each session scan all sessions again.
WITH RECURSIVE replacement_chain(source_id, successor_id) AS (
 SELECT edge.source_session_id AS source_id, edge.child_session_id AS successor_id
 FROM session_replacements edge JOIN sessions source ON source.id = edge.source_session_id
 WHERE source.profile_id = sqlc.arg(profile_id)
  AND (sqlc.arg(workspace_id) = '' OR source.workspace_id = sqlc.arg(workspace_id))
 UNION
 SELECT chain.source_id AS source_id, edge.child_session_id AS successor_id
 FROM replacement_chain chain JOIN session_replacements edge ON edge.source_session_id = chain.successor_id
), current_successors(source_id, successor_id) AS (
 SELECT chain.source_id AS source_id, chain.successor_id AS successor_id FROM replacement_chain chain
 WHERE NOT EXISTS (SELECT 1 FROM session_replacements edge WHERE edge.source_session_id = chain.successor_id)
), archive_edges(parent_id, child_id, child_is_side, child_is_auto_title) AS (
 SELECT COALESCE(move_parent.successor_id, parent.id) AS parent_id,
  COALESCE(move_child.successor_id, child.id) AS child_id,
  child.lineage_kind = 'side' AS child_is_side,
  LOWER(TRIM(COALESCE(child.spawn_role,''))) IN ('auto-title', 'action-review', 'background') AS child_is_auto_title
 FROM sessions child CROSS JOIN sessions parent ON parent.id = child.parent_session_id
 LEFT JOIN current_successors move_parent ON move_parent.source_id = parent.id
 LEFT JOIN current_successors move_child ON move_child.source_id = child.id
 WHERE child.workspace_id = parent.workspace_id AND child.profile_id = parent.profile_id
  AND child.profile_id = sqlc.arg(profile_id)
  AND (sqlc.arg(workspace_id) = '' OR child.workspace_id = sqlc.arg(workspace_id))
  AND child.lineage_kind NOT IN ('continue','fork')
 LIMIT -1
), thread(root_id,id,parent_id,in_side,depth,path) AS (
 SELECT root.id AS root_id,root.id AS id,'' AS parent_id,root.lineage_kind = 'side' AS in_side,
  0 AS depth,json_array(root.id) AS path FROM sessions root
 WHERE root.profile_id = sqlc.arg(profile_id)
  AND NOT EXISTS (SELECT 1 FROM session_replacements edge WHERE edge.source_session_id = root.id)
  AND root.archived_at IS NULL
  AND ((sqlc.arg(workspace_id) <> '' AND root.workspace_id = sqlc.arg(workspace_id))
   OR (sqlc.arg(workspace_id) = '' AND root.workspace_id IN (SELECT w.id FROM workspaces w WHERE w.archived_at IS NULL)))
  AND LOWER(TRIM(COALESCE(root.spawn_role,''))) NOT IN ('auto-title', 'action-review', 'background')
  AND NOT EXISTS (SELECT 1 FROM archive_edges edge WHERE edge.child_id = root.id)
 UNION
 SELECT thread.root_id,edge.child_id,edge.parent_id,thread.in_side OR edge.child_is_side,
  thread.depth + 1,json_insert(thread.path,'$[#]',edge.child_id)
 FROM archive_edges edge JOIN thread ON edge.parent_id = thread.id
 WHERE (thread.in_side OR NOT edge.child_is_auto_title)
  AND NOT EXISTS (SELECT 1 FROM json_each(thread.path) AS visited WHERE visited.value = edge.child_id)
)
SELECT CAST(thread.root_id AS TEXT) AS root_id,member.id,member.workspace_id,
 CAST(COALESCE(member.name,'') AS TEXT) AS name,member.state,
 CAST(EXISTS(SELECT 1 FROM agent_instances a WHERE a.main_session_id = member.id AND a.archived_at IS NULL) AS BOOLEAN) AS instance_main,
 CAST(member.pending_credential_count > 0 OR member.pending_permission_count > 0 OR
  member.pending_clarify_count > 0 OR EXISTS(
  SELECT 1 FROM session_pending_interactions i WHERE i.session_id = member.id AND i.status IN ('pending','orphaned')) AS BOOLEAN) AS waiting_on_you,
 CAST(EXISTS(SELECT 1 FROM session_input_queue q WHERE q.session_id = member.id AND q.status IN ('queued','dispatching')) AS BOOLEAN) AS queued_input,
 CAST(member.pinned_at IS NOT NULL AS BOOLEAN) AS pinned,
 CAST(member.parked_at IS NOT NULL AS BOOLEAN) AS later,
 CAST(COALESCE(member.spawn_role,'') = 'subagent' AS BOOLEAN) AS subagent
FROM thread CROSS JOIN sessions member INDEXED BY sqlite_autoindex_sessions_1 ON member.id = thread.id
WHERE member.archived_at IS NULL
ORDER BY thread.root_id,thread.depth,member.id;

-- name: IsArchiveStoppedCandidate :one
-- Apply the root rules of ListArchiveStoppedMembers to one session through its replacement chain.
WITH RECURSIVE predecessors(id) AS (
 SELECT CAST(sqlc.arg(root_id) AS TEXT) AS id
 UNION
 SELECT edge.source_session_id AS id
 FROM predecessors CROSS JOIN session_replacements edge ON edge.child_session_id = predecessors.id
)
SELECT CAST(EXISTS (
 SELECT 1 FROM sessions root
 WHERE root.id = sqlc.arg(root_id) AND root.profile_id = sqlc.arg(profile_id) AND root.archived_at IS NULL
  AND ((sqlc.arg(workspace_id) <> '' AND root.workspace_id = sqlc.arg(workspace_id))
   OR (sqlc.arg(workspace_id) = '' AND root.workspace_id IN (SELECT w.id FROM workspaces w WHERE w.archived_at IS NULL)))
  AND LOWER(TRIM(COALESCE(root.spawn_role,''))) NOT IN ('auto-title', 'action-review', 'background')
  AND NOT EXISTS (SELECT 1 FROM session_replacements edge WHERE edge.source_session_id = root.id)
) AND NOT EXISTS (
 SELECT 1 FROM predecessors
 CROSS JOIN sessions child INDEXED BY sqlite_autoindex_sessions_1 ON child.id = predecessors.id
 CROSS JOIN sessions parent INDEXED BY sqlite_autoindex_sessions_1 ON parent.id = child.parent_session_id
 WHERE child.workspace_id = parent.workspace_id AND child.profile_id = parent.profile_id
  AND child.profile_id = sqlc.arg(profile_id)
  AND (sqlc.arg(workspace_id) = '' OR child.workspace_id = sqlc.arg(workspace_id))
  AND child.lineage_kind NOT IN ('continue','fork')
) AS BOOLEAN) AS candidate;
