package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

var _ toolspkg.HeldApprovalStore = (*ApprovalPendingRepo)(nil)

func (g *ApprovalPendingRepo) CreateApproval(
	ctx context.Context,
	approvalID string,
	request toolspkg.ApprovalRequest,
	requestedAt time.Time,
) (toolspkg.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "create pending tool approval"); err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	editable, err := json.Marshal(append([]toolspkg.EditableField{}, request.EditableInput...))
	if err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	if request.Origin.Held() && (request.InputDigest == "" || request.RequestDigest == "") {
		digest, err := toolspkg.HeldInputDigest(request.Args)
		if err != nil {
			return toolspkg.ApprovalStatus{}, err
		}
		request.InputDigest = cmp.Or(request.InputDigest, digest)
		request.RequestDigest = cmp.Or(request.RequestDigest, digest)
	}
	var predecessor string
	targetJSON := request.Target.Payload
	if len(targetJSON) == 0 {
		targetJSON = json.RawMessage(`{}`)
	}
	row, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.CreatePendingToolApproval",
		func(ctx context.Context, queries *sqlcgen.Queries) (sqlcgen.ToolApprovalPending, error) {
			if request.Origin.Held() {
				match, found, err := matchHeldApproval(ctx, queries, request, requestedAt)
				if err != nil || found {
					return match, err
				}
				predecessor = match.ApprovalID
			}
			inserted, err := queries.CreatePendingToolApproval(ctx, sqlcgen.CreatePendingToolApprovalParams{
				SessionID: nullableApprovalString(
					request.SessionID,
				),
				InstanceID:    nullableApprovalString(request.InstanceID),
				ExecutorKey:   request.ExecutorKey,
				RequestDigest: request.RequestDigest,
				InputDigest:   request.InputDigest,
				EditableJson:  string(editable),
				ProfileID:     request.ProfileID,
				ApprovalID:    approvalID,
				WorkspaceID:   nullableApprovalString(request.WorkspaceID),
				InvocationID:  request.InvocationID,
				TargetKind:    string(request.Target.Kind),
				ToolID:        nullableApprovalString(string(request.Target.ToolID)),
				TargetJson: string(
					targetJSON,
				),
				Origin:      string(cmp.Or(request.Origin, toolspkg.ApprovalOriginPalette)),
				CommandID:   nullableApprovalString(request.CommandID),
				ArgsJson:    string(request.Args),
				RequestedAt: requestedAt.UnixMilli(),
				ExpiresAt:   request.ExpiresAt.UnixMilli(),
			})
			if err != nil || request.Origin != toolspkg.ApprovalOriginProviderRequest {
				return inserted, err
			}
			// A child stop can commit between the live permission check and this insert.
			if err := settleEndedProviderApprovals(ctx, queries, request.SessionID, requestedAt); err != nil {
				return inserted, err
			}
			return queries.GetPendingToolApproval(ctx, approvalID)
		},
	)
	if err != nil {
		return toolspkg.ApprovalStatus{}, fmt.Errorf("store: create pending tool approval %q: %w", approvalID, err)
	}
	status, err := toolApprovalStatusFromRow(&row)
	status.ExpiredPredecessorID = predecessor
	return status, err
}

func (g *ApprovalPendingRepo) GetApproval(
	ctx context.Context,
	approvalID string,
) (toolspkg.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "get pending tool approval"); err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	if err := g.requireApprovalOwner(ctx, approvalID); err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	row, err := g.readQueries.GetPendingToolApproval(ctx, approvalID)
	if errors.Is(err, sql.ErrNoRows) {
		return toolspkg.ApprovalStatus{}, toolspkg.ErrApprovalNotFound
	}
	if err != nil {
		return toolspkg.ApprovalStatus{}, fmt.Errorf("store: get pending tool approval %q: %w", approvalID, err)
	}
	return toolApprovalStatusFromRow(&row)
}

func (g *ApprovalPendingRepo) ResolveApproval(
	ctx context.Context,
	approvalID string,
	outcome toolspkg.ApprovalOutcome,
	resolvedAt time.Time,
) (toolspkg.ApprovalStatus, error) {
	return g.ResolveHeldApproval(
		ctx,
		approvalID,
		toolspkg.ApprovalResolution{Outcome: outcome, DecidedBy: globalDBActorHuman},
		resolvedAt,
	)
}

