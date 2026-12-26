package windowmanager

// Suite: window-manager service contracts
// Invariant: public service helpers preserve clone isolation, transient-client locality, lifecycle teardown, and repository CAS.
// Boundary IN: manager service, in-memory adapters, subscriptions, layout documents, and client registration.
// Boundary OUT: HTTP/UDS serialization and durable bbolt encoding.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestLayoutDocumentContract(t *testing.T) {
	// Invariant: legacy document overrides retain the converter's canonical fields and input warnings.
	for _, version := range []uint32{4, 5} {
		for _, item := range []struct {
			name         string
			overrides    string
			deprecations int
		}{
			{name: "absent overrides"},
			{name: "empty overrides", overrides: `,"overrides":{}`},
			{name: "empty shortcuts", overrides: `,"overrides":{"shortcuts":{}}`},
			{
				name: "retired overrides",
				overrides: `,"overrides":{"new_window_policy":"floating","focus_wrap":true,` +
					`"raise_on_focus":42,"snap":{"repeat_ratios":false},"shortcuts":{}}`,
				deprecations: 3,
			},
		} {
			t.Run(fmt.Sprintf("Should keep v%d %s canonical", version, item.name), func(t *testing.T) {
				t.Parallel()
				raw := []byte(fmt.Sprintf(`{
					"version":%d,"workspace_id":"workspace-a",
					"desktops":[{"id":"saved","name":"Saved","order":0,"groups":[],"floating":["w1"],"floating_stacks":[]}],
					"windows":{"w1":{"id":"w1","app":"terminal","desktop_id":"saved","placement":"floating",
						"route":{"pathname":"/terminal/test","search":{}},"nav_stack":[]}}%s
				}`, version, item.overrides))
				var document LayoutDocument
				if err := json.Unmarshal(raw, &document); err != nil {
					t.Fatal(err)
				}
				snapshot, _, err := DecodeSnapshot(raw)
				if err != nil {
					t.Fatal(err)
				}
				warnings := document.InputDeprecations
				if len(warnings) != item.deprecations {
					t.Fatalf("override deprecations = %+v, want %d", warnings, item.deprecations)
				}
				want := snapshot.Overrides
				if !reflect.DeepEqual(document.Overrides, want) {
					t.Fatalf("document overrides = %+v, want converted overrides %+v", document.Overrides, want)
				}
			})
		}
	}

	t.Run("Should round trip two v6 tabs and reject a one-child split atomically (UT-059)", func(t *testing.T) {
		t.Parallel()
		source := threeTabs(t)
		splitTestWindows(t, source, "a", "b")
		document, err := source.manager.ExportLayout(t.Context(), "workspace-a")
		if err != nil {
			t.Fatal(err)
		}
		document.Overrides.FocusWrap = new(true)
		if document.Version != 6 || len(document.Desktops[0].Tabs) != 2 || len(document.Windows) != 3 {
			t.Fatalf("exported document = %+v", document)
		}
		raw, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		var imported LayoutDocument
		if err := json.Unmarshal(raw, &imported); err != nil {
			t.Fatal(err)
		}
		target := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		initial := mustSnapshot(t, target.manager, "workspace-a")
		result, err := target.manager.ReplaceLayout(t.Context(), ReplaceLayoutRequest{
			WorkspaceID: "workspace-a", ExpectedRevision: initial.Revision, Document: imported,
		})
		if err != nil || !result.Applied {
			t.Fatalf("apply = %+v, error = %v", result, err)
		}
		exported, err := target.manager.ExportLayout(t.Context(), "workspace-a")
		if err != nil || !reflect.DeepEqual(exported, document) {
			t.Fatalf("round trip = %+v, error = %v; want %+v", exported, err, document)
		}
		invalid := cloneLayoutDocument(document)
		root := &invalid.Desktops[0].Tabs[0].Root
		root.Children = root.Children[:1]
		root.Weights = []float64{1}
		delete(invalid.Windows, "b")
		validation, err := target.manager.ValidateLayout(t.Context(), "workspace-a", invalid)
		if err != nil || validation.Valid {
			t.Fatalf("invalid validation = %+v, error = %v", validation, err)
		}
		found := false
		for _, diagnostic := range validation.Diagnostics {
			found = found || diagnostic.Code == "topology.split_size"
		}
		if !found {
			t.Fatalf("missing split size diagnostic: %+v", validation)
		}
		_, err = target.manager.ReplaceLayout(t.Context(), ReplaceLayoutRequest{
			WorkspaceID: "workspace-a", ExpectedRevision: result.Snapshot.Revision, Document: invalid,
		})
		if !errors.Is(err, ErrInvalidTopology) {
			t.Fatalf("invalid apply error = %v", err)
		}
		if after := mustSnapshot(t, target.manager, "workspace-a"); !reflect.DeepEqual(after, result.Snapshot) {
			t.Fatalf("invalid apply changed snapshot: %+v", after)
		}
	})

	// Invariant: document decoding preserves the snapshot migration's retired-app and route upgrade.
	t.Run("Should decode v4 retired apps with the snapshot migration rules", func(t *testing.T) {
		t.Parallel()
		raw := []byte(`{
			"version":4,"workspace_id":"workspace-a",
			"desktops":[{"id":"saved","name":"Saved","order":0,"groups":[],"floating":["job","trigger"],"floating_stacks":[]}],
			"windows":{
				"job":{"id":"job","app":"jobs","instance_key":"morning-digest","desktop_id":"saved","placement":"floating","route":{"pathname":"/jobs/morning-digest","search":{}},"nav_stack":[{"pathname":"/jobs","search":{}}]},
				"trigger":{"id":"trigger","app":"triggers","desktop_id":"saved","placement":"floating","route":{"pathname":"/triggers","search":{"event":"session.stopped"}},"nav_stack":[{"pathname":"/triggers/notify","search":{}}]}
			},"overrides":{}
		}`)
		var document LayoutDocument
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		snapshot, _, err := DecodeSnapshot(raw)
		if err != nil {
			t.Fatal(err)
		}
		want := LayoutDocument{
			Version: snapshot.Version, WorkspaceID: snapshot.WorkspaceID,
			Desktops: snapshot.Desktops, Windows: snapshot.Windows, Overrides: snapshot.Overrides,
		}
		if !reflect.DeepEqual(document, want) {
			t.Fatalf("decoded document = %+v; want snapshot migration %+v", document, want)
		}
		job, trigger := document.Windows["job"], document.Windows["trigger"]
		if document.Version != 6 || len(document.Windows) != 2 ||
			job.App != "automations" || job.Route.Pathname != "/automations/jobs/morning-digest" ||
			job.InstanceKey == nil || *job.InstanceKey != "morning-digest" ||
			trigger.App != "automations" || trigger.Route.Pathname != "/automations" ||
			string(trigger.Route.Search["q"]) != `"session.stopped"` ||
			string(trigger.Route.Search["start"]) != `"event"` || trigger.Route.Search["event"] != nil ||
			len(job.NavStack) != 1 || len(trigger.NavStack) != 1 {
			t.Fatalf("upgraded document = %+v", document)
		}
		if job.NavStack[0].Pathname != "/automations" ||
			string(job.NavStack[0].Search["start"]) != `"schedule"` ||
			trigger.NavStack[0].Pathname != "/automations/triggers/notify" {
			t.Fatalf("upgraded navigation stacks = %+v / %+v", job.NavStack, trigger.NavStack)
		}
	})

	// Invariant: exported v4 layouts remain importable without mutating input; this contract suite owns it.
	t.Run("Should validate and replace an exported v4 layout with canonical apps", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		snapshot := validThreeWindowSnapshot()
		document := LayoutDocument{
			Version:     PreviousSnapshotVersion,
			WorkspaceID: "workspace-a",
			Desktops:    snapshot.Desktops,
			Windows:     snapshot.Windows,
		}
		for id, window := range document.Windows {
			window.App = "jobs"
			window.Route = testRoute("/jobs/morning-digest")
			document.Windows[id] = window
		}
		validation, err := environment.manager.ValidateLayout(t.Context(), "workspace-a", document)
		if err != nil || !validation.Valid {
			t.Fatalf("validation=%+v err=%v", validation, err)
		}
		got, err := environment.manager.ReplaceLayout(
			t.Context(),
			ReplaceLayoutRequest{WorkspaceID: "workspace-a", ExpectedRevision: 0, Document: document},
		)
		if err != nil {
			t.Fatal(err)
		}
		if got.Snapshot.Version != SnapshotVersion || len(got.Snapshot.Windows) != len(document.Windows) {
			t.Fatalf("import=%+v", got.Snapshot)
		}
		for id, window := range got.Snapshot.Windows {
			if window.App != "automations" || window.Route.Pathname != "/automations/jobs/morning-digest" {
				t.Fatalf("window=%+v", window)
			}
			if document.Windows[id].App != "jobs" || document.Windows[id].Route.Pathname != "/jobs/morning-digest" {
				t.Fatal("input document mutated")
			}
		}
		if document.Version != PreviousSnapshotVersion {
			t.Fatal("input version mutated")
		}
	})
	// Invariant: validation returns the file's v6 routes and history independently of live windows.
	for _, version := range []uint32{5, 6} {
		t.Run(
			fmt.Sprintf("Should return canonical v%d input without substituting live routes", version),
			func(t *testing.T) {
				t.Parallel()
				environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
				openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
				executeTestCommand(t, environment.manager, "workspace-a", nil, NavigateWindowCommand{
					WindowID: "w1", Route: testRoute("/live"),
				})
				before := mustSnapshot(t, environment.manager, "workspace-a")
				desktop := `{"id":"saved","name":"Saved","order":0,"groups":[],"floating":["w1"],"floating_stacks":[]}`
				binding := `"placement":"floating"`
				if version == 6 {
					binding = `"tab_id":"tab-w1"`
					desktop = `{"id":"saved","name":"Saved","order":0,"active_tab_id":"tab-w1",` +
						`"tabs":[{"id":"tab-w1","pinned":false,"root":{"id":"leaf-w1","kind":"leaf","window_id":"w1"}}]}`
				}
				raw := fmt.Sprintf(`{"version":%d,"workspace_id":"workspace-a","desktops":[%s],
				"windows":{"w1":{"id":"w1","app":"loops","desktop_id":"saved",%s,
				"route":{"pathname":"/imported","search":{"source":"file"}},
				"nav_stack":[{"pathname":"/import-history","search":{"source":"file"}}]}},"overrides":{}}`, version, desktop, binding)
				var document LayoutDocument
				if err := json.Unmarshal([]byte(raw), &document); err != nil {
					t.Fatal(err)
				}
				validation, err := environment.manager.ValidateLayout(t.Context(), "workspace-a", document)
				if err != nil || !validation.Valid || validation.Document == nil {
					t.Fatalf("validation=%+v error=%v", validation, err)
				}
				canonical, err := json.Marshal(validation.Document)
				if err != nil {
					t.Fatal(err)
				}
				want, err := json.Marshal(document)
				if err != nil {
					t.Fatal(err)
				}
				if validation.Document.Version != SnapshotVersion || !bytes.Equal(canonical, want) {
					t.Fatalf("canonical document=%s want=%s", canonical, want)
				}
				if after := mustSnapshot(t, environment.manager, "workspace-a"); !reflect.DeepEqual(after, before) {
					t.Fatal("validation changed live layout state")
				}
			},
		)
	}
	t.Run(
		"Should export immutable documents, validate diagnostics, and replace through normal revision CAS",
		func(t *testing.T) {
			t.Parallel()
			environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
			opened := openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
			document, err := environment.manager.ExportLayout(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("ExportLayout() error = %v", err)
			}
			validation, err := environment.manager.ValidateLayout(t.Context(), "workspace-a", document)
			if err != nil || !validation.Valid || len(validation.Diagnostics) != 0 {
				t.Fatalf("ValidateLayout(valid) = %+v, error = %v", validation, err)
			}

			document.Desktops[0].Name = "Tampered"
			document.Windows["w1"].Route.Search["tampered"] = []byte(`true`)
			document.Windows["w1"] = Window{}
			current, err := environment.manager.Snapshot(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("Snapshot() error = %v", err)
			}
			if current.Desktops[0].Name == "Tampered" || current.Windows["w1"].ID == "" ||
				current.Windows["w1"].Route.Search["tampered"] != nil {
				t.Fatal("exported document aliases the durable snapshot")
			}

			clean, err := environment.manager.ExportLayout(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("second ExportLayout() error = %v", err)
			}
			noOp, err := environment.manager.ReplaceLayout(
				t.Context(),
				ReplaceLayoutRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: opened.Snapshot.Revision,
					Document:         clean,
				},
			)
			if err != nil || noOp.Applied {
				t.Fatalf("ReplaceLayout(no-op) applied = %v, error = %v", noOp.Applied, err)
			}
			clean.Desktops[0].Name = "Primary"
			replaced, err := environment.manager.ReplaceLayout(
				t.Context(),
				ReplaceLayoutRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: opened.Snapshot.Revision,
					Document:         clean,
				},
			)
			if err != nil || !replaced.Applied || replaced.Snapshot.Desktops[0].Name != "Primary" {
				t.Fatalf("ReplaceLayout(changed) = %+v, error = %v", replaced, err)
			}

			mismatched := clean
			mismatched.WorkspaceID = "workspace-b"
			validation, err = environment.manager.ValidateLayout(t.Context(), "workspace-a", mismatched)
			if err != nil || validation.Valid || len(validation.Diagnostics) != 1 ||
				validation.Diagnostics[0].Code != "topology.workspace_mismatch" {
				t.Fatalf("ValidateLayout(mismatch) = %+v, error = %v", validation, err)
			}
			invalidConfig := clean
			historyLimit := 0
			invalidConfig.Overrides.HistoryLimit = &historyLimit
			validation, err = environment.manager.ValidateLayout(t.Context(), "workspace-a", invalidConfig)
			if err != nil || validation.Valid || len(validation.Diagnostics) != 1 ||
				validation.Diagnostics[0].Code != "config.invalid" {
				t.Fatalf("ValidateLayout(config) = %+v, error = %v", validation, err)
			}
			invalidTopology := clean
			invalidTopology.Desktops = nil
			invalidTopology.Windows = map[WindowID]Window{}
			validation, err = environment.manager.ValidateLayout(t.Context(), "workspace-a", invalidTopology)
			if err != nil || validation.Valid || len(validation.Diagnostics) == 0 {
				t.Fatalf("ValidateLayout(topology) = %+v, error = %v", validation, err)
			}
		},
	)

	t.Run(
		"Should preserve current routes for survivors and accept document routes for new windows",
		func(t *testing.T) {
			t.Parallel()
			environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
			opened := openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
			navigated := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				NavigateWindowCommand{
					WindowID: "w1",
					Route:    RouteIntent{Pathname: "/current", Search: RouteSearch{"tab": []byte(`"one"`)}},
				},
			)
			document, err := environment.manager.ExportLayout(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("ExportLayout() error = %v", err)
			}
			existing := document.Windows["w1"]
			existing.Route = testRoute("/document-stale")
			document.Windows["w1"] = existing
			document.Windows["w2"] = Window{
				ID: "w2", App: "New", Route: testRoute("/document-new"),
				DesktopID: "desktop-default", TabID: "tab-w2",
			}
			document.Desktops[0].Tabs = append(
				document.Desktops[0].Tabs,
				Tab{ID: "tab-w2", Root: LayoutNode{ID: "leaf-w2", Kind: NodeKindLeaf, WindowID: new(WindowID("w2"))}},
			)
			document.Desktops[0].Name = "Applied"
			replaced, err := environment.manager.ReplaceLayout(
				t.Context(),
				ReplaceLayoutRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: navigated.Snapshot.Revision,
					Document:         document,
				},
			)
			if err != nil {
				t.Fatalf("ReplaceLayout() error = %v", err)
			}
			if replaced.Snapshot.Windows["w1"].Route.Pathname != "/current" ||
				replaced.Snapshot.Windows["w2"].Route.Pathname != "/document-new" {
				t.Fatalf("replaced routes = %+v", replaced.Snapshot.Windows)
			}
			if len(replaced.Snapshot.History.Undo) != len(opened.Snapshot.History.Undo)+1 {
				t.Fatalf("replace history = %+v", replaced.Snapshot.History)
			}
		})

	t.Run("Should preserve current routes while applying a declarative layout resource", func(t *testing.T) {
		t.Parallel()
		registry := &testLayoutRegistry{}
		manager := newTestManagerWithRegistry(t, registry)
		openTestWindow(t, manager, "workspace-a", nil, "w1", "desktop-default")
		navigated := executeTestCommand(
			t,
			manager,
			"workspace-a",
			nil,
			NavigateWindowCommand{WindowID: "w1", Route: testRoute("/current")},
		)
		document, err := manager.ExportLayout(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("ExportLayout() error = %v", err)
		}
		window := document.Windows["w1"]
		window.Route = testRoute("/resource-stale")
		document.Windows["w1"] = window
		document.Desktops[0].Name = "Resource"
		registry.resources = []LayoutResource{{ID: "resource", Document: document}}
		applied, err := manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID:      "workspace-a",
				ExpectedRevision: navigated.Snapshot.Revision,
				Payload:          ArrangeLayoutCommand{ResourceID: "resource"},
			},
		)
		if err != nil {
			t.Fatalf("Execute(resource) error = %v", err)
		}
		if applied.Snapshot.Windows["w1"].Route.Pathname != "/current" {
			t.Fatalf("resource-applied route = %+v", applied.Snapshot.Windows["w1"].Route)
		}
	})

	t.Run("Should clone layout resources and surface registry failures", func(t *testing.T) {
		t.Parallel()
		document := defaultTestDocument("workspace-a")
		registry := &testLayoutRegistry{
			resources: []LayoutResource{
				{ID: "focus", DisplayName: "Focus", ParticipantSlots: []WindowID{"slot-1"}, Document: document},
			},
		}
		manager := newTestManagerWithRegistry(t, registry)
		resources, err := manager.LayoutResources(t.Context(), "workspace-a")
		if err != nil || len(resources) != 1 {
			t.Fatalf("LayoutResources() = %+v, error = %v", resources, err)
		}
		resources[0].Document.Desktops[0].Name = "Tampered"
		resources[0].Document.Windows["injected"] = Window{ID: "injected"}
		resources[0].ParticipantSlots[0] = "tampered"
		if registry.resources[0].Document.Desktops[0].Name == "Tampered" ||
			len(registry.resources[0].Document.Windows) != len(document.Windows) ||
			registry.resources[0].ParticipantSlots[0] != "slot-1" {
			t.Fatal("layout resources alias registry-owned data")
		}

		registryError := errors.New("registry unavailable")
		registry.listErr = registryError
		if _, err := manager.LayoutResources(t.Context(), "workspace-a"); !errors.Is(err, registryError) {
			t.Fatalf("LayoutResources() error = %v, want registry error identity", err)
		}
	})

	t.Run("Should apply valid resources and reject invalid or mixed resources without writes", func(t *testing.T) {
		t.Parallel()
		valid := defaultTestDocument("workspace-a")
		valid.Desktops[0].Name = "Resource Desktop"
		invalid := cloneLayoutDocument(valid)
		invalid.Desktops = nil
		registry := &testLayoutRegistry{resources: []LayoutResource{
			{ID: "focus", Document: valid},
			{ID: "invalid", Document: invalid},
		}}
		manager := newTestManagerWithRegistry(t, registry)

		preview, err := manager.Preview(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a", Payload: ArrangeLayoutCommand{ResourceID: "focus"},
		})
		if err != nil || !preview.Changed || preview.Snapshot.Desktops[0].Name != "Resource Desktop" {
			t.Fatalf("Preview(resource) = %+v, error = %v", preview, err)
		}
		unchanged, err := manager.Snapshot(t.Context(), "workspace-a")
		if err != nil || unchanged.Revision != 0 || unchanged.Desktops[0].Name != defaultDesktopName {
			t.Fatalf("Snapshot(after preview) = %+v, error = %v", unchanged, err)
		}

		applied, err := manager.Execute(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a", Payload: ArrangeLayoutCommand{ResourceID: "focus"},
		})
		if err != nil || !applied.Applied || applied.Snapshot.Revision != 1 ||
			applied.Snapshot.Desktops[0].Name != "Resource Desktop" ||
			len(applied.Snapshot.History.Undo) != 1 ||
			applied.Snapshot.History.Undo[0].CommandID != CommandLayoutArrange {
			t.Fatalf("Execute(resource) = %+v, error = %v", applied, err)
		}

		invalidCommands := []struct {
			name         string
			payload      ArrangeLayoutCommand
			wantSentinel error
			wantTopology bool
		}{
			{
				name: "invalid topology", payload: ArrangeLayoutCommand{ResourceID: "invalid"},
				wantSentinel: ErrInvalidTopology, wantTopology: true,
			},
			{
				name: "mixed fields",
				payload: ArrangeLayoutCommand{
					ResourceID: "focus", DesktopID: "desktop-default",
				},
				wantSentinel: ErrInvalidCommand,
			},
		}
		for _, test := range invalidCommands {
			t.Run(test.name, func(t *testing.T) {
				request := CommandRequest{WorkspaceID: "workspace-a", ExpectedRevision: 1, Payload: test.payload}
				if _, previewErr := manager.Preview(t.Context(), request); !errors.Is(previewErr, test.wantSentinel) {
					t.Fatalf("Preview(resource) error = %v, want %v", previewErr, test.wantSentinel)
				}
				_, executeErr := manager.Execute(t.Context(), request)
				if !errors.Is(executeErr, test.wantSentinel) {
					t.Fatalf("Execute(resource) error = %v, want %v", executeErr, test.wantSentinel)
				}
				topologyErr, topologyErrMatched := errors.AsType[*TopologyError](executeErr)
				if topologyErrMatched != test.wantTopology {
					t.Fatalf("Execute(resource) topology error = %v, want %v", topologyErr, test.wantTopology)
				}
			})
		}
		afterFailure, err := manager.Snapshot(t.Context(), "workspace-a")
		if err != nil || afterFailure.Revision != 1 || len(afterFailure.History.Undo) != 1 {
			t.Fatalf("Snapshot(after invalid resources) = %+v, error = %v", afterFailure, err)
		}
	})
}

