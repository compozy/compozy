package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcript/historycache"
)

var errTranscriptProjectionUnavailable = errors.New(
	"session: event recorder does not expose the materialized transcript projection",
)

// TranscriptPage returns one bounded materialized transcript window.
func (m *Manager) TranscriptPage(
	ctx context.Context,
	id string,
	query transcript.PageQuery,
) (transcript.Page, error) {
	target := strings.TrimSpace(id)
	var page transcript.Page
	err := m.withTranscriptHistory(ctx, target, func(reader transcript.Reader, history historycache.Read) error {
		query.History = nil
		if !query.PartHeaders && !query.MetadataOnly && query.ThroughSequence == nil {
			query.History = history
		}
		var readErr error
		page, readErr = reader.TranscriptPage(ctx, query)
		page.Epoch = history.Epoch
		return readErr
	})
	if err != nil {
		return transcript.Page{}, err
	}
	return page, nil
}

// TranscriptChanges returns materialized entries shaped after an event cursor.
func (m *Manager) TranscriptChanges(
	ctx context.Context,
	id string,
	query transcript.ChangeQuery,
) (transcript.ChangePage, error) {
	target := strings.TrimSpace(id)
	var page transcript.ChangePage
	err := m.withTranscriptHistory(ctx, target, func(reader transcript.Reader, history historycache.Read) error {
		query.History = history
		if query.PatchBase != nil && query.PatchBase.Epoch != history.Epoch {
			query.PatchBase = nil
		}
		var readErr error
		page, readErr = reader.TranscriptChanges(ctx, query)
		page.Epoch = history.Epoch
		return readErr
	})
	if err != nil {
		return transcript.ChangePage{}, err
	}
	return page, nil
}

// HistoryCacheBytes reports the current charge against the shared transcript budget.
func (m *Manager) HistoryCacheBytes() int64 {
	return m.historyCache.Bytes()
}

func (m *Manager) historyRevision() uint64 {
	return m.historyCache.Revision()
}

func (m *Manager) withTranscriptHistory(
	ctx context.Context,
	sessionID string,
	read func(transcript.Reader, historycache.Read) error,
) error {
	return m.readTranscript(ctx, sessionID, func(reader transcript.Reader, revision uint64) error {
		epoch, err := m.storedTranscriptEpoch(ctx, sessionID)
		if err != nil {
			return err
		}
		return read(
			reader,
			historycache.Read{Cache: &m.historyCache, SessionID: sessionID, Epoch: epoch, Revision: revision},
		)
	})
}

func (m *Manager) withTranscriptReader(
	ctx context.Context,
	sessionID string,
	read func(transcript.Reader) error,
) error {
	if read == nil {
		return errors.New("session: transcript read callback is required")
	}
	return m.readTranscript(ctx, sessionID, func(reader transcript.Reader, _ uint64) error { return read(reader) })
}

func (m *Manager) readTranscript(
	ctx context.Context,
	sessionID string,
	read func(transcript.Reader, uint64) error,
) error {
	if ctx == nil {
		return errors.New("session: transcript context is required")
	}
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("session: transcript session id is required")
	}
	retriedClosed := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		revision := m.historyRevision()
		recorder, cleanup, err := m.openQueryRecorder(ctx, sessionID)
		if err != nil {
			return err
		}
		reader, ok := recorder.(transcript.Reader)
		if !ok {
			m.logTranscriptCleanupError(ctx, sessionID, cleanup())
			return fmt.Errorf("%w for %q", errTranscriptProjectionUnavailable, sessionID)
		}
		if revision == m.historyRevision() {
			err = read(reader, revision)
		}
		m.logTranscriptCleanupError(ctx, sessionID, cleanup())
		// Release the pool lease before waiting for a replacement database.
		if waitErr := m.waitForConversationFinalization(ctx, sessionID); waitErr != nil {
			return waitErr
		}
		if revision != m.historyRevision() {
			continue
		}
		if err == nil {
			return nil
		}
		if errors.Is(err, store.ErrClosed) && !retriedClosed {
			retriedClosed = true
			if _, waitErr := m.waitForSessionFinalization(ctx, sessionID); waitErr != nil {
				return fmt.Errorf(
					"session: wait for finalization for %q after closed transcript recorder: %w",
					sessionID,
					waitErr,
				)
			}
			continue
		}
		return fmt.Errorf("session: query transcript projection for %q: %w", sessionID, err)
	}
}

func (m *Manager) logTranscriptCleanupError(ctx context.Context, sessionID string, err error) {
	if err == nil {
		return
	}
	logger := m.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.WarnContext(ctx, "session: transcript cleanup failed", "session_id", sessionID, "error", err)
}
