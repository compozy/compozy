-- name: GetTokenUsageReceiptProfile :one
SELECT profile_id, ownership_unresolved, day FROM token_usage_receipts
WHERE session_id = sqlc.arg(session_id) AND turn_id = sqlc.arg(turn_id);

-- SessionHasUnresolvedTokenOwnership re-derives the ownership decision from the
-- CURRENT ancestry instead of reading the value frozen on the receipt at insert
-- time. A receipt whose parent edge was later lost must still be retained, so
-- the predicate asks two things: the session owns at least one receipt, and its
-- current ancestry resolves as unresolved.
--
-- The ancestry block and the owner conditions mirror
-- GetTokenUsageReceiptSessionOwner, so the sweep's retention and the daily
-- budget reconcile judge "unresolved" by the same rule. The persisted
-- token_usage_receipts.ownership_unresolved column keeps recording the
-- decision made at insert time; this read never rewrites it, and the daily
-- spend guardrail keeps reading the persisted receipt through
-- GetTokenUsageReceiptProfile.
-- name: SessionHasUnresolvedTokenOwnership :one
WITH RECURSIVE ancestry(id, parent_session_id, instance_id, profile_id, lineage_kind) AS (
    SELECT id, parent_session_id, instance_id, profile_id, lineage_kind
    FROM sessions WHERE id = sqlc.arg(session_id)
    UNION
    SELECT COALESCE(s.id, deleted.id),
        CASE WHEN s.id IS NOT NULL THEN s.parent_session_id ELSE deleted.parent_session_id END,
        CASE WHEN s.id IS NOT NULL THEN s.instance_id ELSE deleted.instance_id END,
        COALESCE(s.profile_id, deleted.profile_id), COALESCE(s.lineage_kind, deleted.lineage_kind)
    FROM ancestry a
    LEFT JOIN sessions s ON s.id = a.parent_session_id
    LEFT JOIN deleted_session_budget_lineage deleted ON s.id IS NULL AND deleted.id = a.parent_session_id
    WHERE a.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
      AND a.parent_session_id IS NOT NULL AND a.parent_session_id != ''
      AND (s.id IS NOT NULL OR deleted.id IS NOT NULL)
)
SELECT EXISTS(
    SELECT 1 FROM token_usage_receipts
    WHERE session_id = sqlc.arg(session_id)
      AND EXISTS (
          SELECT 1 FROM sessions owner
          WHERE owner.id = sqlc.arg(session_id)
            AND (
                EXISTS (SELECT 1 FROM ancestry a
                    WHERE a.lineage_kind IN ('continue', 'fork', 'provenance', 'side')
                       OR a.parent_session_id IS NULL OR a.parent_session_id = '')
                OR (owner.root_session_id IS NOT NULL AND owner.root_session_id != ''
                    AND EXISTS (SELECT 1 FROM ancestry a WHERE a.lineage_kind IN ('spawn', 'recovery')
                        AND a.parent_session_id IS NOT NULL AND a.parent_session_id != ''
                        AND NOT EXISTS (SELECT 1 FROM sessions parent WHERE parent.id = a.parent_session_id)
                        AND NOT EXISTS (SELECT 1 FROM deleted_session_budget_lineage parent
                            WHERE parent.id = a.parent_session_id)))
            )
            AND NOT EXISTS (
                SELECT 1 FROM ancestry a WHERE a.profile_id != owner.profile_id
                OR (a.instance_id IS NOT NULL AND a.instance_id != ''
                    AND NOT EXISTS (SELECT 1 FROM agent_instances i
                        WHERE i.id = a.instance_id AND i.profile_id = owner.profile_id))
            )
            AND NOT EXISTS (SELECT 1 FROM ancestry a
                WHERE a.lineage_kind IN ('continue', 'fork', 'provenance', 'side')
                   OR a.parent_session_id IS NULL OR a.parent_session_id = '')
            AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.profile_id = owner.profile_id)
      )
);

-- name: ReadDailyBudgetRecoveryCursor :one
SELECT after_sequence FROM daily_budget_recovery_cursors
WHERE session_id = sqlc.arg(session_id);

