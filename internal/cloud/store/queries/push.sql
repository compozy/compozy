-- SPDX-License-Identifier: FSL-1.1-MIT

-- name: PushRegistrationDevice :one
SELECT device.id, device.account_id, device.kind, (device.revoked_at IS NOT NULL)::boolean AS revoked,
    COALESCE(array_agg(key.jkt ORDER BY key.jkt) FILTER (WHERE key.jkt IS NOT NULL), '{}')::text[] AS jkts
FROM devices AS device
LEFT JOIN device_keys AS key ON key.device_id = device.id AND key.state = 'active'
WHERE device.id = $1
GROUP BY device.id;

-- name: GetPushRegistration :one
SELECT * FROM push_registrations WHERE device_id = $1;

-- name: UpsertPushRegistration :exec
INSERT INTO push_registrations
    (device_id, platform, token, environment, push_attestation, push_kid, needs_you, finished, muted_computers,
     updated_at, notices)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.arg(muted_computers)::text[], sqlc.arg(updated_at), sqlc.arg(notices))
ON CONFLICT (device_id) DO UPDATE SET
    platform = excluded.platform, token = excluded.token, environment = excluded.environment,
    push_attestation = excluded.push_attestation, push_kid = excluded.push_kid, needs_you = excluded.needs_you,
    notices = excluded.notices, finished = excluded.finished, muted_computers = excluded.muted_computers, updated_at = excluded.updated_at;

-- name: DeletePushRegistrationToken :execrows
DELETE FROM push_registrations WHERE device_id = $1 AND token = $2;

-- name: LockPushToken :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(platform)::text || ':' || sqlc.arg(token)::text, 709833));

-- name: OtherPushTokenAccounts :many
SELECT DISTINCT device.account_id
FROM push_registrations AS registration
JOIN devices AS device ON device.id = registration.device_id
WHERE registration.platform = sqlc.arg(platform) AND registration.token = sqlc.arg(token)
    AND registration.device_id <> sqlc.arg(device_id)
ORDER BY device.account_id;

-- name: DeleteOtherPushTokens :many
DELETE FROM push_registrations AS registration
WHERE registration.platform = sqlc.arg(platform) AND registration.token = sqlc.arg(token)
    AND registration.device_id <> sqlc.arg(device_id)
RETURNING (SELECT device.account_id FROM devices AS device WHERE device.id = registration.device_id)::text AS account_id,
    (registration.push_attestation IS NOT NULL)::boolean AS attested;

-- name: AccountPushAttestations :many
SELECT registration.device_id, registration.push_attestation::text AS push_attestation
FROM push_registrations AS registration
JOIN devices AS device ON device.id = registration.device_id
WHERE device.account_id = $1 AND device.revoked_at IS NULL AND registration.push_attestation IS NOT NULL;

-- name: PushRelayDevices :many
SELECT device.id, device.account_id, device.kind, (device.revoked_at IS NOT NULL)::boolean AS revoked,
    (registration.device_id IS NOT NULL)::boolean AS registered,
    COALESCE(registration.needs_you, false)::boolean AS needs_you,
    COALESCE(registration.notices, false)::boolean AS notices,
    COALESCE(registration.finished, false)::boolean AS finished,
    COALESCE(registration.muted_computers, '{}')::text[] AS muted_computers
FROM devices AS device
LEFT JOIN push_registrations AS registration ON registration.device_id = device.id
WHERE device.id = ANY(sqlc.arg(device_ids)::text[]);

-- name: InsertPushOutbox :one
INSERT INTO push_outbox
    (id, event_id, device_id, account_id, computer_id, session_id, request_id, group_key, seq, kind, fallback,
     payload, state, reason, next_attempt_at, created_at, terminal_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, sqlc.narg(payload)::text::jsonb, $12, $13, $14, $15, $16)
ON CONFLICT (event_id, device_id) DO NOTHING
RETURNING state, reason;

-- name: PushOutboxState :one
SELECT state, reason, dispatch_possible FROM push_outbox WHERE event_id = $1 AND device_id = $2;

-- name: NewerPushAlertExists :one
SELECT EXISTS (
    SELECT 1 FROM push_outbox
    WHERE device_id = $1 AND group_key = $2 AND seq > $3
        AND kind IN ('needs_you', 'finished', 'reminder', 'notice')
        AND (kind = 'notice') = sqlc.arg(notice)::boolean
        AND state <> 'dropped'
)::boolean;

-- name: SupersedePushAlerts :execrows
UPDATE push_outbox SET state = 'dropped', reason = 'superseded', payload = NULL, terminal_at = sqlc.arg(now)
WHERE device_id = sqlc.arg(device_id) AND group_key = sqlc.arg(group_key) AND state = 'queued'
    AND kind IN ('needs_you', 'finished', 'reminder', 'notice') AND seq < sqlc.arg(seq)
    AND (kind = 'notice') = sqlc.arg(notice)::boolean;

