-- name: CredentialAdmissionState :one
SELECT * FROM credential_admission WHERE id = 1;

-- name: OpenCredentialAdmission :exec
INSERT INTO credential_admission(id, authority_id, state) VALUES (1, ?, 'open') ON CONFLICT(id) DO NOTHING;

-- name: CloseCredentialAdmission :execrows
UPDATE credential_admission SET state='done' WHERE id=1 AND state='open' AND generation=?;

-- name: ResetCredentialAdmission :exec
UPDATE credential_admission SET state='open', generation=generation+1 WHERE id=1;

-- name: CredentialSourceByProfile :one
SELECT * FROM credential_sources WHERE profile_id=?;

-- name: CredentialSources :many
SELECT * FROM credential_sources ORDER BY profile_id;

-- name: SaveCredentialSource :exec
INSERT INTO credential_sources(
 profile_id,source_id,kind,token_ref,vaults_json,connected_at,checked_at,last_read_at,last_error_code
) VALUES (?,?,'onepassword',?,?,?,?,?,?)
ON CONFLICT(profile_id) DO UPDATE SET source_id=excluded.source_id,token_ref=excluded.token_ref,
 vaults_json=excluded.vaults_json,connected_at=excluded.connected_at,checked_at=excluded.checked_at,
 last_read_at=excluded.last_read_at,last_error_code=excluded.last_error_code;

-- name: RecordCredentialCheckFailure :exec
UPDATE credential_sources SET checked_at=?,last_error_code=? WHERE profile_id=?;

-- name: RemoveCredentialSource :exec
DELETE FROM credential_sources WHERE profile_id=?;

-- name: CredentialSession :one
SELECT s.id,s.profile_id,s.workspace_id,s.agent_name,s.name,s.state,s.stop_reason,s.stop_actor,s.stop_detail,
 s.archived_at,s.parent_session_id,p.name AS profile_name, CAST(COALESCE((SELECT w.name FROM workspaces w WHERE w.id=s.workspace_id),s.workspace_id) AS TEXT) AS workspace_name,
 s.pending_credential_count FROM sessions s JOIN profiles p ON s.profile_id=p.id WHERE s.id=? AND NOT EXISTS (SELECT 1 FROM session_replacements WHERE source_session_id=s.id);

-- name: CredentialAttention :execrows
UPDATE sessions SET pending_credential_count=pending_credential_count+CAST(sqlc.arg(delta) AS INTEGER),
 attention_revision=attention_revision+1, attention_changed_at=sqlc.arg(changed_at) WHERE id=sqlc.arg(session_id);

-- name: CredentialKey :one
SELECT * FROM credential_approval_keys WHERE key_id=?;

-- name: CredentialKeys :many
SELECT * FROM credential_approval_keys WHERE state='active' OR (state='pending' AND expires_at>sqlc.arg(now))
ORDER BY created_at,key_id;

-- name: AddCredentialKey :exec
INSERT INTO credential_approval_keys(key_id,device_id,generation,device_kind,device_name,proof,key_thumbprint,public_key,
credential_id,rp_id,origin,subject,state,created_at,expires_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,'pending',?,?);

-- name: ActivateCredentialKey :execrows
UPDATE credential_approval_keys SET state='active',confirmed_by=sqlc.arg(confirmed_by),confirm_jti=sqlc.arg(confirm_jti),confirmed_at=sqlc.arg(confirmed_at),expires_at=NULL
 WHERE key_id=sqlc.arg(key_id) AND state='pending' AND expires_at>sqlc.arg(now) AND generation=sqlc.arg(generation);

-- name: RevokeCredentialKey :execrows
UPDATE credential_approval_keys SET state='revoked',revoked_at=? WHERE key_id=? AND state IN ('pending','active');

-- name: ExpireCredentialKeys :exec
UPDATE credential_approval_keys SET state='expired' WHERE state='pending' AND expires_at<=sqlc.arg(now);

-- name: TouchCredentialKey :execrows
UPDATE credential_approval_keys SET last_used_at=? WHERE key_id=? AND state='active';

-- name: AddCredentialRequest :exec
INSERT INTO credential_requests(request_id,profile_id,workspace_id,session_id,status,subject,offered_seconds,subject_digest,
 fields_json,use_digest,input_request_id,created_at,expires_at) VALUES (?,?,?,?,'pending',?,?,?,?,?,?,?,?);

-- name: CredentialRequestByID :one
SELECT * FROM credential_requests WHERE request_id=?;

-- name: CredentialRepeat :one
SELECT * FROM credential_requests WHERE session_id=sqlc.arg(session_id) AND use_digest=sqlc.arg(use_digest)
 AND (status='pending' OR (status='denied' AND decided_at>sqlc.arg(since)))
ORDER BY status DESC, decided_at DESC LIMIT 1;

