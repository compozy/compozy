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
	// serves is false for a read that is itself due work, so that such reads never nest deeper.
	serves bool
}

// activeRead is the state of a session while the worker reads it.
type activeRead struct {
	// stale tells that the pages can have removed text.
	stale bool
	// repeat tells that the session changed again.
	repeat bool
}

// finishedRead is the answer of one page read.
type finishedRead struct {
	page transcript.FinishedPage
	err  error
}

// index makes the rows of one session equal to its finished messages. With serves, it also does the
// due work of other sessions before and during each page. It returns only the errors that stop all
// index work.
func (x *Indexer) index(ctx context.Context, store *searchdb.Store, sessionID string, serves bool) error {
	if !x.begin(sessionID) {
		return nil
	}
	defer x.end(sessionID)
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
		serves: serves,
	}
	if found && saved.Format != indexFormat {
		run.cursor, run.reset = 0, true
	}
	return x.indexPages(ctx, store, &run)
}

func (x *Indexer) indexPages(ctx context.Context, store *searchdb.Store, run *progress) error {
	for {
		page, err := x.readPage(ctx, store, run)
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
		err = store.ApplyPage(
			ctx, searchdb.Page{Session: run.saved, Reset: run.reset, Entries: entries},
			func() error { return x.admit(run.saved.ID) },
		)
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

// readPage reads the next page. A large history can need a long time, and a new message must not wait
// for it, so the worker does the due work before and during the read.
func (x *Indexer) readPage(
	ctx context.Context, store *searchdb.Store, run *progress,
) (transcript.FinishedPage, error) {
	if !run.serves {
		return x.finishedPage(ctx, run.saved.ID, run.cursor)
	}
	delay, err := x.workDue(ctx, store)
	if err != nil {
		return transcript.FinishedPage{}, err
	}
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan finishedRead, 1)
	go func(sessionID string, cursor int64) {
		page, err := x.finishedPage(readCtx, sessionID, cursor)
		done <- finishedRead{page: page, err: err}
	}(run.saved.ID, run.cursor)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case read := <-done:
			return read.page, read.err
		case <-timer.C:
		case <-x.wake:
		}
		if delay, err = x.workDue(ctx, store); err != nil {
			cancel()
			<-done
			return transcript.FinishedPage{}, err
		}
		timer.Reset(delay)
	}
}

func (x *Indexer) finishedPage(
	ctx context.Context, sessionID string, cursor int64,
) (transcript.FinishedPage, error) {
	ctx, cancel := context.WithTimeout(ctx, transcriptWait)
	defer cancel()
	page, err := x.transcripts.TranscriptFinished(ctx, sessionID, transcript.FinishedQuery{
		AfterUpdated: cursor, Limit: pageEntries,
	})
	if errors.Is(err, ErrNoTranscript) {
		return transcript.FinishedPage{}, nil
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
	if _, ok := errors.AsType[*workError](cause); ok {
		// The due work failed, and not the read of this session.
		return cause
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

// begin tells whether the worker can read the session now. A session that the worker reads already
// gets another read after this one.
func (x *Indexer) begin(sessionID string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	_, held := x.held[sessionID]
	_, hidden := x.hidden[sessionID]
	if held || hidden {
		return false
	}
	if read := x.reading[sessionID]; read != nil {
		read.repeat = true
		return false
	}
	x.reading[sessionID] = &activeRead{}
	return true
}

func (x *Indexer) end(sessionID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	read := x.reading[sessionID]
	delete(x.reading, sessionID)
	if _, held := x.held[sessionID]; read.repeat && !held {
		x.marks.at(sessionID, time.Now())
	}
}

// admit runs in the write transaction. A Remove that starts later waits for the transaction and then
// deletes its rows.
func (x *Indexer) admit(sessionID string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.reading[sessionID].stale {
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
