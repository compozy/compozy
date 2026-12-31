package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// insertRefusedTurnInputTx stores the wait row of a refused turn. A new row also returns the followers of
// the turn to the queue behind it. A second insert for the same turn restores nothing.
func insertRefusedTurnInputTx(
	ctx context.Context,
	exec globalSQLExecutor,
	normalized store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	refused := normalized.Refused
	if refused != nil {
		head, found, err := refusedInputRow(ctx, exec, &normalized, refused.HeadID)
		if err != nil {
			return store.SessionInputQueueEntry{}, false, err
		}
		if found {
			normalized.Priority = head.Priority
			normalized.TaskRunID = head.TaskRunID
			normalized.RunGeneration = head.RunGeneration
		}
	}
	queries := sqlcgen.New(exec)
	entry, created, err := insertQuotaWaitInputTx(ctx, exec, queries, normalized)
	if err != nil || !created || refused == nil {
		return entry, created, err
	}
	for index, follower := range refused.Followers {
		row, found, err := refusedInputRow(ctx, exec, &normalized, follower.EntryID)
		if err != nil {
			return store.SessionInputQueueEntry{}, false, err
		}
		if !found || row.SessionGeneration != entry.SessionGeneration {
			continue
		}
		// The queue sorts by time, so each follower stays behind the wait row in its dispatch order.
		enqueuedAt := entry.EnqueuedAt.Add(time.Duration(index + 1))
		insert := restoredFollowerInsert(&row, follower, normalized.QuotaWait.SourceTurnID, enqueuedAt)
		if err := insert.Validate(); err != nil {
			return store.SessionInputQueueEntry{}, false, fmt.Errorf("store: restore refused input: %w", err)
		}
		if _, err := insertSessionInputQueueEntry(ctx, exec, insert); err != nil {
			return store.SessionInputQueueEntry{}, false, fmt.Errorf("store: restore refused input: %w", err)
		}
		// The claim of the refused turn already counted this message as an unattended turn.
		if _, err := queries.MarkSessionInputUnattendedCounted(ctx, insert.ID); err != nil {
			return store.SessionInputQueueEntry{}, false, fmt.Errorf("store: mark restored input counted: %w", err)
		}
	}
	return entry, true, nil
}

// refusedInputRow reads a row that the refused turn consumed. A released row is in the queue already, and a
// canceled or failed row must not run again, so both report false.
func refusedInputRow(
	ctx context.Context,
	exec globalSQLExecutor,
	wait *store.SessionInputQueueInsert,
	entryID string,
) (store.SessionInputQueueEntry, bool, error) {
	if entryID == "" {
		return store.SessionInputQueueEntry{}, false, nil
	}
	row, err := getSessionInputQueueEntry(ctx, exec, wait.SessionID, entryID)
	if errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		return store.SessionInputQueueEntry{}, false, nil
	}
	if err != nil {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf("store: read refused input: %w", err)
	}
	consumed := row.Status == store.SessionInputQueueStatusDispatching ||
		row.Status == store.SessionInputQueueStatusSent
	return row, consumed, nil
}

func restoredFollowerInsert(
	row *store.SessionInputQueueEntry,
	follower store.SessionInputRefusedFollower,
	sourceTurnID string,
	enqueuedAt time.Time,
) store.SessionInputQueueInsert {
	insert := store.SessionInputQueueInsert{
		ID:                     follower.RestoredID,
		SessionID:              row.SessionID,
		MessageID:              store.RestoredInputMessageID(cmp.Or(row.OriginalMessageID(), row.ID), sourceTurnID),
		RestoredTurnID:         sourceTurnID,
		Priority:               row.Priority,
		OwnerKind:              row.OwnerKind,
		SyntheticPrompt:        row.SyntheticPrompt.Clone(),
		Mode:                   store.SessionInputQueueModeQueue,
		Delivery:               store.SessionInputDeliveryAfterTurn,
		Text:                   row.Text,
		Runtime:                &row.Runtime,
		SkillInvocations:       row.SkillInvocations,
		MentionsJSON:           row.MentionsJSON,
		BrowserAnnotationsJSON: row.BrowserAnnotationsJSON,
		HumanIngress:           row.HumanIngress,
		AppIngress:             row.AppIngress,
		Origin:                 row.Origin,
		OriginClass:            row.OriginClass,
		OriginSessionID:        row.OriginSessionID,
		OriginSenderKey:        row.OriginSenderKey,
		Attachments:            row.Attachments,
		SessionGeneration:      row.SessionGeneration,
		TaskRunID:              row.TaskRunID,
		RunGeneration:          row.RunGeneration,
		QueueCap:               1,
		Now:                    enqueuedAt,
	}
	if row.OwnerKind == store.SessionInputOwnerSynthetic {
		insert.TurnID = follower.TurnID
	}
	return insert
}

