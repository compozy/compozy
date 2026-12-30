package sessionsearch

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/store/searchdb"
)

const (
	codeOpenFailed    = "open_failed"
	codeResetFailed   = "reset_failed"
	codeWriteFailed   = "write_failed"
	codeReadFailed    = "read_failed"
	codeCatalogFailed = "catalog_failed"
)

// scrubLimit is shorter than removeTimeout, because both use the one writer connection.
const scrubLimit = 500 * time.Millisecond

// idle is longer than any planned delay. A new mark wakes the worker earlier.
const idle = time.Hour

// workError is a failure that stops all index work, and not only the work of one session.
type workError struct {
	code string
	// database tells that the search database gave the error, so that damage in another database
	// never deletes this one.
	database bool
	err      error
}

func (e *workError) Error() string { return "sessionsearch: " + e.code + ": " + e.err.Error() }

func (e *workError) Unwrap() error { return e.err }

func databaseError(code string, err error) error {
	return &workError{code: code, database: true, err: err}
}

func (x *Indexer) run(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	defer x.shutdown(ctx)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-x.wake:
		}
		delay := profiling.Operation(ctx, "search.index", x.step)
		if ctx.Err() != nil {
			return
		}
		timer.Reset(delay)
	}
}

// step does one unit of work and returns the time until the next one.
func (x *Indexer) step(ctx context.Context) time.Duration {
	if wait := x.backoff(time.Now()); wait > 0 {
		return wait
	}
	store, err := x.openStore(ctx)
	if err != nil {
		return x.fail(ctx, err)
	}
	delay, err := x.work(ctx, store)
	if err != nil {
		return x.fail(ctx, err)
	}
	x.mu.Lock()
	// The start of a read does not show that its page can be written.
	recovered := x.failing && len(x.reading) == 0
	if recovered {
		x.failing, x.lastError = false, ""
	}
	x.mu.Unlock()
	if recovered {
		// Profile deletion and note edits can occur while MemoryIndex is unavailable.
		x.reconcileMemory(ctx)
	}
	return delay
}

func (x *Indexer) backoff(now time.Time) time.Duration {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.retryAt.Sub(now)
}

func (x *Indexer) fail(ctx context.Context, err error) time.Duration {
	if ctx.Err() != nil {
		return 0
	}
	x.stopReads()
	code, reason := codeReadFailed, ""
	if failure, ok := errors.AsType[*workError](err); ok {
		code = failure.code
		if failure.database {
			reason = searchdb.ResetReason(failure.err)
		}
	}
	now := time.Now()
	x.mu.Lock()
	if reason != "" && x.reset == "" {
		x.reset = reason
	}
	// A new file that is damaged again points to the disk, so only the first reset is immediate.
	if reason != "" && now.Sub(x.lastReset) >= x.timing.retry {
		x.mu.Unlock()
		return 0
	}
	x.failing, x.lastError = true, code
	x.retryAt = now.Add(x.timing.retry)
	// A log writer can block, and a prompt needs this lock to record its mark.
	x.mu.Unlock()
	x.logger.Warn("session search: index work stopped, will retry",
		"code", code, "retry_after", x.timing.retry, "error", err)
	return x.timing.retry
}

// openStore returns the open database. It creates a new file when the current one cannot serve.
func (x *Indexer) openStore(ctx context.Context) (*searchdb.Store, error) {
	x.mu.Lock()
	store, reason := x.store, x.reset
	if reason != "" {
		x.store, x.compared, x.build = nil, false, nil
	}
	x.mu.Unlock()
	if reason == "" && store != nil {
		return store, nil
	}
	if reason != "" {
		// A page continues the rows of the old file.
		x.stopReads()
		if err := x.discard(ctx, store, reason); err != nil {
			return nil, err
		}
	}
	store, err := searchdb.OpenWithMemoryScrub(ctx, x.path, x.requestScrub)
	if err != nil {
		return nil, databaseError(codeOpenFailed, err)
	}
	x.mu.Lock()
	x.store, x.compared, x.lastError = store, false, ""
	// The last process can stop between a removal and its scrub, and no file records the request.
	x.scrubAt = time.Now()
	recovering := x.failing
	x.mu.Unlock()
	if !recovering {
		x.reconcileMemory(ctx)
	}
	return store, nil
}

func (x *Indexer) reconcileMemory(ctx context.Context) {
	if x.rebuildMemory != nil {
		if err := x.rebuildMemory(ctx); err != nil && ctx.Err() == nil {
			x.logger.Warn("session search: could not rebuild all memory notes")
		}
	}
}

// discard deletes the database family. A new file has no removed text, so no session stays hidden.
func (x *Indexer) discard(ctx context.Context, store *searchdb.Store, reason string) error {
	closeCtx, cancel := context.WithTimeout(ctx, maintenanceLimit)
	defer cancel()
	if err := store.Close(closeCtx); err != nil {
		x.logger.Warn("session search: close discarded database", "error", err)
	}
	if err := searchdb.Delete(x.path); err != nil {
		return &workError{code: codeResetFailed, err: err}
	}
	if err := x.updateHidden(func() {
		clear(x.hidden)
		clear(x.unverified)
		clear(x.attempts)
		x.reset, x.lastReset, x.scrubAt = "", time.Now(), time.Time{}
	}); err != nil {
		x.logger.Warn("session search: hidden session file stays", "error", err)
	}
	x.logger.Warn("session search: index deleted for a new build", "reason", reason)
	x.events.SearchIndexReset(ctx, reason)
	return nil
}

