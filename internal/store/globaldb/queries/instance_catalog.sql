-- name: ReadInstanceCatalog :many
-- A page needs exact counts. Before the page cut, one match per signal suffices.
WITH RECURSIVE authorized AS (
 SELECT i.* FROM agent_instances i
 WHERE i.id IN (SELECT value FROM json_each(sqlc.arg(instance_ids)))
), lineage(instance_id, session_id, profile_id) AS (
 SELECT a.id, s.id, a.profile_id FROM authorized a
 JOIN sessions s ON s.instance_id = a.id AND s.profile_id = a.profile_id
 UNION
 SELECT parent.instance_id, s.id, parent.profile_id FROM lineage parent
 JOIN sessions s ON s.parent_session_id = parent.session_id AND s.profile_id = parent.profile_id
)
SELECT i.id, i.profile_id, i.workspace_id, i.agent_name, i.moved_to_computer_id, i.moved_to_computer_name,
 CAST(CASE WHEN i.archived_at IS NOT NULL THEN 'archived' ELSE i.state END AS TEXT) AS state, i.pause_reason, i.checks_enabled,
 CAST(COALESCE(i.main_session_id, '') AS TEXT) AS main_id,
 CAST(COALESCE(w.occurrence_id, '') <> '' AS INTEGER) AS checking,
 CAST(COALESCE((
  SELECT p.kind FROM lineage l JOIN session_pending_interactions p ON p.session_id = l.session_id
  JOIN sessions owner ON owner.id = l.session_id AND owner.blocker_ack_revision < owner.blocker_revision
  WHERE l.instance_id = i.id AND p.created_at > COALESCE(main_seen.last_seen_at, '') AND p.status IN ('pending','orphaned')
  ORDER BY p.kind DESC LIMIT 1
 ), CASE WHEN EXISTS (
  SELECT 1 FROM lineage l JOIN sessions s ON s.id = l.session_id
  WHERE l.instance_id = i.id AND s.pending_credential_count > 0 AND s.blocker_ack_revision < s.blocker_revision
  AND (main_seen.last_seen_at IS NULL OR EXISTS (
   SELECT 1 FROM credential_requests r WHERE r.session_id = s.id AND r.status = 'pending'
    AND r.created_at >= unixepoch(main_seen.last_seen_at)))
 ) THEN 'credential' ELSE '' END) AS TEXT) AS interaction_kind,
 CAST(main_seen.last_seen_at IS NULL OR
 EXISTS (
  SELECT 1 FROM agent_instance_reports r JOIN json_each(r.payload, '$.proposals') proposal
  WHERE NOT EXISTS (SELECT 1 FROM agent_instance_proposal_seen receipt
    WHERE receipt.report_id = r.id AND receipt.proposal_index = proposal.key)
   AND r.instance_id = i.id AND r.kind = 'proposal' AND r.picks_tracked = 1
   AND r.source_key NOT LIKE 'skill_review:%' AND json_type(r.payload, '$.proposals') = 'array'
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
     (d.state = 'dismissed' OR (d.state = 'snoozed' AND d.snoozed_until > sqlc.arg(now))))
  LIMIT 1
 ) OR
 EXISTS (
  SELECT 1 FROM agent_skill_reviews v
  WHERE v.created_at > main_seen.last_seen_at AND v.instance_id = i.id AND v.profile_id = i.profile_id AND v.workspace_id = i.workspace_id
   AND v.state = 'pending' LIMIT 1
 )
 AS INTEGER) AS pending_unseen,
 CAST(main_seen.last_seen_at IS NULL OR i.updated_at > main_seen.last_seen_at AS INTEGER) AS pause_unseen,
 CAST((SELECT count(*) FROM (
  SELECT 1 FROM agent_instance_reports r JOIN json_each(r.payload, '$.proposals') proposal
  WHERE r.instance_id = i.id AND r.kind = 'proposal' AND r.picks_tracked = 1
   AND r.source_key NOT LIKE 'skill_review:%' AND json_type(r.payload, '$.proposals') = 'array'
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
     (d.state = 'dismissed' OR (d.state = 'snoozed' AND d.snoozed_until > sqlc.arg(now))))
  LIMIT sqlc.arg(signal_limit)
 )) AS INTEGER) AS proposals,
 CAST((SELECT count(*) FROM (
  SELECT 1 FROM agent_skill_reviews v
  WHERE v.instance_id = i.id AND v.profile_id = i.profile_id AND v.workspace_id = i.workspace_id
   AND v.state = 'pending' LIMIT sqlc.arg(signal_limit)
 )) AS INTEGER) AS reviews,
 CAST((SELECT count(*) FROM (
  SELECT 1 FROM agent_instance_reports r
  WHERE r.instance_id = i.id AND r.kind IN ('failure','rotation_failed','approval_expired')
   AND r.created_at > COALESCE(seen.last_seen_at, '') LIMIT sqlc.arg(signal_limit)
 )) AS INTEGER) AS failures,
 CAST((SELECT count(*) FROM (
  SELECT 1 FROM automation_jobs j LEFT JOIN automation_job_overlays o ON o.job_id = j.id
  WHERE j.target_kind = 'agent_instance' AND j.agent_name = i.agent_name AND j.profile_id = i.profile_id
   AND COALESCE(j.workspace_id, '') = i.workspace_id AND j.schedule IS NOT NULL
   AND COALESCE(o.enabled_override, j.enabled) = 1 AND (j.expires_at IS NULL OR j.expires_at > sqlc.arg(now))
  LIMIT sqlc.arg(signal_limit)
 )) AS INTEGER) AS schedules,
 CAST(COALESCE((SELECT max(r.created_at) FROM agent_instance_reports r
  WHERE r.instance_id = i.id AND r.kind IN ('proposal','activity','failure','rotation_failed','approval_expired')), '') AS TEXT) AS report_at,
 CAST(COALESCE(w.next_wake_at, '') AS TEXT) AS next_wake,
 CAST(CASE WHEN w.occurrence_id <> '' THEN 'running'
  WHEN e.read_status = 'incomplete_read' THEN e.read_status ELSE COALESCE(e.result, '') END AS TEXT) AS last_status,
 CAST(COALESCE(NULLIF(w.occurrence_started_at,''), e.created_at, NULLIF(w.last_wake_at,''), '') AS TEXT) AS last_check
FROM authorized i
LEFT JOIN agent_instance_wake_state w ON w.instance_id = i.id
LEFT JOIN agent_instance_seen main_seen ON main_seen.instance_id = i.id AND main_seen.operator_id = 'local-operator:main'
LEFT JOIN agent_instance_seen seen ON seen.instance_id = i.id AND seen.operator_id = 'local-operator'
LEFT JOIN agent_heartbeat_wake_events e ON e.id = CASE WHEN sqlc.arg(signal_limit) < 0 THEN (
 SELECT event.id FROM agent_heartbeat_wake_events event WHERE event.instance_id = i.id
 ORDER BY event.created_at DESC, event.id DESC LIMIT 1
) END;
