package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func encodeQuotaWaitJSON(wait *store.SessionInputQuotaWait) (sql.NullString, error) {
	if wait == nil {
		return sql.NullString{}, nil
	}
	encoded, err := json.Marshal(wait.Normalize())
	if err != nil {
		return sql.NullString{}, fmt.Errorf("store: encode quota wait metadata: %w", err)
	}
	return sql.NullString{String: string(encoded), Valid: true}, nil
}

func decodeQuotaWaitJSON(raw sql.NullString, entry *store.SessionInputQueueEntry) error {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil
	}
	var wait store.SessionInputQuotaWait
	if err := json.Unmarshal([]byte(raw.String), &wait); err != nil {
		return fmt.Errorf("store: decode quota wait metadata: %w", err)
	}
	entry.QuotaWait = wait.Normalize()
	return nil
}

func prepareQuotaWaitInsert(
	req store.SessionInputQueueInsert,
	sessionID string,
) (store.SessionInputQueueInsert, error) {
	normalized := req.Normalize()
	if sessionID != "" {
		normalized.SessionID = sessionID
	}
	if normalized.QuotaWait == nil {
		return store.SessionInputQueueInsert{}, errors.New("store: quota wait metadata is required")
	}
	if normalized.Mode == "" {
		normalized.Mode = store.SessionInputQueueModeQueue
	}
	if normalized.Delivery == "" {
		normalized.Delivery = store.SessionInputDeliveryAfterTurn
	}
	normalized.MessageID = store.QuotaWaitMessageID(normalized.QuotaWait.SourceTurnID)
	if normalized.QueueCap <= 0 {
		normalized.QueueCap = 1
	}
	if err := normalized.Validate(); err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	return normalized, nil
}

func insertQuotaWaitInputTx(
	ctx context.Context,
	exec globalSQLExecutor,
	queries *sqlcgen.Queries,
	normalized store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	existing, lookupErr := queries.GetQuotaWaitSessionInputByMessage(
		ctx,
		sqlcgen.GetQuotaWaitSessionInputByMessageParams{
			SessionID: normalized.SessionID,
			MessageID: normalized.MessageID,
		},
	)
	if lookupErr == nil {
		entry, err := sessionInputQueueFromGenerated(&existing)
		return entry, false, err
	}
	if !errors.Is(lookupErr, sql.ErrNoRows) {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf(
			"store: lookup existing quota wait input: %w",
			lookupErr,
		)
	}
	if normalized.SessionGeneration == 0 {
		gen, genErr := queries.GetSessionInputGeneration(ctx, normalized.SessionID)
		if genErr != nil {
			if errors.Is(genErr, sql.ErrNoRows) {
				return store.SessionInputQueueEntry{}, false, fmt.Errorf(
					"%w: %s", store.ErrSessionNotFound, normalized.SessionID,
				)
			}
			return store.SessionInputQueueEntry{}, false, fmt.Errorf("store: read session input generation: %w", genErr)
		}
		normalized.SessionGeneration = gen
	}
	inserted, insertErr := insertSessionInputQueueEntry(ctx, exec, normalized)
	if insertErr != nil {
		if isSQLiteUniqueConstraint(insertErr) {
			row, retryErr := queries.GetQuotaWaitSessionInputByMessage(
				ctx,
				sqlcgen.GetQuotaWaitSessionInputByMessageParams{
					SessionID: normalized.SessionID,
					MessageID: normalized.MessageID,
				},
			)
			if retryErr == nil {
				entry, err := sessionInputQueueFromGenerated(&row)
				return entry, false, err
			}
		}
		return store.SessionInputQueueEntry{}, false, insertErr
	}
	return inserted, true, nil
}

