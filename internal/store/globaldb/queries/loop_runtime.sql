-- name: ListLoopCatalogAggregates :many
WITH requested_names(loop_name) AS (
  SELECT DISTINCT CAST(value AS TEXT) FROM json_each(sqlc.arg(names_json))
)
SELECT lr.loop_name, COUNT(*) AS runs,
       SUM(CASE WHEN lr.status = 'done' THEN 1 ELSE 0 END) AS succeeded,
       SUM(CASE WHEN lr.status IN ('failed', 'blocked', 'exhausted', 'stalled') THEN 1 ELSE 0 END) AS failed
FROM requested_names AS requested
JOIN loop_runs AS lr INDEXED BY idx_loop_runs_profile_catalog
  ON lr.workspace_id = sqlc.arg(workspace_id) AND lr.loop_name = requested.loop_name
WHERE lr.profile_id = sqlc.arg(profile_id)
 AND lr.created_at >= sqlc.arg(aggregate_after)
GROUP BY lr.loop_name;

-- name: ListLoopCatalogLatestRuns :many
WITH requested_names(loop_name) AS (
  SELECT DISTINCT CAST(value AS TEXT) FROM json_each(sqlc.arg(names_json))
), latest_ids(id) AS (
  SELECT (
    SELECT candidate.id FROM loop_runs AS candidate INDEXED BY idx_loop_runs_profile_catalog
    WHERE candidate.workspace_id = sqlc.arg(workspace_id)
      AND candidate.profile_id = sqlc.arg(profile_id)
      AND candidate.loop_name = requested.loop_name
    ORDER BY candidate.created_at DESC, candidate.id DESC LIMIT 1
  )
  FROM requested_names AS requested
)
SELECT lr.id, lr.loop_name, lr.status, lr.best_generation, lr.best_score, lr.created_at
FROM loop_runs AS lr JOIN latest_ids ON latest_ids.id = lr.id;

-- name: OldestQueuedLoopRunReadyForPromotion :one
SELECT q.id, q.workspace_id, q.loop_name, q.generation
FROM loop_runs q
WHERE q.workspace_id = sqlc.arg(workspace_id)
  AND q.profile_id = sqlc.arg(profile_id)
  AND q.loop_name = sqlc.arg(loop_name)
  AND q.historical = 0
  AND q.status = 'queued'
  AND NOT EXISTS (
    SELECT 1 FROM loop_runs active
    WHERE active.workspace_id = q.workspace_id AND active.profile_id = q.profile_id AND active.loop_name = q.loop_name
      AND active.historical = 0
      AND active.status IN ('running', 'watching', 'needs-approval', 'paused')
  )
  AND NOT EXISTS (
    SELECT 1 FROM loop_runs older
    WHERE older.workspace_id = q.workspace_id AND older.profile_id = q.profile_id AND older.loop_name = q.loop_name
      AND older.historical = 0
      AND older.status = 'queued'
      AND (older.created_at < q.created_at OR (older.created_at = q.created_at AND older.id < q.id))
  )
ORDER BY q.created_at ASC, q.id ASC LIMIT 1;

-- name: ListLoopRunsMissingActiveCoordinator :many
-- The runs of an archived profile stay frozen, because the database refuses new executions for them.
SELECT lr.id, lr.generation
FROM loop_runs lr
WHERE lr.status = 'running'
  AND lr.historical = 0
  AND (CAST(sqlc.arg(profile_id) AS TEXT) = '' OR lr.profile_id = sqlc.arg(profile_id))
  AND EXISTS (SELECT 1 FROM profiles owner WHERE owner.id = lr.profile_id AND owner.state = 'active')
  AND NOT EXISTS (
    SELECT 1 FROM profile_lifecycle_ops op WHERE op.profile_id = lr.profile_id AND op.status <> 'done'
  )
  AND NOT EXISTS (
    SELECT 1 FROM loop_executions tr
    WHERE tr.loop_run_id = lr.id AND tr.kind = 'coordinator'
      AND tr.status IN ('queued', 'claimed', 'starting', 'running')
  )
ORDER BY lr.created_at ASC, lr.id ASC;