func TestClientLifecycle(t *testing.T) {
	t.Run("Should keep tab activation previews isolated from the live client view", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
		openTestWindow(t, environment.manager, "workspace-a", nil, "w2", "desktop-default")
		clientID := ClientID("client-a")
		before := registerTestClient(t, environment.manager, "workspace-a", clientID)
		preview, err := environment.manager.Preview(t.Context(), CommandRequest{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: 2,
			ClientID:         &clientID,
			Payload:          FocusWindowCommand{WindowID: new(WindowID("w2"))},
		})
		if err != nil {
			t.Fatalf("Preview(focus stack tab) error = %v", err)
		}
		if preview.Client == nil ||
			preview.Client.ActiveTab["desktop-default"] != preview.Snapshot.Windows["w2"].TabID {
			t.Fatalf("Preview(focus stack tab) = %+v", preview)
		}
		clients, err := environment.manager.Clients(t.Context(), "workspace-a")
		if err != nil || len(clients) != 1 {
			t.Fatalf("Clients(after preview) = %+v, error = %v", clients, err)
		}
		if !reflect.DeepEqual(clients[0].ActiveTab, before.ActiveTab) {
			t.Fatalf("live stack activation = %+v, want %+v", clients[0].ActiveTab, before.ActiveTab)
		}
		encoded, err := json.Marshal(clients[0])
		if err != nil {
			t.Fatalf("json.Marshal(client) error = %v", err)
		}
		if !strings.Contains(string(encoded), `"active_tab":`) {
			t.Fatalf("client JSON omitted required stack activation map: %s", encoded)
		}
	})

	t.Run(
		"Should keep preview local, order clients deterministically, and unregister transient state",
		func(t *testing.T) {
			t.Parallel()
			var observedWorkspace WorkspaceID
			var observedClient ClientID
			environment := newTestEnvironmentWithOptions(
				t,
				DefaultConfig(),
				[]WorkspaceID{"workspace-a"},
				WithClientUnregisteredObserver(
					func(_ context.Context, workspaceID WorkspaceID, clientID ClientID) error {
						observedWorkspace = workspaceID
						observedClient = clientID
						return nil
					},
				),
			)
			created := executeTestCommand(
				t,
				environment.manager,
				"workspace-a",
				nil,
				CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
			)
			generated, err := environment.manager.RegisterClient(
				t.Context(),
				ClientRegistration{WorkspaceID: "workspace-a", ActiveDesktopID: "d2"},
			)
			if err != nil || generated.ClientID == "" || generated.ActiveDesktopID != "d2" ||
				generated.PresentationRevision != 1 {
				t.Fatalf("RegisterClient(generated) = %+v, error = %v", generated, err)
			}
			explicit := registerTestClient(t, environment.manager, "workspace-a", "client-b")
			if explicit.ActiveDesktopID != "desktop-default" || explicit.PresentationRevision != 1 {
				t.Fatalf("explicit client = %+v", explicit)
			}
			if _, err := environment.manager.RegisterClient(
				t.Context(),
				ClientRegistration{WorkspaceID: "workspace-a", ClientID: "bad", ActiveDesktopID: "missing"},
			); !errors.Is(
				err,
				ErrDesktopNotFound,
			) {
				t.Fatalf("RegisterClient(missing desktop) error = %v", err)
			}

			clientID := explicit.ClientID
			preview, err := environment.manager.Preview(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: created.Snapshot.Revision,
					ClientID:         &clientID,
					Payload:          SwitchDesktopCommand{DesktopID: "d2"},
				},
			)
			if err != nil || !preview.Changed || preview.Client == nil || preview.Client.ActiveDesktopID != "d2" ||
				preview.Snapshot.Revision != created.Snapshot.Revision {
				t.Fatalf("Preview(switch) = %+v, error = %v", preview, err)
			}
			clients, err := environment.manager.Clients(t.Context(), "workspace-a")
			if err != nil || len(clients) != 2 || clients[0].ClientID >= clients[1].ClientID {
				t.Fatalf("Clients() = %+v, error = %v", clients, err)
			}
			for _, client := range clients {
				if client.ClientID == clientID && client.ActiveDesktopID != "desktop-default" {
					t.Fatal("presentation preview mutated live client state")
				}
			}
			if _, err := environment.manager.Execute(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: created.Snapshot.Revision,
					Payload:          SwitchDesktopCommand{DesktopID: "d2"},
				},
			); !errors.Is(
				err,
				ErrClientNotFound,
			) {
				t.Fatalf("Execute(switch without client) error = %v", err)
			}
			missingClient := ClientID("missing")
			if _, err := environment.manager.Preview(
				t.Context(),
				CommandRequest{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: created.Snapshot.Revision,
					ClientID:         &missingClient,
					Payload:          SwitchDesktopCommand{DesktopID: "d2"},
				},
			); !errors.Is(
				err,
				ErrClientNotFound,
			) {
				t.Fatalf("Preview(missing client) error = %v", err)
			}

			subscription, err := environment.manager.Subscribe(
				t.Context(),
				SubscriptionRequest{
					WorkspaceID:   "workspace-a",
					AfterRevision: created.Snapshot.Revision,
					ClientID:      &clientID,
				},
			)
			if err != nil {
				t.Fatalf("Subscribe(client) error = %v", err)
			}
			subscription = trackSubscription(t, subscription)
			fence := subscription.Fence()
			if fence.Client == nil || fence.Client.ClientID != clientID ||
				fence.Client.PresentationRevision != 1 {
				t.Fatalf("client fence = %+v", fence.Client)
			}
			refreshed, err := environment.manager.RegisterClient(
				t.Context(),
				ClientRegistration{
					WorkspaceID:     "workspace-a",
					ClientID:        clientID,
					ActiveDesktopID: "d2",
				},
			)
			if err != nil || refreshed.ActiveDesktopID != "d2" ||
				refreshed.PresentationRevision != 2 {
				t.Fatalf("RegisterClient(refresh) = %+v, error = %v", refreshed, err)
			}
			refreshUpdate := <-subscription.Updates()
			if refreshUpdate.Client == nil || refreshUpdate.Event != nil ||
				refreshUpdate.Client.PresentationRevision != 2 {
				t.Fatalf("refresh update = %+v", refreshUpdate)
			}
			noOpRefresh, err := environment.manager.RegisterClient(
				t.Context(),
				ClientRegistration{
					WorkspaceID: "workspace-a",
					ClientID:    clientID,
				},
			)
			if err != nil || noOpRefresh.ActiveDesktopID != "d2" ||
				noOpRefresh.PresentationRevision != 2 {
				t.Fatalf("RegisterClient(no-op refresh) = %+v, error = %v", noOpRefresh, err)
			}
			select {
			case update := <-subscription.Updates():
				t.Fatalf("no-op refresh update = %+v", update)
			default:
			}
			if err := environment.manager.UnregisterClient(t.Context(), "workspace-a", clientID); err != nil {
				t.Fatalf("UnregisterClient() error = %v", err)
			}
			if observedWorkspace != "workspace-a" || observedClient != clientID {
				t.Fatalf(
					"client unregister observer = (%q, %q), want (%q, %q)",
					observedWorkspace,
					observedClient,
					WorkspaceID("workspace-a"),
					clientID,
				)
			}
			if _, open := <-subscription.Updates(); open ||
				!errors.Is(subscription.Err(), ErrClientNotFound) {
				t.Fatalf("unregistered subscription open = %v, error = %v", open, subscription.Err())
			}
			if err := environment.manager.UnregisterClient(
				t.Context(),
				"workspace-a",
				clientID,
			); !errors.Is(
				err,
				ErrClientNotFound,
			) {
				t.Fatalf("second UnregisterClient() error = %v", err)
			}
		},
	)

	t.Run("Should bind attachment tokens and palette context to one workspace client", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		registered, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a",
			ClientID:    "client-shell",
			Kind:        ClientKindShell,
			Context: ClientContextInput{
				WorkspaceTrusted:    true,
				FocusedSessionState: "waiting",
			},
		})
		if err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		if registered.AttachmentToken == "" || registered.Kind != ClientKindShell ||
			registered.ContextRevision != 1 || !registered.PaletteContext.ShellDesktop ||
			!registered.PaletteContext.WorkspaceTrusted {
			t.Fatalf("registered client = %+v", registered)
		}
		if err := environment.manager.AuthorizeClient(
			t.Context(), "workspace-a", "client-shell", registered.AttachmentToken,
		); err != nil {
			t.Fatalf("AuthorizeClient(valid) error = %v", err)
		}
		if err := environment.manager.AuthorizeClient(
			t.Context(), "workspace-a", "client-shell", "forged",
		); !errors.Is(err, ErrClientUnauthorized) {
			t.Fatalf("AuthorizeClient(forged) error = %v", err)
		}
		clients, err := environment.manager.Clients(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Clients() error = %v", err)
		}
		if len(clients) != 1 || clients[0].AttachmentToken != "" {
			t.Fatalf("listed clients = %+v, want token-free projection", clients)
		}
		updated, err := environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
			WorkspaceID: "workspace-a",
			ClientID:    "client-shell",
			Context: ClientContextInput{
				ScopeGlobal:         true,
				WorkspaceTrusted:    true,
				FocusedSessionState: "running",
			},
		})
		if err != nil {
			t.Fatalf("UpdateClientContext() error = %v", err)
		}
		if updated.ContextRevision != 2 || updated.PresentationRevision != 2 ||
			!updated.PaletteContext.ScopeGlobal || updated.PaletteContext.FocusedSessionState != "running" {
			t.Fatalf("updated context = %+v", updated)
		}
		rotated, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a", ClientID: "client-shell", Kind: ClientKindShell,
			Context: ClientContextInput{ScopeGlobal: true, WorkspaceTrusted: true, FocusedSessionState: "running"},
		})
		if err != nil {
			t.Fatalf("RegisterClient(rotation) error = %v", err)
		}
		if rotated.AttachmentToken == registered.AttachmentToken {
			t.Fatal("registration did not rotate the attachment token")
		}
		if err := environment.manager.AuthorizeClient(
			t.Context(), "workspace-a", "client-shell", registered.AttachmentToken,
		); !errors.Is(err, ErrClientUnauthorized) {
			t.Fatalf("AuthorizeClient(rotated old token) error = %v", err)
		}
	})

	t.Run("Should isolate shell-owned global shortcut truth and reject browser reports", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		for _, registration := range []ClientRegistration{
			{WorkspaceID: "workspace-a", ClientID: "shell-a", Kind: ClientKindShell},
			{WorkspaceID: "workspace-a", ClientID: "shell-b", Kind: ClientKindShell},
			{WorkspaceID: "workspace-a", ClientID: "browser-a", Kind: ClientKindBrowser},
		} {
			if _, err := environment.manager.RegisterClient(t.Context(), registration); err != nil {
				t.Fatalf("RegisterClient(%s) error = %v", registration.ClientID, err)
			}
		}
		reported := []GlobalShortcutRegistration{{
			CommandID:     DefaultGlobalSummonCommandID,
			IntendedChord: DefaultGlobalSummonChord,
			ActiveChord:   DefaultGlobalSummonChord,
			Status:        GlobalShortcutRegistered,
		}}
		updated, err := environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Context:     ClientContextInput{GlobalShortcuts: reported},
		})
		if err != nil {
			t.Fatalf("UpdateClientContext(shell-a) error = %v", err)
		}
		if !reflect.DeepEqual(updated.GlobalShortcuts, reported) || updated.ContextRevision != 2 {
			t.Fatalf("shell-a update = %+v", updated)
		}
		_, err = environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-b",
			Context: ClientContextInput{GlobalShortcuts: []GlobalShortcutRegistration{{
				CommandID:     DefaultGlobalSummonCommandID,
				IntendedChord: DefaultGlobalSummonChord,
				ActiveChord:   "meta+alt+Space",
				Status:        GlobalShortcutRegistered,
			}}},
		})
		if !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("UpdateClientContext(mismatched registered chord) error = %v", err)
		}
		clients, err := environment.manager.Clients(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Clients() error = %v", err)
		}
		for _, client := range clients {
			if client.ClientID != "shell-a" && len(client.GlobalShortcuts) != 0 {
				t.Fatalf("client %q leaked registrations = %+v", client.ClientID, client.GlobalShortcuts)
			}
		}
		_, err = environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
			WorkspaceID: "workspace-a",
			ClientID:    "browser-a",
			Context:     ClientContextInput{GlobalShortcuts: reported},
		})
		if !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("UpdateClientContext(browser-a) error = %v, want ErrInvalidCommand", err)
		}
	})

	t.Run("Should persist global shortcuts supplied at RegisterClient", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		reported := []GlobalShortcutRegistration{{
			CommandID:     DefaultGlobalSummonCommandID,
			IntendedChord: DefaultGlobalSummonChord,
			ActiveChord:   DefaultGlobalSummonChord,
			Status:        GlobalShortcutRegistered,
		}}
		registered, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Kind:        ClientKindShell,
			Context:     ClientContextInput{GlobalShortcuts: reported},
		})
		if err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		if !reflect.DeepEqual(registered.GlobalShortcuts, reported) {
			t.Fatalf("registered GlobalShortcuts = %+v, want %+v", registered.GlobalShortcuts, reported)
		}
		clients, err := environment.manager.Clients(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Clients() error = %v", err)
		}
		if len(clients) != 1 || !reflect.DeepEqual(clients[0].GlobalShortcuts, reported) {
			t.Fatalf("listed clients = %+v", clients)
		}
		clientID := registered.ClientID
		subscription, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a",
			ClientID:    &clientID,
		})
		if err != nil {
			t.Fatalf("Subscribe() error = %v", err)
		}
		subscription = trackSubscription(t, subscription)
		fence := subscription.Fence()
		if fence.Client == nil || !reflect.DeepEqual(fence.Client.GlobalShortcuts, reported) {
			t.Fatalf("fence GlobalShortcuts = %+v, want %+v", fence.Client, reported)
		}
		if _, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Kind:        ClientKindShell,
			Context:     ClientContextInput{GlobalShortcuts: reported},
		}); err != nil {
			t.Fatalf("RegisterClient(no-op shortcuts) error = %v", err)
		}
		select {
		case update := <-subscription.Updates():
			t.Fatalf("no-op shortcut refresh update = %+v", update)
		default:
		}
		changed := []GlobalShortcutRegistration{{
			CommandID:     DefaultGlobalSummonCommandID,
			IntendedChord: DefaultGlobalSummonChord,
			Status:        GlobalShortcutFailedInUse,
			Reason:        "unavailable — in use by another application",
		}}
		refreshed, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Kind:        ClientKindShell,
			Context:     ClientContextInput{GlobalShortcuts: changed},
		})
		if err != nil {
			t.Fatalf("RegisterClient(changed shortcuts) error = %v", err)
		}
		if !reflect.DeepEqual(refreshed.GlobalShortcuts, changed) {
			t.Fatalf("refreshed GlobalShortcuts = %+v, want %+v", refreshed.GlobalShortcuts, changed)
		}
		update := <-subscription.Updates()
		if update.Client == nil || update.Event != nil ||
			!reflect.DeepEqual(update.Client.GlobalShortcuts, changed) {
			t.Fatalf("shortcut refresh update = %+v", update)
		}
		if _, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a",
			ClientID:    "browser-a",
			Kind:        ClientKindBrowser,
			Context:     ClientContextInput{GlobalShortcuts: reported},
		}); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("RegisterClient(browser) error = %v, want ErrInvalidCommand", err)
		}
	})

	t.Run("Should reject context changes once a context revision reaches the wire maximum", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		if _, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a", ClientID: "shell-a", Kind: ClientKindShell,
		}); err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		environment.manager.mu.Lock()
		view := environment.manager.clients["workspace-a"]["shell-a"]
		view.ContextRevision = MaxWireRevision
		environment.manager.clients["workspace-a"]["shell-a"] = view
		environment.manager.mu.Unlock()
		_, err := environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Context: ClientContextInput{GlobalShortcuts: []GlobalShortcutRegistration{{
				CommandID:     DefaultGlobalSummonCommandID,
				IntendedChord: DefaultGlobalSummonChord,
				ActiveChord:   DefaultGlobalSummonChord,
				Status:        GlobalShortcutRegistered,
			}}},
		})
		if !errors.Is(err, ErrContextRevisionExhausted) {
			t.Fatalf("UpdateClientContext(exhausted) error = %v, want ErrContextRevisionExhausted", err)
		}
	})

	t.Run("Should observe only changed global shortcut failures with their client scope", func(t *testing.T) {
		t.Parallel()
		type observedFailure struct {
			workspaceID  WorkspaceID
			clientID     ClientID
			registration GlobalShortcutRegistration
		}
		observed := make([]observedFailure, 0, 2)
		environment := newTestEnvironmentWithOptions(
			t,
			DefaultConfig(),
			[]WorkspaceID{"workspace-a"},
			WithGlobalShortcutFailureObserver(func(
				_ context.Context,
				workspaceID WorkspaceID,
				clientID ClientID,
				registration GlobalShortcutRegistration,
			) {
				observed = append(observed, observedFailure{
					workspaceID: workspaceID, clientID: clientID, registration: registration,
				})
			}),
		)
		failure := GlobalShortcutRegistration{
			CommandID:     DefaultGlobalSummonCommandID,
			IntendedChord: DefaultGlobalSummonChord,
			Status:        GlobalShortcutFailedInUse,
			Reason:        "unavailable — in use by another application",
		}
		if _, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Kind:        ClientKindShell,
			Context:     ClientContextInput{GlobalShortcuts: []GlobalShortcutRegistration{failure}},
		}); err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		for attempt := range 2 {
			if _, err := environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
				WorkspaceID: "workspace-a",
				ClientID:    "shell-a",
				Context:     ClientContextInput{GlobalShortcuts: []GlobalShortcutRegistration{failure}},
			}); err != nil {
				t.Fatalf("UpdateClientContext(attempt %d) error = %v", attempt+1, err)
			}
		}
		if len(observed) != 1 || observed[0].workspaceID != "workspace-a" ||
			observed[0].clientID != "shell-a" || !reflect.DeepEqual(observed[0].registration, failure) {
			t.Fatalf("observed failures = %+v", observed)
		}

		failure.Reason = "accelerator reserved by the operating system"
		if _, err := environment.manager.UpdateClientContext(t.Context(), ClientContextUpdate{
			WorkspaceID: "workspace-a",
			ClientID:    "shell-a",
			Context:     ClientContextInput{GlobalShortcuts: []GlobalShortcutRegistration{failure}},
		}); err != nil {
			t.Fatalf("UpdateClientContext(changed reason) error = %v", err)
		}
		if len(observed) != 2 || !reflect.DeepEqual(observed[1].registration, failure) {
			t.Fatalf("observed changed failure = %+v", observed)
		}
	})

	t.Run("Should correlate one client command channel and fail pending work on disconnect", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		if _, err := environment.manager.RegisterClient(t.Context(), ClientRegistration{
			WorkspaceID: "workspace-a", ClientID: "client-shell", Kind: ClientKindShell,
		}); err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		connection, err := environment.manager.AttachClientCommands(
			t.Context(), "workspace-a", "client-shell",
		)
		if err != nil {
			t.Fatalf("AttachClientCommands() error = %v", err)
		}
		t.Cleanup(func() {
			if err := connection.Close(); err != nil {
				t.Errorf("ClientCommandConnection.Close() error = %v", err)
			}
		})
		terminal := make(chan ClientCommandResponse, 1)
		dispatchErrors := make(chan error, 1)
		go func() {
			response, dispatchErr := environment.manager.DispatchClientCommand(
				t.Context(), "workspace-a", "client-shell",
				ClientCommand{CommandID: "inv-1", Op: "palette.open", Payload: json.RawMessage(`{"query":"go"}`)},
			)
			terminal <- response
			dispatchErrors <- dispatchErr
		}()
		command := <-connection.Commands()
		if command.CommandID != "inv-1" || command.Op != "palette.open" {
			t.Fatalf("client command = %+v", command)
		}
		if err := connection.Resolve(ClientCommandResponse{
			CommandID: "inv-1", Status: ClientCommandAcknowledged,
		}); err != nil {
			t.Fatalf("Resolve(ack) error = %v", err)
		}
		if err := connection.Resolve(ClientCommandResponse{
			CommandID: "inv-1", Status: ClientCommandCompleted, Result: json.RawMessage(`{"opened":true}`),
		}); err != nil {
			t.Fatalf("Resolve(result) error = %v", err)
		}
		if err := <-dispatchErrors; err != nil {
			t.Fatalf("DispatchClientCommand() error = %v", err)
		}
		if response := <-terminal; string(response.Result) != `{"opened":true}` {
			t.Fatalf("terminal response = %+v", response)
		}

		pendingErrors := make(chan error, 1)
		go func() {
			_, dispatchErr := environment.manager.DispatchClientCommand(
				t.Context(), "workspace-a", "client-shell",
				ClientCommand{CommandID: "inv-2", Op: "window.close"},
			)
			pendingErrors <- dispatchErr
		}()
		<-connection.Commands()
		if err := connection.Close(); err != nil {
			t.Fatalf("ClientCommandConnection.Close() error = %v", err)
		}
		if err := <-pendingErrors; !errors.Is(err, ErrClientDisconnected) {
			t.Fatalf("pending dispatch error = %v, want ErrClientDisconnected", err)
		}
	})

	t.Run("Should reject changes once a presentation revision reaches the wire maximum", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		created := executeTestCommand(
			t,
			environment.manager,
			"workspace-a",
			nil,
			CreateDesktopCommand{DesktopID: "d2", Name: "Two"},
		)
		clientID := ClientID("client-max")
		if _, err := environment.manager.RegisterClient(
			t.Context(),
			ClientRegistration{
				WorkspaceID: "workspace-a", ClientID: clientID, ActiveDesktopID: "d2",
			},
		); err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		environment.manager.mu.Lock()
		view := environment.manager.clients["workspace-a"][clientID]
		view.PresentationRevision = MaxWireRevision
		environment.manager.clients["workspace-a"][clientID] = view
		environment.manager.mu.Unlock()
		subscription, err := environment.manager.Subscribe(t.Context(), SubscriptionRequest{
			WorkspaceID: "workspace-a", AfterRevision: created.Snapshot.Revision, ClientID: &clientID,
		})
		if err != nil {
			t.Fatalf("Subscribe() error = %v", err)
		}
		subscription = trackSubscription(t, subscription)
		if subscription.Fence().Client == nil ||
			subscription.Fence().Client.PresentationRevision != MaxWireRevision {
			t.Fatalf("maximum client fence = %+v", subscription.Fence().Client)
		}

		if _, err := environment.manager.RegisterClient(
			t.Context(),
			ClientRegistration{
				WorkspaceID:     "workspace-a",
				ClientID:        clientID,
				ActiveDesktopID: "desktop-default",
			},
		); !errors.Is(err, ErrPresentationRevisionExhausted) {
			t.Fatalf("RegisterClient(exhausted) error = %v", err)
		}
		if _, err := environment.manager.Execute(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a", ExpectedRevision: created.Snapshot.Revision,
			ClientID: &clientID,
			Payload:  SwitchDesktopCommand{DesktopID: "desktop-default"},
		}); !errors.Is(err, ErrPresentationRevisionExhausted) {
			t.Fatalf("Execute(desktop.switch exhausted) error = %v", err)
		}
		if _, err := environment.manager.Execute(t.Context(), CommandRequest{
			WorkspaceID: "workspace-a", ExpectedRevision: created.Snapshot.Revision,
			Payload: DeleteDesktopCommand{DesktopID: "d2", DestinationID: new(DesktopID("desktop-default"))},
		}); !errors.Is(err, ErrPresentationRevisionExhausted) {
			t.Fatalf("Execute(desktop.delete exhausted) error = %v", err)
		}
		requireNoSubscriptionUpdate(t, subscription, "exhausted presentation revision")
		snapshot, err := environment.manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Snapshot() error = %v", err)
		}
		if snapshot.Revision != created.Snapshot.Revision ||
			len(environment.repository.Commits("workspace-a")) != 1 {
			t.Fatalf(
				"exhausted revision wrote topology: revision=%d commits=%d",
				snapshot.Revision,
				len(environment.repository.Commits("workspace-a")),
			)
		}
		if _, exists := desktopIndexByID(&snapshot, "d2"); !exists {
			t.Fatal("exhausted revision deleted desktop")
		}
	})
}

