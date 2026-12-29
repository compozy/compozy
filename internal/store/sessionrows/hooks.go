package sessionrows

import (
	"bytes"

	"github.com/compozy/compozy/internal/store"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var _ store.SQLiteWriteObserver = (*Tracker)(nil)

// database/sql serializes all driver calls for one connection.
type writer struct {
	tracker        *Tracker
	hooks          sqlite.HookRegisterer
	single, paused bool
	dirty          dirtySet
	old, next      []any
	begun          bool
	published      Change
}

func (t *Tracker) InstallSQLiteHooks(hooks sqlite.HookRegisterer) store.SQLiteWriteHooks {
	w := &writer{tracker: t, hooks: hooks}
	hooks.RegisterPreUpdateHook(w.preUpdate)
	hooks.RegisterCommitHook(w.commit)
	hooks.RegisterRollbackHook(w.rollback)
	return store.SQLiteWriteHooks{
		BeforeSingleExec: func() { w.single = true },
		AfterSingleExec:  w.endSingleExec,
		AfterWrite:       w.after,
	}
}

func (w *writer) endSingleExec() {
	w.single = false
	if w.paused {
		w.hooks.RegisterPreUpdateHook(w.preUpdate)
		w.paused = false
	}
}

func (w *writer) commit() int32 {
	if !w.dirty.all && len(w.dirty.sessions) == 0 && len(w.dirty.worktrees) == 0 {
		return 0
	}
	if !w.begun {
		w.tracker.Begin()
	}
	// A driver call can execute more than one complete transaction.
	w.begun = true
	w.dirty.merge(w.published)
	w.published = w.dirty.take()
	return 0
}

func (w *writer) rollback() {
	// The hook can run after a failed commit. Keep the publication until the driver returns.
	w.dirty.reset(false)
}

func (w *writer) after() {
	if !w.begun {
		return
	}
	w.tracker.Publish(w.published)
	w.published = Change{}
	w.begun = false
}

func (w *writer) preUpdate(data sqlite.SQLitePreUpdateData) {
	if w.dirty.all || data.DatabaseName != "main" {
		return
	}
	r := w.tracker.registry.Load()
	if r == nil {
		if _, tracked := sources[data.TableName]; tracked {
			w.dirty.reset(true)
		}
		return
	}
	if tbl, ok := (*r)[data.TableName]; ok {
		w.collect(tbl, &data)
	}
}

func (w *writer) collect(tbl table, data *sqlite.SQLitePreUpdateData) {
	if tbl.key < 0 && data.Op != sqlite3.SQLITE_UPDATE {
		w.dirty.reset(true)
		return
	}
	width := tbl.key + 1
	if data.Op == sqlite3.SQLITE_UPDATE {
		width = tbl.width
	}
	if width > data.Count() {
		w.dirty.reset(true)
		return
	}
	if width > cap(w.old) {
		w.old, w.next = make([]any, width), make([]any, width)
	}
	old, next := w.old[:width], w.next[:width]
	if data.Op == sqlite3.SQLITE_UPDATE && tbl.prefix > 0 {
		before, after := old[:tbl.prefix], next[:tbl.prefix]
		if !w.readValues(data, before, after) {
			clear(before)
			clear(after)
			return
		}
		changed := tbl.changed(before, after)
		if changed {
			w.addKeys(tbl, before[tbl.key], after[tbl.key])
		}
		// The key itself is tracked. Equal prefixes therefore identify the same owner.
		covered := changed || w.dirty.contains(before[tbl.key], tbl.worktree)
		clear(before)
		clear(after)
		if covered {
			return
		}
	}
	defer clear(old)
	defer clear(next)
	if !w.readValues(data, old, next) || data.Op == sqlite3.SQLITE_UPDATE && !tbl.changed(old, next) {
		return
	}
	if tbl.key < 0 {
		w.dirty.reset(true)
		return
	}
	w.addKeys(tbl, old[tbl.key], next[tbl.key])
}

func (w *writer) readValues(data *sqlite.SQLitePreUpdateData, old, next []any) bool {
	if data.Op != sqlite3.SQLITE_INSERT && data.Old(old...) != nil ||
		data.Op != sqlite3.SQLITE_DELETE && data.New(next...) != nil {
		w.dirty.reset(true)
		return false
	}
	return true
}

func (w *writer) addKeys(tbl table, old, next any) {
	before, oldOK := old.(string)
	after, nextOK := next.(string)
	if old != nil && !oldOK || next != nil && !nextOK {
		w.dirty.reset(true)
		return
	}
	w.dirty.add(before, tbl.worktree)
	if before != after {
		w.dirty.add(after, tbl.worktree)
	}
	// Once all rows are dirty, skip the driver's per-row name conversions. The pinned
	// modernc driver releases the callback registry lock before dispatch. Registration
	// replaces the callback under SQLite's recursive mutex without running SQL.
	// A script could roll back and start a second transaction. Never pause it.
	if w.single && w.dirty.all {
		w.hooks.RegisterPreUpdateHook(nil)
		w.paused = true
	}
}

func (t table) changed(old, next []any) bool {
	for _, i := range t.columns {
		if i >= len(old) {
			break
		}
		if a, ok := old[i].([]byte); ok {
			if b, ok := next[i].([]byte); !ok || !bytes.Equal(a, b) {
				return true
			}
		} else if old[i] != next[i] {
			return true
		}
	}
	return false
}