func (g *ApprovalPendingRepo) ResolveHeldApproval(
	ctx context.Context, approvalID string, resolution toolspkg.ApprovalResolution, resolvedAt time.Time,
) (toolspkg.ApprovalStatus, error) {
	edited, previous, digest := resolution.EditedInput()
	if resolution.AllowAlways || (len(resolution.Edits) > 0) != (len(edited) > 0) ||
		resolution.Note != "" && resolution.Outcome != toolspkg.ApprovalDenied {
		return toolspkg.ApprovalStatus{}, toolspkg.ErrApprovalInvalid
	}
	if err := g.checkReady(ctx, "resolve pending tool approval"); err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	if err := g.requireApprovalOwner(ctx, approvalID); err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	row, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.ResolvePendingToolApproval",
		func(ctx context.Context, queries *sqlcgen.Queries) (sqlcgen.ToolApprovalPending, error) {
			row, err := queries.ResolvePendingToolApproval(ctx, sqlcgen.ResolvePendingToolApprovalParams{
				DecidedBy:    resolution.DecidedBy,
				DecisionNote: resolution.Note,
				EditedArgs: nullableJSON(
					edited,
				),
				PreviousDigest: nullableApprovalString(previous),
				EditedDigest:   nullableApprovalString(digest),
				ApprovalStatus: string(
					resolution.Outcome,
				),
				ResolvedAt: nullableMillis(resolvedAt),
				ApprovalID: approvalID,
			})
			if err == nil && toolspkg.ApprovalOrigin(row.Origin).Held() &&
				(resolution.Outcome == toolspkg.ApprovalApproved || resolution.Outcome == toolspkg.ApprovalDenied) {
				err = recordHeldAnswer(ctx, queries, &row)
			}
			return row, err
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return toolspkg.ApprovalStatus{}, g.approvalTransitionError(ctx, approvalID, toolspkg.ErrApprovalTerminal)
	}
	if err != nil {
		return toolspkg.ApprovalStatus{}, fmt.Errorf("store: resolve pending tool approval %q: %w", approvalID, err)
	}
	return toolApprovalStatusFromRow(&row)
}

func (g *ApprovalPendingRepo) CompleteApprovalExecution(
	ctx context.Context,
	approvalID string,
	status toolspkg.ApprovalExecutionStatus,
	result json.RawMessage,
	errorPayload json.RawMessage,
	executedAt time.Time,
) (toolspkg.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "complete tool approval execution"); err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	var finished operations.Operation
	row, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.CompleteToolApprovalExecution",
		func(ctx context.Context, queries *sqlcgen.Queries) (sqlcgen.ToolApprovalPending, error) {
			var err error
			finished, err = finishApprovalOperation(ctx, queries, approvalID, status, result, executedAt)
			if err != nil {
				return sqlcgen.ToolApprovalPending{}, err
			}
			return queries.CompleteToolApprovalExecution(ctx, sqlcgen.CompleteToolApprovalExecutionParams{
				ExecutionStatus: nullableApprovalString(string(status)), ResultJSON: nullableJSON(result),
				ErrorJson: nullableJSON(errorPayload), ExecutedAt: nullableMillis(executedAt), ApprovalID: approvalID,
			})
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return toolspkg.ApprovalStatus{}, g.approvalTransitionError(
			ctx, approvalID, toolspkg.ErrApprovalDispatchFenced,
		)
	}
	if err != nil {
		return toolspkg.ApprovalStatus{}, fmt.Errorf("store: complete tool approval execution %q: %w", approvalID, err)
	}
	if finished.ID != "" {
		g.operations.observe(ctx, finished)
	}
	return toolApprovalStatusFromRow(&row)
}

func (g *ApprovalPendingRepo) ExpireApprovals(
	ctx context.Context,
	now time.Time,
) ([]toolspkg.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "expire pending tool approvals"); err != nil {
		return nil, err
	}
	rows, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.ExpirePendingToolApprovals",
		func(ctx context.Context, queries *sqlcgen.Queries) ([]sqlcgen.ToolApprovalPending, error) {
			if err := queries.ExpireHeldReadyGrants(ctx, nullableMillis(now)); err != nil {
				return nil, err
			}
			return queries.ExpirePendingToolApprovals(ctx, nullableMillis(now))
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: expire pending tool approvals: %w", err)
	}
	return toolApprovalStatusesFromRows(rows)
}

func (g *ApprovalPendingRepo) RecoverDispatchingApprovals(
	ctx context.Context,
	now time.Time,
) ([]toolspkg.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "recover dispatching tool approvals"); err != nil {
		return nil, err
	}
	var recovered []operations.Operation
	rows, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.RecoverDispatchingToolApprovals",
		func(ctx context.Context, queries *sqlcgen.Queries) ([]sqlcgen.ToolApprovalPending, error) {
			var err error
			recovered, err = recoverOperations(ctx, queries, now)
			if err != nil {
				return nil, err
			}
			if err := settleEndedProviderApprovals(ctx, queries, "", now); err != nil {
				return nil, err
			}
			return queries.RecoverDispatchingToolApprovals(ctx, nullableMillis(now))
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: recover dispatching tool approvals: %w", err)
	}
	for _, op := range recovered {
		g.operations.observe(ctx, op)
	}
	return toolApprovalStatusesFromRows(rows)
}

func (g *ApprovalPendingRepo) ListPendingApprovals(
	ctx context.Context,
) ([]toolspkg.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "list pending tool approvals"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPendingToolApprovals(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list pending tool approvals: %w", err)
	}
	return toolApprovalStatusesFromRows(rows)
}