func TestServiceLifecycle(t *testing.T) {
	t.Run("Should reject invalid context and command envelopes and close idempotently", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := environment.manager.Snapshot(canceled, "workspace-a"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Snapshot(canceled) error = %v", err)
		}
		if _, err := environment.manager.Snapshot(t.Context(), " "); !errors.Is(err, ErrWorkspaceNotFound) {
			t.Fatalf("Snapshot(empty workspace) error = %v", err)
		}
		if _, err := environment.manager.Execute(
			t.Context(),
			CommandRequest{WorkspaceID: "workspace-a"},
		); !errors.Is(
			err,
			ErrInvalidCommand,
		) {
			t.Fatalf("Execute(nil payload) error = %v", err)
		}
		if _, err := environment.manager.Execute(
			t.Context(),
			CommandRequest{
				WorkspaceID: "workspace-a",
				CommandID:   CommandDesktopDelete,
				Payload:     CreateDesktopCommand{DesktopID: "d2"},
			},
		); !errors.Is(
			err,
			ErrInvalidCommand,
		) {
			t.Fatalf("Execute(mismatched command ID) error = %v", err)
		}
		if err := environment.manager.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if err := environment.manager.Close(); err != nil {
			t.Fatalf("second Close() error = %v", err)
		}
		if _, err := environment.manager.Snapshot(t.Context(), "workspace-a"); !errors.Is(err, ErrClosed) {
			t.Fatalf("Snapshot(closed) error = %v", err)
		}
	})

	t.Run("Should fence subscriptions and delete durable and transient workspace state", func(t *testing.T) {
		t.Parallel()
		environment := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		opened := openTestWindow(t, environment.manager, "workspace-a", nil, "w1", "desktop-default")
		registerTestClient(t, environment.manager, "workspace-a", "client-a")
		ahead, err := environment.manager.Subscribe(
			t.Context(),
			SubscriptionRequest{
				WorkspaceID:   "workspace-a",
				AfterRevision: opened.Snapshot.Revision + 1,
			},
		)
		if err != nil {
			t.Fatalf("Subscribe(ahead) error = %v", err)
		}
		if ahead.Fence().Snapshot.Revision != opened.Snapshot.Revision {
			t.Fatalf(
				"ahead fence revision = %d, want the authority's %d",
				ahead.Fence().Snapshot.Revision,
				opened.Snapshot.Revision,
			)
		}
		if err := ahead.Close(); err != nil {
			t.Fatalf("Close(ahead) error = %v", err)
		}
		subscription, err := environment.manager.Subscribe(
			t.Context(),
			SubscriptionRequest{
				WorkspaceID:   "workspace-a",
				AfterRevision: opened.Snapshot.Revision,
			},
		)
		if err != nil {
			t.Fatalf("Subscribe() error = %v", err)
		}
		fence := subscription.Fence().Snapshot
		fence.Desktops[0].Name = "Tampered"
		if subscription.Fence().Snapshot.Desktops[0].Name == "Tampered" {
			t.Fatal("subscription snapshot aliases its fence")
		}
		if err := environment.manager.DeleteWorkspace(t.Context(), "workspace-a"); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		if _, open := <-subscription.Updates(); open || !errors.Is(subscription.Err(), ErrWorkspaceNotFound) {
			t.Fatalf("deleted subscription open = %v, error = %v", open, subscription.Err())
		}
		if _, err := environment.repository.Load(t.Context(), "workspace-a"); !errors.Is(err, ErrSnapshotNotFound) {
			t.Fatalf("repository Load() after delete error = %v", err)
		}
		clients, err := environment.manager.Clients(t.Context(), "workspace-a")
		if err != nil || len(clients) != 0 {
			t.Fatalf("Clients() after delete = %+v, error = %v", clients, err)
		}
	})
}

