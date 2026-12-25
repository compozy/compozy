package windowmanager

// Suite: window-manager service transactions
// Invariant: one accepted durable command creates one isolated revision, history record, commit, and ordered event.
// Boundary IN: manager, repository CAS, history, revision guards, and subscription hub.
// Boundary OUT: transport authorization and bbolt persistence adapter.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

type browserLinkTestRepository struct {
	*MemoryRepository
	lookup BrowserHomeLookup
}

func (r browserLinkTestRepository) BrowserLinkLookup(context.Context) BrowserHomeLookup {
	return r.lookup
}

func TestCommandTransaction(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		navigate bool
		activate *bool
		focus    bool
	}{
		{kind: "agent", activate: new(true)},
		{kind: "subagent", navigate: true},
		{kind: "web", activate: new(false)},
		{kind: "cmd_palette", focus: true},
		{focus: true},
	} {
		t.Run("Should respect the session page focus policy for actor "+strconv.Quote(tc.kind), func(t *testing.T) {
			t.Parallel()
			const ws = GlobalDesktopWorkspaceID
			repo := browserLinkTestRepository{
				MemoryRepository: NewMemoryRepository(),
				lookup: browserLookupFunc(func(owner, computer, page, _ string) (BrowserHome, bool) {
					if owner != "workspace-a" || computer != "" {
						t.Fatalf("unexpected lookup for %s %s %s", owner, computer, page)
					}
					if page == "brw_work" || page == "brw_spare" {
						return BrowserHome{Restorable: true}, true
					}
					if page == "brw_unknown" {
						return BrowserHome{}, false
					}
					return BrowserHome{SessionID: "team", Restorable: true}, true
				}),
			}
			manager, err := NewService(repo, NewMemoryWorkspaceResolver(ws, "workspace-a"), nil, DefaultConfig())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := manager.Close(); err != nil {
					t.Error(err)
				}
			})
			client := registerTestClient(t, manager, ws, "operator")
			page := func(id string) RouteIntent {
				route := testRoute("/browser/" + id)
				route.Search["workspace"] = encodeFixture(t, "workspace-a")
				return route
			}
			before := executeTestCommand(t, manager, ws, &client.ClientID, OpenWindowCommand{Window: WindowSpec{
				ID: "work", App: BrowserAppID, InstanceKey: new("workspace-a"), Route: page("brw_work"),
			}})
			request := CommandRequest{
				WorkspaceID: ws, ClientID: &client.ClientID, ExpectedRevision: before.Snapshot.Revision,
				Actor: Actor{Kind: tc.kind},
				Payload: OpenWindowCommand{Activate: tc.activate, Window: WindowSpec{
					App: BrowserAppID, InstanceKey: new("workspace-a"), Route: page("brw_link"),
				}},
			}
			if tc.navigate {
				request.Payload = NavigateWindowCommand{WindowID: "work", Route: page("brw_link")}
			}
			got, err := manager.Execute(t.Context(), request)
			if err != nil || !got.Applied || got.Client == nil || len(got.Changes.WindowIDs) != 1 {
				t.Fatalf("page link = %+v, error = %v", got, err)
			}
			linked := got.Snapshot.Windows[got.Changes.WindowIDs[0]]
			if linked.Route.Pathname != "/browser/brw_link" ||
				valueOrZero(linked.InstanceKey) != "workspace-a:session:team" ||
				string(linked.Route.Search["workspace"]) != `"workspace-a"` ||
				string(linked.Route.Search["session"]) != `"team"` {
				t.Fatalf("link lost its owner: %+v", linked)
			}
			want := before.Snapshot.Windows["work"]
			if tc.focus {
				want = linked
			}
			if valueOrZero(got.Client.FocusedWindowID) != want.ID ||
				got.Client.ActiveTab[want.DesktopID] != want.TabID ||
				got.Snapshot.Desktops[0].ActiveTabID != want.TabID ||
				got.Snapshot.Windows["work"].Route.Pathname != "/browser/brw_work" {
				t.Fatalf("unexpected page or focus: %+v", got)
			}
			request.ExpectedRevision = got.Snapshot.Revision
			request.Actor.Kind = "agent"
			canonical := page("brw_other")
			canonical.Search[browserSessionSearch] = encodeFixture(t, "team")
			for _, route := range []RouteIntent{page("brw_other"), canonical, page("brw_spare"), page("brw_unknown")} {
				request.Payload = OpenWindowCommand{
					Activate: new(true),
					Window:   WindowSpec{App: BrowserAppID, Route: route},
				}
				if tc.navigate {
					request.Payload = NavigateWindowCommand{WindowID: "work", Route: route}
				}
				again, err := manager.Execute(t.Context(), request)
				if err != nil || again.Applied || again.Client == nil ||
					valueOrZero(again.Client.FocusedWindowID) != want.ID ||
					len(repo.Commits(ws)) != 2 ||
					!reflect.DeepEqual(got.Snapshot, again.Snapshot) {
					t.Fatalf("agent changed an existing Browser for %+v: %+v, error = %v", route, again, err)
				}
			}
		})
	}

	for _, tc := range []struct {
		name      string
		placement WindowSpec
	}{
		{name: "the beside-focus policy"},
		{name: "a tiled insert", placement: WindowSpec{InsertTiled: true, InsertEdge: DropBottom}},
		{name: "a closed stack target", placement: WindowSpec{StackTargetWindowID: new(WindowID("closed"))}},
		{name: "a closed anchor", placement: WindowSpec{BesideWindowID: new(WindowID("closed"))}},
	} {
		t.Run("Should open an agent Browser link in a background tab despite "+tc.name, func(t *testing.T) {
			t.Parallel()
			const ws = "workspace-a"
			e := newTestEnvironment(t, besideFocusConfig(), ws)
			client := registerTestClient(t, e.manager, ws, "operator")
			before := openTestWindow(t, e.manager, ws, &client.ClientID, "work", "")
			active := tabFor(t, before.Snapshot, "work")
			spec := tc.placement
			spec.ID, spec.App, spec.Route = "browser", BrowserAppID, testRoute("/browser/brw_link")
			got, err := e.manager.Execute(t.Context(), CommandRequest{
				WorkspaceID: ws, ClientID: &client.ClientID, ExpectedRevision: before.Snapshot.Revision,
				Actor: Actor{Kind: "agent"}, Payload: OpenWindowCommand{Window: spec},
			})
			if err != nil || !got.Applied || got.Client == nil {
				t.Fatalf("agent link = %+v, error = %v", got, err)
			}
			desktop := got.Snapshot.Desktops[0]
			if len(desktop.Tabs) != len(before.Snapshot.Desktops[0].Tabs)+1 ||
				tabFor(t, got.Snapshot, "browser").ID == active.ID ||
				!reflect.DeepEqual(tabFor(t, got.Snapshot, "work"), active) ||
				desktop.ActiveTabID != active.ID || got.Client.ActiveTab[desktop.ID] != active.ID ||
				valueOrZero(got.Client.FocusedWindowID) != "work" {
				t.Fatalf("agent link changed the operator's layout or focus: %+v, client = %+v", desktop, got.Client)
			}
		})
	}

	// Invariant: retired public app inputs execute as canonical apps; service transaction suite owns command admission.
	t.Run("Should reject unregistered apps before execute or preview mutates state", func(t *testing.T) {
		t.Parallel()
		e := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithRegisteredApps(
				func(app string) bool { return app == "Test" || app == newTabApp || app == "automations" },
			),
		)
		before := mustSnapshot(t, e.manager, "workspace-a")
		request := CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: before.Revision,
			Payload: OpenWindowCommand{
				Window: WindowSpec{App: "not-a-registered-app", Route: testRoute("/unknown")},
			},
		}
		if _, err := e.manager.Execute(t.Context(), request); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("execute unknown app=%v", err)
		}
		if _, err := e.manager.Preview(t.Context(), request); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("preview unknown app=%v", err)
		}
		if !reflect.DeepEqual(before, mustSnapshot(t, e.manager, "workspace-a")) ||
			len(e.repository.Commits("workspace-a")) != 0 {
			t.Fatal("rejected open changed state")
		}
		r := executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			OpenWindowCommand{Window: WindowSpec{ID: "known", App: "jobs", Route: testRoute("/jobs")}},
		)
		if r.Snapshot.Windows["known"].App != "automations" {
			t.Fatal("retired app alias rejected")
		}
	})

	t.Run("Should rewrite retired app commands and report their input source [IT-014]", func(t *testing.T) {
		t.Parallel()
		var warnings []string
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithAppDeprecationObserver(func(_ context.Context, app, replacement, source string) {
				warnings = append(warnings, app+":"+replacement+":"+source)
			}),
		)
		got := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			OpenWindowCommand{
				Window: WindowSpec{
					ID:           "retired",
					App:          " triggers ",
					Route:        testRoute("/triggers/rerun-delivery"),
					FloatingRect: fullRect(),
				},
			},
		)
		if got.Snapshot.Windows["retired"].App != "automations" ||
			got.Snapshot.Windows["retired"].Route.Pathname != "/automations/triggers/rerun-delivery" ||
			!slices.Equal(warnings, []string{"triggers:automations:command"}) {
			t.Fatalf("result=%+v warnings=%v", got, warnings)
		}
	})
	t.Run("Should generate preview window IDs with the durable window ID shape", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		preview, err := environment.manager.Preview(t.Context(), CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: 0,
			Payload: OpenWindowCommand{Window: WindowSpec{
				App:          "Preview",
				Route:        testRoute("/preview"),
				FloatingRect: fullRect(),
			}},
		})
		if err != nil {
			t.Fatalf("Preview(open) error = %v", err)
		}
		if len(preview.Snapshot.Windows) != 1 {
			t.Fatalf("Preview(open) windows = %+v", preview.Snapshot.Windows)
		}
		for windowID, window := range preview.Snapshot.Windows {
			if window.App == "new-tab" {
				continue
			}
			if !strings.HasPrefix(string(windowID), "w-") || len(windowID) != 28 {
				t.Fatalf("preview window ID = %q, want w- plus 26 hex characters", windowID)
			}
		}
	})

	t.Run("Should keep repeated previews deterministic without consuming durable IDs", func(t *testing.T) {
		t.Parallel()
		var generated atomic.Int64
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithIDGenerator(func(kind string) (string, error) {
				return fmt.Sprintf("%s-durable-%d", kind, generated.Add(1)), nil
			}),
		)
		openTestWindow(t, environment.manager, "workspace-a", nil, "window-a", "desktop-default")
		openTestWindow(t, environment.manager, "workspace-a", nil, "window-b", "desktop-default")
		snapshot, err := environment.manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Snapshot() error = %v", err)
		}
		request := CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: snapshot.Revision,
			Payload: GroupWindowsCommand{
				TargetWindowID: "window-a",
				WindowIDs:      []WindowID{"window-b"},
			},
		}

		baseline := generated.Load()
		first, err := environment.manager.Preview(t.Context(), request)
		if err != nil {
			t.Fatalf("Preview(first) error = %v", err)
		}
		second, err := environment.manager.Preview(t.Context(), request)
		if err != nil {
			t.Fatalf("Preview(second) error = %v", err)
		}
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("repeated previews differ:\nfirst=%+v\nsecond=%+v", first, second)
		}
		if calls := generated.Load(); calls != baseline {
			t.Fatalf("durable ID generator calls after previews = %d, want %d", calls, baseline)
		}

		if _, err := environment.manager.Execute(t.Context(), request); err != nil {
			t.Fatalf("Execute(group) error = %v", err)
		}
		if calls := generated.Load(); calls != baseline+2 {
			t.Fatalf("durable ID generator calls after commit = %d, want %d", calls, baseline+2)
		}
	})

	t.Run(
		"Should commit one revision and history entry while preview, no-op, and rejection write nothing",
		func(t *testing.T) {
			t.Parallel()
			environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
			preview, err := environment.manager.Preview(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: 0,
					Payload:          CreateDesktopCommand{Name: "Preview"},
				},
			)
			if err != nil {
				t.Fatalf("Preview() error = %v", err)
			}
			if !preview.Changed || len(environment.repository.Commits("workspace-a")) != 0 {
				t.Fatalf(
					"preview changed=%v commits=%d",
					preview.Changed,
					len(environment.repository.Commits("workspace-a")),
				)
			}
			result := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
			)
			commits := environment.repository.Commits("workspace-a")
			if result.Snapshot.Revision != 1 || len(commits) != 1 || len(result.Snapshot.History.Undo) != 1 {
				t.Fatalf(
					"revision=%d commits=%d history=%d",
					result.Snapshot.Revision,
					len(commits),
					len(result.Snapshot.History.Undo),
				)
			}
			if commits[0].Event.CommandID != CommandDesktopCreate || commits[0].Event.Revision != 1 {
				t.Fatalf("event = %+v", commits[0].Event)
			}
			noOp := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				UpdateDesktopCommand{DesktopID: "d2", Name: "Two"},
			)
			if noOp.Applied || len(environment.repository.Commits("workspace-a")) != 1 {
				t.Fatalf(
					"no-op applied=%v commits=%d",
					noOp.Applied,
					len(environment.repository.Commits("workspace-a")),
				)
			}
			_, err = environment.manager.Execute(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: 0,
					Payload:          UpdateDesktopCommand{DesktopID: "d2", Name: "Stale"},
				},
			)
			if !errors.Is(err, ErrRevisionConflict) {
				t.Fatalf("stale Execute() error = %v", err)
			}
			if len(environment.repository.Commits("workspace-a")) != 1 {
				t.Fatalf("rejection commits=%d", len(environment.repository.Commits("workspace-a")))
			}
		},
	)

	t.Run("Should stop changed topology at the wire revision limit while allowing no-op", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		atLimit := initialSnapshot("workspace-a")
		atLimit.Revision = Revision(MaxWireRevision)
		environment.repository.mu.Lock()
		environment.repository.snapshots["workspace-a"] = cloneSnapshot(atLimit)
		environment.repository.mu.Unlock()

		noOpRequest := CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: atLimit.Revision,
			Payload: UpdateDesktopCommand{
				DesktopID: atLimit.Desktops[0].ID,
				Name:      atLimit.Desktops[0].Name,
			},
		}
		preview, err := environment.manager.Preview(t.Context(), noOpRequest)
		if err != nil || preview.Changed || preview.Snapshot.Revision != atLimit.Revision {
			t.Fatalf("Preview(no-op at limit) = %+v, error = %v", preview, err)
		}
		result, err := environment.manager.Execute(t.Context(), noOpRequest)
		if err != nil || result.Applied || result.Snapshot.Revision != atLimit.Revision {
			t.Fatalf("Execute(no-op at limit) = %+v, error = %v", result, err)
		}

		changedRequest := CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: atLimit.Revision,
			Payload:          CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		}
		if _, err := environment.manager.Preview(
			t.Context(),
			changedRequest,
		); !errors.Is(err, ErrTopologyRevisionExhausted) {
			t.Fatalf("Preview(changed at limit) error = %v", err)
		}
		if _, err := environment.manager.Execute(
			t.Context(),
			changedRequest,
		); !errors.Is(err, ErrTopologyRevisionExhausted) {
			t.Fatalf("Execute(changed at limit) error = %v", err)
		}
		if commits := environment.repository.Commits("workspace-a"); len(commits) != 0 {
			t.Fatalf("revision-limit commits = %d, want 0", len(commits))
		}
		stored, err := environment.repository.Load(t.Context(), "workspace-a")
		if err != nil || stored.Revision != atLimit.Revision {
			t.Fatalf("Load(after revision-limit rejection) = %+v, error = %v", stored, err)
		}
	})

	t.Run("Should observe only selected durable commits with isolated event values", func(t *testing.T) {
		t.Parallel()
		observed := make([]Event, 0, 12)
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithEventObserver(func(_ context.Context, event Event) {
				observed = append(observed, cloneEvent(event))
				if len(event.Changes.DesktopIDs) > 0 {
					event.Changes.DesktopIDs[0] = "observer-mutated"
				}
			}),
		)

		if _, err := environment.manager.Preview(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a",
			Payload:     CreateDesktopCommand{DesktopID: "preview", Name: "Preview"},
		}); err != nil {
			t.Fatalf("Preview(desktop.create) error = %v", err)
		}
		created, err := environment.manager.Execute(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a",
			Payload:     CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
			Actor:       Actor{Kind: "agent", ID: "agent-a"},
			Origin:      "native:desktop.create",
		})
		if err != nil {
			t.Fatalf("Execute(desktop.create) error = %v", err)
		}
		if len(observed) != 1 ||
			observed[0].CommandID != CommandDesktopCreate ||
			observed[0].Actor.ID != "agent-a" ||
			observed[0].Origin != "native:desktop.create" {
			t.Fatalf("desktop.create observations = %#v", observed)
		}
		if len(created.Changes.DesktopIDs) != 1 {
			t.Fatalf("result desktop changes = %v, want one ID", created.Changes.DesktopIDs)
		}
		if got := created.Changes.DesktopIDs[0]; got != "d2" {
			t.Fatalf("result desktop change = %q, want d2", got)
		}
		commits := environment.repository.Commits("workspace-a")
		if len(commits) != 1 || len(commits[0].Event.Changes.DesktopIDs) != 1 {
			t.Fatalf("repository commits = %+v, want one event with one desktop ID", commits)
		}
		if got := commits[0].Event.Changes.DesktopIDs[0]; got != "d2" {
			t.Fatalf("repository event desktop change = %q, want d2", got)
		}

		noOp := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			UpdateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		if noOp.Applied {
			t.Fatal("desktop.update no-op applied = true")
		}
		if _, err := environment.manager.Execute(t.Context(), CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: 0,
			Payload:          UpdateDesktopCommand{DesktopID: "d2", Name: "Stale"},
		}); !errors.Is(err, ErrRevisionConflict) {
			t.Fatalf("stale desktop.update error = %v", err)
		}

		client := registerTestClient(t, environment.manager, "workspace-a", "browser-a")
		clientID := client.ClientID
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			SwitchDesktopCommand{DesktopID: "d2"},
		)
		openTestWindow(t, environment.manager, "workspace-a", &clientID, "w1", "desktop-default")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			SwitchDesktopCommand{DesktopID: "desktop-default"},
		)
		windowID := WindowID("w1")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			FocusWindowCommand{WindowID: &windowID},
		)
		if len(observed) != 2 {
			t.Fatalf("presentation commands changed observation count to %d, want 2", len(observed))
		}

		openTestWindow(t, environment.manager, "workspace-a", &clientID, "w2", "desktop-default")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			GroupWindowsCommand{TargetWindowID: "w1", WindowIDs: []WindowID{"w2"}},
		)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			SetStackActiveCommand{WindowID: "w1"},
		)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			CloseWindowCommand{WindowID: "w2"},
		)
		executeTestCommand(t, environment.manager, "workspace-a", &clientID, ReopenCommand{})
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			ToggleFloatingCommand{WindowID: "w2"},
		)

		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			MoveWindowCommand{
				WindowID:             "w1",
				DestinationDesktopID: "d2",
				Placement:            DropFloating,
			},
		)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			ArrangeLayoutCommand{
				DesktopID:   "d2",
				WindowIDs:   []WindowID{"w1"},
				Arrangement: ArrangementStack,
				Frame:       fullRect(),
				GroupID:     "group-hooks",
			},
		)
		document, err := environment.manager.ExportLayout(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("ExportLayout() error = %v", err)
		}
		document.Desktops[0].Name = "Primary"
		if _, err := environment.manager.ReplaceLayout(t.Context(), ReplaceLayoutRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: documentRevision(t, environment.manager, "workspace-a"),
			Document:         document,
		}); err != nil {
			t.Fatalf("ReplaceLayout() error = %v", err)
		}
		destinationID := DesktopID("desktop-default")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			DeleteDesktopCommand{DesktopID: "d2", DestinationID: &destinationID},
		)

		wantCommands := []CommandID{
			CommandDesktopCreate,
			CommandWindowOpen,
			CommandWindowOpen,
			CommandWindowStackGroup,
			CommandWindowTabActivate,
			CommandWindowClose,
			CommandWindowReopen,
			CommandWindowMove,
			CommandLayoutArrange,
			CommandLayoutReplace,
			CommandDesktopDelete,
		}
		if len(observed) != len(wantCommands) {
			t.Fatalf("observed commands = %#v, want %v", observed, wantCommands)
		}
		for index, want := range wantCommands {
			if observed[index].CommandID != want {
				t.Fatalf("observed[%d].CommandID = %q, want %q", index, observed[index].CommandID, want)
			}
		}
	})

	t.Run("Should observe resource-backed layout application only after commit", func(t *testing.T) {
		t.Parallel()
		document := defaultTestDocument("workspace-a")
		document.Desktops[0].Name = "Resource Desktop"
		registry := &testLayoutRegistry{resources: []LayoutResource{{ID: "focus", Document: document}}}
		repository := NewMemoryRepository()
		observed := make([]Event, 0, 1)
		manager, err := NewService(
			repository,
			NewMemoryWorkspaceResolver("workspace-a"),
			registry,
			DefaultConfig(),
			WithEventObserver(func(_ context.Context, event Event) {
				observed = append(observed, cloneEvent(event))
			}),
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := manager.Close(); closeErr != nil {
				t.Errorf("Manager.Close() error = %v", closeErr)
			}
		})

		if _, err := manager.Preview(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a",
			Payload:     ArrangeLayoutCommand{ResourceID: "focus"},
		}); err != nil {
			t.Fatalf("Preview(resource) error = %v", err)
		}
		if len(observed) != 0 {
			t.Fatalf("preview observations = %d, want 0", len(observed))
		}
		result, err := manager.Execute(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a",
			Payload:     ArrangeLayoutCommand{ResourceID: "focus"},
		})
		if err != nil || !result.Applied {
			t.Fatalf("Execute(resource) = %#v, error = %v", result, err)
		}
		if len(observed) != 1 ||
			observed[0].CommandID != CommandLayoutArrange ||
			observed[0].Revision != 1 {
			t.Fatalf("resource observations = %#v", observed)
		}
	})

	t.Run("Should serialize concurrent commands so exactly one wins the revision", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		start := make(chan struct{})
		errorsChannel := make(chan error, 2)
		var waitGroup sync.WaitGroup
		for _, desktopID := range []DesktopID{"d2", "d3"} {
			waitGroup.Go(func() {
				<-start
				_, executeErr := environment.manager.Execute(
					t.Context(),
					CommandRequest{
						WorkspaceID:      "workspace-a",
						ExpectedRevision: 0,
						Payload:          CreateDesktopCommand{DesktopID: desktopID, Name: string(desktopID)},
					},
				)
				errorsChannel <- executeErr
			})
		}
		close(start)
		waitGroup.Wait()
		close(errorsChannel)
		successes, conflicts := 0, 0
		for executeErr := range errorsChannel {
			switch {
			case executeErr == nil:
				successes++
			case errors.Is(executeErr, ErrRevisionConflict):
				conflicts++
			default:
				t.Fatalf("concurrent Execute() error = %v", executeErr)
			}
		}
		if successes != 1 || conflicts != 1 || len(environment.repository.Commits("workspace-a")) != 1 {
			t.Fatalf(
				"successes=%d conflicts=%d commits=%d",
				successes,
				conflicts,
				len(environment.repository.Commits("workspace-a")),
			)
		}
	})
}

