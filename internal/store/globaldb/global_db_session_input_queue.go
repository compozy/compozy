package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const sessionInputGenerationColumn = "input_generation"

// EnqueueSessionInput appends one queued operator input entry under the configured cap.
func (g *SessionRepo) EnqueueSessionInput(
	ctx context.Context,
	req store.SessionInputQueueInsert,
) (entry store.SessionInputQueueEntry, position int, err error) {
	if err := g.checkReady(ctx, "enqueue session input"); err != nil {
		return store.SessionInputQueueEntry{}, 0, err
	}
	normalized := req.Normalize()
	if normalized.Mode == "" {
		normalized.Mode = store.SessionInputQueueModeQueue
	}
	if normalized.Delivery == "" {
		normalized.Delivery = store.SessionInputDeliveryAfterTurn
	}
	if err := normalized.Validate(); err != nil {
		return store.SessionInputQueueEntry{}, 0, err
	}
	if err := validateCallerOwnedQueueIdentity(normalized); err != nil {
		return store.SessionInputQueueEntry{}, 0, err
	}

	err = g.withImmediateTransaction(ctx, "enqueue session input", func(exec globalSQLExecutor) error {
		if err := guardLoopOwnedInput(ctx, sqlcgen.New(exec), normalized); err != nil {
			return err
		}
		if normalized.OwnerKind == store.SessionInputOwnerSynthetic && normalized.MessageID != "" {
			existing, lookupErr := sqlcgen.New(exec).GetSyntheticSessionInputByMessage(
				ctx,
				sqlcgen.GetSyntheticSessionInputByMessageParams{
					SessionID: normalized.SessionID,
					MessageID: normalized.MessageID,
				},
			)
			if lookupErr == nil {
				entry, lookupErr = sessionInputQueueFromGenerated(&existing)
				return lookupErr
			}
			if !errors.Is(lookupErr, sql.ErrNoRows) {
				return lookupErr
			}
			if err := guardCredentialWake(ctx, exec, normalized.SessionID, normalized.MessageID); err != nil {
				return err
			}
		}
		if normalized.CoalesceBounds() != nil {
			merged, ok, mergeErr := coalesceSessionInput(ctx, exec, normalized)
			if mergeErr != nil || ok {
				entry = merged
				return mergeErr
			}
		} else if capErr := checkSessionInputQueueCap(ctx, exec, normalized); capErr != nil {
			return capErr
		}
		inserted, insertErr := insertSessionInputQueueEntry(ctx, exec, normalized)
		if insertErr != nil {
			return insertErr
		}
		rank, rankErr := sessionInputQueuePosition(ctx, exec, normalized.SessionID, inserted.ID)
		if rankErr != nil {
			return rankErr
		}
		entry = inserted
		position = rank
		return nil
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, 0, err
	}
	g.observeHeldInstanceInput(ctx, &entry)
	return entry, position, nil
}

// guardLoopOwnedInput requires an active instance session for the input of a loop task.
func guardLoopOwnedInput(ctx context.Context, q *sqlcgen.Queries, req store.SessionInputQueueInsert) error {
	loopOwned, err := loopOwnedTask(ctx, q, req.TaskRunID)
	if err != nil || !loopOwned {
		return err
	}
	return requireInstanceSessionActive(ctx, q, req.SessionID)
}

// StageSessionSteer replaces any active staged steer entry for the session.
func (g *SessionRepo) StageSessionSteer(
	ctx context.Context,
	req store.SessionInputQueueInsert,
) (entry store.SessionInputQueueEntry, err error) {
	if err := g.checkReady(ctx, "stage session steer"); err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	normalized := req.Normalize()
	normalized.Mode = store.SessionInputQueueModeSteer
	normalized.Delivery = store.SessionInputDeliveryInterruptThenPrompt
	if err := normalized.Validate(); err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	if err := validateCallerOwnedQueueIdentity(normalized); err != nil {
		return store.SessionInputQueueEntry{}, err
	}

	err = g.withImmediateTransaction(ctx, "stage session steer", func(exec globalSQLExecutor) error {
		nowRaw := store.FormatTimestamp(normalized.Now)
		superseded, cancelErr := sqlcgen.New(exec).CancelPriorSessionSteers(ctx, sqlcgen.CancelPriorSessionSteersParams{
			CanceledStatus: store.SessionInputQueueStatusCanceled, CanceledAt: nullableSessionTime(normalized.Now),
			UpdatedAt: nowRaw, SessionID: normalized.SessionID, SteerMode: store.SessionInputQueueModeSteer,
			QueuedStatus: store.SessionInputQueueStatusQueued, OriginSenderKey: normalized.SteerSenderKey(),
		})
		if cancelErr != nil {
			return fmt.Errorf("store: cancel prior session steer input: %w", cancelErr)
		}
		inserted, insertErr := insertSessionInputQueueEntry(ctx, exec, normalized)
		if insertErr != nil {
			return insertErr
		}
		inserted.SupersededIDs = superseded
		entry = inserted
		return nil
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	return entry, nil
}

func validateCallerOwnedQueueIdentity(req store.SessionInputQueueInsert) error {
	if req.PromptAdmissionID != "" || (req.MessageID != "" && req.OwnerKind != store.SessionInputOwnerSynthetic) ||
		req.IdempotencyKey != "" ||
		(req.TurnID != "" && req.OwnerKind != store.SessionInputOwnerSynthetic) ||
		req.EventID != "" || req.RestoredTurnID != "" {
		return errors.New("store: prompt admission identity is reserved for admitted session input")
	}
	return nil
}

// Peek and claim must exclude the same blocked wakes for one dispatch attempt.
func deferredWakeIDsJSON(ids []string) (string, error) {
	if len(ids) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(ids)
	return string(data), err
}

// PeekNextSessionInput returns the oldest eligible human or managed row without claiming it.
func (g *SessionRepo) PeekNextSessionInput(
	ctx context.Context,
	sessionID string,
	deferredWakeIDs ...string,
) (store.SessionInputQueueEntry, bool, error) {
	if err := g.checkReady(ctx, "peek next session input"); err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return store.SessionInputQueueEntry{}, false, errors.New("store: session id is required")
	}
	deferred, err := deferredWakeIDsJSON(deferredWakeIDs)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	row, err := g.readQueries.PeekNextSessionInput(ctx, sqlcgen.PeekNextSessionInputParams{
		Month:           agentinstance.BudgetMonth(g.now()),
		DeferredWakeIds: deferred,
		SessionID:       target, QueuedStatus: store.SessionInputQueueStatusQueued,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionInputQueueEntry{}, false, nil
	}
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	entry, err := sessionInputQueueFromGenerated(&row)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	return entry, true, nil
}

// GetSessionInputQueueEntry returns one exact queue entry for durable await/recovery.
func (g *SessionRepo) GetSessionInputQueueEntry(
	ctx context.Context,
	sessionID string,
	entryID string,
) (store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "get session input queue entry"); err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	return getSessionInputQueueEntry(ctx, g.readDB, strings.TrimSpace(sessionID), strings.TrimSpace(entryID))
}

// AdvanceSessionInputGeneration increments the session generation used to fence stale queue entries.
func (g *SessionRepo) AdvanceSessionInputGeneration(
	ctx context.Context,
	sessionID string,
	now time.Time,
) (int64, error) {
	if err := g.checkReady(ctx, "advance session input generation"); err != nil {
		return 0, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return 0, errors.New("store: session id is required")
	}
	if now.IsZero() {
		now = g.now()
	}
	nowRaw := store.FormatTimestamp(now.UTC())
	var generation int64
	err := g.withImmediateTransaction(ctx, "advance session input generation", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		affected, updateErr := queries.AdvanceSessionInputGeneration(ctx, sqlcgen.AdvanceSessionInputGenerationParams{
			UpdatedAt: nowRaw, ID: target,
		})
		if updateErr != nil {
			return fmt.Errorf("store: advance session input generation: %w", updateErr)
		}
		if affected == 0 {
			return fmt.Errorf("%w: %s", store.ErrSessionInputQueueEntryNotFound, target)
		}
		var scanErr error
		generation, scanErr = queries.GetSessionInputGeneration(ctx, target)
		if scanErr != nil {
			return fmt.Errorf("store: read session input generation: %w", scanErr)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return generation, nil
}

// CurrentSessionInputGeneration returns the persisted busy-input generation for a session.
func (g *SessionRepo) CurrentSessionInputGeneration(ctx context.Context, sessionID string) (int64, error) {
	if err := g.checkReady(ctx, "read session input generation"); err != nil {
		return 0, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return 0, errors.New("store: session id is required")
	}
	generation, err := g.readQueries.GetSessionInputGeneration(ctx, target)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("%w: %s", store.ErrSessionNotFound, target)
		}
		return 0, fmt.Errorf("store: read session input generation: %w", err)
	}
	return generation, nil
}

// SessionInputQueueSummary returns the current generation and active pending counts for one session.
func (g *SessionRepo) SessionInputQueueSummary(
	ctx context.Context,
	sessionID string,
) (summary store.SessionInputQueueSummary, err error) {
	if err := g.checkReady(ctx, "read session input queue summary"); err != nil {
		return store.SessionInputQueueSummary{}, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return store.SessionInputQueueSummary{}, errors.New("store: session id is required")
	}
	summary.SessionID = target
	rows, err := g.readQueries.ListSessionInputQueueSummary(ctx, target)
	if err != nil {
		return store.SessionInputQueueSummary{}, fmt.Errorf("store: query session input queue summary: %w", err)
	}
	if len(rows) == 0 {
		return store.SessionInputQueueSummary{}, fmt.Errorf("%w: %s", store.ErrSessionNotFound, target)
	}
	summary.Generation = rows[0].InputGeneration
	for _, row := range rows {
		count := int(row.Count)
		summary.PendingActive += count
		switch strings.TrimSpace(row.Mode) {
		case store.SessionInputQueueModeQueue:
			summary.PendingQueued += count
		case store.SessionInputQueueModeSteer:
			summary.PendingSteer += count
		}
		if row.LeaseID != "" {
			summary.PendingLeaseIDs = append(summary.PendingLeaseIDs, row.LeaseID)
			summary.PendingLeased += count
		}
	}
	return summary, nil
}

func insertSessionInputQueueEntry(
	ctx context.Context,
	exec globalSQLExecutor,
	req store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, error) {
	normalized := req.Normalize()
	if normalized.OriginClass == store.SessionInputOriginClassAgent ||
		normalized.OriginClass == store.SessionInputOriginClassHuman {
		if err := checkMoveInput(ctx, exec, normalized.SessionID); err != nil {
			return store.SessionInputQueueEntry{}, err
		}
	}
	return writeSessionInputQueueEntry(ctx, exec, &normalized)
}

// The move transaction already owns admission when it restores the original input.
func writeSessionInputQueueEntry(
	ctx context.Context,
	exec globalSQLExecutor,
	normalized *store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, error) {
	if err := guardSessionReplacement(ctx, sqlcgen.New(exec), normalized.SessionID, false); err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	params, err := encodeSessionInputQueueInsertParams(normalized)
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	if err := sqlcgen.New(exec).InsertSessionInputQueueEntry(ctx, params); err != nil {
		return store.SessionInputQueueEntry{}, fmt.Errorf("store: insert session input queue entry: %w", err)
	}
	return getSessionInputQueueEntry(ctx, exec, normalized.SessionID, normalized.ID)
}

func encodeSessionInputQueueInsertParams(
	normalized *store.SessionInputQueueInsert,
) (sqlcgen.InsertSessionInputQueueEntryParams, error) {
	nowRaw := store.FormatTimestamp(normalized.Now)
	var runGeneration sql.NullInt64
	if normalized.RunGeneration != nil {
		runGeneration = sql.NullInt64{Int64: *normalized.RunGeneration, Valid: true}
	}
	skillInvocations := append([]commandpkg.Invocation{}, normalized.SkillInvocations...)
	skillInvocationsJSON, err := json.Marshal(skillInvocations)
	if err != nil {
		return sqlcgen.InsertSessionInputQueueEntryParams{}, fmt.Errorf(
			"store: encode session input skill invocations: %w",
			err,
		)
	}
	attachmentsJSON, err := encodeSessionInputAttachments(normalized.Attachments)
	if err != nil {
		return sqlcgen.InsertSessionInputQueueEntryParams{}, err
	}
	runtimeOptionsJSON, err := encodeSessionACPOptions(
		normalized.Runtime.ACPOptions,
		"session input runtime ACP options",
	)
	if err != nil {
		return sqlcgen.InsertSessionInputQueueEntryParams{}, err
	}
	syntheticJSON, err := encodeSyntheticQueuePrompt(normalized.SyntheticPrompt)
	if err != nil {
		return sqlcgen.InsertSessionInputQueueEntryParams{}, err
	}
	quotaWaitJSON, err := encodeQuotaWaitJSON(normalized.QuotaWait)
	if err != nil {
		return sqlcgen.InsertSessionInputQueueEntryParams{}, err
	}
	return sqlcgen.InsertSessionInputQueueEntryParams{
		Priority:          int64(normalized.Priority),
		ID:                normalized.ID,
		SessionID:         normalized.SessionID,
		PromptAdmissionID: nullableSessionString(normalized.PromptAdmissionID),
		MessageID:         normalized.MessageID,
		IdempotencyKey:    normalized.IdempotencyKey,
		TurnID:            normalized.TurnID,
		TargetTurnID:      normalized.TargetTurnID,
		EventID:           normalized.EventID,
		Status:            store.SessionInputQueueStatusQueued,
		Mode:              normalized.Mode,
		Delivery:          normalized.Delivery,
		SteerDelivery: sql.NullString{
			String: string(normalized.SteerDelivery),
			Valid:  normalized.SteerDelivery != "",
		},
		Text:                   normalized.Text,
		OwnerKind:              sql.NullString{String: normalized.OwnerKind, Valid: normalized.OwnerKind != ""},
		SyntheticPromptJson:    syntheticJSON,
		QuotaWaitJson:          quotaWaitJSON,
		QuotaRestoredTurnID:    normalized.RestoredTurnID,
		SkillInvocationsJson:   string(skillInvocationsJSON),
		MentionsJson:           store.NormalizeMentionsJSON(normalized.MentionsJSON),
		BrowserAnnotationsJson: nullableSessionString(normalized.BrowserAnnotationsJSON),
		HumanIngress:           boolToInt64(normalized.HumanIngress),
		AppIngress:             boolToInt64(normalized.AppIngress),
		OriginJson:             sql.NullString{String: string(normalized.Origin), Valid: len(normalized.Origin) > 0},
		AttachmentsJson:        attachmentsJSON,
		RuntimeProvider:        normalized.Runtime.Provider,
		RuntimeModel:           normalized.Runtime.Model,
		RuntimeReasoningEffort: normalized.Runtime.ReasoningEffort,
		RuntimeSpeed:           normalized.Runtime.Speed,
		RuntimeAcpOptionsJson:  runtimeOptionsJSON,
		SessionGeneration:      normalized.SessionGeneration,
		ExecutionID:            normalized.TaskRunID,
		RunGeneration:          runGeneration,
		EnqueuedAt:             nowRaw,
		UpdatedAt:              nowRaw,
		OriginClass:            normalized.OriginClass, OriginSenderKey: normalized.OriginSenderKey,
		OriginSessionID: normalized.OriginSessionID,
	}, nil
}

// checkSessionInputQueueCap refuses an insert whose capacity pool is full.
func checkSessionInputQueueCap(
	ctx context.Context,
	exec globalSQLExecutor,
	req store.SessionInputQueueInsert,
) error {
	normalized := req.Normalize()
	count, err := countPendingSessionInputs(ctx, exec, normalized.SessionID, normalized.OriginClass)
	if err != nil {
		return err
	}
	if count >= normalized.QueueCap {
		return &store.SessionInputQueueFullError{
			SessionID: normalized.SessionID, Cap: normalized.QueueCap, Count: count,
		}
	}
	return nil
}

// sessionInputQueuePosition reports the 1-based rank of one entry in the
// pending list's dispatch order, matching what queue readers display.
func sessionInputQueuePosition(
	ctx context.Context,
	exec globalSQLExecutor,
	sessionID string,
	entryID string,
) (int, error) {
	rows, err := sqlcgen.New(exec).ListPendingSessionInputs(ctx, sqlcgen.ListPendingSessionInputsParams{
		SessionID: sessionID, QueuedStatus: store.SessionInputQueueStatusQueued,
		DispatchingStatus: store.SessionInputQueueStatusDispatching,
	})
	if err != nil {
		return 0, fmt.Errorf("store: rank pending session input: %w", err)
	}
	for index := range rows {
		if rows[index].ID == entryID {
			return index + 1, nil
		}
	}
	return 0, fmt.Errorf("%w: %s", store.ErrSessionInputQueueEntryNotFound, entryID)
}

// SyntheticSessionInputAdmitted reports whether a synthetic input with messageID was already queued,
// dispatched, or sent for the session, so a replayed wake does not start a second turn.
func (g *SessionRepo) SyntheticSessionInputAdmitted(ctx context.Context, sessionID, messageID string) (bool, error) {
	if err := g.checkReady(ctx, "read synthetic session input"); err != nil {
		return false, err
	}
	admitted, err := g.readQueries.SyntheticSessionInputAdmitted(ctx, sqlcgen.SyntheticSessionInputAdmittedParams{
		SessionID: sessionID, MessageID: messageID,
	})
	if err != nil {
		return false, fmt.Errorf("store: read synthetic session input: %w", err)
	}
	return admitted, nil
}
