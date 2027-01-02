package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type admittedSessionInputResult struct {
	admission store.SessionPromptAdmission
	entry     store.SessionInputQueueEntry
	position  int
	created   bool
	canceled  int
}

// EnqueueAdmittedSessionInput atomically binds a command receipt and one queue entry.
func (g *SessionRepo) EnqueueAdmittedSessionInput(
	ctx context.Context,
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
) (
	admission store.SessionPromptAdmission,
	entry store.SessionInputQueueEntry,
	position int,
	created bool,
	err error,
) {
	if err := g.checkReady(ctx, "enqueue admitted session input"); err != nil {
		return admission, entry, 0, false, err
	}
	mode := queueReq.Normalize().Mode
	if mode == "" {
		mode = admissionReq.Normalize().Mode
	}
	if mode != store.SessionInputQueueModeQueue && mode != store.SessionInputQueueModeInterrupt {
		return admission, entry, 0, false, fmt.Errorf("store: invalid admitted queued input mode %q", mode)
	}
	admissionReq, queueReq, err = normalizeAdmittedSessionInput(
		admissionReq,
		queueReq,
		mode,
		mode,
	)
	if err != nil {
		return admission, entry, 0, false, err
	}
	result, err := g.enqueueAdmittedSessionInput(ctx, admissionReq, queueReq)
	if err == nil && result.created {
		g.observeHeldInstanceInput(ctx, &result.entry)
	}
	return result.admission, result.entry, result.position, result.created, err
}

func (g *SessionRepo) enqueueAdmittedSessionInput(
	ctx context.Context,
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
) (admittedSessionInputResult, error) {
	var result admittedSessionInputResult
	err := g.withImmediateTransaction(ctx, "enqueue admitted session input", func(exec globalSQLExecutor) error {
		// A question can expire while the continuation waits for the write lock.
		if claim := admissionReq.Interruption; claim != nil && claim.Question != nil {
			admissionReq.Now = g.now().UTC()
		}
		return enqueueAdmittedSessionInputInTransaction(ctx, exec, admissionReq, queueReq, &result)
	})
	return result, err
}

// enqueueAdmittedSessionInputInTransaction commits replacement input, supersession and its receipt together.
func enqueueAdmittedSessionInputInTransaction(
	ctx context.Context,
	exec globalSQLExecutor,
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
	result *admittedSessionInputResult,
) error {
	if err := checkInstancePromptTarget(ctx, exec, admissionReq); err != nil {
		return err
	}
	claimed, replayed, err := claimOrReplayAdmittedSessionInput(ctx, exec, admissionReq, result)
	if err != nil || replayed {
		return err
	}
	var superseded []string
	if queueReq.Mode == store.SessionInputQueueModeInterrupt {
		queueReq, err = prepareInterruptSessionInput(ctx, exec, queueReq)
		if err != nil {
			return err
		}
		superseded, err = supersedeBoundarySteersForInterrupt(ctx, exec, queueReq)
		if err != nil {
			return err
		}
		result.canceled = len(superseded)
	}
	bound := bindQueueAdmission(queueReq, claimed).Normalize()
	if queueReq.Mode == store.SessionInputQueueModeQueue {
		superseded, err = cancelSupersededAgentSessionInputs(ctx, exec, bound, admissionReq.Now)
		if err != nil {
			return err
		}
		result.canceled = len(superseded)
		if err := checkSessionInputQueueCap(ctx, exec, bound); err != nil {
			return err
		}
	}
	inserted, err := insertSessionInputQueueEntry(ctx, exec, bound)
	if err != nil {
		return err
	}
	if claim := admissionReq.Interruption; claim != nil {
		if err := claimInterruptionInput(ctx, exec, claim, &inserted, admissionReq.Now); err != nil {
			return err
		}
	}
	inserted.SupersededIDs = superseded
	result.position, err = sessionInputQueuePosition(ctx, exec, inserted.SessionID, inserted.ID)
	if err != nil {
		return err
	}
	receipt := queuedPromptAdmissionResult(&inserted, result.position, result.canceled)
	if err := applyInstancePromptDelivery(ctx, exec, admissionReq, &receipt); err != nil {
		return err
	}
	if err := applyQueuedPromptToolGrants(ctx, exec, &claimed, &admissionReq, &receipt); err != nil {
		return err
	}
	completed, err := completeSessionPromptAdmission(
		ctx,
		exec,
		claimed.WorkspaceID,
		claimed.SessionID,
		claimed.IdempotencyKey,
		receipt,
		admissionReq.Now,
		store.SessionPromptAdmissionReserved,
	)
	if err != nil {
		return err
	}
	result.admission = completed
	result.entry = inserted
	result.created = true
	return nil
}

