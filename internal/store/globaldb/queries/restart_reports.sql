-- name: RestartHistoryRows :many
-- Keep the first boot for heartbeats. An upgrade can recover work without a previous boot record.
SELECT r.* FROM daemon_restarts r
WHERE r.kind <> 'system' OR r.cause <> ''
    OR EXISTS (SELECT 1 FROM daemon_restart_items i WHERE i.restart_id = r.id)
ORDER BY r.rowid DESC LIMIT 50;

-- name: RestartHistoryGroups :many
SELECT i.restart_id, i.profile_id, i.workspace_id, i.session_id, i.kind,
    CAST(CASE WHEN x.state='claimed' THEN 'pending' ELSE i.outcome END AS TEXT) AS outcome, COUNT(*) AS total
FROM daemon_restart_items i
LEFT JOIN session_interruptions x ON i.kind IN ('turn','question') AND x.session_id=i.session_id
    AND x.turn_id=i.item_id AND x.restart_id=i.restart_id AND x.workspace_id=i.workspace_id AND x.profile_id=i.profile_id
GROUP BY i.restart_id, i.profile_id, i.workspace_id, i.session_id, i.kind, i.outcome, x.state;

-- name: RestartReportItems :many
SELECT i.restart_id, i.kind, i.item_id, i.profile_id, i.workspace_id, i.session_id, i.outcome, i.reason,
    COALESCE(x.id, '') AS interruption_id, COALESCE(x.interrupted_at, '') AS interrupted_at,
    COALESCE(x.state, '') AS interruption_state, COALESCE(x.question_id,'') AS question_id
FROM daemon_restart_items i
LEFT JOIN sessions s ON s.id = i.session_id AND s.profile_id = i.profile_id AND s.workspace_id = i.workspace_id
LEFT JOIN session_interruptions x ON i.kind IN ('turn','question') AND x.session_id = s.id AND x.turn_id = i.item_id
    AND x.restart_id = i.restart_id AND x.workspace_id = i.workspace_id AND x.profile_id = i.profile_id
WHERE i.restart_id = sqlc.arg(restart_id);

-- name: EarlierRestartInterruptions :many
-- Open turns can outlive the 50 retained reports.
SELECT x.*
FROM session_interruptions x JOIN sessions s ON s.id = x.session_id
    AND s.workspace_id = x.workspace_id AND s.profile_id = x.profile_id
WHERE x.state IN ('needs_you','asking') AND x.restart_id <> '' AND x.restart_id <> sqlc.arg(restart_id)
ORDER BY x.interrupted_at DESC, x.id;

-- name: CaptureRestartTerminals :exec
INSERT INTO daemon_restart_items (restart_id,kind,item_id,session_id,workspace_id,profile_id,outcome,reason,updated_at)
SELECT sqlc.arg(restart_id),'terminal',t.terminal_id,t.session_id,t.workspace_id,t.profile_id,
    CASE WHEN t.restartable THEN 'pending' ELSE 'ended' END, '',sqlc.arg(stamp)
FROM terminal_records t
WHERE t.state IN ('launching','live')
    OR (t.state = 'ended' AND t.relaunch = 'pending')
    -- Crash recovery can stamp a run after this boot starts. The live branch already captured it.
    OR (t.state = 'ended' AND t.end_reason IN ('daemon_restarted','system_stopped')
        AND t.ended_at >= sqlc.arg(previous_start))
ON CONFLICT DO NOTHING;

-- name: CaptureRestartMonitors :exec
INSERT INTO daemon_restart_items (restart_id,kind,item_id,session_id,workspace_id,profile_id,outcome,reason,updated_at)
SELECT sqlc.arg(restart_id),'monitor',m.id,m.session_id,m.workspace_id,m.profile_id,
    CASE WHEN CAST(sqlc.arg(paused) AS BOOLEAN) THEN 'needs_you' WHEN m.kind='terminal' AND m.computer_id='' THEN 'ended' ELSE 'reopened' END,
    CASE WHEN CAST(sqlc.arg(paused) AS BOOLEAN) THEN 'crash_loop' ELSE '' END,sqlc.arg(stamp)
FROM session_monitors m JOIN sessions s ON s.id=m.session_id AND m.profile_id=s.profile_id AND m.workspace_id=s.workspace_id
WHERE m.status IN ('active','delivering')
ON CONFLICT DO NOTHING;

-- name: CaptureRestartProcess :exec
INSERT INTO daemon_restart_items (restart_id,kind,item_id,session_id,workspace_id,profile_id,outcome,reason,updated_at)
SELECT sqlc.arg(restart_id),'process',sqlc.arg(pid),s.id,s.workspace_id,s.profile_id,'continued','survived',sqlc.arg(stamp)
FROM sessions s WHERE s.id = sqlc.arg(session_id)
ON CONFLICT DO NOTHING;

