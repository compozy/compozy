package windowmanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

func TestReconcileBrowserViews(t *testing.T) {
	t.Parallel()

	t.Run("Should keep static view bindings on the global desktop without a lookup", func(t *testing.T) {
		t.Parallel()
		s := validThreeWindowSnapshot()
		s.WorkspaceID = GlobalDesktopWorkspaceID
		bound := func(path string) RouteIntent {
			return RouteIntent{
				Pathname: path,
				Search:   RouteSearch{"workspace": encodeFixture(t, "@user"), "computer": encodeFixture(t, "remote")},
			}
		}
		w := s.Windows["w1"]
		w.App, w.Route, w.InstanceKey = BrowserAppID, bound("/browser"), new("remote:@user")
		w.NavStack = []RouteIntent{bound("/browser/journal"), bound("/browser/brw_a")}
		s.Windows["w1"] = w
		before := encodeFixture(t, s)
		lookup := browserLookupFunc(func(_, _, _, _ string) (BrowserHome, bool) {
			t.Fatal("static views do not need a page lookup")
			return BrowserHome{}, false
		})
		got, changed := ReconcileBrowserLayout(s, lookup, nil)
		if changed || !bytes.Equal(before, encodeFixture(t, got)) || !bytes.Equal(before, encodeFixture(t, s)) {
			t.Fatalf("unexpected route bindings: %+v", got.Windows["w1"])
		}
	})

	for path, key := range map[string]string{"/browser": "workspace-a", "/browser/journal": "workspace-a:journal"} {
		t.Run("Should preserve "+path+" and its adjacent split after the last tab closes [UT-043]", func(t *testing.T) {
			t.Parallel()
			s := retainedReferenceSnapshot()
			dead := s.Windows["w1"]
			dead.App, dead.Route, dead.InstanceKey = BrowserAppID, testRoute("/browser/brw_dead"), new("workspace-a")
			s.Windows["w1"] = dead
			view := s.Windows["w2"]
			view.App, view.Route, view.InstanceKey = BrowserAppID, testRoute(path), new(key)
			view.NavStack = []RouteIntent{testRoute("/browser/brw_ephemeral"), testRoute("/browser/journal")}
			s.Windows["w2"] = view
			closed := &s.ClosedEntries[0].Windows[0]
			closed.App, closed.Route = BrowserAppID, testRoute("/browser/brw_reaped")
			closed.InstanceKey = new("workspace-a")
			s.History = History{
				Undo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
				Redo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
			}
			before := encodeFixture(t, s)
			lookup := browserLookupFunc(func(_, _, id, _ string) (BrowserHome, bool) {
				if id != "brw_dead" && id != "brw_reaped" {
					t.Errorf("unexpected tab lookup %q", id)
				}
				return BrowserHome{}, true
			})
			got, changed := ReconcileBrowserLayout(s, lookup, nil)
			if !changed || !bytes.Equal(before, encodeFixture(t, s)) {
				t.Fatal("reconciliation must update only the returned snapshot")
			}
			requireValidSnapshot(t, got)
			for _, state := range []State{
				snapshotState(got), got.History.Undo[0].Before, got.History.Undo[0].After,
				got.History.Redo[0].Before, got.History.Redo[0].After,
			} {
				if len(state.Windows) != 3 || len(state.ClosedEntries) != 1 || state.Windows["w3"].App != "Three" ||
					!bytes.Equal(encodeFixture(t, state.Desktops), encodeFixture(t, s.Desktops)) {
					t.Fatalf("unexpected retained topology = %+v", state)
				}
				for _, w := range []Window{state.Windows["w1"], state.ClosedEntries[0].Windows[0]} {
					if w.Route.Pathname != "/browser" || valueOrZero(w.InstanceKey) != "workspace-a" {
						t.Fatalf("expected Start in the same Browser: %+v", w)
					}
				}
				if !bytes.Equal(encodeFixture(t, state.Windows["w2"]), encodeFixture(t, view)) {
					t.Fatalf("retained browser view = %+v", state.Windows["w2"])
				}
			}
			if _, changed := ReconcileBrowserLayout(got, lookup, nil); changed {
				t.Fatal("second reconciliation changed the snapshot")
			}
		})
	}

	t.Run("Should retain a dormant tab and skip lookups for malformed paths", func(t *testing.T) {
		t.Parallel()
		s := validThreeWindowSnapshot()
		for id, path := range map[WindowID]string{
			"w1": "/browser/brw_a12", "w2": "/browser/brw_a12/child", "w3": "/browser/brw_A12",
		} {
			w := s.Windows[id]
			w.App, w.Route = BrowserAppID, testRoute(path)
			s.Windows[id] = w
		}
		before := encodeFixture(t, s)
		calls := 0
		lookup := browserLookupFunc(func(_, _, id, _ string) (BrowserHome, bool) {
			calls++
			if id != "brw_a12" {
				t.Errorf("unexpected tab lookup %q", id)
			}
			return BrowserHome{Restorable: true}, true
		})
		got, changed := ReconcileBrowserLayout(s, lookup, nil)
		if calls != 1 || changed || !bytes.Equal(before, encodeFixture(t, got)) {
			t.Fatalf("lookups = %d, retained views = %+v", calls, got.Windows)
		}
		requireValidSnapshot(t, got)
	})
}

