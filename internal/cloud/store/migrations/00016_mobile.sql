-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
-- The mobile app adds Sign in with Apple, the mobile device kind, store subscription sources,
-- mobile PKCE codes, fresh re-authentication, push delivery, and store billing state.

-- Provider CHECK swaps keep the released constraint names.
ALTER TABLE accounts DROP CONSTRAINT accounts_first_sign_in_provider_check,
    ADD CONSTRAINT accounts_first_sign_in_provider_check
        CHECK (first_sign_in_provider IN ('google', 'github', 'apple'));
ALTER TABLE identities DROP CONSTRAINT identities_provider_check,
    ADD CONSTRAINT identities_provider_check CHECK (provider IN ('google', 'github', 'apple'));
ALTER TABLE device_grants DROP CONSTRAINT device_grants_provider_check,
    ADD CONSTRAINT device_grants_provider_check CHECK (provider IN ('google', 'github', 'apple'));
ALTER TABLE enrollment_tokens DROP CONSTRAINT enrollment_tokens_provider_check,
    ADD CONSTRAINT enrollment_tokens_provider_check CHECK (provider IN ('google', 'github', 'apple'));
ALTER TABLE device_sessions DROP CONSTRAINT device_sessions_provider_check,
    ADD CONSTRAINT device_sessions_provider_check CHECK (provider IN ('google', 'github', 'apple'));

-- An OAuth attempt has exactly one request shape: browser, desktop activation, or mobile.
-- Mobile attempts carry no cookie. The state hash and the PKCE challenge bind them.
ALTER TABLE cloud_oauth_attempts
    ADD COLUMN mobile_redirect_uri text,
    ADD COLUMN mobile_code_challenge text,
    ADD COLUMN mobile_purpose text CHECK (mobile_purpose IN ('enroll', 'reauth')),
    ADD COLUMN mobile_client_state text CHECK (octet_length(mobile_client_state) <= 512),
    ALTER COLUMN cookie_sha256 DROP NOT NULL,
    DROP CONSTRAINT cloud_oauth_attempts_provider_check,
    ADD CONSTRAINT cloud_oauth_attempts_provider_check CHECK (provider IN ('google', 'github', 'apple')),
    DROP CONSTRAINT cloud_oauth_attempts_check,
    ADD CONSTRAINT cloud_oauth_attempts_check CHECK (
        (
            device_code_sha256 IS NULL AND browser_request IS NOT NULL AND cookie_sha256 IS NOT NULL
            AND mobile_redirect_uri IS NULL AND mobile_code_challenge IS NULL AND mobile_purpose IS NULL
        ) OR (
            device_code_sha256 IS NOT NULL AND browser_request IS NULL AND cookie_sha256 IS NOT NULL
            AND mobile_redirect_uri IS NULL AND mobile_code_challenge IS NULL AND mobile_purpose IS NULL
        ) OR (
            device_code_sha256 IS NULL AND browser_request IS NULL AND cookie_sha256 IS NULL
            AND mobile_redirect_uri IS NOT NULL AND mobile_code_challenge IS NOT NULL
            AND mobile_purpose IS NOT NULL
        )
    );

-- Devices gain the mobile kind and phone labels. Only a server-verified re-auth sets the fresh time.
ALTER TABLE devices
    ADD COLUMN platform text CHECK (platform IN ('ios', 'android')),
    ADD COLUMN model text,
    ADD COLUMN last_fresh_auth_at timestamptz,
    DROP CONSTRAINT devices_kind_check,
    ADD CONSTRAINT devices_kind_check CHECK (kind IN ('desktop', 'cli', 'browser', 'mobile'));

-- A deletion job runs the store and provider cleanup once. A job that was already past the
-- tunnels step at upgrade runs it before finalization.
ALTER TABLE account_deletion_jobs ADD COLUMN store_cleanup_done boolean NOT NULL DEFAULT false;

