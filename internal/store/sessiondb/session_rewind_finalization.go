package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

type rewindFinalization struct {
	key         string
	generation  int64
	maxSequence int64
}

// NeedsRewindRecovery checks an owned history before a writer can upgrade it.
// Only this probe reads receipt data from an earlier schema. It never lends the reader.
func NeedsRewindRecovery(
	ctx context.Context, owner store.SessionDBOwner, path string,
) (pending bool, retErr error) {
	reader, err := openSessionDBReadOnlyWithRetry(
		ctx, owner, path, openReadOnlyForInspection, store.IsSQLiteBusy, newReadOnlyOpenConfig(nil),
	)
	if err != nil {
		return false, err
	}
	defer func() { retErr = errors.Join(retErr, reader.Close(ctx)) }()
	status, err := store.Status(ctx, reader.db, MigrationStream())
	if err != nil {
		return false, err
	}
	if status.Version <= 0 || status.Version != int64(status.AppliedCount) {
		return false, fmt.Errorf("store: incomplete session migration history at version %d", status.Version)
	}
	const (
		receiptsVersion     = 6
		finalizationVersion = 14
	)
	queries := sqlcgen.New(reader.db)
	switch {
	case status.Version < receiptsVersion:
		return false, nil
	case status.Version < finalizationVersion:
		// Migration 14 treats the matching audit event as proof of completion.
		return queries.HasUnauditedRewind(ctx)
	default:
		return queries.HasUnfinalizedRewind(ctx)
	}
}

func (s *SessionDB) PendingRewind(ctx context.Context) (store.ConversationRewindResult, bool, error) {
	if s == nil || ctx == nil {
		return store.ConversationRewindResult{}, false, errors.New(
			"store: pending rewind requires a database and context",
		)
	}
	return pendingRewind(ctx, s.readDB)
}

func pendingRewind(ctx context.Context, db *sql.DB) (store.ConversationRewindResult, bool, error) {
	row, err := sqlcgen.New(db).GetPendingConversationRewind(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ConversationRewindResult{}, false, nil
	}
	if err != nil {
		return store.ConversationRewindResult{}, false, fmt.Errorf("store: read pending rewind: %w", err)
	}
	result, err := conversationRewindResultFromReceipt(row)
	return result, err == nil, err
}

func (s *SessionDB) FinalizeRewind(ctx context.Context, key string, generation, maxSequence int64) error {
	if s == nil || ctx == nil {
		return errors.New("store: rewind finalization requires a database and context")
	}
	if strings.TrimSpace(key) == "" || generation < 0 || maxSequence < 0 {
		return errors.New("store: invalid rewind key or coordinates")
	}
	return s.enqueueWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWriteRewindFinalization, result: make(chan sessionWriteResult, 1),
		finalize: &rewindFinalization{key: key, generation: generation, maxSequence: maxSequence},
	})
}

func (s *SessionDB) writeRewindFinalization(ctx context.Context, f *rewindFinalization) error {
	return store.ExecuteWrite(ctx, s.db, func(ctx context.Context, tx *store.WriteTx) error {
		count, err := sqlcgen.New(tx).FinalizeConversationRewind(ctx, sqlcgen.FinalizeConversationRewindParams{
			IdempotencyKey: f.key, FinalGeneration: f.generation, FinalMaxSequence: f.maxSequence,
		})
		if err != nil {
			return fmt.Errorf("store: finalize conversation rewind: %w", err)
		}
		if count != 1 {
			return store.ErrConversationRewindFenceConflict
		}
		return nil
	})
}

func (s *SessionDB) RewindBarrier(ctx context.Context) error {
	if s == nil || ctx == nil {
		return errors.New("store: rewind barrier requires a database and context")
	}
	return s.enqueueWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWriteRewindBarrier, result: make(chan sessionWriteResult, 1),
	})
}
