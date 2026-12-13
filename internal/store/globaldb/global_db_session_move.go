package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.SessionMoveReader = (*SessionRepo)(nil)

func moveTimestamp(value time.Time) sql.NullString {
	if value.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: store.FormatTimestamp(value), Valid: true}
}

func parseMoveTimestamp(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return store.ParseTimestamp(value)
}

func (g *SessionRepo) InsertSessionMove(ctx context.Context, row *store.SessionMove) error {
	return g.insertSessionMove(ctx, row, "")
}

func (g *SessionRepo) AdmitSessionMove(ctx context.Context, row *store.SessionMove, requestID string) error {
	return g.insertSessionMove(ctx, row, requestID)
}

func (g *SessionRepo) insertSessionMove(ctx context.Context, row *store.SessionMove, requestID string) error {
	if err := g.checkReady(ctx, "insert session_moves"); err != nil {
		return err
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = g.now()
	}
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = row.CreatedAt
	}
	if row.PhaseEnteredAt.IsZero() {
		row.PhaseEnteredAt = row.CreatedAt
	}
	if row.Generation == 0 {
		row.Generation = 1
	}
	return g.withImmediateTransaction(ctx, "insert session move", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if _, err := q.GetSessionMove(ctx, row.MoveID); !errors.Is(err, sql.ErrNoRows) {
			if err == nil {
				return store.ErrSessionMoveConflict
			}
			return err
		}
		if requestID != "" {
			count, err := q.ConfirmSessionMoveRequest(ctx, sqlcgen.ConfirmSessionMoveRequestParams{
				RequestID: requestID, MoveID: row.MoveID, SessionID: row.SessionID,
			})
			if err != nil {
				return err
			}
			if count != 1 {
				return store.ErrSessionMoveConflict
			}
		}
		_, err := q.InsertSessionMove(ctx, sessionMoveParams(row))
		return err
	})
}

func sessionMoveParams(row *store.SessionMove) sqlcgen.InsertSessionMoveParams {
	return sqlcgen.InsertSessionMoveParams{
		MoveID:                row.MoveID,
		Role:                  row.Role,
		SessionID:             row.SessionID,
		WorkspaceID:           row.WorkspaceID,
		ProfileID:             row.ProfileID,
		Protocol:              row.Protocol,
		Phase:                 row.Phase,
		PendingReason:         row.PendingReason,
		PhaseEnteredAt:        store.FormatTimestamp(row.PhaseEnteredAt),
		DeadlineAt:            moveTimestamp(row.DeadlineAt),
		SetupAllowanceMs:      row.SetupAllowanceMS,
		SetupStartedAt:        moveTimestamp(row.SetupStartedAt),
		Attempt:               row.Attempt,
		PrepareStep:           row.PrepareStep,
		WritersRevision:       row.WritersRevision,
		AdmittedJson:          row.AdmittedJSON,
		GrantJson:             row.GrantJSON,
		RuntimeResume:         row.RuntimeResume,
		ControllerComputerID:  row.ControllerComputerID,
		ControllerSeenAt:      moveTimestamp(row.ControllerSeenAt),
		Generation:            row.Generation,
		ChainRootComputerID:   row.ChainRootComputerID,
		ChainRootSessionID:    row.ChainRootSessionID,
		SourceComputerID:      row.SourceComputerID,
		SourceComputerName:    row.SourceComputerName,
		SourceSessionID:       row.SourceSessionID,
		TargetComputerID:      row.TargetComputerID,
		TargetComputerName:    row.TargetComputerName,
		TargetSessionID:       row.TargetSessionID,
		RequestFingerprint:    row.RequestFingerprint,
		PayloadDigest:         row.PayloadDigest,
		SourceSigningKid:      row.SourceSigningKID,
		SourceSigningJwk:      row.SourceSigningJWK,
		DecisionToken:         row.DecisionToken,
		SnapshotJson:          row.SnapshotJSON,
		WritersJson:           row.WritersJSON,
		MonitorsJson:          row.MonitorsJSON,
		OwnedResourcesJson:    row.OwnedResourcesJSON,
		PreparedReceiptJson:   row.PreparedReceiptJSON,
		ActivationReceiptJson: row.ActivationReceiptJSON,
		WorktreeDisposition:   row.WorktreeDisposition,
		WorktreeReason:        row.WorktreeReason,
		BundlePath:            row.BundlePath,
		RetainedUntil:         moveTimestamp(row.RetainedUntil),
		ErrorCode:             row.ErrorCode,
		ErrorMessage:          row.ErrorMessage,
		CreatedAt:             store.FormatTimestamp(row.CreatedAt),
		UpdatedAt:             store.FormatTimestamp(row.UpdatedAt),
	}
}

