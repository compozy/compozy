-- name: ReadCarriedUsage :one
SELECT * FROM agent_instance_carried_usage WHERE instance_id=? AND period=? AND period_key=?;

-- name: SaveCarriedUsage :exec
INSERT INTO agent_instance_carried_usage
(instance_id, period, period_key, generation, total_tokens, usd_total, has_unpriced_usage)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(instance_id, period, period_key) DO UPDATE SET
    generation=excluded.generation, total_tokens=excluded.total_tokens, usd_total=excluded.usd_total,
    has_unpriced_usage=excluded.has_unpriced_usage
WHERE excluded.generation > agent_instance_carried_usage.generation;