-- name: RecordTerminalCount :exec
UPDATE daemon_restarts SET live_terminals = (
    SELECT COUNT(*) FROM daemon_restart_items i WHERE i.restart_id = sqlc.arg(restart_id) AND i.kind='terminal'
) WHERE daemon_restarts.id = sqlc.arg(restart_id);

-- name: RestartDecisionProfiles :many
SELECT p.id FROM profiles p
WHERE NOT EXISTS (SELECT 1 FROM daemon_restart_notices n
    WHERE n.profile_id=p.id AND n.restart_id=sqlc.arg(restart_id));

-- name: LastRestartNotice :one
SELECT o.id FROM operator_notice_outbox o
WHERE o.profile_id = sqlc.arg(profile_id) AND o.action IN ('restart_report','restart_paused')
    AND o.created_at > sqlc.arg(cutoff) AND o.id = (
        SELECT n.id FROM operator_notice_outbox n WHERE n.profile_id=sqlc.arg(profile_id)
            AND n.action IN ('restart_report','restart_paused') ORDER BY n.created_at DESC, n.id DESC LIMIT 1
    )
    AND NOT EXISTS (SELECT 1 FROM attention_acknowledgements a
        WHERE a.profile_id=o.profile_id AND a.occurrence_id=o.id);

-- name: UpdateRestartNotice :exec
UPDATE operator_notice_outbox SET resource=?, title=?, body=?, action=?, created_at=?
WHERE id=? AND profile_id=?;

-- name: RecordRestartDecision :exec
INSERT INTO daemon_restart_notices(profile_id,restart_id,notice_id) VALUES (?,?,?);

-- name: LatestRestartDecision :one
SELECT r.id, r.kind, r.cause, r.ready_at, r.settled_at, r.live_terminals,
    CAST(EXISTS (SELECT 1 FROM daemon_restart_notices n WHERE n.restart_id = r.id) AS INTEGER) AS decided
FROM daemon_restarts r ORDER BY r.rowid DESC LIMIT 1;

-- name: RestartPageDetails :many
-- Read labels and launch state only for the selected page, including earlier open interruptions.
SELECT COALESCE(s.name,'') AS session_name, COALESCE(w.name,'') AS workspace_name,
    COALESCE(t.run,0) AS terminal_run, COALESCE(t.seq_limit,0) AS seq_limit,
    CAST(CASE WHEN t.not_runnable_reason <> '' OR NOT json_valid(t.launch_json) THEN COALESCE(t.not_runnable_reason,'')
        WHEN json_array_length(t.launch_json, '$.credentials') > 0 AND (
            s.id IS NULL OR s.archived_at IS NOT NULL OR
            (s.state = 'stopped' AND COALESCE(s.stop_reason,'') NOT IN ('shutdown','agent_crashed')
                AND NOT COALESCE(s.stop_reason = 'user_canceled' AND trim(s.stop_actor) = 'daemon'
                    AND trim(s.stop_detail) = 'daemon stopped by user', 0)) OR
            EXISTS (SELECT 1 FROM session_replacements WHERE source_session_id = s.id)
        ) THEN 'credential_owner_unavailable' ELSE '' END AS TEXT) AS not_runnable_reason,
    COALESCE(t.state,'') AS terminal_state,
    COALESCE(t.relaunch,'') AS relaunch,
    CAST(COALESCE(CASE json_extract(k.value,'$.kind')
        WHEN 'terminal' THEN COALESCE(NULLIF(t.command,''),t.title)
        WHEN 'monitor' THEN m.description WHEN 'process' THEN '' ELSE s.name END,'') AS TEXT) AS label
FROM json_each(sqlc.arg(keys)) k
LEFT JOIN workspaces w ON w.id=json_extract(k.value,'$.workspace')
LEFT JOIN sessions s ON s.id=json_extract(k.value,'$.session')
    AND s.profile_id=json_extract(k.value,'$.profile') AND s.workspace_id=json_extract(k.value,'$.workspace')
LEFT JOIN terminal_records t ON json_extract(k.value,'$.kind')='terminal' AND t.terminal_id=json_extract(k.value,'$.id')
    AND t.profile_id=json_extract(k.value,'$.profile') AND t.workspace_id=json_extract(k.value,'$.workspace')
    AND t.session_id=json_extract(k.value,'$.session')
LEFT JOIN session_monitors m ON json_extract(k.value,'$.kind')='monitor' AND m.id=json_extract(k.value,'$.id')
    AND m.session_id=s.id AND m.profile_id=s.profile_id AND m.workspace_id=s.workspace_id
ORDER BY k.key;
