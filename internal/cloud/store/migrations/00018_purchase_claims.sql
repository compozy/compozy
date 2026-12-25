-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
-- Serialize web checkout and store purchase decisions without a transaction during provider calls.
CREATE TABLE billing_purchase_claims (
    account_id text PRIMARY KEY REFERENCES accounts ON DELETE CASCADE,
    claim_id text NOT NULL,
    expires_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE billing_purchase_claims;
