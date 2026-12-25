package windowmanager

// Suite: window-manager lifecycle reducers
// Invariant: desktop and window lifecycle commands preserve every unaffected member and restore deterministic structure.
// Boundary IN: desktop/window/layout reducers plus client-view coordinator.
// Boundary OUT: pointer gesture interpretation and transport payload parsing.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWindowTabNavigationV3(t *testing.T) {
	t.Run(
		"Should cap navigation at the effective limit while retaining newest ancestors",
		func(t *testing.T) {
			t.Parallel()
			config := DefaultConfig()
			config.NavStackLimit = 2
			environment := newTestEnvironment(t, config, "workspace-a")
			openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
			for _, path := range []string{"/one", "/two", "/three"} {
				executeTestCommand(
					t,
					environment.manager,
					"workspace-a",
					nil,
					NavigateWindowCommand{WindowID: "w1", Route: testRoute(path), Mode: NavigatePush},
				)
			}
			window := mustSnapshot(t, environment.manager, "workspace-a").Windows["w1"]
			if len(window.NavStack) != 2 || window.NavStack[0].Pathname != "/one" ||
				window.NavStack[1].Pathname != "/two" {
				t.Fatalf("capped navigation = %+v", window)
			}
		},
	)

	t.Run("Should apply a lowered closed-entry limit only on the next close", func(t *testing.T) {
		t.Parallel()
		config := DefaultConfig()
		config.ClosedEntryLimit = 2
		environment := newTestEnvironment(t, config, "workspace-a")
		for _, windowID := range []WindowID{"w1", "w2"} {
			openTestWindow(t, environment.manager, "workspace-a", nil, windowID, "desktop-default")
			executeTestCommand(t, environment.manager, "workspace-a", nil, CloseWindowCommand{WindowID: windowID})
		}
		if got := len(mustSnapshot(t, environment.manager, "workspace-a").ClosedEntries); got != 2 {
			t.Fatalf("closed entries before lowering = %d", got)
		}
		config.ClosedEntryLimit = 1
		if err := environment.manager.UpdateDefaults(config); err != nil {
			t.Fatalf("UpdateDefaults() error = %v", err)
		}
		if got := len(mustSnapshot(t, environment.manager, "workspace-a").ClosedEntries); got != 2 {
			t.Fatalf("closed entries changed retroactively = %d", got)
		}
		openTestWindow(t, environment.manager, "workspace-a", nil, "w3", "desktop-default")
		executeTestCommand(t, environment.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "w3"})
		if got := len(mustSnapshot(t, environment.manager, "workspace-a").ClosedEntries); got != 1 {
			t.Fatalf("closed entries after next close = %d", got)
		}
	})

	t.Run("Should push the prior route and pop it back", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
		pushed := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{WindowID: "w1", Route: testRoute("/child"), Mode: NavigatePush},
		)
		if pushed.Snapshot.Windows["w1"].Route.Pathname != "/child" ||
			len(pushed.Snapshot.Windows["w1"].NavStack) != 1 {
			t.Fatalf("pushed window = %+v", pushed.Snapshot.Windows["w1"])
		}
		popped := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{WindowID: "w1", Mode: NavigatePop},
		)
		if popped.Snapshot.Windows["w1"].Route.Pathname != "/test" || len(popped.Snapshot.Windows["w1"].NavStack) != 0 {
			t.Fatalf("popped window = %+v", popped.Snapshot.Windows["w1"])
		}
	})

	t.Run("Should treat pop at the root as a successful no-op", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
		before := mustSnapshot(t, environment.manager, "workspace-a")
		result := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{WindowID: "w1", Mode: NavigatePop},
		)
		if result.Applied || result.Snapshot.Revision != before.Revision {
			t.Fatalf("root pop = %+v", result)
		}
	})

	t.Run("Should preserve navigation while dragging a tab out and collapsing two to one", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		for _, windowID := range []WindowID{"w1", "w2"} {
			openTestWindow(t, environment.manager, "workspace-a", nil, windowID, "desktop-default")
		}
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			ArrangeLayoutCommand{
				DesktopID:   "desktop-default",
				WindowIDs:   []WindowID{"w1", "w2"},
				Arrangement: ArrangementHorizontal,
				Frame:       fullRect(),
				GroupID:     "group",
			},
		)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{WindowID: "w1", Route: testRoute("/child"), Mode: NavigatePush},
		)
		result := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			MoveWindowCommand{WindowID: "w1", DestinationDesktopID: "desktop-default", Placement: DropTab},
		)
		root := result.Snapshot.Desktops[0].Tabs[0].Root
		if root.Kind != NodeKindLeaf || valueOrZero(root.WindowID) != "w2" ||
			len(result.Snapshot.Windows["w1"].NavStack) != 1 {
			t.Fatalf("drag-out result = %+v", result.Snapshot)
		}
	})
}

func mustSnapshot(t *testing.T, manager *Manager, workspaceID WorkspaceID) Snapshot {
	t.Helper()
	snapshot, err := manager.Snapshot(t.Context(), workspaceID)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	return snapshot
}

func TestWindowNavigation(t *testing.T) {
	t.Run(
		"Should persist one canonical route event without history and project explicit client focus",
		func(t *testing.T) {
			t.Parallel()
			var observed atomic.Int64
			environment := newTestEnvironmentWithOptions(
				t,
				DefaultConfig(),
				[]WorkspaceID{"workspace-a"},
				WithEventObserver(func(_ context.Context, _ Event) { observed.Add(1) }),
			)
			executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
			)
			opened := openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "d2")
			clientID := ClientID("client-a")
			registerTestClient(t, environment.manager, "workspace-a", clientID)
			registerTestClient(t, environment.manager, "workspace-a", "client-b")
			observed.Store(0)
			subscription, err := environment.manager.Subscribe(
				t.Context(),
				SubscriptionRequest{
					WorkspaceID:   "workspace-a",
					AfterRevision: opened.Snapshot.Revision,
					ClientID:      &clientID,
				},
			)
			if err != nil {
				t.Fatalf("Subscribe() error = %v", err)
			}
			subscription = trackSubscription(t, subscription)
			route := RouteIntent{
				Pathname: "/settings",
				Search: RouteSearch{
					"filter": json.RawMessage(` { "z": 1.0, "a": [true, null] } `),
				},
			}
			preview, err := environment.manager.Preview(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: opened.Snapshot.Revision,
					ClientID:         &clientID,
					Payload:          NavigateWindowCommand{WindowID: "w1", Route: route},
				},
			)
			if err != nil || !preview.Changed || preview.Client == nil ||
				preview.Client.ActiveDesktopID != "d2" ||
				valueOrZero(preview.Client.FocusedWindowID) != "w1" ||
				string(preview.Snapshot.Windows["w1"].Route.Search["filter"]) != `{"a":[true,null],"z":1}` {
				t.Fatalf("Preview(window.navigate) = %+v, error = %v", preview, err)
			}
			clients, err := environment.manager.Clients(t.Context(), "workspace-a")
			if err != nil || clients[0].ActiveDesktopID != "desktop-default" {
				t.Fatalf("Clients(after preview) = %+v, error = %v", clients, err)
			}

			historyBefore := cloneHistory(opened.Snapshot.History)
			commitsBefore := len(environment.repository.Commits("workspace-a"))
			navigated := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				&clientID,
				NavigateWindowCommand{WindowID: "w1", Route: route},
			)
			if !navigated.Applied || navigated.Snapshot.Revision != opened.Snapshot.Revision+1 ||
				navigated.Client == nil || navigated.Client.ActiveDesktopID != "d2" ||
				valueOrZero(navigated.Client.FocusedWindowID) != "w1" ||
				len(navigated.Snapshot.History.Undo) != len(historyBefore.Undo) ||
				len(navigated.Snapshot.History.Redo) != len(historyBefore.Redo) ||
				len(environment.repository.Commits("workspace-a")) != commitsBefore+1 {
				t.Fatalf("Execute(window.navigate) = %+v", navigated)
			}
			eventUpdate := <-subscription.Updates()
			if eventUpdate.Event == nil ||
				eventUpdate.Event.CommandID != CommandWindowNavigate ||
				eventUpdate.Event.Revision != navigated.Snapshot.Revision ||
				len(eventUpdate.Event.Changes.WindowIDs) != 1 ||
				eventUpdate.Event.Changes.WindowIDs[0] != "w1" {
				t.Fatalf("navigation event update = %+v", eventUpdate)
			}
			clientUpdate := <-subscription.Updates()
			if clientUpdate.Client == nil || clientUpdate.Event != nil ||
				clientUpdate.Client.ClientID != clientID ||
				clientUpdate.Client.ActiveDesktopID != "d2" ||
				valueOrZero(clientUpdate.Client.FocusedWindowID) != "w1" ||
				clientUpdate.Client.PresentationRevision != 2 {
				t.Fatalf("navigation client update = %+v", clientUpdate)
			}
			if observed.Load() != 0 {
				t.Fatalf("navigation observer calls = %d, want 0", observed.Load())
			}
			loaded, err := environment.repository.Load(t.Context(), "workspace-a")
			if err != nil || loaded.Windows["w1"].Route.Pathname != "/settings" {
				t.Fatalf("Repository.Load() route = %+v, error = %v", loaded.Windows["w1"].Route, err)
			}

			nextRoute := RouteIntent{Pathname: "/settings/advanced", Search: RouteSearch{}}
			withoutClient := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				NavigateWindowCommand{WindowID: "w1", Route: nextRoute},
			)
			<-subscription.Updates()
			clients, err = environment.manager.Clients(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("Clients(after clientless navigate) error = %v", err)
			}
			for _, client := range clients {
				if client.ClientID == "client-b" &&
					(client.ActiveDesktopID != "desktop-default" || client.FocusedWindowID != nil) {
					t.Fatalf("clientless navigation changed client-b = %+v", client)
				}
			}
			noOp := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				NavigateWindowCommand{WindowID: "w1", Route: nextRoute},
			)
			if noOp.Applied || noOp.Snapshot.Revision != withoutClient.Snapshot.Revision ||
				len(environment.repository.Commits("workspace-a")) != commitsBefore+2 {
				t.Fatalf("equal navigation = %+v", noOp)
			}
			select {
			case unexpected := <-subscription.Updates():
				t.Fatalf("equal navigation published event = %+v", unexpected)
			default:
			}
		},
	)

	t.Run("Should retarget the window instance on replace navigation and reset the nav stack", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{WindowID: "w1", Route: testRoute("/sessions/sess-a"), Mode: NavigatePush},
		)

		targetKey := "sess-b"
		retargeted := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{
				WindowID:    "w1",
				Route:       testRoute("/sessions/sess-b"),
				InstanceKey: &targetKey,
				Mode:        NavigateReplace,
			},
		)
		window := retargeted.Snapshot.Windows["w1"]
		if !retargeted.Applied ||
			window.InstanceKey == nil || *window.InstanceKey != targetKey ||
			window.Route.Pathname != "/sessions/sess-b" ||
			len(window.NavStack) != 0 {
			t.Fatalf("Execute(retarget) window = %+v applied=%v, want re-keyed window with empty nav stack",
				window, retargeted.Applied)
		}

		sameRouteKey := "sess-c"
		rekeyedOnly := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{
				WindowID:    "w1",
				Route:       testRoute("/sessions/sess-b"),
				InstanceKey: &sameRouteKey,
				Mode:        NavigateReplace,
			},
		)
		window = rekeyedOnly.Snapshot.Windows["w1"]
		if !rekeyedOnly.Applied || window.InstanceKey == nil || *window.InstanceKey != sameRouteKey {
			t.Fatalf("Execute(same-route retarget) window = %+v applied=%v, want instance key change applied",
				window, rekeyedOnly.Applied)
		}

		emptyKey := ""
		cleared := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{
				WindowID:    "w1",
				Route:       testRoute(sessionEmptyRoutePath),
				InstanceKey: &emptyKey,
				Mode:        NavigateReplace,
			},
		)
		window = cleared.Snapshot.Windows["w1"]
		if !cleared.Applied || window.InstanceKey != nil || window.Route.Pathname != sessionEmptyRoutePath {
			t.Fatalf("Execute(empty-key retarget) window = %+v applied=%v, want cleared instance key",
				window, cleared.Applied)
		}

		snapshot, err := environment.manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Snapshot() error = %v", err)
		}
		pushKey := "sess-d"
		_, err = environment.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				CommandID:        CommandWindowNavigate,
				ExpectedRevision: snapshot.Revision,
				Payload: NavigateWindowCommand{
					WindowID:    "w1",
					Route:       testRoute("/sessions/sess-d"),
					InstanceKey: &pushKey,
					Mode:        NavigatePush,
				},
			},
		)
		if !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("Execute(push retarget) error = %v, want %v", err, ErrInvalidCommand)
		}

		popKey := "sess-e"
		_, err = environment.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				CommandID:        CommandWindowNavigate,
				ExpectedRevision: snapshot.Revision,
				Payload: NavigateWindowCommand{
					WindowID:    "w1",
					InstanceKey: &popKey,
					Mode:        NavigatePop,
				},
			},
		)
		if !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("Execute(pop retarget) error = %v, want %v", err, ErrInvalidCommand)
		}
	})
}

