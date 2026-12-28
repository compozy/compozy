CREATE TABLE credential_sources (
  profile_id TEXT PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
  source_id TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL CHECK (kind = 'onepassword'),
  token_ref TEXT NOT NULL,
  vaults_json TEXT NOT NULL CHECK (json_valid(vaults_json)),
  last_error_code TEXT NOT NULL DEFAULT '',
  connected_at INTEGER NOT NULL,
  checked_at INTEGER NOT NULL,
  last_read_at INTEGER
);

CREATE TABLE credential_admission (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  authority_id TEXT NOT NULL,
  generation INTEGER NOT NULL DEFAULT 1, -- each reset adds 1
  state TEXT NOT NULL CHECK (state IN ('open', 'done'))
);

CREATE TABLE credential_approval_keys (
  key_id TEXT PRIMARY KEY,
  device_id TEXT NOT NULL,
  generation INTEGER NOT NULL,
  device_kind TEXT NOT NULL CHECK (device_kind IN ('mobile', 'desktop', 'browser')),
  device_name TEXT NOT NULL,
  proof TEXT NOT NULL CHECK (proof IN ('jws', 'webauthn')),
  key_thumbprint TEXT NOT NULL UNIQUE,
  public_key BLOB NOT NULL, -- SPKI DER
  credential_id TEXT UNIQUE,
  rp_id TEXT NOT NULL DEFAULT '',
  origin TEXT NOT NULL DEFAULT '',
  subject BLOB NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('pending', 'active', 'revoked', 'expired')),
  created_at INTEGER NOT NULL,
  expires_at INTEGER,
  confirmed_at INTEGER,
  confirmed_by TEXT NOT NULL DEFAULT '',
  confirm_jti TEXT NOT NULL DEFAULT '',
  last_used_at INTEGER,
  revoked_at INTEGER,
  CHECK ((proof = 'webauthn') = (credential_id IS NOT NULL))
);
CREATE UNIQUE INDEX idx_credential_keys_slot
  ON credential_approval_keys(device_id, device_kind, rp_id, state) WHERE state IN ('pending', 'active');

CREATE TABLE credential_requests (
  request_id TEXT PRIMARY KEY,
  profile_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  status TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'denied', 'expired', 'canceled')),
  subject BLOB NOT NULL,
  offered_seconds TEXT NOT NULL CHECK (json_valid(offered_seconds)),
  subject_digest TEXT NOT NULL,
  fields_json TEXT NOT NULL CHECK (json_valid(fields_json)),
  use_digest TEXT NOT NULL,
  input_request_id TEXT NOT NULL DEFAULT '', -- hidden prompt
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  reminder_state TEXT NOT NULL DEFAULT 'none' CHECK (reminder_state IN ('none', 'due', 'sent', 'dropped')),
  reminder_at INTEGER,
  decided_at INTEGER,
  decided_by TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  decision_jti TEXT NOT NULL DEFAULT '',
  wake_state TEXT NOT NULL DEFAULT 'none' CHECK (wake_state IN ('none', 'due', 'sent', 'dropped')),
  push_acknowledged INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX idx_credential_requests_open
  ON credential_requests(session_id, use_digest) WHERE status = 'pending';
CREATE INDEX idx_credential_requests_due
  ON credential_requests(expires_at) WHERE status = 'pending';
CREATE INDEX idx_credential_requests_wake
  ON credential_requests(decided_at) WHERE wake_state = 'due';
CREATE INDEX idx_credential_requests_session
  ON credential_requests(session_id, decided_at);

