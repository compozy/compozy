-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
-- Provider calls run outside a transaction. The lease keeps the hosted route changes of one computer in order.
ALTER TABLE tunnels ADD COLUMN provider_lease_until timestamptz;

-- One replica at a time sends an operational email. The delivery row follows the provider answer.
CREATE TABLE cloud_email_claims (
    account_id text NOT NULL REFERENCES accounts ON DELETE CASCADE,
    delivery_key text NOT NULL,
    claimed_until timestamptz NOT NULL,
    PRIMARY KEY (account_id, delivery_key)
);

-- Each registration looks for the other phones that hold its token.
CREATE INDEX push_registrations_token_idx ON push_registrations (platform, token);

-- +goose Down
DROP INDEX push_registrations_token_idx;
DROP TABLE cloud_email_claims;
ALTER TABLE tunnels DROP COLUMN provider_lease_until;
