package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func terminalCommandInsertParams(
	command execution.TerminalCommand,
) (sqlcgen.InsertLoopExecutionTerminalCommandParams, error) {
	record, err := command.Record()
	if err != nil {
		return sqlcgen.InsertLoopExecutionTerminalCommandParams{}, err
	}
	return sqlcgen.InsertLoopExecutionTerminalCommandParams{
		CommandID:            record.CommandID,
		Kind:                 string(record.Kind),
		Phase:                string(record.Phase),
		SourceStatus:         string(record.SourceStatus),
		SourceSessionID:      record.SourceSession,
		SourceClaimTokenHash: record.SourceClaimHash,
		SourceLeaseUntil:     nullableExecTime(record.SourceLeaseUntil),
		IntentJson:           string(record.IntentJSON),
		ActorJson:            string(record.ActorJSON),
		CommandAt:            storepkg.FormatTimestamp(record.CommandAt),
		AdmittedAt:           storepkg.FormatTimestamp(record.AdmittedAt),
		UpdatedAt:            storepkg.FormatTimestamp(record.UpdatedAt),
		ExecutionID:          record.ExecutionID,
		LoopRunID:            record.LoopRunID,
		ProfileID:            record.ProfileID,
		WorkspaceID:          record.WorkspaceID,
	}, nil
}

func terminalCommandFromRowFields(
	commandID, executionID, loopRunID, profileID, workspaceID string,
	kind, phase, sourceStatus, sourceSessionID, sourceClaimTokenHash string,
	sourceLeaseUntil sql.NullString,
	intentJSON, actorJSON, commandAtRaw, admittedAtRaw, updatedAtRaw string,
) (execution.TerminalCommand, error) {
	commandAt, err := storepkg.ParseTimestamp(commandAtRaw)
	if err != nil {
		return execution.TerminalCommand{}, fmt.Errorf("store: parse terminal command timestamp: %w", err)
	}
	admittedAt, err := storepkg.ParseTimestamp(admittedAtRaw)
	if err != nil {
		return execution.TerminalCommand{}, fmt.Errorf("store: parse terminal admission timestamp: %w", err)
	}
	updatedAt, err := storepkg.ParseTimestamp(updatedAtRaw)
	if err != nil {
		return execution.TerminalCommand{}, fmt.Errorf("store: parse terminal command update timestamp: %w", err)
	}
	leaseUntil := time.Time{}
	if sourceLeaseUntil.Valid && strings.TrimSpace(sourceLeaseUntil.String) != "" {
		leaseUntil, err = storepkg.ParseTimestamp(sourceLeaseUntil.String)
		if err != nil {
			return execution.TerminalCommand{}, fmt.Errorf("store: parse terminal command lease fence: %w", err)
		}
	}
	command, err := execution.RestoreTerminalCommand(execution.TerminalCommandRecord{
		CommandID:        commandID,
		ExecutionID:      executionID,
		LoopRunID:        loopRunID,
		ProfileID:        profileID,
		WorkspaceID:      workspaceID,
		Kind:             execution.TerminalCommandKind(kind),
		Phase:            execution.TerminalCommandPhase(phase),
		SourceStatus:     execution.Status(sourceStatus).Normalize(),
		SourceSession:    sourceSessionID,
		SourceClaimHash:  sourceClaimTokenHash,
		SourceLeaseUntil: leaseUntil,
		IntentJSON:       json.RawMessage(intentJSON),
		ActorJSON:        json.RawMessage(actorJSON),
		CommandAt:        commandAt,
		AdmittedAt:       admittedAt,
		UpdatedAt:        updatedAt,
	})
	if err != nil {
		return execution.TerminalCommand{}, fmt.Errorf(
			"store: restore terminal command for execution %q: %w", executionID, err,
		)
	}
	return command, nil
}

