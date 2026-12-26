package daemon

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

const (
	sessionStorageWorkerLabel = "session storage conversion"
	// sessionStorageStartDelay keeps the disk free for the work that follows a start.
	sessionStorageStartDelay = 2 * time.Minute
	sessionStorageInterval   = 15 * time.Minute
	// sessionStorageRestRatio is the rest after each step, as a multiple of the step time.
	sessionStorageRestRatio = 3
	sessionStorageSaveEvery = time.Minute
	// sessionStorageSettleDelay is longer than the time after which a file stamp is trusted.
	sessionStorageSettleDelay = 3 * time.Second
)

type sessionStorageCatalog interface {
	ListUnconvertedSessions(ctx context.Context, format int64) ([]string, error)
	RecordSessionStorageConversion(
		ctx context.Context, sessionID string, format int64, outcome store.SessionStorageOutcome,
	) error
}

type sessionStorageSource interface {
	StoredContentConversion(ctx context.Context, id string) (*sessiondb.ContentConversion, error)
}

// sessionStorageWorker converts the databases of stopped sessions to the current storage format,
// one at a time and largest first. The catalog records each finished session, so a restart
// continues with the others. Without unconverted sessions a pass is one catalog query.
type sessionStorageWorker struct {
	idleUpgrades []idleSessionUpgrade
	catalog      sessionStorageCatalog
	sessions     sessionStorageSource
	sessionsDir  string
	watermarks   *bootSessionWatermarks
	draining     func() bool
	logger       *slog.Logger

	startDelay, interval, settleDelay time.Duration

	// skipped holds sessions with an unexpected error until the next start.
	skipped     map[string]struct{}
	rewrites    []*bootSessionRewrite
	savedAt     time.Time
	spaceLogged bool
}

func (d *Daemon) bootSessionStorage(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	catalog, hasCatalog := state.registry.(sessionStorageCatalog)
	sessions, hasSessions := state.sessions.(sessionStorageSource)
	if !hasCatalog || !hasSessions || d.homePaths.SessionsDir == "" {
		return
	}
	converter := &sessionStorageWorker{
		idleUpgrades: state.idleUpgrades,
		catalog:      catalog, sessions: sessions, sessionsDir: d.homePaths.SessionsDir,
		watermarks: state.sessionWatermarks, logger: state.logger,
		draining:   func() bool { return d.admission.State() != admission.StateActive },
		startDelay: sessionStorageStartDelay, interval: sessionStorageInterval,
		settleDelay: sessionStorageSettleDelay,
	}
	state.idleUpgrades = nil
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.sessionStorage = worker
	cleanup.add(func(ctx context.Context) error {
		return stopOwnedWorker(ctx, sessionStorageWorkerLabel, worker)
	})
	finish, _ := worker.Begin()
	ready := d.readyCh
	go func() {
		defer finish()
		select {
		case <-workerCtx.Done():
		case <-ready:
			converter.run(workerCtx)
		}
	}()
}

func (w *sessionStorageWorker) run(ctx context.Context) {
	// A boot that upgraded databases could not store the proofs of the files it had just written.
	if pauseFor(ctx, w.settleDelay) {
		w.saveWatermarks()
	}
	for delay := w.startDelay; pauseFor(ctx, delay); delay = w.interval {
		if !w.draining() {
			w.pass(ctx)
		}
	}
	w.saveWatermarks()
}