CREATE TABLE credential_grants (
  grant_id TEXT PRIMARY KEY,
  request_id TEXT NOT NULL UNIQUE REFERENCES credential_requests(request_id) ON DELETE CASCADE,
  session_id TEXT NOT NULL,
  scope TEXT NOT NULL CHECK (scope IN ('once', 'session')),
  fields_json TEXT NOT NULL CHECK (json_valid(fields_json)),
  use_digest TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK (state IN ('active', 'claimed', 'used', 'expired', 'revoked', 'ended')),
  claimed_use_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  ended_at INTEGER,
  ended_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_credential_grants_active
  ON credential_grants(session_id, expires_at) WHERE state IN ('active','claimed');

CREATE TABLE credential_uses (
  use_id TEXT PRIMARY KEY,
  grant_id TEXT NOT NULL REFERENCES credential_grants(grant_id) ON DELETE CASCADE,
  session_id TEXT NOT NULL,
  fields_json TEXT NOT NULL CHECK (json_valid(fields_json)),
  destination TEXT NOT NULL,
  terminal_id TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL CHECK (result IN ('reading', 'starting', 'delivered', 'failed', 'unknown')),
  error_code TEXT NOT NULL DEFAULT '',
  used_at INTEGER NOT NULL
);
CREATE INDEX idx_credential_uses_time ON credential_uses(used_at);

-- Session shutdown also occurs through reconciliation and profile moves.
CREATE TRIGGER credential_session_end
AFTER UPDATE OF state, stop_reason, archived_at, profile_id ON sessions
WHEN (NEW.state='stopped' AND COALESCE(NEW.stop_reason,'') NOT IN ('shutdown','agent_crashed')
 AND (OLD.state<>'stopped' OR OLD.stop_reason IS NOT NEW.stop_reason)) OR
 (NEW.archived_at IS NOT NULL AND OLD.archived_at IS NULL) OR NEW.profile_id<>OLD.profile_id
BEGIN
 UPDATE credential_requests SET wake_state='dropped' WHERE session_id=NEW.id AND wake_state='due';
 UPDATE credential_requests SET
 status=CASE WHEN expires_at<=unixepoch() THEN 'expired' ELSE 'canceled' END,
 reason=CASE WHEN expires_at<=unixepoch() THEN '' ELSE 'session_ended' END,
 decided_at=unixepoch(),decided_by='system',wake_state='none',
 reminder_state=CASE WHEN reminder_state='due' THEN 'dropped' ELSE reminder_state END
 WHERE session_id=NEW.id AND status='pending';
 UPDATE sessions SET pending_credential_count=0,attention_revision=attention_revision+1,
 attention_changed_at=strftime('%Y-%m-%dT%H:%M:%f000000Z','now')
 WHERE id=NEW.id AND pending_credential_count>0;
 UPDATE credential_grants SET state='ended',ended_at=unixepoch(),ended_by='session_ended'
 WHERE session_id=NEW.id AND state IN ('active','claimed');
END;

-- The relay can still hold an alert after the session and its history disappear.
CREATE TABLE credential_withdrawals (
  request_id TEXT PRIMARY KEY,
  profile_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  deleted_at INTEGER NOT NULL
);
CREATE INDEX idx_credential_withdrawals_deleted ON credential_withdrawals(deleted_at);

CREATE TRIGGER credential_request_deleted
BEFORE DELETE ON credential_requests
WHEN OLD.status = 'pending' OR OLD.decided_at >= unixepoch() - 600
BEGIN
 INSERT OR REPLACE INTO credential_withdrawals(request_id,profile_id,workspace_id,session_id,deleted_at)
 VALUES(OLD.request_id,OLD.profile_id,OLD.workspace_id,OLD.session_id,unixepoch());
END;

CREATE TRIGGER credential_attention_seen
AFTER UPDATE OF blocker_ack_revision ON sessions
WHEN NEW.blocker_ack_revision > OLD.blocker_ack_revision AND NEW.pending_credential_count > 0
BEGIN
 INSERT OR REPLACE INTO credential_withdrawals(request_id,profile_id,workspace_id,session_id,deleted_at)
 SELECT request_id,profile_id,workspace_id,session_id,unixepoch() FROM credential_requests
 WHERE session_id = NEW.id AND status = 'pending' AND push_acknowledged = 0;
 UPDATE credential_requests SET push_acknowledged = 1
 WHERE session_id = NEW.id AND status = 'pending' AND push_acknowledged = 0;
END;
