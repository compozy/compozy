package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// ReplaySessionPromptAdmission returns an exact prior receipt without claiming a new identity.
func (g *SessionRepo) ReplaySessionPromptAdmission(
	ctx context.Context,
	req store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, bool, error) {
	if err := g.checkReady(ctx, "replay session prompt admission"); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	req = req.Normalize()
	if err := req.Validate(); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	return findPromptAdmissionReplay(ctx, g.readDB, req)
}

// LookupSessionPromptAdmission reads an admitted command by its idempotency key without classifying a
// replay, so a caller can recover the frozen origin before re-applying new-send checks.
func (g *SessionRepo) LookupSessionPromptAdmission(
	ctx context.Context,
	workspaceID, sessionID, idempotencyKey string,
) (store.SessionPromptAdmission, bool, error) {
	if err := g.checkReady(ctx, "look up session prompt admission"); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	row, err := g.readQueries.GetSessionPromptAdmissionByIdempotencyKey(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
			WorkspaceID: workspaceID, SessionID: sessionID, IdempotencyKey: idempotencyKey,
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionPromptAdmission{}, false, nil
	}
	if err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	admission, err := sessionPromptAdmissionFromGenerated(&row)
	return admission, err == nil, err
}

// ClaimSessionPromptAdmission reserves one exact external prompt command.
func (g *SessionRepo) ClaimSessionPromptAdmission(
	ctx context.Context,
	req store.SessionPromptAdmissionRequest,
) (admission store.SessionPromptAdmission, created bool, err error) {
	if err := g.checkReady(ctx, "claim session prompt admission"); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	normalized := req.Normalize()
	if err := normalized.Validate(); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	err = g.withImmediateTransaction(ctx, "claim session prompt admission", func(exec globalSQLExecutor) error {
		var claimErr error
		admission, created, claimErr = claimSessionPromptAdmission(ctx, exec, normalized)
		return claimErr
	})
	if err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	return admission, created, nil
}

// CompleteSessionPromptAdmission stores the stable replay result for one command.
func (g *SessionRepo) CompleteSessionPromptAdmission(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	idempotencyKey string,
	result store.SessionPromptAdmissionResult,
	now time.Time,
) (store.SessionPromptAdmission, error) {
	if err := g.checkReady(ctx, "complete session prompt admission"); err != nil {
		return store.SessionPromptAdmission{}, err
	}
	workspaceID, sessionID, idempotencyKey, now, err := normalizePromptAdmissionScope(
		workspaceID,
		sessionID,
		idempotencyKey,
		now,
	)
	if err != nil {
		return store.SessionPromptAdmission{}, err
	}
	var admission store.SessionPromptAdmission
	err = g.withImmediateTransaction(ctx, "complete session prompt admission", func(exec globalSQLExecutor) error {
		completed, completeErr := completeSessionPromptAdmission(
			ctx,
			exec,
			workspaceID,
			sessionID,
			idempotencyKey,
			result,
			now,
			store.SessionPromptAdmissionDispatchCommitted,
		)
		if completeErr != nil {
			return completeErr
		}
		admission = completed
		return sqlcgen.New(exec).ReleasePromptReports(ctx, completed.ID)
	})
	if err != nil {
		return store.SessionPromptAdmission{}, err
	}
	return admission, nil
}

