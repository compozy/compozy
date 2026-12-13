-- +goose Up
CREATE VIRTUAL TABLE message_search USING fts5(text, content='messages', content_rowid='rowid', tokenize='trigram');
INSERT INTO message_search(message_search) VALUES('rebuild');

-- +goose StatementBegin
CREATE TRIGGER messages_search_insert AFTER INSERT ON messages BEGIN
    INSERT INTO message_search(rowid, text) VALUES (new.rowid, new.text);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER messages_search_delete AFTER DELETE ON messages BEGIN
    INSERT INTO message_search(message_search, rowid, text) VALUES ('delete', old.rowid, old.text);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER messages_search_update AFTER UPDATE OF text ON messages BEGIN
    INSERT INTO message_search(message_search, rowid, text) VALUES ('delete', old.rowid, old.text);
    INSERT INTO message_search(rowid, text) VALUES (new.rowid, new.text);
END;
-- +goose StatementEnd

CREATE INDEX turn_spans_panel_history ON turn_spans(swarm_id, julianday(started_at), member_name, turn_id)
    WHERE started_at IS NOT NULL;
CREATE INDEX messages_panel_history ON messages(swarm_id, julianday(time), seq)
    WHERE author_kind IN ('lead', 'member', 'helper');
CREATE INDEX swarms_lead_history ON swarms(lead_session_id, (state = 'finished'), created_at DESC)
    WHERE state <> 'starting';

-- +goose Down
DROP INDEX swarms_lead_history;
DROP INDEX messages_panel_history;
DROP INDEX turn_spans_panel_history;
DROP TRIGGER messages_search_update;
DROP TRIGGER messages_search_delete;
DROP TRIGGER messages_search_insert;
DROP TABLE message_search;
