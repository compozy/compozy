-- name: ReadMonthlyBudgetState :one
SELECT * FROM monthly_budget_state WHERE profile_id=? AND scope=? AND month=?;

-- name: ReadOutstandingMonthlyPause :one
SELECT paused_at FROM monthly_budget_state
WHERE profile_id=? AND scope=? AND paused_at IS NOT NULL AND resumed_at IS NULL
ORDER BY month DESC LIMIT 1;

-- name: WriteMonthlyBudgetState :exec
INSERT INTO monthly_budget_state (profile_id,scope,month,notified_80_at,paused_at,resumed_at,global_resumed_at)
VALUES (?,?,?,?,?,?,?)
ON CONFLICT(profile_id,scope,month) DO UPDATE SET
notified_80_at=excluded.notified_80_at, paused_at=excluded.paused_at,resumed_at=excluded.resumed_at,global_resumed_at=excluded.global_resumed_at;

-- name: ResumeMonthlyPauses :exec
UPDATE monthly_budget_state SET resumed_at=sqlc.arg(now)
WHERE profile_id=sqlc.arg(profile_id) AND scope=sqlc.arg(scope) AND paused_at IS NOT NULL AND resumed_at IS NULL;

-- name: PruneMonthlyBudgetHistory :exec
DELETE FROM monthly_budget_state WHERE month<? AND (paused_at IS NULL OR resumed_at IS NOT NULL);

-- name: MonthlyBudgetRecipients :many
SELECT CAST(min(id) AS TEXT) AS id FROM agent_instances WHERE archived_at IS NULL AND main_session_id IS NOT NULL GROUP BY profile_id;

-- name: ListMonthlyBudgetUsage :many
SELECT * FROM agent_instance_daily_budget_usage
WHERE profile_id=sqlc.arg(profile_id) AND (CAST(sqlc.arg(target) AS TEXT)='' OR instance_id=sqlc.arg(target))
AND day>=sqlc.arg(start_day) AND day<sqlc.arg(end_day);

-- name: MissingMonthlyBudgetDays :many
SELECT DISTINCT r.instance_id,r.day FROM token_usage_receipts r
WHERE r.profile_id=sqlc.arg(profile_id) AND r.instance_id<>''
AND (CAST(sqlc.arg(target) AS TEXT)='' OR r.instance_id=sqlc.arg(target))
AND r.day>=sqlc.arg(start_day) AND r.day<sqlc.arg(end_day)
AND NOT EXISTS (SELECT 1 FROM agent_instance_daily_budget_usage u
 WHERE u.profile_id=r.profile_id AND u.instance_id=r.instance_id AND u.day=r.day);

-- name: HasInstanceMonthlyLimits :one
SELECT CAST(EXISTS(SELECT 1 FROM agent_instances i WHERE i.id=? AND
(i.monthly_limit_tokens>0 OR CAST(i.monthly_limit_usd AS REAL)>0 OR EXISTS(SELECT 1 FROM app_metadata WHERE key='always_on.monthly_limits'))) AS INTEGER);

-- name: ClearGlobalMonthlyResumes :exec
UPDATE monthly_budget_state SET paused_at=NULL, resumed_at=NULL
WHERE month=? AND scope='global' AND resumed_at IS NOT NULL;

-- name: ClearMonthlyAgentExceptions :exec
UPDATE monthly_budget_state SET global_resumed_at=NULL
WHERE month=? AND global_resumed_at IS NOT NULL;

-- name: CountUncertainMonthlyHistory :one
SELECT count(*) FROM agent_instance_daily_budget_uncertain_days
WHERE day>=sqlc.arg(start_day) AND day<sqlc.arg(end_day)
 AND (CAST(sqlc.arg(target) AS TEXT)='' OR instance_id=sqlc.arg(target));

-- name: HasUncertainMonthlySpend :one
SELECT CAST(EXISTS (
  SELECT 1 FROM agent_instance_daily_budget_uncertain_days d
  JOIN agent_instances i ON i.id=d.instance_id
  WHERE i.profile_id=sqlc.arg(profile_id) AND d.day>=sqlc.arg(start_day) AND d.day<sqlc.arg(end_day)
    AND (EXISTS (SELECT 1 FROM app_metadata WHERE key='always_on.monthly_limits')
      OR (i.id=sqlc.arg(target) AND (i.monthly_limit_tokens>0 OR CAST(i.monthly_limit_usd AS REAL)>0)))
) AS INTEGER);
