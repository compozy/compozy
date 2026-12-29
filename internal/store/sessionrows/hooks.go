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
	tracker   *Tracker
	dirty     dirtySet
	old, next []any
	begun     bool
	published Change
}

func (t *Tracker) InstallSQLiteHooks(hooks sqlite.HookRegisterer) func() {
	w := &writer{tracker: t}
	hooks.RegisterPreUpdateHook(w.preUpdate)
	hooks.RegisterCommitHook(w.commit)
	hooks.RegisterRollbackHook(w.rollback)
	return w.after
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
	w.dirty = dirtySet{}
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
	if data.DatabaseName != "main" || w.dirty.all {
		return
	}
	r := w.tracker.registry.Load()
	if r == nil {
		if _, tracked := sources[data.TableName]; tracked {
			w.dirty.all = true
		}
		return
	}
	if tbl, ok := (*r)[data.TableName]; ok {
		w.collect(tbl, &data)
	}
}

func (w *writer) collect(tbl table, data *sqlite.SQLitePreUpdateData) {
	if tbl.key < 0 && data.Op != sqlite3.SQLITE_UPDATE {
		w.dirty.all = true
		return
	}
	width := tbl.key + 1
	if data.Op == sqlite3.SQLITE_UPDATE {
		width = tbl.width
	}
	if width > data.Count() {
		w.dirty.all = true
		return
	}
	if width > cap(w.old) {
		w.old, w.next = make([]any, width), make([]any, width)
	}
	old, next := w.old[:width], w.next[:width]
	defer clear(old)
	defer clear(next)
	if !w.readChange(tbl, data, old, next) {
		return
	}
	if tbl.key < 0 {
		w.dirty.all = true
		return
	}
	for _, v := range []any{old[tbl.key], next[tbl.key]} {
		if v == nil {
			continue
		}
		id, ok := v.(string)
		if !ok {
			w.dirty.all = true
			return
		}
		w.dirty.add(id, tbl.worktree)
	}
}

func (w *writer) readChange(tbl table, data *sqlite.SQLitePreUpdateData, old, next []any) bool {
	switch data.Op {
	case sqlite3.SQLITE_INSERT:
		w.dirty.all = data.New(next...) != nil
		return !w.dirty.all
	case sqlite3.SQLITE_DELETE:
		w.dirty.all = data.Old(old...) != nil
		return !w.dirty.all
	}
	// The driver decodes a prefix of columns. A changed identity or name needs no JSON payloads.
	const prefix = 8
	if tbl.key < prefix && tbl.width > prefix*2 {
		if data.Old(old[:prefix]...) != nil || data.New(next[:prefix]...) != nil {
			w.dirty.all = true
			return false
		}
		if tbl.changed(old[:prefix], next[:prefix]) {
			return true
		}
	}
	if data.Old(old...) != nil || data.New(next...) != nil {
		w.dirty.all = true
		return false
	}
	return tbl.changed(old, next)
}

func (t table) changed(old, next []any) bool {
	for _, i := range t.columns {
		if i >= len(old) {
			continue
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