func documentRevision(t *testing.T, manager *Manager, workspaceID WorkspaceID) Revision {
	t.Helper()
	snapshot, err := manager.Snapshot(t.Context(), workspaceID)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	return snapshot.Revision
}

func TestWorkspaceIsolation(t *testing.T) {
	t.Run("Should keep workspace snapshots, history, and authorization partitions independent", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a", "workspace-b")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "private", Name: "Private"},
		)
		workspaceB, err := environment.manager.Snapshot(t.Context(), "workspace-b")
		if err != nil {
			t.Fatalf("Snapshot(B) error=%v", err)
		}
		if _, exists := desktopIndexByID(&workspaceB, "private"); exists || workspaceB.Revision != 0 {
			t.Fatalf("workspace B leaked state=%+v", workspaceB)
		}
		_, err = environment.manager.Snapshot(t.Context(), "workspace-missing")
		if !errors.Is(err, ErrWorkspaceNotFound) {
			t.Fatalf("missing workspace error=%v", err)
		}
		if len(environment.repository.Commits("workspace-b")) != 0 {
			t.Fatalf("workspace B commits=%d", len(environment.repository.Commits("workspace-b")))
		}
	})

	t.Run("Should end the wait for a held layout with the deadline of the request", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e := newTestEnvironment(t, DefaultConfig(), "workspace-a", "workspace-b")
			held, err := e.manager.lockFor("workspace-a")
			if err != nil {
				t.Fatal(err)
			}
			held.Lock()
			ctx, cancel := context.WithCancel(t.Context())
			waits := map[string]func() error{
				"snapshot": func() error {
					_, err := e.manager.Snapshot(ctx, "workspace-a")
					return err
				},
				"execute": func() error {
					_, err := e.manager.Execute(ctx, CommandRequest{
						WorkspaceID: "workspace-a", CommandID: CommandWindowOpen,
						Payload: OpenWindowCommand{Window: WindowSpec{ID: "a", App: "Test", Route: testRoute("/a")}},
					})
					return err
				},
			}
			results := make(chan error, len(waits))
			for _, wait := range waits {
				go func() { results <- wait() }()
			}
			if _, err := e.manager.Snapshot(t.Context(), "workspace-b"); err != nil {
				t.Fatalf("Snapshot(other layout) error = %v", err)
			}
			// Both requests are behind the held lock now, so only the end of ctx can release them.
			synctest.Wait()
			cancel()
			for range waits {
				if err := <-results; !errors.Is(err, context.Canceled) {
					t.Errorf("wait for a held layout = %v, want %v", err, context.Canceled)
				}
			}
			e.manager.releaseWorkspaceLock("workspace-a", held)
			if _, err := e.manager.Snapshot(t.Context(), "workspace-a"); err != nil {
				t.Fatalf("Snapshot() after the release error = %v", err)
			}
		})
	})
}

