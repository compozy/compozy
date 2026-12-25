package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestWindowManagerRepository(t *testing.T) {
	t.Parallel()

	t.Run("Should persist deprecated command apps and warn once per id [IT-014]", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		var logs bytes.Buffer
		observer := windowManagerAppDeprecationLogger(slog.New(slog.NewJSONHandler(&logs, nil)), &sync.Map{})
		manager, err := windowmanager.NewService(
			fixture.repository,
			windowManagerWorkspaceAuthorizer{resolver: fixture.storeResolver},
			nil,
			windowmanager.DefaultConfig(),
			windowmanager.WithAppDeprecationObserver(observer),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Close(); err != nil {
				t.Error(err)
			}
		})
		for i, app := range []string{"jobs", "triggers", "jobs", "triggers"} {
			id := windowmanager.WindowID(fmt.Sprintf("retired-%d", i))
			source := "command"
			if app == "triggers" {
				source = "cli"
			}
			result, err := manager.Execute(
				t.Context(),
				windowmanager.CommandRequest{
					WorkspaceID:      windowmanager.WorkspaceID(fixture.workspace.ID),
					ExpectedRevision: windowmanager.Revision(i),
					Actor:            windowmanager.Actor{Kind: source},
					Payload: windowmanager.OpenWindowCommand{
						Window: windowmanager.WindowSpec{
							ID:  id,
							App: app,
							Route: windowmanager.RouteIntent{
								Pathname: "/" + app + "/example",
								Search:   windowmanager.RouteSearch{},
							},
							FloatingRect: windowmanager.NormalizedRect{Width: 0.5, Height: 0.5},
						},
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if result.Snapshot.Windows[id].App != "automations" ||
				result.Snapshot.Windows[id].Route.Pathname != "/automations/"+app+"/example" {
				t.Fatalf("window=%+v", result.Snapshot.Windows[id])
			}
		}
		if strings.Count(logs.String(), `"event":"windowmanager.app_id_deprecated"`) != 2 ||
			!strings.Contains(logs.String(), `"source":"cli"`) ||
			!strings.Contains(logs.String(), `"source":"command"`) ||
			!strings.Contains(logs.String(), `"removal":"v0.5.0"`) {
			t.Fatalf("warnings=%s", logs.String())
		}
		loaded, err := fixture.repository.Load(t.Context(), windowmanager.WorkspaceID(fixture.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		if len(loaded.Windows) != 4 {
			t.Fatalf("persisted windows=%d", len(loaded.Windows))
		}
	})

	t.Run("Should reject a nil commit as invalid topology", func(t *testing.T) {
		t.Parallel()
		repository := &windowManagerRepository{}
		err := repository.Commit(testutil.Context(t), nil)
		if !errors.Is(err, windowmanager.ErrInvalidTopology) {
			t.Fatalf("Commit(nil) error = %v, want ErrInvalidTopology", err)
		}
	})

	t.Run("Should persist one full v6 snapshot exactly across store reopen [IT-001]", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		want := daemonWindowManagerSnapshot(workspaceID, 1, "Primary")
		decorateDaemonV3Snapshot(&want)
		if err := fixture.repository.Commit(ctx, daemonWindowManagerCommit(want, 0)); err != nil {
			t.Fatalf("Commit() error = %v", err)
		}
		closeDaemonWindowManagerEngine(t, fixture.engine)

		reopened, err := clientstate.Open(
			ctx,
			fixture.storePath,
			fixture.storeResolver,
			clientstate.Limits{
				MaxValueBytes:       windowManagerMaxSnapshotBytes,
				MaxKeysPerWorkspace: clientstate.DefaultLimits().MaxKeysPerWorkspace,
			},
			clientstate.WithLogger(discardLogger()),
		)
		if err != nil {
			t.Fatalf("clientstate.Open(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(); err != nil {
				t.Errorf("Engine.Close(reopened) error = %v", err)
			}
		})
		repository, err := newWindowManagerRepository(reopened, testWindowManagerProfileID)
		if err != nil {
			t.Fatalf("newWindowManagerRepository(reopened, testWindowManagerProfileID) error = %v", err)
		}
		got, err := repository.Load(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Load() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should key desktop arrangements by workspace and profile [IT-057]", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		const (
			dev       = "01JQPROFILEDEV0000000000000"
			marketing = "01JQPROFILEMARKETING000000"
			fresh     = "01JQPROFILEFRESH0000000000"
		)

		devManager, err := fixture.registry.For(dev)
		if err != nil {
			t.Fatalf("For(dev) error = %v", err)
		}
		marketingManager, err := fixture.registry.For(marketing)
		if err != nil {
			t.Fatalf("For(marketing) error = %v", err)
		}
		devResult := executeDaemonDesktopCreate(t, devManager, workspaceID, "desktop-dev", "Dev")
		marketingResult := executeDaemonDesktopCreate(
			t, marketingManager, workspaceID, "desktop-marketing", "Marketing",
		)

		// Isolated: each profile's arrangement holds only its own desktops, and the
		// revision each one counts is its own.
		assertDaemonDesktopNames(t, devResult.Snapshot, []string{"Desktop 1", "Dev"})
		assertDaemonDesktopNames(t, marketingResult.Snapshot, []string{"Desktop 1", "Marketing"})

		// Restored on switch: re-entering a profile returns exactly what it left,
		// which is what the shell rebinding to another partition then back does.
		restored, err := devManager.Snapshot(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Snapshot(dev) error = %v", err)
		}
		assertDaemonDesktopNames(t, restored, []string{"Desktop 1", "Dev"})

		// New profile clean: an untouched profile starts on the seeded default desk
		// rather than inheriting a neighbour's arrangement.
		freshManager, err := fixture.registry.For(fresh)
		if err != nil {
			t.Fatalf("For(fresh) error = %v", err)
		}
		freshSnapshot, err := freshManager.Snapshot(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Snapshot(fresh) error = %v", err)
		}
		assertDaemonDesktopNames(t, freshSnapshot, []string{"Desktop 1"})

		// Retained: archiving removes no window state, so the stored partition
		// survives everything short of deletion — including a daemon restart.
		if err := fixture.registry.Close(); err != nil {
			t.Fatalf("windowManagerRegistry.Close() error = %v", err)
		}
		reopened, err := newWindowManagerRepository(fixture.engine, marketing)
		if err != nil {
			t.Fatalf("newWindowManagerRepository(marketing) error = %v", err)
		}
		retained, err := reopened.Load(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Load(marketing) error = %v", err)
		}
		assertDaemonDesktopNames(t, retained, []string{"Desktop 1", "Marketing"})
	})

	t.Run("Should count and purge only the deleted profile's desktops [IT-038]", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		const (
			doomed   = "01JQPROFILEDOOMED000000000"
			survivor = "01JQPROFILESURVIVOR000000"
		)
		for _, profileID := range []string{doomed, survivor} {
			manager, err := fixture.registry.For(profileID)
			if err != nil {
				t.Fatalf("For(%s) error = %v", profileID, err)
			}
			executeDaemonDesktopCreate(t, manager, workspaceID, "desktop-second", "Second")
		}

		count, err := fixture.registry.CountDesktopPartitions(ctx, doomed)
		if err != nil {
			t.Fatalf("CountDesktopPartitions() error = %v", err)
		}
		if count != 1 {
			t.Fatalf("CountDesktopPartitions() = %d, want 1", count)
		}
		if err := fixture.registry.PurgeDesktopPartitions(ctx, doomed); err != nil {
			t.Fatalf("PurgeDesktopPartitions() error = %v", err)
		}
		if err := fixture.registry.PurgeDesktopPartitions(ctx, doomed); err != nil {
			t.Fatalf("PurgeDesktopPartitions(repeat) error = %v", err)
		}
		remaining, err := fixture.registry.CountDesktopPartitions(ctx, doomed)
		if err != nil {
			t.Fatalf("CountDesktopPartitions(after purge) error = %v", err)
		}
		if remaining != 0 {
			t.Fatalf("CountDesktopPartitions(after purge) = %d, want 0", remaining)
		}
		survivorCount, err := fixture.registry.CountDesktopPartitions(ctx, survivor)
		if err != nil {
			t.Fatalf("CountDesktopPartitions(survivor) error = %v", err)
		}
		if survivorCount != 1 {
			t.Fatalf("CountDesktopPartitions(survivor) = %d, want 1", survivorCount)
		}
	})

	t.Run("Should reject a wrapped commit without replacing the revision-limit snapshot", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		atLimit := daemonWindowManagerSnapshot(workspaceID, 1, "Limit")
		atLimit.Revision = windowmanager.Revision(windowmanager.MaxWireRevision)
		encoded, err := json.Marshal(atLimit)
		if err != nil {
			t.Fatalf("json.Marshal(limit snapshot) error = %v", err)
		}
		if _, err := fixture.engine.Apply(
			ctx,
			clientstate.WorkspaceID(workspaceID),
			windowManagerStateDomain,
			[]clientstate.Op{{
				Kind:  clientstate.OpPut,
				Key:   windowManagerSnapshotKey(testWindowManagerProfileID),
				Value: encoded,
			}},
			clientstate.ApplyOptions{},
		); err != nil {
			t.Fatalf("Apply(limit snapshot) error = %v", err)
		}

		wrapped := daemonWindowManagerSnapshot(workspaceID, 0, "Wrapped")
		if err := fixture.repository.Commit(
			ctx,
			daemonWindowManagerCommit(wrapped, atLimit.Revision),
		); !errors.Is(err, windowmanager.ErrTopologyRevisionExhausted) {
			t.Fatalf("Commit(wrapped revision) error = %v", err)
		}
		stored, err := fixture.repository.Load(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Load(after wrapped revision) error = %v", err)
		}
		if stored.Revision != atLimit.Revision || stored.Desktops[0].Name != "Limit" {
			t.Fatalf("stored snapshot after wrapped revision = %+v", stored)
		}
	})

	t.Run("Should allow exactly one concurrent compare-and-swap writer", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := contextWithoutCancellation(t)
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		initial := daemonWindowManagerSnapshot(workspaceID, 1, "Initial")
		if err := fixture.repository.Commit(ctx, daemonWindowManagerCommit(initial, 0)); err != nil {
			t.Fatalf("Commit(initial) error = %v", err)
		}

		results := make(chan error, 2)
		var writers sync.WaitGroup
		for _, name := range []string{"First", "Second"} {
			writers.Go(func() {
				next := daemonWindowManagerSnapshot(workspaceID, 2, name)
				results <- fixture.repository.Commit(ctx, daemonWindowManagerCommit(next, 1))
			})
		}
		writers.Wait()
		close(results)

		successes := 0
		conflicts := 0
		for err := range results {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, windowmanager.ErrRevisionConflict):
				conflicts++
			default:
				t.Fatalf("Commit(concurrent) error = %v", err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("concurrent results = successes %d conflicts %d, want 1/1", successes, conflicts)
		}
	})
}

func decorateDaemonV3Snapshot(snapshot *windowmanager.Snapshot) {
	snapshot.Windows = map[windowmanager.WindowID]windowmanager.Window{}
	snapshot.Desktops[0].Tabs = nil
	for _, id := range []windowmanager.WindowID{"w1", "w2"} {
		tab := daemonTestTab(id)
		snapshot.Desktops[0].Tabs = append(snapshot.Desktops[0].Tabs, tab)
		snapshot.Windows[id] = windowmanager.Window{
			ID:        id,
			App:       "settings",
			Route:     windowmanager.RouteIntent{Pathname: "/settings", Search: windowmanager.RouteSearch{}},
			NavStack:  []windowmanager.RouteIntent{},
			DesktopID: "desktop-default",
			TabID:     tab.ID,
		}
	}
	snapshot.Desktops[0].ActiveTabID = snapshot.Desktops[0].Tabs[1].ID
}

func daemonTestTab(id windowmanager.WindowID) windowmanager.Tab {
	return windowmanager.Tab{
		ID: windowmanager.TabID("tab-" + string(id)),
		Root: windowmanager.LayoutNode{
			ID:       windowmanager.NodeID("leaf-" + string(id)),
			Kind:     windowmanager.NodeKindLeaf,
			WindowID: new(id),
		},
	}
}

