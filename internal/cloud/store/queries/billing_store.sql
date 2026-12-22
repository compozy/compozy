-- SPDX-License-Identifier: FSL-1.1-MIT

-- name: LockStoreTransaction :exec
SELECT pg_advisory_xact_lock(hashtext('store_transaction:' || sqlc.arg(transaction_key)::text));

-- name: StoreAccountState :one
SELECT state FROM accounts WHERE id = $1;

-- name: RevenueCatEventApplied :one
SELECT EXISTS (SELECT 1 FROM revenuecat_events WHERE event_id = $1 AND applied_at IS NOT NULL);

-- name: ApplyRevenueCatEvent :execrows
INSERT INTO revenuecat_events (event_id, account_ref, type, received_at, applied_at)
VALUES (sqlc.arg(event_id), sqlc.narg(account_ref), sqlc.arg(type), sqlc.arg(as_of), sqlc.arg(as_of))
ON CONFLICT (event_id) DO UPDATE SET applied_at = excluded.applied_at
WHERE revenuecat_events.applied_at IS NULL;

-- name: StoreSubscriptionByTransaction :many
SELECT * FROM subscriptions
WHERE source IN ('apple', 'google_play')
  AND store_original_transaction_id IN (sqlc.arg(plain)::text, sqlc.arg(hashed)::text)
ORDER BY (store_original_transaction_id = sqlc.arg(plain)::text) DESC;

-- name: AccountStoreSubscriptions :many
SELECT * FROM subscriptions
WHERE account_id = sqlc.arg(account_id)::text AND source IN ('apple', 'google_play')
ORDER BY id;

-- name: SaveStoreSubscription :execrows
INSERT INTO subscriptions (
    id, account_id, source, status, interval, current_period_end, cancel_at_period_end,
    store_product_id, store_original_transaction_id, store_environment, store_status,
    revenuecat_synced_at, updated_at
) VALUES (
    sqlc.arg(id), sqlc.arg(account_id)::text, sqlc.arg(source), sqlc.arg(status), sqlc.narg(interval),
    sqlc.narg(current_period_end), sqlc.arg(cancel_at_period_end), sqlc.narg(store_product_id),
    sqlc.narg(store_original_transaction_id), sqlc.arg(store_environment), sqlc.arg(store_status),
    sqlc.arg(synced_at), sqlc.arg(as_of)
)
ON CONFLICT (id) DO UPDATE
SET account_id = excluded.account_id, status = excluded.status, interval = excluded.interval,
    current_period_end = excluded.current_period_end, cancel_at_period_end = excluded.cancel_at_period_end,
    store_product_id = excluded.store_product_id,
    store_original_transaction_id = coalesce(excluded.store_original_transaction_id,
        subscriptions.store_original_transaction_id),
    store_environment = excluded.store_environment, store_status = excluded.store_status,
    revenuecat_synced_at = excluded.revenuecat_synced_at, updated_at = excluded.updated_at
WHERE subscriptions.source = excluded.source
  AND subscriptions.source IN ('apple', 'google_play')
  AND (subscriptions.account_id IS NULL OR subscriptions.account_id = excluded.account_id)
  AND (subscriptions.revenuecat_synced_at IS NULL OR subscriptions.revenuecat_synced_at <= excluded.revenuecat_synced_at);

-- name: KeyStoreSubscription :exec
-- Adds the original transaction ID to a live row that has none. It changes no purchase state.
UPDATE subscriptions SET store_original_transaction_id = sqlc.arg(transaction_id)::text, updated_at = sqlc.arg(as_of)
WHERE id = sqlc.arg(id) AND account_id = sqlc.arg(account_id)::text
  AND source IN ('apple', 'google_play') AND store_original_transaction_id IS NULL;

-- name: DeleteStoreTombstone :exec
DELETE FROM subscriptions
WHERE account_id IS NULL AND source IN ('apple', 'google_play') AND store_original_transaction_id = $1;

-- name: TombstoneStoreSubscriptions :many
UPDATE subscriptions
SET account_id = NULL, updated_at = sqlc.arg(as_of),
    store_original_transaction_id = CASE
        WHEN store_original_transaction_id LIKE 'sha256:%' THEN store_original_transaction_id
        ELSE 'sha256:' || encode(sha256(convert_to(store_original_transaction_id, 'UTF8')), 'hex')
    END
WHERE account_id = sqlc.arg(account_id)::text AND source IN ('apple', 'google_play')
  AND store_original_transaction_id IS NOT NULL
RETURNING id;

-- name: DeleteUnkeyedStoreSubscriptions :exec
DELETE FROM subscriptions
WHERE account_id = sqlc.arg(account_id)::text AND source IN ('apple', 'google_play')
  AND store_original_transaction_id IS NULL;

