package sessionrows

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"modernc.org/sqlite"
)

type rowHookProbe struct {
	preUpdate sqlite.PreUpdateHookFn
	commit    sqlite.CommitHookFn
	rollback  sqlite.RollbackHookFn
}

func (h *rowHookProbe) RegisterPreUpdateHook(fn sqlite.PreUpdateHookFn) { h.preUpdate = fn }
func (h *rowHookProbe) RegisterCommitHook(fn sqlite.CommitHookFn)       { h.commit = fn }
func (h *rowHookProbe) RegisterRollbackHook(fn sqlite.RollbackHookFn)   { h.rollback = fn }

type rowFixture struct {
	tracker              Tracker
	row                  store.SessionCatalogRow
	pages, facets, loads int
	last                 Change
	beforePin            func()
	fail                 bool
	overLimit            bool
}

func (f *rowFixture) LoadSessionRows(_ context.Context, pin func() (Change, bool)) (Rows, error) {
	f.loads++
	row := f.row
	if f.beforePin != nil {
		f.beforePin()
	}
	change, ok := pin()
	if !ok {
		return Rows{}, nil
	}
	f.last = change
	if f.fail {
		return Rows{}, errors.New("load failed")
	}
	if f.overLimit {
		return Rows{OverLimit: true}, nil
	}
	return Rows{Sessions: []store.SessionCatalogRow{row}}, nil
}

func (f *rowFixture) PageSessions(context.Context, store.SessionCatalogPageQuery) (store.SessionCatalogPage, error) {
	f.pages++
	return store.SessionCatalogPage{Total: 99}, nil
}

func (f *rowFixture) SessionCatalogFacets(
	context.Context,
	store.SessionCatalogPageQuery,
) (store.SessionCatalogFacetResult, error) {
	f.facets++
	return store.SessionCatalogFacetResult{Later: 99}, nil
}

func (*rowFixture) SessionCatalogAncestors(
	context.Context,
	store.SessionCatalogPageQuery,
	[]string,
) ([]store.SessionInfo, error) {
	return nil, errors.New("unexpected SQL ancestor read")
}

func newRowFixture(t *testing.T) (*rowFixture, *Store, store.SessionCatalogPageQuery) {
	t.Helper()
	f := &rowFixture{row: store.SessionCatalogRow{
		SessionInfo: store.SessionInfo{ID: "a", Name: "initial", ProfileID: store.DefaultProfileID, State: "stopped"},
		Badge:       badgeStopped, Position: store.SessionManualUnplacedPosition,
	}}
	q := store.SessionCatalogPageQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		Sort:      "recent",
		Limit:     5,
	}
	return f, New(&f.tracker, f, f), q
}

func (f *rowFixture) publish(name string) {
	f.tracker.Begin()
	f.row.Name = name
	f.tracker.Publish(Change{SessionIDs: []string{f.row.ID}})
}