func (g *SessionRepo) SessionMove(ctx context.Context, id string) (store.SessionMove, bool, error) {
	if err := g.checkReady(ctx, "read session_moves"); err != nil {
		return store.SessionMove{}, false, err
	}
	row, err := g.readQueries.GetSessionMove(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionMove{}, false, nil
	}
	if err != nil {
		return store.SessionMove{}, false, fmt.Errorf("store: read session_moves %q: %w", id, err)
	}
	value, err := decodeSessionMove(&row)
	return value, err == nil, err
}

// SessionMoveAncestor returns the hierarchy root that can move while this descendant is stopped.
func (g *SessionRepo) SessionMoveAncestor(ctx context.Context, id string) (string, error) {
	if err := g.checkReady(ctx, "read session move ancestor"); err != nil {
		return "", err
	}
	root, err := g.readQueries.GetSessionMoveAncestor(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read move ancestor for %q: %w", id, err)
	}
	return root, nil
}

func (g *SessionRepo) LatestSessionMove(ctx context.Context, id string) (store.SessionMove, bool, error) {
	if err := g.checkReady(ctx, "read session_moves"); err != nil {
		return store.SessionMove{}, false, err
	}
	row, err := g.readQueries.GetLatestSessionMove(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionMove{}, false, nil
	}
	if err != nil {
		return store.SessionMove{}, false, fmt.Errorf("store: read session_moves %q: %w", id, err)
	}
	value, err := decodeSessionMove(&row)
	return value, err == nil, err
}

func decodeSessionMove(row *sqlcgen.SessionMove) (store.SessionMove, error) {
	value := store.SessionMove{
		MoveID:                row.MoveID,
		Role:                  row.Role,
		SessionID:             row.SessionID,
		WorkspaceID:           row.WorkspaceID,
		ProfileID:             row.ProfileID,
		Protocol:              row.Protocol,
		Phase:                 row.Phase,
		PendingReason:         row.PendingReason,
		SetupAllowanceMS:      row.SetupAllowanceMs,
		Attempt:               row.Attempt,
		PrepareStep:           row.PrepareStep,
		WritersRevision:       row.WritersRevision,
		AdmittedJSON:          row.AdmittedJson,
		GrantJSON:             row.GrantJson,
		RuntimeResume:         row.RuntimeResume,
		ControllerComputerID:  row.ControllerComputerID,
		Generation:            row.Generation,
		ChainRootComputerID:   row.ChainRootComputerID,
		ChainRootSessionID:    row.ChainRootSessionID,
		SourceComputerID:      row.SourceComputerID,
		SourceComputerName:    row.SourceComputerName,
		SourceSessionID:       row.SourceSessionID,
		TargetComputerID:      row.TargetComputerID,
		TargetComputerName:    row.TargetComputerName,
		TargetSessionID:       row.TargetSessionID,
		RequestFingerprint:    row.RequestFingerprint,
		PayloadDigest:         row.PayloadDigest,
		SourceSigningKID:      row.SourceSigningKid,
		SourceSigningJWK:      row.SourceSigningJwk,
		DecisionToken:         row.DecisionToken,
		SnapshotJSON:          row.SnapshotJson,
		WritersJSON:           row.WritersJson,
		MonitorsJSON:          row.MonitorsJson,
		OwnedResourcesJSON:    row.OwnedResourcesJson,
		PreparedReceiptJSON:   row.PreparedReceiptJson,
		ActivationReceiptJSON: row.ActivationReceiptJson,
		WorktreeDisposition:   row.WorktreeDisposition,
		WorktreeReason:        row.WorktreeReason,
		BundlePath:            row.BundlePath,
		ErrorCode:             row.ErrorCode,
		ErrorMessage:          row.ErrorMessage,
	}
	var err error
	if value.PhaseEnteredAt, err = parseMoveTimestamp(row.PhaseEnteredAt); err != nil {
		return store.SessionMove{}, err
	}
	if value.DeadlineAt, err = parseMoveTimestamp(row.DeadlineAt.String); err != nil {
		return store.SessionMove{}, err
	}
	if value.SetupStartedAt, err = parseMoveTimestamp(row.SetupStartedAt.String); err != nil {
		return store.SessionMove{}, err
	}
	if value.ControllerSeenAt, err = parseMoveTimestamp(row.ControllerSeenAt.String); err != nil {
		return store.SessionMove{}, err
	}
	if value.RetainedUntil, err = parseMoveTimestamp(row.RetainedUntil.String); err != nil {
		return store.SessionMove{}, err
	}
	if value.CreatedAt, err = parseMoveTimestamp(row.CreatedAt); err != nil {
		return store.SessionMove{}, err
	}
	if value.UpdatedAt, err = parseMoveTimestamp(row.UpdatedAt); err != nil {
		return store.SessionMove{}, err
	}
	return value, nil
}