// EnqueueQuotaWaitInput persists one provider-quota wait row. Duplicate inserts for the same
// (session_id, "quota:" + source_turn_id) return the existing row without creating a second one. An insert with
// ReplaceQueuedWait replaces a queued row in the same transaction, and created then reports the new content.
func (g *SessionRepo) EnqueueQuotaWaitInput(
	ctx context.Context,
	req store.SessionInputQueueInsert,
) (entry store.SessionInputQueueEntry, created bool, err error) {
	if err := g.checkReady(ctx, "enqueue quota wait input"); err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	normalized, err := prepareQuotaWaitInsert(req, "")
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}

	err = g.withImmediateTransaction(ctx, "enqueue quota wait input", func(exec globalSQLExecutor) error {
		insert := normalized
		if insert.ReplaceQueuedWait {
			if replaceErr := replaceQueuedQuotaWaitTx(ctx, sqlcgen.New(exec), &insert); replaceErr != nil {
				return replaceErr
			}
		}
		inserted, wasCreated, insertErr := insertRefusedTurnInputTx(ctx, exec, insert)
		if insertErr != nil {
			return insertErr
		}
		entry = inserted
		created = wasCreated
		return nil
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	return entry, created, nil
}

// ReplaceDispatchingQuotaWaitInput atomically transitions one dispatching quota wait row to canceled
// and, when replacement is non-nil, inserts the replacement queued row in the same SQLite transaction.
// It never returns the old row to queued and returns store.ErrSessionInputQueueEntryNotFound if entryID
// is no longer dispatching (for example after a concurrent stop or archive).
func (g *SessionRepo) ReplaceDispatchingQuotaWaitInput(
	ctx context.Context,
	sessionID string,
	entryID string,
	replacement *store.SessionInputQueueInsert,
	now time.Time,
) (entry store.SessionInputQueueEntry, err error) {
	if err := g.checkReady(ctx, "replace dispatching quota wait input"); err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	target := strings.TrimSpace(sessionID)
	oldID := strings.TrimSpace(entryID)
	if target == "" || oldID == "" {
		return store.SessionInputQueueEntry{}, errors.New("store: session id and queue entry id are required")
	}
	if now.IsZero() {
		now = g.now()
	}
	var normalized store.SessionInputQueueInsert
	if replacement != nil {
		normalized, err = prepareQuotaWaitInsert(*replacement, target)
		if err != nil {
			return store.SessionInputQueueEntry{}, err
		}
		if normalized.ID == oldID {
			return store.SessionInputQueueEntry{}, errors.New("store: replacement queue entry id must be new")
		}
	}
	nowRaw := store.FormatTimestamp(now.UTC())
	err = g.withImmediateTransaction(ctx, "replace dispatching quota wait input", func(exec globalSQLExecutor) error {
		existing, getErr := getSessionInputQueueEntry(ctx, exec, target, oldID)
		if getErr != nil {
			return getErr
		}
		if existing.QuotaWait == nil || existing.Status != store.SessionInputQueueStatusDispatching {
			return fmt.Errorf("%w: %s", store.ErrSessionInputQueueEntryNotFound, oldID)
		}
		queries := sqlcgen.New(exec)
		if cancelErr := queries.CancelSessionInput(ctx, sqlcgen.CancelSessionInputParams{
			CanceledStatus: store.SessionInputQueueStatusCanceled,
			Now:            nullableSessionTime(now),
			UpdatedAt:      nowRaw,
			ID:             oldID,
			SessionID:      target,
		}); cancelErr != nil {
			return fmt.Errorf("store: cancel replaced dispatching quota wait input: %w", cancelErr)
		}
		if replacement == nil {
			return nil
		}
		inserted, wasCreated, insertErr := insertQuotaWaitInputTx(ctx, exec, queries, normalized)
		if insertErr != nil {
			return insertErr
		}
		if !wasCreated && inserted.Status != store.SessionInputQueueStatusQueued {
			return fmt.Errorf(
				"store: replacement quota wait message id %q already exists with status %q",
				normalized.MessageID,
				inserted.Status,
			)
		}
		entry = inserted
		return nil
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	return entry, nil
}

// ListPendingQuotaWaitInputsForSession returns queued or dispatching quota wait rows for one session.
func (g *SessionRepo) ListPendingQuotaWaitInputsForSession(
	ctx context.Context,
	sessionID string,
) ([]store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "list pending quota wait inputs for session"); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return nil, errors.New("store: session id is required")
	}
	rows, err := g.readQueries.ListPendingQuotaWaitInputsForSession(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("store: list pending quota wait inputs: %w", err)
	}
	return sessionInputQueuesFromGenerated(rows)
}

// ListPendingQuotaWaitInputs returns all queued or dispatching quota wait rows across unarchived sessions.
func (g *SessionRepo) ListPendingQuotaWaitInputs(ctx context.Context) ([]store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "list pending quota wait inputs"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPendingQuotaWaitInputs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list pending quota wait inputs: %w", err)
	}
	return sessionInputQueuesFromGenerated(rows)
}

