package windowmanager

import (
	"bytes"
	"testing"
)

func TestReconcileBrowserWindows(t *testing.T) {
	t.Parallel()

	t.Run("Should remove only static view pins on the global desktop", func(t *testing.T) {
		t.Parallel()
		s := validThreeWindowSnapshot()
		s.WorkspaceID = GlobalDesktopWorkspaceID
		bound := func(path string) RouteIntent {
			return RouteIntent{
				Pathname: path,
				Search:   RouteSearch{"workspace": []byte("\"@user\""), "computer": []byte("\"local\"")},
			}
		}
		w := s.Windows["w1"]
		w.App, w.Route = BrowserAppID, bound("/browser")
		w.NavStack = []RouteIntent{bound("/browser/journal"), bound("/browser/brw_a")}
		s.Windows["w1"] = w
		keep := func(RouteIntent, string) bool { return true }
		got, changed := ReconcileBrowserWindows(s, keep)
		view := got.Windows["w1"]
		if !changed || view.Route.Search["workspace"] != nil || view.NavStack[0].Search["workspace"] != nil ||
			view.Route.Search["computer"] == nil || view.NavStack[1].Search["workspace"] == nil || w.Route.Search["workspace"] == nil {
			t.Fatalf("unexpected route bindings: %+v", view)
		}
		if _, changed := ReconcileBrowserWindows(got, keep); changed {
			t.Fatal("second reconciliation changed the snapshot")
		}
	})

	for _, path := range []string{"/browser", "/browser/journal"} {
		t.Run("Should preserve "+path+" and its adjacent split after the last tab closes [UT-043]", func(t *testing.T) {
			t.Parallel()
			s := retainedReferenceSnapshot()
			dead := s.Windows["w1"]
			dead.App, dead.Route, dead.InstanceKey = BrowserAppID, testRoute("/browser/brw_dead"), new("brw_dead")
			s.Windows["w1"] = dead
			view := s.Windows["w2"]
			view.App, view.Route, view.InstanceKey = BrowserAppID, testRoute(path), new("brw_dead")
			view.NavStack = []RouteIntent{testRoute("/browser/brw_ephemeral"), testRoute("/browser/journal")}
			s.Windows["w2"] = view
			closed := &s.ClosedEntries[0].Windows[0]
			closed.App, closed.Route = BrowserAppID, testRoute("/browser/brw_reaped")
			s.History = History{
				Undo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
				Redo: []HistoryEntry{{Before: snapshotState(s), After: snapshotState(s)}},
			}
			before := encodeFixture(t, s)
			none := func(_ RouteIntent, id string) bool {
				if id != "brw_dead" && id != "brw_ephemeral" && id != "brw_reaped" {
					t.Errorf("unexpected tab lookup %q", id)
				}
				return false
			}
			got, changed := ReconcileBrowserWindows(s, none)
			if !changed || !bytes.Equal(before, encodeFixture(t, s)) {
				t.Fatal("reconciliation must update only the returned snapshot")
			}
			requireValidSnapshot(t, got)
			for _, state := range []State{
				snapshotState(got), got.History.Undo[0].Before, got.History.Undo[0].After,
				got.History.Redo[0].Before, got.History.Redo[0].After,
			} {
				root := state.Desktops[0].Tabs[0].Root
				if len(state.Windows) != 2 || len(state.ClosedEntries) != 0 || state.Windows["w3"].App != "Three" ||
					root.Kind != NodeKindSplit || len(root.Children) != 2 || valueOrZero(root.Axis) != AxisVertical {
					t.Fatalf("unexpected retained topology = %+v", state)
				}
				view := state.Windows["w2"]
				if view.Route.Pathname != path || view.InstanceKey != nil || len(view.NavStack) != 1 ||
					view.NavStack[0].Pathname != "/browser/journal" {
					t.Fatalf("retained browser view = %+v", view)
				}
			}
			if _, changed := ReconcileBrowserWindows(got, none); changed {
				t.Fatal("second reconciliation changed the snapshot")
			}
		})
	}

	t.Run("Should retain a dormant tab and reject malformed tab paths without a lookup", func(t *testing.T) {
		t.Parallel()
		s := validThreeWindowSnapshot()
		for id, path := range map[WindowID]string{
			"w1": "/browser/brw_a12", "w2": "/browser/brw_a12/child", "w3": "/browser/brw_A12",
		} {
			w := s.Windows[id]
			w.App, w.Route = BrowserAppID, testRoute(path)
			s.Windows[id] = w
		}
		got, changed := ReconcileBrowserWindows(s, func(_ RouteIntent, id string) bool {
			if id != "brw_a12" {
				t.Errorf("unexpected tab lookup %q", id)
			}
			return true
		})
		if !changed || len(got.Windows) != 1 || got.Windows["w1"].Route.Pathname != "/browser/brw_a12" {
			t.Fatalf("retained tabs = %+v", got.Windows)
		}
		requireValidSnapshot(t, got)
	})
}