func TestSessionRows(t *testing.T) {
	t.Parallel()
	t.Run("Should discard a read pinned before a concurrent commit", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		if err := s.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.publish("first")
		read, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		f.beforePin = func() { once.Do(func() { close(read); <-release }) }
		done := make(chan error, 1)
		go func() {
			p, err := s.PageSessions(t.Context(), q)
			if err == nil && (len(p.Sessions) != 1 || p.Sessions[0].Name != "second") {
				err = fmt.Errorf("page after the commit = %+v", p)
			}
			done <- err
		}()
		select {
		case <-read:
		case err := <-done:
			t.Fatalf("read ended before the pin: %v", err)
		}
		f.publish("second")
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if f.loads != 3 || f.pages != 0 {
			t.Fatalf("loads=%d SQL pages=%d", f.loads, f.pages)
		}
	})
	t.Run("Should use SQL while commits overlap and after three moved revisions", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		if err := s.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.tracker.Begin()
		f.tracker.Begin()
		f.tracker.Publish(Change{SessionIDs: []string{"a"}})
		if p, err := s.PageSessions(t.Context(), q); err != nil || p.Total != 99 || f.pages != 1 {
			t.Fatalf("overlap=%+v err=%v", p, err)
		}
		f.tracker.Publish(Change{WorktreeIDs: []string{"w"}})
		f.beforePin = func() { f.publish("moving") }
		if p, err := s.PageSessions(t.Context(), q); err != nil || p.Total != 99 || f.pages != 2 || f.loads != 4 {
			t.Fatalf("page=%+v err=%v loads=%d SQL=%d", p, err, f.loads, f.pages)
		}
		f.beforePin = nil
		if p, err := s.PageSessions(
			t.Context(),
			q,
		); err != nil || len(p.Sessions) != 1 || p.Sessions[0].Name != "moving" ||
			!slices.Equal(f.last.SessionIDs, []string{"a"}) ||
			!slices.Equal(f.last.WorktreeIDs, []string{"w"}) {
			t.Fatalf("page=%+v err=%v change=%+v", p, err, f.last)
		}
	})
	t.Run("Should return a Later session at its deadline without another write", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		until := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
		now := until.Add(-time.Nanosecond)
		s.now = func() time.Time { return now }
		f.row.Attention = &store.SessionAttention{
			Later: &store.SessionLater{ParkedAt: until.Add(-time.Hour), ReturnAt: &until},
		}
		q.Later = store.SessionLaterExclude
		if err := s.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, want := range []int{0, 1} {
			p, err := s.PageSessions(t.Context(), q)
			if err != nil || len(p.Sessions) != want || p.Total != want {
				t.Fatalf("at %s: page=%+v error=%v", now, p, err)
			}
			facets, err := s.SessionCatalogFacets(t.Context(), q)
			if err != nil || facets.Later != 1-want || facets.Facets.All != want || f.loads != 1 {
				t.Fatalf("at %s: facets=%+v error=%v loads=%d", now, facets, err, f.loads)
			}
			now = until
		}
	})
	t.Run("Should use SQL before startup and restore dirty IDs after failed reads", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		checkSQL := func(want int) {
			t.Helper()
			p, err := s.PageSessions(t.Context(), q)
			if err != nil || p.Total != 99 || f.pages != want {
				t.Fatalf("SQL page=%+v calls=%d err=%v", p, f.pages, err)
			}
			facets, err := s.SessionCatalogFacets(t.Context(), q)
			if err != nil || facets.Later != 99 || f.facets != want {
				t.Fatalf("SQL facets=%+v calls=%d err=%v", facets, f.facets, err)
			}
		}
		checkSQL(1)
		if f.loads != 0 {
			t.Fatal("a cold read started a load")
		}
		if err := s.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.publish("after")
		f.fail = true
		checkSQL(2)
		if got := s.current.Load().byID["a"].Name; got != "initial" {
			t.Fatalf("failed load published %q", got)
		}
		f.fail = false
		p, err := s.PageSessions(t.Context(), q)
		if err != nil || len(p.Sessions) != 1 || p.Sessions[0].Name != "after" || f.pages != 2 || f.last.All ||
			!slices.Equal(f.last.SessionIDs, []string{"a"}) {
			t.Fatalf("page=%+v change=%+v err=%v", p, f.last, err)
		}
	})
	t.Run("Should release saved rows and use SQL until the catalog fits again", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		if err := s.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.overLimit = true
		f.publish("too many")
		for i := 1; i <= 2; i++ {
			p, err := s.PageSessions(t.Context(), q)
			if err != nil || p.Total != 99 || f.pages != i {
				t.Fatalf("page=%+v calls=%d err=%v", p, f.pages, err)
			}
			facets, err := s.SessionCatalogFacets(t.Context(), q)
			if err != nil || facets.Later != 99 || f.facets != i {
				t.Fatalf("facets=%+v calls=%d err=%v", facets, f.facets, err)
			}
			if count, size := s.SessionRowsMemory(); count != 0 || size != 0 || s.current.Load() != nil ||
				s.Supports(q) || f.loads != 2 || f.last.All {
				t.Fatalf("memory=%d,%d loads=%d change=%+v", count, size, f.loads, f.last)
			}
		}
		f.overLimit = false
		f.publish("fits")
		p, err := s.PageSessions(t.Context(), q)
		if err != nil || len(p.Sessions) != 1 || p.Sessions[0].Name != "fits" ||
			!s.Supports(q) || f.loads != 3 || !f.last.All || f.pages != 2 {
			t.Fatalf("recovery=%+v loads=%d change=%+v err=%v", p, f.loads, f.last, err)
		}
	})
	t.Run("Should retry an oversized startup catalog during the periodic audit", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		f.overLimit = true
		for range 2 {
			if err := s.Warm(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if s.Supports(q) || f.loads != 1 || !f.last.All {
			t.Fatalf("startup loads=%d change=%+v", f.loads, f.last)
		}
		f.overLimit = false
		if _, err := s.refresh(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		p, err := s.PageSessions(t.Context(), q)
		if err != nil || !s.Supports(q) || f.loads != 2 || !f.last.All || len(p.Sessions) != 1 || f.pages != 0 {
			t.Fatalf("after audit=%+v loads=%d change=%+v err=%v", p, f.loads, f.last, err)
		}
	})
	t.Run("Should reject a delta that exceeds the limit after the merge", func(t *testing.T) {
		t.Parallel()
		saved := &snapshot{byID: make(map[string]*store.SessionCatalogRow, MaxSessions)}
		existing := &store.SessionCatalogRow{}
		for i := range MaxSessions {
			saved.byID[fmt.Sprint(i)] = existing
		}
		var added store.SessionCatalogRow
		added.ID = "new"
		rows := Rows{Sessions: []store.SessionCatalogRow{added}}
		if next := assemble(saved, rows, Change{SessionIDs: []string{"new"}}, 1); next != nil {
			t.Fatal("the merged rows exceeded the catalog limit")
		}
	})
	t.Run("Should load once for concurrent readers and repair external drift", func(t *testing.T) {
		t.Parallel()
		f, s, q := newRowFixture(t)
		if err := s.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.publish("next")
		var wg sync.WaitGroup
		var failures atomic.Int32
		for range 10 {
			wg.Go(func() {
				p, err := s.PageSessions(t.Context(), q)
				if err != nil || len(p.Sessions) != 1 || p.Sessions[0].Name != "next" {
					failures.Add(1)
				}
			})
		}
		wg.Wait()
		if failures.Load() != 0 || f.loads != 2 {
			t.Fatalf("failures=%d loads=%d", failures.Load(), f.loads)
		}
		if count, size := s.SessionRowsMemory(); count != 1 || size <= 0 {
			t.Fatalf("memory=%d,%d", count, size)
		}
		f.row.Name = "external"
		if _, err := s.refresh(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		p, err := s.PageSessions(t.Context(), q)
		if err != nil || len(p.Sessions) != 1 || p.Sessions[0].Name != "external" {
			t.Fatalf("repaired=%+v err=%v", p, err)
		}
	})
	t.Run(
		"Should publish a failed commit after its hook and retain earlier commits in the same call",
		func(t *testing.T) {
			t.Parallel()
			var tracker Tracker
			w := writer{tracker: &tracker}
			w.dirty.add("first", false)
			w.commit()
			w.dirty.add("failed", false)
			w.commit()
			w.rollback()
			if _, stable := tracker.Stable(); stable {
				t.Fatal("a failed commit exposed a revision before the driver returned")
			}
			w.after()
			w.after()
			revision, stable := tracker.Stable()
			change, taken := tracker.Take(revision)
			slices.Sort(change.SessionIDs)
			if revision != 1 || !stable || !taken || !slices.Equal(change.SessionIDs, []string{"failed", "first"}) {
				t.Fatalf("revision=%d, stable=%t, taken=%t, change=%+v", revision, stable, taken, change)
			}
		},
	)
	t.Run("Should reload missed changes when two managers share a writer during restart", func(t *testing.T) {
		t.Parallel()
		f, first, q := newRowFixture(t)
		if err := first.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.publish("during restart")
		second := New(&f.tracker, f, f)
		if err := second.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.publish("after restart")
		page, err := first.PageSessions(t.Context(), q)
		if err != nil || !f.last.All || len(page.Sessions) != 1 || page.Sessions[0].Name != "after restart" {
			t.Fatalf("page=%+v change=%+v err=%v", page, f.last, err)
		}
	})
	t.Run("Should isolate repeated batches across commit, rollback and full reload", func(t *testing.T) {
		t.Parallel()
		var tracker Tracker
		w := writer{tracker: &tracker}
		take := func(want Revision) Change {
			t.Helper()
			w.commit()
			w.after()
			at, stable := tracker.Stable()
			change, ok := tracker.Take(at)
			if !ok || !stable || at != want {
				t.Fatalf("revision=%d want=%d stable=%t ok=%t", at, want, stable, ok)
			}
			return change
		}
		for i := range 499 {
			w.dirty.add(fmt.Sprint(i), false)
		}
		w.dirty.add("tree", true)
		first := take(1)
		w.dirty.add("discard", false)
		w.dirty.add("discard", true)
		w.rollback()
		if got := take(1); got.All || len(got.SessionIDs)+len(got.WorktreeIDs) != 0 {
			t.Fatalf("rollback left changes=%+v", got)
		}
		for i := range 501 {
			w.dirty.add(fmt.Sprint(i), false)
		}
		if got := take(2); !got.All || len(got.SessionIDs)+len(got.WorktreeIDs) != 0 {
			t.Fatalf("full reload retained IDs=%+v", got)
		}
		w.dirty.add("next", false)
		w.dirty.add("new-tree", true)
		if got := take(3); got.All || !slices.Equal(got.SessionIDs, []string{"next"}) ||
			!slices.Equal(got.WorktreeIDs, []string{"new-tree"}) {
			t.Fatalf("new transaction=%+v", got)
		}
		if first.All || len(first.SessionIDs) != 499 || !slices.Contains(first.SessionIDs, "498") ||
			!slices.Equal(first.WorktreeIDs, []string{"tree"}) {
			t.Fatalf("first publication changed=%+v", first)
		}
	})
	t.Run("Should pause row callbacks only after a single statement exceeds the dirty limit", func(t *testing.T) {
		t.Parallel()
		var tracker Tracker
		var probe rowHookProbe
		hooks := tracker.InstallSQLiteHooks(&probe)
		hooks.BeforeSingleExec()
		// Use the callback itself to signal a full reload when the registry is unavailable.
		probe.preUpdate(sqlite.SQLitePreUpdateData{DatabaseName: "main", TableName: "sessions"})
		if probe.preUpdate == nil {
			t.Fatal("a full load without the ID limit paused the callback")
		}
		probe.rollback()
		hooks.AfterSingleExec()
		hooks.AfterWrite()
		w := writer{tracker: &tracker, hooks: &probe, single: true}
		for i := range dirtyLimit {
			w.addKeys(table{}, nil, fmt.Sprint(i))
		}
		w.addKeys(table{}, nil, "1")
		if probe.preUpdate == nil || w.dirty.all {
			t.Fatal("a repeated ID paused the callback")
		}
		w.addKeys(table{}, nil, "extra")
		if probe.preUpdate != nil || !w.dirty.all || probe.commit == nil || probe.rollback == nil {
			t.Fatal("expected only the row callback to pause after the limit")
		}
		w.rollback()
		w.endSingleExec()
		if probe.preUpdate == nil {
			t.Fatal("the callback stayed disabled after rollback")
		}
		for i := range dirtyLimit + 1 {
			w.addKeys(table{}, nil, fmt.Sprint(i))
		}
		if probe.preUpdate == nil || !w.dirty.all {
			t.Fatal("a script must keep the row callback across transactions")
		}
	})
	t.Run("Should reload the whole catalog after more than 500 unique IDs", func(t *testing.T) {
		t.Parallel()
		var tracker Tracker
		ids := make([]string, 0, 501)
		for i := range 501 {
			ids = append(ids, fmt.Sprint(i))
		}
		tracker.Begin()
		tracker.Publish(Change{SessionIDs: ids})
		rev, stable := tracker.Stable()
		change, ok := tracker.Take(rev)
		if !stable || !ok || !change.All || len(change.SessionIDs) != 0 {
			t.Fatalf("change=%+v stable=%t ok=%t", change, stable, ok)
		}
	})
}