-- name: ListQueuedLoopRunsReadyForPromotion :many
SELECT q.id, q.workspace_id, q.loop_name, q.generation
FROM loop_runs q
WHERE q.status = 'queued'
  AND q.historical = 0
  AND (CAST(sqlc.arg(profile_id) AS TEXT) = '' OR q.profile_id = sqlc.arg(profile_id))
  AND EXISTS (SELECT 1 FROM profiles owner WHERE owner.id = q.profile_id AND owner.state = 'active')
  AND NOT EXISTS (
    SELECT 1 FROM profile_lifecycle_ops op WHERE op.profile_id = q.profile_id AND op.status <> 'done'
  )
  AND NOT EXISTS (
    SELECT 1 FROM loop_runs active
    WHERE active.workspace_id = q.workspace_id AND active.profile_id = q.profile_id AND active.loop_name = q.loop_name
      AND active.historical = 0
      AND active.status IN ('running', 'watching', 'needs-approval', 'paused')
  )
  AND NOT EXISTS (
    SELECT 1 FROM loop_runs older
    WHERE older.workspace_id = q.workspace_id AND older.profile_id = q.profile_id AND older.loop_name = q.loop_name
      AND older.historical = 0
      AND older.status = 'queued'
      AND (older.created_at < q.created_at OR (older.created_at = q.created_at AND older.id < q.id))
  )
ORDER BY q.created_at ASC, q.id ASC;

-- name: GetLastCoordinatorExecutionIDForLoopRun :one
SELECT id FROM loop_executions
WHERE loop_run_id = sqlc.arg(loop_run_id) AND kind = 'coordinator'
ORDER BY queued_at DESC, id DESC LIMIT 1;

-- name: GetLastLoopTokenTick :one
SELECT payload_json, at FROM loop_run_events
WHERE loop_run_id = sqlc.arg(loop_run_id) AND kind = sqlc.arg(kind)
ORDER BY seq DESC LIMIT 1;

-- name: AdvanceLoopRunProgress :exec
UPDATE loop_runs
SET last_progress_at = CASE
  WHEN last_progress_at IS NULL OR last_progress_at < sqlc.arg(progress_at) THEN sqlc.arg(progress_at)
  ELSE last_progress_at
END
WHERE id = sqlc.arg(id);

-- name: ListLoopGenerationOutputs :many
SELECT output.generation, output.node_id, output.item_index, output.output_id, output.artifact_name,
       output.status, output.output_ref,
       output.execution_id, output.child_loop_run_id, output.resolved_runtime_json,
       output.attempt, output.next_attempt_at, output.first_scheduled_at, output.epoch,
       COALESCE(run_link.session_id, '') AS session_id
FROM loop_generation_outputs AS output
JOIN loop_runs AS run ON run.id = output.loop_run_id
LEFT JOIN loop_executions AS run_link ON run_link.id = output.execution_id
WHERE output.loop_run_id = sqlc.arg(loop_run_id)
  AND output.generation = sqlc.arg(generation)
  AND run.workspace_id = sqlc.arg(workspace_id)
ORDER BY output.node_id ASC, output.item_index ASC;

-- name: ListLoopRosterOutputs :many
SELECT output.generation, output.node_id, output.item_index, output.output_id, output.artifact_name,
       output.status, output.output_ref,
       output.execution_id, output.child_loop_run_id, output.resolved_runtime_json,
       output.attempt, output.next_attempt_at, output.first_scheduled_at, output.epoch,
       COALESCE(run_link.session_id, '') AS session_id,
       COALESCE(run_link.status, '') AS execution_status,
       COALESCE(run_link.tokens_used, 0) AS execution_tokens_used
FROM loop_generation_outputs AS output
JOIN loop_runs AS run ON run.id = output.loop_run_id
LEFT JOIN loop_executions AS run_link ON run_link.id = output.execution_id
WHERE output.loop_run_id = sqlc.arg(loop_run_id)
  AND run.workspace_id = sqlc.arg(workspace_id)
ORDER BY output.generation ASC, output.node_id ASC, output.item_index ASC;

-- name: ListLoopRosterRouteCauses :many
SELECT event.payload_json, event.at
FROM loop_run_events AS event
JOIN loop_runs AS run ON run.id = event.loop_run_id
WHERE event.loop_run_id = sqlc.arg(loop_run_id)
  AND run.workspace_id = sqlc.arg(workspace_id)
  AND event.kind = 'route_taken'
ORDER BY event.seq ASC;

-- name: ListAvailableLoopOutputRefs :many
SELECT DISTINCT COALESCE(output.output_ref, '') AS output_ref
FROM loop_generation_outputs AS output
JOIN loop_runs AS run ON run.id = output.loop_run_id
JOIN loop_output_blobs AS blob ON blob.output_ref = output.output_ref
WHERE output.loop_run_id = sqlc.arg(loop_run_id)
  AND run.workspace_id = sqlc.arg(workspace_id)
  AND output.output_ref <> '';