// MarkSessionPromptAdmissionIndeterminate permanently fences an uncertain post-admission effect.
func (g *SessionRepo) MarkSessionPromptAdmissionIndeterminate(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	idempotencyKey string,
	reason string,
	now time.Time,
) error {
	if err := g.checkReady(ctx, "mark session prompt admission indeterminate"); err != nil {
		return err
	}
	workspaceID, sessionID, idempotencyKey, now, err := normalizePromptAdmissionScope(
		workspaceID,
		sessionID,
		idempotencyKey,
		now,
	)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "dispatch outcome is unknown"
	}
	return g.withImmediateTransaction(
		ctx,
		"mark session prompt admission indeterminate",
		func(exec globalSQLExecutor) error {
			affected, markErr := sqlcgen.New(exec).MarkSessionPromptAdmissionIndeterminate(
				ctx,
				sqlcgen.MarkSessionPromptAdmissionIndeterminateParams{
					IndeterminateState:  store.SessionPromptAdmissionIndeterminate,
					IndeterminateReason: reason, UpdatedAt: store.FormatTimestamp(now),
					WorkspaceID: workspaceID, SessionID: sessionID, IdempotencyKey: idempotencyKey,
					DispatchCommittedState: store.SessionPromptAdmissionDispatchCommitted,
					CompletedState:         store.SessionPromptAdmissionCompleted,
				},
			)
			if markErr != nil {
				return fmt.Errorf("store: mark session prompt admission indeterminate: %w", markErr)
			}
			if affected != 1 {
				return promptAdmissionCASFailure(ctx, exec, workspaceID, sessionID, idempotencyKey)
			}
			admission, err := sqlcgen.New(exec).GetSessionPromptAdmissionByIdempotencyKey(ctx,
				sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
					WorkspaceID:    workspaceID,
					SessionID:      sessionID,
					IdempotencyKey: idempotencyKey,
				})
			if err != nil {
				return err
			}
			return sqlcgen.New(exec).FailPromptReports(ctx, admission.ID)
		},
	)
}

func claimSessionPromptAdmission(
	ctx context.Context,
	exec globalSQLExecutor,
	req store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, bool, error) {
	queries := sqlcgen.New(exec)
	existing, err := queries.GetSessionPromptAdmissionByIdempotencyKey(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
			WorkspaceID: req.WorkspaceID, SessionID: req.SessionID, IdempotencyKey: req.IdempotencyKey,
		},
	)
	if err == nil {
		admission, err := replayPromptAdmissionClaim(ctx, exec, &existing, req)
		if err == nil {
			err = reserveReplayPromptReports(ctx, queries, &admission, &req)
		}
		return admission, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return store.SessionPromptAdmission{}, false, err
	}
	if err := guardSessionReplacement(ctx, queries, req.SessionID, false); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	if err := checkSessionSuperseded(ctx, queries, req.SessionID); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}

	message, err := queries.GetSessionPromptAdmissionByMessageID(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByMessageIDParams{
			WorkspaceID: req.WorkspaceID, SessionID: req.SessionID, MessageID: req.MessageID,
		},
	)
	if err == nil {
		return store.SessionPromptAdmission{}, false, fmt.Errorf(
			"%w: message_id %q is already bound to idempotency_key %q",
			store.ErrSessionPromptMessageConflict,
			req.MessageID,
			message.IdempotencyKey,
		)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return store.SessionPromptAdmission{}, false, err
	}
	if err := insertPromptAdmissionClaim(ctx, queries, &req); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	if err := resetHumanPromptInstanceState(ctx, queries, &req); err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	if req.HumanIngress && req.Operation == store.SessionPromptOperationPrompt && !store.PromptControlOnly(ctx) &&
		(req.DirectDispatch || req.Mode != store.SessionInputQueueModeSteer) {
		if err := queries.ReservePromptReports(
			ctx,
			sqlcgen.ReservePromptReportsParams{
				AdmissionID: req.ID,
				SessionID:   sql.NullString{String: req.SessionID, Valid: true},
			},
		); err != nil {
			return store.SessionPromptAdmission{}, false, fmt.Errorf("store: reserve prompt reports: %w", err)
		}
	}
	created, err := queries.GetSessionPromptAdmissionByIdempotencyKey(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
			WorkspaceID: req.WorkspaceID, SessionID: req.SessionID, IdempotencyKey: req.IdempotencyKey,
		},
	)
	if err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	admission, err := sessionPromptAdmissionFromGenerated(&created)
	if err == nil {
		err = registerAdmissionReplyWatch(ctx, exec, admission)
	}
	return admission, true, err
}

func encodeSessionPromptAdmissionPayload(
	req store.SessionPromptAdmissionRequest,
) (string, string, error) {
	attachmentsJSON, err := encodeSessionInputAttachments(req.Attachments)
	if err != nil {
		return "", "", err
	}
	runtimeOptionsJSON, err := encodeSessionACPOptions(
		req.Runtime.ACPOptions,
		"session prompt admission runtime ACP options",
	)
	if err != nil {
		return "", "", err
	}
	return attachmentsJSON, runtimeOptionsJSON, nil
}

