package sessionsearch

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	pageEntries = 200
	// A session that opens or closes can refuse a read for a short time.
	transientAttempts = 3

	failureDamaged      = "transcript_damaged"
	failureIncompatible = "transcript_incompatible"
	failureTimeout      = "transcript_timeout"
	failureUnreadable   = "transcript_unreadable"
)

// progress follows one session through its pages.
type progress struct {
	saved     searchdb.Session
	cursor    int64
	reset     bool
	prompting bool
	checkedAt int64
}

// index makes the rows of one session equal to its finished messages. It returns only the errors
// that stop all index work.
func (x *Indexer) index(ctx context.Context, store *searchdb.Store, sessionID string) error {
	if !x.begin(sessionID) {
		return nil
	}
	defer x.end()
	exists, err := x.catalog.SearchIndexSessionExists(ctx, sessionID)
	if err != nil {
		return &workError{code: codeCatalogFailed, err: err}
	}
	if !exists {
		if err := store.Remove(ctx, sessionID); err != nil {
			return databaseError(codeWriteFailed, err)
		}
		x.removed(sessionID)
		x.requestScrub()
		x.settle(sessionID)
		return nil
	}
	saved, found, err := store.Session(ctx, sessionID)
	if err != nil {
		return databaseError(codeReadFailed, err)
	}
	saved.ID = sessionID
	run := progress{
		saved: saved, cursor: saved.Sequence,
		// These two reads come first, so that a change during the pages plans a new read.
		prompting: x.transcripts.IsPrompting(sessionID), checkedAt: time.Now().UnixMilli(),
	}
	if found && saved.Format != indexFormat {
		run.cursor, run.reset = 0, true
	}
	return x.indexPages(ctx, store, &run)
}

func (x *Indexer) indexPages(ctx context.Context, store *searchdb.Store, run *progress) error {
	for {
		page, err := x.readPage(ctx, run.saved.ID, run.cursor)
		if err != nil {
			return x.sessionFailed(ctx, store, run.saved.ID, err)
		}
		// A new generation, or an older end, tells that clear or rewind replaced the history.
		if run.cursor > 0 && (page.Generation != run.saved.Generation || page.LastSequence < run.cursor) {
			run.cursor, run.reset = 0, true
			continue
		}
		run.saved.Generation, run.saved.Sequence, run.saved.Format = page.Generation, page.Next, indexFormat
		run.saved.State, run.saved.FailureCode = searchdb.StatePending, ""
		if !page.More {
			run.saved.CheckedAt = run.checkedAt
			if !run.prompting {
				run.saved.State = searchdb.StateReady
			}
		}
		entries := make([]searchdb.Entry, len(page.Entries))
		for index := range page.Entries {
			entries[index] = indexEntry(&page.Entries[index])
		}
		err = store.ApplyPage(ctx, searchdb.Page{Session: run.saved, Reset: run.reset, Entries: entries}, x.admit)
		if errors.Is(err, errSessionChanged) {
			return nil
		}
		if err != nil {
			return databaseError(codeWriteFailed, err)
		}
		if run.reset {
			x.requestScrub()
		}
		run.cursor, run.reset = page.Next, false
		if !page.More {
			x.settle(run.saved.ID)
			if run.prompting {
				x.readAgain(run.saved.ID)
			}
			return nil
		}
	}
}

func (x *Indexer) readPage(ctx context.Context, sessionID string, cursor int64) (transcript.FinishedPage, error) {
	readCtx, cancel := context.WithTimeout(ctx, transcriptWait)
	defer cancel()
	page, err := x.transcripts.TranscriptFinished(readCtx, sessionID, transcript.FinishedQuery{
		AfterUpdated: cursor, Limit: pageEntries,
	})
	if errors.Is(err, ErrNoTranscript) {
		return transcript.FinishedPage{Next: 0}, nil
	}
	return page, err
}

// sessionFailed records that one session cannot be read, and lets the worker continue.
func (x *Indexer) sessionFailed(
	ctx context.Context, database *searchdb.Store, sessionID string, cause error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if isTransient(cause) && x.tryLater(sessionID) {
		return nil
	}
	code := failureCode(cause)
	if err := database.MarkFailed(ctx, sessionID, indexFormat, code); err != nil {
		return databaseError(codeWriteFailed, err)
	}
	x.mu.Lock()
	delete(x.attempts, sessionID)
	x.lastError = code
	x.mu.Unlock()
	// The cause can quote stored data, so the log has only the code.
	x.logger.Warn("session search: session cannot be read", "session_id", sessionID, "code", code)
	return nil
}

func isTransient(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, store.ErrClosed) || store.IsSQLiteBusy(err)
}

func failureCode(err error) string {
	switch {
	case errors.Is(err, transcript.ErrProjectionIncompatible), errors.Is(err, store.ErrSchemaAhead):
		return failureIncompatible
	case errors.Is(err, transcript.ErrProjectionCorrupt),
		errors.Is(store.ClassifySQLiteOpenError("", err), store.ErrSQLiteCorrupt):
		return failureDamaged
	case isTransient(err):
		return failureTimeout
	default:
		return failureUnreadable
	}
}

// begin tells whether the worker can read the session now.
func (x *Indexer) begin(sessionID string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	_, held := x.held[sessionID]
	_, hidden := x.hidden[sessionID]
	if held || hidden {
		return false
	}
	x.current, x.stale = sessionID, false
	return true
}

func (x *Indexer) end() {
	x.mu.Lock()
	x.current, x.stale = "", false
	x.mu.Unlock()
}

// admit runs in the write transaction. A Remove that starts later waits for the transaction and then
// deletes its rows.
func (x *Indexer) admit() error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.stale {
		return errSessionChanged
	}
	return nil
}

func (x *Indexer) settle(sessionID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.unverified, sessionID)
	delete(x.attempts, sessionID)
}

func (x *Indexer) readAgain(sessionID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, held := x.held[sessionID]; !held {
		x.marks.again(sessionID, time.Now())
	}
}

func (x *Indexer) tryLater(sessionID string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, held := x.held[sessionID]; held {
		// The next mark plans the read.
		return true
	}
	x.attempts[sessionID]++
	if x.attempts[sessionID] >= transientAttempts {
		return false
	}
	x.marks.again(sessionID, time.Now())
	return true
}
