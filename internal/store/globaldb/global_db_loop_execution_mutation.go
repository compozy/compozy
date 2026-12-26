package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// WithExecutionMutation runs one fenced execution lifecycle mutation inside BEGIN IMMEDIATE.
func (g *LoopExecutionRepo) WithExecutionMutation(
	ctx context.Context,
	action string,
	run execution.Mutation,
) error {
	if err := g.checkReady(ctx, action); err != nil {
		return err
	}
	if run == nil {
		return fmt.Errorf("%w: execution mutation callback is required", execution.ErrValidation)
	}
	return g.withImmediateTransaction(ctx, action, func(exec globalSQLExecutor) error {
		return run(&txExecutionMutationStore{repo: g, exec: exec})
	})
}

type txExecutionMutationStore struct {
	repo *LoopExecutionRepo
	exec globalSQLExecutor
}

func (s *txExecutionMutationStore) ReadExecutionLease(
	ctx context.Context,
	key execution.Key,
) (execution.Lease, error) {
	return readLoopExecutionLeaseWithExecutor(ctx, s.exec, key)
}

func (s *txExecutionMutationStore) ReserveExecution(
	ctx context.Context,
	reservation execution.Reservation,
) (execution.Reserved, error) {
	reserved, _, err := reserveLoopExecutionWithExecutor(ctx, s.exec, &reservation)
	return reserved, err
}