// ReserveTerminalCommand admits one exact terminal intent before any external session effect.
func (g *LoopExecutionRepo) ReserveTerminalCommand(
	ctx context.Context,
	command execution.TerminalCommand,
) (execution.TerminalCommand, bool, error) {
	if err := g.checkReady(ctx, "reserve terminal command"); err != nil {
		return execution.TerminalCommand{}, false, err
	}
	params, err := terminalCommandInsertParams(command)
	if err != nil {
		return execution.TerminalCommand{}, false, err
	}
	var authoritative execution.TerminalCommand
	inserted := false
	err = g.withImmediateTransaction(ctx, "reserve terminal command", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		affected, insertErr := queries.InsertLoopExecutionTerminalCommand(ctx, params)
		if insertErr != nil {
			return fmt.Errorf("store: insert terminal command for execution %q: %w", command.ExecutionID(), insertErr)
		}
		if affected == 1 {
			authoritative = command
			inserted = true
			return nil
		}
		row, getErr := queries.GetLoopExecutionTerminalCommandByScope(
			ctx,
			sqlcgen.GetLoopExecutionTerminalCommandByScopeParams{
				ExecutionID: command.ExecutionID(),
				LoopRunID:   command.LoopRunID(),
				ProfileID:   command.ProfileID(),
				WorkspaceID: command.WorkspaceID(),
			},
		)
		if errors.Is(getErr, sql.ErrNoRows) {
			return fmt.Errorf(
				"%w: execution %q changed before terminal command admission",
				execution.ErrInvalidStatusTransition,
				command.ExecutionID(),
			)
		}
		if getErr != nil {
			return fmt.Errorf("store: read terminal command for execution %q: %w", command.ExecutionID(), getErr)
		}
		authoritative, getErr = terminalCommandFromRowFields(
			row.CommandID, row.ExecutionID, row.LoopRunID, row.ProfileID, row.WorkspaceID,
			row.Kind, row.Phase, row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash,
			row.SourceLeaseUntil, row.IntentJson, row.ActorJson, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
		)
		return getErr
	})
	if err != nil {
		return execution.TerminalCommand{}, false, err
	}
	return authoritative, inserted, nil
}

// AdvanceTerminalCommandPhase durably records the external-effect boundary.
func (g *LoopExecutionRepo) AdvanceTerminalCommandPhase(
	ctx context.Context,
	command execution.TerminalCommand,
	next execution.TerminalCommandPhase,
	updatedAt time.Time,
) (execution.TerminalCommand, error) {
	if err := g.checkReady(ctx, "advance terminal command"); err != nil {
		return execution.TerminalCommand{}, err
	}
	if _, err := command.Advance(next, updatedAt); err != nil {
		return execution.TerminalCommand{}, err
	}
	var advanced execution.TerminalCommand
	err := g.withImmediateTransaction(ctx, "advance terminal command", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		affected, updateErr := queries.AdvanceLoopExecutionTerminalCommandPhase(
			ctx,
			sqlcgen.AdvanceLoopExecutionTerminalCommandPhaseParams{
				NextPhase:     string(next),
				UpdatedAt:     storepkg.FormatTimestamp(updatedAt.UTC()),
				CommandID:     command.CommandID(),
				ExecutionID:   command.ExecutionID(),
				LoopRunID:     command.LoopRunID(),
				WorkspaceID:   command.WorkspaceID(),
				ExpectedPhase: string(command.Phase()),
			},
		)
		if updateErr != nil {
			return fmt.Errorf("store: advance terminal command for execution %q: %w", command.ExecutionID(), updateErr)
		}
		if affected != 1 {
			return fmt.Errorf("%w: execution %q", execution.ErrTerminalCommandInProgress, command.ExecutionID())
		}
		row, getErr := queries.GetLoopExecutionTerminalCommandByScope(
			ctx,
			sqlcgen.GetLoopExecutionTerminalCommandByScopeParams{
				ExecutionID: command.ExecutionID(),
				LoopRunID:   command.LoopRunID(),
				ProfileID:   command.ProfileID(),
				WorkspaceID: command.WorkspaceID(),
			},
		)
		if getErr != nil {
			return fmt.Errorf("store: read advanced terminal command for %q: %w", command.ExecutionID(), getErr)
		}
		advanced, getErr = terminalCommandFromRowFields(
			row.CommandID, row.ExecutionID, row.LoopRunID, row.ProfileID, row.WorkspaceID,
			row.Kind, row.Phase, row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash,
			row.SourceLeaseUntil, row.IntentJson, row.ActorJson, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
		)
		return getErr
	})
	if err != nil {
		return execution.TerminalCommand{}, err
	}
	return advanced, nil
}