-- name: RearmLoopApprovalGate :execrows
UPDATE loop_generation_outputs
SET status = 'pending', output_ref = NULL, execution_id = NULL,
    next_attempt_at = NULL, epoch = epoch + 1
WHERE loop_run_id = sqlc.arg(loop_run_id)
  AND generation = sqlc.arg(generation)
  AND node_id = sqlc.arg(node_id)
  AND item_index = sqlc.arg(item_index)
  AND status = 'succeeded'
  AND epoch = sqlc.arg(expected_epoch);

-- name: RecordLoopGenerationOutputRuntime :execrows
UPDATE loop_generation_outputs
SET resolved_runtime_json = sqlc.arg(resolved_runtime_json)
WHERE loop_generation_outputs.loop_run_id = sqlc.arg(loop_run_id)
  AND loop_generation_outputs.generation = sqlc.arg(target_generation)
  AND loop_generation_outputs.node_id = sqlc.arg(target_node_id)
  AND loop_generation_outputs.item_index = sqlc.arg(target_item_index)
  AND EXISTS (
    SELECT 1 FROM loop_runs
    WHERE loop_runs.id = loop_generation_outputs.loop_run_id
      AND loop_runs.workspace_id = sqlc.arg(workspace_id)
  );

-- name: GetLoopGenerationOutputStatus :one
SELECT output.status FROM loop_generation_outputs AS output
JOIN loop_runs AS run ON run.id = output.loop_run_id
WHERE output.loop_run_id = sqlc.arg(loop_run_id)
  AND output.execution_id = sqlc.arg(execution_id)
  AND run.workspace_id = sqlc.arg(workspace_id)
ORDER BY output.generation DESC LIMIT 1;

-- name: InsertLoopGeneration :exec
INSERT INTO loop_generations (
  loop_run_id, generation, parent_generation, origin, created_at
) VALUES (
  sqlc.arg(loop_run_id), sqlc.arg(generation), sqlc.arg(parent_generation),
  sqlc.arg(origin), sqlc.arg(created_at)
);

-- name: ListLoopGenerations :many
SELECT generation.generation, generation.parent_generation, generation.origin, generation.created_at
FROM loop_generations AS generation
JOIN loop_runs AS run ON run.id = generation.loop_run_id
WHERE generation.loop_run_id = sqlc.arg(loop_run_id)
  AND run.workspace_id = sqlc.arg(workspace_id)
ORDER BY generation.generation ASC;

-- name: InsertLoopGateVerdict :execrows
INSERT INTO loop_gate_verdicts (
  loop_run_id, generation, gate_id, item_index, outcome, score, route_cause_rank,
  blocking_issues_json, criteria_json, decided_at
) VALUES (
  sqlc.arg(loop_run_id), sqlc.arg(generation), sqlc.arg(gate_id), sqlc.arg(item_index), sqlc.arg(outcome),
  sqlc.narg(score), sqlc.narg(route_cause_rank), sqlc.arg(blocking_issues_json),
  sqlc.arg(criteria_json), sqlc.arg(decided_at)
)
ON CONFLICT(loop_run_id, generation, gate_id, item_index) DO UPDATE SET
  outcome = excluded.outcome,
  score = excluded.score,
  route_cause_rank = excluded.route_cause_rank,
  blocking_issues_json = excluded.blocking_issues_json,
  criteria_json = excluded.criteria_json,
  decided_at = excluded.decided_at
WHERE loop_gate_verdicts.outcome = 'awaiting_approval'
  AND excluded.outcome <> 'awaiting_approval';

-- name: ListLoopGateVerdicts :many
SELECT verdict.gate_id, verdict.item_index, verdict.outcome, verdict.score, verdict.route_cause_rank,
       verdict.blocking_issues_json, verdict.criteria_json, verdict.decided_at
FROM loop_gate_verdicts AS verdict
JOIN loop_runs AS run ON run.id = verdict.loop_run_id
WHERE verdict.loop_run_id = sqlc.arg(loop_run_id)
  AND verdict.generation = sqlc.arg(generation)
  AND run.workspace_id = sqlc.arg(workspace_id)
ORDER BY verdict.gate_id ASC, verdict.item_index ASC;

-- name: ListRouteCausingLoopGateVerdicts :many
SELECT verdict.gate_id, verdict.item_index, verdict.outcome, verdict.score, verdict.route_cause_rank,
       verdict.blocking_issues_json, verdict.criteria_json, verdict.decided_at
