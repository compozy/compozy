// Package sessionsearch keeps the text index of every session equal to the session databases.
package sessionsearch

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/transcript"
)

// ErrNoTranscript reports a session that did not store a message yet.
var ErrNoTranscript = errors.New("sessionsearch: session has no transcript")

// CatalogSession is one session that the index must cover.
type CatalogSession struct {
	ID        string
	UpdatedAt time.Time
}

// Catalog lists the sessions of this daemon, with archived sessions.
type Catalog interface {
	// SearchIndexSessions returns every session from newest to oldest.
	SearchIndexSessions(ctx context.Context) ([]CatalogSession, error)
	// SearchIndexSessionExists returns false for a session that was deleted.
	SearchIndexSessionExists(ctx context.Context, sessionID string) (bool, error)
	CountSearchIndexSessions(ctx context.Context) (int64, error)
}

// Transcripts reads the source text.
type Transcripts interface {
	// TranscriptFinished returns ErrNoTranscript for a session without a stored message.
	TranscriptFinished(
		ctx context.Context, sessionID string, query transcript.FinishedQuery,
	) (transcript.FinishedPage, error)
	IsPrompting(sessionID string) bool
}

// BuildResult describes a completed build.
type BuildResult struct {
	Sessions int64
	Failed   int64
	Duration time.Duration
}

// Events records index changes that an operator can read later. It never gets message text.
type Events interface {
	SearchIndexReset(ctx context.Context, reason string)
	SearchIndexReady(ctx context.Context, result BuildResult)
}