// ReleaseTerminalCommand removes only the matching receipt while its source fence is still current.
func (g *LoopExecutionRepo) ReleaseTerminalCommand(
	ctx context.Context,
	command execution.TerminalCommand,
) error {
	if err := g.checkReady(ctx, "release terminal command"); err != nil {
		return err
	}
	return g.withImmediateTransaction(ctx, "release terminal command", func(exec globalSQLExecutor) error {
		affected, err := sqlcgen.New(exec).ReleaseLoopExecutionTerminalCommand(
			ctx,
			sqlcgen.ReleaseLoopExecutionTerminalCommandParams{
				CommandID:     command.CommandID(),
				ExecutionID:   command.ExecutionID(),
				LoopRunID:     command.LoopRunID(),
				WorkspaceID:   command.WorkspaceID(),
				ExpectedPhase: string(command.Phase()),
				ProfileID:     command.ProfileID(),
			},
		)
		if err != nil {
			return fmt.Errorf("store: release terminal command for execution %q: %w", command.ExecutionID(), err)
		}
		if affected != 1 {
			return fmt.Errorf("%w: execution %q", execution.ErrTerminalCommandInProgress, command.ExecutionID())
		}
		return nil
	})
}

// ConsumeTerminalCommand deletes the durable receipt and settles the fenced execution atomically.
func (g *LoopExecutionRepo) ConsumeTerminalCommand(
	ctx context.Context,
	command execution.TerminalCommand,
) (execution.TerminalCommandSettlement, error) {
	if err := g.checkReady(ctx, "consume terminal command"); err != nil {
		return execution.TerminalCommandSettlement{}, err
	}
	var settlement execution.TerminalCommandSettlement
	err := g.withImmediateTransaction(ctx, "consume terminal command", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		if _, delErr := queries.ConsumeLoopExecutionTerminalCommand(
			ctx,
			sqlcgen.ConsumeLoopExecutionTerminalCommandParams{
				CommandID:     command.CommandID(),
				ExecutionID:   command.ExecutionID(),
				LoopRunID:     command.LoopRunID(),
				WorkspaceID:   command.WorkspaceID(),
				ExpectedPhase: string(command.Phase()),
				ProfileID:     command.ProfileID(),
			},
		); delErr != nil {
			if errors.Is(delErr, sql.ErrNoRows) {
				return fmt.Errorf("%w: execution %q", execution.ErrTerminalCommandInProgress, command.ExecutionID())
			}
			return fmt.Errorf("store: consume terminal command for execution %q: %w", command.ExecutionID(), delErr)
		}
		updated, settleErr := applyConsumedTerminalCommandWithExecutor(ctx, exec, queries, command)
		if settleErr != nil {
			return settleErr
		}
		settlement = execution.TerminalCommandSettlement{Command: command, Execution: updated}
		return nil
	})
	if err != nil {
		return execution.TerminalCommandSettlement{}, err
	}
	return settlement, nil
}

func applyConsumedTerminalCommandWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	queries *sqlcgen.Queries,
	command execution.TerminalCommand,
) (execution.Execution, error) {
	current, err := getLoopExecutionByIDWithExecutor(ctx, exec, command.ExecutionID())
	if err != nil {
		return execution.Execution{}, err
	}
	params := buildTerminalCommandSettleParams(&current, command)
	affected, err := queries.SettleLoopExecutionByCommand(ctx, params)
	if err != nil {
		return execution.Execution{}, fmt.Errorf(
			"store: settle execution %q from terminal command: %w", current.ID, err,
		)
	}
	if affected == 0 {
		return execution.Execution{}, execution.ErrConflict
	}
	if err := applyTerminalCommandSideEffects(ctx, exec, &current, command); err != nil {
		return execution.Execution{}, err
	}
	return getLoopExecutionByIDWithExecutor(ctx, exec, current.ID)
}