func TestSubscription(t *testing.T) {
	t.Run("Should atomically fence a client across a concurrent registration refresh", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		created := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		clientID := ClientID("client-a")
		registerTestClient(t, environment.manager, "workspace-a", clientID)
		start := make(chan struct{})
		type subscriptionResult struct {
			subscription Subscription
			err          error
		}
		subscriptionResults := make(chan subscriptionResult, 1)
		registrationResults := make(chan error, 1)
		go func() {
			<-start
			subscription, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
				WorkspaceID:   "workspace-a",
				AfterRevision: created.Snapshot.Revision,
				ClientID:      &clientID,
			})
			subscriptionResults <- subscriptionResult{subscription: subscription, err: err}
		}()
		go func() {
			<-start
			_, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
				WorkspaceID: "workspace-a", ClientID: clientID, ActiveDesktopID: "d2",
			})
			registrationResults <- err
		}()
		close(start)
		subscribed := <-subscriptionResults
		if subscribed.err != nil {
			t.Fatalf("Subscribe() error = %v", subscribed.err)
		}
		if err := <-registrationResults; err != nil {
			t.Fatalf("RegisterClient(refresh) error = %v", err)
		}
		subscribed.subscription = trackSubscription(t, subscribed.subscription)
		fenced := subscribed.subscription.Fence().Client
		if fenced == nil {
			t.Fatal("client fence = nil")
		}
		switch fenced.PresentationRevision {
		case 1:
			update := <-subscribed.subscription.Updates()
			if update.Client == nil || update.Event != nil ||
				update.Client.ActiveDesktopID != "d2" ||
				update.Client.PresentationRevision != 2 {
				t.Fatalf("post-fence refresh update = %+v", update)
			}
		case 2:
			if fenced.ActiveDesktopID != "d2" {
				t.Fatalf("refreshed fence = %+v", fenced)
			}
			requireNoSubscriptionUpdate(t, subscribed.subscription, "pre-fence refresh")
		default:
			t.Fatalf("client fence = %+v", fenced)
		}
	})

	t.Run("Should stream monotonic presentation changes exactly once to only the bound client", func(t *testing.T) {
		t.Parallel()
		observed := 0
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithEventObserver(func(context.Context, Event) { observed++ }),
		)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		openTestWindow(t, environment.manager, "workspace-a", nil, "default-window", "desktop-default")
		openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "d2")
		opened := openTestWindow(t, environment.manager, "workspace-a", nil, "w2", "d2")
		observed = 0
		commitsBefore := len(environment.repository.Commits("workspace-a"))
		historyBefore := cloneHistory(opened.Snapshot.History)
		clientA := ClientID("client-a")
		clientB := ClientID("client-b")
		registerTestClient(t, environment.manager, "workspace-a", clientA)
		registerTestClient(t, environment.manager, "workspace-a", clientB)
		boundA, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a", AfterRevision: opened.Snapshot.Revision, ClientID: &clientA,
		})
		if err != nil {
			t.Fatalf("Subscribe(client-a) error = %v", err)
		}
		boundB, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a", AfterRevision: opened.Snapshot.Revision, ClientID: &clientB,
		})
		if err != nil {
			t.Fatalf("Subscribe(client-b) error = %v", err)
		}
		topologyOnly, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a", AfterRevision: opened.Snapshot.Revision,
		})
		if err != nil {
			t.Fatalf("Subscribe(topology) error = %v", err)
		}
		boundA = trackSubscription(t, boundA)
		boundB = trackSubscription(t, boundB)
		topologyOnly = trackSubscription(t, topologyOnly)
		fence := boundA.Fence()
		if fence.Snapshot.Revision != opened.Snapshot.Revision || fence.Client == nil ||
			fence.Client.ClientID != clientA || fence.Client.PresentationRevision != 1 {
			t.Fatalf("client-a fence = %+v", fence)
		}
		if topologyOnly.Fence().Client != nil {
			t.Fatalf("topology-only fence client = %+v", topologyOnly.Fence().Client)
		}

		switched := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientA,
			SwitchDesktopCommand{DesktopID: "d2"},
		)
		if !switched.Applied || switched.Snapshot.Revision != opened.Snapshot.Revision ||
			switched.Client == nil || switched.Client.PresentationRevision != 2 {
			t.Fatalf("desktop.switch result = %+v", switched)
		}
		if len(switched.Client.FocusOrder) == 0 || switched.Client.FocusOrder[0] != "w2" ||
			valueOrZero(switched.Client.FocusedWindowID) != "w2" {
			t.Fatalf(
				"desktop.switch client view = %+v, want active tab w2 focused and leading the MRU",
				switched.Client,
			)
		}
		switchUpdate := <-boundA.Updates()
		if switchUpdate.Event != nil || switchUpdate.Client == nil ||
			switchUpdate.Client.ClientID != clientA ||
			switchUpdate.Client.ActiveDesktopID != "d2" ||
			switchUpdate.Client.PresentationRevision != 2 {
			t.Fatalf("desktop.switch update = %+v", switchUpdate)
		}
		requireNoSubscriptionUpdate(t, boundA, "duplicate desktop.switch")
		requireNoSubscriptionUpdate(t, boundB, "cross-client desktop.switch")
		requireNoSubscriptionUpdate(t, topologyOnly, "topology-only desktop.switch")

		// The switch already focused w2, so a real focus change targets w1's tab on the same desktop.
		windowID := WindowID("w1")
		focused := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientA,
			FocusWindowCommand{WindowID: &windowID},
		)
		if !focused.Applied || focused.Snapshot.Revision != opened.Snapshot.Revision ||
			focused.Client == nil || focused.Client.PresentationRevision != 3 {
			t.Fatalf("window.focus result = %+v", focused)
		}
		focusUpdate := <-boundA.Updates()
		if focusUpdate.Event != nil || focusUpdate.Client == nil ||
			valueOrZero(focusUpdate.Client.FocusedWindowID) != windowID ||
			focusUpdate.Client.PresentationRevision != 3 {
			t.Fatalf("window.focus update = %+v", focusUpdate)
		}
		requireNoSubscriptionUpdate(t, boundA, "duplicate window.focus")
		requireNoSubscriptionUpdate(t, boundB, "cross-client window.focus")
		requireNoSubscriptionUpdate(t, topologyOnly, "topology-only window.focus")

		noOp := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientA,
			FocusWindowCommand{WindowID: &windowID},
		)
		if noOp.Applied || noOp.Client == nil || noOp.Client.PresentationRevision != 3 {
			t.Fatalf("no-op window.focus result = %+v", noOp)
		}
		requireNoSubscriptionUpdate(t, boundA, "no-op window.focus")
		if len(environment.repository.Commits("workspace-a")) != commitsBefore ||
			len(noOp.Snapshot.History.Undo) != len(historyBefore.Undo) ||
			len(noOp.Snapshot.History.Redo) != len(historyBefore.Redo) ||
			observed != 0 {
			t.Fatalf(
				"presentation side effects: commits=%d history=%+v observed=%d",
				len(environment.repository.Commits("workspace-a")),
				noOp.Snapshot.History,
				observed,
			)
		}
	})

	t.Run("Should order one topology event before every actually changed client view", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		// A real tab on d2 that the deletion transfers, so every client's view changes.
		created := openTestWindow(t, environment.manager, "workspace-a", nil, "on-d2", "d2")
		clientA := ClientID("client-a")
		clientB := ClientID("client-b")
		clientC := ClientID("client-c")
		for _, clientID := range []ClientID{clientA, clientB} {
			view, err := environment.manager.RegisterClient(
				t.Context(),
				ClientRegistration{
					WorkspaceID:     "workspace-a",
					ClientID:        clientID,
					ActiveDesktopID: "d2",
				},
			)
			if err != nil || view.PresentationRevision != 1 {
				t.Fatalf("RegisterClient(%s) = %+v, error = %v", clientID, view, err)
			}
		}
		registerTestClient(t, environment.manager, "workspace-a", clientC)
		subscriptions := make(map[ClientID]Subscription, 3)
		for _, clientID := range []ClientID{clientA, clientB, clientC} {
			subscription, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
				WorkspaceID: "workspace-a", AfterRevision: created.Snapshot.Revision, ClientID: &clientID,
			})
			if err != nil {
				t.Fatalf("Subscribe(%s) error = %v", clientID, err)
			}
			subscriptions[clientID] = trackSubscription(t, subscription)
		}
		topologyOnly, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a", AfterRevision: created.Snapshot.Revision,
		})
		if err != nil {
			t.Fatalf("Subscribe(topology) error = %v", err)
		}
		topologyOnly = trackSubscription(t, topologyOnly)

		deleted := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			DeleteDesktopCommand{DesktopID: "d2", DestinationID: new(DesktopID("desktop-default"))},
		)
		for _, clientID := range []ClientID{clientA, clientB, clientC} {
			eventUpdate := <-subscriptions[clientID].Updates()
			if eventUpdate.Event == nil || eventUpdate.Client != nil ||
				eventUpdate.Event.Revision != deleted.Snapshot.Revision {
				t.Fatalf("%s first update = %+v", clientID, eventUpdate)
			}
		}
		topologyUpdate := <-topologyOnly.Updates()
		if topologyUpdate.Event == nil || topologyUpdate.Client != nil ||
			topologyUpdate.Event.Revision != deleted.Snapshot.Revision {
			t.Fatalf("topology update = %+v", topologyUpdate)
		}
		for _, clientID := range []ClientID{clientA, clientB, clientC} {
			clientUpdate := <-subscriptions[clientID].Updates()
			if clientUpdate.Event != nil || clientUpdate.Client == nil ||
				clientUpdate.Client.ClientID != clientID ||
				clientUpdate.Client.ActiveDesktopID != "desktop-default" ||
				clientUpdate.Client.PresentationRevision != 2 {
				t.Fatalf("%s client update = %+v", clientID, clientUpdate)
			}
		}
		requireNoSubscriptionUpdate(t, topologyOnly, "topology-only client repair")
	})

	t.Run("Should publish after commit and evict a slow subscriber without blocking later writes", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithSubscriptionBuffer(1),
		)
		subscription, err := environment.manager.Subscribe(
			t.Context(),
			SubscriptionRequest{WorkspaceID: "workspace-a"},
		)
		if err != nil {
			t.Fatalf("Subscribe() error=%v", err)
		}
		subscription = trackSubscription(t, subscription)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d3", Name: "Three"},
		)
		first, open := <-subscription.Updates()
		if !open || first.Event == nil || first.Event.Revision != 1 {
			t.Fatalf("first event=%+v open=%v", first, open)
		}
		_, open = <-subscription.Updates()
		if open {
			t.Fatal("slow subscription remained open")
		}
		if !errors.Is(subscription.Err(), ErrSlowConsumer) {
			t.Fatalf("subscription error=%v", subscription.Err())
		}
		third := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d4", Name: "Four"},
		)
		if third.Snapshot.Revision != 3 {
			t.Fatalf("writer revision=%d", third.Snapshot.Revision)
		}
	})

	t.Run("Should evict a slow client-bound subscriber without blocking presentation writes", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithSubscriptionBuffer(1),
		)
		created := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		clientID := ClientID("client-a")
		registerTestClient(t, environment.manager, "workspace-a", clientID)
		subscription, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a", AfterRevision: created.Snapshot.Revision, ClientID: &clientID,
		})
		if err != nil {
			t.Fatalf("Subscribe() error = %v", err)
		}
		subscription = trackSubscription(t, subscription)
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			SwitchDesktopCommand{DesktopID: "d2"},
		)
		second := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			SwitchDesktopCommand{DesktopID: "desktop-default"},
		)
		if second.Client == nil || second.Client.PresentationRevision != 3 ||
			second.Snapshot.Revision != created.Snapshot.Revision {
			t.Fatalf("second presentation result = %+v", second)
		}
		first, open := <-subscription.Updates()
		if !open || first.Client == nil || first.Client.PresentationRevision != 2 {
			t.Fatalf("first presentation update = %+v, open = %v", first, open)
		}
		if _, open = <-subscription.Updates(); open || !errors.Is(subscription.Err(), ErrSlowConsumer) {
			t.Fatalf("slow subscription open = %v, error = %v", open, subscription.Err())
		}
		third := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			&clientID,
			SwitchDesktopCommand{DesktopID: "d2"},
		)
		if third.Client == nil || third.Client.PresentationRevision != 4 ||
			third.Snapshot.Revision != created.Snapshot.Revision {
			t.Fatalf("third presentation result = %+v", third)
		}
	})

	t.Run("Should forget transient workspace state idempotently without deleting repository data", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		registerTestClient(t, environment.manager, "workspace-a", "client-a")
		subscription, err := environment.manager.Subscribe(
			t.Context(),
			SubscriptionRequest{WorkspaceID: "workspace-a", AfterRevision: 1},
		)
		if err != nil {
			t.Fatalf("Subscribe() error=%v", err)
		}
		environment.manager.ForgetWorkspace("workspace-a")
		environment.manager.ForgetWorkspace("workspace-a")
		environment.manager.mu.Lock()
		_, lockRetained := environment.manager.workspaceLocks["workspace-a"]
		environment.manager.mu.Unlock()
		if lockRetained {
			t.Fatal("ForgetWorkspace retained an idle workspace lock")
		}
		_, open := <-subscription.Updates()
		if open || !errors.Is(subscription.Err(), ErrWorkspaceNotFound) {
			t.Fatalf("subscription open=%v error=%v", open, subscription.Err())
		}
		if len(environment.repository.Commits("workspace-a")) != 1 {
			t.Fatal("ForgetWorkspace deleted repository state")
		}
		clients, err := environment.manager.Clients(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Clients() error=%v", err)
		}
		if len(clients) != 0 {
			t.Fatalf("forgotten clients=%+v", clients)
		}
	})
}

