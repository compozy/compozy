package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (g *SessionRepo) sessionReadError(
	ctx context.Context, query store.SessionListQuery, started time.Time, before sql.DBStats,
	phase string, rowsRead int, err error,
) error {
	if !errors.Is(err, context.DeadlineExceeded) && !store.IsSQLiteBusy(err) {
		return fmt.Errorf("store: %s sessions: %w", phase, err)
	}
	budget := "unbounded"
	if deadline, ok := ctx.Deadline(); ok {
		budget = deadline.Sub(started).Round(time.Microsecond).String()
	}
	after := g.readDB.Stats()
	// Pool counters cover concurrent reads. Filter values can contain private data.
	return fmt.Errorf(
		"store: %s sessions: %w (elapsed=%s budget=%s by_id=%t id_count=%d by_type=%t limit=%d rows_read=%d "+
			"pool_in_use_start=%d pool_in_use_end=%d pool_max=%d pool_wait_count_delta=%d pool_wait_time_delta=%s)",
		phase, err, time.Since(started).Round(time.Microsecond), budget,
		query.ID != "", len(query.IDs), query.SessionType != "", query.Limit, rowsRead,
		before.InUse, after.InUse, after.MaxOpenConnections,
		after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration,
	)
}