// ListStoppedQuotaWaitSessionIDs returns unarchived stopped sessions that still have queued quota
// wait rows.
func (g *SessionRepo) ListStoppedQuotaWaitSessionIDs(ctx context.Context) ([]string, error) {
	if err := g.checkReady(ctx, "list stopped quota wait sessions"); err != nil {
		return nil, err
	}
	ids, err := g.readQueries.ListStoppedQuotaWaitSessionIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list stopped quota wait sessions: %w", err)
	}
	return ids, nil
}

// CancelPendingQuotaWaitInputs atomically cancels queued quota wait rows for a session.
// An empty mode cancels both replay and continue rows. Rows already dispatching or sent are untouched.
func (g *SessionRepo) CancelPendingQuotaWaitInputs(
	ctx context.Context,
	sessionID string,
	mode string,
	now time.Time,
) ([]store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "cancel pending quota wait inputs"); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return nil, errors.New("store: session id is required")
	}
	if now.IsZero() {
		now = g.now()
	}
	nowRaw := store.FormatTimestamp(now.UTC())
	var canceled []store.SessionInputQueueEntry
	err := g.withImmediateTransaction(ctx, "cancel pending quota wait inputs", func(exec globalSQLExecutor) error {
		rows, cancelErr := sqlcgen.New(exec).
			CancelPendingQuotaWaitInputs(ctx, sqlcgen.CancelPendingQuotaWaitInputsParams{
				Now:       sql.NullString{String: nowRaw, Valid: true},
				SessionID: target,
				Mode:      strings.TrimSpace(mode),
			})
		if cancelErr != nil {
			return fmt.Errorf("store: cancel pending quota wait inputs: %w", cancelErr)
		}
		entries, scanErr := sessionInputQueuesFromGenerated(rows)
		if scanErr != nil {
			return scanErr
		}
		canceled = entries
		return nil
	})
	if err != nil {
		return nil, err
	}
	return canceled, nil
}

// CancelLifecycleQuotaWaitInputs cancels queued or dispatching quota wait rows before a stop, archive, or delete.
func (g *SessionRepo) CancelLifecycleQuotaWaitInputs(
	ctx context.Context,
	sessionID string,
	now time.Time,
) ([]store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "cancel lifecycle quota wait inputs"); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return nil, errors.New("store: session id is required")
	}
	if now.IsZero() {
		now = g.now()
	}
	nowRaw := store.FormatTimestamp(now.UTC())
	var canceled []store.SessionInputQueueEntry
	err := g.withImmediateTransaction(ctx, "cancel lifecycle quota wait inputs", func(exec globalSQLExecutor) error {
		rows, cancelErr := sqlcgen.New(exec).CancelLifecycleQuotaWaitInputs(
			ctx,
			sqlcgen.CancelLifecycleQuotaWaitInputsParams{
				Now:       sql.NullString{String: nowRaw, Valid: true},
				SessionID: target,
			},
		)
		if cancelErr != nil {
			return fmt.Errorf("store: cancel lifecycle quota wait inputs: %w", cancelErr)
		}
		entries, scanErr := sessionInputQueuesFromGenerated(rows)
		if scanErr != nil {
			return scanErr
		}
		canceled = entries
		return nil
	})
	if err != nil {
		return nil, err
	}
	return canceled, nil
}