-- name: ResolvePushAlerts :execrows
UPDATE push_outbox SET state = 'dropped', reason = 'resolved', payload = NULL, terminal_at = sqlc.arg(now)
WHERE computer_id = sqlc.arg(computer_id) AND request_id = sqlc.arg(request_id) AND state = 'queued'
    AND kind = 'needs_you';

-- name: DropDevicePushAlerts :exec
UPDATE push_outbox SET state = 'dropped', reason = sqlc.arg(reason)::text, payload = NULL, terminal_at = sqlc.arg(now)
WHERE device_id = sqlc.arg(device_id) AND state = 'queued';

-- name: DropAccountPushAlerts :exec
UPDATE push_outbox SET state = 'dropped', reason = sqlc.arg(reason)::text, payload = NULL, terminal_at = sqlc.arg(now)
WHERE account_id = sqlc.arg(account_id) AND state = 'queued';

-- name: UpsertPushResolvedMarker :exec
INSERT INTO push_resolved_markers (account_id, computer_id, request_id, expires_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (computer_id, request_id) DO UPDATE SET expires_at = excluded.expires_at;

-- name: PushResolvedMarkerExists :one
SELECT EXISTS (
    SELECT 1 FROM push_resolved_markers WHERE computer_id = $1 AND request_id = $2 AND expires_at > $3
)::boolean;

-- name: ClaimPushOutbox :many
UPDATE push_outbox AS outbox
SET state = 'sending', attempts = outbox.attempts + 1, next_attempt_at = sqlc.arg(lease_until)
FROM (
    SELECT candidate.id FROM push_outbox AS candidate
    WHERE candidate.state IN ('queued', 'sending') AND candidate.next_attempt_at <= sqlc.arg(now)
        AND (candidate.kind <> 'notice' OR NOT EXISTS (
            SELECT 1 FROM push_outbox AS priority
            WHERE priority.device_id = candidate.device_id AND priority.kind = 'needs_you'
                AND (priority.state = 'sending'
                    OR (priority.state = 'queued' AND priority.next_attempt_at <= sqlc.arg(now)))
        ))
    ORDER BY candidate.next_attempt_at, candidate.id
    LIMIT sqlc.arg(batch_size)
    FOR UPDATE OF candidate SKIP LOCKED
) AS due
WHERE outbox.id = due.id
RETURNING outbox.id, outbox.event_id, outbox.device_id, outbox.account_id, outbox.computer_id, outbox.session_id,
    outbox.request_id, outbox.group_key, outbox.seq, outbox.kind, outbox.fallback, outbox.payload, outbox.attempts,
    outbox.created_at;

-- name: PushDeliveryTarget :one
SELECT registration.platform, registration.token, registration.environment, computer.name AS computer_name
FROM push_registrations AS registration
JOIN devices AS device ON device.id = registration.device_id AND device.revoked_at IS NULL
JOIN computers AS computer ON computer.id = sqlc.arg(computer_id) AND computer.account_id = device.account_id
WHERE registration.device_id = sqlc.arg(device_id);

-- name: BeginNoticeDispatch :execrows
UPDATE push_outbox SET dispatch_possible = true
WHERE id = $1 AND attempts = $2 AND kind = 'notice' AND state = 'sending';

-- name: FinishPushOutbox :exec
UPDATE push_outbox SET state = sqlc.arg(state), reason = sqlc.narg(reason), provider_code = sqlc.narg(provider_code),
    payload = NULL, terminal_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state = 'sending';

-- name: RetryPushOutbox :exec
UPDATE push_outbox SET state = 'queued', next_attempt_at = sqlc.arg(next_attempt_at),
    provider_code = sqlc.narg(provider_code)
WHERE id = sqlc.arg(id) AND state = 'sending';

-- name: ExpirePushOutbox :execrows
UPDATE push_outbox SET state = 'dropped',
    reason = CASE WHEN dispatch_possible THEN 'delivery_unknown' ELSE 'expired' END,
    payload = NULL, terminal_at = sqlc.arg(now)
WHERE state IN ('queued', 'sending') AND created_at <= sqlc.arg(cutoff);

-- name: PurgePushOutbox :execrows
DELETE FROM push_outbox
WHERE (kind <> 'notice' AND terminal_at <= sqlc.arg(cutoff))
    OR (kind = 'notice' AND terminal_at <= sqlc.arg(notice_cutoff));

-- name: PurgePushResolvedMarkers :execrows
DELETE FROM push_resolved_markers WHERE expires_at <= $1;

-- name: PushOutcome :many
SELECT outbox.device_id, outbox.state, outbox.reason, outbox.provider_code, outbox.dispatch_possible,
    COALESCE(registration.platform, '')::text AS platform
FROM push_outbox AS outbox
LEFT JOIN push_registrations AS registration ON registration.device_id = outbox.device_id
WHERE outbox.computer_id = $1 AND outbox.event_id = $2
ORDER BY outbox.device_id;

-- name: PushOutboxDepth :one
SELECT count(*)::bigint FROM push_outbox WHERE state IN ('queued', 'sending');
