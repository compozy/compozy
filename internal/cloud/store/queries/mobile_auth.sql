-- SPDX-License-Identifier: FSL-1.1-MIT

-- name: InsertMobileOAuthAttempt :exec
INSERT INTO cloud_oauth_attempts (
    state_sha256, provider, pkce_verifier_enc, nonce_sha256, max_age_zero, created_at, expires_at,
    mobile_redirect_uri, mobile_code_challenge, mobile_purpose, mobile_client_state
) VALUES (
    sqlc.arg(state_sha256), sqlc.arg(provider), sqlc.arg(pkce_verifier_enc), sqlc.arg(nonce_sha256),
    sqlc.arg(max_age_zero), sqlc.arg(created_at), sqlc.arg(expires_at),
    sqlc.arg(mobile_redirect_uri)::text, sqlc.arg(mobile_code_challenge)::text, sqlc.arg(mobile_purpose)::text,
    sqlc.narg(mobile_client_state)
);

-- name: ConsumeMobileOAuthAttempt :one
UPDATE cloud_oauth_attempts SET consumed_at = sqlc.arg(as_of)
WHERE state_sha256 = sqlc.arg(state_sha256) AND provider = sqlc.arg(provider)
  AND mobile_purpose IS NOT NULL AND cookie_sha256 IS NULL
  AND consumed_at IS NULL AND expires_at > sqlc.arg(as_of)
RETURNING state_sha256, provider, pkce_verifier_enc, nonce_sha256, max_age_zero, created_at, expires_at,
    mobile_redirect_uri::text AS mobile_redirect_uri, mobile_code_challenge::text AS mobile_code_challenge,
    mobile_purpose::text AS mobile_purpose, mobile_client_state;

-- name: InsertMobileAuthCode :exec
INSERT INTO mobile_auth_codes (
    code_sha256, account_id, provider, purpose, code_challenge, redirect_uri, fresh_auth, new_account,
    created_at, expires_at
) VALUES (
    sqlc.arg(code_sha256), sqlc.narg(account_id), sqlc.arg(provider), sqlc.arg(purpose), sqlc.arg(code_challenge),
    sqlc.arg(redirect_uri), sqlc.arg(fresh_auth), sqlc.arg(new_account), sqlc.arg(created_at), sqlc.arg(expires_at)
);

-- name: UseMobileAuthCode :one
UPDATE mobile_auth_codes SET used_at = sqlc.arg(as_of), device_id = sqlc.narg(device_id)
WHERE code_sha256 = sqlc.arg(code_sha256) AND used_at IS NULL AND expires_at > sqlc.arg(as_of)
RETURNING account_id, provider, purpose, code_challenge, redirect_uri, fresh_auth, new_account;

-- name: SweepMobileAuthCodes :exec
DELETE FROM mobile_auth_codes WHERE expires_at <= $1;

-- name: SetDeviceFreshAuth :execrows
UPDATE devices SET last_fresh_auth_at = sqlc.arg(as_of)
WHERE id = sqlc.arg(id) AND account_id = sqlc.arg(account_id) AND kind = 'mobile' AND revoked_at IS NULL;

-- name: UpsertReauthEmailCode :exec
INSERT INTO reauth_email_codes (device_id, code_sha256, attempts, created_at, expires_at)
VALUES (sqlc.arg(device_id), sqlc.arg(code_sha256), 0, sqlc.arg(created_at), sqlc.arg(expires_at))
ON CONFLICT (device_id) DO UPDATE SET code_sha256 = excluded.code_sha256, attempts = 0,
    created_at = excluded.created_at, expires_at = excluded.expires_at;

-- name: LockReauthEmailCode :one
SELECT code_sha256, attempts, expires_at FROM reauth_email_codes WHERE device_id = $1 FOR UPDATE;

-- name: CountReauthEmailAttempt :exec
UPDATE reauth_email_codes SET attempts = attempts + 1 WHERE device_id = $1;

-- name: DeleteReauthEmailCode :exec
DELETE FROM reauth_email_codes WHERE device_id = $1;

-- name: SweepReauthEmailCodes :exec
DELETE FROM reauth_email_codes WHERE expires_at <= $1;

-- The identity names the account. The share lock makes a concurrent deletion wait or be seen, so no
-- credential is stored after deletion starts.
-- name: UpsertProviderCredential :execrows
WITH owner AS (
    SELECT i.provider, i.subject, a.id AS account_id
    FROM identities i JOIN accounts a ON a.id = i.account_id
    WHERE i.provider = sqlc.arg(provider) AND i.subject = sqlc.arg(subject) AND a.state <> 'deleting'
    FOR SHARE OF a
)
INSERT INTO provider_credentials (provider, subject, account_id, refresh_token_enc, created_at)
SELECT owner.provider, owner.subject, owner.account_id, sqlc.arg(refresh_token_enc)::bytea,
    sqlc.arg(created_at)::timestamptz
FROM owner
ON CONFLICT (provider, subject) DO UPDATE SET account_id = excluded.account_id,
    refresh_token_enc = excluded.refresh_token_enc, created_at = excluded.created_at, unreadable_since = NULL;

-- name: AccountProviderCredentials :many
SELECT provider, subject, refresh_token_enc FROM provider_credentials
WHERE account_id = $1 ORDER BY provider, subject;

-- name: MarkProviderCredentialUnreadable :one
-- Keeps the time of the first attempt that could not open the credential.
UPDATE provider_credentials SET unreadable_since = coalesce(unreadable_since, sqlc.arg(as_of)::timestamptz)
WHERE provider = sqlc.arg(provider) AND subject = sqlc.arg(subject) AND account_id = sqlc.arg(account_id)
RETURNING unreadable_since;

-- name: DeleteProviderCredential :exec
DELETE FROM provider_credentials WHERE provider = $1 AND subject = $2 AND account_id = $3;

-- name: DeleteDevicePushRegistration :exec
DELETE FROM push_registrations WHERE device_id = $1;

-- name: DeleteAccountPushRegistrations :exec
DELETE FROM push_registrations p USING devices d WHERE p.device_id = d.id AND d.account_id = $1;

-- name: ReportComputerControl :one
UPDATE computers c SET reported_version = sqlc.narg(reported_version), capabilities = sqlc.arg(capabilities)::text[]
FROM computers previous
WHERE c.id = sqlc.arg(id) AND c.account_id = sqlc.arg(account_id) AND previous.id = c.id
RETURNING previous.capabilities AS previous_capabilities;
