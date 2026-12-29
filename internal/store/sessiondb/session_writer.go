package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/crc32"
	"log/slog"
	"os"
	"time"

	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/store"
)

const (
	sessionPassiveCheckpointEvery = 128
	sessionCacheIdle              = 2 * time.Minute
	// sessionWALTruncateBytes bounds a live session WAL. PASSIVE checkpoints never shrink the
	// file, and frequent readers keep SQLite from restarting it, so it otherwise grows for the
	// whole session.
	sessionWALTruncateBytes = 16 << 20
	// sessionWALCheckpointWait bounds background waits for readers and database family guards.
	sessionWALCheckpointWait = 200 * time.Millisecond
	// sessionWALMaintenanceDelay is the idle time after writes before the writer checkpoints and
	// truncates an oversized WAL, and the first retry delay for a deferred truncation.
	sessionWALMaintenanceDelay = time.Second
	// sessionWALMaintenanceMaxDelay caps the backoff while readers keep deferring truncation.
	sessionWALMaintenanceMaxDelay = 30 * time.Second
)

var errSessionCheckpointDeferred = errors.New("store: session checkpoint admission deferred")

// Spread checkpoints when several sessions start or go idle together. Keep the
// full write interval after the first checkpoint and the original idle deadline
// for oversized WALs.
func sessionCheckpointSchedule(sessionID string) (int, time.Duration) {
	const phases = sessionPassiveCheckpointEvery / 2
	phase := crc32.ChecksumIEEE([]byte(sessionID)) % phases
	return sessionPassiveCheckpointEvery - int(phase), time.Duration(phase) * sessionWALMaintenanceDelay / phases
}

func (s *SessionDB) writerLoop() {
	firstCheckpoint, idleOffset := sessionCheckpointSchedule(s.owner.SessionID)
	writesUntilCheckpoint := firstCheckpoint
	var pending *sessionWriteRequest
	maintenance := time.NewTimer(time.Hour)
	maintenance.Stop()
	defer maintenance.Stop()
	var retryDelay time.Duration
	var backfillPending bool
	write := func(request sessionWriteRequest) {
		var weight int
		profiling.Do(
			s.writerCtx,
			func(context.Context) { pending, weight = s.writePendingChunks(request) },
			"operation",
			"session.write",
		)
		if weight > 0 {
			writesUntilCheckpoint -= weight
			backfillPending = false
			maintenance.Reset(max(retryDelay, s.walMaintenanceDelay()))
		}
	}
	for {
		if writesUntilCheckpoint <= 0 {
			writesUntilCheckpoint = sessionPassiveCheckpointEvery
			select {
			case s.checkpointWake <- struct{}{}:
			default:
			}
		}
		if pending != nil {
			write(*pending)
			continue
		}
		select {
		case req := <-s.writeCh:
			write(req)
		case <-maintenance.C:
			// Only stagger optional backfill. A new write cancels the idle
			// request without resetting the count toward the next checkpoint.
			if !backfillPending && retryDelay == 0 && idleOffset > 0 && s.walTruncationSize() == 0 {
				backfillPending = true
				maintenance.Reset(idleOffset)
				continue
			}
			backfillPending = false
			writesUntilCheckpoint = firstCheckpoint
			if !profiling.Operation(
				s.writerCtx,
				"session.wal",
				func(context.Context) bool { return s.checkpointWAL() },
			) {
				retryDelay = 0
				continue
			}
			retryDelay = min(max(2*retryDelay, s.walMaintenanceDelay()), sessionWALMaintenanceMaxDelay)
			maintenance.Reset(retryDelay)
		case shutdown := <-s.shutdownCh:
			shutdown.result <- s.drainWrites(shutdown.ctx)
			return
		case <-s.writerCtx.Done():
			return
		}
	}
}

// Limit concurrent background syncs when slow storage keeps several sessions
// in a checkpoint. Foreground writes and idle truncation do not use these slots.
var sessionCheckpointSlots = make(chan struct{}, 4)