// StageAdmittedSessionSteer binds a receipt to a staged steer or its durable queue fallback.
func (g *SessionRepo) StageAdmittedSessionSteer(
	ctx context.Context,
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
) (admission store.SessionPromptAdmission, entry store.SessionInputQueueEntry, created bool, err error) {
	if err := g.checkReady(ctx, "stage admitted session steer"); err != nil {
		return admission, entry, false, err
	}
	admissionReq, queueReq, err = normalizeAdmittedSessionInput(
		admissionReq,
		queueReq,
		store.SessionInputQueueModeSteer,
		"steer",
	)
	if err != nil {
		return admission, entry, false, err
	}
	result, err := g.stageAdmittedSessionSteer(ctx, admissionReq, queueReq)
	return result.admission, result.entry, result.created, err
}

func (g *SessionRepo) stageAdmittedSessionSteer(
	ctx context.Context,
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
) (admittedSessionInputResult, error) {
	var result admittedSessionInputResult
	err := g.withImmediateTransaction(ctx, "stage admitted session steer", func(exec globalSQLExecutor) error {
		return stageAdmittedSessionSteerInTransaction(ctx, exec, admissionReq, queueReq, &result)
	})
	return result, err
}

func stageAdmittedSessionSteerInTransaction(
	ctx context.Context,
	exec globalSQLExecutor,
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
	result *admittedSessionInputResult,
) error {
	// Use the same durable sender for reservation and dispatch, even if the caller
	// supplied no queue origin.
	queueReq.OriginSenderKey = admissionReq.OriginSenderKey
	queueReq.OriginClass, queueReq.OriginSessionID = store.SessionInputOriginClassFor(
		queueReq.OwnerKind,
		admissionReq.Origin,
	)
	if queueReq.HumanSpawnOrigin {
		queueReq.OriginClass, queueReq.OriginSessionID = store.SessionInputOriginClassHuman, ""
	}
	// A concurrent reservation still owns the sender's steer slot. Admit the new message behind it.
	if queueReq.OriginClass == store.SessionInputOriginClassAgent && !queueReq.Supersede {
		busy, err := sqlcgen.New(exec).HasQueuedAgentSteer(ctx, sqlcgen.HasQueuedAgentSteerParams{
			SessionID: queueReq.SessionID, OriginSenderKey: queueReq.OriginSenderKey,
		})
		if err != nil {
			return err
		}
		if busy {
			queueReq.Mode, queueReq.Delivery = store.SessionInputQueueModeQueue, store.SessionInputDeliveryAfterTurn
			return enqueueAdmittedSessionInputInTransaction(ctx, exec, admissionReq, queueReq, result)
		}
	}
	claimed, replayed, err := claimOrReplayAdmittedSessionInput(ctx, exec, admissionReq, result)
	if err != nil || replayed {
		return err
	}
	if err := sqlcgen.New(exec).ReleasePromptReports(ctx, claimed.ID); err != nil {
		return err
	}
	superseded, err := cancelPriorAdmittedSessionSteers(ctx, exec, queueReq, admissionReq.Now)
	if err != nil {
		return err
	}
	bound := bindQueueAdmission(queueReq, claimed).Normalize()
	// Supersede is mode-independent: a steer that replaces the sender's status must not leave the older
	// queued message to run after the turn.
	canceledQueued, err := cancelSupersededAgentSessionInputs(ctx, exec, bound, admissionReq.Now)
	if err != nil {
		return err
	}
	superseded = append(superseded, canceledQueued...)
	if bound.OriginClass == store.SessionInputOriginClassAgent {
		if err := checkSessionInputQueueCap(ctx, exec, bound); err != nil {
			return err
		}
	}
	inserted, err := insertSessionInputQueueEntry(ctx, exec, bound)
	if err != nil {
		return err
	}
	receipt := stagedPromptAdmissionResult(&inserted, len(canceledQueued))
	if err := applyQueuedPromptToolGrants(ctx, exec, &claimed, &admissionReq, &receipt); err != nil {
		return err
	}
	completed, err := completeSessionPromptAdmission(
		ctx,
		exec,
		claimed.WorkspaceID,
		claimed.SessionID,
		claimed.IdempotencyKey,
		receipt,
		admissionReq.Now,
		store.SessionPromptAdmissionReserved,
	)
	if err != nil {
		return err
	}
	if err := sqlcgen.New(exec).ReleasePromptReports(ctx, completed.ID); err != nil {
		return err
	}
	result.admission = completed
	inserted.SupersededIDs = superseded
	result.entry = inserted
	result.created = true
	return nil
}

