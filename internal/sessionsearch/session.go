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

// activeRead is one page of a session. A goroutine reads the page, and only the worker writes it.
type activeRead struct {
	// saved is the state of the session before the page.
	saved     searchdb.Session
	cursor    int64
	reset     bool
	prompting bool
	checkedAt int64
	// build tells that the page is a part of the build, and not of a changed session.
	build  bool
	cancel context.CancelFunc
	// page and err are the answer. The worker uses them after the read arrives in Indexer.pages.
	page transcript.FinishedPage
	err  error
	// stale tells that the page can have removed text. The lock of the indexer protects it.
	stale bool
	// repeat tells that the session changed again. The lock of the indexer protects it.
	repeat bool
}

// replaced tells that a clear or a rewind replaced the history after the last page: it has a new
// generation or an older end.
func (r *activeRead) replaced() bool {
	return r.err == nil && r.cursor > 0 &&
		(r.page.Generation != r.saved.Generation || r.page.LastSequence < r.cursor)
}

// startRead begins the next page of a session. It returns only the errors that stop all index work.
func (x *Indexer) startRead(ctx context.Context, database *searchdb.Store, sessionID string, build bool) error {
	read := x.begin(sessionID, build)
	if read == nil {
		return nil
	}
	exists, err := x.prepareRead(ctx, database, read)
	if err != nil || !exists {
		x.end(read, err != nil)
		return err
	}
	x.launch(ctx, read)
	return nil
}

// prepareRead finds the start of the page. It deletes the rows of a session that does not exist.
func (x *Indexer) prepareRead(ctx context.Context, database *searchdb.Store, read *activeRead) (bool, error) {
	sessionID := read.saved.ID
	exists, err := x.catalog.SearchIndexSessionExists(ctx, sessionID)
	if err != nil {
		return false, &workError{code: codeCatalogFailed, err: err}
	}
	if !exists {
		if err := database.Remove(ctx, sessionID); err != nil {
			return false, databaseError(codeWriteFailed, err)
		}
		x.removed(sessionID)
		x.requestScrub()
		x.settle(sessionID)
		return false, nil
	}
	saved, found, err := database.Session(ctx, sessionID)
	if err != nil {
		return false, databaseError(codeReadFailed, err)
	}
	saved.ID = sessionID
	read.saved, read.cursor = saved, saved.Sequence
	if found && saved.Format != indexFormat {
		read.cursor, read.reset = 0, true
	}
	// These two reads come before the page, so that a change during the page plans a new read.
	read.prompting, read.checkedAt = x.transcripts.IsPrompting(sessionID), time.Now().UnixMilli()
	return true, nil
}

// launch reads the page beside the worker, because a large history can need a long time and a new
// message must not wait for it. The channel has a place for each read, so the goroutine always ends.
func (x *Indexer) launch(ctx context.Context, read *activeRead) {
	ctx, cancel := context.WithCancel(ctx)
	read.cancel = cancel
	go func() {
		defer cancel()
		read.page, read.err = x.finishedPage(ctx, read.saved.ID, read.cursor)
		x.pages <- read
		x.signal()
	}()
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
	if err != nil {
		return transcript.FinishedPage{}, err
	}
	return page, nil
}

// finishRead writes a page. The index keeps the position, so the next page of the session is a read
// of its own and the other due sessions come before it.
func (x *Indexer) finishRead(ctx context.Context, database *searchdb.Store, read *activeRead) error {
	if read.replaced() {
		read.cursor, read.reset = 0, true
		x.launch(ctx, read)
		return nil
	}
	err := x.applyRead(ctx, database, read)
	x.end(read, err != nil || read.page.More)
	return err
}

