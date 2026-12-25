package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	traceCallType   = acp.EventTypeToolCall
	traceResultType = acp.EventTypeToolResult

	// Scans start small, because most pages end in the first chunk, and grow for long sessions.
	traceMinChunk = 512
	traceMaxChunk = 4096
)

var (
	_ transcript.TraceReader = (*SessionDB)(nil)
	_ transcript.TraceReader = (*ReadOnlySessionDB)(nil)
	_ transcript.TraceReader = (*readOnlyPoolLease)(nil)
)

// SessionTrace reads one page of turns and tool calls without their bodies.
func (s *SessionDB) SessionTrace(
	ctx context.Context, request transcript.TraceRequest,
) (transcript.TracePage, error) {
	if s == nil || s.db == nil {
		return transcript.TracePage{}, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.TracePage{}, store.ErrClosed
	}
	return querySessionTrace(ctx, s.readDB, request)
}

// SessionTrace reads one page of turns and tool calls without a live writer.
func (s *ReadOnlySessionDB) SessionTrace(
	ctx context.Context, request transcript.TraceRequest,
) (transcript.TracePage, error) {
	if s == nil || s.db == nil {
		return transcript.TracePage{}, errors.New("store: read-only session database is required")
	}
	return querySessionTrace(ctx, s.db, request)
}

func (l *readOnlyPoolLease) SessionTrace(
	ctx context.Context, request transcript.TraceRequest,
) (transcript.TracePage, error) {
	if l == nil || l.entry == nil || l.entry.recorder == nil {
		return transcript.TracePage{}, errors.New("store: read-only pool lease recorder is required")
	}
	reader, ok := l.entry.recorder.(transcript.TraceReader)
	if !ok {
		return transcript.TracePage{}, errors.New("store: pooled recorder has no session trace")
	}
	return reader.SessionTrace(ctx, request)
}

// traceReader answers one request from one read snapshot.
type traceReader struct {
	tx         *sql.Tx
	query      transcript.TraceQuery
	epoch      int64
	generation int64
	active     string
	// last is the newest retained sequence of the snapshot.
	last int64
}

func querySessionTrace(
	ctx context.Context, db *sql.DB, request transcript.TraceRequest,
) (page transcript.TracePage, err error) {
	if ctx == nil {
		return transcript.TracePage{}, errors.New("store: session trace context is required")
	}
	before, after, err := request.Query.Cursors()
	if err != nil {
		return transcript.TracePage{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return transcript.TracePage{}, fmt.Errorf("store: begin session trace: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close session trace: %w", rollbackErr))
		}
	}()
	reader := &traceReader{tx: tx, query: request.Query, epoch: request.Epoch}
	if err := reader.open(ctx, request.ActiveTurn); err != nil {
		return transcript.TracePage{}, err
	}
	page, err = reader.read(ctx, before, after)
	if err != nil {
		return transcript.TracePage{}, err
	}
	if err := commitTranscriptRead(ctx, tx); err != nil {
		return transcript.TracePage{}, fmt.Errorf("store: commit session trace: %w", err)
	}
	page.SessionID = request.Query.SessionID
	return page, nil
}

// open pins the snapshot before it asks for the active turn. A turn that starts later has no event
// in the snapshot, and a turn that ends later still has its terminal event after the cursor.
func (r *traceReader) open(ctx context.Context, activeTurn func() string) error {
	state, err := loadProjectionState(ctx, r.tx)
	if err != nil {
		return err
	}
	r.generation = state.Generation
	r.last, err = r.sequence(ctx, "SELECT MAX(sequence) FROM events WHERE archived = 0", 0)
	if err != nil {
		return err
	}
	if activeTurn != nil {
		r.active = activeTurn()
	}
	return nil
}

func (r *traceReader) read(
	ctx context.Context, before *transcript.TraceBefore, after *transcript.TraceAfter,
) (transcript.TracePage, error) {
	switch {
	case before != nil && r.current(before.Epoch, before.Generation):
		return r.page(ctx, before.Position)
	case after != nil && r.current(after.Epoch, after.Generation):
		return r.changes(ctx, *after)
	}
	page, err := r.page(ctx, math.MaxInt64)
	if err != nil {
		return transcript.TracePage{}, err
	}
	page.NextAfter = r.after(r.last, r.last)
	page.Reset = before != nil || after != nil
	return page, nil
}

func (r *traceReader) current(epoch, generation int64) bool {
	return epoch == r.epoch && generation == r.generation
}

func (r *traceReader) after(changed, position int64) string {
	return transcript.TraceAfter{
		Epoch: r.epoch, Generation: r.generation, Changed: changed, Position: position,
	}.String()
}

// page returns the newest units that start before the position.
func (r *traceReader) page(ctx context.Context, before int64) (transcript.TracePage, error) {
	from, to, err := r.window(ctx, before)
	if err != nil {
		return transcript.TracePage{}, err
	}
	units, older, err := r.unitsBefore(ctx, from, to)
	if err != nil {
		return transcript.TracePage{}, err
	}
	turns, err := r.finish(ctx, units)
	if err != nil {
		return transcript.TracePage{}, err
	}
	page := transcript.TracePage{Turns: tracePageTurns(units, turns, nil)}
	if older {
		page.NextBefore = transcript.TraceBefore{
			Epoch: r.epoch, Generation: r.generation, Position: units[len(units)-1].position,
		}.String()
	}
	return page, nil
}

// window returns the sequence range [from, to) that can have a unit of the time range.
func (r *traceReader) window(ctx context.Context, before int64) (from, to int64, err error) {
	to = min(before, r.last+1)
	if !r.query.Since.IsZero() {
		from, err = r.sequence(ctx, "SELECT MIN(sequence) FROM events WHERE timestamp >= ?",
			r.last+1, store.FormatTimestamp(r.query.Since))
		if err != nil {
			return 0, 0, err
		}
	}
	if !r.query.Until.IsZero() {
		last, err := r.sequence(ctx, "SELECT MAX(sequence) FROM events WHERE timestamp < ?",
			0, store.FormatTimestamp(r.query.Until))
		if err != nil {
			return 0, 0, err
		}
		to = min(to, last+1)
	}
	return from, to, nil
}

func (r *traceReader) inRange(start time.Time) bool {
	return !start.Before(r.query.Since) && (r.query.Until.IsZero() || start.Before(r.query.Until))
}

func (r *traceReader) sequence(ctx context.Context, query string, fallback int64, args ...any) (int64, error) {
	var value sql.NullInt64
	if err := r.tx.QueryRowContext(ctx, query, args...).Scan(&value); err != nil {
		return 0, fmt.Errorf("store: read trace sequence: %w", err)
	}
	if !value.Valid {
		return fallback, nil
	}
	return value.Int64, nil
}