func requireNoSubscriptionUpdate(t *testing.T, subscription Subscription, operation string) {
	t.Helper()
	select {
	case update, open := <-subscription.Updates():
		t.Fatalf("%s update = %+v, open = %v", operation, update, open)
	default:
	}
}

func TestRevisionRebase(t *testing.T) {
	t.Run("Should apply a stale move with surviving identities (UT-020)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		before := mustSnapshot(t, e.manager, "workspace-a")
		source, _ := findWindowPlacement(&before, "b")
		target, _ := findWindowPlacement(&before, "a")
		executeTestCommand(
			t,
			e.manager,
			"workspace-a",
			nil,
			UpdateDesktopCommand{DesktopID: "desktop-default", Name: "Renamed"},
		)
		r, err := e.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				ExpectedRevision: before.Revision,
				Rebase: &RebaseGuard{
					WindowID:     new(WindowID("b")),
					SourceNodeID: new(source.nodeID),
					TargetNodeID: new(target.nodeID),
				},
				Payload: MoveWindowCommand{
					WindowID:             "b",
					DestinationDesktopID: "desktop-default",
					TargetWindowID:       new(WindowID("a")),
					Placement:            DropRight,
				},
			},
		)
		if err != nil || r.RebasedFrom == nil || *r.RebasedFrom != before.Revision || !r.Applied {
			t.Fatalf("rebased=%+v error=%v", r, err)
		}
	})
	t.Run("Should reject changed targets missing tabs and absent guards (UT-021)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		before := mustSnapshot(t, e.manager, "workspace-a")
		target, _ := findWindowPlacement(&before, "a")
		tab := before.Windows["a"].TabID
		executeTestCommand(t, e.manager, "workspace-a", nil, CloseWindowCommand{WindowID: "a"})
		for _, tc := range []struct {
			guard *RebaseGuard
			code  string
		}{{&RebaseGuard{TargetNodeID: new(target.nodeID)}, "rebase.target_changed"}, {&RebaseGuard{TabID: new(tab)}, "rebase.tab_missing"}, {nil, ""}} {
			_, err := e.manager.Execute(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: before.Revision,
					Rebase:           tc.guard,
					Payload: MoveWindowCommand{
						WindowID:             "b",
						DestinationDesktopID: "desktop-default",
						Placement:            DropTab,
					},
				},
			)
			conflict, ok := errors.AsType[*RevisionConflictError](err)
			if !ok {
				t.Fatalf("conflict=%v", err)
			}
			if tc.code != "" && (len(conflict.Details) != 1 || conflict.Details[0].Code != tc.code) {
				t.Fatalf("details=%+v", conflict.Details)
			}
		}
	})
}