func browserRepairFixture(t *testing.T) (daemonWindowManagerFixture, windowmanager.WorkspaceID, *browserLayoutIndex) {
	t.Helper()
	f := newDaemonWindowManagerFixture(t)
	ws := windowmanager.WorkspaceID(f.workspace.ID)
	index := &browserLayoutIndex{
		tabs: map[string]windowmanager.BrowserHome{
			"brw_old": {Restorable: true}, "brw_next": {Restorable: true}, "brw_neighbor": {Restorable: true},
		},
		next: map[string]string{"": "brw_next"},
	}
	f.registry.runtimes[testWindowManagerProfileID].repository.browserHomes = func(
		context.Context, string, string,
	) (*browserLayoutIndex, error) {
		return index, nil
	}
	s := daemonWindowManagerSnapshot(ws, 1, "Primary")
	tab := daemonTestTab("view")
	s.Desktops[0].Tabs = []windowmanager.Tab{tab}
	s.Desktops[0].ActiveTabID = tab.ID
	s.Windows["view"] = windowmanager.Window{
		ID: "view", App: windowmanager.BrowserAppID, DesktopID: s.Desktops[0].ID, TabID: tab.ID,
		InstanceKey: new(string(ws)),
		Route:       windowmanager.RouteIntent{Pathname: "/browser/brw_old", Search: windowmanager.RouteSearch{}},
	}
	if err := f.repository.Commit(t.Context(), daemonWindowManagerCommit(s, 0)); err != nil {
		t.Fatal(err)
	}
	return f, ws, index
}