-- name: OpenStorePurchaseIntent :one
SELECT expires_at FROM store_purchase_intents
WHERE account_id = sqlc.arg(account_id) AND expires_at > sqlc.arg(as_of)::timestamptz;

-- name: SaveStorePurchaseIntent :exec
INSERT INTO store_purchase_intents (account_id, created_at, expires_at)
VALUES (sqlc.arg(account_id), sqlc.arg(as_of), sqlc.arg(expires_at))
ON CONFLICT (account_id) DO UPDATE SET created_at = excluded.created_at, expires_at = excluded.expires_at;

-- name: DeleteStorePurchaseIntent :exec
DELETE FROM store_purchase_intents WHERE account_id = $1;

-- name: DeleteExpiredStorePurchaseIntent :exec
DELETE FROM store_purchase_intents
WHERE account_id = sqlc.arg(account_id) AND expires_at <= sqlc.arg(as_of)::timestamptz;

-- name: StoreReconcileAccounts :many
SELECT DISTINCT a.id FROM accounts a
WHERE a.state IN ('active', 'suspended') AND (
    EXISTS (SELECT 1 FROM store_purchase_intents i WHERE i.account_id = a.id)
    OR EXISTS (
        SELECT 1 FROM subscriptions s
        WHERE s.account_id = a.id AND s.source IN ('apple', 'google_play') AND (
            s.revenuecat_synced_at IS NULL OR s.revenuecat_synced_at <= sqlc.arg(cutoff)::timestamptz
            OR (s.store_status IN ('active', 'grace', 'billing_retry', 'cancelled')
                AND s.store_environment = 'sandbox'
                AND (s.status = 'sandbox_blocked') = sqlc.arg(sandbox_entitles)::boolean)
        )
    )
)
ORDER BY a.id;

-- name: LapsedStoreAccounts :many
SELECT DISTINCT a.id FROM accounts a
JOIN subscriptions s ON s.account_id = a.id
WHERE a.state IN ('active', 'suspended') AND s.source IN ('apple', 'google_play')
  AND s.store_status IN ('active', 'grace', 'billing_retry', 'cancelled')
  AND s.current_period_end <= sqlc.arg(as_of)::timestamptz
ORDER BY a.id;

-- name: ExpireLapsedStoreSubscriptions :exec
-- Ends rows whose access end passed. The empty sync time makes the store reconcile fetch them again.
UPDATE subscriptions
SET status = 'expired', store_status = 'expired', cancel_at_period_end = false,
    revenuecat_synced_at = NULL, updated_at = sqlc.arg(as_of)::timestamptz
WHERE account_id = sqlc.arg(account_id)::text AND source IN ('apple', 'google_play')
  AND store_status IN ('active', 'grace', 'billing_retry', 'cancelled')
  AND current_period_end <= sqlc.arg(as_of)::timestamptz;

-- name: InsertBillingJob :execrows
-- A skipped job starts again when its overlap returns. A finished or running job never repeats.
INSERT INTO billing_jobs (id, account_id, kind, key, state, next_attempt_at, created_at)
VALUES (sqlc.arg(id), sqlc.arg(account_id), sqlc.arg(kind), sqlc.arg(key), 'pending', sqlc.arg(as_of), sqlc.arg(as_of))
ON CONFLICT (key) DO UPDATE
SET state = 'pending', attempts = 0, next_attempt_at = excluded.next_attempt_at, last_error = NULL
WHERE billing_jobs.state = 'skipped';

-- name: DueBillingJobs :many
SELECT * FROM billing_jobs
WHERE state NOT IN ('done', 'skipped') AND next_attempt_at <= sqlc.arg(as_of)::timestamptz
ORDER BY next_attempt_at, id
LIMIT sqlc.arg(max_jobs)::int;

-- name: ClaimBillingJob :one
UPDATE billing_jobs SET attempts = attempts + 1, next_attempt_at = sqlc.arg(lease)
WHERE id = sqlc.arg(id) AND state NOT IN ('done', 'skipped')
  AND next_attempt_at <= sqlc.arg(as_of)::timestamptz
RETURNING *;

-- name: LockBillingJob :many
SELECT id FROM billing_jobs WHERE id = sqlc.arg(id) AND state = sqlc.arg(state) FOR UPDATE;

-- name: AdvanceBillingJob :execrows
UPDATE billing_jobs SET state = sqlc.arg(next_state), last_error = NULL
WHERE id = sqlc.arg(id) AND state = sqlc.arg(state);

-- name: RetryBillingJob :exec
UPDATE billing_jobs SET next_attempt_at = sqlc.arg(next_attempt_at), last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id) AND state NOT IN ('done', 'skipped');

-- name: BillingMailContact :one
SELECT email, locale, state FROM accounts WHERE id = $1;
