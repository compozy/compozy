-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
-- Keep computer IDs after unlink. An old move token must still detect a newer owner.
CREATE TABLE agent_owner_generations (
    account_id text NOT NULL REFERENCES accounts ON DELETE CASCADE,
    origin_id text NOT NULL,
    generation bigint NOT NULL CHECK (generation > 1),
    source_computer_id text NOT NULL,
    source_token_digest bytea CHECK (octet_length(source_token_digest) = 32),
    relinked_source_id text,
    target_computer_id text NOT NULL,
    move_id text NOT NULL,
    token_digest bytea NOT NULL CHECK (octet_length(token_digest) = 32),
    state text NOT NULL CHECK (state IN ('reserved', 'confirmed', 'active', 'released')),
    confirmation_digest bytea CHECK (octet_length(confirmation_digest) = 32),
    restored_from text,
    PRIMARY KEY (account_id, origin_id, generation),
    UNIQUE (account_id, origin_id, move_id),
    CHECK (relinked_source_id IS NULL OR (state = 'released' AND source_token_digest IS NOT NULL)),
    CHECK ((state IN ('confirmed', 'active')) = (confirmation_digest IS NOT NULL OR restored_from IS NOT NULL)),
    CHECK (restored_from IS NULL OR (state = 'active' AND confirmation_digest IS NULL))
);
CREATE UNIQUE INDEX agent_owner_reservation ON agent_owner_generations (account_id, origin_id)
    WHERE state = 'reserved';
CREATE INDEX agent_current_owner ON agent_owner_generations (account_id, origin_id, generation DESC)
    WHERE state IN ('confirmed', 'active');

-- +goose Down
-- Even a released row prevents reuse of a generation.
ALTER TABLE agent_owner_generations ADD CONSTRAINT agent_owner_empty CHECK (false);
DROP TABLE agent_owner_generations;