-- name: AdvanceDailyBudgetRecoveryCursor :exec
INSERT INTO daily_budget_recovery_cursors(session_id, after_sequence, updated_at)
VALUES (sqlc.arg(session_id), sqlc.arg(after_sequence), sqlc.arg(updated_at))
ON CONFLICT(session_id) DO UPDATE SET
    after_sequence=MAX(daily_budget_recovery_cursors.after_sequence, excluded.after_sequence),
    updated_at=excluded.updated_at;

-- name: GetTokenUsageReceiptSessionOwner :one
WITH RECURSIVE ancestry(id, parent_session_id, instance_id, profile_id, lineage_kind, nearest_instance_id) AS (
    SELECT id, parent_session_id, instance_id, profile_id, lineage_kind,
        COALESCE(NULLIF(instance_id, ''), '')
    FROM sessions WHERE id = sqlc.arg(session_id)
    UNION
    SELECT COALESCE(s.id, deleted.id),
        CASE WHEN s.id IS NOT NULL THEN s.parent_session_id ELSE deleted.parent_session_id END,
        CASE WHEN s.id IS NOT NULL THEN s.instance_id ELSE deleted.instance_id END,
        COALESCE(s.profile_id, deleted.profile_id), COALESCE(s.lineage_kind, deleted.lineage_kind),
        CASE WHEN a.nearest_instance_id != '' THEN a.nearest_instance_id
             ELSE COALESCE(NULLIF(CASE WHEN s.id IS NOT NULL THEN s.instance_id ELSE deleted.instance_id END, ''), '') END
    FROM ancestry a
    LEFT JOIN sessions s ON s.id = a.parent_session_id
    LEFT JOIN deleted_session_budget_lineage deleted ON s.id IS NULL AND deleted.id = a.parent_session_id
    WHERE a.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
      AND a.parent_session_id IS NOT NULL AND a.parent_session_id != ''
      AND (s.id IS NOT NULL OR deleted.id IS NOT NULL)
)
SELECT owner.profile_id,
    CAST(COALESCE((
        SELECT a.nearest_instance_id FROM ancestry a
        WHERE a.lineage_kind IN ('continue', 'fork', 'provenance', 'side')
           OR a.parent_session_id IS NULL OR a.parent_session_id = ''
        LIMIT 1
    ), '') AS TEXT) AS instance_id,
    CAST(NOT EXISTS (SELECT 1 FROM ancestry a
        WHERE a.lineage_kind IN ('continue', 'fork', 'provenance', 'side')
           OR a.parent_session_id IS NULL OR a.parent_session_id = '') AND EXISTS (
        SELECT 1 FROM agent_instances i WHERE i.profile_id = owner.profile_id
    ) AS INTEGER) AS ownership_unresolved
FROM sessions owner
WHERE owner.id = sqlc.arg(session_id)
  AND (
      EXISTS (SELECT 1 FROM ancestry a
          WHERE a.lineage_kind IN ('continue', 'fork', 'provenance', 'side')
             OR a.parent_session_id IS NULL OR a.parent_session_id = '')
      OR (owner.root_session_id IS NOT NULL AND owner.root_session_id != ''
          AND EXISTS (SELECT 1 FROM ancestry a WHERE a.lineage_kind IN ('spawn', 'recovery')
              AND a.parent_session_id IS NOT NULL AND a.parent_session_id != ''
              AND NOT EXISTS (SELECT 1 FROM sessions parent WHERE parent.id = a.parent_session_id)
              AND NOT EXISTS (SELECT 1 FROM deleted_session_budget_lineage parent WHERE parent.id = a.parent_session_id)))
  )
  AND NOT EXISTS (
      SELECT 1 FROM ancestry a WHERE a.profile_id != owner.profile_id
      OR (a.instance_id IS NOT NULL AND a.instance_id != ''
          AND NOT EXISTS (SELECT 1 FROM agent_instances i
              WHERE i.id = a.instance_id AND i.profile_id = owner.profile_id))
  );