func (g *SessionRepo) InsertSessionMoveRoute(ctx context.Context, row store.SessionMoveRoute) error {
	if err := g.checkReady(ctx, "insert session_move_routes"); err != nil {
		return err
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = g.now()
	}
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = row.CreatedAt
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.InsertSessionMoveRoute",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.InsertSessionMoveRoute(ctx, sqlcgen.InsertSessionMoveRouteParams{
				MoveID:             row.MoveID,
				Protocol:           row.Protocol,
				SourceComputerID:   row.SourceComputerID,
				TargetComputerID:   row.TargetComputerID,
				SourceSessionID:    row.SourceSessionID,
				RequestFingerprint: row.RequestFingerprint,
				IdempotencyKey:     nullableMoveString(row.IdempotencyKey),
				Adopted:            row.Adopted,
				Phase:              row.Phase,
				Attempt:            row.Attempt,
				NextAttemptAt:      moveTimestamp(row.NextAttemptAt),
				Attempts:           row.Attempts,
				LastError:          row.LastError,
				CheckpointJson:     row.CheckpointJSON,
				CreatedAt:          store.FormatTimestamp(row.CreatedAt),
				UpdatedAt:          store.FormatTimestamp(row.UpdatedAt),
			})
		},
	)
}

func (g *SessionRepo) SessionMoveRoute(ctx context.Context, id string) (store.SessionMoveRoute, bool, error) {
	if err := g.checkReady(ctx, "read session_move_routes"); err != nil {
		return store.SessionMoveRoute{}, false, err
	}
	row, err := g.readQueries.GetSessionMoveRoute(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionMoveRoute{}, false, nil
	}
	if err != nil {
		return store.SessionMoveRoute{}, false, fmt.Errorf("store: read session_move_routes %q: %w", id, err)
	}
	value, err := decodeSessionMoveRoute(row)
	return value, err == nil, err
}

func decodeSessionMoveRoute(row sqlcgen.SessionMoveRoute) (store.SessionMoveRoute, error) {
	value := store.SessionMoveRoute{
		MoveID:             row.MoveID,
		Protocol:           row.Protocol,
		SourceComputerID:   row.SourceComputerID,
		TargetComputerID:   row.TargetComputerID,
		SourceSessionID:    row.SourceSessionID,
		RequestFingerprint: row.RequestFingerprint,
		IdempotencyKey:     moveStringPointer(row.IdempotencyKey),
		Adopted:            row.Adopted,
		Phase:              row.Phase,
		Attempt:            row.Attempt,
		Attempts:           row.Attempts,
		LastError:          row.LastError,
		CheckpointJSON:     row.CheckpointJson,
	}
	var err error
	if value.NextAttemptAt, err = parseMoveTimestamp(row.NextAttemptAt.String); err != nil {
		return store.SessionMoveRoute{}, err
	}
	if value.CreatedAt, err = parseMoveTimestamp(row.CreatedAt); err != nil {
		return store.SessionMoveRoute{}, err
	}
	if value.UpdatedAt, err = parseMoveTimestamp(row.UpdatedAt); err != nil {
		return store.SessionMoveRoute{}, err
	}
	return value, nil
}