// cancelRestoredFollowersTx cancels the queued followers of a turn that completed after its wait row.
func cancelRestoredFollowersTx(
	ctx context.Context,
	queries *sqlcgen.Queries,
	sessionID string,
	sourceTurnID string,
	nowRaw string,
) error {
	if err := queries.CancelRestoredQuotaFollowers(ctx, sqlcgen.CancelRestoredQuotaFollowersParams{
		Now:          sql.NullString{String: nowRaw, Valid: true},
		SessionID:    sessionID,
		SourceTurnID: strings.TrimSpace(sourceTurnID),
	}); err != nil {
		return fmt.Errorf("store: cancel restored followers: %w", err)
	}
	return nil
}

// RemoveQuotaWaitBySourceTurn deletes a queued wait row whose source turn continues, with the followers that
// the same write returned to the queue. A row that the operator canceled stays, with its followers.
func (g *SessionRepo) RemoveQuotaWaitBySourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (bool, error) {
	if err := g.checkReady(ctx, "remove quota wait by source turn"); err != nil {
		return false, err
	}
	target := strings.TrimSpace(sessionID)
	messageID := store.QuotaWaitMessageID(sourceTurnID)
	if target == "" || messageID == "" {
		return false, nil
	}
	var removed bool
	err := g.withImmediateTransaction(ctx, "remove quota wait by source turn", func(exec globalSQLExecutor) error {
		var err error
		removed, err = removeQuotaWaitTx(ctx, sqlcgen.New(exec), target, sourceTurnID)
		return err
	})
	if err != nil {
		return false, err
	}
	return removed, nil
}

func removeQuotaWaitTx(
	ctx context.Context,
	queries *sqlcgen.Queries,
	sessionID string,
	sourceTurnID string,
) (bool, error) {
	affected, err := queries.RemoveQuotaWaitBySourceTurn(ctx, sqlcgen.RemoveQuotaWaitBySourceTurnParams{
		SessionID: sessionID,
		MessageID: store.QuotaWaitMessageID(sourceTurnID),
	})
	if err != nil {
		return false, fmt.Errorf("store: remove quota wait by source turn: %w", err)
	}
	if affected == 0 {
		return false, nil
	}
	if err := queries.RemoveRestoredQuotaFollowers(ctx, sqlcgen.RemoveRestoredQuotaFollowersParams{
		SessionID:    sessionID,
		SourceTurnID: strings.TrimSpace(sourceTurnID),
	}); err != nil {
		return false, fmt.Errorf("store: remove restored followers: %w", err)
	}
	return true, nil
}

// replaceQueuedQuotaWaitTx makes room for the continuation of a turn that did work. The continuation keeps the
// entry ID, because the release gate refers to it. The provider already got the followers in that turn, so they
// leave the queue. A row that is not queued, or that already has the same mode and attempt, does not change.
func replaceQueuedQuotaWaitTx(
	ctx context.Context,
	queries *sqlcgen.Queries,
	normalized *store.SessionInputQueueInsert,
) error {
	wait := normalized.QuotaWait
	if wait.Mode != store.SessionInputQuotaWaitModeContinue {
		return fmt.Errorf("store: quota wait mode %q cannot replace a queued wait", wait.Mode)
	}
	row, err := queries.GetQuotaWaitSessionInputByMessage(ctx, sqlcgen.GetQuotaWaitSessionInputByMessageParams{
		SessionID: normalized.SessionID,
		MessageID: normalized.MessageID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read quota wait to replace: %w", err)
	}
	existing, err := sessionInputQueueFromGenerated(&row)
	if err != nil {
		return err
	}
	if existing.Status != store.SessionInputQueueStatusQueued || existing.QuotaWait == nil ||
		(existing.QuotaWait.Mode == wait.Mode && existing.QuotaWait.Attempt == wait.Attempt) {
		return nil
	}
	if _, err := removeQuotaWaitTx(ctx, queries, normalized.SessionID, wait.SourceTurnID); err != nil {
		return err
	}
	normalized.ID = existing.ID
	normalized.SessionGeneration = existing.SessionGeneration
	return nil
}