func TestRouteIntentValidation(t *testing.T) {
	tests := []struct {
		name      string
		route     RouteIntent
		wantError string
	}{
		{
			name:      "Should reject an empty pathname",
			route:     RouteIntent{Search: RouteSearch{}},
			wantError: "route pathname must be a non-empty absolute path",
		},
		{
			name:      "Should reject a relative pathname",
			route:     RouteIntent{Pathname: "settings", Search: RouteSearch{}},
			wantError: "route pathname must be application-internal and absolute",
		},
		{
			name:      "Should reject an external pathname",
			route:     RouteIntent{Pathname: "//example.com", Search: RouteSearch{}},
			wantError: "route pathname must be application-internal and absolute",
		},
		{
			name:      "Should reject a pathname query",
			route:     RouteIntent{Pathname: "/settings?q=1", Search: RouteSearch{}},
			wantError: "route pathname must not contain search or fragment data",
		},
		{
			name:      "Should reject a pathname fragment",
			route:     RouteIntent{Pathname: "/settings#panel", Search: RouteSearch{}},
			wantError: "route pathname must not contain search or fragment data",
		},
		{
			name:      "Should reject a non-object search",
			route:     RouteIntent{Pathname: "/settings"},
			wantError: "route search must be a JSON object",
		},
		{
			name: "Should reject malformed search values",
			route: RouteIntent{
				Pathname: "/settings",
				Search:   RouteSearch{"filter": json.RawMessage(`{"missing":`)},
			},
			wantError: "route search key \"filter\": decode JSON value:",
		},
		{
			name: "Should reject non-finite search values",
			route: RouteIntent{
				Pathname: "/settings",
				Search:   RouteSearch{"ratio": json.RawMessage(`NaN`)},
			},
			wantError: "route search key \"ratio\": decode JSON value:",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := CanonicalRouteIntent(test.route)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("CanonicalRouteIntent(%+v) error = %v, want %q", test.route, err, test.wantError)
			}
		})
	}

	t.Run("Should reject array and scalar search payloads at the JSON boundary", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{
			`{"pathname":"/settings","search":[]}`,
			`{"pathname":"/settings","search":"query"}`,
		} {
			var route RouteIntent
			err := json.Unmarshal([]byte(raw), &route)
			typeError, typeErrorMatched := errors.AsType[*json.UnmarshalTypeError](err)
			if !typeErrorMatched || typeError.Field != "search" {
				t.Fatalf("json.Unmarshal(%s) error = %T %v, want search UnmarshalTypeError", raw, err, err)
			}
		}
	})
}

func TestWorkspaceBindingRetirement(t *testing.T) {
	t.Run(
		"Should retire bound windows and prevent navigation history and reopen from restoring them",
		func(t *testing.T) {
			t.Parallel()
			env := newTestEnvironment(t, DefaultConfig(), "workspace-a")
			opened := openTestWindow(t, env.manager, "workspace-a", nil, "bound", "desktop-default")
			route := testRoute("/loops/runs/run-one")
			route.Search["workspace"] = json.RawMessage(`"workspace-b"`)
			executeTestCommand(
				t,
				env.manager,
				"workspace-a",
				nil,
				NavigateWindowCommand{WindowID: "bound", Route: route},
			)
			openTestWindow(t, env.manager, "workspace-a", nil, "closed", "desktop-default")
			executeTestCommand(
				t,
				env.manager,
				"workspace-a",
				nil,
				NavigateWindowCommand{WindowID: "closed", Route: route},
			)
			executeTestCommand(t, env.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "closed"})
			before := mustSnapshot(t, env.manager, "workspace-a")
			sub, err := env.manager.Subscribe(
				t.Context(),
				SubscriptionRequest{WorkspaceID: "workspace-a", AfterRevision: before.Revision},
			)
			if err != nil {
				t.Fatal(err)
			}
			sub = trackSubscription(t, sub)
			if err := env.manager.ReconcileUnregisteredWorkspace(
				t.Context(),
				"workspace-a",
				"workspace-b",
			); err != nil {
				t.Fatal(err)
			}
			snapshot, err := env.manager.Snapshot(t.Context(), "workspace-a")
			if err != nil {
				t.Fatal(err)
			}
			update := <-sub.Updates()
			if update.Event == nil || update.Event.CommandID != CommandWindowNavigate {
				t.Fatalf("event = %#v", update)
			}
			if len(snapshot.ClosedEntries) != 0 {
				t.Fatalf("retained closed entries = %#v", snapshot.ClosedEntries)
			}
			for _, retained := range snapshot.Windows {
				if windowReferencesWorkspace(retained, "workspace-b") {
					t.Fatalf("retained binding = %#v", retained)
				}
			}
			window := snapshot.Windows["bound"]
			if window.Route.Pathname != "/loops" || len(window.Route.Search) != 0 || len(snapshot.History.Undo) != 0 ||
				len(snapshot.History.Redo) != 0 {
				t.Fatalf("retirement = %#v (opened revision %d)", snapshot, opened.Snapshot.Revision)
			}
		},
	)
}

// Invariant: terminal retirement repairs client presentation without reversible close history.

