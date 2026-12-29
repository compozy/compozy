-- +goose Up
-- add column "failure_seen_at" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `failure_seen_at` text NULL;
-- Preserve marks recorded by releases that kept delegation attention on the child session.
UPDATE session_subagents AS r SET failure_seen_at = child.failure_seen_at
FROM sessions child
WHERE r.child_session_id = child.id AND r.workspace_id = child.workspace_id
 AND r.origin = 'delegated' AND r.status = 'failed' AND child.failure_seen_at IS NOT NULL;
-- apply declarative trigger "trg_delegation_failure_on_child_failure" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_delegation_failure_on_child_failure
AFTER UPDATE OF state, failure_kind, failure_summary ON sessions
WHEN NEW.state = 'stopped' AND trim(COALESCE(NEW.failure_kind, '')) NOT IN ('', 'cancellation')
 AND (NEW.state IS NOT OLD.state OR NEW.failure_kind IS NOT OLD.failure_kind
  OR NEW.failure_summary IS NOT OLD.failure_summary)
BEGIN
 UPDATE session_subagents SET failure_seen_at = NULL
 WHERE child_session_id = NEW.id AND workspace_id = NEW.workspace_id
 AND origin = 'delegated' AND status = 'failed';
END;
-- +goose StatementEnd
-- apply declarative trigger "trg_subagent_failure_raised" on table "session_subagents"
-- +goose StatementBegin
CREATE TRIGGER trg_subagent_failure_raised
AFTER UPDATE OF status, failure_seen_at ON session_subagents
WHEN NEW.origin = 'delegated' AND NEW.status = 'failed' AND NEW.failure_seen_at IS NULL
 AND NEW.child_session_id IS NOT NULL
BEGIN
 UPDATE sessions SET attention_revision = attention_revision + 1
 WHERE id = NEW.child_session_id AND workspace_id = NEW.workspace_id;
END;
-- +goose StatementEnd