// CancelQuotaWaitBySourceTurn cancels a queued wait row created for sourceTurnID if the turn completed, with
// the followers that the same write returned to the queue. The result reports the wait row only.
func (g *SessionRepo) CancelQuotaWaitBySourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
	now time.Time,
) (bool, error) {
	if err := g.checkReady(ctx, "cancel quota wait by source turn"); err != nil {
		return false, err
	}
	target := strings.TrimSpace(sessionID)
	messageID := store.QuotaWaitMessageID(sourceTurnID)
	if target == "" || messageID == "" {
		return false, nil
	}
	if now.IsZero() {
		now = g.now()
	}
	nowRaw := store.FormatTimestamp(now.UTC())
	var affected int64
	err := g.withImmediateTransaction(ctx, "cancel quota wait by source turn", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		n, cancelErr := queries.CancelQuotaWaitBySourceTurn(ctx, sqlcgen.CancelQuotaWaitBySourceTurnParams{
			Now:       sql.NullString{String: nowRaw, Valid: true},
			SessionID: target,
			MessageID: messageID,
		})
		if cancelErr != nil {
			return fmt.Errorf("store: cancel quota wait by source turn: %w", cancelErr)
		}
		affected = n
		return cancelRestoredFollowersTx(ctx, queries, target, sourceTurnID, nowRaw)
	})
	return affected > 0, err
}

// HasQuotaWaitForSourceTurn reports whether any quota wait row exists for sourceTurnID.
func (g *SessionRepo) HasQuotaWaitForSourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (bool, error) {
	_, found, err := g.GetQuotaWaitForSourceTurn(ctx, sessionID, sourceTurnID)
	return found, err
}

// GetQuotaWaitForSourceTurn returns the quota wait row of sourceTurnID in any status.
func (g *SessionRepo) GetQuotaWaitForSourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (store.SessionInputQueueEntry, bool, error) {
	if err := g.checkReady(ctx, "read quota wait for source turn"); err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	target := strings.TrimSpace(sessionID)
	messageID := store.QuotaWaitMessageID(sourceTurnID)
	if target == "" || messageID == "" {
		return store.SessionInputQueueEntry{}, false, nil
	}
	row, err := g.readQueries.GetQuotaWaitSessionInputByMessage(ctx, sqlcgen.GetQuotaWaitSessionInputByMessageParams{
		SessionID: target,
		MessageID: messageID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionInputQueueEntry{}, false, nil
	}
	if err != nil {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf("store: read quota wait for source turn: %w", err)
	}
	entry, err := sessionInputQueueFromGenerated(&row)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	return entry, true, nil
}

// ListSessionInputsOfTurn returns the queue rows that turnID carried, in any status.
func (g *SessionRepo) ListSessionInputsOfTurn(
	ctx context.Context,
	sessionID string,
	turnID string,
) ([]store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "list session inputs of turn"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionInputsOfTurn(ctx, sqlcgen.ListSessionInputsOfTurnParams{
		SessionID: strings.TrimSpace(sessionID),
		TurnID:    strings.TrimSpace(turnID),
	})
	if err != nil {
		return nil, fmt.Errorf("store: list session inputs of turn: %w", err)
	}
	return sessionInputQueuesFromGenerated(rows)
}

func sessionInputQueuesFromGenerated(rows []sqlcgen.SessionInputQueue) ([]store.SessionInputQueueEntry, error) {
	entries := make([]store.SessionInputQueueEntry, 0, len(rows))
	for i := range rows {
		entry, err := sessionInputQueueFromGenerated(&rows[i])
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

var _ store.SessionInputQuotaWaitStore = (*SessionRepo)(nil)

// UpdateQuotaWaitRoute leaves a claimed, replaced or canceled turn untouched.
func (g *SessionRepo) UpdateQuotaWaitRoute(ctx context.Context, sessionID, entryID string,
	before, after *store.SessionInputQuotaWait) (bool, error) {
	if err := g.checkReady(ctx, "update quota wait route"); err != nil {
		return false, err
	}
	previous, err := encodeQuotaWaitJSON(before)
	if err != nil {
		return false, err
	}
	next, err := encodeQuotaWaitJSON(after)
	if err != nil {
		return false, err
	}
	count, err := g.queries.UpdateQuotaWaitRoute(ctx, sqlcgen.UpdateQuotaWaitRouteParams{
		ID: entryID, SessionID: sessionID, PreviousWait: previous, NextWait: next,
	})
	if err != nil {
		return false, fmt.Errorf("store: update quota wait route: %w", err)
	}
	return count == 1, nil
}