// TestTabsAndSplits owns tab lifecycle invariants at the semantic-command layer.
func TestTabsAndSplits(t *testing.T) {
	t.Run("Should open beside caller active tab (UT-001)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		client := ClientID("caller")
		registerTestClient(t, e.manager, "workspace-a", client)
		executeTestCommand(t, e.manager, "workspace-a", &client, ActivateTabCommand{WindowID: "a"})
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			&client,
			OpenWindowCommand{Window: WindowSpec{App: "Test", Route: testRoute("/new")}},
		)
		ids := r.Snapshot.Desktops[0].Tabs
		if len(ids) != 4 || valueOrZero(ids[0].Root.WindowID) != "a" || valueOrZero(ids[2].Root.WindowID) != "b" ||
			r.Client == nil ||
			r.Client.ActiveTab["desktop-default"] != ids[1].ID ||
			valueOrZero(r.Client.FocusedWindowID) != valueOrZero(ids[1].Root.WindowID) {
			t.Fatalf("open=%+v", r)
		}
	})
	t.Run("Should explicit and policy split (UT-002)", func(t *testing.T) {
		t.Parallel()
		for _, explicit := range []bool{false, true} {
			config := besideFocusConfig()
			if explicit {
				config = DefaultConfig()
			}
			e := newTestEnvironment(t, config, "workspace-a")
			openTestWindow(t, e.manager, "workspace-a", nil, "first", "desktop-default")
			client := ClientID("caller")
			registerTestClient(t, e.manager, "workspace-a", client)
			r := executeTestCommand(
				t,
				e.manager,
				"workspace-a",
				&client,
				OpenWindowCommand{
					Window: WindowSpec{ID: "a", App: "Test", Route: testRoute("/new"), InsertTiled: explicit},
				},
			)
			root := tabFor(t, r.Snapshot, "a").Root
			if valueOrZero(root.Axis) != AxisHorizontal || valueOrZero(root.Children[1].WindowID) != "a" ||
				!slices.Equal(root.Weights, []float64{.5, .5}) {
				t.Fatalf("split open=%+v", root)
			}
		}
	})
	for _, tc := range []struct {
		name  string
		edge  DropPlacement
		axis  Axis
		index int
	}{
		{name: "Should place a tiled open right of its anchor by default", edge: "", axis: AxisHorizontal, index: 1},
		{name: "Should place a tiled open right of its anchor", edge: DropRight, axis: AxisHorizontal, index: 1},
		{name: "Should place a tiled open left of its anchor", edge: DropLeft, axis: AxisHorizontal, index: 0},
		{name: "Should place a tiled open below its anchor", edge: DropBottom, axis: AxisVertical, index: 1},
		{name: "Should place a tiled open above its anchor", edge: DropTop, axis: AxisVertical, index: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
			openTestWindow(t, e.manager, "workspace-a", nil, "first", "desktop-default")
			client := ClientID("caller")
			registerTestClient(t, e.manager, "workspace-a", client)
			r := executeTestCommand(t, e.manager, "workspace-a", &client, OpenWindowCommand{Window: WindowSpec{
				ID: "a", App: "Test", Route: testRoute("/new"), InsertTiled: true, InsertEdge: tc.edge,
			}})
			root := tabFor(t, r.Snapshot, "a").Root
			if valueOrZero(root.Axis) != tc.axis || len(root.Children) != 2 ||
				valueOrZero(root.Children[tc.index].WindowID) != "a" {
				t.Fatalf("edge %q open=%+v", tc.edge, root)
			}
		})
	}
	t.Run("Should move focus within a stacked column instead of to a full-height neighbor", func(t *testing.T) {
		t.Parallel()
		// Split right, then split down on the right: "first" spans the height beside "top" over "bottom".
		e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		openTestWindow(t, e.manager, "workspace-a", nil, "first", "desktop-default")
		client := ClientID("caller")
		registerTestClient(t, e.manager, "workspace-a", client)
		executeTestCommand(t, e.manager, "workspace-a", &client, OpenWindowCommand{Window: WindowSpec{
			ID: "top", App: "Test", Route: testRoute("/top"), InsertTiled: true,
		}})
		r := executeTestCommand(t, e.manager, "workspace-a", &client, OpenWindowCommand{Window: WindowSpec{
			ID: "bottom", App: "Test", Route: testRoute("/bottom"), InsertTiled: true, InsertEdge: DropBottom,
		}})
		for _, tc := range []struct {
			name      string
			from      WindowID
			direction FocusDirection
			want      WindowID
		}{
			{name: "Should move down to the lower pane", from: "top", direction: FocusDown, want: "bottom"},
			{name: "Should move up to the upper pane", from: "bottom", direction: FocusUp, want: "top"},
			{name: "Should move left to the full-height window", from: "bottom", direction: FocusLeft, want: "first"},
			{name: "Should find nothing above the top pane", from: "top", direction: FocusUp, want: ""},
			{name: "Should find nothing below the bottom pane", from: "bottom", direction: FocusDown, want: ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				view := ClientView{ActiveDesktopID: "desktop-default", FocusedWindowID: new(tc.from)}
				got, err := resolveFocusTarget(view, r.Snapshot, FocusWindowCommand{Direction: tc.direction})
				if err != nil || got != tc.want {
					t.Fatalf("focus %s from %s = %q, %v; want %q", tc.direction, tc.from, got, err, tc.want)
				}
			})
		}
	})
	for _, tc := range []struct {
		name    string
		command OpenWindowCommand
	}{
		{
			name:    "Should reject an insert edge without a tiled insert",
			command: OpenWindowCommand{Window: WindowSpec{InsertEdge: DropBottom}},
		},
		{
			name: "Should reject an insert edge with a stack target",
			command: OpenWindowCommand{Window: WindowSpec{
				InsertTiled: true, InsertEdge: DropBottom, StackTargetWindowID: new(WindowID("first")),
			}},
		},
		{
			name:    "Should reject an insert edge on a legacy floating open",
			command: OpenWindowCommand{Window: WindowSpec{InsertTiled: true, Floating: true, InsertEdge: DropBottom}},
		},
		{
			name:    "Should reject an insert edge with an unknown side",
			command: OpenWindowCommand{Window: WindowSpec{InsertTiled: true, InsertEdge: DropCenter}},
		},
		{
			name: "Should reject an insert edge on a restore",
			command: OpenWindowCommand{
				RestoreWindowID: new(WindowID("first")),
				Window:          WindowSpec{InsertTiled: true, InsertEdge: DropRight},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
			openTestWindow(t, e.manager, "workspace-a", nil, "first", "desktop-default")
			tc.command.Window.App, tc.command.Window.Route = "Test", testRoute("/new")
			snapshot := mustSnapshot(t, e.manager, "workspace-a")
			request := CommandRequest{
				WorkspaceID:      "workspace-a",
				CommandID:        CommandWindowOpen,
				ExpectedRevision: snapshot.Revision,
				Payload:          tc.command,
			}
			if _, err := e.manager.Preview(t.Context(), request); !errors.Is(err, ErrInvalidCommand) {
				t.Fatalf("Preview(window.open) error = %v, want %v", err, ErrInvalidCommand)
			}
			if _, err := e.manager.Execute(t.Context(), request); !errors.Is(err, ErrInvalidCommand) {
				t.Fatalf("Execute(window.open) error = %v, want %v", err, ErrInvalidCommand)
			}
		})
	}
	t.Run("Should activate the deprecated restore target without a commit", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b")
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Second"})
		openTestWindow(t, e.manager, "workspace-a", nil, "d", "d2")
		client := ClientID("caller")
		registerTestClient(t, e.manager, "workspace-a", client)
		before := mustSnapshot(t, e.manager, "workspace-a")
		commitsBefore := len(e.repository.Commits("workspace-a"))
		request := CommandRequest{
			WorkspaceID: "workspace-a", ExpectedRevision: before.Revision, ClientID: &client,
			Payload: OpenWindowCommand{RestoreWindowID: new(WindowID("a"))},
		}
		preview, err := e.manager.Preview(t.Context(), request)
		if err != nil {
			t.Fatalf("Preview(restore) error=%v", err)
		}
		requireWindowSurfaceDeprecation(t, preview.Deprecations, "window.open.restore_window_id")
		if preview.Changed || !reflect.DeepEqual(preview.Snapshot, before) ||
			!reflect.DeepEqual(preview.Changes, ChangeSet{}) {
			t.Fatalf("restore preview=%+v", preview)
		}
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			&client,
			request.Payload,
		)
		requireWindowSurfaceDeprecation(t, r.Deprecations, "window.open.restore_window_id")
		if r.Applied || !reflect.DeepEqual(r.Snapshot, before) ||
			!reflect.DeepEqual(r.Changes, ChangeSet{}) ||
			r.Client.ActiveTab["desktop-default"] != before.Windows["a"].TabID {
			t.Fatalf("reuse=%+v", r)
		}
		request.Payload = OpenWindowCommand{RestoreWindowID: new(WindowID("missing"))}
		if _, err := e.manager.Execute(t.Context(), request); !errors.Is(err, ErrWindowNotFound) {
			t.Fatalf("Execute(missing restore) error=%v", err)
		}
		if _, err := e.manager.Preview(t.Context(), request); !errors.Is(err, ErrWindowNotFound) {
			t.Fatalf("Preview(missing restore) error=%v", err)
		}
		for _, target := range []WindowID{"b", "d", "a"} {
			r = executeTestCommand(
				t,
				e.manager,
				"workspace-a",
				&client,
				OpenWindowCommand{RestoreWindowID: new(target)},
			)
			window := before.Windows[target]
			if r.Applied || !reflect.DeepEqual(r.Snapshot, before) ||
				!reflect.DeepEqual(r.Changes, ChangeSet{}) || r.Client == nil ||
				r.Client.ActiveDesktopID != window.DesktopID ||
				r.Client.ActiveTab[window.DesktopID] != window.TabID ||
				valueOrZero(r.Client.FocusedWindowID) != target {
				t.Fatalf("restore %s=%+v", target, r)
			}
		}
		executeTestCommand(t, e.manager, "workspace-a", nil, UpdateDesktopCommand{
			DesktopID: before.Desktops[0].ID, Name: before.Desktops[0].Name,
		})
		if !reflect.DeepEqual(mustSnapshot(t, e.manager, "workspace-a"), before) ||
			len(e.repository.Commits("workspace-a")) != commitsBefore {
			t.Fatal("restore changed durable state or queued a tab activation")
		}
	})
	t.Run("Should open without client (UT-004)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, ActivateTabCommand{WindowID: "b"})
		client := registerTestClient(t, e.manager, "workspace-a", "peer")
		r := openTestWindow(t, e.manager, "workspace-a", nil, "new", "desktop-default")
		ids := nodeWindowIDs(r.Snapshot.Desktops[0].Tabs[2].Root)
		peers, _ := e.manager.Clients(t.Context(), "workspace-a")
		if !slices.Equal(ids, []WindowID{"new"}) || !reflect.DeepEqual(client.ActiveTab, peers[0].ActiveTab) {
			t.Fatalf("open=%+v clients=%+v", r, peers)
		}
	})
	t.Run("Should right then left activation (UT-005)", func(t *testing.T) {
		t.Parallel()
		for _, id := range []WindowID{"b", "c"} {
			e := threeTabs(t)
			client := ClientID("caller")
			registerTestClient(t, e.manager, "workspace-a", client)
			executeTestCommand(t, e.manager, "workspace-a", &client, ActivateTabCommand{WindowID: id})
			r := executeTestCommand(t, e.manager, "workspace-a", &client, CloseWindowCommand{WindowID: id})
			want := WindowID("c")
			if id == "c" {
				want = "b"
			}
			if valueOrZero(r.Client.FocusedWindowID) != want {
				t.Fatalf("close %s focus=%v", id, r.Client.FocusedWindowID)
			}
		}
	})
	t.Run("Should close full split tab (UT-006)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b")
		executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "a", Pinned: true})
		before := tabFor(t, mustSnapshot(t, e.manager, "workspace-a"), "a")
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			CloseWindowCommand{WindowID: "a", Scope: CloseScopeGroup},
		)
		entry := r.Snapshot.ClosedEntries[len(r.Snapshot.ClosedEntries)-1]
		if len(entry.Tabs) != 1 || len(entry.Windows) != 2 || !entry.Tabs[0].Pinned ||
			!reflect.DeepEqual(entry.Tabs[0].Root, before.Root) {
			t.Fatalf("entry=%+v", entry)
		}
	})
	t.Run("Should scoped close skips pins (UT-007)", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			scope  CloseScope
			closed []WindowID
		}{
			{CloseScopeOthers, []WindowID{"b", "d"}}, {CloseScopeRight, []WindowID{"d"}},
			{CloseScopeLeft, []WindowID{"b"}}, {CloseScopeAll, []WindowID{"b", "c", "d"}},
		} {
			e := threeTabs(t)
			openTestWindow(t, e.manager, "workspace-a", nil, "d", "desktop-default")
			executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "a", Pinned: true})
			before := mustSnapshot(t, e.manager, "workspace-a")
			r := executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "c", Scope: c.scope})
			if !r.Applied || len(r.Snapshot.ClosedEntries) != len(before.ClosedEntries)+1 {
				t.Fatalf("scope %s: %+v", c.scope, r)
			}
			entry := r.Snapshot.ClosedEntries[len(r.Snapshot.ClosedEntries)-1]
			var closed []WindowID
			for _, w := range entry.Windows {
				closed = append(closed, w.ID)
			}
			if !slices.Equal(closed, c.closed) {
				t.Fatalf("scope %s closed %v, want %v", c.scope, closed, c.closed)
			}
			for _, id := range []WindowID{"a", "b", "c", "d"} {
				_, exists := r.Snapshot.Windows[id]
				if exists == slices.Contains(c.closed, id) {
					t.Fatalf("scope %s: presence of %s = %v", c.scope, id, exists)
				}
			}
		}
	})
	t.Run("Should pinned solo refuses member allowed (UT-008)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "a", Pinned: true})
		s := mustSnapshot(t, e.manager, "workspace-a")
		_, err := e.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				ExpectedRevision: s.Revision,
				Payload:          CloseWindowCommand{WindowID: "a"},
			},
		)
		if !errors.Is(err, ErrWindowPinned) {
			t.Fatalf("pinned close=%v", err)
		}
		moveTestWindow(t, e, "b", "a", DropRight)
		r := executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "b"})
		if !tabFor(t, r.Snapshot, "a").Pinned {
			t.Fatal("pin lost")
		}
	})
	t.Run("Should activation outside history and alias (UT-010)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		before := mustSnapshot(t, e.manager, "workspace-a")
		for _, command := range []Command{ActivateTabCommand{WindowID: "a"}, SetStackActiveCommand{WindowID: "b"}} {
			r := executeTestCommand(t, e.manager, "workspace-a", nil, command)
			if r.Snapshot.Desktops[0].ActiveTabID != r.Snapshot.Windows[map[bool]WindowID{true: "a", false: "b"}[command.CommandID() == CommandWindowTabActivate]].TabID ||
				len(r.Snapshot.History.Undo) != len(before.History.Undo) {
				t.Fatalf("activation=%+v", r)
			}
		}
	})
	t.Run("Should reorder clamps pin ranges and alias (UT-011)", func(t *testing.T) {
		t.Parallel()
		for _, alias := range []bool{false, true} {
			e := threeTabs(t)
			openTestWindow(t, e.manager, "workspace-a", nil, "d", "desktop-default")
			for _, id := range []WindowID{"a", "b"} {
				executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: id, Pinned: true})
			}
			for _, c := range []struct {
				id    WindowID
				index int
				order []WindowID
			}{
				{"d", -100, []WindowID{"a", "b", "d", "c"}}, {"a", 100, []WindowID{"b", "a", "d", "c"}},
				{"d", 100, []WindowID{"b", "a", "c", "d"}}, {"a", -100, []WindowID{"a", "b", "c", "d"}},
			} {
				var command Command = ReorderTabCommand{WindowID: c.id, Index: c.index}
				if alias {
					command = ReorderStackCommand{WindowID: c.id, Index: c.index}
				}
				r := executeTestCommand(t, e.manager, "workspace-a", nil, command)
				var order []WindowID
				for i, tab := range r.Snapshot.Desktops[0].Tabs {
					order = append(order, nodeWindowIDs(tab.Root)[0])
					if tab.Pinned != (i < 2) {
						t.Fatalf("pin prefix = %+v", r.Snapshot.Desktops[0].Tabs)
					}
				}
				if !slices.Equal(order, c.order) {
					t.Fatalf("alias=%v order=%v want=%v", alias, order, c.order)
				}
			}
		}
	})
	t.Run("Should pin prefix (UT-012)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "b", Pinned: true})
		r := executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "c", Pinned: true})
		if valueOrZero(r.Snapshot.Desktops[0].Tabs[1].Root.WindowID) != "c" {
			t.Fatal("pin not at prefix end")
		}
		r = executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "b", Pinned: false})
		if valueOrZero(r.Snapshot.Desktops[0].Tabs[1].Root.WindowID) != "b" {
			t.Fatal("unpin not first regular")
		}
	})
	t.Run("Should restore index and append (UT-013)", func(t *testing.T) {
		t.Parallel()
		for _, id := range []WindowID{"b", "c"} {
			e := threeTabs(t)
			before := mustSnapshot(t, e.manager, "workspace-a")
			executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: id})
			r := executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
			if !reflect.DeepEqual(r.Snapshot.Desktops[0].Tabs, before.Desktops[0].Tabs) ||
				r.Snapshot.Desktops[0].ActiveTabID != r.Snapshot.Windows[id].TabID {
				t.Fatalf("reopen=%+v", r.Snapshot.Desktops)
			}
		}
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "b"})
		s := mustSnapshot(t, e.manager, "workspace-a")
		s.ClosedEntries[len(s.ClosedEntries)-1].Tabs[0].Index = 100
		seedTestSnapshot(t, e, s)
		r := executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
		tabs := r.Snapshot.Desktops[0].Tabs
		if valueOrZero(tabs[len(tabs)-1].Root.WindowID) != "b" {
			t.Fatalf("clamped reopen = %+v", tabs)
		}
	})
	t.Run("Should restore split geometry and pin (UT-014)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b")
		executeTestCommand(t, e.manager, "workspace-a", nil, PinWindowCommand{WindowID: "a", Pinned: true})
		before := tabFor(t, mustSnapshot(t, e.manager, "workspace-a"), "a")
		executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "a", Scope: CloseScopeGroup})
		r := executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
		if !reflect.DeepEqual(tabFor(t, r.Snapshot, "a"), before) {
			t.Fatal("split tab was not restored exactly")
		}
	})
	t.Run("Should member anchors and fallbacks (UT-015)", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []string{"parent", "neighbor", "tab", "gone"} {
			e := threeTabs(t)
			ids := []WindowID{"a", "b"}
			if mode == "parent" {
				ids = append(ids, "c")
			}
			splitTestWindows(t, e, ids...)
			original := mustSnapshot(t, e.manager, "workspace-a")
			d, ti, _ := findTab(&original, original.Windows["a"].TabID)
			d.Tabs[ti].Root.Weights = []float64{.2, .8}
			if mode == "parent" {
				d.Tabs[ti].Root.Weights = []float64{.2, .3, .5}
			}
			wantRoot := cloneNode(d.Tabs[ti].Root)
			seedTestSnapshot(t, e, original)
			executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "b"})
			if mode == "tab" || mode == "gone" {
				executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "a"})
				s := mustSnapshot(t, e.manager, "workspace-a")
				s.ClosedEntries = s.ClosedEntries[:len(s.ClosedEntries)-1]
				if mode == "tab" {
					d := &s.Desktops[0]
					tab := Tab{
						ID:   s.ClosedEntries[len(s.ClosedEntries)-1].Member.TabID,
						Root: LayoutNode{ID: "replacement", Kind: NodeKindLeaf, WindowID: new(WindowID("c"))},
					}
					removeWindow(&s, "c")
					insertTab(d, tab, 0)
					assignTabWindows(&s, d, tab)
				}
				seedTestSnapshot(t, e, s)
			}
			r := executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
			requireValidSnapshot(t, r.Snapshot)
			if _, ok := r.Snapshot.Windows["b"]; !ok {
				t.Fatal("member lost")
			}
			if mode == "parent" || mode == "neighbor" {
				tab := tabFor(t, r.Snapshot, "a")
				if !slices.Equal(nodeWindowIDs(tab.Root), ids) ||
					valueOrZero(tab.Root.Axis) != valueOrZero(wantRoot.Axis) {
					t.Fatalf("restored=%+v", tab.Root)
				}
				for i, weight := range wantRoot.Weights {
					if math.Abs(tab.Root.Weights[i]-weight) > weightTolerance {
						t.Fatalf("restored weights=%v want=%v", tab.Root.Weights, wantRoot.Weights)
					}
				}
			} else {
				tabs := r.Snapshot.Desktops[0].Tabs
				index := tabHoldingID(tabs, r.Snapshot.Windows["b"].TabID)
				want := len(tabs) - 1
				if mode == "tab" {
					want = tabHoldingID(tabs, original.Windows["a"].TabID) + 1
				}
				if index != want {
					t.Fatalf("%s fallback index=%d want=%d", mode, index, want)
				}
			}
		}
	})
	t.Run("Should restore a member beside its former sibling branch", func(t *testing.T) {
		t.Parallel()
		leaf := func(id WindowID) LayoutNode {
			return LayoutNode{ID: NodeID("leaf-" + id), Kind: NodeKindLeaf, WindowID: new(id)}
		}
		split := func(id NodeID, axis Axis, weights []float64, children ...LayoutNode) LayoutNode {
			return LayoutNode{ID: id, Kind: NodeKindSplit, Axis: new(axis), Children: children, Weights: weights}
		}
		branch := split("branch", AxisVertical, []float64{.4, .6}, leaf("b"), leaf("c"))
		member := split("member-parent", AxisHorizontal, []float64{.3, .7}, leaf("a"), branch)
		var same func(got, want LayoutNode) bool
		same = func(got, want LayoutNode) bool {
			if got.Kind != want.Kind || valueOrZero(got.WindowID) != valueOrZero(want.WindowID) ||
				valueOrZero(got.Axis) != valueOrZero(want.Axis) || len(got.Children) != len(want.Children) ||
				len(got.Weights) != len(want.Weights) {
				return false
			}
			for i := range want.Children {
				if !same(got.Children[i], want.Children[i]) ||
					math.Abs(got.Weights[i]-want.Weights[i]) > weightTolerance {
					return false
				}
			}
			return true
		}
		pair := split("pair", AxisHorizontal, []float64{.3, .7}, leaf("a"), leaf("b"))
		// besideB replaces leaf b with the single-neighbor fallback split.
		var besideB func(LayoutNode) LayoutNode
		besideB = func(n LayoutNode) LayoutNode {
			if valueOrZero(n.WindowID) == "b" {
				return pair
			}
			n = cloneNode(n)
			for i := range n.Children {
				n.Children[i] = besideB(n.Children[i])
			}
			return n
		}
		fixed := func(want LayoutNode) func(LayoutNode) LayoutNode {
			return func(LayoutNode) LayoutNode { return want }
		}
		wholeBranch := func(after LayoutNode) LayoutNode {
			return split("member-parent", AxisHorizontal, []float64{.3, .7}, leaf("a"), after)
		}
		for _, tc := range []struct {
			name   string
			root   LayoutNode
			legacy bool
			change Command
			want   func(after LayoutNode) LayoutNode
		}{
			{name: "branch is the remaining root", root: member, want: fixed(member)},
			{
				name: "branch flattened into a same-axis parent",
				root: split("outer", AxisVertical, []float64{.25, .75}, leaf("d"), member),
				want: fixed(split("outer", AxisVertical, []float64{.25, .75}, leaf("d"), member)),
			},
			{
				name:   "record without branch windows keeps the single-neighbor fallback",
				root:   member,
				legacy: true,
				want:   besideB,
			},
			{
				name:   "reordered branch still restores as a whole",
				root:   member,
				change: SwapWindowsCommand{FirstWindowID: "b", SecondWindowID: "c"},
				want:   wholeBranch,
			},
			{
				name:   "window moved out of the branch falls back beside the neighbor",
				root:   member,
				change: MoveWindowCommand{WindowID: "c", DestinationDesktopID: "desktop-default", Placement: DropTab},
				want:   besideB,
			},
			{
				name: "unrelated window inserted into the branch falls back beside the neighbor",
				root: member,
				change: MoveWindowCommand{
					WindowID:             "d",
					DestinationDesktopID: "desktop-default",
					TargetWindowID:       new(WindowID("b")),
					Placement:            DropBottom,
				},
				want: besideB,
			},
		} {
			e := threeTabs(t)
			openTestWindow(t, e.manager, "workspace-a", nil, "d", "desktop-default")
			splitTestWindows(t, e, nodeWindowIDs(tc.root)...)
			s := mustSnapshot(t, e.manager, "workspace-a")
			d, ti, _ := findTab(&s, s.Windows["a"].TabID)
			d.Tabs[ti].Root = cloneNode(tc.root)
			seedTestSnapshot(t, e, s)
			r := executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "a"})
			entry := r.Snapshot.ClosedEntries[len(r.Snapshot.ClosedEntries)-1]
			if entry.Member == nil || !slices.Equal(entry.Member.NeighborIDs, []WindowID{"b", "c"}) {
				t.Fatalf("%s: member=%+v", tc.name, entry.Member)
			}
			if tc.change != nil {
				executeTestCommand(t, e.manager, "workspace-a", nil, tc.change)
			}
			if tc.legacy {
				s = mustSnapshot(t, e.manager, "workspace-a")
				s.ClosedEntries[len(s.ClosedEntries)-1].Member.NeighborIDs = nil
				seedTestSnapshot(t, e, s)
			}
			after := tabFor(t, mustSnapshot(t, e.manager, "workspace-a"), "b").Root
			r = executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
			requireValidSnapshot(t, r.Snapshot)
			if got, want := tabFor(t, r.Snapshot, "a").Root, tc.want(after); !same(got, want) {
				t.Fatalf("%s: restored=%+v want=%+v", tc.name, got, want)
			}
		}
	})
	t.Run("Should missing desktop fallback (UT-016)", func(t *testing.T) {
		t.Parallel()
		for _, withClient := range []bool{false, true} {
			e := threeTabs(t)
			executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
			var client *ClientID
			want := DesktopID("desktop-default")
			if withClient {
				client = new(ClientID("caller"))
				registerTestClient(t, e.manager, "workspace-a", *client)
				executeTestCommand(t, e.manager, "workspace-a", client, SwitchDesktopCommand{DesktopID: "d2"})
				want = "d2"
			}
			executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "b"})
			s := mustSnapshot(t, e.manager, "workspace-a")
			s.ClosedEntries[len(s.ClosedEntries)-1].DesktopID = "gone"
			s.ClosedEntries[len(s.ClosedEntries)-1].Windows[0].DesktopID = "gone"
			seedTestSnapshot(t, e, s)
			r := executeTestCommand(t, e.manager, "workspace-a", client, ReopenCommand{})
			if r.Snapshot.Windows["b"].DesktopID != want {
				t.Fatalf("fallback desktop = %s, want %s", r.Snapshot.Windows["b"].DesktopID, want)
			}
		}
	})
	t.Run("Should collapse records neighbor (UT-027)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b")
		r := executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "a"})
		entry := r.Snapshot.ClosedEntries[len(r.Snapshot.ClosedEntries)-1]
		if entry.Member == nil || entry.Member.NeighborID != "b" || entry.Member.NeighborEdge != Edge(DropLeft) ||
			tabFor(t, r.Snapshot, "b").Root.Kind != NodeKindLeaf {
			t.Fatalf("member=%+v", entry)
		}
	})
	t.Run("Should move whole tab across desktops without switching the caller (UT-038)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b", "c")
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		client := ClientID("caller")
		before := registerTestClient(t, e.manager, "workspace-a", client)
		root := tabFor(t, mustSnapshot(t, e.manager, "workspace-a"), "a")
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			&client,
			MoveWindowCommand{WindowID: "a", DestinationDesktopID: "d2", MoveGroup: true, Placement: DropTab},
		)
		if r.Client == nil || r.Client.ActiveDesktopID != before.ActiveDesktopID ||
			!reflect.DeepEqual(tabFor(t, r.Snapshot, "a"), root) ||
			len(r.Changes.TabSplit)+len(r.Changes.TabUnsplit) != 0 {
			t.Fatalf("move=%+v", r)
		}
		if len(r.Snapshot.Desktops[0].Tabs) != 0 || r.Snapshot.Desktops[0].ActiveTabID != "" {
			t.Fatal("the emptied source desktop was given a tab")
		}
		if len(r.Snapshot.Desktops[1].Tabs) != 1 {
			t.Fatal("the destination holds more than the moved tab")
		}
		for _, id := range []WindowID{"a", "b", "c"} {
			if r.Snapshot.Windows[id].DesktopID != "d2" {
				t.Fatal("member not moved")
			}
		}
	})
	t.Run("Should keep the caller on its desktop after cross-desktop open", func(t *testing.T) {
		t.Parallel()
		for _, generated := range []bool{false, true} {
			e := threeTabs(t)
			executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
			id := WindowID("new")
			if generated {
				id = ""
			}
			client := ClientID("caller")
			before := registerTestClient(t, e.manager, "workspace-a", client)
			r := openTestWindow(t, e.manager, "workspace-a", &client, id, "d2")
			if r.Client == nil || r.Client.ActiveDesktopID != before.ActiveDesktopID ||
				valueOrZero(r.Client.FocusedWindowID) != valueOrZero(before.FocusedWindowID) {
				t.Fatalf("open=%+v", r.Client)
			}
		}
	})
	t.Run("Should desktop deletion (UT-039)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		s := mustSnapshot(t, e.manager, "workspace-a")
		_, err := e.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				ExpectedRevision: s.Revision,
				Payload:          DeleteDesktopCommand{DesktopID: "desktop-default"},
			},
		)
		if !errors.Is(err, ErrDestinationRequired) {
			t.Fatalf("delete=%v", err)
		}
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			DeleteDesktopCommand{DesktopID: "desktop-default", DestinationID: new(DesktopID("d2"))},
		)
		var order []WindowID
		for _, tab := range r.Snapshot.Desktops[0].Tabs {
			order = append(order, nodeWindowIDs(tab.Root)...)
		}
		if !reflect.DeepEqual(order, []WindowID{"a", "b", "c"}) {
			d := r.Snapshot.Desktops[0]
			t.Fatalf("destination did not take the tabs in place of its New Tab: %+v", d.Tabs)
		}
		_, err = e.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				ExpectedRevision: r.Snapshot.Revision,
				Payload:          DeleteDesktopCommand{DesktopID: "d2"},
			},
		)
		if !errors.Is(err, ErrFinalDesktop) {
			t.Fatalf("final desktop=%v", err)
		}
	})
	t.Run("Should delete placeholder-only desktops without a destination (UT-039)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		before := mustSnapshot(t, e.manager, "workspace-a")
		r := executeTestCommand(t, e.manager, "workspace-a", nil, DeleteDesktopCommand{DesktopID: "d2"})
		if len(r.Snapshot.Desktops) != 1 || !reflect.DeepEqual(r.Snapshot.Desktops[0], before.Desktops[0]) ||
			len(r.Snapshot.Windows) != 3 {
			t.Fatalf("delete=%+v", r.Snapshot)
		}
	})
	t.Run("Should transfer real tabs and discard source placeholders (UT-039)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		openTestWindow(t, e.manager, "workspace-a", nil, "real", "d2")
		executeTestCommand(t, e.manager, "workspace-a", nil, OpenWindowCommand{Window: WindowSpec{
			ID: "placeholder", App: newTabApp, Route: testRoute(newTabPath), DesktopID: "d2",
		}})
		placeholder := WindowID("placeholder")
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			DeleteDesktopCommand{DesktopID: "d2", DestinationID: new(DesktopID("desktop-default"))},
		)
		if len(r.Snapshot.Desktops[0].Tabs) != 4 || r.Snapshot.Windows["real"].DesktopID != "desktop-default" {
			t.Fatalf("transfer=%+v", r.Snapshot)
		}
		if _, exists := r.Snapshot.Windows[placeholder]; exists {
			t.Fatal("source placeholder transferred")
		}
	})
	t.Run("Should leave a desktop with no tabs and never create one (#1799)", func(t *testing.T) {
		t.Parallel()
		for _, config := range []Config{DefaultConfig(), besideFocusConfig()} {
			e := newTestEnvironment(t, config, "workspace-a")
			fresh := mustSnapshot(t, e.manager, "workspace-a")
			if d := fresh.Desktops[0]; len(d.Tabs) != 0 || d.ActiveTabID != "" || len(fresh.Windows) != 0 {
				t.Fatalf("fresh workspace = %+v", fresh)
			}
			r := openTestWindow(t, e.manager, "workspace-a", nil, "session", "desktop-default")
			if d := r.Snapshot.Desktops[0]; len(d.Tabs) != 1 || len(r.Snapshot.Windows) != 1 ||
				d.Tabs[0].Root.Kind != NodeKindLeaf || d.ActiveTabID != r.Snapshot.Windows["session"].TabID {
				t.Fatalf("open on an empty desktop = %+v", r.Snapshot)
			}
			r = executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "session"})
			if d := r.Snapshot.Desktops[0]; len(d.Tabs) != 0 || d.ActiveTabID != "" || len(r.Snapshot.Windows) != 0 {
				t.Fatalf("last close = %+v", r.Snapshot)
			}
			requireValidSnapshot(t, r.Snapshot)
			r = executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
			if d := r.Snapshot.Desktops[0]; len(d.Tabs) != 1 || len(r.Snapshot.Windows) != 1 ||
				r.Snapshot.Windows["session"].TabID != d.ActiveTabID {
				t.Fatalf("reopen onto an empty desktop = %+v", r.Snapshot)
			}
			r = executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
			if d := r.Snapshot.Desktops[1]; len(d.Tabs) != 0 || d.ActiveTabID != "" || len(r.Snapshot.Windows) != 1 {
				t.Fatalf("new desktop = %+v", r.Snapshot)
			}
			r = executeTestCommand(t, e.manager, "workspace-a", nil, MoveWindowCommand{
				WindowID: "session", DestinationDesktopID: "d2", MoveGroup: true, Placement: DropTab,
			})
			if len(r.Snapshot.Desktops[0].Tabs) != 0 || len(r.Snapshot.Desktops[1].Tabs) != 1 {
				t.Fatalf("move off the last tab = %+v", r.Snapshot)
			}
			r = executeTestCommand(t, e.manager, "workspace-a", nil, DeleteDesktopCommand{DesktopID: "desktop-default"})
			if len(r.Snapshot.Desktops) != 1 || len(r.Snapshot.Windows) != 1 {
				t.Fatalf("delete an empty desktop = %+v", r.Snapshot)
			}
			requireValidSnapshot(t, r.Snapshot)
		}
	})
	t.Run("Should close a New Tab beside a real tab and leave the real tab untouched (#1799)", func(t *testing.T) {
		t.Parallel()
		e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		openTestWindow(t, e.manager, "workspace-a", nil, "session", "desktop-default")
		r := executeTestCommand(t, e.manager, "workspace-a", nil, OpenWindowCommand{Window: WindowSpec{
			ID: "blank", App: newTabApp, Route: testRoute(newTabPath), DesktopID: "desktop-default",
		}})
		if len(r.Snapshot.Desktops[0].Tabs) != 2 {
			t.Fatalf("explicit New Tab beside a real tab = %+v", r.Snapshot)
		}
		session := tabFor(t, r.Snapshot, "session")
		r = executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "blank"})
		d := r.Snapshot.Desktops[0]
		if len(d.Tabs) != 1 || len(r.Snapshot.Windows) != 1 || !reflect.DeepEqual(d.Tabs[0], session) ||
			d.ActiveTabID != session.ID {
			t.Fatalf("close New Tab = %+v", r.Snapshot)
		}
	})
	t.Run("Should not record placeholder closes for reopen", func(t *testing.T) {
		t.Parallel()
		e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		before := executeTestCommand(t, e.manager, "workspace-a", nil, OpenWindowCommand{Window: WindowSpec{
			ID: "blank", App: newTabApp, Route: testRoute(newTabPath), DesktopID: "desktop-default",
		}}).Snapshot
		r := executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "blank"})
		if len(r.Snapshot.ClosedEntries) != len(before.ClosedEntries) || len(r.Snapshot.Desktops[0].Tabs) != 0 {
			t.Fatal("placeholder can be reopened")
		}
		r = executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
		if r.Applied {
			t.Fatal("reopened placeholder")
		}
	})
	t.Run("Should reopen a member in its tab after the tab moved desktop", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b")
		executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "b"})
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			MoveWindowCommand{WindowID: "a", DestinationDesktopID: "d2", MoveGroup: true, Placement: DropTab},
		)
		r := executeTestCommand(t, e.manager, "workspace-a", nil, ReopenCommand{})
		if r.Snapshot.Windows["b"].DesktopID != "d2" || r.Snapshot.Windows["b"].TabID != r.Snapshot.Windows["a"].TabID {
			t.Fatalf("reopen=%+v", r.Snapshot)
		}
	})
}