func (s *SessionDB) passiveCheckpointLoop(idle <-chan time.Time, stopIdle func()) {
	defer close(s.checkpointDone)
	defer stopIdle()
	for {
		select {
		case <-s.writerCtx.Done():
			return
		case <-idle:
			if s.state.Load() == sessionStateOpen {
				if err := store.ShrinkIdleSQLiteCaches(s.writerCtx, s.db); err != nil && s.writerCtx.Err() == nil {
					slog.Default().WarnContext(s.writerCtx, "store: cannot release the session page cache",
						"session_id", s.owner.SessionID, "error", err)
				}
			}
		case <-s.checkpointWake:
			if err := profiling.Operation(
				s.writerCtx,
				"session.wal.passive",
				func(ctx context.Context) error { return s.passiveCheckpoint(ctx, sessionCheckpointSlots) },
			); err != nil &&
				s.writerCtx.Err() == nil {
				if errors.Is(err, errSessionCheckpointDeferred) {
					slog.Default().
						DebugContext(s.writerCtx, "store: passive session wal checkpoint deferred")
					continue
				}
				slog.Default().WarnContext(s.writerCtx, "store: passive session wal checkpoint failed",
					"session_id", s.owner.SessionID, "error", err)
			}
		}
	}
}

func (s *SessionDB) drainWrites(ctx context.Context) error {
	var drainErr error

	for {
		select {
		case <-ctx.Done():
			return errors.Join(drainErr, fmt.Errorf("%w: %w", store.ErrDrainTimeout, ctx.Err()))
		case req := <-s.writeCh:
			result := s.executeWrite(req)
			req.result <- result
			if result.err != nil {
				drainErr = errors.Join(drainErr, result.err)
			}
		default:
			return drainErr
		}
	}
}

func (s *SessionDB) executeWrite(req sessionWriteRequest) sessionWriteResult {
	if err := req.ctx.Err(); err != nil {
		return sessionWriteResult{err: fmt.Errorf("store: session write canceled before execution: %w", err)}
	}

	switch req.kind {
	case sessionWriteEvent:
		event, err := s.writeEvent(req.ctx, req.event)
		return sessionWriteResult{event: event, err: err}
	case sessionWriteEventIfAbsent:
		event, inserted, err := s.writeEventIfAbsent(req.ctx, req.event)
		return sessionWriteResult{event: event, inserted: inserted, err: err}
	case sessionWriteEventBatch:
		events, err := s.writeEventBatch(req.ctx, req.events)
		return sessionWriteResult{events: events, err: err}
	case sessionWriteComponentClaim:
		record, event, err := s.writeComponentClaim(req.ctx, *req.component)
		return sessionWriteResult{component: record, event: event, err: err}
	case sessionWriteComponentFinalize:
		event, err := s.writeComponentFinalize(req.ctx, *req.component)
		return sessionWriteResult{event: event, err: err}
	case sessionWriteUsage:
		return sessionWriteResult{err: s.writeTokenUsage(req.ctx, *req.usage)}
	case sessionWriteHookRun:
		return sessionWriteResult{err: s.writeHookRun(req.ctx, req.hook)}
	case sessionWriteArchive:
		s.transcriptFolds.reset()
		result, err := s.writeArchiveEvents(req.ctx, req.archive)
		return sessionWriteResult{archive: result, err: err}
	case sessionWriteConversationRewindBaselineRefresh:
		return sessionWriteResult{err: s.writeConversationRewindBaselineRefresh(req.ctx, req.baseline)}
	case sessionWriteConversationRewind:
		s.transcriptFolds.reset()
		result, err := s.writeConversationRewind(req.ctx, req.rewind)
		return sessionWriteResult{rewind: result, err: err}
	case sessionWriteRewindFinalization:
		return sessionWriteResult{err: s.writeRewindFinalization(req.ctx, req.finalize)}
	case sessionWriteRewindBarrier:
		// FIFO delivery orders this acknowledgement after every prior transaction.
		return sessionWriteResult{}
	case sessionWriteSaveCheckpoint:
		return sessionWriteResult{err: s.writeSessionCheckpoint(req.ctx, *req.checkpoint)}
	case sessionWritePruneCheckpoints:
		pruned, err := s.writePruneCheckpoints(req.ctx, *req.prune)
		return sessionWriteResult{pruned: pruned, err: err}
	case sessionWriteClear:
		s.transcriptFolds.reset()
		err := clearSessionSQLite(req.ctx, s.db)
		if err != nil {
			err = fmt.Errorf("store: clear session database: %w", err)
		}
		return sessionWriteResult{err: err}
	default:
		return sessionWriteResult{err: fmt.Errorf("store: unsupported session write kind %d", req.kind)}
	}
}