// Invariant: a load reconciles retired app state, and the New Tabs older releases seeded into
// empty desktops, durably exactly once, with one observable log.
// Owning layer: daemon repository/clientstate SQLite; canonical suite: window_manager_repository_test.go.
func TestWindowManagerRepositoryReconcile(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"open", "navigate"} {
		t.Run("Should resolve a session page link in one "+action+" commit", func(t *testing.T) {
			t.Parallel()
			f, ws, index := browserRepairFixture(t)
			ctx := t.Context()
			// Awake and dormant pages both have a restorable catalog entry.
			index.tabs["brw_link"] = windowmanager.BrowserHome{SessionID: "team", Restorable: true}
			view, err := f.manager.RegisterClient(ctx, windowmanager.ClientRegistration{WorkspaceID: ws})
			if err != nil {
				t.Fatal(err)
			}
			route := windowmanager.RouteIntent{Pathname: "/browser/brw_link", Search: windowmanager.RouteSearch{}}
			request := windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: 1, ClientID: &view.ClientID, Actor: windowmanager.Actor{Kind: "web"},
				Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
					ID: "new", App: windowmanager.BrowserAppID, InstanceKey: new(string(ws)), Route: route,
				}},
			}
			if action == "navigate" {
				request.Payload = windowmanager.NavigateWindowCommand{WindowID: "view", Route: route}
			}
			check := func(s windowmanager.Snapshot, client *windowmanager.ClientView) {
				t.Helper()
				if s.Revision != 2 || len(s.Windows) != 2 || s.Windows["view"].Route.Pathname != "/browser/brw_old" ||
					client == nil || client.FocusedWindowID == nil {
					t.Fatalf("link changed the workspace Browser or lost focus: %+v, client=%+v", s, client)
				}
				linked := s.Windows[*client.FocusedWindowID]
				if linked.Route.Pathname != route.Pathname || string(linked.Route.Search["session"]) != `"team"` ||
					linked.InstanceKey == nil || *linked.InstanceKey != string(ws)+":session:team" {
					t.Fatalf("session link = %+v", linked)
				}
			}
			preview, err := f.manager.Preview(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			check(preview.Snapshot, preview.Client)
			result, err := f.manager.Execute(ctx, request)
			if err != nil || !result.Applied || len(route.Search) != 0 {
				t.Fatalf("link applied=%v, caller search=%v, error=%v", result.Applied, route.Search, err)
			}
			check(result.Snapshot, result.Client)
			reloaded, err := f.manager.Snapshot(ctx, ws)
			if err != nil {
				t.Fatal(err)
			}
			check(reloaded, result.Client)
			index.tabs["brw_link"] = windowmanager.BrowserHome{SessionID: "another", Restorable: true}
			moved, err := f.manager.Snapshot(ctx, ws)
			w := moved.Windows[*result.Client.FocusedWindowID]
			if err != nil || moved.Revision != 3 || w.Route.Pathname != "/browser" ||
				string(w.Route.Search["session"]) != `"team"` {
				t.Fatalf("the old Browser followed a later page move: %+v, error=%v", w, err)
			}
		})
	}

	for _, tc := range []struct{ page, want string }{
		{"brw_closed", "/browser/brw_closed"},
		{"brw_archived", "/browser/brw_archived"},
		{"brw_shelved", "/browser/brw_next"},
		{"brw_unknown", "/browser/brw_unknown"},
	} {
		t.Run("Should preserve the link rule for "+tc.page, func(t *testing.T) {
			t.Parallel()
			f, ws, index := browserRepairFixture(t)
			index.tabs["brw_closed"] = windowmanager.BrowserHome{Closed: true}
			index.tabs["brw_archived"] = windowmanager.BrowserHome{SessionID: "past", Closed: true}
			index.tabs["brw_shelved"] = windowmanager.BrowserHome{SessionID: "past"}
			index.closed = func(id string) (bool, error) { return id == "past", nil }
			route := windowmanager.RouteIntent{Pathname: "/browser/" + tc.page, Search: windowmanager.RouteSearch{}}
			result, err := f.manager.Execute(t.Context(), windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: 1, Actor: windowmanager.Actor{Kind: "cli"},
				Payload: windowmanager.NavigateWindowCommand{WindowID: "view", Route: route},
			})
			if err != nil || !result.Applied || len(result.Snapshot.Windows) != 1 ||
				result.Snapshot.Windows["view"].Route.Pathname != route.Pathname {
				t.Fatalf("link = %+v, error = %v", result, err)
			}
			got, err := f.manager.Snapshot(t.Context(), ws)
			view := got.Windows["view"].Route
			if err != nil || view.Pathname != tc.want || view.Search["session"] != nil {
				t.Fatalf("link after load = %+v, want %s, error = %v", view, tc.want, err)
			}
			if tc.page != "brw_shelved" && got.Revision != result.Snapshot.Revision {
				t.Fatalf("link caused a repair at revision %d", got.Revision)
			}
		})
	}

	t.Run("Should open a closed session page in its Browser and keep it there after Reopen", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		row := workspacedb.BrowserTab{
			ID: "brw_link", HomeSessionID: sql.NullString{String: "team", Valid: true}, Closed: true, Life: 3,
		}
		update := func() {
			index.tabs[row.ID] = newBrowserLayoutIndex([]workspacedb.BrowserTab{row}, nil, nil, nil).tabs[row.ID]
		}
		update()
		result, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
			WorkspaceID: ws, ExpectedRevision: 1, Actor: windowmanager.Actor{Kind: "web"},
			Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
				ID: "link", App: windowmanager.BrowserAppID, InstanceKey: new(string(ws)),
				Route: windowmanager.RouteIntent{Pathname: "/browser/brw_link", Search: windowmanager.RouteSearch{}},
			}},
		})
		if err != nil || !result.Applied {
			t.Fatalf("open link: %+v, error = %v", result, err)
		}
		check := func(want string, revision windowmanager.Revision) {
			t.Helper()
			s, err := f.manager.Snapshot(ctx, ws)
			w := s.Windows["link"]
			if err != nil || s.Revision != revision || w.Route.Pathname != want ||
				string(w.Route.Search["session"]) != `"team"` || w.InstanceKey == nil ||
				*w.InstanceKey != string(ws)+":session:team" || s.Windows["view"].Route.Pathname != "/browser/brw_old" {
				t.Fatalf("session link = %+v, revision = %d, error = %v", w, s.Revision, err)
			}
		}
		check("/browser/brw_link", 2)
		row.Closed, row.Life = false, 4
		update()
		check("/browser/brw_link", 2)
		row.Closed, row.Life = true, 5
		update()
		check("/browser", 3)
	})

	t.Run("Should keep an agent link in the background on the global desktop until the next close", func(t *testing.T) {
		t.Parallel()
		f, project, index := browserRepairFixture(t)
		ctx := t.Context()
		const ws = windowmanager.GlobalDesktopWorkspaceID
		index.tabs["brw_closed"] = windowmanager.BrowserHome{SessionID: "team", Closed: true, Life: 1}
		view, err := f.manager.RegisterClient(ctx, windowmanager.ClientRegistration{WorkspaceID: ws})
		if err != nil {
			t.Fatal(err)
		}
		route := func(page string) windowmanager.RouteIntent {
			return windowmanager.RouteIntent{
				Pathname: "/browser/" + page,
				Search:   windowmanager.RouteSearch{"workspace": json.RawMessage(fmt.Sprintf("%q", project))},
			}
		}
		first, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
			WorkspaceID: ws, Actor: windowmanager.Actor{Kind: "web"}, ClientID: &view.ClientID,
			Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
				ID: "work", App: windowmanager.BrowserAppID, InstanceKey: new(string(project)), Route: route("brw_old"),
			}},
		})
		if err != nil || !first.Applied {
			t.Fatalf("open project Browser: %v", err)
		}
		link, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
			WorkspaceID: ws, ExpectedRevision: first.Snapshot.Revision, ClientID: &view.ClientID,
			Actor:   windowmanager.Actor{Kind: "agent"},
			Payload: windowmanager.NavigateWindowCommand{WindowID: "work", Route: route("brw_closed")},
		})
		if err != nil || !link.Applied || link.Client == nil || link.Client.FocusedWindowID == nil ||
			*link.Client.FocusedWindowID != "work" || len(link.Changes.WindowIDs) != 1 {
			t.Fatalf("agent took focus: %+v, error = %v", link, err)
		}
		id := link.Changes.WindowIDs[0]
		got, err := f.manager.Snapshot(ctx, ws)
		w := got.Windows[id]
		if err != nil || got.Revision != link.Snapshot.Revision || w.Route.Pathname != "/browser/brw_closed" ||
			w.InstanceKey == nil || *w.InstanceKey != string(project)+":session:team" ||
			got.Windows["work"].Route.Pathname != "/browser/brw_old" ||
			got.Desktops[0].ActiveTabID != got.Windows["work"].TabID {
			t.Fatalf("global link = %+v, error = %v", got, err)
		}
		// Reopen and close can both finish between two layout reads.
		index.tabs["brw_closed"] = windowmanager.BrowserHome{SessionID: "team", Closed: true, Life: 3}
		got, err = f.manager.Snapshot(ctx, ws)
		if err != nil || got.Windows[id].Route.Pathname != "/browser" || got.Revision != link.Snapshot.Revision+1 {
			t.Fatalf("new close kept a stale link: %+v, error = %v", got.Windows[id], err)
		}
	})

	t.Run("Should repair a closed link in history and after undo without moving the live view", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		index.tabs["brw_closed"] = windowmanager.BrowserHome{Closed: true}
		execute := func(rev windowmanager.Revision, command windowmanager.Command) windowmanager.Snapshot {
			t.Helper()
			result, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: rev, Actor: windowmanager.Actor{Kind: "web"}, Payload: command,
			})
			if err != nil || !result.Applied || result.Snapshot.Revision != rev+1 {
				t.Fatalf("%s at revision %d: %+v, error = %v", command.CommandID(), rev, result, err)
			}
			return result.Snapshot
		}
		execute(1, windowmanager.NavigateWindowCommand{WindowID: "view",
			Route: windowmanager.RouteIntent{Pathname: "/browser/brw_closed", Search: windowmanager.RouteSearch{}},
		})
		execute(2, windowmanager.UpdateDesktopCommand{DesktopID: "desktop-default", Name: "Renamed"})
		got, err := f.manager.Snapshot(ctx, ws)
		if err != nil || got.Revision != 3 || got.Windows["view"].Route.Pathname != "/browser/brw_closed" ||
			len(
				got.History.Undo,
			) != 1 || got.History.Undo[0].Before.Windows["view"].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("live link and history = %+v, error = %v", got, err)
		}
		execute(3, windowmanager.CloseWindowCommand{WindowID: "view", Scope: windowmanager.CloseScopeTab})
		undone := execute(4, windowmanager.UndoLayoutCommand{})
		if undone.Windows["view"].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("undo restored the closed link: %+v", undone.Windows["view"])
		}
	})

	t.Run("Should forget a closed link after a daemon restart", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		index.tabs["brw_closed"] = windowmanager.BrowserHome{Closed: true}
		result, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
			WorkspaceID: ws, ExpectedRevision: 1, Actor: windowmanager.Actor{Kind: "web"},
			Payload: windowmanager.NavigateWindowCommand{WindowID: "view",
				Route: windowmanager.RouteIntent{Pathname: "/browser/brw_closed", Search: windowmanager.RouteSearch{}},
			},
		})
		if err != nil || !result.Applied {
			t.Fatalf("navigate to closed link: %v", err)
		}
		f.repository.browserHomes = f.registry.runtimes[testWindowManagerProfileID].repository.browserHomes
		cold, err := f.repository.Load(ctx, ws)
		if err != nil || cold.Windows["view"].Route.Pathname != "/browser/brw_next" || cold.Revision != 3 {
			t.Fatalf("cold reload = %+v, error = %v", cold, err)
		}
	})

	t.Run("Should reuse the session Browser and keep the other client on its own window", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		index.tabs["brw_a"] = windowmanager.BrowserHome{SessionID: "team", Restorable: true}
		index.tabs["brw_b"] = windowmanager.BrowserHome{SessionID: "team", Restorable: true}
		register := func() windowmanager.ClientView {
			t.Helper()
			view, err := f.manager.RegisterClient(ctx, windowmanager.ClientRegistration{WorkspaceID: ws})
			if err != nil {
				t.Fatal(err)
			}
			return view
		}
		client, observer := register(), register()
		execute := func(rev windowmanager.Revision, cmd windowmanager.Command) windowmanager.Result {
			t.Helper()
			result, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: rev, ClientID: &client.ClientID, Payload: cmd,
				Actor: windowmanager.Actor{Kind: "operator"},
			})
			if err != nil || !result.Applied || result.Snapshot.Revision != rev+1 {
				t.Fatalf("command %s = %+v, error = %v", cmd.CommandID(), result, err)
			}
			return result
		}
		execute(1, windowmanager.OpenWindowCommand{Activate: new(false), Window: windowmanager.WindowSpec{
			ID: "team", App: windowmanager.BrowserAppID, InstanceKey: new(string(ws) + ":session:team"),
			Route: windowmanager.RouteIntent{Pathname: "/browser", Search: windowmanager.RouteSearch{
				"session": json.RawMessage(`"team"`),
			}},
		}})
		for i, page := range []string{"/browser/brw_a", "/browser/brw_b"} {
			route := windowmanager.RouteIntent{Pathname: page, Search: windowmanager.RouteSearch{}}
			var cmd windowmanager.Command = windowmanager.NavigateWindowCommand{WindowID: "view", Route: route}
			if i == 1 {
				execute(3, windowmanager.ActivateTabCommand{WindowID: "view"})
				cmd = windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
					ID: "duplicate", App: windowmanager.BrowserAppID, Route: route, InstanceKey: new(string(ws)),
				}}
			}
			got := execute(windowmanager.Revision(2+2*i), cmd)
			w := got.Snapshot.Windows["team"]
			if len(got.Snapshot.Windows) != 2 || got.Snapshot.Windows["view"].Route.Pathname != "/browser/brw_old" ||
				w.Route.Pathname != page || string(w.Route.Search["session"]) != `"team"` ||
				got.Snapshot.Desktops[0].ActiveTabID != w.TabID || got.Client == nil ||
				got.Client.FocusedWindowID == nil || *got.Client.FocusedWindowID != "team" {
				t.Fatalf("link selection = %+v", got)
			}
		}
		clients, err := f.manager.Clients(ctx, ws)
		if err != nil || len(clients) != 2 {
			t.Fatalf("clients = %+v, error = %v", clients, err)
		}
		for _, view := range clients {
			if view.ClientID == observer.ClientID && (view.FocusedWindowID == nil || *view.FocusedWindowID != "view") {
				t.Fatalf("link moved the other client: %+v", view)
			}
		}
	})

	t.Run("Should accept navigation after a page closes only in history", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		renamed, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
			WorkspaceID: ws, ExpectedRevision: 1,
			Payload: windowmanager.UpdateDesktopCommand{DesktopID: "desktop-default", Name: "Renamed"},
		})
		if err != nil || !renamed.Applied {
			t.Fatalf("rename desktop: %v", err)
		}
		navigate := func(revision windowmanager.Revision, page string) windowmanager.Snapshot {
			t.Helper()
			result, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: revision,
				Payload: windowmanager.NavigateWindowCommand{
					WindowID: "view", Mode: windowmanager.NavigateReplace,
					Route: windowmanager.RouteIntent{Pathname: page, Search: windowmanager.RouteSearch{}},
				},
			})
			if err != nil || !result.Applied || result.Snapshot.Windows["view"].Route.Pathname != page {
				t.Fatalf("navigate to %s at revision %d: applied=%v error=%v", page, revision, result.Applied, err)
			}
			return result.Snapshot
		}
		shown := navigate(renamed.Snapshot.Revision, "/browser/brw_next")
		index.tabs["brw_old"] = windowmanager.BrowserHome{}
		got, err := f.manager.Snapshot(ctx, ws)
		if err != nil || got.Revision != shown.Revision || len(got.History.Undo) != 1 ||
			got.History.Undo[0].Before.Windows["view"].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("history repair = %+v, error = %v", got, err)
		}
		navigate(shown.Revision, "/browser/brw_neighbor")
	})

	t.Run("Should save hidden page repairs with the next command at the original revision", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		execute := func(revision windowmanager.Revision, command windowmanager.Command) windowmanager.Snapshot {
			t.Helper()
			result, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: revision, Payload: command,
			})
			if err != nil || !result.Applied {
				t.Fatalf("%s at revision %d: applied=%v error=%v", command.CommandID(), revision, result.Applied, err)
			}
			return result.Snapshot
		}
		closed := execute(1, windowmanager.CloseWindowCommand{WindowID: "view", Scope: windowmanager.CloseScopeTab})
		key := windowManagerSnapshotKey(testWindowManagerProfileID)
		before := getDaemonState(t, &f, key)
		index.tabs["brw_old"] = windowmanager.BrowserHome{}
		got, err := f.manager.Snapshot(ctx, ws)
		if err != nil || got.Revision != closed.Revision || len(got.History.Undo) != 1 ||
			got.History.Undo[0].Before.Windows["view"].Route.Pathname != "/browser/brw_next" ||
			len(got.ClosedEntries) != 1 || got.ClosedEntries[0].Windows[0].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("hidden repairs = %+v, error = %v", got, err)
		}
		if after := getDaemonState(t, &f, key); after.Rev != before.Rev || !bytes.Equal(after.Value, before.Value) {
			t.Fatal("a hidden repair wrote the stored snapshot")
		}
		undo := execute(closed.Revision, windowmanager.UndoLayoutCommand{})
		stored := getDaemonState(t, &f, key)
		if undo.Windows["view"].Route.Pathname != "/browser/brw_next" || stored.Rev != before.Rev+1 ||
			bytes.Contains(stored.Value, []byte("brw_old")) {
			t.Fatal("undo did not save the repaired selection and history in a single commit")
		}
		redo := execute(undo.Revision, windowmanager.RedoLayoutCommand{})
		reopened := execute(redo.Revision, windowmanager.ReopenCommand{})
		if reopened.Windows["view"].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("reopened page = %+v", reopened.Windows["view"])
		}
	})

	t.Run("Should notify every subscriber once and preserve an in-flight Browser selection", func(t *testing.T) {
		t.Parallel()
		f, ws, index := browserRepairFixture(t)
		ctx := t.Context()
		subscribe := func() windowmanager.Subscription {
			t.Helper()
			sub, err := f.manager.Subscribe(ctx, windowmanager.SubscriptionRequest{WorkspaceID: ws})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := sub.Close(); err != nil {
					t.Error(err)
				}
			})
			return sub
		}
		first, second := subscribe(), subscribe()
		previous := first.Fence().Snapshot.Revision
		index.tabs["brw_old"] = windowmanager.BrowserHome{}
		got, err := f.manager.Snapshot(ctx, ws)
		if err != nil || got.Revision != previous+1 || got.Windows["view"].Route.Pathname != "/browser/brw_next" {
			t.Fatalf("visible repair = %+v, error = %v", got, err)
		}
		navigate := func(revision windowmanager.Revision, path string) (windowmanager.Result, error) {
			return f.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID: ws, ExpectedRevision: revision,
				Payload: windowmanager.NavigateWindowCommand{
					WindowID: "view", Mode: windowmanager.NavigateReplace,
					Route: windowmanager.RouteIntent{Pathname: path, Search: windowmanager.RouteSearch{}},
				},
			})
		}
		same, err := navigate(previous, "/browser/brw_next")
		if err != nil || same.Applied || same.Snapshot.Revision != got.Revision {
			t.Fatalf("repeat selection = %+v, error = %v", same, err)
		}
		for _, sub := range []windowmanager.Subscription{first, second} {
			select {
			case update := <-sub.Updates():
				event := update.Event
				if event == nil || event.Revision != got.Revision || event.Actor.Kind != "system" ||
					!reflect.DeepEqual(event.Changes.WindowIDs, []windowmanager.WindowID{"view"}) {
					t.Fatalf("repair event = %+v", event)
				}
			default:
				t.Fatal("missing repair event")
			}
			select {
			case update := <-sub.Updates():
				t.Fatalf("duplicate repair update = %+v", update)
			default:
			}
		}
		selected, err := navigate(previous, "/browser/brw_neighbor")
		if err != nil || !selected.Applied || selected.Snapshot.Revision != got.Revision+1 ||
			selected.Snapshot.Windows["view"].Route.Pathname != "/browser/brw_neighbor" {
			t.Fatalf("client selection = %+v, error = %v", selected, err)
		}
		if _, err := navigate(got.Revision, "/browser/brw_next"); !errors.Is(err, windowmanager.ErrRevisionConflict) {
			t.Fatalf("expected a conflict after another client command, got %v", err)
		}
	})

	t.Run("Should keep a new project tab through focus and reconcile it on a cold restore", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		empty := func(context.Context, string, string) (*browserLayoutIndex, error) {
			return &browserLayoutIndex{}, nil
		}
		f.repository.browserHomes = empty
		if _, err := f.repository.Load(ctx, ws); !errors.Is(err, windowmanager.ErrSnapshotNotFound) {
			t.Fatalf("initial layout error = %v", err)
		}
		s := daemonWindowManagerSnapshot(ws, 1, "Primary")
		const id = "direct-browser"
		tab := daemonTestTab(id)
		s.Desktops[0].Tabs = append(s.Desktops[0].Tabs, tab)
		s.Desktops[0].ActiveTabID = tab.ID
		s.Windows[id] = windowmanager.Window{
			ID: id, App: windowmanager.BrowserAppID, DesktopID: s.Desktops[0].ID, TabID: tab.ID,
			Route: windowmanager.RouteIntent{Pathname: "/browser/brw_window", Search: windowmanager.RouteSearch{}},
		}
		if err := f.repository.Commit(ctx, daemonWindowManagerCommit(s, 0)); err != nil {
			t.Fatal(err)
		}
		live, err := f.repository.Load(ctx, ws)
		if err != nil || live.Revision != s.Revision || live.Windows[id].ID != id {
			t.Fatalf("fresh tab lost on reload, revision=%d, error=%v", live.Revision, err)
		}
		f.repository.service = workspaceDeletingClientState{Service: f.engine}
		if err := f.repository.DeleteWorkspace(ctx, ws); !errors.Is(err, windowmanager.ErrWorkspaceNotFound) {
			t.Fatalf("purge error = %v", err)
		}
		f.repository.service = f.engine
		live, err = f.repository.Load(ctx, ws)
		if err != nil || live.Windows[id].ID != id {
			t.Fatalf("failed purge discarded a resolving link: %v", err)
		}
		restarted, err := newWindowManagerRepository(f.engine, testWindowManagerProfileID)
		if err != nil {
			t.Fatal(err)
		}
		restarted.browserHomes = empty
		cold, err := restarted.Load(ctx, ws)
		if err != nil || len(cold.Windows) != 1 || cold.Windows[id].Route.Pathname != "/browser" {
			t.Fatalf("restart did not select Start, windows=%v, error=%v", cold.Windows, err)
		}
	})

	t.Run("Should select Start for closed pages and preserve unresolved links", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		catalog := map[string]windowmanager.BrowserHome{"brw_existing": {Restorable: true}}
		f.repository.browserHomes = func(context.Context, string, string) (*browserLayoutIndex, error) {
			return &browserLayoutIndex{tabs: catalog}, nil
		}
		s := daemonWindowManagerSnapshot(ws, 1, "Primary")
		for _, id := range []windowmanager.WindowID{"existing", "closed", "resolving"} {
			tab := daemonTestTab(id)
			s.Desktops[0].Tabs = append(s.Desktops[0].Tabs, tab)
			s.Desktops[0].ActiveTabID = tab.ID
			s.Windows[id] = windowmanager.Window{
				ID: id, App: windowmanager.BrowserAppID, DesktopID: s.Desktops[0].ID, TabID: tab.ID,
				Route: windowmanager.RouteIntent{
					Pathname: "/browser/brw_" + string(id), Search: windowmanager.RouteSearch{},
				},
			}
		}
		if err := f.repository.Commit(ctx, daemonWindowManagerCommit(s, 0)); err != nil {
			t.Fatal(err)
		}
		delete(catalog, "brw_existing")
		catalog["brw_closed"] = windowmanager.BrowserHome{}
		got, err := f.repository.Load(ctx, ws)
		if err != nil || len(got.Windows) != 3 || got.Windows["resolving"].Route.Pathname != "/browser/brw_resolving" ||
			got.Windows["closed"].Route.Pathname != "/browser" || got.Windows["existing"].Route.Pathname != "/browser" {
			t.Fatalf("windows after external close = %v, error = %v", got.Windows, err)
		}
	})

	t.Run("Should select the next page after an external close on either desktop", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		project := windowmanager.WorkspaceID(f.workspace.ID)
		for _, desktop := range []windowmanager.WorkspaceID{project, windowmanager.GlobalDesktopWorkspaceID} {
			t.Run("Should consult the owner after focus on "+string(desktop), func(t *testing.T) {
				const id = "project-tab"
				const browserID = "brw_project"
				open := map[string]windowmanager.BrowserHome{browserID: {Restorable: true}}
				f.repository.browserHomes = func(
					_ context.Context, _ string, owner string,
				) (*browserLayoutIndex, error) {
					if owner != string(project) {
						t.Fatalf("unexpected tab owner %q", owner)
					}
					return &browserLayoutIndex{tabs: open, next: map[string]string{"": "brw_next"}}, nil
				}
				s := daemonWindowManagerSnapshot(desktop, 1, "Primary")
				tab := daemonTestTab(id)
				s.Desktops[0].Tabs = append(s.Desktops[0].Tabs, tab)
				s.Desktops[0].ActiveTabID = tab.ID
				search := windowmanager.RouteSearch{}
				if desktop == windowmanager.GlobalDesktopWorkspaceID {
					search["workspace"] = json.RawMessage(fmt.Sprintf("%q", project))
				}
				s.Windows[id] = windowmanager.Window{
					ID: id, App: windowmanager.BrowserAppID, DesktopID: s.Desktops[0].ID, TabID: tab.ID,
					Route: windowmanager.RouteIntent{Pathname: "/browser/" + browserID, Search: search},
				}
				if err := f.repository.Commit(ctx, daemonWindowManagerCommit(s, 0)); err != nil {
					t.Fatal(err)
				}
				live, err := f.repository.Load(ctx, desktop)
				if err != nil || live.Windows[id].ID != id {
					t.Fatalf("live tab missing: %v", err)
				}
				live.Revision++
				if err := f.repository.Commit(ctx, daemonWindowManagerCommit(live, s.Revision)); err != nil {
					t.Fatal(err)
				}
				delete(open, browserID)
				closed, err := f.repository.Load(ctx, desktop)
				if err != nil || len(closed.Windows) != 1 || closed.Windows[id].Route.Pathname != "/browser/brw_next" {
					t.Fatalf("closed tab survived reload: windows=%v error=%v", closed.Windows, err)
				}
			})
		}
	})

	t.Run("Should migrate the saved remote view without a local store or a network read", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		s := daemonWindowManagerSnapshot(ws, 1, "Primary")
		tab := daemonTestTab("remote")
		s.Desktops[0].Tabs = append(s.Desktops[0].Tabs, tab)
		s.Desktops[0].ActiveTabID = tab.ID
		s.Windows["remote"] = windowmanager.Window{ID: "remote", App: windowmanager.BrowserAppID,
			DesktopID: s.Desktops[0].ID, TabID: tab.ID,
			Route: windowmanager.RouteIntent{Pathname: "/browser/brw_remote", Search: windowmanager.RouteSearch{
				"computer": json.RawMessage(`"remote"`), "session": json.RawMessage(`"team"`)}}}
		if err := f.repository.Commit(ctx, daemonWindowManagerCommit(s, 0)); err != nil {
			t.Fatal(err)
		}
		if err := f.repository.migrateBrowserLayout(ctx, ws, &browserLayoutLookup{ctx: ctx}); err != nil {
			t.Fatal(err)
		}
		got, err := f.repository.Load(ctx, ws)
		view := got.Windows["remote"]
		if err != nil || view.Route.Pathname != "/browser/brw_remote" || view.InstanceKey == nil ||
			*view.InstanceKey != "remote:"+string(ws)+":session:team" {
			t.Fatalf("remote view = %+v, %v", view, err)
		}
	})
	t.Run("Should reconcile Browser views that exist only in history and closed entries", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		s := daemonWindowManagerSnapshot(ws, 1, "Primary")
		tab := daemonTestTab("past")
		w := windowmanager.Window{
			ID:        "past",
			App:       windowmanager.BrowserAppID,
			DesktopID: s.Desktops[0].ID,
			TabID:     tab.ID,
			Route: windowmanager.RouteIntent{
				Pathname: "/browser/brw_old",
				Search:   windowmanager.RouteSearch{"session": json.RawMessage(`"archived"`)},
			},
		}
		before := windowmanager.State{
			Desktops: append([]windowmanager.Desktop(nil), s.Desktops...),
			Windows:  map[windowmanager.WindowID]windowmanager.Window{"past": w},
		}
		before.Desktops[0].Tabs = []windowmanager.Tab{tab}
		before.Desktops[0].ActiveTabID = tab.ID
		s.History.Undo = []windowmanager.HistoryEntry{
			{Before: before, After: windowmanager.State{Desktops: s.Desktops, Windows: s.Windows}},
		}
		s.ClosedEntries = []windowmanager.ClosedEntry{
			{
				DesktopID: w.DesktopID,
				Windows:   []windowmanager.Window{w},
				Tabs:      []windowmanager.ClosedTab{{ID: tab.ID, Root: tab.Root}},
			},
		}
		index := &browserLayoutIndex{closed: func(id string) (bool, error) { return id == "archived", nil }}
		lookup := &browserLayoutLookup{ctx: ctx, indexes: map[string]*browserLayoutIndex{string(ws): index}}
		got, changed, err := f.repository.reconcileBrowserWindows(ctx, ws, s, lookup)
		if err != nil || !changed || len(got.ClosedEntries) != 0 || len(got.History.Undo[0].Before.Windows) != 0 {
			t.Fatalf("archived view survived in history = %+v, %v", got, err)
		}
	})
	t.Run("Should restore global Browser windows only from their local workspace and profile", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		s := daemonWindowManagerSnapshot(windowmanager.GlobalDesktopWorkspaceID, 1, "Primary")
		project := windowmanager.WorkspaceID(f.workspace.ID)
		bound := windowmanager.RouteSearch{"workspace": json.RawMessage(fmt.Sprintf("%q", project))}
		user := windowmanager.RouteSearch{"workspace": json.RawMessage(`"@user"`)}
		missing := windowmanager.RouteSearch{"workspace": json.RawMessage(`"ws_0123456789abcdef"`)}
		remote := windowmanager.RouteSearch{
			"workspace": bound["workspace"],
			"computer":  json.RawMessage(`"remote"`),
		}
		for id, route := range map[windowmanager.WindowID]windowmanager.RouteIntent{
			"home":    {Pathname: "/browser", Search: windowmanager.RouteSearch{}},
			"journal": {Pathname: "/browser/journal", Search: bound},
			"project": {Pathname: "/browser/brw_first", Search: bound},
			"user":    {Pathname: "/browser/brw_second", Search: user},
			"wrong":   {Pathname: "/browser/brw_second", Search: bound},
			"remote":  {Pathname: "/browser/brw_remote", Search: remote},
			"stale":   {Pathname: "/browser/brw_stale", Search: missing},
			"unavailable": {Pathname: "/browser/brw_unavailable", Search: windowmanager.RouteSearch{
				"workspace": json.RawMessage(`"ws_fedcba9876543210"`),
			}},
		} {
			tab := daemonTestTab(id)
			s.Desktops[0].Tabs = append(s.Desktops[0].Tabs, tab)
			s.Windows[id] = windowmanager.Window{
				ID: id, App: windowmanager.BrowserAppID, DesktopID: s.Desktops[0].ID, TabID: tab.ID, Route: route,
			}
		}
		s.Desktops[0].ActiveTabID = s.Desktops[0].Tabs[0].ID
		if err := f.repository.Commit(ctx, daemonWindowManagerCommit(s, 0)); err != nil {
			t.Fatal(err)
		}
		reads := map[string]int{}
		f.repository.browserHomes = func(
			_ context.Context, profile, ws string,
		) (*browserLayoutIndex, error) {
			if profile != testWindowManagerProfileID {
				t.Fatalf("unexpected profile %q", profile)
			}
			reads[ws]++
			switch ws {
			case "ws_0123456789abcdef":
				return nil, workspacepkg.ErrWorkspaceNotFound
			case string(project):
				return &browserLayoutIndex{
					tabs: map[string]windowmanager.BrowserHome{"brw_first": {Restorable: true}},
				}, nil
			case "@user":
				return &browserLayoutIndex{
					tabs: map[string]windowmanager.BrowserHome{"brw_second": {Restorable: true}},
				}, nil
			case "ws_fedcba9876543210":
				return nil, errors.New("browser store unavailable")
			default:
				return nil, fmt.Errorf("unexpected browser database %q", ws)
			}
		}
		got, err := f.repository.Load(ctx, s.WorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Windows["wrong"].Route.Pathname != "/browser" || len(got.Windows) != 8 ||
			reads[string(project)] != 1 || reads["@user"] != 1 {
			t.Fatalf("windows = %v, database reads = %v", got.Windows, reads)
		}
		if _, ok := got.Windows["unavailable"]; !ok {
			t.Fatal("a failed Browser lookup removed the unavailable window")
		}
		for _, id := range []windowmanager.WindowID{"project", "user", "stale", "unavailable", "remote"} {
			if got.Windows[id].Route.Pathname != s.Windows[id].Route.Pathname {
				t.Fatalf("window %s lost its selected page: %+v", id, got.Windows[id])
			}
		}
	})

	t.Run("Should persist and log reconciliation once across repeated loads [IT-009]", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		snapshot := daemonWindowManagerSnapshot(workspaceID, 1, "Primary")
		for _, app := range []string{"knowledge", "session"} {
			id := windowmanager.WindowID(app)
			snapshot.Windows[id] = windowmanager.Window{
				ID:        id,
				App:       app,
				DesktopID: "desktop-default",
				Route:     windowmanager.RouteIntent{Pathname: "/" + app, Search: windowmanager.RouteSearch{}},
			}
			tab := daemonTestTab(id)
			snapshot.Desktops[0].Tabs = append(snapshot.Desktops[0].Tabs, tab)
			w := snapshot.Windows[id]
			w.TabID = tab.ID
			snapshot.Windows[id] = w
		}
		settingsID := windowmanager.WindowID("settings")
		snapshot.Windows[settingsID] = windowmanager.Window{
			ID:        settingsID,
			App:       "settings",
			DesktopID: "desktop-default",
			Route:     windowmanager.RouteIntent{Pathname: "/settings/memory", Search: windowmanager.RouteSearch{}},
			NavStack: []windowmanager.RouteIntent{
				{Pathname: "/settings/memory", Search: windowmanager.RouteSearch{}},
			},
		}
		tab := daemonTestTab(settingsID)
		snapshot.Desktops[0].Tabs = append(snapshot.Desktops[0].Tabs, tab)
		w := snapshot.Windows[settingsID]
		w.TabID = tab.ID
		snapshot.Windows[settingsID] = w
		snapshot.Desktops[0].ActiveTabID = snapshot.Desktops[0].Tabs[0].ID
		if err := fixture.repository.Commit(ctx, daemonWindowManagerCommit(snapshot, 0)); err != nil {
			t.Fatalf("Commit() = %v", err)
		}
		before, err := fixture.engine.Get(ctx, clientstate.WorkspaceID(workspaceID), windowManagerStateDomain,
			windowManagerSnapshotKey(testWindowManagerProfileID))
		if err != nil {
			t.Fatalf("Get(before) = %v", err)
		}
		var logs bytes.Buffer
		repository, err := newWindowManagerRepository(fixture.engine, testWindowManagerProfileID,
			withWindowManagerRepositoryLogger(slog.New(slog.NewJSONHandler(&logs, nil))))
		if err != nil {
			t.Fatalf("newWindowManagerRepository() = %v", err)
		}
		got, err := repository.Load(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Load() = %v", err)
		}
		if len(got.Windows) != 2 || got.Windows["session"].App != "session" || got.Revision != 2 ||
			len(got.Desktops[0].Tabs) != 2 ||
			got.Windows[settingsID].Route.Pathname != "/settings" ||
			got.Windows[settingsID].NavStack[0].Pathname != "/settings" {
			t.Fatalf("reconciled snapshot = %+v", got)
		}
		after, err := fixture.engine.Get(ctx, clientstate.WorkspaceID(workspaceID), windowManagerStateDomain,
			windowManagerSnapshotKey(testWindowManagerProfileID))
		if err != nil {
			t.Fatalf("Get(after) = %v", err)
		}
		if after.Rev != before.Rev+1 {
			t.Fatalf("store revision = %d, want %d", after.Rev, before.Rev+1)
		}
		var record struct {
			ProfileID       string   `json:"profile_id"`
			DroppedApps     []string `json:"dropped_apps"`
			RewrittenRoutes int      `json:"rewritten_routes"`
		}
		if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
			t.Fatalf("decode reconcile audit: %v", err)
		}
		if record.ProfileID != string(testWindowManagerProfileID) || len(record.DroppedApps) != 1 ||
			record.DroppedApps[0] != "knowledge" || record.RewrittenRoutes != 2 {
			t.Fatalf("reconcile audit = %+v", record)
		}
		again, err := repository.Load(ctx, workspaceID)
		if err != nil {
			t.Fatalf("second Load() = %+v, error = %v", again, err)
		}
		encoded, err := json.Marshal(again)
		if err != nil {
			t.Fatalf("Marshal(second load) = %v", err)
		}
		if !bytes.Equal(encoded, after.Value) {
			t.Fatalf("second load changed durable snapshot: %s", encoded)
		}
		last, err := fixture.engine.Get(ctx, clientstate.WorkspaceID(workspaceID), windowManagerStateDomain,
			windowManagerSnapshotKey(testWindowManagerProfileID))
		if err != nil {
			t.Fatalf("Get(last) = %v", err)
		}
		if last.Rev != after.Rev || strings.Count(logs.String(), "windowmanager.snapshot_reconciled") != 1 {
			t.Fatalf("second load revision = %d, logs = %s", last.Rev, logs.String())
		}
	})
	t.Run("Should retire seeded New Tabs once per stored aggregate and keep later ones (#1799)", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		// What v0.7.4 persisted after the last tab closed: the desktop holds only its seeded New Tab,
		// and the store has no empty-desktop marker yet.
		seeded := daemonWindowManagerSnapshot(workspaceID, 1, "Primary")
		placeholder := windowmanager.WindowID("seeded")
		tab := daemonTestTab(placeholder)
		seeded.Desktops[0].Tabs, seeded.Desktops[0].ActiveTabID = []windowmanager.Tab{tab}, tab.ID
		seeded.Windows[placeholder] = windowmanager.Window{
			ID: placeholder, App: "new-tab", DesktopID: "desktop-default", TabID: tab.ID,
			Route:    windowmanager.RouteIntent{Pathname: "/new-tab", Search: windowmanager.RouteSearch{}},
			NavStack: []windowmanager.RouteIntent{},
		}
		encoded, err := json.Marshal(seeded)
		if err != nil {
			t.Fatal(err)
		}
		putDaemonState(t, &fixture, windowManagerSnapshotKey(testWindowManagerProfileID), encoded)
		repository, err := newWindowManagerRepository(fixture.engine, testWindowManagerProfileID)
		if err != nil {
			t.Fatalf("newWindowManagerRepository() = %v", err)
		}
		got, err := repository.Load(ctx, workspaceID)
		if err != nil || len(got.Windows) != 0 || len(got.Desktops[0].Tabs) != 0 || got.Revision != 2 {
			t.Fatalf("first Load() = %+v, error = %v", got, err)
		}
		// A New Tab opened afterwards on the empty desktop is the user's and survives every later
		// load, including the first one of the next daemon process.
		got.Revision = 3
		got.Desktops[0].Tabs, got.Desktops[0].ActiveTabID = []windowmanager.Tab{tab}, tab.ID
		got.Windows[placeholder] = seeded.Windows[placeholder]
		if err := repository.Commit(ctx, daemonWindowManagerCommit(got, 2)); err != nil {
			t.Fatalf("Commit(explicit New Tab) = %v", err)
		}
		restarted, err := newWindowManagerRepository(fixture.engine, testWindowManagerProfileID)
		if err != nil {
			t.Fatalf("newWindowManagerRepository(restarted) = %v", err)
		}
		reloaded, err := restarted.Load(ctx, workspaceID)
		if err != nil || len(reloaded.Windows) != 1 || len(reloaded.Desktops[0].Tabs) != 1 || reloaded.Revision != 3 {
			t.Fatalf("Load(restarted) = %+v, error = %v", reloaded, err)
		}
	})
	t.Run("Should mark a first commit settled so a lone New Tab survives a restart (#1799)", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		repository, err := newWindowManagerRepository(fixture.engine, testWindowManagerProfileID)
		if err != nil {
			t.Fatalf("newWindowManagerRepository() = %v", err)
		}
		explicit := daemonWindowManagerSnapshot(workspaceID, 1, "Primary")
		id := windowmanager.WindowID("opened")
		tab := daemonTestTab(id)
		explicit.Desktops[0].Tabs, explicit.Desktops[0].ActiveTabID = []windowmanager.Tab{tab}, tab.ID
		explicit.Windows[id] = windowmanager.Window{
			ID: id, App: "new-tab", DesktopID: "desktop-default", TabID: tab.ID,
			Route:    windowmanager.RouteIntent{Pathname: "/new-tab", Search: windowmanager.RouteSearch{}},
			NavStack: []windowmanager.RouteIntent{},
		}
		if err := repository.Commit(ctx, daemonWindowManagerCommit(explicit, 0)); err != nil {
			t.Fatalf("Commit(explicit New Tab) = %v", err)
		}
		restarted, err := newWindowManagerRepository(fixture.engine, testWindowManagerProfileID)
		if err != nil {
			t.Fatalf("newWindowManagerRepository(restarted) = %v", err)
		}
		reloaded, err := restarted.Load(ctx, workspaceID)
		if err != nil || len(reloaded.Windows) != 1 || reloaded.Revision != 1 {
			t.Fatalf("Load(restarted) = %+v, error = %v", reloaded, err)
		}
	})
}