func seedTestSnapshot(t *testing.T, e testEnvironment, s Snapshot) {
	t.Helper()
	requireValidSnapshot(t, s)
	e.repository.mu.Lock()
	e.repository.snapshots[s.WorkspaceID] = cloneSnapshot(s)
	e.repository.mu.Unlock()
}

func TestLifecycleTabRepair(t *testing.T) {
	t.Run("Should reconcile tabs after lifecycle changes (UT-009)", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"session", "terminal", "workspace"} {
			for _, split := range []bool{false, true} {
				e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
				s := DefaultSnapshot("workspace-a")
				id := WindowID("bound")
				tab := Tab{
					ID:   "tab-bound",
					Root: LayoutNode{ID: "leaf-bound", Kind: NodeKindLeaf, WindowID: new(id)},
				}
				s.Desktops[0].ActiveTabID = tab.ID
				app, path := "session", "/sessions/gone"
				if kind == "terminal" {
					app, path = "terminal", "/terminal/gone"
				}
				if kind == "workspace" {
					app, path = "files", "/files/gone"
				}
				bound := Window{
					ID:        id,
					App:       app,
					Route:     testRoute(path),
					NavStack:  []RouteIntent{},
					DesktopID: "desktop-default",
					TabID:     tab.ID,
				}
				if kind == "session" {
					bound.NavStack = []RouteIntent{testRoute("/sessions/gone/child")}
					if split {
						bound.InstanceKey = new("")
					}
				}
				s.Windows[id] = bound
				s.Desktops[0].Tabs = []Tab{tab}
				seedTestSnapshot(t, e, s)
				if split {
					other := WindowSpec{ID: "other", App: "Test", Route: testRoute("/other"), InsertTiled: true}
					if kind == "session" {
						other.App = "session"
						other.InstanceKey = new("other")
						other.Route = testRoute("/sessions/gone/child")
					}
					executeTestCommand(
						t,
						e.manager,
						"workspace-a",
						nil,
						OpenWindowCommand{Window: other},
					)
					if kind == "session" {
						executeTestCommand(t, e.manager, "workspace-a", nil, NavigateWindowCommand{
							WindowID: other.ID, Mode: NavigatePush, Route: testRoute("/sessions/other"),
						})
					}
				}
				before := mustSnapshot(t, e.manager, "workspace-a")
				clients := []ClientID{"caller", "peer"}
				clientViews := make(map[ClientID]ClientView, len(clients))
				subscriptions := make([]Subscription, 0, len(clients))
				for _, client := range clients {
					clientViews[client] = registerTestClient(t, e.manager, "workspace-a", client)
					sub, err := e.manager.Subscribe(
						t.Context(),
						SubscriptionRequest{WorkspaceID: "workspace-a", ClientID: new(client)},
					)
					if err != nil {
						t.Fatal(err)
					}
					subscriptions = append(subscriptions, trackSubscription(t, sub))
				}

				var err error
				switch kind {
				case "session":
					err = e.manager.ReconcileDeletedSessions(t.Context(), "workspace-a", []string{"gone"})
				case "terminal":
					err = e.manager.RetireTerminals(t.Context(), "workspace-a", map[string]bool{"gone": true})
				case "workspace":
					err = e.manager.ReconcileUnregisteredWorkspace(t.Context(), "workspace-a", "gone")
				}
				if err != nil {
					t.Fatal(err)
				}
				got := mustSnapshot(t, e.manager, "workspace-a")
				requireValidSnapshot(t, got)
				views, err := e.manager.Clients(t.Context(), "workspace-a")
				if err != nil {
					t.Fatal(err)
				}
				if kind == "session" {
					window, exists := got.Windows[id]
					if !exists || window.InstanceKey != nil || window.Route.Pathname != sessionEmptyRoutePath ||
						window.TabID != tab.ID || len(window.NavStack) != 0 ||
						!reflect.DeepEqual(got.Desktops, before.Desktops) {
						t.Fatalf("session deletion changed the tab layout: %+v", got)
					}
					if split {
						other := got.Windows["other"]
						if valueOrZero(other.InstanceKey) != "other" || other.Route.Pathname != "/sessions/other" ||
							len(other.NavStack) != 0 {
							t.Fatalf("deleted route was not pruned from the surviving window: %+v", other)
						}
					}
					if len(views) != len(clientViews) {
						t.Fatalf("session deletion changed the set of clients: %+v", views)
					}
					for _, view := range views {
						previous := clientViews[view.ClientID]
						if valueOrZero(view.FocusedWindowID) != valueOrZero(previous.FocusedWindowID) ||
							view.ActiveTab[view.ActiveDesktopID] != previous.ActiveTab[previous.ActiveDesktopID] {
							t.Fatalf("session deletion changed client focus: %+v", view)
						}
					}
					wantChangedWindows := []WindowID{id}
					if split {
						wantChangedWindows = append(wantChangedWindows, "other")
					}
					for _, sub := range subscriptions {
						select {
						case update := <-sub.Updates():
							event := update.Event
							if event == nil || event.Revision != got.Revision ||
								!slices.Equal(event.Changes.WindowIDs, wantChangedWindows) {
								t.Fatalf("session retirement event = %+v, want revision %d and windows %v",
									event, got.Revision, wantChangedWindows)
							}
						default:
							t.Fatal("session retirement event was not published")
						}
					}
					continue
				}
				if _, ok := got.Windows[id]; ok {
					t.Fatal("retired window retained")
				}
				// The surviving split member keeps its tab; a desktop left without windows has no
				// tabs at all instead of a seeded New Tab (#1799).
				wantTabs := 0
				if split {
					wantTabs = 1
				}
				if len(got.Desktops[0].Tabs) != wantTabs || len(got.Windows) != wantTabs ||
					(split && got.Desktops[0].Tabs[0].Root.Kind != NodeKindLeaf) {
					t.Fatalf("repair=%+v", got)
				}
				for _, view := range views {
					active, recorded := view.ActiveTab[view.ActiveDesktopID]
					if valueOrZero(view.FocusedWindowID) == id || slices.Contains(view.FocusOrder, id) ||
						recorded != split || (split && tabHoldingID(got.Desktops[0].Tabs, active) < 0) {
						t.Fatalf("stale client=%+v", view)
					}
				}
				for _, sub := range subscriptions {
					repaired := false
				updates:
					for {
						select {
						case update := <-sub.Updates():
							if update.Client != nil {
								repaired = true
								if valueOrZero(update.Client.FocusedWindowID) == id {
									t.Fatal("stale client published")
								}
							}
						default:
							break updates
						}
					}
					if !repaired {
						t.Fatal("client repair was not published")
					}
				}
			}
		}
	})

	t.Run("Should remove a deleted session from the agent routes of this computer only", func(t *testing.T) {
		t.Parallel()
		e := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		gone, kept := testRoute("/agents/builder/sessions/gone"), testRoute("/agents/builder/sessions/kept")
		remote := gone
		remote.Search = RouteSearch{"computer": json.RawMessage(`"cmp_remote1"`)}
		for id, route := range map[WindowID]RouteIntent{
			"shown": gone, "history": gone, "closed": gone, "remote": remote,
		} {
			executeTestCommand(t, e.manager, "workspace-a", nil, OpenWindowCommand{
				Window: WindowSpec{ID: id, App: "session", Route: route},
			})
		}
		executeTestCommand(t, e.manager, "workspace-a", nil, NavigateWindowCommand{
			WindowID: "history", Mode: NavigatePush, Route: kept,
		})
		executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "closed"})
		if closed := mustSnapshot(t, e.manager, "workspace-a").ClosedEntries; len(closed) != 1 {
			t.Fatalf("closed entries before the deletion = %+v, want 1", closed)
		}

		if err := e.manager.ReconcileDeletedSessions(t.Context(), "workspace-a", []string{"gone"}); err != nil {
			t.Fatal(err)
		}
		got := mustSnapshot(t, e.manager, "workspace-a")
		requireValidSnapshot(t, got)
		if path := got.Windows["shown"].Route.Pathname; path != sessionEmptyRoutePath {
			t.Errorf("window of the deleted session shows %q, want %q", path, sessionEmptyRoutePath)
		}
		if window := got.Windows["history"]; len(window.NavStack) != 0 || !routeIntentsEqual(window.Route, kept) {
			t.Errorf("window with the deleted session in its history = %+v", window)
		}
		if window := got.Windows["remote"]; !routeIntentsEqual(window.Route, remote) {
			t.Errorf("window of a remote computer = %+v, want route %+v", window, remote)
		}
		if len(got.ClosedEntries) != 0 {
			t.Errorf("closed entries = %+v, want none", got.ClosedEntries)
		}
	})

	t.Run("Should repair a layout when the project configuration cannot be read", func(t *testing.T) {
		t.Parallel()
		repairs := map[string]struct {
			app, path string
			repair    func(*Manager) error
		}{
			"session": {app: "session", path: "/sessions/gone", repair: func(m *Manager) error {
				return m.ReconcileDeletedSessions(t.Context(), "workspace-a", []string{"other", "gone"})
			}},
			"terminal": {app: "terminal", path: "/terminal/gone", repair: func(m *Manager) error {
				return m.RetireTerminals(t.Context(), "workspace-a", map[string]bool{"gone": true})
			}},
			"workspace": {app: "files", path: "/files/gone", repair: func(m *Manager) error {
				return m.ReconcileUnregisteredWorkspace(t.Context(), "workspace-a", "gone")
			}},
		}
		for kind, tc := range repairs {
			e := newTestEnvironmentWithOptions(t, DefaultConfig(), []WorkspaceID{"workspace-a"},
				WithWorkspaceConfigResolver(unreadableConfigResolver{}))
			id := WindowID("bound")
			s := DefaultSnapshot("workspace-a")
			s.Desktops[0].ActiveTabID = "tab-bound"
			s.Desktops[0].Tabs = []Tab{{
				ID: "tab-bound", Root: LayoutNode{ID: "leaf-bound", Kind: NodeKindLeaf, WindowID: new(id)},
			}}
			s.Windows[id] = Window{
				ID: id, App: tc.app, Route: testRoute(tc.path), NavStack: []RouteIntent{},
				DesktopID: "desktop-default", TabID: "tab-bound",
			}
			seedTestSnapshot(t, e, s)
			if err := tc.repair(e.manager); err != nil {
				t.Fatalf("%s repair error = %v", kind, err)
			}
			repaired := mustSnapshot(t, e.manager, "workspace-a")
			if window, open := repaired.Windows[id]; open && window.Route.Pathname == tc.path {
				t.Fatalf("%s repair kept the window: %+v", kind, window)
			}
			if err := tc.repair(e.manager); err != nil {
				t.Fatalf("second %s repair error = %v", kind, err)
			}
			if commits := e.repository.Commits("workspace-a"); len(commits) != 1 {
				t.Fatalf("%s repair commits = %d, want 1 for the layout that names the entity", kind, len(commits))
			}
		}
	})
}

