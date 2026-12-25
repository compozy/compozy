package sessiondb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

// TranscriptCountThrough counts visible entries as of a cut.
func (s *SessionDB) TranscriptCountThrough(ctx context.Context, sequence int64) (int, error) {
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return 0, store.ErrClosed
	}
	count, err := sqlcgen.New(s.readDB).CountTranscriptEntriesThrough(ctx, sequence)
	return int(count), err
}

// TranscriptCountThrough counts visible entries as of a cut.
func (s *ReadOnlySessionDB) TranscriptCountThrough(ctx context.Context, sequence int64) (int, error) {
	count, err := sqlcgen.New(s.db).CountTranscriptEntriesThrough(ctx, sequence)
	return int(count), err
}

func (l *readOnlyPoolLease) TranscriptCountThrough(ctx context.Context, sequence int64) (int, error) {
	counter, ok := l.entry.recorder.(interface {
		TranscriptCountThrough(context.Context, int64) (int, error)
	})
	if !ok {
		return 0, errors.New("store: pooled recorder cannot count transcript entries")
	}
	return counter.TranscriptCountThrough(ctx, sequence)
}

func (s *SessionDB) LastReplyRevision(ctx context.Context) (int64, error) {
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return 0, store.ErrClosed
	}
	return lastReplyRevision(ctx, s.readDB)
}

func (s *ReadOnlySessionDB) LastReplyRevision(ctx context.Context) (int64, error) {
	return lastReplyRevision(ctx, s.db)
}

func (l *readOnlyPoolLease) LastReplyRevision(ctx context.Context) (int64, error) {
	reader, ok := l.entry.recorder.(interface {
		LastReplyRevision(context.Context) (int64, error)
	})
	if !ok {
		return 0, errors.New("store: pooled recorder cannot read the last reply")
	}
	return reader.LastReplyRevision(ctx)
}

func lastReplyRevision(ctx context.Context, db *sql.DB) (int64, error) {
	revision, err := sqlcgen.New(db).LastReplyRevision(ctx, transcriptWhitespace)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}