type browserLookupFunc func(workspace, computer, tab, session string) (BrowserHome, bool)

func (lookup browserLookupFunc) LookupBrowserHome(workspace, computer, tab, session string) (BrowserHome, bool) {
	return lookup(workspace, computer, tab, session)
}

type layoutWorkspaceResolver struct{}

func (layoutWorkspaceResolver) ResolveWorkspace(
	_ context.Context, ws clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	return clientstate.WorkspaceGeneration(ws), nil
}

func (r layoutWorkspaceResolver) ResolveWorkspaceForPurge(
	ctx context.Context, ws clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	return r.ResolveWorkspace(ctx, ws)
}

func openBrowserLayoutStore(t *testing.T, path string) *clientstate.Engine {
	t.Helper()
	db, err := clientstate.Open(t.Context(), path, layoutWorkspaceResolver{}, clientstate.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func putBrowserLayout(t *testing.T, db clientstate.Service, snapshot Snapshot) []byte {
	t.Helper()
	requireValidSnapshot(t, snapshot)
	raw := append(encodeFixture(t, snapshot), '\n')
	_, err := db.Apply(
		t.Context(),
		clientstate.WorkspaceID(snapshot.WorkspaceID),
		browserLayoutDomain,
		[]clientstate.Op{
			{Kind: clientstate.OpPut, Key: statekeys.Snapshot("profile"), Value: raw},
		},
		clientstate.ApplyOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func browserLayoutEntry(t *testing.T, db clientstate.Service, ws WorkspaceID, key string) clientstate.Entry {
	t.Helper()
	entry, err := db.Get(t.Context(), clientstate.WorkspaceID(ws), browserLayoutDomain, key)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func readBrowserLayout(t *testing.T, db clientstate.Service, ws WorkspaceID) Snapshot {
	t.Helper()
	entry := browserLayoutEntry(t, db, ws, statekeys.Snapshot("profile"))
	got, _, err := DecodeSnapshot(entry.Value)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func addBrowserView(t *testing.T, s *Snapshot, desktop int, id WindowID, path string) {
	t.Helper()
	d := &s.Desktops[desktop]
	tab := Tab{
		ID:   TabID("tab-" + id),
		Root: LayoutNode{ID: NodeID("node-" + id), Kind: NodeKindLeaf, WindowID: new(id)},
	}
	insertTab(d, tab, len(d.Tabs))
	s.Windows[id] = Window{
		ID: id, App: BrowserAppID, DesktopID: d.ID, TabID: tab.ID,
		Route: testRoute(path), InstanceKey: new(string(id)),
	}
}

func TestMigrateBrowserLayout(t *testing.T) {
	t.Parallel()
	t.Run("Should remove v0.8.13 workspace pins from static views in All projects only once", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot(GlobalDesktopWorkspaceID)
		addBrowserView(t, &s, 0, "first", "/browser")
		addBrowserView(t, &s, 0, "active", "/browser")
		addBrowserView(t, &s, 0, "journal", "/browser/journal")
		addBrowserView(t, &s, 0, "page", "/browser/brw_a")
		s.Desktops[0].ActiveTabID = s.Windows["active"].TabID
		for id, w := range s.Windows {
			w.Route.Search["workspace"] = encodeFixture(t, "ws-a")
			w.InstanceKey = nil
			s.Windows[id] = w
		}
		s.Windows["first"].Route.Search["workspace"] = encodeFixture(t, "ws-b")
		s.Windows["journal"].Route.Search["tabId"] = encodeFixture(t, "brw_a")
		page := s.Windows["page"]
		page.InstanceKey = new("brw_a")
		page.NavStack = []RouteIntent{s.Windows["active"].Route, s.Windows["journal"].Route}
		s.Windows["page"] = page
		s.ClosedEntries = retainedReferenceSnapshot().ClosedEntries
		closed := &s.ClosedEntries[0].Windows[0]
		closed.App, closed.Route = BrowserAppID, cloneRouteIntent(s.Windows["journal"].Route)
		closed.Route.Search["computer"] = encodeFixture(t, "mac")
		closed.NavStack = []RouteIntent{s.Windows["first"].Route, page.Route}
		s.History = History{
			Undo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
			Redo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
		}
		db := openBrowserLayoutStore(t, filepath.Join(t.TempDir(), "state.db"))
		raw := putBrowserLayout(t, db, s)
		lookup := browserLookupFunc(func(ws, _, tab, _ string) (BrowserHome, bool) {
			if ws != "ws-a" || tab != "brw_a" {
				t.Fatalf("unexpected lookup for %q in %q", tab, ws)
			}
			return BrowserHome{Restorable: true}, true
		})
		removed, err := MigrateBrowserLayout(t.Context(), db, "profile", s.WorkspaceID, lookup)
		if err != nil || removed != 1 {
			t.Fatalf("migration removed %d windows: %v", removed, err)
		}
		got := readBrowserLayout(t, db, s.WorkspaceID)
		if _, exists := got.Windows["first"]; exists || got.Desktops[0].ActiveTabID != s.Windows["active"].TabID {
			t.Fatal("the active Start window must survive the collapse")
		}
		start := testRoute("/browser")
		journal := testRoute("/browser/journal")
		journal.Search["tabId"] = encodeFixture(t, "brw_a")
		remote := cloneRouteIntent(journal)
		remote.Search["computer"] = encodeFixture(t, "mac")
		requireView := func(w Window, key string, route RouteIntent, stack ...RouteIntent) {
			t.Helper()
			if valueOrZero(w.InstanceKey) != key || !routeIntentsEqual(w.Route, route) ||
				!slices.EqualFunc(w.NavStack, stack, routeIntentsEqual) {
				t.Fatalf("unexpected view for %q: %+v", key, w)
			}
		}
		for i, state := range []State{
			snapshotState(got), got.History.Undo[0].Before, got.History.Undo[0].After,
			got.History.Redo[0].Before, got.History.Redo[0].After,
		} {
			if i == 0 {
				requireView(state.Windows["active"], "global", start, start)
			} else {
				requireView(state.Windows["first"], "global", start)
				requireView(state.Windows["active"], "global", start)
			}
			requireView(state.Windows["journal"], "global:journal", journal)
			requireView(state.Windows["page"], "ws-a", page.Route, start, journal)
			requireView(state.ClosedEntries[0].Windows[0], "mac:global:journal", remote, start, page.Route)
		}
		saved := browserLayoutEntry(t, db, s.WorkspaceID, statekeys.Snapshot("profile"))
		if n, err := MigrateBrowserLayout(t.Context(), db, "profile", s.WorkspaceID, nil); err != nil || n != 0 {
			t.Fatalf("second migration: %d, %v", n, err)
		}
		again := browserLayoutEntry(t, db, s.WorkspaceID, statekeys.Snapshot("profile"))
		backup := browserLayoutEntry(t, db, s.WorkspaceID, statekeys.BrowserLayoutBackup("profile"))
		if again.Rev != saved.Rev || !bytes.Equal(again.Value, saved.Value) || !bytes.Equal(backup.Value, raw) {
			t.Fatal("second migration changed the layout or the original backup")
		}
	})

	t.Run("Should keep Start and Journal workspace bindings on a project desktop", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot("ws-a")
		addBrowserView(t, &s, 0, "ws-a", "/browser")
		addBrowserView(t, &s, 0, "ws-a:journal", "/browser/journal")
		for _, w := range s.Windows {
			w.Route.Search["workspace"] = encodeFixture(t, "ws-a")
		}
		db := openBrowserLayoutStore(t, filepath.Join(t.TempDir(), "state.db"))
		raw := putBrowserLayout(t, db, s)
		lookup := browserLookupFunc(func(ws, _, _, _ string) (BrowserHome, bool) {
			return BrowserHome{}, ws == "ws-a"
		})
		if _, err := MigrateBrowserLayout(t.Context(), db, "profile", s.WorkspaceID, lookup); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(browserLayoutEntry(t, db, s.WorkspaceID, statekeys.Snapshot("profile")).Value, raw) {
			t.Fatal("migration changed a project desktop")
		}
	})

	t.Run("Should preserve pinned and split views and merge only plain views on each desktop", func(t *testing.T) {
		t.Parallel()
		s := retainedReferenceSnapshot()
		for _, id := range []WindowID{"w1", "w2"} {
			w := s.Windows[id]
			w.App, w.Route = BrowserAppID, testRoute("/browser/brw_"+string(id))
			s.Windows[id] = w
		}
		s.Desktops = append(s.Desktops, Desktop{ID: "second", Name: "Second", Order: 1})
		for _, id := range []WindowID{"pinned", "recent", "active", "older"} {
			addBrowserView(t, &s, 0, id, "/browser/brw_"+string(id))
			w := s.Windows[id]
			w.NavStack = []RouteIntent{testRoute("/browser/brw_back" + string(id))}
			s.Windows[id] = w
		}
		r := &reducer{}
		if changed, err := r.pinWindow(&s, PinWindowCommand{WindowID: "pinned", Pinned: true}); err != nil || !changed {
			t.Fatalf("pin: %v, %v", changed, err)
		}
		s.Desktops[0].ActiveTabID = s.Windows["active"].TabID
		addBrowserView(t, &s, 1, "second", "/browser/brw_second")
		addBrowserView(t, &s, 1, "newest", "/browser/brw_newest")
		addBrowserView(t, &s, 1, "start", "/browser")
		s.Desktops[1].ActiveTabID = s.Windows["start"].TabID
		for _, id := range []WindowID{"journal1", "journal2"} {
			addBrowserView(t, &s, 0, id, "/browser/journal")
		}
		closed := &s.ClosedEntries[0].Windows[0]
		closed.App, closed.Route = BrowserAppID, testRoute("/browser/brw_closed")
		closed.NavStack = []RouteIntent{testRoute("/browser/brw_closedback")}
		s.History = History{
			Undo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
			Redo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
		}
		lookup := browserLookupFunc(func(workspace, computer, tab, session string) (BrowserHome, bool) {
			if workspace != string(s.WorkspaceID) || computer != "" || session != "" {
				t.Fatalf("unexpected scope %q %q %q", workspace, computer, session)
			}
			activity := map[string]int64{"brw_recent": 9, "brw_older": 2, "brw_newest": 10}
			return BrowserHome{SessionID: "team", LastActivity: time.Unix(activity[tab], 0)}, true
		})
		db := openBrowserLayoutStore(t, filepath.Join(t.TempDir(), "state.db"))
		raw := putBrowserLayout(t, db, s)
		removed, err := MigrateBrowserLayout(t.Context(), db, "profile", s.WorkspaceID, lookup)
		if err != nil || removed != 3 {
			t.Fatalf("migration removed %d windows: %v", removed, err)
		}
		got := readBrowserLayout(t, db, s.WorkspaceID)
		if got.Revision != s.Revision+1 || got.Version != 6 ||
			got.Desktops[0].ActiveTabID != s.Windows["active"].TabID ||
			!tabFor(t, got, "pinned").Pinned ||
			!bytes.Equal(encodeFixture(t, tabFor(t, got, "w1")), encodeFixture(t, tabFor(t, s, "w1"))) {
			t.Fatalf("unexpected topology: %+v", got.Desktops)
		}
		if valueOrZero(got.Windows["start"].InstanceKey) != "workspace-a" ||
			valueOrZero(got.Windows["journal1"].InstanceKey) != "workspace-a:journal" ||
			valueOrZero(got.Windows["journal2"].InstanceKey) != "workspace-a:journal" {
			t.Fatal("Start and Journal must keep their own views")
		}
		for _, id := range []WindowID{"pinned", "w1", "w2", "active", "newest"} {
			requireBrowserTeam(t, got.Windows[id])
		}
		stack := got.Windows["active"].NavStack
		var paths []string
		for _, route := range stack {
			paths = append(paths, route.Pathname)
		}
		if !slices.Equal(paths, []string{
			"/browser/brw_backolder", "/browser/brw_older", "/browser/brw_backrecent",
			"/browser/brw_recent", "/browser/brw_backactive",
		}) {
			t.Fatalf("unexpected Back order: %v", paths)
		}
		requireBrowserTeam(t, got.ClosedEntries[0].Windows[0])
		for _, state := range []State{
			got.History.Undo[0].Before, got.History.Undo[0].After, got.History.Redo[0].Before, got.History.Redo[0].After,
		} {
			if len(state.Windows) != len(s.Windows) {
				t.Fatal("migration collapsed a history state")
			}
			requireBrowserTeam(t, state.Windows["older"])
			requireBrowserTeam(t, state.ClosedEntries[0].Windows[0])
		}
		if changed, err := r.pinWindow(&got, PinWindowCommand{WindowID: "pinned"}); err != nil || !changed {
			t.Fatalf("unpin: %v, %v", changed, err)
		}
		unpinned := putBrowserLayout(t, db, got)
		if n, err := MigrateBrowserLayout(t.Context(), db, "profile", s.WorkspaceID, nil); err != nil || n != 0 {
			t.Fatalf("second migration: %d, %v", n, err)
		}
		if !bytes.Equal(browserLayoutEntry(t, db, s.WorkspaceID, statekeys.Snapshot("profile")).Value, unpinned) ||
			!bytes.Equal(
				browserLayoutEntry(t, db, s.WorkspaceID, statekeys.BrowserLayoutBackup("profile")).Value,
				raw,
			) {
			t.Fatal("a second boot modified the unpinned layout or the original backup")
		}
	})

	t.Run("Should defer an entire global layout and retry after both workspace reads succeed", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot(GlobalDesktopWorkspaceID)
		for _, id := range []WindowID{"one", "two", "remote"} {
			addBrowserView(t, &s, 0, id, "/browser/brw_"+string(id))
			s.Windows[id].Route.Search["workspace"] = encodeFixture(t, "ws-one")
		}
		s.Windows["two"].Route.Search["workspace"] = encodeFixture(t, "ws-two")
		s.Windows["remote"].Route.Search["computer"] = encodeFixture(t, "mac")
		path := filepath.Join(t.TempDir(), "state.db")
		db := openBrowserLayoutStore(t, path)
		raw := putBrowserLayout(t, db, s)
		available := false
		lookup := browserLookupFunc(func(ws, computer, tab, _ string) (BrowserHome, bool) {
			if tab == "brw_remote" && computer != "mac" {
				t.Fatalf("incorrect computer %q", computer)
			}
			return BrowserHome{SessionID: "team"}, available || ws != "ws-two"
		})
		if _, err := MigrateBrowserLayout(
			t.Context(),
			db,
			"profile",
			s.WorkspaceID,
			lookup,
		); !errors.Is(
			err,
			ErrBrowserLayoutDeferred,
		) {
			t.Fatalf("missing workspace: %v", err)
		}
		requireUnmigratedLayout(t, db, s.WorkspaceID, raw)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db = openBrowserLayoutStore(t, path)
		available = true
		if removed, err := MigrateBrowserLayout(
			t.Context(),
			db,
			"profile",
			s.WorkspaceID,
			lookup,
		); err != nil ||
			removed != 0 {
			t.Fatalf("retry: %d, %v", removed, err)
		}
		got := readBrowserLayout(t, db, s.WorkspaceID)
		for id, key := range map[WindowID]string{
			"one": "ws-one:session:team", "two": "ws-two:session:team", "remote": "mac:ws-one:session:team",
		} {
			if valueOrZero(got.Windows[id].InstanceKey) != key {
				t.Fatalf("%s has the wrong key: %+v", id, got.Windows[id])
			}
		}
		for _, key := range []string{statekeys.BrowserLayoutBackup("profile"), statekeys.BrowserLayout("profile")} {
			if owner, ok := statekeys.Profile(key); !ok || owner != "profile" {
				t.Fatalf("incorrect profile for %q", key)
			}
			if browserLayoutEntry(t, db, s.WorkspaceID, key).Rev != 1 {
				t.Fatalf("expected one write to %q", key)
			}
		}
	})
}

func requireBrowserTeam(t *testing.T, w Window) {
	t.Helper()
	if valueOrZero(w.InstanceKey) != "workspace-a:session:team" || string(w.Route.Search["session"]) != `"team"` {
		t.Fatalf("unexpected Browser identity: %+v", w)
	}
	for _, route := range w.NavStack {
		if string(route.Search["session"]) != `"team"` {
			t.Fatalf("missing session on %q", route.Pathname)
		}
	}
}

func requireUnmigratedLayout(t *testing.T, db clientstate.Service, ws WorkspaceID, raw []byte) {
	t.Helper()
	existing := browserLayoutEntry(t, db, ws, statekeys.Snapshot("profile"))
	if !bytes.Equal(existing.Value, raw) || existing.Rev != 1 {
		t.Fatal("migration changed the original layout")
	}
	for _, key := range []string{statekeys.BrowserLayout("profile"), statekeys.BrowserLayoutBackup("profile")} {
		_, err := db.Get(t.Context(), clientstate.WorkspaceID(ws), browserLayoutDomain, key)
		if !errors.Is(err, clientstate.ErrNotFound) {
			t.Fatalf("expected no %q: %v", key, err)
		}
	}
}

func TestBrowserLayoutHistory(t *testing.T) {
	t.Parallel()
	t.Run("Should restore the Browser key with its route on Back and undo", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot("workspace-a")
		addBrowserView(t, &s, 0, "view", "/browser/brw_active")
		w := s.Windows["view"]
		w.NavStack = []RouteIntent{testRoute("/browser"), testRoute("/browser/brw_previous")}
		s.Windows[w.ID] = w
		s.History.Undo = []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}}
		lookup := browserLookupFunc(func(_, _, tab, _ string) (BrowserHome, bool) {
			return BrowserHome{SessionID: tab}, true
		})
		if _, _, err := migrateBrowserWindows(&s, lookup); err != nil {
			t.Fatal(err)
		}
		r := &reducer{}
		if _, err := r.navigateWindow(&s, NavigateWindowCommand{WindowID: w.ID, Mode: NavigatePop}); err != nil {
			t.Fatal(err)
		}
		if got := s.Windows[w.ID]; valueOrZero(got.InstanceKey) != "workspace-a:session:brw_previous" ||
			got.Route.Pathname != "/browser/brw_previous" || len(got.NavStack) != 1 {
			t.Fatalf("unexpected Back target: %+v", got)
		}
		if _, err := r.undo(&s); err != nil {
			t.Fatal(err)
		}
		if got := s.Windows[w.ID]; valueOrZero(got.InstanceKey) != "workspace-a:session:brw_previous" ||
			got.Route.Pathname != "/browser/brw_previous" || len(got.NavStack) != 1 {
			t.Fatalf("undo separated the key from the route: %+v", got)
		}
	})

	for _, historyOnly := range []bool{true, false} {
		name := "Should migrate a Browser that appears only in closed entries"
		if historyOnly {
			name = "Should migrate a Browser that appears only in undo and redo"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := retainedReferenceSnapshot()
			w := &s.ClosedEntries[0].Windows[0]
			w.App, w.Route = BrowserAppID, testRoute("/browser/brw_closed")
			w.NavStack = []RouteIntent{testRoute("/browser/brw_unknown")}
			if historyOnly {
				s.History = History{
					Undo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
					Redo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
				}
				s.ClosedEntries = nil
			}
			db := openBrowserLayoutStore(t, filepath.Join(t.TempDir(), "state.db"))
			raw := putBrowserLayout(t, db, s)
			known := false
			lookup := browserLookupFunc(func(_, _, tab, _ string) (BrowserHome, bool) {
				return BrowserHome{SessionID: "team"}, known || tab != "brw_unknown"
			})
			if _, err := MigrateBrowserLayout(
				t.Context(),
				db,
				"profile",
				s.WorkspaceID,
				lookup,
			); !errors.Is(
				err,
				ErrBrowserLayoutDeferred,
			) {
				t.Fatalf("unknown navigation home: %v", err)
			}
			requireUnmigratedLayout(t, db, s.WorkspaceID, raw)
			known = true
			if _, err := MigrateBrowserLayout(t.Context(), db, "profile", s.WorkspaceID, lookup); err != nil {
				t.Fatal(err)
			}
			got := readBrowserLayout(t, db, s.WorkspaceID)
			r := &reducer{}
			if historyOnly {
				if _, err := r.undo(&got); err != nil {
					t.Fatal(err)
				}
				requireBrowserTeam(t, got.ClosedEntries[0].Windows[0])
				if _, err := r.redo(&got); err != nil {
					t.Fatal(err)
				}
				requireBrowserTeam(t, got.History.Redo[0].After.ClosedEntries[0].Windows[0])
			}
			if changed, err := r.reopenWindow(&got); err != nil || !changed {
				t.Fatalf("reopen: %v, %v", changed, err)
			}
			requireValidSnapshot(t, got)
			requireBrowserTeam(t, got.Windows["closed"])
		})
	}

	t.Run("Should keep tab order on ties and discard only the oldest navigation entries over 200", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot("workspace-a")
		addBrowserView(t, &s, 0, "journal", "/browser/journal")
		addBrowserView(t, &s, 0, "first", "/browser/brw_first")
		addBrowserView(t, &s, 0, "second", "/browser/brw_second")
		first := s.Windows["first"]
		first.NavStack = []RouteIntent{testRoute("/browser/brw_mine")}
		s.Windows["first"] = first
		second := s.Windows["second"]
		for i := range absoluteNavStackLimit {
			second.NavStack = append(second.NavStack, testRoute(fmt.Sprintf("/browser/brw_%d", i)))
		}
		s.Windows["second"] = second
		db := openBrowserLayoutStore(t, filepath.Join(t.TempDir(), "state.db"))
		raw := putBrowserLayout(t, db, s)
		lookup := browserLookupFunc(func(_, _, _, _ string) (BrowserHome, bool) { return BrowserHome{}, true })
		if removed, err := MigrateBrowserLayout(
			t.Context(),
			db,
			"profile",
			s.WorkspaceID,
			lookup,
		); err != nil ||
			removed != 1 {
			t.Fatalf("migration: %d, %v", removed, err)
		}
		got := readBrowserLayout(t, db, s.WorkspaceID)
		stack := got.Windows["first"].NavStack
		if len(stack) != 200 || stack[0].Pathname != "/browser/brw_2" ||
			stack[198].Pathname != "/browser/brw_second" || stack[199].Pathname != "/browser/brw_mine" {
			t.Fatalf("unexpected navigation order: %v", stack)
		}
		if !bytes.Equal(browserLayoutEntry(t, db, s.WorkspaceID, statekeys.BrowserLayoutBackup("profile")).Value, raw) {
			t.Fatal("the backup lost navigation entries")
		}
	})

	t.Run("Should roll back the backup and snapshot if the store cannot save the marker", func(t *testing.T) {
		t.Parallel()
		limits := clientstate.DefaultLimits()
		limits.MaxKeysPerWorkspace = 2
		db, err := clientstate.Open(
			t.Context(),
			filepath.Join(t.TempDir(), "state.db"),
			layoutWorkspaceResolver{},
			limits,
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		s := DefaultSnapshot("workspace-a")
		addBrowserView(t, &s, 0, "one", "/browser")
		raw := putBrowserLayout(t, db, s)
		lookup := browserLookupFunc(func(_, _, _, _ string) (BrowserHome, bool) { return BrowserHome{}, true })
		if _, err := MigrateBrowserLayout(
			t.Context(),
			db,
			"profile",
			s.WorkspaceID,
			lookup,
		); !errors.Is(
			err,
			clientstate.ErrKeyQuota,
		) {
			t.Fatalf("expected a quota failure, got %v", err)
		}
		requireUnmigratedLayout(t, db, s.WorkspaceID, raw)
	})
}