func sessionWriteCheckpointWeight(kind sessionWriteKind, eventCount int) int {
	switch kind {
	case sessionWriteEvent, sessionWriteEventIfAbsent:
		return 1
	case sessionWriteEventBatch:
		return eventCount
	case sessionWriteUsage,
		sessionWriteComponentClaim,
		sessionWriteComponentFinalize,
		sessionWriteHookRun,
		sessionWriteArchive,
		sessionWriteConversationRewind,
		sessionWriteRewindFinalization,
		sessionWriteSaveCheckpoint,
		sessionWritePruneCheckpoints,
		sessionWriteConversationRewindBaselineRefresh:
		return 1
	default:
		return 0
	}
}

func (s *SessionDB) passiveCheckpoint(ctx context.Context, slots chan struct{}) error {
	// Queue before taking a database connection or a family lease. Shutdown
	// can cancel a queued worker without waiting for another session's I/O.
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return ctx.Err()
	}

	admissionCtx, cancel := context.WithTimeout(ctx, sessionWALCheckpointWait)
	defer cancel()
	return s.checkpointWithLease(admissionCtx, func(_ context.Context, connection *sql.Conn) error {
		// Dedicated maintenance must finish I/O to advance the WAL backfill pointer.
		return store.CheckpointPassiveConnection(ctx, connection)
	})
}

// checkpointWAL schedules backfill and truncates once the WAL outgrows the live-session bound. The
// writer calls it only when idle. It reports whether the WAL is still oversized because readers
// outlasted the bounded wait.
func (s *SessionDB) checkpointWAL() bool {
	size := s.walTruncationSize()
	if size == 0 {
		select {
		case s.checkpointWake <- struct{}{}:
		default:
		}
		return false
	}
	ctx, cancel := context.WithTimeout(s.writerCtx, sessionWALCheckpointWait)
	defer cancel()
	err := s.checkpointWithLease(ctx, store.CheckpointTruncateConnection)
	switch {
	case err == nil:
		return false
	case errors.Is(err, context.DeadlineExceeded):
		select {
		case s.checkpointWake <- struct{}{}:
		default:
		}
		slog.Default().DebugContext(s.writerCtx, "store: session wal truncation deferred by readers",
			"wal_bytes", size)
		return true
	default:
		slog.Default().WarnContext(s.writerCtx, "store: truncate session wal failed", "error", err)
		return false
	}
}

func (s *SessionDB) walMaintenanceDelay() time.Duration {
	if delay := s.walMaintenanceDelayOverride.Load(); delay > 0 {
		return time.Duration(delay)
	}
	return sessionWALMaintenanceDelay
}

func (s *SessionDB) walTruncationSize() int64 {
	info, err := os.Stat(s.path + "-wal")
	if err != nil || info.Size() < s.walTruncateLimit() {
		return 0
	}
	return info.Size()
}

func (s *SessionDB) walTruncateLimit() int64 {
	if limit := s.walTruncateBytes.Load(); limit > 0 {
		return limit
	}
	return sessionWALTruncateBytes
}

func (s *SessionDB) checkpointWithLease(
	ctx context.Context,
	checkpoint func(context.Context, *sql.Conn) error,
) (err error) {
	// Acquire the connection before the family lease: opening a pool connection
	// itself takes that lease to verify the immutable database identity.
	// Maintenance has its own already-verified connection. Borrowing the writer's
	// last idle connection would force a foreground write to reopen under the
	// family lease held by this checkpoint's potentially slow filesystem sync.
	connection, err := s.checkpointDB.Conn(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.Join(errSessionCheckpointDeferred, err)
		}
		return fmt.Errorf("store: acquire session checkpoint connection: %w", err)
	}
	defer func() {
		if closeErr := connection.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: release session checkpoint connection: %w", closeErr))
		}
	}()
	lease, err := AcquireFamilyLease(ctx, s.path)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.Join(errSessionCheckpointDeferred, err)
		}
		return err
	}
	defer lease.Release()
	err = checkpoint(ctx, connection)
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.Join(errSessionCheckpointDeferred, err)
	}
	return err
}
