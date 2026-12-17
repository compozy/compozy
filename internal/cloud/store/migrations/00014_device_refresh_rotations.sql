-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
-- A legacy writer can change the successor without updating this row.
-- The recovery query must match the current successor as well as the session.
CREATE TABLE device_refresh_rotations (
    session_id text PRIMARY KEY REFERENCES device_sessions (id) ON DELETE CASCADE,
    successor_sha256 bytea NOT NULL CHECK (octet_length(successor_sha256) = 32),
    operation_sha256 bytea NOT NULL CHECK (octet_length(operation_sha256) = 32),
    security_epoch bigint NOT NULL CHECK (security_epoch > 0)
);

-- +goose Down
DROP TABLE device_refresh_rotations;