func TestHistory(t *testing.T) {
	t.Run(
		"Should exactly undo and redo structural commands while keeping live navigation (UT-028)",
		func(t *testing.T) {
			t.Parallel()
			for _, kind := range []string{"split", "unsplit", "reorder", "resize", "pin", "close"} {
				e := threeTabs(t)
				if kind == "unsplit" || kind == "resize" {
					splitTestWindows(t, e, "a", "b")
				}
				before := mustSnapshot(t, e.manager, "workspace-a")
				var command Command
				switch kind {
				case "split":
					command = MoveWindowCommand{
						WindowID:             "b",
						DestinationDesktopID: "desktop-default",
						TargetWindowID:       new(WindowID("a")),
						Placement:            DropRight,
					}
				case "unsplit":
					command = MoveWindowCommand{
						WindowID:             "b",
						DestinationDesktopID: "desktop-default",
						Placement:            DropTab,
					}
				case "reorder":
					command = ReorderTabCommand{WindowID: "a", Index: 2}
				case "resize":
					command = ResizeLayoutCommand{SplitID: tabFor(t, before, "a").Root.ID, Delta: .1}
				case "pin":
					command = PinWindowCommand{WindowID: "a", Pinned: true}
				case "close":
					command = CloseWindowCommand{WindowID: "b"}
				}
				after := executeTestCommand(t, e.manager, "workspace-a", nil, command).Snapshot
				executeTestCommand(
					t,
					e.manager,
					"workspace-a",
					nil,
					NavigateWindowCommand{WindowID: "a", Route: testRoute("/live"), Mode: NavigatePush},
				)
				undone := executeTestCommand(t, e.manager, "workspace-a", nil, UndoLayoutCommand{}).Snapshot
				redone := executeTestCommand(t, e.manager, "workspace-a", nil, RedoLayoutCommand{}).Snapshot
				for _, pair := range []struct{ got, want Snapshot }{{undone, before}, {redone, after}} {
					got, want := snapshotState(pair.got), snapshotState(pair.want)
					w := want.Windows["a"]
					w.Route = testRoute("/live")
					w.NavStack = append(w.NavStack, testRoute("/test"))
					want.Windows["a"] = w
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("%s history mismatch\ngot=%+v\nwant=%+v", kind, got, want)
					}
				}
			}
		},
	)
}