-- The computer reports its version and capabilities on every control link connect.
ALTER TABLE computers
    ADD COLUMN reported_version text,
    ADD COLUMN capabilities text[] NOT NULL DEFAULT '{}';

-- Store subscriptions. A store row outlives its account as an orphan tombstone.
ALTER TABLE subscriptions
    ADD COLUMN store_product_id text,
    ADD COLUMN store_original_transaction_id text,
    ADD COLUMN store_environment text CHECK (store_environment IN ('production', 'sandbox')),
    ADD COLUMN store_status text CHECK (
        store_status IN ('active', 'grace', 'billing_retry', 'cancelled', 'expired', 'paused', 'refunded')
    ),
    ADD COLUMN revenuecat_synced_at timestamptz,
    DROP CONSTRAINT subscriptions_source_check,
    ADD CONSTRAINT subscriptions_source_check
        CHECK (source IN ('stripe', 'complimentary', 'apple', 'google_play')),
    ALTER COLUMN account_id DROP NOT NULL,
    DROP CONSTRAINT subscriptions_account_id_fkey,
    ADD CONSTRAINT subscriptions_account_id_fkey
        FOREIGN KEY (account_id) REFERENCES accounts ON DELETE SET NULL,
    ADD CONSTRAINT subscriptions_orphan_store_check
        CHECK (account_id IS NOT NULL OR source IN ('apple', 'google_play'));
CREATE UNIQUE INDEX subscriptions_store_transaction_idx
    ON subscriptions (store_original_transaction_id) WHERE store_original_transaction_id IS NOT NULL;

-- Stripe and complimentary rows keep the released cascade. Store rows become tombstones.
-- +goose StatementBegin
CREATE FUNCTION delete_account_owned_subscriptions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM subscriptions WHERE account_id = OLD.id AND source IN ('stripe', 'complimentary');
    RETURN OLD;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER accounts_delete_owned_subscriptions BEFORE DELETE ON accounts
    FOR EACH ROW EXECUTE FUNCTION delete_account_owned_subscriptions();

-- One-time PKCE codes for the mobile app (2-minute TTL, single use).
CREATE TABLE mobile_auth_codes (
    code_sha256 bytea PRIMARY KEY CHECK (octet_length(code_sha256) = 32),
    account_id text REFERENCES accounts ON DELETE CASCADE,
    provider text NOT NULL CHECK (provider IN ('google', 'github', 'apple')),
    purpose text NOT NULL CHECK (purpose IN ('enroll', 'reauth')),
    device_id text REFERENCES devices ON DELETE CASCADE,
    code_challenge text NOT NULL,
    redirect_uri text NOT NULL,
    fresh_auth boolean NOT NULL DEFAULT false,
    new_account boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    -- A reauth code can name an identity of no account. Its redeem returns reauth_account_mismatch.
    CHECK (purpose = 'reauth' OR account_id IS NOT NULL),
    CHECK (purpose = 'reauth' OR NOT fresh_auth)
);
CREATE INDEX mobile_auth_codes_expiry_idx ON mobile_auth_codes (expires_at);