// work follows the order of urgency: removed text, durable marks, live sessions, then the build. It
// writes a finished page first, because that gives its place to the next session.
func (x *Indexer) work(ctx context.Context, store *searchdb.Store) (time.Duration, error) {
	if err := x.keepChanges(ctx, store); err != nil {
		return 0, err
	}
	if err := x.compare(ctx, store); err != nil {
		return 0, err
	}
	select {
	case read := <-x.pages:
		if err := x.finishRead(ctx, store, read); err != nil {
			return 0, err
		}
		return 0, x.endBuild(ctx, store)
	default:
	}
	if id, ok := x.takeDue(); ok {
		return 0, x.startRead(ctx, store, id, false)
	}
	if id, ok := x.nextBuild(); ok {
		return 0, x.startRead(ctx, store, id, true)
	}
	if err := x.endBuild(ctx, store); err != nil {
		return 0, err
	}
	return x.nextDelay(), nil
}

// keepChanges completes the removals and makes the new marks durable.
func (x *Indexer) keepChanges(ctx context.Context, store *searchdb.Store) error {
	if err := x.repairHidden(ctx, store); err != nil {
		return err
	}
	x.scrub(ctx, store)
	return x.saveMarks(ctx, store)
}

func (x *Indexer) repairHidden(ctx context.Context, store *searchdb.Store) error {
	for _, id := range x.hiddenSessions() {
		if err := store.Remove(ctx, id); err != nil {
			return databaseError(codeWriteFailed, err)
		}
		x.requestScrub()
		if err := x.updateHidden(func() {
			delete(x.hidden, id)
			if _, held := x.held[id]; !held {
				x.marks.mark(id, time.Now())
			}
		}); err != nil {
			// The next start repairs this session again, which does no damage.
			x.logger.Warn("session search: hidden session file stays", "error", err)
		}
		x.logger.Info("session search: removal repaired", "session_id", id)
	}
	return nil
}

func (x *Indexer) hiddenSessions() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	sessionIDs := make([]string, 0, len(x.hidden))
	for id := range x.hidden {
		sessionIDs = append(sessionIDs, id)
	}
	return sessionIDs
}

func (x *Indexer) saveMarks(ctx context.Context, store *searchdb.Store) error {
	x.mu.Lock()
	sessionIDs := x.marks.takeUnsaved()
	x.mu.Unlock()
	if len(sessionIDs) == 0 {
		return nil
	}
	if err := store.MarkPending(ctx, sessionIDs, indexFormat); err != nil {
		x.mu.Lock()
		for _, id := range sessionIDs {
			if _, held := x.held[id]; !held {
				x.marks.unsaved[id] = struct{}{}
			}
		}
		x.mu.Unlock()
		return databaseError(codeWriteFailed, err)
	}
	return nil
}

// scrub removes deleted text from the WAL when a request is due.
func (x *Indexer) scrub(ctx context.Context, store *searchdb.Store) {
	x.mu.Lock()
	due := !x.scrubAt.IsZero() && !x.scrubAt.After(time.Now())
	x.mu.Unlock()
	if due {
		x.tryScrub(ctx, store)
	}
}

// tryScrub waits a short time for the readers. When one stays, the worker tries again later, because
// the rows are gone already.
func (x *Indexer) tryScrub(ctx context.Context, store *searchdb.Store) {
	// A request that comes during the attempt can be for a later removal, so it stays.
	x.mu.Lock()
	x.scrubAt = time.Time{}
	x.mu.Unlock()
	scrubCtx, cancel := context.WithTimeout(ctx, scrubLimit)
	defer cancel()
	if err := store.Scrub(scrubCtx); err != nil && ctx.Err() == nil {
		x.logger.Debug("session search: scrub waits", "error", err)
		x.mu.Lock()
		x.scrubAt = time.Now().Add(x.timing.running)
		x.mu.Unlock()
	}
}

// takeDue returns the next changed session when one more read can start.
func (x *Indexer) takeDue() (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.readsLocked(false) >= liveReads {
		return "", false
	}
	return x.marks.take(time.Now())
}

func (x *Indexer) readsLocked(build bool) int {
	count := 0
	for _, read := range x.reading {
		if read.build == build {
			count++
		}
	}
	return count
}

func (x *Indexer) nextDelay() time.Duration {
	now := time.Now()
	x.mu.Lock()
	defer x.mu.Unlock()
	delay := x.buildDelayLocked(now)
	// Without a free place, the end of a read wakes the worker.
	if wait, ok := x.marks.wait(now); ok && x.readsLocked(false) < liveReads {
		delay = min(delay, wait)
	}
	if !x.scrubAt.IsZero() {
		delay = min(delay, max(0, x.scrubAt.Sub(now)))
	}
	return delay
}

// shutdown keeps the marks that the worker did not save yet, so that the next start reads those
// sessions first.
func (x *Indexer) shutdown(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceLimit)
	defer cancel()
	x.stopReads()
	x.mu.Lock()
	store := x.store
	x.mu.Unlock()
	if store == nil {
		return
	}
	if err := x.saveMarks(ctx, store); err != nil {
		x.logger.Warn("session search: save marks at stop", "error", err)
	}
	x.mu.Lock()
	x.store = nil
	x.mu.Unlock()
	if err := store.Close(ctx); err != nil {
		x.logger.Warn("session search: close database", "error", err)
	}
}