func buildTerminalCommandSettleParams(
	current *execution.Execution,
	command execution.TerminalCommand,
) sqlcgen.SettleLoopExecutionByCommandParams {
	fence := command.Fence()
	params := sqlcgen.SettleLoopExecutionByCommandParams{
		Status:                 string(command.Kind()),
		TokensUsed:             current.TokensUsed,
		EndedAt:                nullableExecTime(command.CommandAt()),
		ID:                     current.ID,
		LoopRunID:              fence.LoopRunID(),
		ProfileID:              fence.ProfileID(),
		WorkspaceID:            fence.WorkspaceID(),
		ExpectedStatus:         string(fence.Status()),
		ExpectedSessionID:      sql.NullString{String: fence.SessionID(), Valid: true},
		ExpectedClaimTokenHash: sql.NullString{String: fence.ClaimTokenHash(), Valid: true},
		ExpectedLeaseUntil:     nullableExecTime(fence.LeaseUntil()),
	}
	switch command.Kind() {
	case execution.TerminalCommandCompleted:
		params.ResultJson = nullableExecRawJSON(normalizeExecJSON(command.ResultPayload()))
	case execution.TerminalCommandFailed:
		if f := command.FailureIntent(); f != nil {
			failure := *f
			if current.Kind == execution.KindCoordinator {
				failure = execution.CanonicalCoordinatorFailure(failure)
			}
			params.Error = nullableExecString(failure.Error)
			params.FailureKind = failureKindFromMetadata(failure.Metadata)
		}
	case execution.TerminalCommandCanceled:
		if ci := command.CancellationIntent(); ci != nil {
			params.Error = nullableExecString(ci.Reason)
		}
	case execution.TerminalCommandNeedsAttention:
		params.Error = nullableExecString(command.Diagnostic())
	}
	return params
}

func applyTerminalCommandSideEffects(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	command execution.TerminalCommand,
) error {
	at := command.CommandAt()
	switch command.Kind() {
	case execution.TerminalCommandCompleted:
		return settleCompletedActionSideEffects(
			ctx, exec, current, normalizeExecJSON(command.ResultPayload()), false, at,
		)
	case execution.TerminalCommandFailed:
		failure := execution.Failure{}
		if f := command.FailureIntent(); f != nil {
			failure = *f
		}
		if current.Kind == execution.KindCoordinator {
			failure = execution.CanonicalCoordinatorFailure(failure)
		}
		return settleFailedExecutionSideEffects(ctx, exec, current, failure, at)
	case execution.TerminalCommandCanceled:
		if err := closeTerminalRunAgentBinding(ctx, exec, current, at); err != nil {
			return err
		}
		_, err := refreshLoopTokensUsedWithExecutor(ctx, exec, current.LoopRunID)
		return err
	case execution.TerminalCommandNeedsAttention:
		if current.IsLoopWorker() {
			if err := projectLoopExecutionAttentionWithExecutor(
				ctx, exec, current, command.Diagnostic(), at,
			); err != nil {
				return err
			}
		}
		if err := closeTerminalRunAgentBinding(ctx, exec, current, at); err != nil {
			return err
		}
		_, err := refreshLoopTokensUsedWithExecutor(ctx, exec, current.LoopRunID)
		return err
	default:
		return nil
	}
}

// ListTerminalCommands lists durable recovery obligations for daemon boot.
func (g *LoopExecutionRepo) ListTerminalCommands(ctx context.Context) ([]execution.TerminalCommand, error) {
	if err := g.checkReady(ctx, "list terminal commands"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListLoopExecutionTerminalCommands(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list terminal commands: %w", err)
	}
	commands := make([]execution.TerminalCommand, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		command, mapErr := terminalCommandFromRowFields(
			row.CommandID, row.ExecutionID, row.LoopRunID, row.ProfileID, row.WorkspaceID,
			row.Kind, row.Phase, row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash,
			row.SourceLeaseUntil, row.IntentJson, row.ActorJson, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
		)
		if mapErr != nil {
			return nil, mapErr
		}
		commands = append(commands, command)
	}
	return commands, nil
}
