-- +goose Up
-- drop trigger "trg_sessions_archive_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `trg_sessions_archive_update_guard`;
-- apply declarative trigger "trg_sessions_archive_update_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_archive_update_guard
			BEFORE UPDATE OF state, archived_at ON sessions
			WHEN NEW.archived_at IS NOT NULL
				AND (
					(OLD.archived_at IS NOT NULL AND NEW.state IS NOT OLD.state)
					OR (OLD.archived_at IS NULL AND NEW.state NOT IN ('stopped', 'orphaned'))
				)
			BEGIN
				SELECT RAISE(ABORT, 'session is archived');
			END;
-- +goose StatementEnd