func TestMemoryAdapters(t *testing.T) {
	t.Run(
		"Should enforce repository identity and revision CAS while returning immutable snapshots",
		func(t *testing.T) {
			t.Parallel()
			repository := NewMemoryRepository()
			invalid := initialSnapshot("workspace-a")
			invalid.Revision = 1
			if err := repository.Commit(
				t.Context(),
				&Commit{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: 0,
					Snapshot:         invalid,
					Event:            Event{WorkspaceID: "workspace-b", Revision: 1},
				},
			); !errors.Is(
				err,
				ErrInvalidTopology,
			) {
				t.Fatalf("Commit(mismatched identity) error = %v", err)
			}
			if err := repository.Commit(
				t.Context(),
				&Commit{
					WorkspaceID:      "workspace-a",
					ExpectedRevision: 0,
					Snapshot:         invalid,
					Event:            Event{WorkspaceID: "workspace-a", Revision: 0},
				},
			); !errors.Is(
				err,
				ErrInvalidTopology,
			) {
				t.Fatalf("Commit(non-advancing revision) error = %v", err)
			}
			commit := Commit{
				WorkspaceID:      "workspace-a",
				ExpectedRevision: 0,
				Snapshot:         invalid,
				Event:            Event{WorkspaceID: "workspace-a", Revision: 1},
			}
			if err := repository.Commit(t.Context(), &commit); err != nil {
				t.Fatalf("Commit(valid) error = %v", err)
			}
			commit.Snapshot.Desktops[0].Name = "Tampered"
			loaded, err := repository.Load(t.Context(), "workspace-a")
			if err != nil || loaded.Desktops[0].Name == "Tampered" {
				t.Fatalf("Load() = %+v, error = %v", loaded, err)
			}
			loaded.Desktops[0].Name = "Also tampered"
			again, err := repository.Load(t.Context(), "workspace-a")
			if err != nil || again.Desktops[0].Name == "Also tampered" {
				t.Fatal("repository Load() result aliases stored state")
			}
			if err := repository.Commit(t.Context(), &commit); !errors.Is(err, ErrRevisionConflict) {
				t.Fatalf("Commit(stale) error = %v", err)
			}
			if err := repository.DeleteWorkspace(t.Context(), "workspace-a"); err != nil {
				t.Fatalf("DeleteWorkspace() error = %v", err)
			}
			if _, err := repository.Load(t.Context(), "workspace-a"); !errors.Is(err, ErrSnapshotNotFound) {
				t.Fatalf("Load(deleted) error = %v", err)
			}
		},
	)

	t.Run("Should reject a wrapped commit without replacing the revision-limit snapshot", func(t *testing.T) {
		t.Parallel()
		repository := NewMemoryRepository()
		atLimit := initialSnapshot("workspace-a")
		atLimit.Revision = Revision(MaxWireRevision)
		repository.mu.Lock()
		repository.snapshots["workspace-a"] = cloneSnapshot(atLimit)
		repository.mu.Unlock()

		wrapped := cloneSnapshot(atLimit)
		wrapped.Revision = 0
		commit := Commit{
			WorkspaceID:      "workspace-a",
			ExpectedRevision: atLimit.Revision,
			Snapshot:         wrapped,
			Event:            Event{WorkspaceID: "workspace-a", Revision: wrapped.Revision},
		}
		if err := repository.Commit(
			t.Context(),
			&commit,
		); !errors.Is(err, ErrTopologyRevisionExhausted) {
			t.Fatalf("Commit(wrapped revision) error = %v", err)
		}
		if commits := repository.Commits("workspace-a"); len(commits) != 0 {
			t.Fatalf("wrapped revision commits = %d, want 0", len(commits))
		}
		stored, err := repository.Load(t.Context(), "workspace-a")
		if err != nil || stored.Revision != atLimit.Revision {
			t.Fatalf("Load(after wrapped revision) = %+v, error = %v", stored, err)
		}
	})

	t.Run("Should make workspace registration immediately authoritative", func(t *testing.T) {
		t.Parallel()
		resolver := NewMemoryWorkspaceResolver()
		if err := resolver.ResolveWorkspace(t.Context(), "workspace-a"); !errors.Is(err, ErrWorkspaceNotFound) {
			t.Fatalf("ResolveWorkspace(unregistered) error = %v", err)
		}
		resolver.Register("workspace-a")
		if err := resolver.ResolveWorkspace(t.Context(), "workspace-a"); err != nil {
			t.Fatalf("ResolveWorkspace(registered) error = %v", err)
		}
		resolver.Unregister("workspace-a")
		if err := resolver.ResolveWorkspace(t.Context(), "workspace-a"); !errors.Is(err, ErrWorkspaceNotFound) {
			t.Fatalf("ResolveWorkspace(unregistered again) error = %v", err)
		}
	})
}

