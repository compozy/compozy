package sessionsearch

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb"
)

// State tells how complete the answers of a text search are.
type State string

const (
	StateReady State = "ready"
	// StateBuilding has results for the sessions that are ready.
	StateBuilding State = "building"
	// StateDegraded has no result for one or more sessions.
	StateDegraded State = "degraded"
	// StateUnavailable has no text result.
	StateUnavailable State = "unavailable"
)

// resetRequested is the reason of a build that an operator started.
const resetRequested = "rebuild_requested"

// Status describes the index.
type Status struct {
	State           State
	IndexedSessions int64
	TotalSessions   int64
	FailedSessions  int64
	SizeBytes       int64
	LastErrorCode   string
}

// Status reads the state and the totals of every session on the computer. A search database that cannot
// answer gives a state, and not an error.
func (x *Indexer) Status(ctx context.Context) (Status, error) {
	total, err := x.catalog.CountSearchIndexSessions(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("sessionsearch: count sessions: %w", err)
	}
	database, status, hidden := x.snapshot()
	status.TotalSessions = total
	status, err = x.withProgress(ctx, status, hidden, func() (searchdb.Counts, error) {
		if database == nil {
			return searchdb.Counts{}, nil
		}
		return database.Counts(ctx, indexFormat)
	})
	if err != nil {
		return Status{}, err
	}
	size, err := searchdb.Size(x.path)
	if err != nil {
		x.logger.Warn("session search: read index size", "error", err)
	}
	status.SizeBytes = size
	return status, nil
}

// scopeStatus describes the index for the sessions of one caller. It never tells that another session
// exists, and a failure of another session does not make the answer incomplete. It has no file size.
func (x *Indexer) scopeStatus(ctx context.Context, refs []SessionRef) (Status, error) {
	ids := make([]string, len(refs))
	for index := range refs {
		ids[index] = refs[index].ID
	}
	database, status, _ := x.snapshot()
	status.TotalSessions = int64(len(refs))
	return x.withProgress(ctx, status, x.hides(ids), func() (searchdb.Counts, error) {
		if database == nil {
			return searchdb.Counts{}, nil
		}
		return database.CountsOf(ctx, indexFormat, ids)
	})
}

// withProgress adds the counts to a state. hidden tells that a counted session has no result.
func (x *Indexer) withProgress(
	ctx context.Context, status Status, hidden bool, count func() (searchdb.Counts, error),
) (Status, error) {
	counts, err := count()
	if err := ctx.Err(); err != nil {
		return Status{}, fmt.Errorf("sessionsearch: read index status: %w", err)
	}
	if err != nil {
		x.logger.Warn("session search: count indexed sessions", "error", err)
		// The worker can replace the file during this read, which is part of a build.
		if status.State != StateBuilding {
			status.State, status.LastErrorCode = StateUnavailable, codeReadFailed
		}
	}
	status.IndexedSessions, status.FailedSessions = min(counts.Searchable, status.TotalSessions), counts.Failed
	if status.State == StateReady && (status.FailedSessions > 0 || hidden) {
		status.State = StateDegraded
	}
	if status.State == StateReady {
		status.LastErrorCode = ""
	}
	return status, nil
}

func (x *Indexer) hides(sessionIDs []string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.ContainsFunc(sessionIDs, func(id string) bool {
		_, hidden := x.hidden[id]
		return hidden
	})
}

func (x *Indexer) snapshot() (*searchdb.Store, Status, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	status := Status{State: StateReady, LastErrorCode: x.lastError}
	switch {
	case x.store == nil && x.failing:
		status.State = StateUnavailable
	case x.buildingLocked():
		status.State = StateBuilding
	case x.failing:
		status.State = StateDegraded
	}
	return x.store, status, len(x.hidden) > 0
}

func (x *Indexer) buildingLocked() bool {
	return x.store == nil || x.reset != "" || !x.compared || x.build != nil
}

// Rebuild deletes the index and reads every session again. It returns before the work starts, and
// does nothing while a build runs.
func (x *Indexer) Rebuild(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("sessionsearch: rebuild index: %w", err)
	}
	x.mu.Lock()
	if !x.failing && x.buildingLocked() {
		x.mu.Unlock()
		return nil
	}
	if x.reset == "" {
		x.reset = resetRequested
	}
	x.failing, x.retryAt = false, time.Time{}
	x.mu.Unlock()
	x.signal()
	return nil
}
