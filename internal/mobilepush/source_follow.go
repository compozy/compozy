package mobilepush

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
)

const (
	// The wait between two reads of an unreadable session doubles from reloadBase to reloadMax.
	reloadBase = time.Second
	reloadMax  = time.Minute
	// windowReload is the reload key of the complete replay window. A session ID is never empty.
	windowReload = ""
)

// reload is a failed read that waits for its next attempt. It uses real time, because it only paces reads.
type reload struct {
	wait     time.Duration
	next     time.Time
	deadline time.Time
}

// storeFollower turns committed session changes into events. A read that fails is repeated for one replay
// window, so a transient store error does not lose the transition, and other sessions do not wait for it.
type storeFollower struct {
	*StoreSource
	out     chan<- Event
	reloads map[string]reload
}

func (f *storeFollower) run(ctx context.Context, changes <-chan string) {
	timer := time.NewTimer(reloadMax)
	defer timer.Stop()
	for {
		var due <-chan time.Time
		if next, waiting := f.nextReload(); waiting {
			timer.Reset(time.Until(next))
			due = timer.C
		}
		active := true
		select {
		case <-ctx.Done():
			return
		case <-due:
			active = f.loadDue(ctx)
		case id, open := <-changes:
			if !open {
				// A slow subscriber can miss commits, so a new stream replays the window.
				if changes = f.reopen(ctx); changes == nil {
					return
				}
				clear(f.reloads)
				id = windowReload
			}
			// A new commit starts a new retry window for its session.
			delete(f.reloads, id)
			active = f.load(ctx, id)
		}
		if !active {
			return
		}
	}
}

// reopen returns nil only when ctx ends.
func (f *storeFollower) reopen(ctx context.Context) <-chan string {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(resubscribe):
		}
		changes, err := f.changes(ctx)
		if err == nil {
			return changes
		}
		f.logger.WarnContext(ctx, "mobilepush: resubscribe failed", "error", err)
	}
}

func (f *storeFollower) nextReload() (time.Time, bool) {
	var next time.Time
	for _, item := range f.reloads {
		if next.IsZero() || item.next.Before(next) {
			next = item.next
		}
	}
	return next, !next.IsZero()
}

func (f *storeFollower) loadDue(ctx context.Context) bool {
	now := time.Now()
	for _, key := range slices.Sorted(maps.Keys(f.reloads)) {
		if item, waiting := f.reloads[key]; !waiting || item.next.After(now) {
			continue
		}
		if !f.load(ctx, key) {
			return false
		}
	}
	return true
}

// load sends the events of one session, or of every session of the window. It returns false when ctx ended.
// It checks ctx before each read, because send does not see a cancellation when there are no events.
func (f *storeFollower) load(ctx context.Context, key string) bool {
	if ctx.Err() != nil {
		return false
	}
	from := f.now().Add(-ReplayWindow)
	ids := []string{key}
	if key == windowReload {
		recent, err := f.reader.RecentSessionIDs(ctx, from)
		if err != nil {
			f.reloadLater(ctx, key, err)
			return ctx.Err() == nil
		}
		delete(f.reloads, key)
		ids = recent
	}
	var events []Event
	for _, id := range ids {
		if ctx.Err() != nil {
			return false
		}
		next, err := f.sessionEvents(ctx, id, from)
		if err != nil {
			f.reloadLater(ctx, id, err)
			continue
		}
		delete(f.reloads, id)
		events = append(events, next...)
	}
	slices.SortStableFunc(events, func(a, b Event) int { return cmp.Compare(a.Seq, b.Seq) })
	return send(ctx, f.out, events)
}

// reloadLater schedules the next read. It stops one replay window after the first failure, because the
// transition is then too old to alert a phone.
func (f *storeFollower) reloadLater(ctx context.Context, key string, cause error) {
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	item, repeated := f.reloads[key]
	if !repeated {
		item.deadline = now.Add(ReplayWindow)
		f.logger.WarnContext(ctx, "mobilepush: reload failed, retrying", "session_id", key, "error", cause)
	}
	item.wait = min(max(2*item.wait, reloadBase), reloadMax)
	item.next = now.Add(item.wait)
	if item.next.After(item.deadline) {
		delete(f.reloads, key)
		f.logger.WarnContext(ctx, "mobilepush: reload stopped", "session_id", key, "error", cause)
		return
	}
	f.reloads[key] = item
}