func promptAdmissionFingerprintMatches(
	admission *store.SessionPromptAdmission,
	req *store.SessionPromptAdmissionRequest,
) bool {
	if admission.FingerprintVersion == req.FingerprintVersion &&
		admission.RequestFingerprint == req.RequestFingerprint {
		return true
	}
	if req.FingerprintVersion != sessionPromptOriginFingerprintVersion {
		return false
	}
	// Remove both pre-attribution replay cases in v0.10.0 after the v0.9 compatibility window.
	// Historical receipts keep their recorded origin.
	if admission.FingerprintVersion == "session-prompt/v4" {
		return req.LegacyRequestFingerprint != "" && admission.RequestFingerprint == req.LegacyRequestFingerprint
	}
	// Accept pre-stamping retries only for completed, unattributed nonhuman v5 receipts.
	// An explicit operator origin cannot prove which extension, if any, submitted the prompt.
	return admission.FingerprintVersion == sessionPromptOriginFingerprintVersion &&
		admission.State == store.SessionPromptAdmissionCompleted && len(admission.Origin) == 0 &&
		!admission.HumanIngress && !admission.AppIngress && req.UnattributedFingerprint != "" &&
		admission.RequestFingerprint == req.UnattributedFingerprint
}

func classifyPromptAdmissionReplay(
	admission store.SessionPromptAdmission,
	req store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, error) {
	// A retry can adopt the original turn identity, but cannot inherit a
	// human operator's budget exemption from a still-reserved command.
	wouldInheritOperatorExemption := admission.State == store.SessionPromptAdmissionReserved &&
		admission.HumanIngress && !admission.AppIngress && (!req.HumanIngress || req.AppIngress)
	if admission.MessageID != req.MessageID || !promptAdmissionFingerprintMatches(&admission, &req) ||
		admission.Operation != req.Operation || wouldInheritOperatorExemption {
		return store.SessionPromptAdmission{}, fmt.Errorf(
			"%w: idempotency_key %q is already bound to another request",
			store.ErrSessionPromptIdempotencyConflict,
			req.IdempotencyKey,
		)
	}
	switch admission.State {
	case store.SessionPromptAdmissionReserved:
		return admission, nil
	case store.SessionPromptAdmissionCompleted:
		return admission, nil
	case store.SessionPromptAdmissionDispatchCommitted, store.SessionPromptAdmissionIndeterminate:
		return store.SessionPromptAdmission{}, fmt.Errorf(
			"%w: idempotency_key %q",
			store.ErrSessionPromptDispatchIndeterminate,
			req.IdempotencyKey,
		)
	default:
		return store.SessionPromptAdmission{}, fmt.Errorf(
			"store: invalid session prompt admission state %q",
			admission.State,
		)
	}
}

func completeSessionPromptAdmission(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	sessionID string,
	idempotencyKey string,
	result store.SessionPromptAdmissionResult,
	now time.Time,
	expectedState string,
) (store.SessionPromptAdmission, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return store.SessionPromptAdmission{}, fmt.Errorf("store: encode session prompt result: %w", err)
	}
	nowRaw := store.FormatTimestamp(now)
	affected, err := sqlcgen.New(exec).CompleteSessionPromptAdmission(
		ctx,
		sqlcgen.CompleteSessionPromptAdmissionParams{
			CompletedState: store.SessionPromptAdmissionCompleted,
			ResultJson:     sql.NullString{String: string(encoded), Valid: true},
			CompletedAt:    nullableSessionTime(now), UpdatedAt: nowRaw,
			WorkspaceID: workspaceID, SessionID: sessionID, IdempotencyKey: idempotencyKey,
			ExpectedState: expectedState,
		},
	)
	if err != nil {
		return store.SessionPromptAdmission{}, fmt.Errorf("store: complete session prompt admission: %w", err)
	}
	if affected != 1 {
		return store.SessionPromptAdmission{}, store.ErrSessionPromptAdmissionInProgress
	}
	row, err := sqlcgen.New(exec).GetSessionPromptAdmissionByIdempotencyKey(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
			WorkspaceID: workspaceID, SessionID: sessionID, IdempotencyKey: idempotencyKey,
		},
	)
	if err != nil {
		return store.SessionPromptAdmission{}, err
	}
	return sessionPromptAdmissionFromGenerated(&row)
}