func TestTabClientProjection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		activate  *bool
		tiled     bool
		wantFocus WindowID
	}{
		{"Should keep the composer focused beside a background Browser", new(false), true, "c"},
		{"Should keep the selected tab on a background open", new(false), false, "c"},
		{"Should focus the new tab by default", nil, false, "browser"},
		{"Should focus a sibling on explicit activation", new(true), true, "browser"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := threeTabs(t)
			const ws = "workspace-a"
			caller := ClientID("caller")
			before := registerTestClient(t, e.manager, ws, caller)
			peer := registerTestClient(t, e.manager, ws, "peer")
			command := OpenWindowCommand{
				Activate: tc.activate,
				Window: WindowSpec{
					ID: "browser", App: BrowserAppID, InstanceKey: new("workspace-a:session:s"),
					Route: testRoute("/browser/brw_visible"), InsertTiled: tc.tiled,
					BesideWindowID: new(WindowID("c")),
				},
			}
			got := executeTestCommand(t, e.manager, ws, &caller, command)
			if !got.Applied || got.Client == nil || valueOrZero(got.Client.FocusedWindowID) != tc.wantFocus ||
				got.Client.ActiveTab["desktop-default"] != got.Snapshot.Windows[tc.wantFocus].TabID ||
				got.Snapshot.Desktops[0].ActiveTabID != got.Snapshot.Windows[tc.wantFocus].TabID {
				t.Fatalf("unexpected activation: %+v", got)
			}
			if tc.tiled {
				ids := nodeWindowIDs(tabFor(t, got.Snapshot, "c").Root)
				if !slices.Equal(ids, []WindowID{"c", "browser"}) {
					t.Fatalf("unexpected placement: %v", ids)
				}
			}
			if tc.wantFocus == "c" && !clientViewsEqual(repairClientView(before, got.Snapshot), *got.Client) {
				t.Fatalf("background open changed the client: %+v", got.Client)
			}
			clients, err := e.manager.Clients(t.Context(), ws)
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range clients {
				if view.ClientID == peer.ClientID && !clientViewsEqual(repairClientView(peer, got.Snapshot), view) {
					t.Fatalf("peer changed: %+v", view)
				}
			}
		})
	}

	t.Run("Should ignore a competing background open without navigation or activation", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		const ws = "workspace-a"
		caller := ClientID("caller")
		before := registerTestClient(t, e.manager, ws, caller)
		peer := ClientID("peer")
		registerTestClient(t, e.manager, ws, peer)
		command := OpenWindowCommand{
			Activate: new(false),
			Window:   WindowSpec{App: BrowserAppID, InstanceKey: new(ws), Route: testRoute("/browser/brw_first")},
		}
		first := executeTestCommand(t, e.manager, ws, &peer, command)
		command.Window.Route = testRoute("/browser/brw_other")
		for _, revision := range []Revision{first.Snapshot.Revision - 1, first.Snapshot.Revision} {
			got, err := e.manager.Execute(t.Context(), CommandRequest{
				WorkspaceID: ws, ClientID: &caller, ExpectedRevision: revision, Payload: command,
			})
			if err != nil || got.Applied || got.Client == nil ||
				!clientViewsEqual(repairClientView(before, got.Snapshot), *got.Client) ||
				!reflect.DeepEqual(first.Snapshot, got.Snapshot) {
				t.Fatalf("competing open changed the layout: %+v, error %v", got, err)
			}
		}
		command.Activate = nil
		duplicate := executeTestCommand(t, e.manager, ws, &caller, command)
		if !duplicate.Applied || len(duplicate.Snapshot.Windows) != len(first.Snapshot.Windows)+1 {
			t.Fatal("an explicit second view must remain possible")
		}
	})

	t.Run("Should publish explicit activation when only the caller tab changes", func(t *testing.T) {
		t.Parallel()
		var events []Event
		e := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithEventObserver(func(_ context.Context, event Event) { events = append(events, event) }),
		)
		for _, id := range []WindowID{"a", "b"} {
			openTestWindow(t, e.manager, "workspace-a", nil, id, "desktop-default")
		}
		client := ClientID("caller")
		registerTestClient(t, e.manager, "workspace-a", client)
		executeTestCommand(t, e.manager, "workspace-a", nil, ActivateTabCommand{WindowID: "a"})
		before := mustSnapshot(t, e.manager, "workspace-a")
		sub, err := e.manager.Subscribe(t.Context(), SubscriptionRequest{WorkspaceID: "workspace-a", ClientID: &client})
		if err != nil {
			t.Fatal(err)
		}
		trackSubscription(t, sub)
		eventCount := len(events)
		r := executeTestCommand(t, e.manager, "workspace-a", &client, ActivateTabCommand{WindowID: "a"})
		if !r.Applied || r.Snapshot.Revision != before.Revision+1 ||
			len(r.Snapshot.History.Undo) != len(before.History.Undo) ||
			r.Client.ActiveTab["desktop-default"] != before.Windows["a"].TabID ||
			len(events) != eventCount+1 {
			t.Fatalf("activation=%+v events=%+v", r, events)
		}
		select {
		case update := <-sub.Updates():
			if update.Event == nil || update.Event.CommandID != CommandWindowTabActivate ||
				update.Event.Revision != r.Snapshot.Revision {
				t.Fatalf("update=%+v", update)
			}
		default:
			t.Fatal("explicit activation event missing")
		}
	})
	t.Run("Should focus the first window of the clients active tab", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		s := mustSnapshot(t, e.manager, "workspace-a")
		view := ClientView{
			ActiveDesktopID: "desktop-default",
			ActiveTab:       map[DesktopID]TabID{"desktop-default": s.Windows["a"].TabID},
		}
		id, err := resolveFocusTarget(view, s, FocusWindowCommand{Direction: FocusRight})
		if err != nil || id != "a" {
			t.Fatalf("focus=%s error=%v", id, err)
		}
	})

	t.Run("Should coalesce presentation focus as a tab activation (UT-060)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		id := ClientID("a")
		registerTestClient(t, e.manager, "workspace-a", id)
		before := mustSnapshot(t, e.manager, "workspace-a")
		r := executeTestCommand(t, e.manager, "workspace-a", &id, FocusWindowCommand{WindowID: new(WindowID("a"))})
		if r.Snapshot.Revision != before.Revision ||
			r.Client.ActiveTab["desktop-default"] != before.Windows["a"].TabID {
			t.Fatalf("focus=%+v", r)
		}
		lock, err := e.manager.lockFor("workspace-a")
		if err != nil {
			t.Fatal(err)
		}
		lock.Lock()
		flush, err := e.manager.flushTabActiveLocked(t.Context(), "workspace-a")
		e.manager.releaseWorkspaceLock("workspace-a", lock)
		if err != nil || !flush.Applied {
			t.Fatalf("flush=%+v error=%v", flush, err)
		}
		commits := e.repository.Commits("workspace-a")
		last := commits[len(commits)-1]
		if last.Event.CommandID != CommandWindowTabActivate || last.Event.Actor.ID != "active_coalescer" ||
			len(last.Snapshot.History.Undo) != len(before.History.Undo) ||
			last.Snapshot.Desktops[0].ActiveTabID != before.Windows["a"].TabID {
			t.Fatalf("commit=%+v", last)
		}
	})
	t.Run("Should preserve peer tabs across another clients open activation and reorder (UT-061)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		a, b := ClientID("a"), ClientID("b")
		registerTestClient(t, e.manager, "workspace-a", a)
		peer := registerTestClient(t, e.manager, "workspace-a", b)
		for _, command := range []Command{OpenWindowCommand{Window: WindowSpec{ID: "d", App: "Test", Route: testRoute("/d")}}, ActivateTabCommand{WindowID: "a"}, ReorderTabCommand{WindowID: "a", Index: 3}} {
			executeTestCommand(t, e.manager, "workspace-a", &a, command)
			clients, err := e.manager.Clients(t.Context(), "workspace-a")
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range clients {
				if view.ClientID == b && !reflect.DeepEqual(view.ActiveTab, peer.ActiveTab) {
					t.Fatalf("peer changed=%+v", view)
				}
			}
		}
	})
	t.Run("Should repair removed active tabs through durable and first tab fallback (UT-062)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		view := registerTestClient(t, e.manager, "workspace-a", "b")
		s := mustSnapshot(t, e.manager, "workspace-a")
		removeWindow(&s, "c")
		delete(s.Windows, "c")
		s.Desktops[0].ActiveTabID = s.Windows["b"].TabID
		got := repairClientView(view, s)
		if got.ActiveTab["desktop-default"] != s.Windows["b"].TabID {
			t.Fatalf("repair=%+v", got)
		}
		s.Desktops[0].ActiveTabID = "missing"
		got = repairClientView(view, s)
		if got.ActiveTab["desktop-default"] != s.Desktops[0].Tabs[0].ID {
			t.Fatalf("first fallback=%+v", got)
		}
	})
	t.Run("Should seed active tabs and retain per-tab focus across desktop switches (UT-063)", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		splitTestWindows(t, e, "a", "b")
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		id := ClientID("caller")
		view := registerTestClient(t, e.manager, "workspace-a", id)
		s := mustSnapshot(t, e.manager, "workspace-a")
		for _, d := range s.Desktops {
			if view.ActiveTab[d.ID] != d.ActiveTabID {
				t.Fatal("client not seeded")
			}
		}
		tab := tabFor(t, s, "a")
		if tabLeadWindow(ClientView{}, tab) != "a" {
			t.Fatal("first leaf not lead")
		}
		executeTestCommand(t, e.manager, "workspace-a", &id, FocusWindowCommand{WindowID: new(WindowID("b"))})
		executeTestCommand(t, e.manager, "workspace-a", &id, SwitchDesktopCommand{DesktopID: "d2"})
		executeTestCommand(t, e.manager, "workspace-a", &id, SwitchDesktopCommand{DesktopID: "desktop-default"})
		r := executeTestCommand(t, e.manager, "workspace-a", &id, ActivateTabCommand{WindowID: "a"})
		if valueOrZero(r.Client.FocusedWindowID) != "b" || tabLeadWindow(*r.Client, tab) != "b" {
			t.Fatalf("focus memory=%+v", r.Client)
		}
	})
	t.Run("Should lead a restored client's focus order with the window it focuses", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		// The durable active tab is the second one, as a reload after a daemon restart finds it:
		// the client registers fresh, with no focus history of its own.
		executeTestCommand(t, e.manager, "workspace-a", nil, ActivateTabCommand{WindowID: "b"})
		view := registerTestClient(t, e.manager, "workspace-a", "restored")
		if valueOrZero(view.FocusedWindowID) != "b" || len(view.FocusOrder) == 0 || view.FocusOrder[0] != "b" {
			t.Fatalf("restored client = %+v, want b focused and leading the focus order", view)
		}
	})
	t.Run("Should lead the focus order with the window a desktop switch focuses", func(t *testing.T) {
		t.Parallel()
		e := threeTabs(t)
		executeTestCommand(t, e.manager, "workspace-a", nil, CreateDesktopCommand{DesktopID: "d2", Name: "Two"})
		openTestWindow(t, e.manager, "workspace-a", nil, "x", "d2")
		id := ClientID("pager")
		registerTestClient(t, e.manager, "workspace-a", id)
		executeTestCommand(t, e.manager, "workspace-a", &id, FocusWindowCommand{WindowID: new(WindowID("a"))})
		r := executeTestCommand(t, e.manager, "workspace-a", &id, SwitchDesktopCommand{DesktopID: "d2"})
		focused := valueOrZero(r.Client.FocusedWindowID)
		if r.Client.ActiveDesktopID != "d2" || focused == "" || r.Client.FocusOrder[0] != focused ||
			!slices.Contains(r.Client.FocusOrder, "a") {
			t.Fatalf("switched client = %+v, want the d2 focus leading and a kept behind it", r.Client)
		}
	})
}