-- name: InsertTokenUsageReceipt :execrows
INSERT INTO token_usage_receipts (
    profile_id, session_id, turn_id, instance_id, day,
    total_tokens, usd_amount, cost_status, created_at, ownership_unresolved, has_token_telemetry
) VALUES (
    sqlc.arg(profile_id), sqlc.arg(session_id), sqlc.arg(turn_id),
    sqlc.arg(instance_id), sqlc.arg(day), sqlc.arg(total_tokens),
    sqlc.narg(usd_amount), sqlc.arg(cost_status), sqlc.arg(created_at), sqlc.arg(ownership_unresolved),
    sqlc.arg(has_token_telemetry)
) ON CONFLICT(session_id, turn_id) DO NOTHING;

-- name: ListSessionUsageReceiptsByTurn :many
SELECT r.turn_id, r.total_tokens, r.has_token_telemetry
FROM json_each(sqlc.arg(turn_ids)) AS wanted
CROSS JOIN token_usage_receipts r
WHERE r.session_id = sqlc.arg(session_id) AND r.turn_id = wanted.value AND r.profile_id = sqlc.arg(profile_id);

-- name: ConfirmZeroTokenUsageReceipts :exec
UPDATE token_usage_receipts SET has_token_telemetry = TRUE
WHERE session_id = sqlc.arg(session_id) AND profile_id = sqlc.arg(profile_id)
    AND turn_id IN (SELECT value FROM json_each(sqlc.arg(turn_ids)))
    AND total_tokens = 0 AND has_token_telemetry = FALSE;

-- name: CountDailyBudgetSessionCatalogEntry :one
SELECT count(*) FROM sessions WHERE id = sqlc.arg(session_id);

-- name: ListUnresolvedSessionBudgetOwners :many
SELECT owner.id AS instance_id, owner.created_at AS instance_created_at,
    CAST(owner.archived_at IS NULL AND (limits.token_cap IS NOT NULL OR limits.usd_cap IS NOT NULL
         OR COALESCE(recovery.latched, 0) = 1
         OR (owner.state = 'paused' AND owner.pause_reason IN ('daily_budget', 'daily_budget_recovery')))
         AS INTEGER) AS enforce_budget
FROM sessions leaf
JOIN agent_instances owner ON owner.profile_id = leaf.profile_id
LEFT JOIN agent_instance_daily_budget_limits limits ON limits.instance_id = owner.id
LEFT JOIN agent_instance_daily_budget_recovery recovery ON recovery.instance_id = owner.id
LEFT JOIN sessions root ON root.id = leaf.root_session_id
LEFT JOIN deleted_session_budget_lineage deleted ON deleted.id = leaf.root_session_id AND root.id IS NULL
WHERE leaf.id = sqlc.arg(session_id)
  AND leaf.lineage_kind IN ('spawn', 'recovery')
  AND leaf.root_session_id IS NOT NULL AND leaf.root_session_id != ''
  AND COALESCE(NULLIF(leaf.instance_id, ''), owner.id) = owner.id
  AND (leaf.instance_id = owner.id
      OR (root.id IS NOT NULL AND root.profile_id = leaf.profile_id AND root.instance_id = owner.id)
      OR (deleted.id IS NOT NULL AND deleted.profile_id = leaf.profile_id AND deleted.instance_id = owner.id)
      OR (root.id IS NULL AND deleted.id IS NULL))
ORDER BY owner.id;