func (g *SessionRepo) InsertSessionMoveRequest(ctx context.Context, row store.SessionMoveRequest) error {
	if len(row.ContinuationPrompt) > 16<<10 || len(row.Reason) > 1<<10 {
		return errors.New("store: session move request exceeds its text limits")
	}
	if err := g.checkReady(ctx, "insert session_move_requests"); err != nil {
		return err
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = g.now()
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.InsertSessionMoveRequest",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.InsertSessionMoveRequest(ctx, moveRequestParams(row))
		},
	)
}

func moveRequestParams(row store.SessionMoveRequest) sqlcgen.InsertSessionMoveRequestParams {
	return sqlcgen.InsertSessionMoveRequestParams{
		RequestID: row.RequestID, SessionID: row.SessionID, ComputerID: row.ComputerID,
		ContinuationPrompt: row.ContinuationPrompt, Reason: row.Reason, Status: row.Status,
		SupersededBy: row.SupersededBy, MoveID: row.MoveID, ErrorCode: row.ErrorCode,
		CreatedAt: store.FormatTimestamp(row.CreatedAt), ResolvedAt: moveTimestamp(row.ResolvedAt),
	}
}

func (g *SessionRepo) OpenSessionMoveRequest(ctx context.Context, id string) (store.SessionMoveRequest, bool, error) {
	if err := g.checkReady(ctx, "read session_move_requests"); err != nil {
		return store.SessionMoveRequest{}, false, err
	}
	row, err := g.readQueries.GetOpenSessionMoveRequest(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionMoveRequest{}, false, nil
	}
	if err != nil {
		return store.SessionMoveRequest{}, false, fmt.Errorf("store: read session_move_requests %q: %w", id, err)
	}
	value, err := decodeSessionMoveRequest(row)
	return value, err == nil, err
}

func decodeSessionMoveRequest(row sqlcgen.SessionMoveRequest) (store.SessionMoveRequest, error) {
	value := store.SessionMoveRequest{
		RequestID:          row.RequestID,
		SessionID:          row.SessionID,
		ComputerID:         row.ComputerID,
		ContinuationPrompt: row.ContinuationPrompt,
		Reason:             row.Reason,
		Status:             row.Status,
		SupersededBy:       row.SupersededBy,
		MoveID:             row.MoveID,
		ErrorCode:          row.ErrorCode,
	}
	var err error
	if value.CreatedAt, err = parseMoveTimestamp(row.CreatedAt); err != nil {
		return store.SessionMoveRequest{}, err
	}
	if value.ResolvedAt, err = parseMoveTimestamp(row.ResolvedAt.String); err != nil {
		return store.SessionMoveRequest{}, err
	}
	return value, nil
}

func nullableMoveString(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func moveStringPointer(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return new(value.String)
}

func (g *SessionRepo) ListOpenSessionMoves(ctx context.Context) ([]store.SessionMove, error) {
	if err := g.checkReady(ctx, "list session moves"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListOpenSessionMoves(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list session moves: %w", err)
	}
	moves := make([]store.SessionMove, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		move, err := decodeSessionMove(row)
		if err != nil {
			return nil, err
		}
		moves = append(moves, move)
	}
	return moves, nil
}

func (g *SessionRepo) SessionMoveProjections(
	ctx context.Context, ids []string,
) (map[string]store.SessionMove, map[string]store.SessionMoveRequest, error) {
	if err := g.checkReady(ctx, "read session move projections"); err != nil {
		return nil, nil, err
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, nil, err
	}
	moveRows, err := g.readQueries.ListLatestSessionMovesForSessions(ctx, string(encoded))
	if err != nil {
		return nil, nil, err
	}
	requestRows, err := g.readQueries.ListOpenSessionMoveRequestsForSessions(ctx, string(encoded))
	if err != nil {
		return nil, nil, err
	}
	moves := make(map[string]store.SessionMove, len(moveRows))
	for i := range moveRows {
		row := &moveRows[i]
		move, err := decodeSessionMove(row)
		if err != nil {
			return nil, nil, err
		}
		moves[move.SessionID] = move
	}
	requests := make(map[string]store.SessionMoveRequest, len(requestRows))
	for _, row := range requestRows {
		request, err := decodeSessionMoveRequest(row)
		if err != nil {
			return nil, nil, err
		}
		requests[request.SessionID] = request
	}
	return moves, requests, nil
}