FROM loop_gate_verdicts AS verdict
JOIN loop_runs AS run ON run.id = verdict.loop_run_id
WHERE verdict.loop_run_id = sqlc.arg(loop_run_id)
  AND verdict.generation = sqlc.arg(generation)
  AND verdict.route_cause_rank IS NOT NULL
  AND run.workspace_id = sqlc.arg(workspace_id)
ORDER BY verdict.route_cause_rank ASC;

-- name: UpdateLoopRunBest :execrows
UPDATE loop_runs
SET best_generation = sqlc.narg(best_generation),
    best_score = sqlc.narg(best_score)
WHERE id = sqlc.arg(loop_run_id)
  AND workspace_id = sqlc.arg(workspace_id);

-- name: GetLoopOutputBlob :one
SELECT payload_json FROM loop_output_blobs WHERE output_ref = sqlc.arg(output_ref);

-- name: GetLoopGenerationOutputPayload :one
SELECT blob.payload_json
FROM loop_generation_outputs AS output
JOIN loop_runs AS run ON run.id = output.loop_run_id
JOIN loop_output_blobs AS blob ON blob.output_ref = sqlc.arg(output_ref)
WHERE output.loop_run_id = sqlc.arg(loop_run_id)
  AND output.generation = sqlc.arg(generation)
  AND output.node_id = sqlc.arg(node_id)
  AND output.item_index = sqlc.arg(item_index)
  AND (
    output.output_ref = sqlc.arg(output_ref)
    OR EXISTS (
      SELECT 1 FROM loop_node_amendments AS amendment
      WHERE amendment.loop_run_id = output.loop_run_id
        AND amendment.generation = output.generation
        AND amendment.node_id = output.node_id
        AND amendment.item_index = output.item_index
        AND amendment.amended_ref = sqlc.arg(output_ref)
    )
  )
  AND run.workspace_id = sqlc.arg(workspace_id);

-- name: SweepOrphanedLoopOutputBlobs :exec
DELETE FROM loop_output_blobs
WHERE NOT EXISTS (
  SELECT 1 FROM loop_generation_outputs
  WHERE loop_generation_outputs.output_ref = loop_output_blobs.output_ref
)
AND NOT EXISTS (
  SELECT 1 FROM (
    SELECT evidence_ref AS output_ref FROM loop_goal_turns
    UNION
    SELECT prompt_ref FROM loop_goal_turns
    UNION
    SELECT evidence_ref FROM loop_goal_judge_attempts
    UNION
    SELECT report_evidence_ref FROM loop_goal_checkpoints
    UNION
    SELECT context_ref FROM loop_requests
    UNION
    SELECT proposed_ref FROM loop_requests
    UNION
    SELECT answered_payload_ref FROM loop_requests
    UNION
    SELECT original_ref FROM loop_node_amendments
    UNION
    SELECT amended_ref FROM loop_node_amendments
  ) AS referenced_outputs
  WHERE referenced_outputs.output_ref = loop_output_blobs.output_ref
);

-- name: ProjectLoopPauseToGoalCheckpoints :exec
UPDATE loop_goal_checkpoints
SET control_actor_kind = CASE WHEN sqlc.arg(requested) = 1 THEN sqlc.arg(actor_kind) ELSE NULL END,
    control_actor_id = CASE WHEN sqlc.arg(requested) = 1 THEN sqlc.arg(actor_id) ELSE NULL END,
    control_requested_at = CASE WHEN sqlc.arg(requested) = 1 THEN sqlc.arg(requested_at) ELSE NULL END,
    updated_at = sqlc.arg(updated_at)
WHERE loop_run_id = sqlc.arg(loop_run_id) AND phase NOT IN ('awaiting_control', 'terminal');

-- name: SetLoopRunPauseState :execrows
UPDATE loop_runs
SET pause_requested = sqlc.arg(requested),
    control_actor_kind = CASE WHEN sqlc.arg(requested) = 1 THEN sqlc.arg(actor_kind) ELSE NULL END,
    control_actor_id = CASE WHEN sqlc.arg(requested) = 1 THEN sqlc.arg(actor_id) ELSE NULL END,
    control_requested_at = CASE WHEN sqlc.arg(requested) = 1 THEN sqlc.arg(requested_at) ELSE NULL END
WHERE workspace_id = sqlc.arg(workspace_id) AND id = sqlc.arg(id)
  AND status = 'running' AND pause_requested = sqlc.arg(expected_pause);

