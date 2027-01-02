-- name: GetInstanceIgnoreAfter :one
SELECT ignore_after FROM agent_instances WHERE id = ?;

-- name: GetAgentNotice :one
SELECT * FROM agent_notices WHERE instance_id = ? AND notice_id = ?;

-- name: GetNoticeReservation :one
SELECT instance_id, producer, decision FROM agent_notices WHERE notice_id = ?;

-- name: CountAgentNotices :one
SELECT count(*) FROM agent_notices WHERE instance_id = ? AND day = ? AND counted = 1;

-- name: InsertAgentNotice :exec
INSERT INTO agent_notices (notice_id, instance_id, producer, day, decision, counted, at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: PruneAgentNotices :exec
DELETE FROM agent_notices WHERE at < ?;
