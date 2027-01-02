-- SPDX-License-Identifier: FSL-1.1-MIT

-- name: AgentMove :one
SELECT * FROM agent_owner_generations
WHERE account_id = $1 AND origin_id = $2 AND move_id = $3;

-- name: LatestAgentMove :one
SELECT * FROM agent_owner_generations
WHERE account_id = $1 AND origin_id = $2 ORDER BY generation DESC LIMIT 1;

-- name: AgentOwner :one
SELECT * FROM agent_owner_generations
WHERE account_id = $1 AND origin_id = $2 AND state IN ('confirmed', 'active')
ORDER BY generation DESC LIMIT 1;

-- name: CreateAgentMove :one
INSERT INTO agent_owner_generations (account_id, origin_id, generation, source_computer_id, target_computer_id,
    move_id, token_digest, state, restored_from, source_token_digest)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: RelinkAgentMoveSource :one
UPDATE agent_owner_generations
SET relinked_source_id = sqlc.arg(computer_id)::text
WHERE account_id = sqlc.arg(account_id) AND origin_id = sqlc.arg(origin_id)
    AND generation = sqlc.arg(generation) AND state = 'released'
RETURNING generation;

-- name: DecideAgentMove :one
UPDATE agent_owner_generations
SET state = sqlc.arg(new_state), confirmation_digest = COALESCE(sqlc.narg(digest)::bytea, confirmation_digest)
WHERE account_id = sqlc.arg(account_id) AND origin_id = sqlc.arg(origin_id)
    AND generation = sqlc.arg(generation) AND state = sqlc.arg(old_state)
RETURNING *;

-- name: ReadAgentMoveDecision :one
SELECT m.generation, m.state, m.token_digest, m.confirmation_digest,
    COALESCE((SELECT max(o.generation) FROM agent_owner_generations o
        WHERE o.account_id = m.account_id AND o.origin_id = m.origin_id
            AND o.state IN ('confirmed', 'active')), 1)::bigint AS owner_generation
FROM agent_owner_generations m
WHERE m.account_id = $1 AND m.origin_id = $2 AND m.move_id = $3;