func TestWindowBindingValidation(t *testing.T) {
	for _, binding := range []string{"ws-missing", workspaceaccess.UserSelector, "workspace-a"} {
		t.Run("Should validate global command binding "+binding, func(t *testing.T) {
			t.Parallel()
			env := newTestEnvironment(t, DefaultConfig(), GlobalDesktopWorkspaceID, "workspace-a")
			raw, err := json.Marshal(binding)
			if err != nil {
				t.Fatal(err)
			}
			request := CommandRequest{
				WorkspaceID: GlobalDesktopWorkspaceID,
				Payload: OpenWindowCommand{
					Window: WindowSpec{
						ID:        "bound",
						App:       "session",
						DesktopID: "desktop-default",
						Route:     RouteIntent{Pathname: "/sessions", Search: RouteSearch{"workspace": raw}},
					},
				},
			}
			_, previewErr := env.manager.Preview(t.Context(), request)
			_, executeErr := env.manager.Execute(t.Context(), request)
			if binding == "ws-missing" {
				if !errors.Is(previewErr, ErrWindowBindingInvalid) || !errors.Is(executeErr, ErrWindowBindingInvalid) {
					t.Fatalf("preview=%v execute=%v", previewErr, executeErr)
				}
			} else if previewErr != nil || executeErr != nil {
				t.Fatalf("preview=%v execute=%v", previewErr, executeErr)
			}
		})
	}
	t.Run("Should allow remote computer workspace binding without local workspace registration", func(t *testing.T) {
		t.Parallel()
		env := newTestEnvironment(t, DefaultConfig(), GlobalDesktopWorkspaceID, "workspace-a")
		request := CommandRequest{
			WorkspaceID: GlobalDesktopWorkspaceID,
			Payload: OpenWindowCommand{
				Window: WindowSpec{
					ID:        "remote-bound",
					App:       "session",
					DesktopID: "desktop-default",
					Route: RouteIntent{
						Pathname: "/agents/claude/sessions/sess-remote",
						Search: RouteSearch{
							"computer":  json.RawMessage(`"cmp_remote1"`),
							"workspace": json.RawMessage(`"ws-remote-only"`),
						},
					},
				},
			},
		}
		if _, err := env.manager.Preview(t.Context(), request); err != nil {
			t.Fatalf("Preview(remote binding) error = %v", err)
		}
		if _, err := env.manager.Execute(t.Context(), request); err != nil {
			t.Fatalf("Execute(remote binding) error = %v", err)
		}
		if err := env.manager.ReconcileUnregisteredWorkspace(
			t.Context(),
			GlobalDesktopWorkspaceID,
			"ws-remote-only",
		); err != nil {
			t.Fatal(err)
		}
		retained := mustSnapshot(t, env.manager, GlobalDesktopWorkspaceID).Windows["remote-bound"]
		if !retained.Route.Remote() || retained.Route.Pathname != "/agents/claude/sessions/sess-remote" {
			t.Fatalf("lost remote route after local reconciliation: %#v", retained)
		}
	})
	t.Run("Should reject non-string computer search parameter in global command binding", func(t *testing.T) {
		t.Parallel()
		env := newTestEnvironment(t, DefaultConfig(), GlobalDesktopWorkspaceID, "workspace-a")
		request := CommandRequest{
			WorkspaceID: GlobalDesktopWorkspaceID,
			Payload: OpenWindowCommand{
				Window: WindowSpec{
					ID:        "bad-computer",
					App:       "session",
					DesktopID: "desktop-default",
					Route: RouteIntent{
						Pathname: "/sessions",
						Search: RouteSearch{
							"computer":  json.RawMessage(`42`),
							"workspace": json.RawMessage(`"ws-remote-only"`),
						},
					},
				},
			},
		}
		_, previewErr := env.manager.Preview(t.Context(), request)
		_, executeErr := env.manager.Execute(t.Context(), request)
		if !errors.Is(previewErr, ErrWindowBindingInvalid) || !errors.Is(executeErr, ErrWindowBindingInvalid) {
			t.Fatalf("preview=%v execute=%v, want %v", previewErr, executeErr, ErrWindowBindingInvalid)
		}
	})
}