func (g *ApprovalPendingRepo) approvalTransitionError(
	ctx context.Context,
	approvalID string,
	transitionErr error,
) error {
	_, err := g.readQueries.GetPendingToolApproval(ctx, approvalID)
	if errors.Is(err, sql.ErrNoRows) {
		return toolspkg.ErrApprovalNotFound
	}
	if err != nil {
		return fmt.Errorf("store: inspect tool approval %q after rejected transition: %w", approvalID, err)
	}
	return transitionErr
}

func (g *ApprovalPendingRepo) requireApprovalOwner(ctx context.Context, approvalID string) error {
	profileID, err := toolspkg.ApprovalProfile(ctx)
	if err != nil {
		return err
	}
	var storedProfileID string
	if err := g.readDB.QueryRowContext(
		ctx,
		`SELECT profile_id FROM tool_approval_pending WHERE approval_id = ?`,
		approvalID,
	).Scan(&storedProfileID); errors.Is(err, sql.ErrNoRows) {
		return toolspkg.ErrApprovalNotFound
	} else if err != nil {
		return fmt.Errorf("store: inspect tool approval owner %q: %w", approvalID, err)
	}
	if storedProfileID != profileID {
		return toolspkg.ErrApprovalNotFound
	}
	return nil
}

func toolApprovalStatusesFromRows(rows []sqlcgen.ToolApprovalPending) ([]toolspkg.ApprovalStatus, error) {
	statuses := make([]toolspkg.ApprovalStatus, 0, len(rows))
	for i := range rows {
		status, err := toolApprovalStatusFromRow(&rows[i])
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

func toolApprovalStatusFromRow(row *sqlcgen.ToolApprovalPending) (toolspkg.ApprovalStatus, error) {
	status := toolspkg.ApprovalStatus{
		Origin:        toolspkg.ApprovalOrigin(row.Origin),
		SessionID:     row.SessionID.String,
		InstanceID:    row.InstanceID.String,
		ExecutorKey:   row.ExecutorKey,
		RequestDigest: row.RequestDigest,
		InputDigest:   row.InputDigest,
		OriginalArgs:  rawJSON(row.OriginalArgsJson),
		DecidedBy:     row.DecidedBy,
		DecisionNote:  row.DecisionNote,
		DispatchStartedAt: nullableApprovalTime(
			row.DispatchStartedAt,
		),
		GrantExpiresAt:  nullableApprovalTime(row.GrantExpiresAt),
		GrantState:      row.GrantState.String,
		WakeState:       row.WakeState,
		WakeSessionID:   row.WakeSessionID.String,
		ApprovalID:      row.ApprovalID,
		ProfileID:       row.ProfileID,
		WorkspaceID:     row.WorkspaceID.String,
		InvocationID:    row.InvocationID,
		CommandID:       row.CommandID.String,
		ApprovalStatus:  toolspkg.ApprovalOutcome(row.ApprovalStatus),
		ExecutionStatus: toolspkg.ApprovalExecutionStatus(row.ExecutionStatus.String),
		Target: toolspkg.ApprovalTarget{
			Kind: toolspkg.ApprovalTargetKind(row.TargetKind), ToolID: toolspkg.ToolID(row.ToolID.String),
			Payload: json.RawMessage(row.TargetJson),
		},
		Args:        json.RawMessage(row.ArgsJson),
		RequestedAt: time.UnixMilli(row.RequestedAt).UTC(),
		ExpiresAt:   time.UnixMilli(row.ExpiresAt).UTC(),
		ResumeFence: row.ResumeFence != 0,
		Result:      rawJSON(row.ResultJSON),
		Error:       rawJSON(row.ErrorJson),
		ResolvedAt:  nullableApprovalTime(row.ResolvedAt),
		ExecutedAt:  nullableApprovalTime(row.ExecutedAt),
	}
	if err := json.Unmarshal([]byte(row.EditableJson), &status.EditableInput); err != nil {
		return toolspkg.ApprovalStatus{}, fmt.Errorf("store: decode editable fields: %w", err)
	}
	if !json.Valid(status.Target.Payload) || !json.Valid(status.Args) ||
		(len(status.Result) > 0 && !json.Valid(status.Result)) ||
		(len(status.Error) > 0 && !json.Valid(status.Error)) {
		return toolspkg.ApprovalStatus{}, fmt.Errorf(
			"store: decode tool approval %q: invalid persisted JSON", row.ApprovalID,
		)
	}
	return status, nil
}

func nullableMillis(value time.Time) sql.NullInt64 {
	return sql.NullInt64{Int64: value.UTC().UnixMilli(), Valid: !value.IsZero()}
}

func nullableJSON(value json.RawMessage) sql.NullString {
	return sql.NullString{String: string(value), Valid: len(value) > 0}
}

func nullableApprovalString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func rawJSON(value sql.NullString) json.RawMessage {
	if !value.Valid {
		return nil
	}
	return json.RawMessage(value.String)
}

func nullableApprovalTime(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	return new(time.UnixMilli(value.Int64).UTC())
}