func (s *txExecutionMutationStore) BindExecutionSession(
	ctx context.Context,
	mutation execution.SessionBindingMutation,
) error {
	previous := mutation.Previous()
	affected, err := sqlcgen.New(s.exec).BindLoopExecutionSession(ctx, sqlcgen.BindLoopExecutionSessionParams{
		SessionID:      nullableExecString(mutation.SessionID()),
		ID:             previous.ExecutionID,
		ClaimTokenHash: nullableExecString(previous.ClaimTokenHash),
	})
	if err != nil {
		return fmt.Errorf("store: bind session to execution %q: %w", previous.ExecutionID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	return nil
}

func (s *txExecutionMutationStore) HeartbeatExecution(
	ctx context.Context,
	mutation execution.HeartbeatMutation,
) error {
	previous := mutation.Previous()
	affected, err := sqlcgen.New(s.exec).HeartbeatLoopExecution(ctx, sqlcgen.HeartbeatLoopExecutionParams{
		HeartbeatAt:    nullableExecTime(mutation.At()),
		LeaseUntil:     nullableExecTime(mutation.LeaseUntil()),
		TokensUsed:     mutation.TokensUsed(),
		ID:             previous.ExecutionID,
		ClaimTokenHash: nullableExecString(previous.ClaimTokenHash),
	})
	if err != nil {
		return fmt.Errorf("store: heartbeat execution %q: %w", previous.ExecutionID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	if !mutation.HasUsage() {
		return nil
	}
	tokensUsed, err := refreshLoopTokensUsedWithExecutor(ctx, s.exec, previous.RunID)
	if err != nil {
		return err
	}
	return appendLoopTokenTickEventWithExecutor(
		ctx,
		s.exec,
		looppkg.RunID(previous.RunID),
		looppkg.WorkspaceID(previous.WorkspaceID),
		previous.ExecutionID,
		tokensUsed,
		false,
		mutation.At(),
	)
}

func (s *txExecutionMutationStore) SettleExecution(
	ctx context.Context,
	mutation *execution.TerminalMutation,
) error {
	return s.repo.settleLoopExecutionWithExecutor(ctx, s.exec, mutation)
}

func (s *txExecutionMutationStore) ClaimExecution(
	ctx context.Context,
	mutation *execution.ClaimMutation,
) error {
	previous := mutation.Previous()
	queries := sqlcgen.New(s.exec)
	eligible, err := queries.CheckLoopExecutionClaimEligibility(ctx, sqlcgen.CheckLoopExecutionClaimEligibilityParams{
		ID:        previous.ExecutionID,
		CellEpoch: sql.NullInt64{Int64: previous.CellEpoch, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("store: check claim eligibility for %q: %w", previous.ExecutionID, err)
	}
	if !eligible {
		return execution.ErrNoClaimableExecution
	}
	if err := checkClaimCapsWithExecutor(ctx, queries, &previous, mutation); err != nil {
		return err
	}
	current, err := getLoopExecutionByIDWithExecutor(ctx, s.exec, previous.ExecutionID)
	if err != nil {
		return err
	}
	if err := checkClaimCriteriaWithExecutor(ctx, queries, &current, mutation.Criteria()); err != nil {
		return err
	}
	affected, err := queries.ClaimLoopExecution(ctx, sqlcgen.ClaimLoopExecutionParams{
		ClaimedByKind:  nullableExecString(string(mutation.Principal().Actor.Kind.Normalize())),
		ClaimedByRef:   nullableExecString(mutation.Principal().Actor.Ref),
		ClaimToken:     nullableExecString(mutation.ClaimToken()),
		ClaimTokenHash: nullableExecString(mutation.ClaimTokenHash()),
		ClaimedAt:      nullableExecTime(mutation.At()),
		HeartbeatAt:    nullableExecTime(mutation.At()),
		LeaseUntil:     nullableExecTime(mutation.LeaseUntil()),
		ID:             previous.ExecutionID,
		CellEpoch:      sql.NullInt64{Int64: previous.CellEpoch, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("store: claim execution %q: %w", previous.ExecutionID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	if current.IsLoopWorker() {
		return appendLoopNodeRunningEventWithExecutor(ctx, s.exec, &current, mutation.At())
	}
	return nil
}

func (s *txExecutionMutationStore) StartExecution(
	ctx context.Context,
	mutation execution.StartMutation,
) error {
	previous := mutation.Previous()
	affected, err := sqlcgen.New(s.exec).StartLoopExecution(ctx, sqlcgen.StartLoopExecutionParams{
		ToStatus:       string(mutation.Status()),
		At:             nullableExecTime(mutation.At()),
		ID:             previous.ExecutionID,
		FromStatus:     string(previous.Status),
		ClaimTokenHash: nullableExecString(previous.ClaimTokenHash),
	})
	if err != nil {
		return fmt.Errorf("store: start execution %q -> %q: %w", previous.ExecutionID, mutation.Status(), err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	return nil
}

func (s *txExecutionMutationStore) ListSessionExecutionLeases(
	ctx context.Context,
	release execution.SessionRelease,
) ([]execution.Lease, error) {
	rows, err := sqlcgen.New(s.exec).ListSessionActiveExecutionLeases(
		ctx,
		sqlcgen.ListSessionActiveExecutionLeasesParams{
			ProfileID:   release.ReadScope.ProfileID,
			WorkspaceID: release.WorkspaceID,
			SessionID:   nullableExecString(release.SessionID),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active leases for session %q: %w", release.SessionID, err)
	}
	leases := make([]execution.Lease, 0, len(rows))
	for i := range rows {
		parsed, mapErr := executionFromActiveLeaseRow(&rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		leases = append(leases, parsed.Lease())
	}
	return leases, nil
}

func (s *txExecutionMutationStore) ReleaseExecution(
	ctx context.Context,
	mutation execution.ReleaseMutation,
) error {
	previous := mutation.Previous()
	affected, err := sqlcgen.New(s.exec).ReleaseLoopExecution(ctx, previous.ExecutionID)
	if err != nil {
		return fmt.Errorf("store: release execution %q: %w", previous.ExecutionID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	return nil
}

func (s *txExecutionMutationStore) RecoverExecutionOnBoot(
	ctx context.Context,
	mutation execution.BootRecoveryMutation,
) (execution.Execution, error) {
	previous := mutation.Previous()
	queries := sqlcgen.New(s.exec)
	var affected int64
	var err error
	switch mutation.Action() {
	case execution.BootRecoveryRequeue:
		affected, err = queries.RecoverBootRequeueExecution(ctx, previous.ExecutionID)
	case execution.BootRecoveryMarkRunning:
		affected, err = queries.RecoverBootMarkRunningExecution(ctx, sqlcgen.RecoverBootMarkRunningExecutionParams{
			StartedAt: nullableExecTime(mutation.StartedAt()),
			ID:        previous.ExecutionID,
		})
	default:
		return execution.Execution{}, fmt.Errorf(
			"%w: unsupported boot recovery action %q", execution.ErrValidation, mutation.Action(),
		)
	}
	if err != nil {
		return execution.Execution{}, fmt.Errorf("store: boot recover execution %q: %w", previous.ExecutionID, err)
	}
	if affected == 0 {
		return execution.Execution{}, execution.ErrConflict
	}
	return getLoopExecutionByIDWithExecutor(ctx, s.exec, previous.ExecutionID)
}

func checkClaimCapsWithExecutor(
	ctx context.Context,
	queries *sqlcgen.Queries,
	previous *execution.Lease,
	mutation *execution.ClaimMutation,
) error {
	nowArg := nullableExecTime(mutation.At())
	if previous.Kind == execution.KindCoordinator {
		count, err := queries.CountActiveCoordinatorExecutionLeases(ctx, nowArg)
		if err != nil {
			return fmt.Errorf("store: count active coordinator execution leases: %w", err)
		}
		// uq_loop_executions_active_coordinator independently enforces one coordinator per run.
		if count >= int64(mutation.CoordinatorConcurrency()) {
			return execution.ErrActiveCoordinatorLease
		}
		// A coordinator plans and settles the work of its run. A project full of workers must not
		// keep it out, because only a coordinator can start or finish what those workers unblock.
		return nil
	}
	wsID := strings.TrimSpace(previous.WorkspaceID)
	if wsID != "" && mutation.WorkspaceActiveRunCap() > 0 {
		count, err := queries.CountActiveWorkspaceExecutionLeases(
			ctx,
			sqlcgen.CountActiveWorkspaceExecutionLeasesParams{
				WorkspaceID: wsID,
				Now:         nowArg,
			},
		)
		if err != nil {
			return fmt.Errorf("store: count active workspace %q leases: %w", wsID, err)
		}
		if int(count) >= mutation.WorkspaceActiveRunCap() {
			return execution.ErrWorkspaceActiveRunCapReached
		}
	}
	return nil
}

func checkClaimCriteriaWithExecutor(
	ctx context.Context,
	queries *sqlcgen.Queries,
	current *execution.Execution,
	criteria hooks.LoopExecutionClaimCriteria,
) error {
	if criteria.PriorityMin > 0 && current.Priority.Rank() < criteria.PriorityMin {
		return execution.ErrNoClaimableExecution
	}
	if len(criteria.RequiredCapabilities) == 0 {
		return nil
	}
	rows, err := queries.ListLoopExecutionCapabilities(ctx, current.ID)
	if err != nil {
		return fmt.Errorf("store: list execution %q capabilities: %w", current.ID, err)
	}
	available := make([]string, 0, len(rows))
	for _, row := range rows {
		available = append(available, row.CapabilityID)
	}
	for _, want := range criteria.RequiredCapabilities {
		if !slices.Contains(available, strings.TrimSpace(want)) {
			return execution.ErrNoClaimableExecution
		}
	}
	return nil
}

func reserveLoopExecutionWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	reservation *execution.Reservation,
) (execution.Reserved, execution.Execution, error) {
	normalized, err := reservation.Normalize()
	if err != nil {
		return execution.Reserved{}, execution.Execution{}, err
	}
	queries := sqlcgen.New(exec)
	if normalized.IdempotencyKey != "" {
		existingID, lookupErr := queries.GetLoopExecutionIdempotency(ctx, sqlcgen.GetLoopExecutionIdempotencyParams{
			IdempotencyKey: normalized.IdempotencyKey,
			OriginKind:     string(normalized.Origin.Kind),
			OriginRef:      normalized.Origin.Ref,
		})
		if lookupErr == nil {
			existing, getErr := getLoopExecutionByIDWithExecutor(ctx, exec, existingID)
			if getErr != nil {
				return execution.Reserved{}, execution.Execution{}, getErr
			}
			return execution.Reserved{Key: existing.Key(), Existing: true}, existing, nil
		}
		if !errors.Is(lookupErr, sql.ErrNoRows) {
			return execution.Reserved{}, execution.Execution{}, fmt.Errorf(
				"store: check execution idempotency: %w", lookupErr,
			)
		}
	}
	metadata, err := mergeExecMetadataFields(normalized.Metadata, normalized.AgentName, normalized.DesignationGroupID)
	if err != nil {
		return execution.Reserved{}, execution.Execution{}, err
	}
	params := buildInsertLoopExecutionParams(&normalized, metadata)
	if err := queries.InsertLoopExecution(ctx, params); err != nil {
		if isSQLiteUniqueConstraint(err) || isSQLitePrimaryKeyConstraint(err) {
			return execution.Reserved{}, execution.Execution{}, fmt.Errorf("%w: %w", execution.ErrConflict, err)
		}
		return execution.Reserved{}, execution.Execution{}, fmt.Errorf(
			"store: insert loop execution %q: %w", normalized.ExecutionID, err,
		)
	}
	if err := insertLoopExecutionAuxRows(ctx, queries, &normalized); err != nil {
		return execution.Reserved{}, execution.Execution{}, err
	}
	inserted, err := getLoopExecutionByIDWithExecutor(ctx, exec, normalized.ExecutionID)
	if err != nil {
		return execution.Reserved{}, execution.Execution{}, err
	}
	return execution.Reserved{Key: inserted.Key(), Existing: false}, inserted, nil
}

func buildInsertLoopExecutionParams(
	normalized *execution.Reservation,
	metadata []byte,
) sqlcgen.InsertLoopExecutionParams {
	var cellEpoch sql.NullInt64
	if normalized.Kind != execution.KindCoordinator {
		cellEpoch = sql.NullInt64{Int64: normalized.CellEpoch, Valid: true}
	}
	return sqlcgen.InsertLoopExecutionParams{
		ID:                   normalized.ExecutionID,
		ProfileID:            normalized.ReadScope.ProfileID,
		WorkspaceID:          normalized.WorkspaceID,
		LoopRunID:            normalized.RunID,
		Kind:                 string(normalized.Kind),
		Generation:           nullableExecInt64(normalized.Generation),
		NodeID:               nullableExecString(normalized.NodeID),
		ItemIndex:            nullableExecInt64(normalized.ItemIndex),
		Attempt:              normalized.Attempt,
		CellEpoch:            cellEpoch,
		GoalControlEpoch:     nullableExecInt64(normalized.GoalControlEpoch),
		Status:               string(execution.StatusQueued),
		RecoveryCount:        0,
		MaxAttempts:          normalized.MaxAttempts,
		PreviousExecutionID:  nullableExecString(normalized.PreviousExecutionID),
		FailureKind:          "",
		WorktreeID:           nullableExecString(normalized.WorktreeID),
		ResolvedWorktreeMode: normalized.ResolvedWorktreeMode,
		ResolvedWorktreeRef:  normalized.ResolvedWorktreeRef,
		OriginKind:           string(normalized.Origin.Kind),
		OriginRef:            normalized.Origin.Ref,
		IdempotencyKey:       nullableExecString(normalized.IdempotencyKey),
		Priority:             string(normalized.Priority),
		MetadataJson:         nullableExecRawJSON(metadata),
		TokensUsed:           0,
		QueuedAt:             store.FormatTimestamp(normalized.QueuedAt.UTC()),
	}
}

func insertLoopExecutionAuxRows(
	ctx context.Context,
	queries *sqlcgen.Queries,
	normalized *execution.Reservation,
) error {
	if normalized.IdempotencyKey != "" {
		if _, err := queries.InsertLoopExecutionIdempotency(ctx, sqlcgen.InsertLoopExecutionIdempotencyParams{
			IdempotencyKey: normalized.IdempotencyKey,
			OriginKind:     string(normalized.Origin.Kind),
			OriginRef:      normalized.Origin.Ref,
			ExecutionID:    normalized.ExecutionID,
			CreatedAt:      store.FormatTimestamp(normalized.QueuedAt.UTC()),
		}); err != nil {
			return fmt.Errorf("store: insert execution idempotency %q: %w", normalized.ExecutionID, err)
		}
	}
	for _, capID := range normalized.RequiredCapabilities {
		if err := queries.InsertLoopExecutionCapability(ctx, sqlcgen.InsertLoopExecutionCapabilityParams{
			ExecutionID:  normalized.ExecutionID,
			Preference:   execCapabilityRequired,
			CapabilityID: capID,
		}); err != nil {
			return fmt.Errorf("store: insert required capability %q: %w", capID, err)
		}
	}
	for _, capID := range normalized.PreferredCapabilities {
		if err := queries.InsertLoopExecutionCapability(ctx, sqlcgen.InsertLoopExecutionCapabilityParams{
			ExecutionID:  normalized.ExecutionID,
			Preference:   execCapabilityPreferred,
			CapabilityID: capID,
		}); err != nil {
			return fmt.Errorf("store: insert preferred capability %q: %w", capID, err)
		}
	}
	return nil
}