-- name: ListDailyBudgetReconcileSessions :many
WITH RECURSIVE eligible_owners AS (
    SELECT owner.id, owner.profile_id, owner.created_at FROM agent_instances owner
    LEFT JOIN agent_instance_daily_budget_limits limits ON limits.instance_id = owner.id
    WHERE (sqlc.arg(target_instance_id) != '' AND owner.id = sqlc.arg(target_instance_id))
       OR (sqlc.arg(target_instance_id) = '' AND (limits.token_cap IS NOT NULL OR limits.usd_cap IS NOT NULL))
), owned_sessions(id, profile_id, instance_id) AS (
    SELECT s.id, s.profile_id, s.instance_id FROM sessions s
    JOIN eligible_owners owner ON owner.id = s.instance_id AND owner.profile_id = s.profile_id
    UNION
    SELECT d.id, d.profile_id, d.instance_id FROM deleted_session_budget_lineage d
    JOIN eligible_owners owner ON owner.id = d.instance_id AND owner.profile_id = d.profile_id
    WHERE NOT EXISTS (SELECT 1 FROM sessions s WHERE s.id = d.id)
    UNION
    SELECT child.id, child.profile_id, parent.instance_id
    FROM owned_sessions parent JOIN sessions child ON child.parent_session_id = parent.id
    WHERE child.profile_id = parent.profile_id
      AND COALESCE(NULLIF(child.instance_id, ''), parent.instance_id) = parent.instance_id
      AND child.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
    UNION
    SELECT child.id, child.profile_id, parent.instance_id
    FROM owned_sessions parent JOIN deleted_session_budget_lineage child ON child.parent_session_id = parent.id
    WHERE child.profile_id = parent.profile_id
      AND COALESCE(NULLIF(child.instance_id, ''), parent.instance_id) = parent.instance_id
      AND child.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
      AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.id = child.id)
), owned_roots AS (
    SELECT root.id, root.profile_id, owner.id AS instance_id
    FROM eligible_owners owner
    JOIN sessions root ON root.instance_id = owner.id AND root.profile_id = owner.profile_id
    UNION ALL
    SELECT root.id, root.profile_id, owner.id
    FROM eligible_owners owner
    JOIN deleted_session_budget_lineage root ON root.instance_id = owner.id AND root.profile_id = owner.profile_id
    WHERE NOT EXISTS (SELECT 1 FROM sessions live WHERE live.id = root.id)
), candidates AS (
    SELECT owned.id, owned.profile_id, owned.instance_id, 0 AS ancestry_gap FROM owned_sessions owned
    UNION ALL
    SELECT child.id, child.profile_id, root.instance_id, 1
    FROM owned_roots root
    JOIN sessions child ON child.root_session_id = root.id AND child.profile_id = root.profile_id
    WHERE child.lineage_kind IN ('spawn', 'recovery')
      AND COALESCE(NULLIF(child.instance_id, ''), root.instance_id) = root.instance_id
      AND NOT EXISTS (SELECT 1 FROM owned_sessions known WHERE known.id = child.id)
    UNION ALL
    -- A deleted historical root with no retained edge is ambiguous within its
    -- profile. Spawn can cross workspace boundaries when authorized.
    SELECT child.id, child.profile_id, owner.id, 1
    FROM eligible_owners owner
    JOIN sessions child ON child.profile_id = owner.profile_id
    WHERE child.lineage_kind IN ('spawn', 'recovery')
      AND child.root_session_id IS NOT NULL AND child.root_session_id != ''
      AND COALESCE(NULLIF(child.instance_id, ''), owner.id) = owner.id
      AND NOT EXISTS (SELECT 1 FROM sessions root WHERE root.id = child.root_session_id)
      AND NOT EXISTS (SELECT 1 FROM deleted_session_budget_lineage root WHERE root.id = child.root_session_id)
      AND NOT EXISTS (SELECT 1 FROM owned_sessions known WHERE known.id = child.id)
)
SELECT s.id, s.profile_id,
    CAST(COALESCE(s.workspace_id, '') AS TEXT) AS workspace_id,
    s.agent_name,
    CAST(COALESCE(s.provider, '') AS TEXT) AS provider,
    CAST(COALESCE(s.model, '') AS TEXT) AS model,
    CAST(candidate.instance_id AS TEXT) AS instance_id,
    CAST(candidate.ancestry_gap AS INTEGER) AS ancestry_gap,
    owner.created_at AS instance_created_at
FROM sessions s
JOIN candidates candidate ON candidate.id = s.id AND candidate.profile_id = s.profile_id
JOIN eligible_owners owner ON owner.id = candidate.instance_id
ORDER BY s.id;