// pauseFor reports whether ctx is still active after the delay.
func pauseFor(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

func (w *sessionStorageWorker) pass(ctx context.Context) {
	if !w.upgradeIdleSessions(ctx) {
		return
	}
	ids, err := w.catalog.ListUnconvertedSessions(ctx, sessiondb.ContentStorageFormat)
	if err != nil {
		if ctx.Err() == nil {
			w.logger.WarnContext(ctx, "daemon: list sessions for storage conversion failed", "error", err)
		}
		return
	}
	pending := w.largestFirst(ids)
	if len(pending) == 0 {
		w.saveWatermarks()
		if len(w.rewrites) == 0 && len(w.watermarks.recentSessions()) == 0 {
			// All sessions from the boot inventory now have their final proofs.
			w.watermarks = nil
		}
		return
	}
	var converted int
	var before, after, written int64
	w.savedAt = time.Now()
	for _, id := range pending {
		conversion, err := w.convert(ctx, id)
		if ctx.Err() != nil || errors.Is(err, admission.ErrDraining) {
			break
		}
		if w.finish(ctx, id, err) {
			sizeBefore, sizeAfter, sizeWritten := conversion.Sizes()
			converted, before, after, written = converted+1, before+sizeBefore, after+sizeAfter, written+sizeWritten
		}
		if time.Since(w.savedAt) >= sessionStorageSaveEvery {
			w.saveWatermarks()
		}
	}
	if converted > 0 {
		w.logger.InfoContext(ctx, "daemon: session storage conversion pass complete",
			"sessions", converted, "bytes_before", before, "bytes_after", after, "bytes_written", written)
	}
	if len(w.rewrites) > 0 && pauseFor(ctx, w.settleDelay) {
		w.saveWatermarks()
	}
}

func (w *sessionStorageWorker) largestFirst(ids []string) []string {
	sizes := make(map[string]int64, len(ids))
	pending := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, skip := w.skipped[id]; skip {
			continue
		}
		// A session without a database has nothing to convert.
		info, err := os.Stat(store.SessionDBFile(filepath.Join(w.sessionsDir, id)))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		sizes[id] = info.Size()
		pending = append(pending, id)
	}
	slices.SortFunc(pending, func(a, b string) int {
		return cmp.Or(cmp.Compare(sizes[b], sizes[a]), cmp.Compare(a, b))
	})
	return pending
}

// convert runs the steps of one session, with a rest after each one.
func (w *sessionStorageWorker) convert(ctx context.Context, id string) (*sessiondb.ContentConversion, error) {
	conversion, err := w.sessions.StoredContentConversion(ctx, id)
	if err != nil {
		return nil, err
	}
	if w.watermarks != nil {
		rewrite := w.watermarks.rewrite(id)
		conversion.Began, conversion.Ended = rewrite.began, rewrite.ended
		w.rewrites = append(w.rewrites, rewrite)
	}
	for {
		if w.draining() {
			return conversion, admission.ErrDraining
		}
		started := time.Now()
		done, err := conversion.Step(ctx)
		if err != nil {
			return conversion, err
		}
		if !pauseFor(ctx, sessionStorageRestRatio*time.Since(started)) {
			return conversion, ctx.Err()
		}
		if done {
			return conversion, nil
		}
	}
}

// finish records or reports the result of one session and reports whether it is converted.
func (w *sessionStorageWorker) finish(ctx context.Context, id string, err error) bool {
	outcome := store.SessionStorageConverted
	switch {
	case err == nil:
	case errors.Is(err, sessiondb.ErrSessionDBInUse), errors.Is(err, session.ErrSessionNotFound),
		errors.Is(err, os.ErrNotExist):
		// A later pass continues with the rows that are still inline. A deleted session has none.
		return false
	case errors.Is(err, sessiondb.ErrConversionSpace):
		if !w.spaceLogged {
			w.spaceLogged = true
			w.logger.WarnContext(ctx, "daemon: session storage conversion waits for disk space",
				"session_id", id, "error", err)
		}
		return false
	case errors.Is(err, sessiondb.ErrContentConversionMismatch):
		outcome = store.SessionStorageFailed
		w.logger.ErrorContext(ctx, "daemon: session keeps its old storage format", "session_id", id, "error", err)
	default:
		if w.skipped == nil {
			w.skipped = make(map[string]struct{})
		}
		w.skipped[id] = struct{}{}
		w.logger.WarnContext(ctx, "daemon: session storage conversion failed", "session_id", id, "error", err)
		return false
	}
	if err := w.catalog.RecordSessionStorageConversion(
		ctx, id, sessiondb.ContentStorageFormat, outcome,
	); err != nil {
		if ctx.Err() == nil {
			w.logger.WarnContext(ctx, "daemon: record session storage conversion failed",
				"session_id", id, "error", err)
		}
		return false
	}
	return outcome == store.SessionStorageConverted
}

func (w *sessionStorageWorker) saveWatermarks() {
	w.savedAt = time.Now()
	if len(w.rewrites) == 0 && len(w.watermarks.recentSessions()) == 0 {
		return
	}
	w.rewrites = w.watermarks.recordRewritten(w.rewrites)
	w.watermarks.save(w.logger)
}
