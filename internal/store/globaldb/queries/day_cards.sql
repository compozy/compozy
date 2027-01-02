-- name: GetDayCard :one
SELECT * FROM agent_instance_day_cards WHERE instance_id = ? AND day = ?;

-- name: GetDayCardForReceipt :one
SELECT * FROM agent_instance_day_cards
WHERE anchor_report_id = sqlc.arg(anchor_report_id) AND instance_id IN (
    SELECT i.id FROM agent_instances i JOIN sessions s ON i.main_session_id = s.id
    WHERE s.id = sqlc.arg(session_id)
);

-- name: ListDayCards :many
SELECT * FROM agent_instance_day_cards WHERE instance_id = ? ORDER BY day DESC LIMIT sqlc.arg(page_limit);

-- name: SaveDayCard :exec
INSERT INTO agent_instance_day_cards
(instance_id, day, time_zone, anchor_report_id, revision, sections_json, checked_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(instance_id, day) DO UPDATE SET
anchor_report_id = excluded.anchor_report_id, revision = excluded.revision, sections_json = excluded.sections_json,
checked_at = excluded.checked_at, updated_at = excluded.updated_at;

-- name: AnnouncedDayCardKeys :many
SELECT key_digest FROM agent_instance_day_card_keys
WHERE instance_id = ? AND day = ? AND key_digest IN (SELECT value FROM json_each(sqlc.arg(digests)));

-- name: RememberDayCardKeys :exec
INSERT INTO agent_instance_day_card_keys(instance_id, day, key_digest)
SELECT sqlc.arg(instance_id), sqlc.arg(day), value FROM json_each(sqlc.arg(digests));

-- name: PruneDayCards :exec
DELETE FROM agent_instance_day_cards WHERE day < ?;

-- name: AttachDayCard :exec
UPDATE agent_instance_reports SET payload = ? WHERE id = ? AND instance_id = ?;
