-- +goose Up
-- add column "origin_sender_key" to table: "session_prompt_admissions"
ALTER TABLE `session_prompt_admissions` ADD COLUMN `origin_sender_key` text NOT NULL DEFAULT '';
-- add column "origin_sender_key" to table: "session_input_queue"
ALTER TABLE `session_input_queue` ADD COLUMN `origin_sender_key` text NOT NULL DEFAULT '';
-- Preserve local senders before the unique steer index changes.
UPDATE session_input_queue SET origin_sender_key = origin_session_id WHERE origin_session_id <> '';
UPDATE session_prompt_admissions
SET origin_sender_key = COALESCE(json_extract(origin_json, '$.session_id'),
                                 json_extract(origin_json, '$.invocation_session_id'), '')
WHERE json_valid(origin_json);
-- drop index "uq_session_input_queue_active_steer" from table: "session_input_queue"
DROP INDEX `uq_session_input_queue_active_steer`;
-- create index "uq_session_input_queue_active_steer" to table: "session_input_queue"
CREATE UNIQUE INDEX `uq_session_input_queue_active_steer` ON `session_input_queue` (`session_id`, CASE WHEN origin_class = 'human' THEN '' ELSE origin_sender_key END) WHERE mode = 'steer' AND status = 'queued';
ALTER TABLE session_prompt_reply_watches ADD COLUMN role TEXT NOT NULL DEFAULT 'local' CHECK (role IN ('local', 'remote'));
ALTER TABLE session_prompt_reply_watches ADD COLUMN sender_key TEXT NOT NULL DEFAULT '';
UPDATE session_prompt_reply_watches SET sender_key = sender_session_id;
-- add column "device_kind" to table: "computers"
ALTER TABLE `computers` ADD COLUMN `device_kind` text NOT NULL DEFAULT '';
-- add column "model" to table: "computers"
ALTER TABLE `computers` ADD COLUMN `model` text NOT NULL DEFAULT '';
-- add column "started_by_kind" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_kind` text NOT NULL DEFAULT '';
-- add column "started_by_computer_id" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_computer_id` text NOT NULL DEFAULT '';
-- add column "started_by_name" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_name` text NOT NULL DEFAULT '';
-- add column "started_by_session_id" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_session_id` text NOT NULL DEFAULT '';
-- add column "started_by_workspace_id" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_workspace_id` text NOT NULL DEFAULT '';
-- add column "started_by_profile_id" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_profile_id` text NOT NULL DEFAULT '';
-- add column "started_by_title" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `started_by_title` text NOT NULL DEFAULT '';
-- add column "computer_id" to table: "session_monitors"
ALTER TABLE `session_monitors` ADD COLUMN `computer_id` text NOT NULL DEFAULT '';
ALTER TABLE session_prompt_reply_watches ADD COLUMN last_revision INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_prompt_reply_watches ADD COLUMN request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE session_prompt_reply_watches ADD COLUMN from_workspace_id TEXT NOT NULL DEFAULT '';
ALTER TABLE session_prompt_reply_watches ADD COLUMN from_profile_id TEXT NOT NULL DEFAULT '';
ALTER TABLE session_prompt_reply_watches ADD COLUMN from_agent_name TEXT NOT NULL DEFAULT '';
ALTER TABLE session_prompt_reply_watches ADD COLUMN from_title TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX uq_reply_watches_request ON session_prompt_reply_watches(sender_key, request_id) WHERE request_id <> '';
ALTER TABLE agent_instances ADD COLUMN creator_limits TEXT NOT NULL DEFAULT '';

-- A delegated session keeps its own limit even when its instance inherits access.
UPDATE sessions
SET permission_policy_json = json_insert(
    CASE WHEN trim(permission_policy_json) = '' OR trim(permission_policy_json) = 'null'
         THEN '{}' ELSE permission_policy_json END,
    '$.workspace_paths_mode',
    CASE WHEN lineage_kind = 'spawn' OR session_type = 'spawned' THEN 'list' ELSE 'inherit' END
)
WHERE trim(permission_policy_json) = '' OR json_valid(permission_policy_json);

UPDATE agent_instances
SET permission_ceiling = json_insert(
    CASE WHEN trim(permission_ceiling) = 'null' THEN '{}' ELSE permission_ceiling END,
    '$.workspace_paths_mode', CASE WHEN depth = 0 THEN 'inherit' ELSE 'list' END
);

CREATE TABLE remote_reply_outbox (
    watch_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    final INTEGER NOT NULL CHECK (final IN (0, 1)),
    interim INTEGER NOT NULL CHECK (interim IN (0, 1)),
    outcome TEXT NOT NULL,
    reply_text TEXT NOT NULL,
    reply_truncated INTEGER NOT NULL CHECK (reply_truncated IN (0, 1)),
    hop INTEGER NOT NULL,
    from_session_id TEXT NOT NULL,
    from_workspace_id TEXT NOT NULL,
    from_profile_id TEXT NOT NULL,
    from_agent_name TEXT NOT NULL,
    from_title TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (watch_id, revision)
);
CREATE INDEX idx_remote_reply_outbox_created ON remote_reply_outbox(created_at);

CREATE TABLE remote_reply_collectors (
    id TEXT PRIMARY KEY NOT NULL,
    sender_session_id TEXT NOT NULL,
    target_computer_id TEXT NOT NULL,
    target_address TEXT NOT NULL,
    target_session_id TEXT NOT NULL DEFAULT '',
    message_id TEXT NOT NULL,
    remote_watch_id TEXT NOT NULL DEFAULT '',
    hop INTEGER NOT NULL,
    sent_as TEXT NOT NULL CHECK (sent_as IN ('computer', 'device')),
    state TEXT NOT NULL DEFAULT 'sending' CHECK (state IN ('sending', 'waiting', 'closing')),
    last_revision INTEGER NOT NULL DEFAULT 0 CHECK (last_revision >= 0),
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    UNIQUE (sender_session_id, sent_as, target_computer_id, target_address, message_id)
);
CREATE INDEX idx_remote_reply_collectors_route ON remote_reply_collectors(target_computer_id, sent_as, state, id);

CREATE TABLE remote_reply_attempts (
    collector_id TEXT NOT NULL REFERENCES remote_reply_collectors(id) ON DELETE CASCADE,
    hop INTEGER NOT NULL,
    attempts INTEGER NOT NULL CHECK (attempts >= 0),
    last_attempt_at TEXT NOT NULL,
    PRIMARY KEY (collector_id, hop)
);

CREATE TABLE session_message_receipts (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'answer', 'file')),
    created_at TEXT NOT NULL,
    receiver_session_id TEXT NOT NULL,
    receiver_workspace_id TEXT NOT NULL,
    sender_kind TEXT NOT NULL,
    sender_key TEXT NOT NULL,
    sender_computer_id TEXT NOT NULL DEFAULT '',
    sender_computer_name TEXT NOT NULL DEFAULT '',
    sender_session_id TEXT NOT NULL DEFAULT '',
    sender_workspace_id TEXT NOT NULL DEFAULT '',
    sender_profile_id TEXT NOT NULL DEFAULT '',
    sender_title TEXT NOT NULL DEFAULT '',
    sender_agent_name TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_session_message_receipts_created ON session_message_receipts(created_at);
