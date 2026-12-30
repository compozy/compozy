-- name: RecordProposalOutcome :execrows
INSERT OR IGNORE INTO agent_proposal_outcomes(report_id, proposal_index, instance_id, kind, outcome, at)
SELECT sqlc.arg(report_id), sqlc.arg(proposal_index), sqlc.arg(instance_id), sqlc.arg(kind), sqlc.arg(outcome), sqlc.arg(at)
WHERE sqlc.arg(outcome) <> 'seen' OR NOT EXISTS (
 SELECT 1 FROM agent_proposal_outcomes WHERE report_id=sqlc.arg(report_id)
 AND proposal_index=sqlc.arg(proposal_index) AND outcome='seen'
);

-- name: ListProposalOutcomes :many
SELECT * FROM agent_proposal_outcomes WHERE instance_id=? AND at>=?
ORDER BY at, rowid;

-- name: ListProposalKinds :many
SELECT * FROM agent_proposal_kinds WHERE instance_id=? ORDER BY kind;

-- name: SaveProposalKind :exec
INSERT INTO agent_proposal_kinds(instance_id,kind,held_until,released_at,updated_at)
VALUES (?,?,?,?,?) ON CONFLICT(instance_id,kind) DO UPDATE SET
held_until=excluded.held_until,released_at=excluded.released_at,updated_at=excluded.updated_at;

-- name: PruneProposalOutcomes :exec
DELETE FROM agent_proposal_outcomes WHERE instance_id=? AND at<?;

-- name: SweepProposalOutcomes :exec
DELETE FROM agent_proposal_outcomes WHERE at<?;