func normalizeAdmittedSessionInput(
	admissionReq store.SessionPromptAdmissionRequest,
	queueReq store.SessionInputQueueInsert,
	mode string,
	kind string,
) (store.SessionPromptAdmissionRequest, store.SessionInputQueueInsert, error) {
	admissionReq = admissionReq.Normalize()
	queueReq = queueReq.Normalize()
	queueReq.Mode = mode
	if err := admissionReq.Validate(); err != nil {
		return store.SessionPromptAdmissionRequest{}, store.SessionInputQueueInsert{}, err
	}
	if err := queueReq.Validate(); err != nil {
		return store.SessionPromptAdmissionRequest{}, store.SessionInputQueueInsert{}, err
	}
	if queueReq.SessionID != admissionReq.SessionID {
		return store.SessionPromptAdmissionRequest{}, store.SessionInputQueueInsert{}, fmt.Errorf(
			"store: admitted %s session %q does not match admission session %q",
			kind,
			queueReq.SessionID,
			admissionReq.SessionID,
		)
	}
	if admissionReq.Mode != mode {
		return store.SessionPromptAdmissionRequest{}, store.SessionInputQueueInsert{}, fmt.Errorf(
			"store: admitted %s mode %q must be %q",
			kind,
			admissionReq.Mode,
			mode,
		)
	}
	if err := validateCallerOwnedQueueIdentity(queueReq); err != nil {
		return store.SessionPromptAdmissionRequest{}, store.SessionInputQueueInsert{}, err
	}
	return admissionReq, queueReq, nil
}

func claimOrReplayAdmittedSessionInput(
	ctx context.Context,
	exec globalSQLExecutor,
	req store.SessionPromptAdmissionRequest,
	result *admittedSessionInputResult,
) (store.SessionPromptAdmission, bool, error) {
	existing, found, err := findPromptAdmissionReplay(ctx, exec, req)
	if err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	if found && existing.State == store.SessionPromptAdmissionCompleted {
		if existing.Result == nil {
			return store.SessionPromptAdmission{}, false, store.ErrSessionPromptAdmissionInProgress
		}
		entry, err := getSessionInputQueueEntry(ctx, exec, existing.SessionID, existing.Result.QueueEntryID)
		if err != nil {
			return store.SessionPromptAdmission{}, false, err
		}
		result.admission = existing
		result.entry = entry
		result.position = existing.Result.QueuePosition
		return existing, true, nil
	}
	if found {
		return existing, false, nil
	}
	claimed, _, err := claimSessionPromptAdmission(ctx, exec, req)
	return claimed, false, err
}

