package session

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/retry"
)

const (
	deletedSessionRetryInitialDelay = 250 * time.Millisecond
	deletedSessionRetryMaxDelay     = time.Minute
	// An unavailable layout and a folder that cannot be removed need an operator action, so their
	// retries can be rare. Each daemon start also retries them.
	deletedSessionRareRetryMaxDelay = 30 * time.Minute
	// deletedSessionFinishTimeout bounds how long a delete request waits for the worker.
	deletedSessionFinishTimeout = 5 * time.Second
)

// errDeletedSessionCleanupContinues reports that the worker still owns a committed deletion.
var errDeletedSessionCleanupContinues = errors.New("session: deletion cleanup continues in the background")

type deletedSessionPhase uint8

const (
	// deletedSessionResolve decides whether a staged folder is restored or removed.
	deletedSessionResolve deletedSessionPhase = iota
	// deletedSessionSweep waits until no layout names the session.
	deletedSessionSweep
	// deletedSessionRemove removes the folder.
	deletedSessionRemove
)

// deletedSession is one committed deletion that still has windows or files.
type deletedSession struct {
	id string
	// path is the folder of the deletion. It is empty when the session has no folder.
	path  string
	phase deletedSessionPhase
	// erase asks for the removal of the private content while the layouts still fail.
	erase    bool
	erased   bool
	queuedAt time.Time
	delay    time.Duration
	due      time.Time
	waiters  []chan error
}

// deletedSessionWorker finishes committed deletions. It removes the windows of all pending sessions in
// one pass and then removes one folder at a time.
type deletedSessionWorker struct {
	ctx    context.Context
	cancel context.CancelFunc
	logger *slog.Logger
	// sweep removes the windows of the sessions from every layout and bounds its own work.
	sweep func(ctx context.Context, sessionIDs []string) error
	// finishFiles restores or removes one folder. It returns
	// errDeletedSessionWindowReconciliationPending when the folder must wait for the windows.
	finishFiles func(ctx context.Context, path string, windowsClean bool) error
	// eraseFiles removes the private content of one folder and keeps the folder as the record.
	eraseFiles func(ctx context.Context, path string) error

	wake chan struct{}
	done chan struct{}

	mu      sync.Mutex
	started bool
	closed  bool
	pending map[string]*deletedSession

	sweepRequested bool
	sweepDue       time.Time
	sweepDelay     time.Duration

	sweepError        string
	fileFailureLogged bool
	announced         bool
}

func newDeletedSessionWorker(ctx context.Context, logger *slog.Logger) *deletedSessionWorker {
	workerCtx, cancel := context.WithCancel(ctx)
	return &deletedSessionWorker{
		ctx:     workerCtx,
		cancel:  cancel,
		logger:  logger,
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
		pending: make(map[string]*deletedSession),
	}
}

// start runs the worker. Deletions that were queued before the start are its first work.
func (w *deletedSessionWorker) start() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started || w.closed {
		return
	}
	w.started = true
	if len(w.pending) > 0 {
		w.announced = true
		w.logger.Info("session: unfinished session deletions resume", "pending", len(w.pending))
	}
	go w.run()
}

func (w *deletedSessionWorker) stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.cancel()
}

// wait joins the worker after stop. The deletion of the current folder can finish first.
func (w *deletedSessionWorker) wait(ctx context.Context) error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	started := w.started
	w.mu.Unlock()
	if !started {
		return nil
	}
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// enqueue adds deletions and reports whether the worker runs now. A worker that did not start keeps
// them for its start. A stopped worker drops them, and the next daemon start finds their folders.
func (w *deletedSessionWorker) enqueue(deletions ...*deletedSession) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false
	}
	now := time.Now()
	for _, deletion := range deletions {
		if known, ok := w.pending[deletion.key()]; ok {
			known.waiters = append(known.waiters, deletion.waiters...)
		} else {
			deletion.queuedAt = now
			w.pending[deletion.key()] = deletion
		}
		w.sweepRequested = w.sweepRequested || deletion.phase == deletedSessionSweep
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return w.started
}

// finish adds deletions and waits for the first result of each one. An error names the first deletion
// that did not finish. The worker continues with it, and with those after it, in the background.
func (w *deletedSessionWorker) finish(deletions ...*deletedSession) (string, error) {
	results := make([]chan error, len(deletions))
	for i, deletion := range deletions {
		results[i] = make(chan error, 1)
		deletion.waiters = []chan error{results[i]}
	}
	if !w.enqueue(deletions...) {
		return deletions[0].id, errDeletedSessionCleanupContinues
	}
	timer := time.NewTimer(deletedSessionFinishTimeout)
	defer timer.Stop()
	for i, result := range results {
		select {
		case err := <-result:
			if err != nil {
				return deletions[i].id, err
			}
		case <-timer.C:
			return deletions[i].id, errDeletedSessionCleanupContinues
		case <-w.done:
			return deletions[i].id, errDeletedSessionCleanupContinues
		}
	}
	return "", nil
}

func (w *deletedSessionWorker) run() {
	defer close(w.done)
	for w.ctx.Err() == nil {
		file, sweep, delay := w.next(time.Now())
		switch {
		case file != nil:
			w.runFileStep(file)
		case sweep != nil:
			w.runSweep(sweep)
		default:
			w.sleep(delay)
		}
	}
}