func (x *Indexer) applyRead(ctx context.Context, database *searchdb.Store, read *activeRead) error {
	session, page := read.saved, &read.page
	if read.err != nil {
		return x.sessionFailed(ctx, database, read)
	}
	session.Generation, session.Sequence, session.Format = page.Generation, page.Next, indexFormat
	session.State, session.FailureCode = searchdb.StatePending, ""
	// A newer mark can be in the row already, and only the row keeps it after a restart.
	if !page.More && !x.planned(session.ID) {
		session.CheckedAt = read.checkedAt
		if !read.prompting {
			session.State = searchdb.StateReady
		}
	}
	entries := make([]searchdb.Entry, len(page.Entries))
	for index := range page.Entries {
		entries[index] = indexEntry(&page.Entries[index])
	}
	err := database.ApplyPage(
		ctx, searchdb.Page{Session: session, Reset: read.reset, Entries: entries},
		func() error { return x.admit(read) },
	)
	if errors.Is(err, errSessionChanged) {
		return nil
	}
	if err != nil {
		return databaseError(codeWriteFailed, err)
	}
	if read.reset {
		x.requestScrub()
	}
	if !page.More {
		x.settle(session.ID)
		if read.prompting {
			x.readAgain(session.ID)
		}
	}
	return nil
}

// stopReads cancels the reads and waits for them. Each session keeps its place in the work.
func (x *Indexer) stopReads() {
	x.mu.Lock()
	active := len(x.reading)
	for _, read := range x.reading {
		read.cancel()
	}
	x.mu.Unlock()
	for range active {
		x.end(<-x.pages, true)
	}
}

// sessionFailed records that one session cannot be read, and lets the worker continue.
func (x *Indexer) sessionFailed(ctx context.Context, database *searchdb.Store, read *activeRead) error {
	sessionID, cause := read.saved.ID, read.err
	if err := ctx.Err(); err != nil {
		return err
	}
	if isTransient(cause) && x.tryLater(read) {
		return nil
	}
	code := failureCode(cause)
	err := database.MarkFailed(ctx, sessionID, indexFormat, code, func() error { return x.admit(read) })
	if errors.Is(err, errSessionChanged) {
		return nil
	}
	if err != nil {
		return databaseError(codeWriteFailed, err)
	}
	x.mu.Lock()
	delete(x.attempts, sessionID)
	x.concludeLocked(sessionID)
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

// begin returns nil when the worker cannot read the session now. A changed session that the worker
// reads already gets another read after this one.
func (x *Indexer) begin(sessionID string, build bool) *activeRead {
	x.mu.Lock()
	defer x.mu.Unlock()
	_, held := x.held[sessionID]
	_, hidden := x.hidden[sessionID]
	active := x.reading[sessionID]
	if !held && !hidden && active == nil {
		read := &activeRead{saved: searchdb.Session{ID: sessionID}, build: build}
		x.reading[sessionID] = read
		return read
	}
	if build {
		// The build still waits for the session, and its next mark or the active read continues it.
		x.leaveQueueLocked(sessionID)
	} else if active != nil {
		active.repeat = true
	}
	return nil
}

// end finishes a read. With again, the session has another page or its work failed, so it keeps its
// place: the head of the build, or the end of the due sessions.
func (x *Indexer) end(read *activeRead, again bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	sessionID := read.saved.ID
	delete(x.reading, sessionID)
	if read.build && !again {
		x.leaveQueueLocked(sessionID)
	}
	if _, held := x.held[sessionID]; !held && (read.repeat || again && !read.build) {
		x.marks.at(sessionID, time.Now())
	}
}

// admit runs in the write transaction. A Remove that starts later waits for the transaction and then
// deletes its rows.
func (x *Indexer) admit(read *activeRead) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if read.stale {
		return errSessionChanged
	}
	return nil
}

func (x *Indexer) planned(sessionID string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.plannedLocked(sessionID)
}

// plannedLocked tells that the session gets one more read after the active one.
func (x *Indexer) plannedLocked(sessionID string) bool {
	_, due := x.marks.due[sessionID]
	read := x.reading[sessionID]
	return due || read != nil && read.repeat
}

func (x *Indexer) settle(sessionID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.unverified, sessionID)
	delete(x.attempts, sessionID)
	x.concludeLocked(sessionID)
}

func (x *Indexer) readAgain(sessionID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, held := x.held[sessionID]; !held {
		x.marks.again(sessionID, time.Now())
	}
}

func (x *Indexer) tryLater(read *activeRead) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if read.stale {
		// The failure belongs to the removed text, and the next mark plans the read.
		return true
	}
	sessionID := read.saved.ID
	x.attempts[sessionID]++
	if x.attempts[sessionID] >= transientAttempts {
		return false
	}
	x.marks.again(sessionID, time.Now())
	return true
}