-- name: SetPendingCredentialWake :exec
-- A pending operator request has no agent to wake until an agent joins it.
UPDATE credential_requests SET wake_state=? WHERE request_id=? AND status='pending';

-- name: SettleCredentialRequest :one
UPDATE credential_requests SET
 status=CASE WHEN sqlc.arg(now)>=expires_at THEN 'expired' ELSE sqlc.arg(wanted) END,
 reason=CASE WHEN sqlc.arg(now)>=expires_at THEN '' ELSE sqlc.arg(reason) END,
 wake_state=CASE WHEN sqlc.arg(reason)='session_ended' THEN 'none'
 WHEN wake_state='dropped' THEN 'none'
 WHEN sqlc.arg(now)>=expires_at OR sqlc.arg(reason)<>'agent' THEN 'due' ELSE 'none' END,
 decided_at=sqlc.arg(now), decided_by=CASE WHEN sqlc.arg(now)>=expires_at THEN 'system' ELSE sqlc.arg(actor) END,
 decision_jti=CASE WHEN sqlc.arg(now)>=expires_at THEN '' ELSE sqlc.arg(jti) END
 WHERE request_id=sqlc.arg(id) AND status='pending' AND (sqlc.arg(wanted)<>'expired' OR sqlc.arg(now)>=expires_at)
RETURNING *;

-- name: NextCredentialExpiry :one
SELECT expires_at FROM credential_requests WHERE status='pending' ORDER BY expires_at LIMIT 1;

-- name: OpenCredentialRequests :many
SELECT * FROM credential_requests WHERE status='pending'
AND (sqlc.arg(profile)='' OR profile_id=sqlc.arg(profile))
AND (sqlc.arg(session)='' OR session_id=sqlc.arg(session))
AND (sqlc.arg(input)='' OR input_request_id=sqlc.arg(input))
AND (sqlc.arg(due)=0 OR expires_at<=sqlc.arg(due));

-- name: CredentialMoveBusy :one
SELECT count(*) FROM credential_requests WHERE session_id=? AND (status='pending' OR wake_state='due');

-- name: DropCredentialWakes :exec
UPDATE credential_requests SET wake_state='dropped' WHERE session_id=? AND wake_state='due';

-- name: DueCredentialWakes :many
SELECT * FROM credential_requests WHERE wake_state='due' ORDER BY decided_at,request_id;

-- name: CompleteCredentialWake :execrows
UPDATE credential_requests SET wake_state=? WHERE request_id=? AND wake_state='due';

-- name: AddCredentialGrant :exec
INSERT INTO credential_grants(grant_id,request_id,session_id,scope,fields_json,use_digest,state,created_at,expires_at)
 VALUES(?,?,?,?,?,?,'active',?,?);

-- name: CredentialGrantForRequest :one
SELECT * FROM credential_grants WHERE request_id=?;

-- name: CredentialGrantByID :one
SELECT * FROM credential_grants WHERE grant_id=?;

-- name: ActiveCredentialGrants :many
SELECT g.* FROM credential_grants g JOIN credential_requests r ON r.request_id=g.request_id
 WHERE (sqlc.arg(session)='' OR g.session_id=sqlc.arg(session)) AND (sqlc.arg(profile)='' OR r.profile_id=sqlc.arg(profile))
 AND g.state IN ('active','claimed') AND g.expires_at>sqlc.arg(now)
 ORDER BY g.scope DESC,g.expires_at DESC,g.created_at DESC,g.grant_id;

-- name: EndCredentialGrant :execrows
UPDATE credential_grants SET state=?,ended_at=?,ended_by=? WHERE grant_id=? AND state IN ('active','claimed');

-- name: ExpireCredentialGrants :exec
UPDATE credential_grants SET state='expired',ended_at=sqlc.arg(now) WHERE expires_at<=sqlc.arg(now) AND state IN ('active','claimed');

-- name: ClaimCredentialGrant :execrows
UPDATE credential_grants SET state='claimed',claimed_use_id=? WHERE grant_id=? AND scope='once' AND state='active';

-- name: FinishCredentialGrant :exec
UPDATE credential_grants SET state=CASE WHEN sqlc.arg(result)<>'failed' THEN 'used'
 WHEN expires_at<=sqlc.arg(now) THEN 'expired' ELSE 'active' END, claimed_use_id=''
 WHERE state='claimed' AND grant_id=sqlc.arg(grant_id) AND claimed_use_id=sqlc.arg(claimed_use_id);

-- name: AddCredentialUse :exec
INSERT INTO credential_uses(use_id,grant_id,session_id,fields_json,destination,result,used_at) VALUES(?,?,?,?,?,'reading',?);

-- name: StartCredentialUse :execrows
UPDATE credential_uses SET result='starting' WHERE use_id=? AND result='reading';

-- name: FinishCredentialUse :one
UPDATE credential_uses SET result=sqlc.arg(outcome),terminal_id=sqlc.arg(terminal_id),error_code=sqlc.arg(error_code)
 WHERE use_id=sqlc.arg(use_id) AND result=sqlc.arg(previous) RETURNING *;

