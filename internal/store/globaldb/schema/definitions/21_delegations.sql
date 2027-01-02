CREATE TABLE session_subagent_remotes (
 delegation_id TEXT NOT NULL PRIMARY KEY,
 subagent_id TEXT NOT NULL,
 attached INTEGER NOT NULL DEFAULT 1 CHECK(attached IN (0,1)),
 computer_id TEXT NOT NULL,
 attempt INTEGER NOT NULL DEFAULT 0,
 phase TEXT NOT NULL CHECK(phase IN ('admitting','sending','starting','running','returning','closed')),
 grant_json TEXT NOT NULL DEFAULT '',
 request_json TEXT NOT NULL DEFAULT '',
 bundle_json TEXT NOT NULL DEFAULT '',
 attempts_json TEXT NOT NULL DEFAULT '',
 start_sent_at TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 0,
 cancel_requested_at TEXT NOT NULL DEFAULT '',
 cancel_reason TEXT NOT NULL DEFAULT '',
 last_contact_at TEXT NOT NULL,
 return_json TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_subagent_remote_owner ON session_subagent_remotes(subagent_id) WHERE attached = 1;
CREATE INDEX idx_subagent_remote_poll ON session_subagent_remotes(computer_id,phase) WHERE phase <> 'closed';

CREATE TRIGGER detach_remote_subagent BEFORE DELETE ON session_subagents
BEGIN
 UPDATE session_subagent_remotes SET attached = 0,
  cancel_requested_at = CASE WHEN cancel_requested_at = '' AND phase <> 'closed'
   THEN strftime('%Y-%m-%dT%H:%M:%fZ','now') ELSE cancel_requested_at END
 WHERE subagent_id = OLD.id AND attached = 1;
END;

CREATE TABLE remote_delegations (
 source_computer_id TEXT NOT NULL,
 delegation_id TEXT NOT NULL,
 request_digest TEXT NOT NULL,
 phase TEXT NOT NULL CHECK(phase IN ('reserved','received','starting','running','settled','closed')),
 request_json TEXT NOT NULL DEFAULT '',
 progress_json TEXT NOT NULL DEFAULT '',
 session_id TEXT NOT NULL DEFAULT '',
 workspace_id TEXT NOT NULL DEFAULT '',
 worktree_id TEXT NOT NULL DEFAULT '',
 manifest_json TEXT NOT NULL DEFAULT '',
 parts_json TEXT NOT NULL DEFAULT '',
 prepared_json TEXT NOT NULL DEFAULT '',
 reserved_until TEXT NOT NULL DEFAULT '',
 cancel_requested_at TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 0,
 state_json TEXT NOT NULL DEFAULT '',
 result_json TEXT NOT NULL DEFAULT '',
 last_seen_at TEXT NOT NULL,
 source_unlinked_at TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 PRIMARY KEY(source_computer_id,delegation_id)
);
CREATE INDEX idx_remote_delegations_seen ON remote_delegations(phase,last_seen_at);