// next selects the next step: the folder of a waiting request, then one sweep for every deletion that
// needs it, then the oldest due folder. A negative delay means that only a new deletion gives work.
func (w *deletedSessionWorker) next(
	now time.Time,
) (file *deletedSession, sweep []*deletedSession, delay time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var due time.Time
	earliest := func(at time.Time) {
		if due.IsZero() || at.Before(due) {
			due = at
		}
	}
	for _, deletion := range w.pending {
		if deletion.phase == deletedSessionSweep {
			sweep = append(sweep, deletion)
		}
		if !deletion.needsFiles() {
			continue
		}
		if deletion.due.After(now) {
			earliest(deletion.due)
		} else if file == nil || deletion.before(file) {
			file = deletion
		}
	}
	sweepNow := len(sweep) > 0 && (w.sweepRequested || !w.sweepDue.After(now))
	switch {
	case file != nil && (!sweepNow || len(file.waiters) > 0):
		return file, nil, 0
	case sweepNow:
		w.sweepRequested = false
		return nil, sweep, 0
	case len(sweep) > 0:
		earliest(w.sweepDue)
	}
	if due.IsZero() {
		return nil, nil, -1
	}
	return nil, nil, due.Sub(now)
}

func (w *deletedSessionWorker) sleep(delay time.Duration) {
	var expired <-chan time.Time
	if delay >= 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-w.ctx.Done():
	case <-w.wake:
	case <-expired:
	}
}

func (w *deletedSessionWorker) runSweep(deletions []*deletedSession) {
	ids := make([]string, 0, len(deletions))
	for _, deletion := range deletions {
		ids = append(ids, deletion.id)
	}
	slices.Sort(ids)
	err := w.sweep(w.ctx, ids)
	if err != nil && w.ctx.Err() != nil {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		w.sweepDelay = 0
		w.sweepError = ""
		for _, deletion := range deletions {
			if deletion.path == "" {
				w.completeLocked(deletion)
				continue
			}
			deletion.phase = deletedSessionRemove
			deletion.delay = 0
			deletion.due = time.Time{}
		}
		return
	}

	ceiling := deletedSessionRareRetryMaxDelay
	if !errors.Is(err, ErrWindowPartitionsUnavailable) ||
		slices.ContainsFunc(deletions, func(deletion *deletedSession) bool { return deletion.path == "" }) {
		// A deletion without a folder ends with the daemon, so it cannot wait for a rare retry.
		ceiling = deletedSessionRetryMaxDelay
	}
	w.sweepDelay = nextDeletedSessionDelay(w.sweepDelay, ceiling)
	w.sweepDue = time.Now().Add(w.sweepDelay)
	oldest := time.Now()
	for _, deletion := range deletions {
		if deletion.queuedAt.Before(oldest) {
			oldest = deletion.queuedAt
		}
		deletion.erase = deletion.path != ""
		deletion.answer(err)
	}
	if failure := err.Error(); failure != w.sweepError {
		w.sweepError = failure
		w.announced = true
		w.logger.Warn("session: window cleanup of deleted sessions is pending",
			"pending", len(deletions),
			"oldest_age", time.Since(oldest).Round(time.Second),
			"next_attempt_in", w.sweepDelay,
			"error", err,
		)
	}
}

// runFileStep works on one folder. A stop does not interrupt the step, so the folder stays complete or
// removed.
func (w *deletedSessionWorker) runFileStep(deletion *deletedSession) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(w.ctx), defaultLifecycleTimeout)
	defer cancel()
	erase := deletion.phase == deletedSessionSweep
	var err error
	if erase {
		err = w.eraseFiles(ctx, deletion.path)
	} else {
		err = w.finishFiles(ctx, deletion.path, deletion.phase == deletedSessionRemove)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case err == nil && erase:
		deletion.erased = true
	case err == nil:
		w.completeLocked(deletion)
	case errors.Is(err, errDeletedSessionWindowReconciliationPending):
		deletion.phase = deletedSessionSweep
		w.sweepRequested = true
	default:
		deletion.delay = nextDeletedSessionDelay(deletion.delay, deletedSessionRareRetryMaxDelay)
		deletion.due = time.Now().Add(deletion.delay)
		deletion.answer(err)
		if w.fileFailureLogged {
			w.logger.Debug("session: deleted session folder is retained", "path", deletion.path, "error", err)
			return
		}
		w.fileFailureLogged = true
		w.announced = true
		w.logger.Warn("session: deleted session folder is retained",
			"path", deletion.path, "pending", len(w.pending), "next_attempt_in", deletion.delay, "error", err)
	}
}

func (w *deletedSessionWorker) completeLocked(deletion *deletedSession) {
	delete(w.pending, deletion.key())
	deletion.answer(nil)
	if len(w.pending) > 0 {
		return
	}
	if w.announced {
		w.logger.Info("session: session deletions are finished")
	}
	w.announced = false
	w.fileFailureLogged = false
}

func (d *deletedSession) key() string {
	if d.path != "" {
		return d.path
	}
	return d.id
}

func (d *deletedSession) needsFiles() bool {
	return d.phase != deletedSessionSweep || (d.erase && !d.erased)
}

// before orders the folders: a waiting request first, then the oldest deletion.
func (d *deletedSession) before(other *deletedSession) bool {
	if waits := len(d.waiters) > 0; waits != (len(other.waiters) > 0) {
		return waits
	}
	return d.queuedAt.Before(other.queuedAt)
}

// answer gives the waiting requests their first result.
func (d *deletedSession) answer(err error) {
	for _, waiter := range d.waiters {
		waiter <- err
	}
	d.waiters = nil
}

func nextDeletedSessionDelay(previous, ceiling time.Duration) time.Duration {
	return retry.Exponential(retry.ExponentialConfig{
		BaseDelay: deletedSessionRetryInitialDelay,
		MaxDelay:  ceiling,
	})(retry.DelayInput{Previous: previous})
}