-- GitHub re-authentication carries its fresh-login proof in a code sent to the account email.
CREATE TABLE reauth_email_codes (
    device_id text PRIMARY KEY REFERENCES devices ON DELETE CASCADE,
    code_sha256 bytea NOT NULL CHECK (octet_length(code_sha256) = 32),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX reauth_email_codes_expiry_idx ON reauth_email_codes (expires_at);

-- Provider refresh tokens for revocation at deletion. No FK, so a row outlives identity removal.
CREATE TABLE provider_credentials (
    provider text NOT NULL CHECK (provider IN ('google', 'github', 'apple')),
    subject text NOT NULL,
    account_id text NOT NULL,
    refresh_token_enc bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- The first time the account deletion could not open the credential.
    unreadable_since timestamptz,
    PRIMARY KEY (provider, subject)
);
CREATE INDEX provider_credentials_account_idx ON provider_credentials (account_id);

-- Durable RevenueCat event receipts. A repeat is a no-op only when applied_at is set.
CREATE TABLE revenuecat_events (
    event_id text PRIMARY KEY,
    account_ref text,
    type text NOT NULL,
    received_at timestamptz NOT NULL,
    applied_at timestamptz
);

-- Idempotent billing side effects, retried until done.
CREATE TABLE billing_jobs (
    id text PRIMARY KEY,
    account_id text,
    kind text NOT NULL CHECK (kind IN ('stripe_overlap_cancel', 'store_overlap_notice', 'orphan_notice')),
    key text NOT NULL UNIQUE,
    state text NOT NULL DEFAULT 'pending',
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX billing_jobs_due_idx ON billing_jobs (state, next_attempt_at);

CREATE TABLE store_purchase_intents (
    account_id text PRIMARY KEY REFERENCES accounts ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);

-- One push registration per phone. Preferences and tokens never change the security epoch.
CREATE TABLE push_registrations (
    device_id text PRIMARY KEY REFERENCES devices ON DELETE CASCADE,
    platform text NOT NULL CHECK (platform IN ('apns', 'fcm')),
    token text NOT NULL,
    environment text NOT NULL CHECK (environment IN ('production', 'sandbox')),
    push_attestation text,
    push_kid text,
    needs_you boolean NOT NULL DEFAULT true,
    finished boolean NOT NULL DEFAULT false,
    muted_computers text[] NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The relay outbox. The payload is cleared at a terminal state and rows go 24 h later.
CREATE TABLE push_outbox (
    id text PRIMARY KEY,
    event_id text NOT NULL,
    device_id text NOT NULL REFERENCES devices ON DELETE CASCADE,
    account_id text NOT NULL REFERENCES accounts ON DELETE CASCADE,
    computer_id text NOT NULL REFERENCES computers ON DELETE CASCADE,
    session_id text NOT NULL,
    request_id text,
    group_key text NOT NULL,
    seq bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('needs_you', 'finished', 'resolved', 'test')),
    fallback text CHECK (fallback IN ('named', 'anonymous')),
    payload jsonb,
    state text NOT NULL
        CHECK (state IN ('queued', 'sending', 'provider_accepted', 'provider_rejected', 'dropped')),
    reason text,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    provider_code text,
    created_at timestamptz NOT NULL DEFAULT now(),
    terminal_at timestamptz,
    UNIQUE (event_id, device_id)
);
CREATE INDEX push_outbox_due_idx ON push_outbox (state, next_attempt_at);
CREATE INDEX push_outbox_group_idx ON push_outbox (device_id, group_key) WHERE state = 'queued';
CREATE INDEX push_outbox_request_idx ON push_outbox (computer_id, request_id) WHERE request_id IS NOT NULL;
CREATE INDEX push_outbox_terminal_idx ON push_outbox (terminal_at) WHERE terminal_at IS NOT NULL;

-- A resolved request drops a late alert of the same request for 10 minutes.
CREATE TABLE push_resolved_markers (
    account_id text NOT NULL,
    computer_id text NOT NULL REFERENCES computers ON DELETE CASCADE,
    request_id text NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (computer_id, request_id)
);
CREATE INDEX push_resolved_markers_expiry_idx ON push_resolved_markers (expires_at);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM accounts WHERE first_sign_in_provider = 'apple')
        OR EXISTS (SELECT 1 FROM identities WHERE provider = 'apple')
        OR EXISTS (SELECT 1 FROM device_grants WHERE provider = 'apple')
        OR EXISTS (SELECT 1 FROM enrollment_tokens WHERE provider = 'apple')
        OR EXISTS (SELECT 1 FROM device_sessions WHERE provider = 'apple')
        OR EXISTS (SELECT 1 FROM cloud_oauth_attempts WHERE provider = 'apple' OR mobile_purpose IS NOT NULL)
        OR EXISTS (SELECT 1 FROM devices WHERE kind = 'mobile')
        OR EXISTS (SELECT 1 FROM subscriptions WHERE source IN ('apple', 'google_play') OR account_id IS NULL)
    THEN
        RAISE EXCEPTION 'cannot downgrade the mobile schema while mobile, Apple, or store rows exist'
            USING ERRCODE = '55000';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TABLE push_resolved_markers, push_outbox, push_registrations, store_purchase_intents, billing_jobs,
    revenuecat_events, provider_credentials, reauth_email_codes, mobile_auth_codes;

DROP TRIGGER accounts_delete_owned_subscriptions ON accounts;
DROP FUNCTION delete_account_owned_subscriptions();

DROP INDEX subscriptions_store_transaction_idx;
ALTER TABLE subscriptions
    DROP CONSTRAINT subscriptions_orphan_store_check,
    DROP CONSTRAINT subscriptions_account_id_fkey,
    ADD CONSTRAINT subscriptions_account_id_fkey
        FOREIGN KEY (account_id) REFERENCES accounts ON DELETE CASCADE,
    ALTER COLUMN account_id SET NOT NULL,
    DROP CONSTRAINT subscriptions_source_check,
    ADD CONSTRAINT subscriptions_source_check CHECK (source IN ('stripe', 'complimentary')),
    DROP COLUMN revenuecat_synced_at,
    DROP COLUMN store_status,
    DROP COLUMN store_environment,
    DROP COLUMN store_original_transaction_id,
    DROP COLUMN store_product_id;

ALTER TABLE computers DROP COLUMN capabilities, DROP COLUMN reported_version;

ALTER TABLE account_deletion_jobs DROP COLUMN store_cleanup_done;

ALTER TABLE devices
    DROP CONSTRAINT devices_kind_check,
    ADD CONSTRAINT devices_kind_check CHECK (kind IN ('desktop', 'cli', 'browser')),
    DROP COLUMN last_fresh_auth_at,
    DROP COLUMN model,
    DROP COLUMN platform;

ALTER TABLE cloud_oauth_attempts
    DROP CONSTRAINT cloud_oauth_attempts_check,
    ADD CONSTRAINT cloud_oauth_attempts_check CHECK ((device_code_sha256 IS NULL) <> (browser_request IS NULL)),
    DROP CONSTRAINT cloud_oauth_attempts_provider_check,
    ADD CONSTRAINT cloud_oauth_attempts_provider_check CHECK (provider IN ('google', 'github')),
    ALTER COLUMN cookie_sha256 SET NOT NULL,
    DROP COLUMN mobile_client_state,
    DROP COLUMN mobile_purpose,
    DROP COLUMN mobile_code_challenge,
    DROP COLUMN mobile_redirect_uri;

ALTER TABLE device_sessions DROP CONSTRAINT device_sessions_provider_check,
    ADD CONSTRAINT device_sessions_provider_check CHECK (provider IN ('google', 'github'));
ALTER TABLE enrollment_tokens DROP CONSTRAINT enrollment_tokens_provider_check,
    ADD CONSTRAINT enrollment_tokens_provider_check CHECK (provider IN ('google', 'github'));
ALTER TABLE device_grants DROP CONSTRAINT device_grants_provider_check,
    ADD CONSTRAINT device_grants_provider_check CHECK (provider IN ('google', 'github'));
ALTER TABLE identities DROP CONSTRAINT identities_provider_check,
    ADD CONSTRAINT identities_provider_check CHECK (provider IN ('google', 'github'));
ALTER TABLE accounts DROP CONSTRAINT accounts_first_sign_in_provider_check,
    ADD CONSTRAINT accounts_first_sign_in_provider_check CHECK (first_sign_in_provider IN ('google', 'github'));