func normalizePromptAdmissionScope(
	workspaceID string,
	sessionID string,
	idempotencyKey string,
	now time.Time,
) (string, string, string, time.Time, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if sessionID == "" || idempotencyKey == "" {
		return "", "", "", time.Time{}, errors.New(
			"store: session prompt workspace, session, and idempotency key are required",
		)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	return workspaceID, sessionID, idempotencyKey, now, nil
}

func promptAdmissionCASFailure(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	sessionID string,
	idempotencyKey string,
) error {
	row, err := sqlcgen.New(exec).GetSessionPromptAdmissionByIdempotencyKey(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
			WorkspaceID: workspaceID, SessionID: sessionID, IdempotencyKey: idempotencyKey,
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrSessionPromptAdmissionInProgress
	}
	if err != nil {
		return err
	}
	if row.State == store.SessionPromptAdmissionDispatchCommitted ||
		row.State == store.SessionPromptAdmissionIndeterminate {
		return store.ErrSessionPromptDispatchIndeterminate
	}
	return store.ErrSessionPromptAdmissionInProgress
}

func insertPromptAdmissionClaim(
	ctx context.Context,
	queries *sqlcgen.Queries,
	req *store.SessionPromptAdmissionRequest,
) error {
	nowRaw := store.FormatTimestamp(req.Now)
	skillInvocations := append([]commandpkg.Invocation{}, req.SkillInvocations...)
	skillInvocationsJSON, err := json.Marshal(skillInvocations)
	if err != nil {
		return fmt.Errorf(
			"store: encode session prompt admission skill invocations: %w",
			err,
		)
	}
	attachmentsJSON, runtimeOptionsJSON, err := encodeSessionPromptAdmissionPayload(*req)
	if err != nil {
		return err
	}
	if err := queries.InsertSessionPromptAdmission(ctx, sqlcgen.InsertSessionPromptAdmissionParams{
		ID:                   req.ID,
		WorkspaceID:          req.WorkspaceID,
		SessionID:            req.SessionID,
		MessageID:            req.MessageID,
		IdempotencyKey:       req.IdempotencyKey,
		Operation:            req.Operation,
		FingerprintVersion:   req.FingerprintVersion,
		RequestFingerprint:   req.RequestFingerprint,
		State:                store.SessionPromptAdmissionReserved,
		Mode:                 req.Mode,
		AuthoredText:         req.AuthoredText,
		SkillInvocationsJson: string(skillInvocationsJSON),
		MentionsJson:         store.NormalizeMentionsJSON(req.MentionsJSON),
		BrowserAnnotationsJson: sql.NullString{
			String: req.BrowserAnnotationsJSON,
			Valid:  req.BrowserAnnotationsJSON != "",
		},
		HumanIngress:           boolToInt64(req.HumanIngress),
		AppIngress:             boolToInt64(req.AppIngress),
		OriginJson:             sql.NullString{String: string(req.Origin), Valid: len(req.Origin) > 0},
		AttachmentsJson:        attachmentsJSON,
		RuntimeProvider:        req.Runtime.Provider,
		RuntimeModel:           req.Runtime.Model,
		RuntimeReasoningEffort: req.Runtime.ReasoningEffort,
		RuntimeSpeed:           req.Runtime.Speed,
		RuntimeAcpOptionsJson:  runtimeOptionsJSON,
		TurnID:                 req.TurnID,
		EventID:                req.EventID,
		CreatedAt:              nowRaw,
		UpdatedAt:              nowRaw,
	}); err != nil {
		return fmt.Errorf("store: insert session prompt admission: %w", err)
	}
	return nil
}

func resetHumanPromptInstanceState(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *store.SessionPromptAdmissionRequest,
) error {
	if !req.HumanIngress || req.Operation != store.SessionPromptOperationPrompt {
		return nil
	}
	if err := resetLineageUnattended(ctx, q, req.SessionID, store.FormatTimestamp(req.Now)); err != nil {
		return err
	}
	return q.ResetMainInstanceQuietStreak(ctx, sql.NullString{String: req.SessionID, Valid: true})
}