func TestReconcileBrowserLayout(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a closed link only in the window that received it", func(t *testing.T) {
		t.Parallel()
		const path = "/browser/brw_closed"
		before := DefaultSnapshot(UserDesktopWorkspaceID)
		addBrowserView(t, &before, 0, "original", path)
		before.Desktops[0].ActiveTabID = before.Windows["original"].TabID
		after := cloneSnapshot(before)
		addBrowserView(t, &after, 0, "link", path)
		lookup := browserLookupFunc(func(_, _, tab, _ string) (BrowserHome, bool) {
			if tab == "brw_next" {
				return BrowserHome{Restorable: true}, true
			}
			return BrowserHome{Closed: true, Life: 1, NextTabID: "brw_next"}, true
		})
		links := BrowserLinks(nil).AfterCommit(&before, &after, CommandWindowOpen, lookup)
		got, changed := ReconcileBrowserLayout(after, lookup, links)
		if !changed || got.Windows["original"].Route.Pathname != "/browser/brw_next" ||
			got.Windows["link"].Route.Pathname != path {
			t.Fatalf("closed link escaped its window: %+v", got.Windows)
		}
		for _, command := range []CommandID{CommandLayoutUndo, CommandLayoutRedo, CommandLayoutReplace} {
			restored := links.AfterCommit(&after, &after, command, lookup)
			got, changed := ReconcileBrowserLayout(after, lookup, restored)
			if !changed || got.Windows["link"].Route.Pathname != "/browser/brw_next" {
				t.Fatalf("%s preserved a live link: %+v", command, got.Windows)
			}
		}
		next := cloneSnapshot(got)
		w := next.Windows["link"]
		w.Route = testRoute("/browser")
		next.Windows[w.ID] = w
		links = links.AfterCommit(&got, &next, CommandWindowNavigate, lookup)
		if _, changed := ReconcileBrowserLayout(got, lookup, links); !changed {
			t.Fatal("navigation left a closed link active")
		}
	})

	t.Run("Should distinguish a closed page in history from a change to a current window", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot(UserDesktopWorkspaceID)
		past := DefaultSnapshot(s.WorkspaceID)
		addBrowserView(t, &past, 0, "view", "/browser/brw_dead")
		s.History.Undo = []HistoryEntry{{Before: snapshotState(past), After: snapshotState(s)}}
		lookup := browserLookupFunc(func(_, _, _, _ string) (BrowserHome, bool) {
			return BrowserHome{NextTabID: "brw_next"}, true
		})
		got, changed := ReconcileBrowserLayout(s, lookup, nil)
		if !changed || len(RepairedWindowIDs(s, got)) != 0 ||
			got.History.Undo[0].Before.Windows["view"].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("history repair changed the current layout or missed the page: %+v", got)
		}

		current := cloneSnapshot(past)
		w := current.Windows["view"]
		w.NavStack = []RouteIntent{testRoute("/browser")}
		current.Windows[w.ID] = w
		if ids := RepairedWindowIDs(past, current); len(ids) != 0 {
			t.Fatalf("navigation stack changed current windows: %v", ids)
		}
	})

	for _, tc := range []struct {
		name string
		path string
		home BrowserHome
		want string
	}{
		{"Should select the next page in the saved home", "/browser/brw_dead", BrowserHome{SessionID: "team", NextTabID: "brw_next"}, "/browser/brw_next"},
		{"Should keep Start in the same home when its last page closes", "/browser/brw_dead", BrowserHome{SessionID: "team"}, "/browser"},
		{"Should retain the home after a page moves", "/browser/brw_live", BrowserHome{SessionID: "other", Restorable: true}, "/browser"},
		{"Should close the Browser of an archived session", "/browser/brw_dead", BrowserHome{SessionClosed: true}, ""},
		{"Should close a Start view after confirmed session deletion", "/browser", BrowserHome{SessionClosed: true}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := retainedReferenceSnapshot()
			w := s.Windows["w1"]
			w.App, w.InstanceKey, w.Route = BrowserAppID, new("workspace-a:session:team"), testRoute(tc.path)
			w.Route.Search["session"] = encodeFixture(t, "team")
			w.NavStack = []RouteIntent{testRoute("/browser/brw_back")}
			s.Windows["w1"] = w
			closed := &s.ClosedEntries[0].Windows[0]
			closed.App, closed.Route, closed.InstanceKey = w.App, w.Route, w.InstanceKey
			s.History = History{
				Undo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
				Redo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
			}
			before := encodeFixture(t, s)
			lookup := browserLookupFunc(func(workspace, computer, tab, session string) (BrowserHome, bool) {
				if workspace != "workspace-a" || computer != "" || session != "team" {
					t.Fatalf("unexpected scope: %q %q %q", workspace, computer, session)
				}
				if tab == "brw_next" {
					return BrowserHome{SessionID: session, Restorable: true}, true
				}
				return tc.home, true
			})
			got, changed := ReconcileBrowserLayout(s, lookup, nil)
			if !changed || !bytes.Equal(before, encodeFixture(t, s)) {
				t.Fatal("reconciliation must change only the returned snapshot")
			}
			if ids := RepairedWindowIDs(s, got); !slices.Equal(ids, []WindowID{"w1"}) {
				t.Fatalf("current windows that changed = %v", ids)
			}
			requireValidSnapshot(t, got)
			for _, state := range []State{
				snapshotState(got), got.History.Undo[0].Before, got.History.Undo[0].After,
				got.History.Redo[0].Before, got.History.Redo[0].After,
			} {
				current, exists := state.Windows["w1"]
				if tc.want == "" {
					if exists || len(state.Windows) != 2 || len(state.ClosedEntries) != 0 {
						t.Fatalf("session Browser survived: %+v", state)
					}
					continue
				}
				if !exists || current.Route.Pathname != tc.want ||
					string(current.Route.Search["session"]) != `"team"` ||
					valueOrZero(current.InstanceKey) != *w.InstanceKey ||
					len(current.NavStack) != 1 ||
					state.ClosedEntries[0].Windows[0].Route.Pathname != tc.want {
					t.Fatalf("wrong selection: %+v", state)
				}
			}
			if _, changed := ReconcileBrowserLayout(got, lookup, nil); changed {
				t.Fatal("reconciliation repeated the change")
			}
		})
	}

	t.Run("Should preserve a window and its navigation when a home lookup fails", func(t *testing.T) {
		t.Parallel()
		s := DefaultSnapshot(UserDesktopWorkspaceID)
		addBrowserView(t, &s, 0, "view", "/browser/brw_live")
		w := s.Windows["view"]
		w.Route.Search["session"] = encodeFixture(t, "team")
		w.NavStack = []RouteIntent{testRoute("/browser/brw_back")}
		s.Windows[w.ID] = w
		before := encodeFixture(t, s)
		calls := 0
		lookup := browserLookupFunc(func(workspace, _, _, _ string) (BrowserHome, bool) {
			if workspace != "@user" {
				t.Fatal(workspace)
			}
			calls++
			return BrowserHome{SessionClosed: true}, false
		})
		if got, changed := ReconcileBrowserLayout(
			s,
			lookup,
			nil,
		); calls != 1 || changed ||
			!bytes.Equal(before, encodeFixture(t, got)) {
			t.Fatalf("lookup changed the snapshot: %+v", got)
		}
	})
}

func TestBrowserLayoutIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		partition                               WorkspaceID
		path, workspace, computer, session, key string
	}{
		{"ws_a", "/browser", "", "", "", "ws_a"},
		{"ws_a", "/browser/brw_1", "", "", "", "ws_a"},
		{"ws_a", "/browser/brw_1", "", "", "ses_1", "ws_a:session:ses_1"},
		{"ws_a", "/browser", "", "", "ses_1", "ws_a:session:ses_1"},
		{"ws_a", "/browser/journal", "", "", "", "ws_a:journal"},
		{"ws_a", "/browser/journal", "", "", "ses_1", "ws_a:journal"},
		{"user", "/browser", "", "", "", "@user"},
		{"global", "/browser", "", "", "", "global"},
		{"global", "/browser/journal", "", "", "", "global:journal"},
		{"global", "/browser/brw_1", "ws_a", "", "", "ws_a"},
		{"global", "/browser/brw_1", "@user", "", "ses_1", "@user:session:ses_1"},
		{"ws_a", "/browser/brw_1", "", "c1", "ses_1", "c1:ws_a:session:ses_1"},
		{"global", "/browser", "", "c1", "", "c1:global"},
		{"global", "/browser", " ws_a ", "local", "", "global"},
		{"global", "/browser/brw_1", " ws_a ", "local", "", "ws_a"},
	} {
		t.Run("Should bind "+string(tc.partition)+tc.path+" to "+tc.key, func(t *testing.T) {
			t.Parallel()
			s := DefaultSnapshot(tc.partition)
			addBrowserView(t, &s, 0, "view", tc.path)
			search := s.Windows["view"].Route.Search
			search["session"] = encodeFixture(t, tc.session)
			if tc.computer != "" {
				search["computer"] = encodeFixture(t, tc.computer)
			}
			if tc.workspace != "" {
				search["workspace"] = encodeFixture(t, tc.workspace)
			}
			lookup := browserLookupFunc(func(ws, _, _, _ string) (BrowserHome, bool) {
				if ws == "global" {
					t.Fatal("an unbound static view has no project store")
				}
				return BrowserHome{SessionID: tc.session}, true
			})
			if _, _, err := migrateBrowserWindows(&s, lookup); err != nil {
				t.Fatal(err)
			}
			if got := valueOrZero(s.Windows["view"].InstanceKey); got != tc.key {
				t.Fatalf("got %q, want %q", got, tc.key)
			}
			if (tc.path == "/browser/journal" || tc.session == "") && search["session"] != nil {
				t.Fatal("unexpected session binding")
			}
		})
	}
}
