-- name: DeliveryPositions :many
SELECT s.id, m.value, CAST(COALESCE(p.value,'0') AS INTEGER) AS seq
FROM sessions s
JOIN app_metadata m ON m.key='agent_output.start'
LEFT JOIN app_metadata p ON p.key='agent_output.cursor.'||s.id
WHERE s.workspace_id<>'' AND s.id>sqlc.arg(after_id)
 AND (sqlc.arg(session_id)='' OR s.id=sqlc.arg(session_id))
 AND (sqlc.arg(session_id)<>'' OR s.updated_at>=COALESCE(p.updated_at,m.value))
ORDER BY s.id LIMIT 100;

-- name: AdvanceDeliveryPosition :exec
INSERT INTO app_metadata(key,value,updated_at)
SELECT 'agent_output.cursor.' || id,sqlc.arg(value),sqlc.arg(updated_at) FROM sessions WHERE id=sqlc.arg(session_id)
ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at
WHERE CAST(app_metadata.value AS INTEGER)<CAST(excluded.value AS INTEGER);

-- name: DeliveryOwner :one
SELECT s.profile_id,s.workspace_id,s.agent_name,CAST(COALESCE(s.name,'') AS TEXT) AS session_title,
 CAST(COALESCE(r.agent_name,s.agent_name) AS TEXT) AS owner_agent
FROM sessions s LEFT JOIN sessions r ON r.id=s.root_session_id AND r.profile_id=s.profile_id
WHERE s.id=sqlc.arg(session_id) AND s.workspace_id<>'';

-- name: SaveAgentDelivery :exec
INSERT INTO agent_deliveries(dedupe_key,kind,title,ref,digest,first_at,last_at)
VALUES (?,?,?,?,?,?,?)
ON CONFLICT(dedupe_key) DO UPDATE SET first_at=min(first_at,excluded.first_at), last_at=max(last_at,excluded.last_at);

-- name: SaveDeliverySource :exec
INSERT INTO agent_delivery_sources(delivery_id,profile_id,workspace_id,agent_name,source_agent,
 session_id,session_title,turn_id,title,proof,repo_key,branch,pr_number,checkout_root,at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(delivery_id,session_id,turn_id,repo_key,branch) DO UPDATE SET
 proof=max(proof,excluded.proof), title=CASE WHEN excluded.proof='proven' THEN excluded.title ELSE title END;

-- name: DeliveryLinks :many
SELECT l.session_id,l.pr_number,l.unlinked,s.updated_at
FROM session_work_links l JOIN sessions s ON s.id=l.session_id
WHERE l.workspace_id=? AND l.repo_key=? AND l.branch=?;

-- name: DeleteObsoleteDeliveryLinks :exec
DELETE FROM agent_delivery_sources
WHERE workspace_id=sqlc.arg(workspace_id) AND repo_key=sqlc.arg(repo_key) AND branch=sqlc.arg(branch)
AND session_id=sqlc.arg(session_id)
AND (pr_number<>sqlc.arg(pr_number) OR delivery_id<>sqlc.arg(delivery_id));

-- name: ConfirmDeliveryLinks :exec
UPDATE agent_delivery_sources SET proof='proven',title=sqlc.arg(title)
WHERE workspace_id=sqlc.arg(workspace_id) AND repo_key=sqlc.arg(repo_key) AND branch=sqlc.arg(branch)
AND delivery_id=sqlc.arg(delivery_id);
