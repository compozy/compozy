-- name: GetAgentInstanceSeen :one
SELECT last_seen_at FROM agent_instance_seen
WHERE instance_id = ? AND operator_id = ?;

-- name: MarkAgentInstanceSeen :one
INSERT INTO agent_instance_seen (instance_id, operator_id, last_seen_at)
VALUES (?, ?, ?)
ON CONFLICT(instance_id, operator_id) DO UPDATE SET
last_seen_at = MAX(agent_instance_seen.last_seen_at, excluded.last_seen_at)
RETURNING last_seen_at;

-- name: MarkVisibleProposalsSeen :exec
INSERT OR IGNORE INTO agent_instance_proposal_seen (report_id, proposal_index)
SELECT r.id, proposal.key FROM agent_instance_reports r JOIN json_each(r.payload, '$.proposals') proposal
WHERE r.instance_id = sqlc.arg(instance_id) AND r.created_at <= sqlc.arg(seen_at)
 AND r.kind = 'proposal' AND r.picks_tracked = 1 AND r.source_key NOT LIKE 'skill_review:%'
 AND json_type(r.payload, '$.proposals') = 'array'
   AND NOT EXISTS (
     SELECT 1 FROM agent_proposal_kinds pace
     WHERE pace.instance_id = r.instance_id AND pace.held_until > CAST(sqlc.arg(pace_time) AS INTEGER)
       AND unixepoch(substr(r.created_at, 1, 19)) * 1000000
           + CAST(substr(r.created_at, 21, 6) AS INTEGER) >= pace.updated_at
       AND pace.kind = COALESCE(NULLIF(json_extract(proposal.value, '$.kind'), ''), (
         SELECT 'source/' || substr(k.value, 8, instr(substr(k.value, 8) || ':', ':') - 1)
         FROM json_each(proposal.value, '$.item_keys') k
         WHERE k.value GLOB 'source:[^:]*' LIMIT 1
       ))
       AND NOT EXISTS (SELECT 1 FROM json_each(proposal.value, '$.item_keys') due
                       WHERE due.value GLOB 'source:follow_ups:*' OR due.value GLOB 'source:*:failing:*')
   )
 AND NOT EXISTS (SELECT 1 FROM agent_instance_proposal_picks pick
   WHERE pick.report_id = r.id AND pick.proposal_index = proposal.key)
 AND NOT EXISTS (SELECT 1 FROM agent_instance_proposal_dispositions d
   WHERE d.report_id = r.id AND d.proposal_index = proposal.key AND
    (d.state = 'dismissed' OR (d.state = 'snoozed' AND d.snoozed_until > sqlc.arg(seen_at))));

-- name: ListSeenStoppedInstanceInteractions :many
WITH RECURSIVE instance_sessions(id, profile_id) AS (
 SELECT s.id, s.profile_id FROM sessions s JOIN agent_instances i ON s.instance_id = i.id
 WHERE i.id = sqlc.arg(instance_id) AND s.profile_id = i.profile_id
 UNION
 SELECT s.id, s.profile_id FROM sessions s JOIN instance_sessions parent ON s.parent_session_id = parent.id
 WHERE s.profile_id = parent.profile_id
)
SELECT p.interaction_id FROM session_pending_interactions p
JOIN instance_sessions tree ON tree.id = p.session_id JOIN sessions s ON s.id = tree.id
WHERE s.state = 'stopped' AND p.status IN ('pending', 'orphaned') AND p.created_at <= sqlc.arg(seen_at);