type unreadableConfigResolver struct{}

func (unreadableConfigResolver) ResolveWindowManagerConfig(context.Context, WorkspaceID, Config) (Config, error) {
	return Config{}, errors.New("project folder is missing")
}

func TestRetiredWindowCommands(t *testing.T) {
	t.Run("Should open a floating request as a tab under beside focus policy (UT-058)", func(t *testing.T) {
		t.Parallel()
		e := newTestEnvironment(t, besideFocusConfig(), "workspace-a")
		client := ClientID("caller")
		registerTestClient(t, e.manager, "workspace-a", client)
		r := executeTestCommand(t, e.manager, "workspace-a", &client, OpenWindowCommand{Window: WindowSpec{
			ID: "solo", App: "Test", Route: testRoute("/solo"), Floating: true, InsertTiled: true,
		}})
		if len(r.Snapshot.Desktops[0].Tabs) != 1 || tabFor(t, r.Snapshot, "solo").Root.Kind != NodeKindLeaf {
			t.Fatalf("floating request did not open a tab: %+v", r.Snapshot)
		}
	})

	t.Run("Should accept retired commands and fields at the boundary (UT-058)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		for _, command := range []Command{ToggleFloatingCommand{WindowID: "a"}, ZoomWindowCommand{WindowID: "a"}, ResizeWindowCommand{WindowID: "a", Frame: fullRect()}, FrameResizeLayoutCommand{}, CloseWindowCommand{WindowID: "a", Minimize: true}} {
			before := mustSnapshot(t, e.manager, "workspace-a")
			commitsBefore := len(e.repository.Commits("workspace-a"))
			surface := string(command.CommandID())
			if c, ok := command.(CloseWindowCommand); ok && c.Minimize {
				surface = "window.close.minimize"
			}
			preview, err := e.manager.Preview(t.Context(), CommandRequest{
				WorkspaceID: "workspace-a", ExpectedRevision: before.Revision, Payload: command,
			})
			if err != nil {
				t.Fatalf("Preview(%s) error=%v", command.CommandID(), err)
			}
			requireWindowSurfaceDeprecation(t, preview.Deprecations, surface)
			if preview.Changed || !reflect.DeepEqual(preview.Snapshot, before) ||
				!reflect.DeepEqual(preview.Changes, ChangeSet{}) {
				t.Fatalf("retired preview %s=%+v", command.CommandID(), preview)
			}
			r := executeTestCommand(t, e.manager, "workspace-a", nil, command)
			requireWindowSurfaceDeprecation(t, r.Deprecations, surface)
			if r.Applied || len(r.Deprecations) != 1 || !reflect.DeepEqual(r.Snapshot, before) ||
				!reflect.DeepEqual(r.Changes, ChangeSet{}) ||
				len(e.repository.Commits("workspace-a")) != commitsBefore {
				t.Fatalf("retired %s=%+v", command.CommandID(), r)
			}
		}
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			OpenWindowCommand{Window: WindowSpec{ID: "d", App: "Test", Route: testRoute("/d"), Floating: true}},
		)
		requireWindowSurfaceDeprecation(t, r.Deprecations, "window.open.window.floating")
		if tabFor(t, r.Snapshot, "d").Root.Kind != NodeKindLeaf || len(r.Deprecations) != 1 {
			t.Fatalf("floating=%+v", r)
		}
		moveTestWindow(t, e, "b", "a", DropRight)
		r = executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			MoveWindowCommand{WindowID: "b", DestinationDesktopID: "desktop-default", Placement: DropFloating},
		)
		requireWindowSurfaceDeprecation(t, r.Deprecations, "window.move.placement=floating")
		if tabFor(t, r.Snapshot, "b").Root.Kind != NodeKindLeaf || len(r.Deprecations) != 1 {
			t.Fatalf("legacy move=%+v", r)
		}
		for _, command := range []Command{ArrangeLayoutCommand{DesktopID: "desktop-default", WindowIDs: []WindowID{"a", "b"}, Arrangement: ArrangementStack}, GroupWindowsCommand{TargetWindowID: "a", WindowIDs: []WindowID{"c", "b"}}} {
			before := mustSnapshot(t, e.manager, "workspace-a")
			commitsBefore := len(e.repository.Commits("workspace-a"))
			preview, err := e.manager.Preview(t.Context(), CommandRequest{
				WorkspaceID: "workspace-a", ExpectedRevision: before.Revision, Payload: command,
			})
			if err != nil {
				t.Fatalf("Preview(%s) error=%v", command.CommandID(), err)
			}
			surface := "layout.arrange.arrangement=stack"
			if _, grouping := command.(GroupWindowsCommand); grouping {
				surface = "window.stack.group"
			}
			requireWindowSurfaceDeprecation(t, preview.Deprecations, surface)
			if !preview.Changed || !reflect.DeepEqual(mustSnapshot(t, e.manager, "workspace-a"), before) ||
				len(e.repository.Commits("workspace-a")) != commitsBefore {
				t.Fatalf("adjacent preview=%+v", preview)
			}
			r = executeTestCommand(t, e.manager, "workspace-a", nil, command)
			requireWindowSurfaceDeprecation(t, r.Deprecations, surface)
			commits := e.repository.Commits("workspace-a")
			if !r.Applied || r.Snapshot.Revision != before.Revision+1 || len(commits) != commitsBefore+1 ||
				len(r.Snapshot.History.Undo) != len(before.History.Undo)+1 {
				t.Fatalf("adjacent transaction=%+v commits=%+v", r, commits)
			}
			entry := r.Snapshot.History.Undo[len(r.Snapshot.History.Undo)-1]
			event := commits[len(commits)-1].Event
			if entry.CommandID != command.CommandID() || event.CommandID != command.CommandID() ||
				!reflect.DeepEqual(event.Changes, r.Changes) {
				t.Fatalf("adjacent history=%+v event=%+v changes=%+v", entry, event, r.Changes)
			}

			d := r.Snapshot.Desktops[0]
			a := tabHoldingID(d.Tabs, r.Snapshot.Windows["a"].TabID)
			want := []WindowID{"b"}
			if _, ok := command.(GroupWindowsCommand); ok {
				want = []WindowID{"c", "b"}
			}
			for i, id := range want {
				if valueOrZero(d.Tabs[a+i+1].Root.WindowID) != id {
					t.Fatalf("adjacent=%+v", d)
				}
			}
		}
	})
}

func requireWindowSurfaceDeprecation(t *testing.T, deprecations []Deprecation, surface string) {
	t.Helper()
	if len(deprecations) != 1 {
		t.Fatalf("deprecations=%+v", deprecations)
	}
	d := deprecations[0]
	if d.Code != "window_manager_surface_deprecated" || d.Surface != surface || d.RemovalRelease != "v0.8.0" ||
		d.Replacement == "" ||
		d.Message == "" {
		t.Fatalf("deprecation=%+v want surface=%s", d, surface)
	}
}
