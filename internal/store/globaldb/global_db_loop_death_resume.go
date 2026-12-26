package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ looppkg.DeadNodeResumer = (*LoopRepo)(nil)

// ResumeDeadNode retires one confirmed-dead worker and reserves exactly one continuation.
func (g *LoopRepo) ResumeDeadNode(
	ctx context.Context,
	request looppkg.DeadNodeResumeRequest,
) (looppkg.DeadNodeResumeResult, error) {
	if err := g.checkReady(ctx, "resume dead Loop node"); err != nil {
		return looppkg.DeadNodeResumeResult{}, err
	}
	if err := request.Validate(); err != nil {
		return looppkg.DeadNodeResumeResult{}, err
	}
	var result looppkg.DeadNodeResumeResult
	err := g.withImmediateTransaction(ctx, "resume dead Loop node", func(exec globalSQLExecutor) error {
		loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, request.RunID)
		if err != nil {
			return err
		}
		if loopRun.WorkspaceID != request.WorkspaceID {
			return fmt.Errorf("%w: %s", looppkg.ErrRunNotFound, request.RunID)
		}
		if replay, found, err := deadNodeResumeReplay(ctx, exec, request); err != nil {
			return err
		} else if found {
			result = replay
			return nil
		}
		prepared, err := prepareDeadNodeResume(ctx, exec, request)
		if err != nil || prepared.noop {
			result.AttentionRequired = prepared.attention
			return err
		}
		if err := retireDeadExecution(ctx, exec, &prepared.current, request); err != nil {
			return err
		}
		continuation, err := reserveDeadNodeContinuation(ctx, exec, request, &prepared)
		if err != nil {
			return err
		}
		if err := applyDeadNodeContinuation(ctx, exec, request, &prepared, &continuation); err != nil {
			return err
		}
		result = looppkg.DeadNodeResumeResult{
			Execution:   continuation,
			Continued:   true,
			IssuedEpoch: prepared.nextEpoch,
		}
		return nil
	})
	if err != nil {
		return looppkg.DeadNodeResumeResult{}, err
	}
	return result, nil
}

type deadNodeResumePreparation struct {
	loopRun   looppkg.Run
	current   execution.Execution
	attempt   int
	nextEpoch int64
	streak    int
	noop      bool
	attention bool
}

func prepareDeadNodeResume(
	ctx context.Context,
	exec globalSQLExecutor,
	request looppkg.DeadNodeResumeRequest,
) (deadNodeResumePreparation, error) {
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, request.RunID)
	if err != nil {
		return deadNodeResumePreparation{}, err
	}
	if loopRun.WorkspaceID != request.WorkspaceID {
		return deadNodeResumePreparation{}, fmt.Errorf("%w: %s", looppkg.ErrRunNotFound, request.RunID)
	}
	if loopRun.Status != looppkg.StatusRunning {
		return deadNodeResumePreparation{loopRun: loopRun, noop: true}, nil
	}
	current, err := getLoopExecutionByIDWithExecutor(ctx, exec, request.ExecutionID)
	if err != nil {
		return deadNodeResumePreparation{}, err
	}
	if current.LoopRunID != string(request.RunID) {
		return deadNodeResumePreparation{}, fmt.Errorf(
			"%w: dead execution belongs to another Loop run", looppkg.ErrTransitionConflict,
		)
	}
	var status string
	var attempt int
	err = exec.QueryRowContext(
		ctx,
		`SELECT status, attempt FROM loop_generation_outputs
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		   AND execution_id = ? AND epoch = ?`,
		request.RunID, request.Generation, request.NodeID,
		request.ItemIndex, request.ExecutionID, request.ExpectedEpoch,
	).Scan(&status, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return deadNodeResumePreparation{loopRun: loopRun, current: current, noop: true}, nil
	}
	if err != nil {
		return deadNodeResumePreparation{}, fmt.Errorf("store: load dead Loop node cell: %w", err)
	}
	if status != loopRunNodeOutputRunning && status != goalGenerationOutputEnqueued &&
		status != loopGenerationOutputAwaitingGoal {
		return deadNodeResumePreparation{loopRun: loopRun, current: current, noop: true}, nil
	}
	var cancelState string
	var paused int64
	var streak int
	err = exec.QueryRowContext(
		ctx,
		`SELECT cancel_state, paused, death_resume_streak FROM loop_node_controls
		 WHERE loop_run_id = ? AND node_id = ?`,
		request.RunID, request.NodeID,
	).Scan(&cancelState, &paused, &streak)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return deadNodeResumePreparation{}, fmt.Errorf("store: load dead Loop node control: %w", err)
	}
	if cancelState != "" || paused != 0 {
		return deadNodeResumePreparation{loopRun: loopRun, current: current, noop: true}, nil
	}
	if streak >= request.DeathStreakLimit {
		if err := flagResumeExhausted(ctx, exec, request); err != nil {
			return deadNodeResumePreparation{}, err
		}
		return deadNodeResumePreparation{loopRun: loopRun, current: current, noop: true, attention: true}, nil
	}
	return deadNodeResumePreparation{
		loopRun:   loopRun,
		current:   current,
		attempt:   attempt,
		nextEpoch: request.ExpectedEpoch + 1,
		streak:    streak + 1,
	}, nil
}

func retireDeadExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	request looppkg.DeadNodeResumeRequest,
) error {
	if current.Status.Terminal() {
		return fmt.Errorf(
			"%w: dead execution %q is already %s", execution.ErrInvalidStatusTransition, current.ID, current.Status,
		)
	}
	affected, err := sqlcgen.New(exec).SettleLoopExecutionByCommand(ctx, sqlcgen.SettleLoopExecutionByCommandParams{
		Status:                 string(execution.StatusFailed),
		Error:                  nullableExecString(request.Cause),
		FailureKind:            "",
		TokensUsed:             current.TokensUsed,
		EndedAt:                nullableExecTime(request.ConfirmedAt.UTC()),
		ID:                     current.ID,
		LoopRunID:              current.LoopRunID,
		ProfileID:              current.ProfileID,
		WorkspaceID:            current.WorkspaceID,
		ExpectedStatus:         string(current.Status),
		ExpectedSessionID:      sql.NullString{String: current.SessionID, Valid: true},
		ExpectedClaimTokenHash: sql.NullString{String: current.ClaimTokenHash, Valid: true},
		ExpectedLeaseUntil:     nullableExecTime(current.LeaseUntil),
	})
	if err != nil {
		return fmt.Errorf("store: retire dead execution %q: %w", current.ID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	return closeTerminalRunAgentBinding(ctx, exec, current, request.ConfirmedAt.UTC())
}

func reserveDeadNodeContinuation(
	ctx context.Context,
	exec globalSQLExecutor,
	request looppkg.DeadNodeResumeRequest,
	prepared *deadNodeResumePreparation,
) (execution.Execution, error) {
	metadata, err := deadNodeContinuationMetadata(request, prepared)
	if err != nil {
		return execution.Execution{}, err
	}
	res := execution.Reservation{
		ReadScope:            actor.ReadScope{ProfileID: prepared.current.ProfileID},
		WorkspaceID:          prepared.current.WorkspaceID,
		RunID:                string(request.RunID),
		ExecutionID:          deadNodeResumeExecutionID(request, prepared.nextEpoch),
		Kind:                 prepared.current.Kind,
		Generation:           new(int64(request.Generation)),
		NodeID:               string(request.NodeID),
		ItemIndex:            new(int64(request.ItemIndex)),
		Attempt:              int64(prepared.attempt + 1),
		CellEpoch:            prepared.nextEpoch,
		GoalControlEpoch:     prepared.current.GoalControlEpoch,
		MaxAttempts:          10,
		Priority:             prepared.current.Priority,
		Origin:               deadNodeResumeOrigin(request),
		IdempotencyKey:       deadNodeResumeKey(request, prepared.nextEpoch),
		PreviousExecutionID:  prepared.current.ID,
		WorktreeID:           prepared.current.WorktreeID,
		ResolvedWorktreeMode: prepared.current.ResolvedWorktreeMode,
		ResolvedWorktreeRef:  prepared.current.ResolvedWorktreeRef,
		DesignationGroupID:   prepared.current.DesignationGroupID,
		AgentName:            prepared.current.AgentName,
		Metadata:             metadata,
		QueuedAt:             request.ConfirmedAt.UTC(),
	}
	reserved, created, err := reserveLoopExecutionWithExecutor(ctx, exec, &res)
	if err == nil && !reserved.Existing {
		trackLoopReservation(exec, &created)
	}
	return created, err
}

func deadNodeContinuationMetadata(
	request looppkg.DeadNodeResumeRequest,
	prepared *deadNodeResumePreparation,
) (json.RawMessage, error) {
	metadata := make(map[string]any)
	if len(prepared.current.Metadata) > 0 {
		if err := json.Unmarshal(prepared.current.Metadata, &metadata); err != nil {
			return nil, fmt.Errorf("store: decode dead node execution metadata: %w", err)
		}
	}
	metadata["generation"] = request.Generation
	metadata["node_id"] = request.NodeID
	metadata["item_index"] = request.ItemIndex
	metadata["attempt"] = prepared.attempt + 1
	metadata["epoch"] = prepared.nextEpoch
	metadata["continuation_kind"] = "death_resume"
	metadata["resume_from_execution_id"] = request.ExecutionID
	metadata["resume_from_session_id"] = request.SourceSessionID
	delete(metadata, "failure")
	if request.Checkpoint == nil {
		delete(metadata, "death_resume_checkpoint")
	} else {
		metadata["death_resume_checkpoint"] = request.Checkpoint
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("store: marshal dead node continuation metadata: %w", err)
	}
	return encoded, nil
}

func applyDeadNodeContinuation(
	ctx context.Context,
	exec globalSQLExecutor,
	request looppkg.DeadNodeResumeRequest,
	prepared *deadNodeResumePreparation,
	continuation *execution.Execution,
) error {
	result, err := exec.ExecContext(
		ctx,
		`UPDATE loop_generation_outputs SET
		 status = 'enqueued', execution_id = ?, attempt = ?, epoch = ?, next_attempt_at = NULL
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		   AND execution_id = ? AND epoch = ?`,
		continuation.ID, prepared.attempt+1, prepared.nextEpoch, request.RunID,
		request.Generation, request.NodeID, request.ItemIndex, request.ExecutionID, request.ExpectedEpoch,
	)
	if err != nil {
		return fmt.Errorf("store: advance dead Loop node cell: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: inspect dead Loop node cell advance: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: dead Loop node cell changed", looppkg.ErrTransitionConflict)
	}
	if _, err := exec.ExecContext(
		ctx,
		`INSERT INTO loop_node_attempts (
		 loop_run_id, generation, node_id, item_index, attempt, failure_class, failure_code,
		 cause, disposition, started_at, ended_at
		) VALUES (?, ?, ?, ?, ?, 'transport', 'confirmed_session_death', ?, 'resumed', ?, ?)`,
		request.RunID, request.Generation, request.NodeID, request.ItemIndex, prepared.attempt,
		request.Cause, request.ConfirmedAt.UTC(), request.ConfirmedAt.UTC(),
	); err != nil {
		return fmt.Errorf("store: append dead Loop node resume ledger: %w", err)
	}
	if _, err := exec.ExecContext(
		ctx,
		`INSERT INTO loop_node_controls (
		 loop_run_id, node_id, death_resume_streak, revision, updated_at
		) VALUES (?, ?, ?, 1, ?)
		ON CONFLICT(loop_run_id, node_id) DO UPDATE SET
		 death_resume_streak = ?,
		 attention_flag = CASE WHEN attention_flag = 'silence' THEN '' ELSE attention_flag END,
		 attention_reason = CASE WHEN attention_flag = 'silence' THEN '' ELSE attention_reason END,
		 revision = revision + 1, updated_at = excluded.updated_at`,
		request.RunID, request.NodeID, prepared.streak, request.ConfirmedAt.UTC(), prepared.streak,
	); err != nil {
		return fmt.Errorf("store: update dead Loop node resume streak: %w", err)
	}
	if err := appendLoopRunEventWithExecutor(
		ctx, exec, request.RunID, request.WorkspaceID, loopRunEventNodeResumed,
		map[string]any{
			loopRunEventPayloadKeyGeneration:  request.Generation,
			loopRunEventPayloadKeyNodeID:      request.NodeID,
			loopRunEventPayloadKeyItemIndex:   request.ItemIndex,
			loopRunEventPayloadKeyExecutionID: continuation.ID,
			loopRunEventPayloadKeyIssuedEpoch: prepared.nextEpoch,
			loopRunEventPayloadKeyCause:       request.Cause,
			loopRunEventPayloadKeyActorKind:   request.Actor.Actor.Kind.Normalize(),
			loopRunEventPayloadKeyActorID:     strings.TrimSpace(request.Actor.Actor.Ref),
		},
		request.ConfirmedAt.UTC(),
	); err != nil {
		return err
	}
	if prepared.streak < request.DeathStreakLimit {
		return nil
	}
	return flagResumeExhausted(ctx, exec, request)
}

func flagResumeExhausted(
	ctx context.Context,
	exec globalSQLExecutor,
	request looppkg.DeadNodeResumeRequest,
) error {
	result, err := exec.ExecContext(
		ctx,
		`INSERT INTO loop_node_controls (
		 loop_run_id, node_id, attention_flag, attention_reason, revision, updated_at
		) VALUES (?, ?, 'resume_exhausted', 'Confirmed death resume limit reached.', 1, ?)
		ON CONFLICT(loop_run_id, node_id) DO UPDATE SET
		 attention_flag = 'resume_exhausted', attention_reason = 'Confirmed death resume limit reached.',
		 revision = revision + 1, updated_at = excluded.updated_at
		WHERE cancel_state = '' AND attention_flag != 'resume_exhausted'`,
		request.RunID, request.NodeID, request.ConfirmedAt.UTC(),
	)
	if err != nil {
		return fmt.Errorf("store: flag dead Loop node resume exhaustion: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return err
	}
	return appendLoopRunEventWithExecutor(
		ctx, exec, request.RunID, request.WorkspaceID, loopRunEventNodeAttentionFlagged,
		map[string]any{
			loopRunEventPayloadKeyGeneration: request.Generation,
			loopRunEventPayloadKeyNodeID:     request.NodeID,
			loopRunEventPayloadKeyItemIndex:  request.ItemIndex,
			loopRunEventPayloadKeyReason:     "resume_exhausted",
		},
		request.ConfirmedAt.UTC(),
	)
}

func deadNodeResumeReplay(
	ctx context.Context,
	exec globalSQLExecutor,
	request looppkg.DeadNodeResumeRequest,
) (looppkg.DeadNodeResumeResult, bool, error) {
	nextEpoch := request.ExpectedEpoch + 1
	origin := deadNodeResumeOrigin(request)
	existingID, err := sqlcgen.New(exec).GetLoopExecutionIdempotency(ctx, sqlcgen.GetLoopExecutionIdempotencyParams{
		IdempotencyKey: deadNodeResumeKey(request, nextEpoch),
		OriginKind:     string(origin.Kind),
		OriginRef:      origin.Ref,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return looppkg.DeadNodeResumeResult{}, false, nil
	}
	if err != nil {
		return looppkg.DeadNodeResumeResult{}, false, fmt.Errorf("store: check dead node resume replay: %w", err)
	}
	replayed, err := getLoopExecutionByIDWithExecutor(ctx, exec, existingID)
	if err != nil {
		return looppkg.DeadNodeResumeResult{}, false, err
	}
	return looppkg.DeadNodeResumeResult{
		Execution:   replayed,
		Continued:   true,
		Replay:      true,
		IssuedEpoch: nextEpoch,
	}, true, nil
}

func deadNodeResumeOrigin(request looppkg.DeadNodeResumeRequest) actor.Origin {
	return actor.Origin{Kind: actor.OriginKindDaemon, Ref: "loop.death-resume:" + string(request.RunID)}
}

func deadNodeResumeKey(request looppkg.DeadNodeResumeRequest, epoch int64) string {
	return fmt.Sprintf(
		"loop.death-resume.%s.%d.%s.%d.%d",
		request.RunID, request.Generation, request.NodeID, request.ItemIndex, epoch,
	)
}

func deadNodeResumeExecutionID(request looppkg.DeadNodeResumeRequest, epoch int64) string {
	digest := sha256.Sum256([]byte(deadNodeResumeKey(request, epoch)))
	return "run.loop.resume." + hex.EncodeToString(digest[:12])
}
