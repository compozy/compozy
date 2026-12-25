-- SPDX-License-Identifier: FSL-1.1-MIT

-- name: PurgeExpiredEnrollments :exec
DELETE FROM enrollment_tokens WHERE token_sha256 IN (
    SELECT t.token_sha256 FROM enrollment_tokens t WHERE t.expires_at <= $1
    ORDER BY t.expires_at, t.token_sha256 LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeExpiredDeviceGrants :exec
DELETE FROM device_grants WHERE device_code_sha256 IN (
    SELECT g.device_code_sha256 FROM device_grants g
    WHERE g.expires_at <= $1
      AND NOT EXISTS (SELECT 1 FROM enrollment_tokens e WHERE e.device_code_sha256 = g.device_code_sha256)
      AND NOT EXISTS (SELECT 1 FROM cloud_oauth_attempts a WHERE a.device_code_sha256 = g.device_code_sha256)
    ORDER BY g.expires_at, g.device_code_sha256 LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeExpiredWebSessions :exec
DELETE FROM cloud_web_sessions WHERE id_sha256 IN (
    SELECT t.id_sha256 FROM cloud_web_sessions t WHERE t.expires_at <= $1
    ORDER BY t.expires_at, t.id_sha256 LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeExpiredLinkTokens :exec
DELETE FROM link_tokens WHERE token_sha256 IN (
    SELECT t.token_sha256 FROM link_tokens t WHERE t.expires_at <= $1
    ORDER BY t.expires_at, t.token_sha256 LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeExpiredReservations :exec
DELETE FROM slot_reservations WHERE id IN (
    SELECT r.id FROM slot_reservations r WHERE r.expires_at <= $1
      AND NOT EXISTS (SELECT 1 FROM link_tokens t WHERE t.reservation_id = r.id)
    ORDER BY r.expires_at, r.id LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeClosedApprovals :exec
DELETE FROM device_approvals WHERE id IN (
    SELECT id FROM device_approvals WHERE state <> 'pending'
      AND coalesce(decided_at, created_at) <= sqlc.arg(cutoff)::timestamptz
    ORDER BY coalesce(decided_at, created_at), id LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeStripeReceipts :exec
DELETE FROM stripe_events WHERE event_id IN (
    SELECT t.event_id FROM stripe_events t WHERE t.processed_at <= $1
    ORDER BY t.processed_at, t.event_id LIMIT 500 FOR UPDATE SKIP LOCKED
);

-- name: PurgeRevenueCatReceipts :exec
DELETE FROM revenuecat_events WHERE event_id IN (
    SELECT t.event_id FROM revenuecat_events t WHERE t.applied_at <= $1
    ORDER BY t.applied_at, t.event_id LIMIT 500 FOR UPDATE SKIP LOCKED
);