-- name: InterruptedCredentialUses :many
SELECT * FROM credential_uses WHERE result IN ('reading','starting');

-- name: MarkCredentialStdinIncomplete :exec
UPDATE credential_uses SET error_code='credential_stdin_incomplete' WHERE use_id=? AND result='delivered';

-- name: TrimCredentialHistory :exec
DELETE FROM credential_uses WHERE used_at<? AND result NOT IN ('reading','starting');

-- name: TrimCredentialWithdrawals :exec
DELETE FROM credential_withdrawals WHERE deleted_at < sqlc.arg(withdrawal_cutoff);

-- name: CredentialUseCount :one
SELECT count(*) FROM credential_uses WHERE grant_id=?;

-- name: PageCredentialRequests :many
SELECT r.* FROM credential_requests r WHERE (sqlc.arg(profile)='' OR r.profile_id=sqlc.arg(profile))
AND (sqlc.arg(session)='' OR r.session_id=sqlc.arg(session) OR (sqlc.arg(children)=1 AND r.session_id IN
 (SELECT child_session_id FROM session_subagents WHERE parent_session_id=sqlc.arg(session))))
AND (sqlc.arg(filter)='' OR r.status=sqlc.arg(filter))
AND (r.created_at,r.request_id)>(sqlc.arg(stamp),CAST(sqlc.arg(cursor) AS TEXT))
ORDER BY r.created_at,r.request_id LIMIT sqlc.arg(page_size);

-- name: RecentCredentialRequests :many
SELECT r.* FROM credential_requests r WHERE (sqlc.arg(profile)='' OR r.profile_id=sqlc.arg(profile))
AND (sqlc.arg(session)='' OR r.session_id=sqlc.arg(session) OR (sqlc.arg(children)=1 AND r.session_id IN
 (SELECT child_session_id FROM session_subagents WHERE parent_session_id=sqlc.arg(session))))
AND r.decided_at>=sqlc.arg(since) ORDER BY r.decided_at DESC,r.request_id DESC LIMIT 50;

-- name: PageCredentialGrants :many
SELECT g.* FROM credential_grants g JOIN credential_requests r ON r.request_id=g.request_id
WHERE (sqlc.arg(profile)='' OR r.profile_id=sqlc.arg(profile))
AND (sqlc.arg(session)='' OR g.session_id=sqlc.arg(session))
AND g.state IN ('active','claimed') AND g.expires_at>sqlc.arg(now)
AND (g.created_at,g.grant_id)>(sqlc.arg(stamp),CAST(sqlc.arg(cursor) AS TEXT))
ORDER BY g.created_at,g.grant_id LIMIT sqlc.arg(page_size);

-- name: PageCredentialUses :many
SELECT u.* FROM credential_uses u JOIN credential_grants g ON g.grant_id=u.grant_id
JOIN credential_requests r ON r.request_id=g.request_id
WHERE (sqlc.arg(profile)='' OR r.profile_id=sqlc.arg(profile))
AND (sqlc.arg(session)='' OR u.session_id=sqlc.arg(session))
AND u.used_at>=sqlc.arg(since) AND (u.used_at,u.use_id)<(sqlc.arg(stamp),CAST(sqlc.arg(cursor) AS TEXT))
ORDER BY u.used_at DESC,u.use_id DESC LIMIT sqlc.arg(page_size);

-- name: CredentialRecoveryDue :one
SELECT 1 WHERE EXISTS (SELECT 1 FROM credential_uses WHERE result IN ('reading','starting'))
 OR EXISTS (SELECT 1 FROM credential_requests WHERE status='pending' AND input_request_id<>'');

-- name: CredentialMaintenanceDue :one
SELECT 1 WHERE EXISTS (SELECT 1 FROM credential_uses WHERE used_at<sqlc.arg(cutoff) AND result NOT IN ('reading','starting'))
 OR EXISTS (SELECT 1 FROM credential_grants g WHERE g.state IN ('active','claimed') AND g.expires_at<=sqlc.arg(now))
 OR EXISTS (SELECT 1 FROM credential_approval_keys k WHERE k.state='pending' AND k.expires_at<=sqlc.arg(now))
 OR EXISTS (SELECT 1 FROM credential_withdrawals WHERE deleted_at < sqlc.arg(withdrawal_cutoff));

-- name: PendingSessionCredentials :many
SELECT request_id, session_id, profile_id, workspace_id, fields_json, expires_at
FROM credential_requests
WHERE status = 'pending' AND session_id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: PendingWorkspaceCredentialSessions :many
SELECT DISTINCT session_id FROM credential_requests
WHERE status = 'pending' AND workspace_id = ?;

-- name: SessionCredentialDecision :one
SELECT status FROM credential_requests WHERE request_id = ?;
