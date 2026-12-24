package sessionsearch

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb"
)

// build is the list of sessions that a start or a new file must read.
type build struct {
	queue []string
	// open has the sessions that the build waits for, also after they left the queue.
	open map[string]struct{}
	// resumeAt is the end of the pause between two sessions.
	resumeAt time.Time
	started  time.Time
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
		x.build = &build{
			queue: plan.queue, open: make(map[string]struct{}, len(plan.queue)),
			started: time.Now(), announce: plan.missing > 0,
		}
		for _, id := range plan.queue {
			x.build.open[id] = struct{}{}
		}
	}
	return nil
}

func (x *Indexer) nextBuild() (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.build == nil || len(x.build.queue) == 0 || x.readsLocked(true) > 0 || x.build.resumeAt.After(time.Now()) {
		return "", false
	}
	return x.build.queue[0], true
}

// buildDelayLocked returns the time until the build can continue. After the queue it only waits for
// marks and removals, and then a slow check is enough.
func (x *Indexer) buildDelayLocked(now time.Time) time.Duration {
	switch {
	case x.build == nil:
		return idle
	case len(x.build.queue) > 0 && x.readsLocked(true) == 0:
		return max(0, x.build.resumeAt.Sub(now))
	default:
		return x.timing.running
	}
}

// leaveQueueLocked removes the first session of the queue. The build can still wait for it.
func (x *Indexer) leaveQueueLocked(sessionID string) {
	if x.build != nil && len(x.build.queue) > 0 && x.build.queue[0] == sessionID {
		x.build.queue = x.build.queue[1:]
		x.build.resumeAt = time.Now().Add(x.timing.pause)
	}
}

// concludeLocked records that the build has a result for the session. A removal or a mark during the
// read makes that result old, and then the next read gives the result.
func (x *Indexer) concludeLocked(sessionID string) {
	read := x.reading[sessionID]
	if x.build != nil && !x.plannedLocked(sessionID) && (read == nil || !read.stale) {
		delete(x.build.open, sessionID)
	}
}

// unplannedBuild returns the sessions that the build waits for and that no read or mark covers.
func (x *Indexer) unplannedBuild() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.build == nil || len(x.build.queue) > 0 {
		return nil
	}
	var sessionIDs []string
	for id := range x.build.open {
		if _, planned := x.marks.due[id]; !planned && x.reading[id] == nil {
			sessionIDs = append(sessionIDs, id)
		}
	}
	return sessionIDs
}

// takeEndedBuild returns the build after its last session was read, failed or went away.
func (x *Indexer) takeEndedBuild() *build {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.build == nil || len(x.build.queue) > 0 || len(x.build.open) > 0 {
		return nil
	}
	ended := x.build
	x.build = nil
	return ended
}

// endBuild records the end of a build. A clear and a delete look the same until the next mark, so
// only the catalog tells that a removed session does not come back.
func (x *Indexer) endBuild(ctx context.Context, store *searchdb.Store) error {
	for _, id := range x.unplannedBuild() {
		exists, err := x.catalog.SearchIndexSessionExists(ctx, id)
		if err != nil {
			return &workError{code: codeCatalogFailed, err: err}
		}
		if !exists {
			x.settle(id)
		}
	}
	ended := x.takeEndedBuild()
	if ended == nil || !ended.announce {
		return nil
	}
	result := BuildResult{Duration: time.Since(ended.started)}
	counts, err := store.Counts(ctx, indexFormat)
	if err != nil {
		x.logger.Warn("session search: count sessions after build", "error", err)
		return nil
	}
	result.Sessions, result.Failed = counts.Searchable, counts.Failed
	x.logger.Info("session search: index is ready",
		"sessions", result.Sessions, "failed", result.Failed, "duration", result.Duration)
	x.events.SearchIndexReady(ctx, result)
	return nil
}