// Migration invariants belong to the repository suite over the real client-state store.
func TestWindowManagerSnapshotMigration(t *testing.T) {
	t.Run(
		"Should acknowledge only the observed bell conversion durably and republish its profile snapshot",
		func(t *testing.T) {
			t.Parallel()
			f := newDaemonWindowManagerFixture(t)
			ws := windowmanager.WorkspaceID(f.workspace.ID)
			putDaemonState(
				t,
				&f,
				windowManagerSnapshotKey(testWindowManagerProfileID),
				daemonLegacySnapshot(t, ws, false),
			)
			before, err := f.manager.Snapshot(t.Context(), ws)
			if err != nil {
				t.Fatal(err)
			}
			workspaces := []windowmanager.WorkspaceID{ws}
			notices, err := f.registry.MigrationNotifications(t.Context(), workspaces)
			if err != nil || len(notices) != 1 || notices[0].ProfileID != testWindowManagerProfileID ||
				notices[0].WorkspaceID != ws {
				t.Fatalf("notices=%+v error=%v", notices, err)
			}
			subscription, err := f.manager.Subscribe(t.Context(), windowmanager.SubscriptionRequest{WorkspaceID: ws})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := subscription.Close(); err != nil {
					t.Error(err)
				}
			})
			other, err := f.registry.For("01JQPROFILEOTHER0000000000")
			if err != nil {
				t.Fatal(err)
			}
			isolated, err := other.Subscribe(t.Context(), windowmanager.SubscriptionRequest{WorkspaceID: ws})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := isolated.Close(); err != nil {
					t.Error(err)
				}
			})
			if err := f.registry.AcknowledgeMigrationNotification(t.Context(), notices[0]); err != nil {
				t.Fatal(err)
			}
			status, err := f.repository.Migration(t.Context(), ws, "", false)
			if err != nil || !status.Acknowledged {
				t.Fatalf("stored ack=%+v error=%v", status, err)
			}
			select {
			case update := <-subscription.Updates():
				if update.Snapshot == nil || update.Snapshot.Migration != nil ||
					update.Snapshot.Revision != before.Revision ||
					!reflect.DeepEqual(update.Snapshot.Desktops, before.Desktops) ||
					!reflect.DeepEqual(update.Snapshot.History, before.History) {
					t.Fatalf("ack snapshot=%+v", update)
				}
			default:
				t.Fatal("ack did not republish the snapshot")
			}
			select {
			case update := <-isolated.Updates():
				t.Fatalf("ack crossed profile boundary: %+v", update)
			default:
			}
			remaining, err := f.registry.MigrationNotifications(t.Context(), workspaces)
			if err != nil || len(remaining) != 0 {
				t.Fatalf("acknowledged notices=%+v error=%v", remaining, err)
			}
			// A later conversion survives a replay of the old occurrence, even after a read/ack race.
			status.Acknowledged, status.At = false, status.At.Add(time.Hour)
			record, err := json.Marshal(status)
			if err != nil {
				t.Fatal(err)
			}
			putDaemonState(t, &f, windowManagerMigrationKey(testWindowManagerProfileID), record)
			if err := f.registry.AcknowledgeMigrationNotification(t.Context(), notices[0]); err != nil {
				t.Fatal(err)
			}
			remaining, err = f.registry.MigrationNotifications(t.Context(), workspaces)
			if err != nil || len(remaining) != 1 || !remaining[0].Status.At.Equal(status.At) {
				t.Fatalf("later conversion=%+v error=%v", remaining, err)
			}
			// The migration route's canonical ack removes the bell source too.
			if _, err := f.manager.Migration(t.Context(), ws, "ack", false); err != nil {
				t.Fatal(err)
			}
			remaining, err = f.registry.MigrationNotifications(t.Context(), workspaces)
			if err != nil || len(remaining) != 0 {
				t.Fatalf("external ack notices=%+v error=%v", remaining, err)
			}
			restartDaemonWindowManagerFixture(t, &f)
			status, err = f.repository.Migration(t.Context(), ws, "", false)
			if err != nil || !status.Acknowledged {
				t.Fatalf("reopened ack=%+v error=%v", status, err)
			}
		},
	)

	t.Run("Should re-upgrade newer legacy bytes and retain every superseded backup", func(t *testing.T) {
		t.Parallel()
		for _, invalid := range []bool{false, true} {
			f := newDaemonWindowManagerFixture(t)
			ws := windowmanager.WorkspaceID(f.workspace.ID)
			original := daemonLegacySnapshot(t, ws, true)
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), original)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			newer := bytes.ReplaceAll(daemonLegacySnapshot(t, ws, invalid), []byte(`"old"`), []byte(`"newer"`))
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), newer)
			status, err := f.manager.Migration(t.Context(), ws, "", false)
			want := windowManagerMigrationMigrated
			if invalid {
				want = windowManagerMigrationFailed
			}
			if err != nil || status.State != want || status.Acknowledged || (status.Error != nil) != invalid ||
				status.SupersededBackups != 1 {
				t.Fatalf("re-upgrade invalid=%t status=%+v error=%v", invalid, status, err)
			}
			for _, raw := range [][]byte{original, newer} {
				key := windowManagerLegacyKey(testWindowManagerProfileID)
				if bytes.Equal(raw, original) {
					key = statekeys.SupersededLegacy(testWindowManagerProfileID, raw)
				}
				if !bytes.Equal(getDaemonState(t, &f, key).Value, raw) {
					t.Fatalf("backup %s changed", key)
				}
			}
			ack, err := f.manager.Migration(t.Context(), ws, "ack", false)
			if err != nil || !ack.Acknowledged || ack.State != want {
				t.Fatalf("re-upgrade ack=%+v error=%v", ack, err)
			}
			third := bytes.ReplaceAll(daemonLegacySnapshot(t, ws, true), []byte(`"old"`), []byte(`"third"`))
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), third)
			status, err = f.manager.Migration(t.Context(), ws, "", false)
			if err != nil || status.State != windowManagerMigrationFailed || status.Acknowledged ||
				status.Error == nil || status.SupersededBackups != 2 {
				t.Fatalf("second re-upgrade status=%+v error=%v", status, err)
			}
			for _, raw := range [][]byte{original, newer, third} {
				key := statekeys.SupersededLegacy(testWindowManagerProfileID, raw)
				if bytes.Equal(raw, third) {
					key = windowManagerLegacyKey(testWindowManagerProfileID)
				}
				if !bytes.Equal(getDaemonState(t, &f, key).Value, raw) {
					t.Fatalf("second cycle changed backup %s", key)
				}
			}
			// Returning to identical input deduplicates the content-addressed archive.
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), original)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			archived := getDaemonState(t, &f, statekeys.SupersededLegacy(testWindowManagerProfileID, original))
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), newer)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			if again := getDaemonState(t, &f, archived.Key); again.Rev != archived.Rev ||
				!bytes.Equal(again.Value, original) {
				t.Fatal("identical superseded input was overwritten")
			}
		}
	})

	t.Run("Should retain superseded backups by their own conversion disposition", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, record string
			expires      bool
		}{
			{"Should expire an earlier successful conversion", `{"state":"migrated"}`, true},
			{"Should preserve an earlier failed conversion", `{"state":"failed"}`, false},
			{"Should preserve a backup with no status", "", false},
			{"Should preserve a backup with an unreadable status", `{"state":42}`, false},
			{"Should preserve a backup with an unknown state", `{"state":"unknown"}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				f := newDaemonWindowManagerFixture(t)
				ws := windowmanager.WorkspaceID(f.workspace.ID)
				original := daemonLegacySnapshot(t, ws, false)
				archive := statekeys.SupersededLegacy(testWindowManagerProfileID, original)
				disposition := statekeys.SupersededLegacyDisposition(archive)
				putDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID), original)
				if tc.record != "" {
					putDaemonState(t, &f, windowManagerMigrationKey(testWindowManagerProfileID), []byte(tc.record))
				}
				newer := bytes.ReplaceAll(original, []byte(`"old"`), []byte(`"newer"`))
				putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), newer)
				if _, err := f.repository.Load(t.Context(), ws); err != nil {
					t.Fatal(err)
				}
				wantState := windowManagerMigrationFailed
				if tc.expires {
					wantState = windowManagerMigrationMigrated
				}
				if migrationBackupState(getDaemonState(t, &f, disposition).Value) != wantState {
					t.Fatalf("archive disposition differs from %s", wantState)
				}
				if err := f.registry.expireMigrationBackups(t.Context(), "v0.8.0-rc.1"); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(getDaemonState(t, &f, archive).Value, original) {
					t.Fatal("archived bytes changed before expiry")
				}
				if err := f.registry.expireMigrationBackups(t.Context(), "v0.8.0"); err != nil {
					t.Fatal(err)
				}
				for _, key := range []string{archive, disposition} {
					entry, err := f.engine.Get(t.Context(), clientstate.WorkspaceID(ws), windowManagerStateDomain, key)
					if tc.expires && !errors.Is(err, clientstate.ErrNotFound) || !tc.expires && err != nil {
						t.Fatalf("archive expiry key=%s value=%s error=%v", key, entry.Value, err)
					}
				}
				status, err := f.manager.Migration(t.Context(), ws, "", false)
				wantCount := 1
				if tc.expires {
					wantCount = 0
				}
				if err != nil || status.Error != nil || status.SupersededBackups != wantCount {
					t.Fatalf("post-expiry status=%+v error=%v", status, err)
				}
			})
		}
	})

	t.Run("Should deduplicate bytes with the conservative disposition in either order", func(t *testing.T) {
		t.Parallel()
		for _, first := range []string{windowManagerMigrationMigrated, windowManagerMigrationFailed} {
			f := newDaemonWindowManagerFixture(t)
			ws := windowmanager.WorkspaceID(f.workspace.ID)
			original := daemonLegacySnapshot(t, ws, false)
			newer := bytes.ReplaceAll(original, []byte(`"old"`), []byte(`"newer"`))
			putDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID), original)
			putDaemonState(t, &f, windowManagerMigrationKey(testWindowManagerProfileID),
				[]byte(fmt.Sprintf(`{"state":%q}`, first)))
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), newer)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			archive := getDaemonState(t, &f, statekeys.SupersededLegacy(testWindowManagerProfileID, original))
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), original)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			second := windowManagerMigrationFailed
			if first == second {
				second = windowManagerMigrationMigrated
			}
			putDaemonState(t, &f, windowManagerMigrationKey(testWindowManagerProfileID),
				[]byte(fmt.Sprintf(`{"state":%q}`, second)))
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), newer)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			if again := getDaemonState(t, &f, archive.Key); again.Rev != archive.Rev ||
				!bytes.Equal(again.Value, original) {
				t.Fatal("deduplication rewrote the original bytes")
			}
			if got := getDaemonState(
				t,
				&f,
				statekeys.SupersededLegacyDisposition(archive.Key),
			); migrationBackupState(
				got.Value,
			) != windowManagerMigrationFailed {
				t.Fatalf("deduplicated disposition=%s", got.Value)
			}
			if err := f.registry.expireMigrationBackups(t.Context(), "v0.8.0"); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(getDaemonState(t, &f, archive.Key).Value, original) {
				t.Fatal("deduplicated failed input expired")
			}
		}
	})

	t.Run("Should roll back re-upgrade at key quota and continue the safe partition sweep", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		raw := daemonLegacySnapshot(t, ws, false)
		for _, name := range []string{"first", "second"} {
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID),
				bytes.ReplaceAll(raw, []byte(`"old"`), []byte(fmt.Sprintf("%q", name))))
			if _, err := f.repository.Load(ctx, ws); err != nil {
				t.Fatal(err)
			}
		}
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		before, err := f.engine.List(ctx, clientstate.WorkspaceID(ws), windowManagerStateDomain)
		if err != nil {
			t.Fatal(err)
		}
		var fill []clientstate.Op
		for i := len(before); i < clientstate.DefaultLimits().MaxKeysPerWorkspace; i++ {
			fill = append(
				fill,
				clientstate.Op{Kind: clientstate.OpPut, Key: fmt.Sprintf("quota-%d", i), Value: []byte(`{}`)},
			)
		}
		if _, err := f.engine.Apply(ctx, clientstate.WorkspaceID(ws), windowManagerStateDomain, fill,
			clientstate.ApplyOptions{}); err != nil {
			t.Fatal(err)
		}
		before, err = f.engine.List(ctx, clientstate.WorkspaceID(ws), windowManagerStateDomain)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.repository.Load(ctx, ws)
		quota, ok := errors.AsType[*windowmanager.SnapshotQuotaError](err)
		if !errors.Is(err, windowmanager.ErrUnavailable) || !errors.Is(err, clientstate.ErrKeyQuota) || !ok ||
			!strings.Contains(quota.Diagnostic().Message, "key quota exceeded") {
			t.Fatalf("quota load=%v", err)
		}
		after, err := f.engine.List(ctx, clientstate.WorkspaceID(ws), windowManagerStateDomain)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("quota changed stored entries: error=%v", err)
		}
		healthy := clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID)
		encoded, err := json.Marshal(windowmanager.DefaultSnapshot(windowmanager.UserDesktopWorkspaceID))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.engine.Apply(
			ctx,
			healthy,
			windowManagerStateDomain,
			[]clientstate.Op{
				{Kind: clientstate.OpPut, Key: windowManagerSnapshotKey(testWindowManagerProfileID), Value: encoded},
			},
			clientstate.ApplyOptions{},
		); err != nil {
			t.Fatal(err)
		}
		visited := false
		err = f.registry.reconcilePartitions(
			ctx,
			true,
			func(ctx context.Context, m *windowmanager.Manager, partition windowmanager.WorkspaceID) error {
				_, err := m.Snapshot(ctx, partition)
				visited = visited || partition == windowmanager.UserDesktopWorkspaceID && err == nil
				return err
			},
		)
		if err != nil || !visited {
			t.Fatalf("safe sweep healthy=%t error=%v", visited, err)
		}
	})

	t.Run("Should skip corrupt migration records and still expire healthy backups", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), daemonLegacySnapshot(t, ws, false))
		if _, err := f.repository.Load(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		putDaemonState(t, &f, windowManagerMigrationKey("corrupt-profile"), []byte(`{"state":42}`))
		putDaemonState(t, &f, windowManagerLegacyKey("corrupt-profile"), []byte(`{"original":true}`))
		var logs bytes.Buffer
		f.registry.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		if err := f.registry.expireMigrationBackups(t.Context(), "v0.8.0"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logs.String(), "window_manager.migration_retention_skipped") ||
			!bytes.Equal(
				getDaemonState(t, &f, windowManagerLegacyKey("corrupt-profile")).Value,
				[]byte(`{"original":true}`),
			) {
			t.Fatalf("corrupt migration was not retained and diagnosed: %s", logs.String())
		}
		_, err := f.engine.Get(t.Context(), clientstate.WorkspaceID(ws), windowManagerStateDomain,
			windowManagerLegacyKey(testWindowManagerProfileID))
		if !errors.Is(err, clientstate.ErrNotFound) {
			t.Fatalf("healthy backup was not expired: %v", err)
		}
	})
	t.Run("Should expire the backups of the other workspaces when one workspace cannot be read", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), daemonLegacySnapshot(t, ws, false))
		if _, err := f.repository.Load(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		damaged := clientstate.WorkspaceID(windowmanager.GlobalDesktopWorkspaceID)
		if _, err := f.engine.Apply(t.Context(), damaged, windowManagerStateDomain,
			[]clientstate.Op{{
				Kind: clientstate.OpPut, Key: windowManagerLegacyKey(testWindowManagerProfileID), Value: []byte(`{}`),
			}},
			clientstate.ApplyOptions{},
		); err != nil {
			t.Fatal(err)
		}
		var logs bytes.Buffer
		f.registry.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		f.registry.engine = unreadableWorkspaceClientState{Engine: f.engine, workspace: damaged}
		if err := f.registry.expireMigrationBackups(t.Context(), "v0.8.0"); err != nil {
			t.Fatalf("expireMigrationBackups() error = %v, want the start to continue", err)
		}
		if !strings.Contains(logs.String(), "window_manager.migration_retention_skipped") {
			t.Fatalf("the workspace that failed was not diagnosed: %s", logs.String())
		}
		_, err := f.engine.Get(t.Context(), clientstate.WorkspaceID(ws), windowManagerStateDomain,
			windowManagerLegacyKey(testWindowManagerProfileID))
		if !errors.Is(err, clientstate.ErrNotFound) {
			t.Fatalf("healthy backup was not expired: %v", err)
		}
	})
	t.Run(
		"Should stream acknowledgement and both retry outcomes only within the migration partition",
		func(t *testing.T) {
			t.Parallel()
			f := newDaemonWindowManagerFixture(t)
			ws := windowmanager.WorkspaceID(f.workspace.ID)
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID),
				daemonLegacySnapshot(t, ws, true))
			var observed atomic.Int64
			manager, err := windowmanager.NewService(
				f.repository, windowManagerWorkspaceAuthorizer{resolver: f.storeResolver}, nil,
				windowmanager.DefaultConfig(),
				windowmanager.WithEventObserver(func(context.Context, windowmanager.Event) { observed.Add(1) }),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := manager.Close(); err != nil {
					t.Error(err)
				}
			})
			// A nonempty undo history must survive notice-only mutations.
			created := executeDaemonDesktopCreate(t, manager, ws, "extra", "Extra")
			before := created.Snapshot
			if len(before.History.Undo) == 0 {
				t.Fatal("fixture has no undo history")
			}
			hooksBefore := observed.Load()
			subscribe := func(
				owner *windowmanager.Manager,
				workspace windowmanager.WorkspaceID,
				client *windowmanager.ClientID,
			) windowmanager.Subscription {
				t.Helper()
				subscription, err := owner.Subscribe(t.Context(), windowmanager.SubscriptionRequest{
					WorkspaceID: workspace, ClientID: client,
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := subscription.Close(); err != nil {
						t.Error(err)
					}
				})
				return subscription
			}
			subscribers := []windowmanager.Subscription{}
			for _, id := range []windowmanager.ClientID{"migration-a", "migration-b"} {
				if _, err := manager.RegisterClient(t.Context(), windowmanager.ClientRegistration{
					WorkspaceID: ws, ClientID: id,
				}); err != nil {
					t.Fatal(err)
				}
				subscribers = append(subscribers, subscribe(manager, ws, &id))
			}
			otherProfile, err := f.registry.For("01JQPROFILEOTHER0000000000")
			if err != nil {
				t.Fatal(err)
			}
			isolated := []windowmanager.Subscription{
				subscribe(manager, windowmanager.GlobalDesktopWorkspaceID, nil),
				subscribe(otherProfile, ws, nil),
			}
			assertIsolated := func() {
				t.Helper()
				for _, subscription := range isolated {
					select {
					case update := <-subscription.Updates():
						t.Fatalf("migration crossed workspace/profile boundary: %+v", update)
					default:
					}
				}
				if observed.Load() != hooksBefore {
					t.Fatal("migration dispatched a command observer and could fire layout/window hooks")
				}
			}
			assertSnapshot := func(
				status *windowmanager.MigrationStatus,
				revision windowmanager.Revision,
				topologyChanged bool,
			) {
				t.Helper()
				for _, subscription := range subscribers {
					if topologyChanged {
						select {
						case update := <-subscription.Updates():
							if update.Event == nil || update.Event.Revision != revision {
								t.Fatalf("retry topology event = %+v", update)
							}
						default:
							t.Fatal("subscriber missed retry topology event")
						}
					}
					select {
					case update := <-subscription.Updates():
						if update.Snapshot == nil || update.Event != nil || update.Client != nil ||
							update.Snapshot.Revision != revision || !reflect.DeepEqual(update.Snapshot.Migration, status) {
							t.Fatalf("migration snapshot = %+v, want status %+v revision %d",
								update, status, revision)
						}
						if !topologyChanged && (!reflect.DeepEqual(update.Snapshot.History, before.History) ||
							!reflect.DeepEqual(update.Snapshot.Desktops, before.Desktops)) {
							t.Fatal("notice changed layout or undo history")
						}
					default:
						t.Fatal("subscriber missed migration snapshot")
					}
				}
				assertIsolated()
			}
			status, err := manager.Migration(t.Context(), ws, "ack", false)
			if err != nil || !status.Acknowledged {
				t.Fatalf("ack = %+v, error = %v", status, err)
			}
			assertSnapshot(nil, before.Revision, false)
			// Retry reopens the notice even when conversion still fails.
			putDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID),
				[]byte(`{"version":5,"windows":{"broken":{}}}`))
			status, err = manager.Migration(t.Context(), ws, "retry", true)
			if err != nil || status.State != "failed" || status.Acknowledged || status.Error == nil ||
				reflect.DeepEqual(status.Error, before.Migration.Error) {
				t.Fatalf("failed retry = %+v, error = %v", status, err)
			}
			assertSnapshot(&status, before.Revision, false)
			putDaemonState(
				t,
				&f,
				windowManagerLegacyKey(testWindowManagerProfileID),
				daemonLegacySnapshot(t, ws, false),
			)
			status, err = manager.Migration(t.Context(), ws, "retry", true)
			if err != nil || status.State != "migrated" || status.Acknowledged || status.Error != nil {
				t.Fatalf("successful retry = %+v, error = %v", status, err)
			}
			assertSnapshot(&status, before.Revision+1, true)
		},
	)

	t.Run("Should expire only successful migration backups starting with v0.8.0", func(t *testing.T) {
		t.Parallel()
		for _, failed := range []bool{false, true} {
			f := newDaemonWindowManagerFixture(t)
			ws := windowmanager.WorkspaceID(f.workspace.ID)
			raw := daemonLegacySnapshot(t, ws, failed)
			putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
			if _, err := f.repository.Load(t.Context(), ws); err != nil {
				t.Fatal(err)
			}
			superseded := daemonLegacySnapshot(t, ws, true)
			archiveKey := statekeys.SupersededLegacy(testWindowManagerProfileID, superseded)
			putDaemonState(t, &f, archiveKey, superseded)
			for _, release := range []string{"dev", "v0.7.0", "v0.8.0-rc.1"} {
				if err := f.registry.expireMigrationBackups(t.Context(), release); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(getDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID)).Value, raw) {
					t.Fatal("backup expired before v0.8.0")
				}
			}
			if err := f.registry.expireMigrationBackups(t.Context(), "v0.8.0"); err != nil {
				t.Fatal(err)
			}
			_, err := f.engine.Get(
				t.Context(),
				clientstate.WorkspaceID(ws),
				windowManagerStateDomain,
				windowManagerLegacyKey(testWindowManagerProfileID),
			)
			if failed && err != nil || !failed && !errors.Is(err, clientstate.ErrNotFound) {
				t.Fatalf("failed=%t backup retention error=%v", failed, err)
			}
			if !bytes.Equal(getDaemonState(t, &f, archiveKey).Value, superseded) {
				t.Fatal("a later successful migration expired superseded failed input")
			}
		}
	})

	t.Run("Should preserve and atomically migrate v5 exactly once (IT-001)", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		raw := daemonLegacySnapshot(t, ws, false)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		var logs bytes.Buffer
		f.repository.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		got, err := f.repository.Load(t.Context(), ws)
		if err != nil {
			t.Fatal(err)
		}
		if err := windowmanager.ValidateSnapshot(got); err != nil {
			t.Fatal(err)
		}
		original := getDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID))
		if !bytes.Equal(original.Value, raw) || got.Migration == nil || got.Migration.State != "migrated" ||
			got.Migration.Summary.Windows != 1 {
			t.Fatalf("migration=%+v legacy=%s", got.Migration, original.Value)
		}
		stored := getDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID))
		again, err := f.repository.Load(t.Context(), ws)
		if err != nil {
			t.Fatal(err)
		}
		last := getDaemonState(t, &f, stored.Key)
		if !reflect.DeepEqual(got, again) || stored.Rev != last.Rev ||
			strings.Count(logs.String(), "window_manager.snapshot_migrated") != 1 {
			t.Fatalf("second load changed state: logs=%s", logs.String())
		}
	})
	t.Run("Should retain failed input and normal commits across restart (IT-002)", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		raw := daemonLegacySnapshot(t, ws, true)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		assertFailedMigrationSurvivesRestart(t, &f, raw)
	})
	t.Run("Should preserve unparseable bytes and provide a working default (IT-003)", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), []byte(`{"placeholder":true}`))
		closeDaemonWindowManagerEngine(t, f.engine)
		raw := []byte("{broken\noriginal bytes\x00")
		db, err := bolt.Open(f.storePath, 0o600, nil)
		if err != nil {
			t.Fatal(err)
		}
		err = db.Update(func(tx *bolt.Tx) error {
			b := tx.Bucket([]byte("ws:" + f.workspace.ID)).Bucket([]byte(windowManagerStateDomain))
			key := []byte(windowManagerSnapshotKey(testWindowManagerProfileID))
			old := b.Get(key)
			encoded := append(append([]byte{}, old[:25]...), raw...)
			return b.Put(key, encoded)
		})
		closeErr := db.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("corrupt fixture: %v close=%v", err, closeErr)
		}
		restartDaemonWindowManagerFixture(t, &f)
		assertFailedMigrationSurvivesRestart(t, &f, raw)
	})
	t.Run("Should acknowledge retry and fence replacement without deleting backup (IT-004)", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		raw := daemonLegacySnapshot(t, ws, true)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		if _, err := f.repository.Load(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		original := raw
		raw = bytes.ReplaceAll(raw, []byte(`"old"`), []byte(`"re-upgraded"`))
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		if _, err := f.manager.Migration(t.Context(), ws, "", false); err != nil {
			t.Fatal(err)
		}
		status, err := f.manager.Migration(t.Context(), ws, "ack", false)
		if err != nil || !status.Acknowledged || status.State != "failed" {
			t.Fatalf("ack=%+v error=%v", status, err)
		}
		s, err := f.repository.Load(t.Context(), ws)
		if err != nil || s.Migration != nil {
			t.Fatalf("ack notice=%+v error=%v", s.Migration, err)
		}
		status, err = f.manager.Migration(t.Context(), ws, "retry", false)
		if err != nil || status.Acknowledged || status.State != "failed" {
			t.Fatalf("failed retry=%+v error=%v", status, err)
		}
		if !bytes.Equal(getDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID)).Value, raw) {
			t.Fatal("failed retry replaced legacy")
		}
		_, err = f.manager.Execute(
			t.Context(),
			windowmanager.CommandRequest{
				WorkspaceID: ws,
				Payload:     windowmanager.CreateDesktopCommand{DesktopID: "extra", Name: "Extra"},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		before := getDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID))
		_, err = f.manager.Migration(t.Context(), ws, "retry", false)
		if !errors.Is(err, windowmanager.ErrRevisionConflict) {
			t.Fatalf("retry fence=%v", err)
		}
		if !bytes.Equal(getDaemonState(t, &f, before.Key).Value, before.Value) {
			t.Fatal("conflict replaced snapshot")
		}
		// A later converter can repair input that a previous version could not decode.
		valid := bytes.ReplaceAll(daemonLegacySnapshot(t, ws, false), []byte(`"old"`), []byte(`"re-upgraded"`))
		putDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID), valid)
		// A failed converter may have installed a nonzero working revision.
		status.FailureRevision = 1
		if err := f.repository.writeMigrationStatus(t.Context(), ws, status, "retry"); err != nil {
			t.Fatal(err)
		}
		status, err = f.manager.Migration(t.Context(), ws, "retry", true)
		if err != nil || status.State != "migrated" || status.Error != nil ||
			status.SupersededBackups != 1 ||
			status.FailureRevision != 0 {
			t.Fatalf("successful retry=%+v error=%v", status, err)
		}
		if !bytes.Equal(
			getDaemonState(t, &f, statekeys.SupersededLegacy(testWindowManagerProfileID, original)).Value,
			original,
		) {
			t.Fatal("retry or acknowledgement changed the superseded backup")
		}
		s, err = f.repository.Load(t.Context(), ws)
		if err != nil || s.Windows["re-upgraded"].ID != "re-upgraded" || s.Windows["old"].ID != "" || s.Revision != 2 ||
			s.Migration == nil || s.Migration.Error != nil || s.Migration.SupersededBackups != 1 ||
			!bytes.Equal(getDaemonState(t, &f, windowManagerLegacyKey(testWindowManagerProfileID)).Value, valid) {
			t.Fatalf("retry snapshot=%+v error=%v", s, err)
		}
	})
	t.Run("Should list the domain on load only while a migration notice is pending", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		counting := &listCountingClientState{Service: f.engine}
		repository, err := newWindowManagerRepository(counting, testWindowManagerProfileID)
		if err != nil {
			t.Fatal(err)
		}
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), daemonLegacySnapshot(t, ws, false))
		if _, err := repository.Load(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		counting.lists.Store(0)
		pending, err := repository.Load(t.Context(), ws)
		if err != nil || pending.Migration == nil || pending.Migration.State != "migrated" {
			t.Fatalf("pending notice=%+v error=%v", pending.Migration, err)
		}
		if counting.lists.Load() == 0 {
			t.Fatal("pending notice did not count superseded backups")
		}
		explicit, err := f.manager.Migration(t.Context(), ws, "", false)
		if err != nil || explicit.SupersededBackups != pending.Migration.SupersededBackups {
			t.Fatalf("explicit status=%+v load=%+v error=%v", explicit, pending.Migration, err)
		}
		if _, err := f.manager.Migration(t.Context(), ws, "ack", false); err != nil {
			t.Fatal(err)
		}
		counting.lists.Store(0)
		quiet, err := repository.Load(t.Context(), ws)
		if err != nil || quiet.Migration != nil {
			t.Fatalf("acknowledged notice=%+v error=%v", quiet.Migration, err)
		}
		if got := counting.lists.Load(); got != 0 {
			t.Fatalf("load without a pending notice listed the domain %d times", got)
		}
	})
	t.Run("Should refuse future state without modifying bytes (IT-005)", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		raw := []byte(`{"version":7,"unknown":"future"}`)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		_, err := f.repository.Load(t.Context(), windowmanager.WorkspaceID(f.workspace.ID))
		ahead, ok := errors.AsType[*windowmanager.SnapshotVersionError](err)
		if !errors.Is(err, windowmanager.ErrUnavailable) || !ok || ahead.Diagnostic().Path != "version" {
			t.Fatalf("future=%v", err)
		}
		if !bytes.Equal(raw, getDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID)).Value) {
			t.Fatal("future bytes changed")
		}
	})
	t.Run("Should set aside a different User backup during legacy layout import", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		target := clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID)
		original := daemonLegacySnapshot(t, windowmanager.UserDesktopWorkspaceID, true)
		failed, err := json.Marshal(windowmanager.MigrationStatus{State: windowManagerMigrationFailed})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.engine.Apply(ctx, target, windowManagerStateDomain, []clientstate.Op{
			{Kind: clientstate.OpPut, Key: windowManagerLegacyKey(testWindowManagerProfileID), Value: original},
			{Kind: clientstate.OpPut, Key: windowManagerMigrationKey(testWindowManagerProfileID), Value: failed},
		}, clientstate.ApplyOptions{}); err != nil {
			t.Fatal(err)
		}
		raw := daemonLegacySnapshot(t, ws, false)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), raw)
		if err := migrateUserScopeLayouts(ctx, f.engine, f.workspace.ID, discardLogger()); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{statekeys.SupersededLegacy(testWindowManagerProfileID, original), windowManagerLegacyKey(testWindowManagerProfileID)} {
			entry, err := f.engine.Get(ctx, target, windowManagerStateDomain, key)
			want := raw
			if statekeys.IsSupersededLegacy(key) {
				want = original
			}
			if err != nil || !bytes.Equal(entry.Value, want) {
				t.Fatalf("User backup %s=%s error=%v", key, entry.Value, err)
			}
		}
		disposition := statekeys.SupersededLegacyDisposition(
			statekeys.SupersededLegacy(testWindowManagerProfileID, original))
		record, err := f.engine.Get(ctx, target, windowManagerStateDomain, disposition)
		if err != nil || !bytes.Equal(record.Value, []byte(`{"state":"failed"}`)) {
			t.Fatalf("User backup disposition=%s error=%v", record.Value, err)
		}
		status, err := f.repository.Migration(ctx, windowmanager.UserDesktopWorkspaceID, "", false)
		if err != nil || status.State != windowManagerMigrationMigrated || status.Error != nil ||
			status.SupersededBackups != 1 {
			t.Fatalf("User import status=%+v error=%v", status, err)
		}
	})

	t.Run("Should purge all migration keys and move only converted snapshots to User (IT-006)", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ws := windowmanager.WorkspaceID(f.workspace.ID)
		raw := daemonLegacySnapshot(t, ws, false)
		for _, key := range []string{windowManagerSnapshotKey(testWindowManagerProfileID), windowManagerLegacyKey(testWindowManagerProfileID), windowManagerMigrationKey(testWindowManagerProfileID)} {
			putDaemonState(t, &f, key, raw)
		}
		if err := migrateUserScopeLayouts(t.Context(), f.engine, f.workspace.ID, discardLogger()); err != nil {
			t.Fatal(err)
		}
		moved, err := f.engine.List(
			t.Context(),
			clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID),
			windowManagerStateDomain,
		)
		if err != nil || len(moved) != 3 {
			t.Fatalf("User=%+v error=%v", moved, err)
		}
		target := clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID)
		stored, err := f.engine.Get(t.Context(), target, windowManagerStateDomain,
			windowManagerSnapshotKey(testWindowManagerProfileID))
		if err != nil {
			t.Fatal(err)
		}
		s, _, err := windowmanager.DecodeSnapshot(stored.Value)
		if err != nil || s.WorkspaceID != windowmanager.UserDesktopWorkspaceID || s.Windows["old"].ID != "old" {
			t.Fatalf("moved=%+v error=%v", s, err)
		}
		status, err := f.repository.Migration(t.Context(), windowmanager.UserDesktopWorkspaceID, "", false)
		if err != nil || status.State != "migrated" || status.Acknowledged || status.FromVersion != 5 ||
			status.Summary == nil || status.Summary.Windows != 1 {
			t.Fatalf("User migration notice=%+v error=%v", status, err)
		}
		backup, err := f.engine.Get(t.Context(), target, windowManagerStateDomain,
			windowManagerLegacyKey(testWindowManagerProfileID))
		if err != nil || !bytes.Equal(backup.Value, raw) {
			t.Fatalf("User backup=%s error=%v", backup.Value, err)
		}
		putDaemonState(t, &f, statekeys.SupersededLegacy(testWindowManagerProfileID, raw), raw)
		putDaemonState(t, &f, statekeys.SupersededLegacyDisposition(
			statekeys.SupersededLegacy(testWindowManagerProfileID, raw)), []byte(`{"state":"failed"}`))
		if err := f.repository.DeleteWorkspace(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		assertDaemonMigrationKeysAbsent(t, &f, clientstate.WorkspaceID(ws))
		// An archive without the other three keys still belongs to the deleted profile.
		putDaemonState(t, &f, statekeys.SupersededLegacy(testWindowManagerProfileID, raw), raw)
		putDaemonState(t, &f, statekeys.SupersededLegacyDisposition(
			statekeys.SupersededLegacy(testWindowManagerProfileID, raw)), []byte(`{"state":"failed"}`))
		if err := f.registry.PurgeDesktopPartitions(t.Context(), testWindowManagerProfileID); err != nil {
			t.Fatal(err)
		}
		assertDaemonMigrationKeysAbsent(t, &f, clientstate.WorkspaceID(ws))
		assertDaemonMigrationKeysAbsent(t, &f, clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID))
	})
}

func daemonLegacySnapshot(t *testing.T, ws windowmanager.WorkspaceID, orphan bool) []byte {
	t.Helper()
	s := windowmanager.SnapshotV5{
		Version:     5,
		WorkspaceID: ws,
		Windows: map[windowmanager.WindowID]windowmanager.WindowV5{
			"old": {
				ID:        "old",
				App:       "settings",
				DesktopID: "desktop-default",
				Route:     windowmanager.RouteIntent{Pathname: "/settings", Search: windowmanager.RouteSearch{}},
				NavStack:  []windowmanager.RouteIntent{},
			},
		},
		Desktops: []windowmanager.DesktopV5{
			{ID: "desktop-default", Name: "Primary", Floating: []windowmanager.WindowID{"old"}},
		},
	}
	if orphan {
		s.Desktops[0].Floating = nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func putDaemonState(t *testing.T, f *daemonWindowManagerFixture, key string, raw []byte) {
	t.Helper()
	_, err := f.engine.Apply(
		t.Context(),
		clientstate.WorkspaceID(f.workspace.ID),
		windowManagerStateDomain,
		[]clientstate.Op{{Kind: clientstate.OpPut, Key: key, Value: raw}},
		clientstate.ApplyOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
}
func getDaemonState(t *testing.T, f *daemonWindowManagerFixture, key string) clientstate.Entry {
	t.Helper()
	entry, err := f.engine.Get(t.Context(), clientstate.WorkspaceID(f.workspace.ID), windowManagerStateDomain, key)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}
func assertDaemonMigrationKeysAbsent(t *testing.T, f *daemonWindowManagerFixture, ws clientstate.WorkspaceID) {
	t.Helper()
	entries, err := f.engine.List(t.Context(), ws, windowManagerStateDomain)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if owner, ok := statekeys.Profile(entry.Key); ok && owner == testWindowManagerProfileID {
			t.Fatalf("partition key %s remains", entry.Key)
		}
	}
}
func restartDaemonWindowManagerFixture(t *testing.T, f *daemonWindowManagerFixture) {
	t.Helper()
	if err := f.manager.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.engine.Close(); err != nil {
		t.Fatal(err)
	}
	engine, err := clientstate.Open(
		t.Context(),
		f.storePath,
		f.storeResolver,
		clientstate.Limits{
			MaxValueBytes:       windowManagerMaxSnapshotBytes,
			MaxKeysPerWorkspace: clientstate.DefaultLimits().MaxKeysPerWorkspace,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	f.engine = engine
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	repository, err := newWindowManagerRepository(engine, testWindowManagerProfileID)
	if err != nil {
		t.Fatal(err)
	}
	f.repository = repository
	manager, err := windowmanager.NewService(
		repository,
		windowManagerWorkspaceAuthorizer{resolver: f.storeResolver},
		nil,
		windowmanager.DefaultConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}
	f.manager = manager
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
	})
}
func assertFailedMigrationSurvivesRestart(t *testing.T, f *daemonWindowManagerFixture, raw []byte) {
	t.Helper()
	ws := windowmanager.WorkspaceID(f.workspace.ID)
	s, err := f.repository.Load(t.Context(), ws)
	if err != nil {
		t.Fatal(err)
	}
	if err := windowmanager.ValidateSnapshot(s); err != nil {
		t.Fatal(err)
	}
	if s.Migration == nil || s.Migration.State != "failed" || s.Migration.Error == nil {
		t.Fatalf("failure=%+v", s.Migration)
	}
	_, err = f.manager.Execute(
		t.Context(),
		windowmanager.CommandRequest{
			WorkspaceID:      ws,
			ExpectedRevision: s.Revision,
			Payload: windowmanager.OpenWindowCommand{
				Window: windowmanager.WindowSpec{
					ID:    "new",
					App:   "settings",
					Route: windowmanager.RouteIntent{Pathname: "/settings", Search: windowmanager.RouteSearch{}},
				},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	restartDaemonWindowManagerFixture(t, f)
	s, err = f.repository.Load(t.Context(), ws)
	if err != nil || s.Windows["new"].ID != "new" ||
		!bytes.Equal(getDaemonState(t, f, windowManagerLegacyKey(testWindowManagerProfileID)).Value, raw) {
		t.Fatalf("restart=%+v error=%v", s, err)
	}
}

// unreadableWorkspaceClientState models one workspace with a damaged entry.
type unreadableWorkspaceClientState struct {
	*clientstate.Engine
	workspace clientstate.WorkspaceID
}

func (s unreadableWorkspaceClientState) List(
	ctx context.Context,
	ws clientstate.WorkspaceID,
	domain string,
) ([]clientstate.Entry, error) {
	if ws == s.workspace {
		return nil, errors.New("corrupt envelope")
	}
	return s.Engine.List(ctx, ws, domain)
}

// listCountingClientState counts whole-domain listings through the client-state boundary.
type listCountingClientState struct {
	clientstate.Service
	lists atomic.Int64
}

func (s *listCountingClientState) List(
	ctx context.Context,
	ws clientstate.WorkspaceID,
	domain string,
) ([]clientstate.Entry, error) {
	s.lists.Add(1)
	return s.Service.List(ctx, ws, domain)
}