-- name: GetLoopRunPauseState :one
SELECT status, pause_requested, control_actor_kind, control_actor_id
FROM loop_runs WHERE workspace_id = sqlc.arg(workspace_id) AND id = sqlc.arg(id);

-- name: UpsertLoopDefinitionSnapshot :execrows
INSERT INTO loop_definition_snapshots (profile_id,
  workspace_id, definition_digest, definition_version, definition_json, byte_size,
  created_at, last_used_at
) VALUES (sqlc.arg(profile_id),
  sqlc.arg(workspace_id), sqlc.arg(definition_digest), sqlc.arg(definition_version),
  sqlc.arg(definition_json), sqlc.arg(byte_size), sqlc.arg(created_at), sqlc.arg(last_used_at)
)
ON CONFLICT(workspace_id, profile_id, definition_digest) DO UPDATE SET
  last_used_at = excluded.last_used_at
WHERE loop_definition_snapshots.definition_version = excluded.definition_version
  AND loop_definition_snapshots.definition_json = excluded.definition_json
  AND loop_definition_snapshots.byte_size = excluded.byte_size;

-- name: GetLoopDefinitionSnapshot :one
SELECT workspace_id, definition_digest, definition_version, definition_json, byte_size,
       created_at, last_used_at
FROM loop_definition_snapshots
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id = sqlc.arg(workspace_id) AND definition_digest = sqlc.arg(definition_digest);

-- name: ActivateLoopApproval :execrows
UPDATE loop_runs
SET active_gate_id = sqlc.arg(active_gate_id),
    active_human_criteria_json = sqlc.arg(active_human_criteria_json),
    budget_approval_seq = budget_approval_seq + sqlc.arg(budget_delta)
WHERE id = sqlc.arg(id);

-- name: UpsertLoopGateDecision :exec
INSERT INTO loop_gate_decisions (
  workspace_id, loop_run_id, generation, gate_id, criterion_id, decision,
  actor_kind, actor_ref, origin_kind, origin_ref, note, decided_at
) VALUES (
  sqlc.arg(workspace_id), sqlc.arg(loop_run_id), sqlc.arg(generation), sqlc.arg(gate_id),
  sqlc.arg(criterion_id), sqlc.arg(decision), sqlc.arg(actor_kind), sqlc.arg(actor_ref),
  sqlc.arg(origin_kind), sqlc.arg(origin_ref), sqlc.arg(note), sqlc.arg(decided_at)
)
ON CONFLICT(loop_run_id, generation, gate_id, criterion_id) DO UPDATE SET
  decision = excluded.decision, actor_kind = excluded.actor_kind, actor_ref = excluded.actor_ref,
  origin_kind = excluded.origin_kind, origin_ref = excluded.origin_ref,
  note = excluded.note, decided_at = excluded.decided_at;

-- name: ListLoopGateDecisions :many
SELECT criterion_id, decision, actor_kind, actor_ref, origin_kind, origin_ref, note
FROM loop_gate_decisions
WHERE workspace_id = sqlc.arg(workspace_id) AND loop_run_id = sqlc.arg(loop_run_id)
  AND generation = sqlc.arg(generation) AND gate_id = sqlc.arg(gate_id)
ORDER BY criterion_id ASC;

-- name: CompareAndSwapLoopRunStatus :execrows
UPDATE loop_runs
SET status = sqlc.arg(status),
    pause_requested = CASE WHEN sqlc.arg(clear_control_state) THEN 0 ELSE pause_requested END,
    pause_reason = CASE WHEN sqlc.arg(status) != 'paused' THEN NULL ELSE pause_reason END,
    control_actor_kind = CASE WHEN sqlc.arg(clear_control_state) THEN NULL ELSE control_actor_kind END,
    control_actor_id = CASE WHEN sqlc.arg(clear_control_state) THEN NULL ELSE control_actor_id END,
    control_requested_at = CASE WHEN sqlc.arg(clear_control_state) THEN NULL ELSE control_requested_at END,
    active_gate_id = CASE WHEN sqlc.arg(status) != 'needs-approval' THEN '' ELSE active_gate_id END,
    active_human_criteria_json = CASE WHEN sqlc.arg(status) != 'needs-approval' THEN '[]' ELSE active_human_criteria_json END,
    completed_at = NULLIF(CAST(sqlc.arg(completed_at) AS TEXT), '')
WHERE id = sqlc.arg(id) AND status = sqlc.arg(expected_status);
