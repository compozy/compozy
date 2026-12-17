package sessiondb

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

var _ store.CheckpointReader = (*ReadOnlySessionDB)(nil)
var _ store.CheckpointReader = (*readOnlyPoolLease)(nil)

func (s *ReadOnlySessionDB) ListCheckpoints(
	ctx context.Context, q string, before int64, limit int,
) ([]store.SessionCheckpoint, error) {
	if s == nil {
		return nil, errors.New("store: read-only session database is required")
	}
	return listCheckpoints(ctx, s.db, q, before, limit)
}

func (s *ReadOnlySessionDB) Checkpoint(ctx context.Context, id string) (store.SessionCheckpoint, bool, error) {
	if s == nil {
		return store.SessionCheckpoint{}, false, errors.New("store: read-only session database is required")
	}
	return lookupCheckpoint(ctx, s.db, id, "")
}

func (s *ReadOnlySessionDB) CheckpointForTurn(ctx context.Context, id string) (store.SessionCheckpoint, bool, error) {
	if s == nil {
		return store.SessionCheckpoint{}, false, errors.New("store: read-only session database is required")
	}
	return lookupCheckpoint(ctx, s.db, "", id)
}

func (s *ReadOnlySessionDB) CheckpointRefs(ctx context.Context) ([]store.SessionCheckpoint, error) {
	if s == nil {
		return nil, errors.New("store: read-only session database is required")
	}
	return checkpointRefs(ctx, s.db)
}

func (s *ReadOnlySessionDB) PendingRewind(ctx context.Context) (store.ConversationRewindResult, bool, error) {
	if s == nil || s.db == nil || ctx == nil {
		return store.ConversationRewindResult{}, false, errors.New(
			"store: pending rewind requires a database and context",
		)
	}
	return pendingRewind(ctx, s.db)
}

func (l *readOnlyPoolLease) checkpointReader() (store.CheckpointReader, error) {
	if l == nil || l.entry == nil || l.entry.recorder == nil {
		return nil, errors.New("store: read-only pool lease recorder is required")
	}
	r, ok := l.entry.recorder.(store.CheckpointReader)
	if !ok {
		return nil, errors.New("store: pooled recorder has no checkpoint reader")
	}
	return r, nil
}

func (l *readOnlyPoolLease) ListCheckpoints(
	ctx context.Context, q string, before int64, limit int,
) ([]store.SessionCheckpoint, error) {
	reader, err := l.checkpointReader()
	if err != nil {
		return nil, err
	}
	return reader.ListCheckpoints(ctx, q, before, limit)
}

func (l *readOnlyPoolLease) Checkpoint(ctx context.Context, id string) (store.SessionCheckpoint, bool, error) {
	reader, err := l.checkpointReader()
	if err != nil {
		return store.SessionCheckpoint{}, false, err
	}
	return reader.Checkpoint(ctx, id)
}

func (l *readOnlyPoolLease) CheckpointForTurn(ctx context.Context, id string) (store.SessionCheckpoint, bool, error) {
	reader, err := l.checkpointReader()
	if err != nil {
		return store.SessionCheckpoint{}, false, err
	}
	return reader.CheckpointForTurn(ctx, id)
}

func (l *readOnlyPoolLease) CheckpointRefs(ctx context.Context) ([]store.SessionCheckpoint, error) {
	reader, err := l.checkpointReader()
	if err != nil {
		return nil, err
	}
	return reader.CheckpointRefs(ctx)
}

func (l *readOnlyPoolLease) PendingRewind(ctx context.Context) (store.ConversationRewindResult, bool, error) {
	reader, err := l.checkpointReader()
	if err != nil {
		return store.ConversationRewindResult{}, false, err
	}
	return reader.PendingRewind(ctx)
}
