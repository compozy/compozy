// Package sessionrows serves saved session rows from a consistent SQLite snapshot.
package sessionrows

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

type Revision uint64

type Change struct {
	SessionIDs  []string
	WorktreeIDs []string
	All         bool
}

const dirtyLimit = 500

// The low bit marks an unpublished commit. Readers check the revision with one atomic load.
type Tracker struct {
	state    atomic.Uint64
	registry atomic.Pointer[registry]
	mu       sync.Mutex
	pending  int
	base     Revision
	dirty    dirtySet
}

type dirtySet struct {
	all                 bool
	sessions, worktrees map[string]struct{}
}

func (d *dirtySet) contains(key any, worktree bool) bool {
	id, ok := key.(string)
	if !ok {
		return false
	}
	ids := d.sessions
	if worktree {
		ids = d.worktrees
	}
	_, seen := ids[id]
	return seen
}

func (d *dirtySet) add(id string, worktree bool) {
	if d.all || id == "" {
		return
	}
	ids := &d.sessions
	if worktree {
		ids = &d.worktrees
	}
	if *ids == nil {
		*ids = make(map[string]struct{})
	}
	(*ids)[id] = struct{}{}
	if len(d.sessions)+len(d.worktrees) > dirtyLimit {
		*d = dirtySet{all: true}
	}
}

func (d *dirtySet) merge(c Change) {
	if c.All {
		*d = dirtySet{all: true}
		return
	}
	for _, id := range c.SessionIDs {
		d.add(id, false)
	}
	for _, id := range c.WorktreeIDs {
		d.add(id, true)
	}
}

func (d *dirtySet) take() Change {
	change := Change{
		All:         d.all,
		SessionIDs:  slices.Collect(maps.Keys(d.sessions)),
		WorktreeIDs: slices.Collect(maps.Keys(d.worktrees)),
	}
	*d = dirtySet{}
	return change
}

func (t *Tracker) Begin() {
	t.mu.Lock()
	t.pending++
	t.state.Or(1)
	t.mu.Unlock()
}

func (t *Tracker) Publish(change Change) {
	t.mu.Lock()
	t.dirty.merge(change)
	if t.pending > 0 {
		t.pending--
	}
	state := t.state.Load() + 2
	if t.pending == 0 {
		state &^= 1
	}
	t.state.Store(state)
	t.mu.Unlock()
}

func (t *Tracker) Stable() (Revision, bool) {
	state := t.state.Load()
	return Revision(state >> 1), state&1 == 0
}

func (t *Tracker) Take(at Revision) (Change, bool) {
	return t.takeSince(at, at)
}

func (t *Tracker) takeSince(at, from Revision) (Change, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if rev, ok := t.Stable(); !ok || rev != at {
		return Change{}, false
	}
	// A second reader can start during a manager restart, after the first store drained the delta.
	change := t.dirty.take()
	if from < t.base {
		change.All = true
	}
	t.base = at
	return change, true
}

func (t *Tracker) restore(change Change, at, from Revision) {
	t.mu.Lock()
	t.dirty.merge(change)
	if t.base == at {
		t.base = from
	}
	t.mu.Unlock()
}