func cancelPriorAdmittedSessionSteers(
	ctx context.Context,
	exec globalSQLExecutor,
	queueReq store.SessionInputQueueInsert,
	now time.Time,
) ([]string, error) {
	nowRaw := store.FormatTimestamp(now)
	normalized := queueReq.Normalize()
	ids, err := sqlcgen.New(exec).CancelPriorSessionSteers(
		ctx,
		sqlcgen.CancelPriorSessionSteersParams{
			ReplacementID: sql.NullString{
				String: queueReq.ID,
				Valid:  queueReq.Supersede && queueReq.OriginClass == store.SessionInputOriginClassAgent,
			},
			CanceledStatus:  store.SessionInputQueueStatusCanceled,
			CanceledAt:      nullableSessionTime(now),
			UpdatedAt:       nowRaw,
			SessionID:       queueReq.SessionID,
			SteerMode:       store.SessionInputQueueModeSteer,
			QueuedStatus:    store.SessionInputQueueStatusQueued,
			OriginSenderKey: normalized.SteerSenderKey(),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: cancel prior admitted session steer: %w", err)
	}
	return ids, nil
}

// cancelSupersededAgentSessionInputs runs only for an agent send that asked to supersede. It frees the
// sender's older undispatched entries before the cap check so the replacement always fits.
func cancelSupersededAgentSessionInputs(
	ctx context.Context,
	exec globalSQLExecutor,
	queueReq store.SessionInputQueueInsert,
	now time.Time,
) ([]string, error) {
	normalized := queueReq.Normalize()
	if !normalized.Supersede || normalized.OriginClass != store.SessionInputOriginClassAgent ||
		normalized.OriginSenderKey == "" {
		return nil, nil
	}
	ids, err := sqlcgen.New(exec).CancelSupersededAgentSessionInputs(
		ctx,
		sqlcgen.CancelSupersededAgentSessionInputsParams{
			ReplacementID:   sql.NullString{String: normalized.ID, Valid: true},
			Now:             nullableSessionTime(now),
			SessionID:       normalized.SessionID,
			OriginSenderKey: normalized.OriginSenderKey,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: cancel superseded session input: %w", err)
	}
	return ids, nil
}

func queuedPromptAdmissionResult(
	entry *store.SessionInputQueueEntry,
	position int,
	canceled int,
) store.SessionPromptAdmissionResult {
	status := store.SessionPromptResultStatusQueued
	if entry.Mode == store.SessionInputQueueModeInterrupt {
		status = store.SessionPromptResultStatusInterrupting
	}
	return store.SessionPromptAdmissionResult{
		Status:                status,
		Mode:                  entry.Mode,
		QueueEntryID:          entry.ID,
		QueuePosition:         position,
		QueueGeneration:       entry.SessionGeneration,
		Delivery:              entry.Delivery,
		PreviousTurnID:        entry.TargetTurnID,
		CanceledQueuedEntries: canceled,
	}
}

// stagedPromptAdmissionResult freezes the accepted guidance and its target before native reservation.
func stagedPromptAdmissionResult(
	entry *store.SessionInputQueueEntry,
	canceled int,
) store.SessionPromptAdmissionResult {
	return store.SessionPromptAdmissionResult{
		Status:                store.SessionPromptResultStatusSteering,
		Mode:                  store.SessionInputQueueModeSteer,
		QueueEntryID:          entry.ID,
		QueueGeneration:       entry.SessionGeneration,
		Delivery:              entry.Delivery,
		PreviousTurnID:        entry.TargetTurnID,
		CanceledQueuedEntries: canceled,
	}
}

func findPromptAdmissionReplay(
	ctx context.Context,
	exec globalSQLExecutor,
	req store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, bool, error) {
	row, err := sqlcgen.New(exec).GetSessionPromptAdmissionByIdempotencyKey(
		ctx,
		sqlcgen.GetSessionPromptAdmissionByIdempotencyKeyParams{
			WorkspaceID:    req.WorkspaceID,
			SessionID:      req.SessionID,
			IdempotencyKey: req.IdempotencyKey,
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionPromptAdmission{}, false, nil
	}
	if err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	admission, err := sessionPromptAdmissionFromGenerated(&row)
	if err != nil {
		return store.SessionPromptAdmission{}, false, err
	}
	admission, err = classifyPromptAdmissionReplay(admission, req)
	return admission, true, err
}

func bindQueueAdmission(
	req store.SessionInputQueueInsert,
	admission store.SessionPromptAdmission,
) store.SessionInputQueueInsert {
	req.PromptAdmissionID = admission.ID
	req.MessageID = admission.MessageID
	req.IdempotencyKey = admission.IdempotencyKey
	req.TurnID = admission.TurnID
	req.EventID = admission.EventID
	req.Text = admission.AuthoredText
	req.Runtime = new(admission.Runtime.Value())
	req.SkillInvocations = append([]commandpkg.Invocation(nil), admission.SkillInvocations...)
	req.MentionsJSON = admission.MentionsJSON
	req.BrowserAnnotationsJSON = admission.BrowserAnnotationsJSON
	req.HumanIngress = admission.HumanIngress
	req.AppIngress = admission.AppIngress
	req.Origin = append(req.Origin[:0:0], admission.Origin...)
	// The bound admission origin decides the dispatch class and sender.
	req.OriginClass, req.OriginSessionID = "", ""
	req.OriginSenderKey = admission.OriginSenderKey
	if req.HumanSpawnOrigin {
		req.OriginClass = store.SessionInputOriginClassHuman
	}
	req.Attachments = append([]store.SessionInputAttachment(nil), admission.Attachments...)
	return req
}
