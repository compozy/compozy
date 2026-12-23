package sessionsearch

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb"
)

// build is the list of sessions that a start or a new file must read.
type build struct {
	queue   []string
	started time.Time
	// announce is false when the list only checks sessions that the index has already.
	announce bool
}

// buildPlan is the result of one comparison between the catalog and the index.
type buildPlan struct {
	queue      []string
	unverified map[string]struct{}
	missing    int
}

// planBuild orders the work: pending rows, sessions that changed after their last read, missing
// sessions from newest to oldest, and rows without a session.
func planBuild(sessions []CatalogSession, rows []searchdb.Session) buildPlan {
	indexed := make(map[string]searchdb.Session, len(rows))
	for _, row := range rows {
		indexed[row.ID] = row
	}
	plan := buildPlan{unverified: make(map[string]struct{})}
	var pending, changed, missing, orphans []string
	for _, session := range sessions {
		row, ok := indexed[session.ID]
		delete(indexed, session.ID)
		moved := ok && session.UpdatedAt.UnixMilli() >= row.CheckedAt
		if moved {
			plan.unverified[session.ID] = struct{}{}
		}
		switch {
		case ok && row.State == searchdb.StatePending:
			pending = append(pending, session.ID)
		case !ok || row.Format != indexFormat:
			missing = append(missing, session.ID)
		case moved || row.State == searchdb.StateFailed:
			changed = append(changed, session.ID)
		}
	}
	for _, row := range rows {
		if _, orphan := indexed[row.ID]; orphan {
			orphans = append(orphans, row.ID)
		}
	}
	plan.missing = len(missing)
	plan.queue = append(plan.queue, pending...)
	plan.queue = append(plan.queue, changed...)
	plan.queue = append(plan.queue, missing...)
	plan.queue = append(plan.queue, orphans...)
	return plan
}

// compare runs one time for each opened database.
func (x *Indexer) compare(ctx context.Context, store *searchdb.Store) error {
	x.mu.Lock()
	compared := x.compared
	x.mu.Unlock()
	if compared {
		return nil
	}
	rows, err := store.Sessions(ctx)
	if err != nil {
		return databaseError(codeReadFailed, err)
	}
	sessions, err := x.catalog.SearchIndexSessions(ctx)
	if err != nil {
		return &workError{code: codeCatalogFailed, err: err}
	}
	plan := planBuild(sessions, rows)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.unverified, x.compared = plan.unverified, true
	if len(plan.queue) > 0 {
		x.build = &build{queue: plan.queue, started: time.Now(), announce: plan.missing > 0}
	}
	return nil
}

func (x *Indexer) nextBuild() (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.build == nil {
		return "", false
	}
	return x.build.queue[0], true
}

// finishBuild removes a completed session from the list and records the end of the build.
func (x *Indexer) finishBuild(ctx context.Context, store *searchdb.Store, sessionID string) {
	x.mu.Lock()
	ended := x.build
	if ended == nil || ended.queue[0] != sessionID {
		x.mu.Unlock()
		return
	}
	ended.queue = ended.queue[1:]
	if len(ended.queue) > 0 {
		x.mu.Unlock()
		return
	}
	x.build = nil
	x.mu.Unlock()
	if !ended.announce {
		return
	}
	result := BuildResult{Duration: time.Since(ended.started)}
	counts, err := store.Counts(ctx, indexFormat)
	if err != nil {
		x.logger.Warn("session search: count sessions after build", "error", err)
		return
	}
	result.Sessions, result.Failed = counts.Searchable, counts.Failed
	x.logger.Info("session search: index is ready",
		"sessions", result.Sessions, "failed", result.Failed, "duration", result.Duration)
	x.events.SearchIndexReady(ctx, result)
}