func TestWindowBindingLifecycleValidation(t *testing.T) {
	t.Run("Should load stale bindings but reject restoring navigating or importing them in global", func(t *testing.T) {
		t.Parallel()
		env := newTestEnvironment(t, DefaultConfig(), GlobalDesktopWorkspaceID, "workspace-a")
		route := RouteIntent{
			Pathname: "/loops/run-one",
			Search:   RouteSearch{"workspace": json.RawMessage(`"workspace-a"`)},
		}
		executeTestCommand(
			t,
			env.manager,
			GlobalDesktopWorkspaceID,
			nil,
			OpenWindowCommand{
				Window: WindowSpec{ID: "bound", App: "loops", DesktopID: "desktop-default", Route: route},
			},
		)
		document, err := env.manager.ExportLayout(t.Context(), GlobalDesktopWorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		env.manager.workspaces.(*MemoryWorkspaceResolver).Unregister("workspace-a")
		snapshot := mustSnapshot(t, env.manager, GlobalDesktopWorkspaceID)
		requireValidSnapshot(t, snapshot)
		if !routeBindsWorkspace(snapshot.Windows["bound"].Route, "workspace-a") {
			t.Fatal("snapshot load rewrote the stale binding")
		}
		commands := []Command{
			NavigateWindowCommand{WindowID: "bound", Route: route},
			ReplaceLayoutCommand{Document: document},
		}
		for _, command := range commands {
			request := CommandRequest{
				WorkspaceID:      GlobalDesktopWorkspaceID,
				ExpectedRevision: snapshot.Revision,
				Payload:          command,
			}
			if _, err := env.manager.Preview(t.Context(), request); !errors.Is(err, ErrWindowBindingInvalid) {
				t.Fatalf("preview %T: %v", command, err)
			}
			if _, err := env.manager.Execute(t.Context(), request); !errors.Is(err, ErrWindowBindingInvalid) {
				t.Fatalf("execute %T: %v", command, err)
			}
		}
		closed := executeTestCommand(
			t,
			env.manager,
			GlobalDesktopWorkspaceID,
			nil,
			CloseWindowCommand{WindowID: "bound"},
		)
		request := CommandRequest{
			WorkspaceID:      GlobalDesktopWorkspaceID,
			ExpectedRevision: closed.Snapshot.Revision,
			Payload:          ReopenCommand{},
		}
		if _, err := env.manager.Execute(t.Context(), request); !errors.Is(err, ErrWindowBindingInvalid) {
			t.Fatalf("reopen = %v", err)
		}
	})
	t.Run("Should accept foreign bindings in a project partition", func(t *testing.T) {
		t.Parallel()
		env := newTestEnvironment(t, DefaultConfig(), "workspace-a")
		executeTestCommand(
			t,
			env.manager,
			"workspace-a",
			nil,
			OpenWindowCommand{
				Window: WindowSpec{
					ID:        "bound",
					App:       "loops",
					DesktopID: "desktop-default",
					Route: RouteIntent{
						Pathname: "/loops",
						Search:   RouteSearch{"workspace": json.RawMessage(`"workspace-missing"`)},
					},
				},
			},
		)
	})
}
