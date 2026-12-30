-- Durations are in seconds, as in the credential upgrade. The scheduler adjusts
-- the two default offsets for live configuration before it claims a step.
CREATE TRIGGER reminder_approval_open AFTER INSERT ON tool_approval_pending
WHEN NEW.origin IN ('hosted_tool','provider_request') AND NEW.approval_status='pending'
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at)
  SELECT NEW.profile_id,NEW.session_id,COALESCE(NEW.workspace_id,''),'approval',NEW.approval_id,step,NEW.requested_at/1000+delay
  FROM (SELECT 0 AS step,0 AS delay UNION ALL SELECT 1,900 UNION ALL SELECT 2,14400);
END;

CREATE TRIGGER reminder_question_open AFTER INSERT ON session_pending_interactions
WHEN NEW.kind='clarify' AND NEW.status IN ('pending','orphaned')
 AND json_extract(NEW.payload_json,'$.mode')='nonblocking'
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at)
  SELECT s.profile_id,s.id,s.workspace_id,'question',NEW.interaction_id,step,unixepoch(NEW.created_at)+delay
  FROM sessions s CROSS JOIN (SELECT 0 AS step,0 AS delay UNION ALL SELECT 1,900 UNION ALL SELECT 2,14400)
  WHERE s.id=NEW.session_id;
END;

CREATE TRIGGER reminder_credential_open AFTER INSERT ON credential_requests
WHEN NEW.status='pending' AND NEW.push_acknowledged=0
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at)
  SELECT NEW.profile_id,NEW.session_id,NEW.workspace_id,'credential',NEW.request_id,step,NEW.created_at+delay
  FROM (SELECT 0 AS step,0 AS delay UNION ALL SELECT 1,900 UNION ALL SELECT 2,14400);
END;

CREATE TRIGGER reminder_approval_close AFTER UPDATE OF approval_status ON tool_approval_pending
WHEN OLD.approval_status='pending' AND NEW.approval_status<>'pending'
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=NEW.resolved_at/1000
  WHERE request_kind='approval' AND request_id=NEW.approval_id;
END;

CREATE TRIGGER reminder_question_close AFTER UPDATE OF status ON session_pending_interactions
WHEN OLD.status IN ('pending','orphaned') AND NEW.status NOT IN ('pending','orphaned')
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=COALESCE(unixepoch(NEW.resolved_at),unixepoch())
  WHERE request_kind='question' AND request_id=NEW.interaction_id;
END;

CREATE TRIGGER reminder_credential_close AFTER UPDATE OF status,push_acknowledged ON credential_requests
WHEN OLD.status='pending' AND (NEW.status<>'pending' OR NEW.push_acknowledged=1)
BEGIN
  UPDATE request_reminders SET state='canceled',
    ended_at=CASE WHEN NEW.status<>'pending' THEN COALESCE(NEW.decided_at,unixepoch()) END
  WHERE request_kind='credential' AND request_id=NEW.request_id;
END;

CREATE TRIGGER reminder_approval_delete AFTER DELETE ON tool_approval_pending
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE request_kind='approval' AND request_id=OLD.approval_id AND ended_at IS NULL;
END;

CREATE TRIGGER reminder_question_delete AFTER DELETE ON session_pending_interactions
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE request_kind='question' AND request_id=OLD.interaction_id AND ended_at IS NULL;
END;

CREATE TRIGGER reminder_credential_delete AFTER DELETE ON credential_requests
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE request_kind='credential' AND request_id=OLD.request_id AND ended_at IS NULL;
END;

CREATE TRIGGER reminder_session_later AFTER UPDATE OF parked_at,archived_at,profile_id,blocker_ack_revision ON sessions
WHEN (OLD.parked_at IS NULL AND NEW.parked_at IS NOT NULL)
 OR (OLD.archived_at IS NULL AND NEW.archived_at IS NOT NULL)
 OR NEW.profile_id<>OLD.profile_id OR NEW.blocker_ack_revision>OLD.blocker_ack_revision
BEGIN
  UPDATE request_reminders SET state='canceled'
  WHERE session_id=OLD.id AND ended_at IS NULL;
END;

CREATE TRIGGER reminder_session_delete BEFORE DELETE ON sessions
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE session_id=OLD.id AND ended_at IS NULL;
END;

-- Keep the original route even if the answer deletes its source. A step that
-- never reached the relay has nothing to withdraw. Credentials own withdrawals.
CREATE TRIGGER reminder_withdraw AFTER UPDATE OF state ON request_reminders
WHEN NEW.request_kind IN ('approval','question')
 AND OLD.state IN ('sending','sent') AND NEW.state='canceled' AND NEW.event_id<>''
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at,ended_at)
  SELECT NEW.profile_id,NEW.session_id,NEW.workspace_id,NEW.request_kind||'_resolved',NEW.request_id,
    0,COALESCE(NEW.ended_at,unixepoch()),COALESCE(NEW.ended_at,unixepoch())
  WHERE EXISTS (SELECT 1 FROM profiles WHERE id=NEW.profile_id)
  ON CONFLICT(request_kind,request_id,step) DO NOTHING;
END;

-- A phone dismisses a shared notice by its first request ID. When that
-- request closes, transfer the link without another sound on the next sweep.
CREATE TRIGGER reminder_transfer_group AFTER UPDATE OF state ON request_reminders
WHEN OLD.state IN ('sending','sent') AND NEW.state='canceled' AND NEW.event_id<>''
 AND OLD.delivery_request_id=OLD.request_id AND OLD.step>0
BEGIN
  UPDATE request_reminders SET state='waiting',event_id='',delivery_request_id='',silent=1,claimed_at=NULL
  WHERE event_id=OLD.event_id AND delivery_request_id<>'' AND profile_id=OLD.profile_id
    AND state IN ('sending','sent')
    AND NOT EXISTS (
      SELECT 1 FROM request_reminders later
      WHERE later.request_kind=request_reminders.request_kind
        AND later.request_id=request_reminders.request_id
        AND later.step>request_reminders.step AND later.state IN ('sending','sent')
    );
END;
