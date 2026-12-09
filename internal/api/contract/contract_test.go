package contract_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	taskpkg "github.com/compozy/compozy/internal/task"
	"github.com/compozy/compozy/internal/windowmanager"
)

func TestCmdPalettePayloadJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should encode required catalog collections as arrays when empty", func(t *testing.T) {
		t.Parallel()

		payload := contract.CmdPaletteCommandsFromDomain(cmdpalette.Catalog{
			Commands: []cmdpalette.ResolvedCommand{{
				ID:     "core.test",
				Source: cmdpalette.Source{Kind: cmdpalette.SourceKindCore},
			}},
		})
		var got map[string]any
		marshalJSON(t, payload, &got)

		commands, ok := got["commands"].([]any)
		if !ok || len(commands) != 1 {
			t.Fatalf("commands = %#v, want one-element JSON array", got["commands"])
		}
		command, ok := commands[0].(map[string]any)
		if !ok {
			t.Fatalf("commands[0] = %#v, want JSON object", commands[0])
		}
		for _, field := range []string{"bindings", "arguments"} {
			value, isArray := command[field].([]any)
			if !isArray || len(value) != 0 {
				t.Fatalf("commands[0].%s = %#v, want empty JSON array", field, command[field])
			}
		}
		sources, ok := got["sources"].([]any)
		if !ok || len(sources) != 0 {
			t.Fatalf("sources = %#v, want empty JSON array", got["sources"])
		}
	})

	t.Run("Should encode required personalization collections as arrays when empty", func(t *testing.T) {
		t.Parallel()

		var signals map[string]any
		marshalJSON(t, contract.CmdPaletteRankSignalsFromDomain(cmdpalette.Snapshot{}), &signals)
		for _, field := range []string{"usage", "query_hits", "pins"} {
			value, ok := signals[field].([]any)
			if !ok || len(value) != 0 {
				t.Fatalf("rank signals %s = %#v, want empty JSON array", field, signals[field])
			}
		}
		weights, ok := signals["weights"].(map[string]any)
		if !ok {
			t.Fatalf("weights = %#v, want JSON object", signals["weights"])
		}
		groupOrder, ok := weights["group_order"].([]any)
		if !ok || len(groupOrder) != 0 {
			t.Fatalf("weights.group_order = %#v, want empty JSON array", weights["group_order"])
		}

		var summary map[string]any
		marshalJSON(
			t,
			contract.CmdPalettePersonalizationFromDomain(cmdpalette.PersonalizationSummary{}),
			&summary,
		)
		pins, ok := summary["pins"].([]any)
		if !ok || len(pins) != 0 {
			t.Fatalf("personalization pins = %#v, want empty JSON array", summary["pins"])
		}
	})
}

func TestWindowManagerTabLayoutContract(t *testing.T) {
	t.Parallel()
	// Invariant: editing a decoded document takes precedence over its compatibility input bytes.
	t.Run("Should encode edited effective overrides after decoding retired input", func(t *testing.T) {
		t.Parallel()
		var document contract.WindowManagerLayoutDocument
		if err := json.Unmarshal([]byte(`{"version":6,"workspace_id":"workspace:test","desktops":[],"windows":{},
			"overrides":{"raise_on_focus":"ignored","focus_wrap":true,"new_window_policy":"floating"}}`), &document); err != nil {
			t.Fatal(err)
		}
		document.Overrides.FocusWrap = nil
		document.Overrides.NewWindowPolicy = new(windowmanager.NewWindowInsert)
		encoded, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		var received windowmanager.LayoutDocument
		if err := json.Unmarshal(encoded, &received); err != nil {
			t.Fatal(err)
		}
		if received.Overrides.FocusWrap != nil || received.Overrides.NewWindowPolicy == nil ||
			*received.Overrides.NewWindowPolicy != windowmanager.NewWindowInsert {
			t.Fatalf("edited overrides = %+v", received.Overrides)
		}
	})

	t.Run("Should preserve tabs and split weights through the public layout round trip", func(t *testing.T) {
		t.Parallel()
		axis := windowmanager.AxisHorizontal
		a, b := windowmanager.WindowID("window:a"), windowmanager.WindowID("window:b")
		document := windowmanager.LayoutDocument{
			Version: windowmanager.SnapshotVersion, WorkspaceID: "workspace:test",
			Desktops: []windowmanager.Desktop{{ID: "desktop:main", Name: "Main", ActiveTabID: "tab:main",
				Tabs: []windowmanager.Tab{{ID: "tab:main", Pinned: true, Root: windowmanager.LayoutNode{
					ID: "split:main", Kind: windowmanager.NodeKindSplit, Axis: &axis, Weights: []float64{0.37, 0.63},
					Children: []windowmanager.LayoutNode{
						{ID: "leaf:a", Kind: windowmanager.NodeKindLeaf, WindowID: &a},
						{ID: "leaf:b", Kind: windowmanager.NodeKindLeaf, WindowID: &b},
					},
				}}},
			}},
			Windows: map[windowmanager.WindowID]windowmanager.Window{},
			Overrides: windowmanager.WorkspaceConfig{HistoryLimit: new(20),
				Gaps:      &windowmanager.GapsConfig{Inner: 4},
				Shortcuts: map[string]windowmanager.ShortcutBinding{"layout.balance": {"Meta+Shift+KeyB"}}},
		}
		wire, err := contract.WindowManagerLayoutFromDomain(document)
		if err != nil {
			t.Fatal(err)
		}
		var decoded contract.WindowManagerLayoutDocument
		marshalJSON(t, wire, &decoded)
		roundTrip, err := json.Marshal(decoded.Domain())
		if err != nil {
			t.Fatal(err)
		}
		original, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(roundTrip, original) {
			t.Fatalf("layout round trip = %#v, want %#v", decoded.Domain(), document)
		}
		// Conversion owns every mutable tree, pointer and config collection.
		wire.Desktops[0].Tabs[0].ID = "wire-mutated"
		wire.Desktops[0].Tabs[0].Root.Weights[0] = 0.9
		*wire.Desktops[0].Tabs[0].Root.Children[0].WindowID = "wire-window"
		*wire.Overrides.HistoryLimit = 99
		wire.Overrides.Gaps.Inner = 8
		wire.Overrides.Shortcuts["layout.balance"][0] = "Alt+KeyB"
		if document.Desktops[0].Tabs[0].ID != "tab:main" ||
			document.Desktops[0].Tabs[0].Root.Weights[0] != 0.37 ||
			*document.Desktops[0].Tabs[0].Root.Children[0].WindowID != a ||
			*document.Overrides.HistoryLimit != 20 || document.Overrides.Gaps.Inner != 4 ||
			document.Overrides.Shortcuts["layout.balance"][0] != "Meta+Shift+KeyB" {
			t.Fatal("wire conversion aliases domain layout")
		}
		domain := wire.Domain()
		domain.Desktops[0].Tabs[0].ID = "domain-mutated"
		domain.Desktops[0].Tabs[0].Root.Weights[0] = 0.2
		*domain.Desktops[0].Tabs[0].Root.Children[0].WindowID = "domain-window"
		*domain.Overrides.HistoryLimit = 8
		domain.Overrides.Gaps.Inner = 12
		domain.Overrides.Shortcuts["layout.balance"][0] = "Control+KeyB"
		if wire.Desktops[0].Tabs[0].ID != "wire-mutated" || wire.Desktops[0].Tabs[0].Root.Weights[0] != 0.9 ||
			*wire.Desktops[0].Tabs[0].Root.Children[0].WindowID != "wire-window" ||
			*wire.Overrides.HistoryLimit != 99 || wire.Overrides.Gaps.Inner != 8 ||
			wire.Overrides.Shortcuts["layout.balance"][0] != "Alt+KeyB" {
			t.Fatal("domain conversion aliases wire layout")
		}
	})
}

func TestLoopTimeTravelEnumValuesShouldRemainOrderedAndComplete(t *testing.T) {
	t.Parallel()

	wantOrigins := []string{
		"initial", "stop_when", "reattempt", "gate_revise", "gate_next_generation",
		"dod_retry", "ratchet_restore", "requeue", "operator_rerun", "fork_seed",
	}
	if got := contract.LoopGenerationOriginValues(); !reflect.DeepEqual(got, wantOrigins) {
		t.Fatalf("LoopGenerationOriginValues() = %#v, want %#v", got, wantOrigins)
	}
	wantNewEvents := []string{
		"request_opened", "request_answered", "request_expired", "request_canceled",
		"node_amended", "route_taken", "branch_pruned", "run_forked",
	}
	values := contract.LoopRunEventKindValues()
	for _, want := range wantNewEvents {
		if !slices.Contains(values, want) {
			t.Fatalf("LoopRunEventKindValues() = %#v, missing %q", values, want)
		}
	}
	if slices.Contains(values, "unknown") {
		t.Fatalf("LoopRunEventKindValues() unexpectedly contains unknown")
	}
}

func TestLoopResolvedRuntimeShouldPreserveSpeedOutcomeAndProvenance(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve speed outcome and provenance through JSON", func(t *testing.T) {
		t.Parallel()

		payload := contract.LoopResolvedRuntime{
			Provider:  "codex",
			Model:     "gpt-5.5-codex",
			Reasoning: "high",
			Speed:     contract.SpeedFast,
			SpeedResolution: &contract.SpeedResolution{
				Requested: contract.SpeedFast,
				Status:    contract.SpeedResolutionUnsupported,
				Reason:    contract.SpeedResolutionReasonCapabilityAbsent,
			},
			Source: contract.LoopRuntimeProvenance{
				Provider: "node", Model: "config", Reasoning: "default", Speed: "input",
			},
		}

		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		want := `{"provider":"codex","model":"gpt-5.5-codex","reasoning":"high","speed":"fast","speed_resolution":{"requested":"fast","status":"unsupported","reason":"capability_absent"},"source":{"provider":"node","model":"config","reasoning":"default","speed":"input"}}`
		if string(encoded) != want {
			t.Fatalf("json.Marshal() = %s, want %s", encoded, want)
		}

		var decoded contract.LoopResolvedRuntime
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Speed != contract.SpeedFast || decoded.SpeedResolution == nil ||
			decoded.SpeedResolution.Status != contract.SpeedResolutionUnsupported ||
			decoded.Source.Speed != "input" {
			t.Fatalf("json.Unmarshal() = %#v, want complete speed contract", decoded)
		}
	})
}

func TestLoopRuntimeRulesShouldPreserveConjunctionAndLegacyJSON(t *testing.T) {
	t.Run("Should preserve conjunction and legacy selectors through JSON", func(t *testing.T) {
		t.Parallel()

		rules := []contract.LoopRuntimeRule{
			{
				Match: contract.LoopRuntimeMatch{Type: "frontend", Complexity: "high"},
				Runtime: contract.LoopRuntimeSpec{
					Provider: "codex", Model: "gpt-5.6-sol", Reasoning: "high", Speed: contract.SpeedFast,
				},
			},
			{
				Match:   contract.LoopRuntimeMatch{Complexity: "low"},
				Runtime: contract.LoopRuntimeSpec{Model: "gpt-5.6-luna"},
			},
		}
		encoded, err := json.Marshal(rules)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		want := `[{"match":{"type":"frontend","complexity":"high"},` +
			`"runtime":{"provider":"codex","model":"gpt-5.6-sol","reasoning":"high","speed":"fast"}},` +
			`{"match":{"complexity":"low"},"runtime":{"model":"gpt-5.6-luna"}}]`
		if string(encoded) != want {
			t.Fatalf("json.Marshal() = %s, want %s", encoded, want)
		}
		var decoded []contract.LoopRuntimeRule
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if !reflect.DeepEqual(decoded, rules) {
			t.Fatalf("json.Unmarshal() = %#v, want %#v", decoded, rules)
		}
	})
}

func TestWindowManagerV6WireContract(t *testing.T) {
	t.Run("Should expose tab topology and omit internal history from snapshots", func(t *testing.T) {
		t.Parallel()

		activeID := windowmanager.WindowID("window:a")
		peerID := windowmanager.WindowID("window:b")
		snapshot, err := contract.WindowManagerSnapshotFromDomain(windowmanager.Snapshot{
			Version:     windowmanager.SnapshotVersion,
			WorkspaceID: "workspace:test",
			Desktops: []windowmanager.Desktop{{
				ID: "desktop:main", Name: "Main",
				ActiveTabID: "tab:main", Tabs: []windowmanager.Tab{{ID: "tab:main", Pinned: true,
					Root: windowmanager.LayoutNode{ID: "split:main", Kind: windowmanager.NodeKindSplit,
						Axis: new(windowmanager.AxisHorizontal), Weights: []float64{0.5, 0.5},
						Children: []windowmanager.LayoutNode{
							{ID: "leaf:a", Kind: windowmanager.NodeKindLeaf, WindowID: &activeID},
							{ID: "leaf:b", Kind: windowmanager.NodeKindLeaf, WindowID: &peerID},
						}},
				}},
			}},
			Windows: map[windowmanager.WindowID]windowmanager.Window{
				"window:a": {
					ID: "window:a", App: "tasks", DesktopID: "desktop:main",
					Route: windowmanager.RouteIntent{Pathname: "/tasks/current", Search: windowmanager.RouteSearch{}},
					NavStack: []windowmanager.RouteIntent{{
						Pathname: "/tasks", Search: windowmanager.RouteSearch{},
					}},
					TabID: "tab:main",
				},
				"window:b": {
					ID: "window:b", App: "tasks", DesktopID: "desktop:main",
					Route:    windowmanager.RouteIntent{Pathname: "/tasks/second", Search: windowmanager.RouteSearch{}},
					NavStack: []windowmanager.RouteIntent{}, TabID: "tab:main",
				},
			},
			ClosedEntries: []windowmanager.ClosedEntry{{Windows: []windowmanager.Window{{ID: "window:closed"}}}},
			History: windowmanager.History{
				Undo: []windowmanager.HistoryEntry{{CommandID: windowmanager.CommandWindowOpen}},
			},
		})
		if err != nil {
			t.Fatalf("WindowManagerSnapshotFromDomain() error = %v", err)
		}
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if _, ok := wire["history"]; ok {
			t.Fatalf("snapshot JSON includes internal history: %s", data)
		}
		if string(wire["closed_entry_count"]) != "1" {
			t.Fatalf("closed_entry_count JSON = %s, want 1", wire["closed_entry_count"])
		}
		if len(snapshot.Desktops) != 1 || len(snapshot.Desktops[0].Tabs) != 1 {
			t.Fatalf("snapshot tabs = %+v, want one", snapshot.Desktops)
		}
		window := snapshot.Windows["window:a"]
		if !snapshot.Desktops[0].Tabs[0].Pinned || window.TabID != "tab:main" || len(window.NavStack) != 1 ||
			window.NavStack[0].Pathname != "/tasks" {
			t.Fatalf("window tab fields = %+v", window)
		}
	})

	t.Run("Should preserve required empty tab fields", func(t *testing.T) {
		t.Parallel()

		snapshot, err := contract.WindowManagerSnapshotFromDomain(windowmanager.Snapshot{
			Version: windowmanager.SnapshotVersion, WorkspaceID: "workspace:empty",
			Desktops: []windowmanager.Desktop{{
				ID: "desktop:main", Tabs: nil,
			}},
			Windows: map[windowmanager.WindowID]windowmanager.Window{},
		})
		if err != nil {
			t.Fatalf("WindowManagerSnapshotFromDomain() error = %v", err)
		}
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var wire struct {
			ClosedEntryCount json.RawMessage `json:"closed_entry_count"`
			Desktops         []struct {
				Tabs json.RawMessage `json:"tabs"`
			} `json:"desktops"`
		}
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if len(wire.Desktops) != 1 || string(wire.Desktops[0].Tabs) != "[]" {
			t.Fatalf("tabs JSON = %s, want []", wire.Desktops[0].Tabs)
		}
		if string(wire.ClosedEntryCount) != "0" {
			t.Fatalf("closed_entry_count JSON = %s, want 0", wire.ClosedEntryCount)
		}
	})

	t.Run("Should carry only the converted client's active tab map", func(t *testing.T) {
		t.Parallel()

		domainTabActive := map[windowmanager.DesktopID]windowmanager.TabID{
			"desktop:main": "tab:b",
		}
		client, err := contract.WindowManagerClientFromDomain(windowmanager.ClientView{
			WorkspaceID: "workspace:test", ClientID: "client:a",
			ActiveTab: domainTabActive,
		})
		if err != nil {
			t.Fatalf("WindowManagerClientFromDomain() error = %v", err)
		}
		if !reflect.DeepEqual(client.ActiveTab, map[string]string{"desktop:main": "tab:b"}) {
			t.Fatalf("active_tab = %+v", client.ActiveTab)
		}
		client.ActiveTab["desktop:main"] = "tab:a"
		if got := domainTabActive["desktop:main"]; got != "tab:b" {
			t.Fatalf("domain active_tab unexpectedly changed: %q", got)
		}
	})

	t.Run("Should encode the required global-shortcut collection as an array when empty", func(t *testing.T) {
		t.Parallel()

		client, err := contract.WindowManagerClientFromDomain(windowmanager.ClientView{
			WorkspaceID: "workspace:test",
			ClientID:    "client:a",
		})
		if err != nil {
			t.Fatalf("WindowManagerClientFromDomain() error = %v", err)
		}
		var got map[string]any
		marshalJSON(t, client, &got)
		for _, field := range []string{"global_shortcuts"} {
			value, ok := got[field].([]any)
			if !ok || len(value) != 0 {
				t.Fatalf("client %s = %#v, want empty JSON array", field, got[field])
			}
		}
	})
}

func TestLoopDefinitionDocumentPreservesWatchEvents(t *testing.T) {
	t.Run("Should preserve watch-events subscriptions across the public DTO boundary", func(t *testing.T) {
		t.Parallel()

		const raw = `{
			"definition": {
				"apiVersion": "compozy.loop/v1",
				"kind": "Loop",
				"meta": {"name": "watch-events-contract", "catalog": {}},
				"contract": {
					"goal": "",
					"definition_of_done": "Create one follow-up task.",
					"iteration_cap": 0,
					"no_progress": {"window": 0},
					"budget": {"tokens": 0, "wall_clock_sec": 0}
				},
				"graph": {
					"nodes": [{
						"id": "on_parent_completed",
						"class": "source",
						"kind": "watch-events",
						"events": [{
							"kind": "task.status_changed",
							"filter": "event.task_id == 'task-parent' && event.payload.to_status == 'completed'"
						}]
					}],
					"edges": []
				}
			}
		}`

		var request contract.ValidateLoopRequest
		if err := json.Unmarshal([]byte(raw), &request); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}

		var definition dsl.Definition
		if err := request.Definition.Decode(&definition); err != nil {
			t.Fatalf("LoopDefinitionDocument.Decode() error = %v", err)
		}
		if len(definition.Graph.Nodes) != 1 {
			t.Fatalf("decoded nodes = %d, want 1", len(definition.Graph.Nodes))
		}
		if len(definition.Graph.Nodes[0].Events) != 1 {
			t.Fatalf("decoded watch-events subscriptions = %d, want 1", len(definition.Graph.Nodes[0].Events))
		}
		subscription := definition.Graph.Nodes[0].Events[0]
		if subscription.Kind != "task.status_changed" {
			t.Fatalf("subscription.Kind = %q, want task.status_changed", subscription.Kind)
		}
		if subscription.Filter != "event.task_id == 'task-parent' && event.payload.to_status == 'completed'" {
			t.Fatalf("subscription.Filter = %q, want authored CEL filter", subscription.Filter)
		}
	})
}

func TestLoopDefinitionDocumentPreservesGateMetrics(t *testing.T) {
	t.Run("Should preserve metric direction and minimum delta across the public DTO boundary", func(t *testing.T) {
		t.Parallel()

		const raw = `{
			"apiVersion": "compozy.loop/v1",
			"kind": "Loop",
			"meta": {"name": "metric-contract", "catalog": {}},
			"contract": {
				"goal": "Improve quality",
				"definition_of_done": "Quality converges",
				"iteration_cap": 3,
				"no_progress": {"window": 2},
				"budget": {"tokens": 0, "wall_clock_sec": 0}
			},
			"graph": {
				"nodes": [{
					"id": "quality",
					"class": "control",
					"kind": "gate",
					"criteria": [{
						"id": "score",
						"type": "command",
						"check": "score-quality",
						"expect": "exit_zero",
						"metric": {"direction": "maximize", "min_delta": 0.1}
					}]
				}],
				"edges": []
			}
		}`

		var document contract.LoopDefinitionDocument
		if err := json.Unmarshal([]byte(raw), &document); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		var definition dsl.Definition
		if err := document.Decode(&definition); err != nil {
			t.Fatalf("LoopDefinitionDocument.Decode() error = %v", err)
		}
		if len(definition.Graph.Nodes) != 1 {
			t.Fatalf("decoded nodes = %d, want 1", len(definition.Graph.Nodes))
		}
		if len(definition.Graph.Nodes[0].Criteria) != 1 {
			t.Fatalf("decoded criteria = %d, want 1", len(definition.Graph.Nodes[0].Criteria))
		}
		metric := definition.Graph.Nodes[0].Criteria[0].Metric
		if metric == nil {
			t.Fatal("decoded metric = nil, want metric")
		}
		if metric.Direction != dsl.MetricMaximize {
			t.Fatalf("decoded direction = %q, want maximize", metric.Direction)
		}
		if metric.MinDelta == nil || *metric.MinDelta != 0.1 {
			t.Fatalf("decoded min_delta = %#v, want 0.1", metric.MinDelta)
		}
	})
}

func TestLoopDefinitionDocumentPreservesLifecycleAuthoring(t *testing.T) {
	t.Run("Should preserve node and contract lifecycle fields across the public DTO boundary", func(t *testing.T) {
		t.Parallel()

		definition := dsl.Definition{
			APIVersion: dsl.APIVersion,
			Kind:       dsl.KindLoop,
			Meta:       dsl.Meta{Name: "lifecycle-contract"},
			Contract: dsl.Contract{
				Goal:             "Ship safely",
				DefinitionOfDone: "The release is healthy",
				ContractLifecycleState: &dsl.ContractLifecycleState{
					TerminalStates: []dsl.TerminalState{dsl.TerminalDone, dsl.TerminalCanceled},
					OnDone:         []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "release_done"}}},
					OnCanceled:     []dsl.EffectSpec{{Tool: "notify", With: map[string]any{"status": "canceled"}}},
				},
			},
			Graph: dsl.Graph{Nodes: []dsl.Node{{
				ID:    "deploy",
				Class: dsl.NodeClassAction,
				Kind:  "run-loop",
				Retry: &dsl.RetrySpec{
					MaxAttempts:  3,
					Backoff:      &dsl.BackoffSpec{Base: "1s", Max: "30s"},
					NonRetryable: []string{"payload_declared"},
				},
				NodeLifecycleState: &dsl.NodeLifecycleState{
					Deadline:       "15m",
					ResultContract: &dsl.ResultContract{FailureField: "failed", MessageField: "message"},
					OnError: &dsl.ErrorPolicy{
						Route:   "recover",
						Effects: []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "deploy_failed"}}},
					},
					OnRetry:       []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "deploy_retrying"}}},
					OnSuccess:     []dsl.EffectSpec{{Tool: "notify", With: map[string]any{"status": "done"}}},
					OnPause:       []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "deploy_paused"}}},
					OnTimeout:     []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "deploy_timed_out"}}},
					OnCancel:      []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "deploy_canceled"}}},
					OnQuarantine:  []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "deploy_quarantined"}}},
					OnParentClose: dsl.ParentCloseTerminate,
				},
			}, {
				ID:      "recover",
				Class:   dsl.NodeClassControl,
				Kind:    "gate",
				Expires: &dsl.WaitExpiry{After: "1h", Route: "deploy"},
			}}},
		}

		document, err := contract.NewLoopDefinitionDocument(definition)
		if err != nil {
			t.Fatalf("NewLoopDefinitionDocument() error = %v", err)
		}
		var decoded dsl.Definition
		if err := document.Decode(&decoded); err != nil {
			t.Fatalf("LoopDefinitionDocument.Decode() error = %v", err)
		}
		if !reflect.DeepEqual(decoded.Contract.ContractLifecycleState, definition.Contract.ContractLifecycleState) {
			t.Fatalf(
				"decoded contract lifecycle = %#v, want %#v",
				decoded.Contract.ContractLifecycleState,
				definition.Contract.ContractLifecycleState,
			)
		}
		if len(decoded.Graph.Nodes) != 2 {
			t.Fatalf("decoded nodes = %d, want 2", len(decoded.Graph.Nodes))
		}
		if !reflect.DeepEqual(decoded.Graph.Nodes[0].Retry, definition.Graph.Nodes[0].Retry) {
			t.Fatalf("decoded retry = %#v, want %#v", decoded.Graph.Nodes[0].Retry, definition.Graph.Nodes[0].Retry)
		}
		if !reflect.DeepEqual(decoded.Graph.Nodes[0].NodeLifecycleState, definition.Graph.Nodes[0].NodeLifecycleState) {
			t.Fatalf(
				"decoded node lifecycle = %#v, want %#v",
				decoded.Graph.Nodes[0].NodeLifecycleState,
				definition.Graph.Nodes[0].NodeLifecycleState,
			)
		}
		if !reflect.DeepEqual(decoded.Graph.Nodes[1].Expires, definition.Graph.Nodes[1].Expires) {
			t.Fatalf(
				"decoded expiry = %#v, want %#v",
				decoded.Graph.Nodes[1].Expires,
				definition.Graph.Nodes[1].Expires,
			)
		}
	})
}

func TestLoopDefinitionDocumentPreservesGraphAuthoring(t *testing.T) {
	t.Run("Should preserve every authored graph value across the public document boundary", func(t *testing.T) {
		t.Parallel()

		const source = `apiVersion: compozy.loop/v1
kind: Loop
meta:
  name: graph-authoring-contract
  catalog: {}
  x-meta: retained
contract:
  goal: Ship safely
  definition_of_done: The release is healthy
  iteration_cap: 3
  no_progress:
    window: 2
  budget:
    tokens: 0
    wall_clock_sec: 0
graph:
  x-graph: retained
  nodes:
    - id: fan_percent
      class: control
      kind: fan-out
      collection: "{{ .inputs.items }}"
      bind_as: item
      index_as: item_index
      x-node: retained
      strategy:
        kind: best_effort
        threshold: "66%"
        missing: acceptable
    - id: fan_count
      class: control
      kind: fan-out
      collection: "{{ .inputs.items }}"
      strategy:
        kind: best_effort
        threshold:
          count: 2
    - id: fan_shorthand
      class: control
      kind: fan-out
      collection: "{{ .inputs.items }}"
      strategy: fail_fast
    - id: publish
      class: action
      kind: transform
      review:
        prompt: Review before publishing.
        x-review: retained
        decisions: [approve, edit, reject, respond]
        responders:
          agents: deny
        on_reject:
          route: rejected
  edges:
    - from: fan_percent
      to: publish
      x-edge: retained
x-root: retained
`

		definition, err := dsl.Parse([]byte(source))
		if err != nil {
			t.Fatalf("dsl.Parse() error = %v", err)
		}
		document, err := contract.NewLoopDefinitionDocument(definition)
		if err != nil {
			t.Fatalf("NewLoopDefinitionDocument() error = %v", err)
		}
		wire, err := json.Marshal(document)
		if err != nil {
			t.Fatalf("json.Marshal(document) error = %v", err)
		}
		var received contract.LoopDefinitionDocument
		if err := json.Unmarshal(wire, &received); err != nil {
			t.Fatalf("json.Unmarshal(document) error = %v", err)
		}
		var decoded dsl.Definition
		if err := received.Decode(&decoded); err != nil {
			t.Fatalf("LoopDefinitionDocument.Decode() error = %v", err)
		}
		want, err := dsl.Serialize(definition)
		if err != nil {
			t.Fatalf("dsl.Serialize(original) error = %v", err)
		}
		got, err := dsl.Serialize(decoded)
		if err != nil {
			t.Fatalf("dsl.Serialize(decoded) error = %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("decoded definition:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestSessionPayloadJSONShape(t *testing.T) {
	// Invariant: public lineage reports effective MCP names without replacing persisted intent.
	// Owner: public lineage boundary; canonical suite: session payload (UT-107).
	t.Run("Should publish effective servers for inherited lineage [UT-107]", func(t *testing.T) {
		t.Parallel()
		for _, effective := range [][]string{{"linear", "sentry"}, {}} {
			lineage := &store.SessionLineage{
				RootSessionID:       "root",
				EffectiveMCPServers: effective,
				PermissionPolicy: store.SessionPermissionPolicy{
					MCPServersMode: store.PermissionInherit,
					MCPServers:     []string{"stale-snapshot"},
				},
			}
			payload := contract.SessionLineagePayloadFromStore(lineage)
			if !slices.Equal(payload.PermissionPolicy.MCPServers, effective) {
				t.Fatalf("public authority=%+v", payload.PermissionPolicy)
			}
			if !slices.Equal(lineage.PermissionPolicy.MCPServers, []string{"stale-snapshot"}) {
				t.Fatal("public mapper mutated stored intent")
			}
		}
	})

	t.Run("Should preserve session payload JSON shape", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 7, 10, 30, 0, 0, time.UTC)
		ttl := now.Add(time.Hour)
		payload := core.SessionPayloadFromInfo(&session.Info{
			ID:                "sess-1",
			InstanceID:        "ainst-1",
			Name:              "demo",
			AgentName:         "coder",
			Provider:          "fake",
			Model:             "gpt-test",
			ReasoningEffort:   "high",
			Speed:             speedpkg.SpeedFast,
			RuntimeStatus:     session.RuntimeStatusReady,
			RuntimeTransition: session.RuntimeTransitionLiveConfiguration,
			RuntimeFailure:    "provider rejected compozy_claim_RAWTOKEN123",
			SpeedResolution: &speedpkg.Resolution{
				Requested: speedpkg.SpeedFast,
				Status:    speedpkg.ResolutionApplied,
			},
			WorkspaceID:  "ws_alpha",
			Workspace:    "/workspace",
			State:        session.StateActive,
			ACPSessionID: "acp-123",
			Lineage: &store.SessionLineage{
				RootSessionID: "sess-1",
				SpawnDepth:    0,
				TTLExpiresAt:  &ttl,
				SpawnBudget:   store.SessionSpawnBudget{TTLSeconds: 3600},
				PermissionPolicy: store.SessionPermissionPolicy{
					Tools:                  []string{"read"},
					MaterializedTools:      true,
					MaterializedMCPServers: true,
				},
			},

			CreatedAt:    now,
			UpdatedAt:    now,
			ACPCapsKnown: true,
			ACPCaps: acp.Caps{
				SupportsLoadSession: true,
				SupportedModes:      []string{"chat"},
				ConfigOptions: []acp.SessionConfigOption{
					{
						ID:             "model",
						Label:          "Model",
						Category:       "model",
						Kind:           acp.SessionConfigOptionKindSelect,
						CurrentValueID: "gpt-test",
						Values: []acp.SessionConfigOptionValue{
							{Value: "gpt-test", Label: "GPT Test"},
						},
					},
					{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high"},
					{
						ID:          "fast",
						Category:    "model_config",
						Kind:        acp.SessionConfigOptionKindBoolean,
						CurrentBool: new(true),
					},
				},
			},
		})

		var got map[string]any
		marshalJSON(t, payload, &got)

		if got["instance_id"] != "ainst-1" || got["agent_name"] != "coder" ||
			got["workspace_id"] != "ws_alpha" ||
			got["workspace_path"] != "/workspace" {
			t.Fatalf("session JSON = %#v", got)
		}
		if _, exists := got["provider"]; exists {
			t.Fatalf("session JSON leaked top-level provider: %#v", got)
		}
		runtime, ok := got["runtime"].(map[string]any)
		if !ok {
			t.Fatalf("runtime type = %T, want object", got["runtime"])
		}
		if runtime["status"] != "ready" || runtime["transition"] != "live_configuration" ||
			runtime["acp_session_id"] != "acp-123" {
			t.Fatalf("runtime JSON = %#v", runtime)
		}
		if failure, ok := runtime["failure"].(string); !ok || strings.Contains(failure, "compozy_claim_RAWTOKEN123") {
			t.Fatalf("runtime failure = %#v, want redacted diagnostic", runtime["failure"])
		}
		effective, ok := runtime["effective"].(map[string]any)
		if !ok || effective["provider"] != "fake" || effective["model"] != "gpt-test" ||
			effective["reasoning_effort"] != "high" || effective["speed"] != "fast" {
			t.Fatalf("runtime effective JSON = %#v", runtime["effective"])
		}
		speedResolution, ok := effective["speed_resolution"].(map[string]any)
		if !ok ||
			speedResolution["requested"] != "fast" ||
			speedResolution["status"] != "applied" {
			t.Fatalf("speed_resolution JSON = %#v", effective["speed_resolution"])
		}
		if _, exists := got["stop_reason"]; exists {
			t.Fatalf("session JSON should omit empty stop_reason: %#v", got)
		}
		if _, exists := got["stop_detail"]; exists {
			t.Fatalf("session JSON should omit empty stop_detail: %#v", got)
		}
		lineage, ok := got["lineage"].(map[string]any)
		if !ok {
			t.Fatalf("lineage type = %T, want object", got["lineage"])
		}
		if lineage["root_session_id"] != "sess-1" || lineage["spawn_depth"] != float64(0) {
			t.Fatalf("lineage JSON = %#v", lineage)
		}
		if _, exists := lineage["permission_policy_json"]; exists {
			t.Fatalf("lineage JSON leaked raw policy storage: %#v", lineage)
		}
		// Internal grant provenance must not change the public permission-policy shape.
		permissions, ok := lineage["permission_policy"].(map[string]any)
		if !ok {
			t.Fatalf("permission_policy type = %T", lineage["permission_policy"])
		}
		if _, leaked := permissions["materialized_tools"]; leaked {
			t.Fatal("internal tool provenance leaked")
		}
		if _, leaked := permissions["materialized_mcp_servers"]; leaked {
			t.Fatal("internal MCP provenance leaked")
		}
		acpCaps, ok := runtime["acp_caps"].(map[string]any)
		if !ok {
			t.Fatalf("acp_caps type = %T, want object", got["acp_caps"])
		}
		if acpCaps["supports_load_session"] != true {
			t.Fatalf("acp_caps JSON = %#v", acpCaps)
		}
		configOptions, ok := acpCaps["config_options"].([]any)
		if !ok || len(configOptions) != 3 {
			t.Fatalf("config_options JSON = %#v", acpCaps["config_options"])
		}
		configOption, ok := configOptions[0].(map[string]any)
		if !ok {
			t.Fatalf("config option type = %T, want object", configOptions[0])
		}
		if configOption["id"] != "model" || configOption["kind"] != "select" ||
			configOption["category"] != "model" || configOption["current_value_id"] != "gpt-test" {
			t.Fatalf("config option JSON = %#v", configOption)
		}
		if _, exists := configOption["current"]; exists {
			t.Fatalf("config option JSON retained untyped current: %#v", configOption)
		}
		values, ok := configOption["values"].([]any)
		if !ok || len(values) != 1 {
			t.Fatalf("config option values JSON = %#v", configOption["values"])
		}
		firstValue, ok := values[0].(map[string]any)
		if !ok {
			t.Fatalf("config option value type = %T, want object", values[0])
		}
		if firstValue["value"] != "gpt-test" || firstValue["label"] != "GPT Test" {
			t.Fatalf("config option value JSON = %#v", firstValue)
		}
	})

	t.Run("Should project lineage kind and origin only when the session carries them", func(t *testing.T) {
		t.Parallel()

		var forked map[string]any
		marshalJSON(t, contract.SessionPayload{
			Lineage: contract.SessionLineagePayloadFromStore(&store.SessionLineage{
				ParentSessionID: "sess-source", RootSessionID: "sess-source", SpawnDepth: 1,
				Kind: store.LineageKindFork, OriginMessageID: "msg_1", OriginAgentName: "codex",
			}),
			Derivation: &contract.SessionDerivationPayload{
				Kind: store.LineageKindFork, SourceSessionID: "sess-source",
				Seed: store.SessionDerivationSeedReplay, FirstPrompt: store.SessionDerivationFirstPromptStaged,
			},
		}, &forked)
		lineage, ok := forked["lineage"].(map[string]any)
		if !ok || lineage["kind"] != "fork" || lineage["origin_message_id"] != "msg_1" ||
			lineage["origin_agent_name"] != "codex" {
			t.Fatalf("fork lineage JSON = %#v, want kind and origin fields", forked["lineage"])
		}
		derivation, ok := forked["derivation"].(map[string]any)
		if !ok || derivation["kind"] != "fork" || derivation["source_session_id"] != "sess-source" ||
			derivation["seed"] != "replay" || derivation["first_prompt"] != "staged" {
			t.Fatalf("fork derivation JSON = %#v, want the derivation summary", forked["derivation"])
		}

		var root map[string]any
		marshalJSON(t, contract.SessionPayload{
			Lineage: contract.SessionLineagePayloadFromStore(&store.SessionLineage{RootSessionID: "sess-root"}),
		}, &root)
		rootLineage, ok := root["lineage"].(map[string]any)
		if !ok {
			t.Fatalf("root lineage type = %T, want object", root["lineage"])
		}
		for _, field := range []string{"kind", "origin_message_id", "origin_agent_name"} {
			if _, exists := rootLineage[field]; exists {
				t.Fatalf("root lineage JSON = %#v, want %q omitted", rootLineage, field)
			}
		}
		if _, exists := root["derivation"]; exists {
			t.Fatalf("root session JSON = %#v, want derivation omitted", root)
		}
	})
}

func TestACPCapsPayloadFromACP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		caps  acp.Caps
		known bool
		want  *contract.ACPCapsPayload
	}{
		{
			name: "Should omit capabilities before ACP negotiation",
		},
		{
			name:  "Should preserve negotiated all-false capabilities",
			known: true,
			want:  &contract.ACPCapsPayload{},
		},
		{
			name:  "Should preserve each negotiated prompt capability independently",
			known: true,
			caps: acp.Caps{
				PromptImage:           true,
				PromptEmbeddedContext: true,
			},
			want: &contract.ACPCapsPayload{
				PromptImage:           true,
				PromptEmbeddedContext: true,
			},
		},
		{
			name:  "Should project the fork and resume session capabilities independently",
			known: true,
			caps:  acp.Caps{SupportsForkSession: true},
			want:  &contract.ACPCapsPayload{SupportsForkSession: true},
		},
		{
			name:  "Should project the resume session capability without fork",
			known: true,
			caps:  acp.Caps{SupportsResumeSession: true},
			want:  &contract.ACPCapsPayload{SupportsResumeSession: true},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := contract.ACPCapsPayloadFromACP(test.caps, test.known)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("ACPCapsPayloadFromACP() = %#v, want %#v", got, test.want)
			}
		})
	}

	t.Run("Should encode the fork and resume capabilities as snake_case wire fields", func(t *testing.T) {
		t.Parallel()

		payload := contract.ACPCapsPayloadFromACP(acp.Caps{SupportsForkSession: true}, true)
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var fields map[string]any
		if err := json.Unmarshal(encoded, &fields); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if fields["supports_fork_session"] != true || fields["supports_resume_session"] != false {
			t.Fatalf("ACPCapsPayload JSON = %s, want supports_fork_session=true supports_resume_session=false", encoded)
		}
	})
}

func TestRuntimeActivityJSONPreservesZeroMetrics(t *testing.T) {
	t.Run("Should preserve zero metrics in runtime activity payload", func(t *testing.T) {
		t.Parallel()

		var got map[string]any
		marshalJSON(t, contract.RuntimeActivityPayload{}, &got)

		assertZeroMetricField(t, got, "iteration_current")
		assertZeroMetricField(t, got, "iteration_max")
		assertZeroMetricField(t, got, "idle_seconds")
		assertZeroMetricField(t, got, "elapsed_seconds")
	})

	t.Run("Should preserve zero metrics in session activity health payload", func(t *testing.T) {
		t.Parallel()

		var got map[string]any
		marshalJSON(t, contract.SessionActivityHealthPayload{
			SessionID: "sess-health",
			Status:    "active",
		}, &got)

		assertZeroMetricField(t, got, "iteration_current")
		assertZeroMetricField(t, got, "iteration_max")
		assertZeroMetricField(t, got, "idle_seconds")
		assertZeroMetricField(t, got, "elapsed_seconds")
	})
}

func TestCreateSessionRequestJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should decode session identity and workspace fields", func(t *testing.T) {
		t.Parallel()

		var req contract.CreateSessionRequest
		if err := json.Unmarshal(
			[]byte(`{"agent_name":"coder","name":"planning","workspace":"alpha"}`),
			&req,
		); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if req.AgentName != "coder" || req.Name != "planning" || req.Workspace != "alpha" {
			t.Fatalf("request = %#v", req)
		}
	})

	t.Run("Should preserve workspace path", func(t *testing.T) {
		t.Parallel()

		var req contract.CreateSessionRequest
		if err := json.Unmarshal(
			[]byte(`{"agent_name":"coder","workspace_path":"/workspace"}`),
			&req,
		); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if req.WorkspacePath != "/workspace" {
			t.Fatalf("request = %#v", req)
		}
	})

	t.Run("Should hard-delete runtime and prompt fields", func(t *testing.T) {
		t.Parallel()

		req := contract.CreateSessionRequest{
			AgentName: "coder",
			Workspace: "alpha",
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var decoded contract.CreateSessionRequest
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded != req {
			t.Fatalf("decoded = %#v", decoded)
		}
		var shape map[string]any
		if err := json.Unmarshal(raw, &shape); err != nil {
			t.Fatalf("json.Unmarshal(map) error = %v", err)
		}
		for _, field := range []string{"provider", "model", "reasoning_effort", "speed", "prompt"} {
			if _, ok := shape[field]; ok {
				t.Fatalf("shape = %#v, want %q omitted", shape, field)
			}
		}
	})
}

func TestSendPromptRequestJSONShape(t *testing.T) {
	t.Run("Should preserve an optional runtime snapshot with the prompt", func(t *testing.T) {
		t.Parallel()

		req := contract.SendPromptRequest{
			Message:        "Review this change.",
			MessageID:      "msg-prompt-json-shape",
			IdempotencyKey: "idem-prompt-json-shape",
			Runtime: &contract.PromptRuntimeSelectionPayload{
				Provider:        "codex",
				Model:           "gpt-5.4",
				ReasoningEffort: "high",
				Speed:           contract.SpeedFast,
				ACPOptions: []contract.AgentACPOptionSelection{
					{ID: "context", ValueID: "1m"},
					{ID: "thinking", BoolValue: new(true)},
				},
			},
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var decoded contract.SendPromptRequest
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Runtime == nil || decoded.Runtime.Provider != "codex" ||
			decoded.Runtime.Model != "gpt-5.4" || decoded.Runtime.ReasoningEffort != "high" ||
			decoded.Runtime.Speed != contract.SpeedFast || len(decoded.Runtime.ACPOptions) != 2 ||
			decoded.Runtime.ACPOptions[0].ID != "context" || decoded.Runtime.ACPOptions[0].ValueID != "1m" ||
			decoded.Runtime.ACPOptions[1].ID != "thinking" || decoded.Runtime.ACPOptions[1].BoolValue == nil ||
			!*decoded.Runtime.ACPOptions[1].BoolValue {
			t.Fatalf("decoded runtime = %#v", decoded.Runtime)
		}
		if decoded.MessageID != "msg-prompt-json-shape" || decoded.IdempotencyKey != "idem-prompt-json-shape" {
			t.Fatalf("decoded prompt identity = %#v", decoded)
		}
		var shape map[string]json.RawMessage
		if err := json.Unmarshal(raw, &shape); err != nil {
			t.Fatalf("json.Unmarshal(prompt shape) error = %v", err)
		}
		for field, want := range map[string]string{
			"message_id":      "msg-prompt-json-shape",
			"idempotency_key": "idem-prompt-json-shape",
		} {
			var got string
			if err := json.Unmarshal(shape[field], &got); err != nil {
				t.Fatalf("json.Unmarshal(prompt shape %q) error = %v", field, err)
			}
			if got != want {
				t.Fatalf("prompt shape %q = %q, want %q", field, got, want)
			}
		}
		var runtimeShape map[string]json.RawMessage
		if err := json.Unmarshal(shape["runtime"], &runtimeShape); err != nil {
			t.Fatalf("json.Unmarshal(runtime shape) error = %v", err)
		}
		var optionShapes []map[string]json.RawMessage
		if err := json.Unmarshal(runtimeShape["acp_options"], &optionShapes); err != nil {
			t.Fatalf("json.Unmarshal(runtime ACP options shape) error = %v", err)
		}
		for index, optionShape := range optionShapes {
			valueFields := 0
			for _, field := range []string{"value_id", "bool_value"} {
				if _, ok := optionShape[field]; ok {
					valueFields++
				}
			}
			if valueFields != 1 {
				t.Fatalf("runtime ACP option %d has %d public values: %#v", index, valueFields, optionShape)
			}
			for _, field := range []string{"type", "value", "transport_model"} {
				if _, ok := optionShape[field]; ok {
					t.Fatalf("runtime ACP option %d exposes private field %q: %#v", index, field, optionShape)
				}
			}
		}
	})

	t.Run("Should round-trip prompt attachment refs on the wire", func(t *testing.T) {
		t.Parallel()

		req := contract.SendPromptRequest{
			MessageID:      "msg-prompt-attachments",
			IdempotencyKey: "idem-prompt-attachments",
			Attachments: []contract.PromptAttachmentRef{{
				ID:       "att_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Name:     "shot.png",
				MIMEType: "image/png",
				Bytes:    2048,
				SHA256:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Kind:     contract.PromptAttachmentKindImage,
				Width:    640,
				Height:   480,
			}},
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var decoded contract.SendPromptRequest
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if len(decoded.Attachments) != 1 {
			t.Fatalf("decoded attachments = %#v, want 1 ref", decoded.Attachments)
		}
		got := decoded.Attachments[0]
		if got.ID != req.Attachments[0].ID || got.Name != "shot.png" ||
			got.MIMEType != "image/png" || got.Bytes != 2048 ||
			got.SHA256 != req.Attachments[0].SHA256 ||
			got.Kind != contract.PromptAttachmentKindImage ||
			got.Width != 640 || got.Height != 480 {
			t.Fatalf("decoded attachment = %#v, want %#v", got, req.Attachments[0])
		}
		var shape map[string]json.RawMessage
		if err := json.Unmarshal(raw, &shape); err != nil {
			t.Fatalf("json.Unmarshal(attachment shape) error = %v", err)
		}
		var attachments []map[string]json.RawMessage
		if err := json.Unmarshal(shape["attachments"], &attachments); err != nil {
			t.Fatalf("json.Unmarshal(attachments) error = %v", err)
		}
		if len(attachments) != 1 {
			t.Fatalf("attachments shape = %#v, want 1 object", attachments)
		}
		for _, field := range []string{"id", "name", "mime_type", "bytes", "sha256", "kind", "width", "height"} {
			if _, ok := attachments[0][field]; !ok {
				t.Fatalf("attachment shape missing %q: %#v", field, attachments[0])
			}
		}
	})
}

func TestPromptRuntimeSelectionFromPayload(t *testing.T) {
	t.Run("Should canonicalize whitespace at the API boundary", func(t *testing.T) {
		t.Parallel()

		selection := contract.PromptRuntimeSelectionFromPayload(&contract.PromptRuntimeSelectionPayload{
			Provider:        " codex ",
			Model:           " gpt-5.6 ",
			ReasoningEffort: " high ",
			Speed:           contract.SpeedFast,
			ACPOptions: []contract.AgentACPOptionSelection{
				{ID: " context ", ValueID: " 1m "},
				{ID: "thinking", BoolValue: new(true)},
			},
		})
		if selection == nil {
			t.Fatal("PromptRuntimeSelectionFromPayload() = nil, want selection")
		}
		if selection.Provider != "codex" || selection.Model != "gpt-5.6" ||
			selection.ReasoningEffort != "high" || selection.Speed != contract.SpeedFast ||
			len(selection.ACPOptions) != 2 || selection.ACPOptions[0].ID != "context" ||
			selection.ACPOptions[0].ValueID != "1m" || selection.ACPOptions[1].ID != "thinking" ||
			selection.ACPOptions[1].BoolValue == nil || !*selection.ACPOptions[1].BoolValue {
			t.Fatalf("PromptRuntimeSelectionFromPayload() = %#v, want canonical selection", selection)
		}
	})

	t.Run("Should project a canonical payload and preserve nil", func(t *testing.T) {
		t.Parallel()

		if payload := contract.PromptRuntimeSelectionPayloadFromSelection(nil); payload != nil {
			t.Fatalf("PromptRuntimeSelectionPayloadFromSelection(nil) = %#v, want nil", payload)
		}
		payload := contract.PromptRuntimeSelectionPayloadFromSelection(&session.RuntimeSelection{
			Provider: " codex ", Model: " gpt-5.6 ", ReasoningEffort: " high ",
			Speed: contract.SpeedFast,
			ACPOptions: []acp.SessionConfigOptionSelection{
				{ID: " context ", ValueID: " 1m "},
				{ID: "thinking", BoolValue: new(true)},
			},
		})
		if payload == nil || payload.Provider != "codex" || payload.Model != "gpt-5.6" ||
			payload.ReasoningEffort != contract.ReasoningEffort("high") || payload.Speed != contract.SpeedFast ||
			len(payload.ACPOptions) != 2 || payload.ACPOptions[0].ID != "context" ||
			payload.ACPOptions[0].ValueID != "1m" || payload.ACPOptions[1].ID != "thinking" ||
			payload.ACPOptions[1].BoolValue == nil || !*payload.ACPOptions[1].BoolValue {
			t.Fatalf("PromptRuntimeSelectionPayloadFromSelection() = %#v, want canonical payload", payload)
		}
	})
}

func TestSessionPayloadJSONIncludesSessionStopFields(t *testing.T) {
	t.Run("Should include session stop fields in JSON", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 7, 10, 30, 0, 0, time.UTC)
		payload := core.SessionPayloadFromInfo(&session.Info{
			ID:          "sess-stopped",
			Name:        "demo",
			AgentName:   "coder",
			WorkspaceID: "ws_alpha",
			Workspace:   "/workspace",
			State:       session.StateStopped,
			StopReason:  store.StopUserCanceled,
			StopDetail:  "requested by API",
			Failure: &store.SessionFailure{
				Kind:    store.FailureCanceled,
				Summary: "requested by API",
			},
			CreatedAt: now,
			UpdatedAt: now,
		})

		var got map[string]any
		marshalJSON(t, payload, &got)

		if got["stop_reason"] != string(store.StopUserCanceled) {
			t.Fatalf("stop_reason = %#v, want %q", got["stop_reason"], store.StopUserCanceled)
		}
		if got["stop_detail"] != "requested by API" {
			t.Fatalf("stop_detail = %#v, want %q", got["stop_detail"], "requested by API")
		}
		failure, ok := got["failure"].(map[string]any)
		if !ok {
			t.Fatalf("failure = %#v, want object", got["failure"])
		}
		if failure["kind"] != string(store.FailureCanceled) || failure["summary"] != "requested by API" {
			t.Fatalf("failure JSON = %#v", failure)
		}
	})
}

func TestWorkspacePayloadPreservesOmitEmptyBehavior(t *testing.T) {
	t.Run("Should preserve workspace omit-empty behavior", func(t *testing.T) {
		t.Parallel()

		payload := contract.WorkspacePayload{
			ID:        "ws_alpha",
			RootDir:   "/workspace",
			AddDirs:   []string{},
			Name:      "alpha",
			CreatedAt: time.Date(2026, 4, 7, 10, 30, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 4, 7, 11, 30, 0, 0, time.UTC),
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		if _, exists := got["default_agent"]; exists {
			t.Fatalf("default_agent should be omitted: %#v", got)
		}
		addDirs, ok := got["add_dirs"].([]any)
		if !ok {
			t.Fatalf("add_dirs type = %T, want array", got["add_dirs"])
		}
		if len(addDirs) != 0 {
			t.Fatalf("add_dirs length = %d, want 0", len(addDirs))
		}
	})
}

func TestFallbackRoutePayloadsJSONShape(t *testing.T) { // UT-018
	t.Parallel()

	t.Run("Should omit an empty role route command and its fingerprint", func(t *testing.T) {
		t.Parallel()

		var got map[string]any
		marshalJSON(t, contract.RoleFallbackStatus{Provider: "cursor", Model: "grok-4.6"}, &got)
		for _, key := range []string{"command", "command_fingerprint"} {
			if _, exists := got[key]; exists {
				t.Fatalf("%s should be omitted for an inherit route: %#v", key, got)
			}
		}
		got = map[string]any{}
		marshalJSON(t, contract.RoleFallbackStatus{
			Provider: "claude", Model: "haiku-4-5",
			Command: "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp", CommandFingerprint: "sha256:abc",
		}, &got)
		if got["command"] != "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp" ||
			got["command_fingerprint"] != "sha256:abc" {
			t.Fatalf("role route = %#v, want command and command_fingerprint", got)
		}
	})

	t.Run("Should always marshal the settings route command", func(t *testing.T) {
		t.Parallel()

		var got map[string]any
		marshalJSON(t, contract.SettingsRoleFallbackPayload{Provider: "claude", Model: "haiku-4-5"}, &got)
		if command, exists := got["command"]; !exists || command != "" {
			t.Fatalf("settings route command = %#v (present %t), want empty string", command, exists)
		}
	})

	t.Run("Should marshal the agent fallback chain", func(t *testing.T) {
		t.Parallel()

		var got map[string]any
		marshalJSON(t, contract.AgentPayload{
			Name: "reviewer", FallbackChain: []contract.RoleFallbackStatus{{Provider: "cursor", Model: "grok-4.6"}},
		}, &got)
		chain, ok := got["fallback_chain"].([]any)
		if !ok || len(chain) != 1 {
			t.Fatalf("agent fallback_chain = %#v, want one route", got["fallback_chain"])
		}
		got = map[string]any{}
		marshalJSON(t, contract.AgentPayload{Name: "reviewer"}, &got)
		if _, exists := got["fallback_chain"]; exists {
			t.Fatalf("agent fallback_chain should be omitted without routes: %#v", got)
		}
	})
}

func TestAgentEventPayloadRoundTripsThroughJSON(t *testing.T) {
	t.Parallel()

	t.Run("Should round-trip prompt runtime with agent event payload data", func(t *testing.T) {
		t.Parallel()

		inputTokens := int64(12)
		event := (acp.AgentEvent{
			Type:      acp.EventTypePermission,
			SessionID: "sess-1",
			TurnID:    "turn-1",
			Timestamp: time.Date(2026, 4, 7, 10, 30, 0, 0, time.UTC),
			Action:    "fs/read_text_file",
			Resource:  "/tmp/file.txt",
			Decision:  "pending",
			Error:     "",
			Usage: &acp.TokenUsage{
				TurnID:      "turn-1",
				InputTokens: &inputTokens,
				Timestamp:   time.Date(2026, 4, 7, 10, 30, 1, 0, time.UTC),
			},
			Raw: []byte(`{"ok":true}`),
		}).WithRequestID("req-1").WithPromptRuntime(&acp.PromptRuntime{
			Provider:        "codex",
			Model:           "gpt-5.6",
			ReasoningEffort: "high",
			Speed:           speedpkg.SpeedFast,
		})

		payload := core.AgentEventPayloadFromEvent(event)
		var roundTrip contract.AgentEventPayload
		marshalJSON(t, payload, &roundTrip)

		if roundTrip.Type != event.Type || roundTrip.RequestID != event.RequestIDValue() ||
			roundTrip.Action != event.Action {
			t.Fatalf("roundTrip payload = %#v", roundTrip)
		}
		if roundTrip.Usage == nil || roundTrip.Usage.InputTokens == nil || *roundTrip.Usage.InputTokens != inputTokens {
			t.Fatalf("usage payload = %#v", roundTrip.Usage)
		}
		if string(roundTrip.Raw) != `{"ok":true}` {
			t.Fatalf("raw payload = %s", string(roundTrip.Raw))
		}
		if roundTrip.PromptRuntime == nil || roundTrip.PromptRuntime.Provider != "codex" ||
			roundTrip.PromptRuntime.Model != "gpt-5.6" ||
			roundTrip.PromptRuntime.ReasoningEffort != contract.ReasoningEffort("high") ||
			roundTrip.PromptRuntime.Speed != contract.SpeedFast {
			t.Fatalf("prompt runtime payload = %#v", roundTrip.PromptRuntime)
		}
	})
}

func TestAutomationJobPayloadJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve automation job JSON shape", func(t *testing.T) {
		t.Parallel()

		nextRun := time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
		payload := contract.JobPayload{
			ID:          "job-1",
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        "nightly-review",
			AgentName:   "coder",
			WorkspaceID: "ws-alpha",
			Prompt:      "review repo",
			Schedule: &automationpkg.ScheduleSpec{
				Mode:                automationpkg.ScheduleModeEvery,
				Interval:            "1h",
				CatchUpPolicy:       automationpkg.SchedulerCatchUpPolicyRunOnce,
				MisfireGraceSeconds: 120,
			},
			Task: &automationpkg.JobTaskConfig{
				Title: "Review findings",
				Owner: &taskpkg.Ownership{
					Kind: taskpkg.OwnerKindAutomation,
					Ref:  "rule:nightly-review",
				},
			},
			Enabled: true,
			Retry: automationpkg.RetryConfig{
				Strategy:   automationpkg.RetryStrategyBackoff,
				MaxRetries: 2,
				BaseDelay:  "1m",
			},
			FireLimit: automationpkg.FireLimitConfig{
				Max:    5,
				Window: "24h",
			},
			Source:    automationpkg.JobSourceDynamic,
			CreatedAt: time.Date(2026, 4, 11, 11, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 4, 11, 11, 30, 0, 0, time.UTC),
			NextRun:   &nextRun,
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		if got["scope"] != string(automationpkg.AutomationScopeWorkspace) {
			t.Fatalf("scope = %#v, want %q", got["scope"], automationpkg.AutomationScopeWorkspace)
		}
		if got["workspace_id"] != "ws-alpha" {
			t.Fatalf("workspace_id = %#v, want %q", got["workspace_id"], "ws-alpha")
		}
		if got["source"] != string(automationpkg.JobSourceDynamic) {
			t.Fatalf("source = %#v, want %q", got["source"], automationpkg.JobSourceDynamic)
		}
		scheduleValue, ok := got["schedule"].(map[string]any)
		if !ok ||
			scheduleValue["catch_up_policy"] != string(automationpkg.SchedulerCatchUpPolicyRunOnce) ||
			scheduleValue["misfire_grace_seconds"] != float64(120) {
			t.Fatalf("schedule = %#v, want run once catch up with 120 second grace", got["schedule"])
		}
		taskValue, ok := got["task"].(map[string]any)
		if !ok || taskValue["title"] != "Review findings" {
			t.Fatalf("task = %#v, want populated task config", got["task"])
		}
		if _, exists := got["next_run"]; !exists {
			t.Fatalf("job payload missing next_run: %#v", got)
		}
	})
}

func TestAutomationTriggerPayloadJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve automation trigger JSON shape", func(t *testing.T) {
		t.Parallel()

		payload := contract.TriggerPayload{
			ID:                   "trigger-1",
			Scope:                automationpkg.AutomationScopeWorkspace,
			Name:                 "deploy-review",
			AgentName:            "coder",
			WorkspaceID:          "ws-alpha",
			Prompt:               `review {{ index .Data "payload" }}`,
			Event:                "webhook",
			Filter:               map[string]string{"branch": "main"},
			Enabled:              true,
			Retry:                automationpkg.DefaultRetryConfig(),
			FireLimit:            automationpkg.DefaultFireLimitConfig(),
			Source:               automationpkg.JobSourceDynamic,
			WebhookID:            "wbh_123",
			EndpointSlug:         "deploy-review",
			WebhookSecretPresent: true,
			WebhookSecretHash:    "sha256:redacted",
			CreatedAt:            time.Date(2026, 4, 11, 11, 0, 0, 0, time.UTC),
			UpdatedAt:            time.Date(2026, 4, 11, 11, 30, 0, 0, time.UTC),
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		if got["scope"] != string(automationpkg.AutomationScopeWorkspace) {
			t.Fatalf("scope = %#v, want %q", got["scope"], automationpkg.AutomationScopeWorkspace)
		}
		if got["workspace_id"] != "ws-alpha" {
			t.Fatalf("workspace_id = %#v, want %q", got["workspace_id"], "ws-alpha")
		}
		if got["source"] != string(automationpkg.JobSourceDynamic) {
			t.Fatalf("source = %#v, want %q", got["source"], automationpkg.JobSourceDynamic)
		}
		if got["endpoint_slug"] != "deploy-review" {
			t.Fatalf("endpoint_slug = %#v, want %q", got["endpoint_slug"], "deploy-review")
		}
		if got["webhook_id"] != "wbh_123" {
			t.Fatalf("webhook_id = %#v, want %q", got["webhook_id"], "wbh_123")
		}
		if got["webhook_secret_present"] != true || got["webhook_secret_hash"] != "sha256:redacted" {
			t.Fatalf(
				"webhook secret metadata = %#v/%#v, want redacted metadata",
				got["webhook_secret_present"],
				got["webhook_secret_hash"],
			)
		}
		if _, exists := got["webhook_secret_ref"]; exists {
			t.Fatalf("trigger payload includes webhook_secret_ref: %#v", got)
		}
	})

	t.Run("Should derive redacted webhook secret metadata from internal triggers", func(t *testing.T) {
		t.Parallel()

		sourceFilter := map[string]string{"branch": "main"}
		payload := contract.TriggerPayloadFromTrigger(automationpkg.Trigger{
			ID:               "trigger-1",
			ProfileID:        "profile-marketing",
			Scope:            automationpkg.AutomationScopeWorkspace,
			Name:             "deploy-review",
			AgentName:        "coder",
			WorkspaceID:      "ws-alpha",
			Prompt:           `review {{ index .Data "payload" }}`,
			Event:            "webhook",
			Filter:           sourceFilter,
			Enabled:          true,
			Retry:            automationpkg.DefaultRetryConfig(),
			FireLimit:        automationpkg.DefaultFireLimitConfig(),
			Source:           automationpkg.JobSourceDynamic,
			WebhookID:        "wbh_123",
			EndpointSlug:     "deploy-review",
			WebhookSecretRef: "vault:automation/triggers/deploy-review/webhook-secret",
			CreatedAt:        time.Date(2026, 4, 11, 11, 0, 0, 0, time.UTC),
			UpdatedAt:        time.Date(2026, 4, 11, 11, 30, 0, 0, time.UTC),
		})
		sourceFilter["branch"] = "mutated"

		if !payload.WebhookSecretPresent || !strings.HasPrefix(payload.WebhookSecretHash, "sha256:") {
			t.Fatalf("webhook secret metadata = %#v, want redacted metadata", payload)
		}
		if payload.ProfileID != "profile-marketing" {
			t.Fatalf("payload.ProfileID = %q, want profile-marketing", payload.ProfileID)
		}
		if got, want := payload.Filter["branch"], "main"; got != want {
			t.Fatalf("payload.Filter[branch] = %q, want %q", got, want)
		}
	})
}

func TestAutomationUpdateRequestsHasChanges(t *testing.T) {
	t.Parallel()

	name := "updated"
	prompt := "updated prompt"
	schedule := automationpkg.ScheduleSpec{
		Mode:     automationpkg.ScheduleModeEvery,
		Interval: "1h",
	}
	retry := automationpkg.RetryConfig{
		Strategy:   automationpkg.RetryStrategyBackoff,
		MaxRetries: 2,
		BaseDelay:  "1m",
	}
	fireLimit := automationpkg.FireLimitConfig{
		Max:    3,
		Window: "15m",
	}
	event := "session.created"
	filter := map[string]string{"kind": "session"}
	webhookID := "wbh_123"
	endpointSlug := "deploy-review"
	secret := "secret"
	inputCommand := "scripts/next-spec.sh"
	disabled := false

	t.Run("Should report changes for automation job update requests", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name string
			req  contract.UpdateJobRequest
			want bool
		}{
			{
				name: "Should return false for an empty job update",
				req:  contract.UpdateJobRequest{},
				want: false,
			},
			{
				name: "Should return true when the job name is set",
				req:  contract.UpdateJobRequest{Name: &name},
				want: true,
			},
			{
				name: "Should return true when the job prompt is set",
				req:  contract.UpdateJobRequest{Prompt: &prompt},
				want: true,
			},
			{
				name: "Should return true when the job schedule is set",
				req:  contract.UpdateJobRequest{Schedule: &schedule},
				want: true,
			},
			{
				name: "Should return true when the job loop input command is set",
				req:  contract.UpdateJobRequest{LoopInputCommand: &inputCommand},
				want: true,
			},
			{
				name: "Should return true when the job enabled flag is set",
				req:  contract.UpdateJobRequest{Enabled: &disabled},
				want: true,
			},
			{
				name: "Should return true when the job retry policy is set",
				req:  contract.UpdateJobRequest{Retry: &retry},
				want: true,
			},
			{
				name: "Should return true when the job fire limit is set",
				req:  contract.UpdateJobRequest{FireLimit: &fireLimit},
				want: true,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				if got := tc.req.HasChanges(); got != tc.want {
					t.Fatalf("UpdateJobRequest.HasChanges() = %v, want %v", got, tc.want)
				}
			})
		}
	})

	t.Run("Should report changes for automation trigger update requests", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name string
			req  contract.UpdateTriggerRequest
			want bool
		}{
			{
				name: "Should return false for an empty trigger update",
				req:  contract.UpdateTriggerRequest{},
				want: false,
			},
			{
				name: "Should return true when the trigger name is set",
				req:  contract.UpdateTriggerRequest{Name: &name},
				want: true,
			},
			{
				name: "Should return true when the trigger prompt is set",
				req:  contract.UpdateTriggerRequest{Prompt: &prompt},
				want: true,
			},
			{
				name: "Should return true when the trigger event is set",
				req:  contract.UpdateTriggerRequest{Event: &event},
				want: true,
			},
			{
				name: "Should return true when the trigger filter is set",
				req:  contract.UpdateTriggerRequest{Filter: filter},
				want: true,
			},
			{
				name: "Should return true when the webhook secret value is set",
				req:  contract.UpdateTriggerRequest{WebhookSecretValue: &secret},
				want: true,
			},
			{
				name: "Should return true when the trigger enabled flag is set",
				req:  contract.UpdateTriggerRequest{Enabled: &disabled},
				want: true,
			},
			{
				name: "Should return true when the trigger retry policy is set",
				req:  contract.UpdateTriggerRequest{Retry: &retry},
				want: true,
			},
			{
				name: "Should return true when the trigger fire limit is set",
				req:  contract.UpdateTriggerRequest{FireLimit: &fireLimit},
				want: true,
			},
			{
				name: "Should return true when the trigger webhook id is set",
				req:  contract.UpdateTriggerRequest{WebhookID: &webhookID},
				want: true,
			},
			{
				name: "Should return true when the trigger endpoint slug is set",
				req:  contract.UpdateTriggerRequest{EndpointSlug: &endpointSlug},
				want: true,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				if got := tc.req.HasChanges(); got != tc.want {
					t.Fatalf("UpdateTriggerRequest.HasChanges() = %v, want %v", got, tc.want)
				}
			})
		}
	})
}

func TestTaskPayloadJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should marshal task payload JSON shape", func(t *testing.T) {
		t.Parallel()

		payload := contract.TaskPayload{
			ID:           "task-1",
			Identifier:   "TASK-1",
			Scope:        taskpkg.ScopeWorkspace,
			WorkspaceID:  "ws-alpha",
			ParentTaskID: "task-root",

			Title:       "Review task",
			Description: "Check the API layer",
			Status:      taskpkg.TaskStatusInProgress,
			Owner:       &taskpkg.Ownership{Kind: taskpkg.OwnerKindPool, Ref: "reviewers"},
			CreatedBy:   taskpkg.ActorIdentity{Kind: taskpkg.ActorKindHuman, Ref: "local-user"},
			Origin:      taskpkg.Origin{Kind: taskpkg.OriginKindHTTP, Ref: "tasks.create"},
			CreatedAt:   time.Date(2026, 4, 14, 10, 0, 0, 0, time.UTC),
			UpdatedAt:   time.Date(2026, 4, 14, 10, 5, 0, 0, time.UTC),
			Metadata:    json.RawMessage(`{"priority":"high"}`),
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		if got["workspace_id"] != "ws-alpha" {
			t.Fatalf("task JSON = %#v", got)
		}
		createdBy, ok := got["created_by"].(map[string]any)
		if !ok || createdBy["kind"] != string(taskpkg.ActorKindHuman) || createdBy["ref"] != "local-user" {
			t.Fatalf("created_by JSON = %#v", got["created_by"])
		}
		origin, ok := got["origin"].(map[string]any)
		if !ok || origin["kind"] != string(taskpkg.OriginKindHTTP) || origin["ref"] != "tasks.create" {
			t.Fatalf("origin JSON = %#v", got["origin"])
		}
		owner, ok := got["owner"].(map[string]any)
		if !ok || owner["kind"] != string(taskpkg.OwnerKindPool) || owner["ref"] != "reviewers" {
			t.Fatalf("owner JSON = %#v", got["owner"])
		}
		if _, exists := got["metadata"]; !exists {
			t.Fatalf("task JSON missing metadata: %#v", got)
		}
	})

	t.Run("Should omit zero-valued optional task timestamps", func(t *testing.T) {
		t.Parallel()

		payload := contract.TaskPayload{
			ID:        "task-1",
			Scope:     taskpkg.ScopeGlobal,
			Title:     "Review task",
			Status:    taskpkg.TaskStatusReady,
			CreatedBy: taskpkg.ActorIdentity{Kind: taskpkg.ActorKindHuman, Ref: "local-user"},
			Origin:    taskpkg.Origin{Kind: taskpkg.OriginKindHTTP, Ref: "tasks.create"},
			CreatedAt: time.Date(2026, 4, 14, 10, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 4, 14, 10, 5, 0, 0, time.UTC),
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		if _, exists := got["closed_at"]; exists {
			t.Fatalf("task JSON unexpectedly included closed_at: %#v", got)
		}
	})
}

func TestTaskRunPayloadJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should marshal task run payload JSON shape", func(t *testing.T) {
		t.Parallel()

		startedAt := time.Date(2026, 4, 14, 10, 1, 0, 0, time.UTC)
		payload := contract.TaskRunPayload{
			ID:                   "run-1",
			TaskID:               "task-1",
			Status:               taskpkg.TaskRunStatusRunning,
			Attempt:              2,
			ClaimedBy:            &taskpkg.ActorIdentity{Kind: taskpkg.ActorKindHuman, Ref: "local-user"},
			SessionID:            "sess-1",
			WorktreeID:           "wt-run-1",
			ResolvedWorktreeMode: contract.ResolvedWorktreeModePerRun,
			Origin:               taskpkg.Origin{Kind: taskpkg.OriginKindHTTP, Ref: "tasks.start_run"},
			IdempotencyKey:       "key-1",

			QueuedAt:  time.Date(2026, 4, 14, 10, 0, 0, 0, time.UTC),
			StartedAt: &startedAt,
			Result:    json.RawMessage(`{"ok":true}`),
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		if got["session_id"] != "sess-1" || got["idempotency_key"] != "key-1" {
			t.Fatalf("task run JSON = %#v", got)
		}
		if got["worktree_id"] != "wt-run-1" || got["resolved_worktree_mode"] != "per_run" {
			t.Fatalf("task run worktree JSON = %#v", got)
		}
		if got["status"] != taskpkg.TaskRunStatusRunning.String() {
			t.Fatalf("task run JSON = %#v", got)
		}
	})

	t.Run("Should omit zero-valued optional run timestamps", func(t *testing.T) {
		t.Parallel()

		payload := contract.TaskRunPayload{
			ID:       "run-1",
			TaskID:   "task-1",
			Status:   taskpkg.TaskRunStatusQueued,
			Attempt:  1,
			Origin:   taskpkg.Origin{Kind: taskpkg.OriginKindHTTP, Ref: "tasks.enqueue_run"},
			QueuedAt: time.Date(2026, 4, 14, 10, 0, 0, 0, time.UTC),
		}

		var got map[string]any
		marshalJSON(t, payload, &got)

		for _, field := range []string{"claimed_at", "started_at", "ended_at"} {
			if _, exists := got[field]; exists {
				t.Fatalf("task run JSON unexpectedly included %s: %#v", field, got)
			}
		}
	})
}

func TestUpdateTaskRequestHasChanges(t *testing.T) {
	t.Parallel()

	title := "updated"
	owner := &taskpkg.Ownership{Kind: taskpkg.OwnerKindPool, Ref: "reviewers"}
	metadata := json.RawMessage(`{"priority":"high"}`)

	testCases := []struct {
		name string
		req  contract.UpdateTaskRequest
		want bool
	}{
		{name: "Should return false when no task changes are set", req: contract.UpdateTaskRequest{}, want: false},
		{name: "Should return true when title is set", req: contract.UpdateTaskRequest{Title: &title}, want: true},

		{name: "Should return true when owner is set", req: contract.UpdateTaskRequest{Owner: owner}, want: true},
		{
			name: "Should return true when metadata is set",
			req:  contract.UpdateTaskRequest{Metadata: &metadata},
			want: true,
		},
		{
			name: "Should return true when clear owner is set",
			req:  contract.UpdateTaskRequest{ClearOwner: true},
			want: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := tc.req.HasChanges(); got != tc.want {
				t.Fatalf("UpdateTaskRequest.HasChanges() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSessionGoalCommandRequestValidationShouldKeepOperationsClosed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		request contract.SessionGoalCommandRequest
		wantErr bool
	}{
		{
			name: "Should accept set with objective",
			request: contract.SessionGoalCommandRequest{
				Operation: contract.SessionGoalOperationSet,
				Objective: "Ship it",
			},
		},
		{
			name: "Should accept replace with expected run and runtime",
			request: contract.SessionGoalCommandRequest{
				Operation: contract.SessionGoalOperationReplace, Objective: "Ship it",
				ExpectedRunID: "run-1", Runtime: &contract.PromptRuntimeSelectionPayload{Provider: "cursor"},
			},
		},
		{
			name:    "Should accept status without mutation fields",
			request: contract.SessionGoalCommandRequest{Operation: contract.SessionGoalOperationStatus},
		},
		{
			name:    "Should accept stop without mutation fields",
			request: contract.SessionGoalCommandRequest{Operation: contract.SessionGoalOperationStop},
		},
		{
			name:    "Should reject set without objective",
			request: contract.SessionGoalCommandRequest{Operation: contract.SessionGoalOperationSet},
			wantErr: true,
		},
		{
			name: "Should reject replace without expected run",
			request: contract.SessionGoalCommandRequest{
				Operation: contract.SessionGoalOperationReplace,
				Objective: "Ship it",
			},
			wantErr: true,
		},
		{
			name: "Should reject clear with runtime",
			request: contract.SessionGoalCommandRequest{
				Operation: contract.SessionGoalOperationClear,
				Runtime:   &contract.PromptRuntimeSelectionPayload{Provider: "cursor"},
			},
			wantErr: true,
		},
		{
			name:    "Should reject unknown operation",
			request: contract.SessionGoalCommandRequest{Operation: "launch"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.request.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func marshalJSON[T any](t *testing.T, value any, target *T) {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
}

func assertZeroMetricField(t *testing.T, payload map[string]any, field string) {
	t.Helper()

	value, exists := payload[field]
	if !exists {
		t.Fatalf("payload missing zero metric field %q: %#v", field, payload)
	}
	if value != float64(0) {
		t.Fatalf("payload[%q] = %#v, want JSON zero", field, value)
	}
}

// Invariant: complete public Marketplace wire fixtures survive strict decoding and encoding byte-for-byte after JSON whitespace normalization.
// Owner: API contract; canonical contract suite. Retired MCP acquisition has no success contract.
func TestMarketplaceWireFixtures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		payload any
	}{
		{"list.json", &contract.MarketplaceListResponse{}},
		{"entry.json", &contract.MarketplaceEntryResponse{}},
		{"sources.json", &contract.MarketplaceSourcesResponse{}},
		{"install-request.json", &contract.InstallExtensionRequest{}},
		{"install-201.json", &contract.ExtensionPayload{}},
		{"install-409-source-changed.json", &contract.ExtensionOperationErrorPayload{}},
		{"install-409-name-conflict.json", &contract.ExtensionOperationErrorPayload{}},
		{"install-422-inputs.json", &contract.ExtensionOperationErrorPayload{}},
	} {
		t.Run("Should preserve "+tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := os.ReadFile(filepath.Join("testdata", "marketplace", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(tc.payload); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			var expected bytes.Buffer
			if err := json.Compact(&expected, raw); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(encoded, expected.Bytes()) {
				t.Fatalf("wire fixture changed: %s\n%s", tc.name, encoded)
			}
		})
	}
}

// Invariant: the public continue/derive wire fixtures from _dx.md survive strict decoding and
// encoding byte-for-byte. Owner: API contract; canonical contract suite (UT-042 and UT-043
// goldens, including the native fork pending and failed shapes).
func TestSessionDeriveWireFixtures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		payload any
	}{
		{"continue-runtime.json", &contract.ContinueSessionRequest{}},
		{"continue-route.json", &contract.ContinueSessionRequest{}},
		{"continue-replace-source.json", &contract.ContinueSessionRequest{}},
		{"continue-replay-child-deleted.json", &contract.SessionDeriveResponse{}},
		{"preview.json", &contract.SessionDerivePreviewResponse{}},
		{"fork-message.json", &contract.ForkSessionRequest{}},
		{"fork-native-pending.json", &contract.SessionDeriveResponse{}},
		{"fork-native-attempt-failed.json", &contract.SessionDeriveResponse{}},
		{"derivation-native-failed.json", &contract.SessionDerivationPayload{}},
	} {
		t.Run("Should preserve "+tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := os.ReadFile(filepath.Join("testdata", "session-derive", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(tc.payload); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			var expected bytes.Buffer
			if err := json.Compact(&expected, raw); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(encoded, expected.Bytes()) {
				t.Fatalf("wire fixture changed: %s\n%s", tc.name, encoded)
			}
		})
	}
}

// Invariant: unknown worktree numbers stay absent while known zero stays zero (UT-034).
// Owner: public payload mapping; canonical contract suite.
func TestSubagentWorktreePayload(t *testing.T) {
	t.Parallel()
	// Invariant: unobserved settlement facts remain absent on the public wire (UT-034).
	// Owner: contract projection; this canonical suite also owns known-zero preservation.
	t.Run("Should omit all settlement facts while the isolated child is running", func(t *testing.T) {
		t.Parallel()
		row := session.Subagent{
			Isolation: "worktree",
			Status:    "running",
			Worktree: &store.SubagentWorktreeState{
				ID:      "wt",
				Name:    "name",
				Branch:  "run/name",
				BaseRef: "main",
				Path:    "/checkout",
			},
		}
		raw, err := json.Marshal(contract.SubagentFromDomain(&row).Worktree)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"base_sha", "head_sha", "commits_ahead", "dirty_files", "observed_at", "pull_request_status", "pull_request"} {
			if _, present := decoded[key]; present {
				t.Fatalf("unobserved %s was emitted: %s", key, raw)
			}
		}
	})
	t.Run("Should map static and observed facts without fabricating unknown integers", func(t *testing.T) {
		t.Parallel()
		row := session.Subagent{Isolation: "worktree", Worktree: &store.SubagentWorktreeState{
			ID: "wt", Name: "name", Branch: "run/name", BaseRef: "main", BaseSHA: "base", Path: "/checkout",
			Facts: store.SubagentWorktreeFacts{HeadSHA: "head", DirtyFiles: new(0), PRStatus: "unknown"},
		}}
		payload := contract.SubagentFromDomain(&row)
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		var wt map[string]any
		if err := json.Unmarshal(decoded["worktree"], &wt); err != nil {
			t.Fatal(err)
		}
		if _, ok := wt["commits_ahead"]; ok {
			t.Fatal(wt)
		}
		if _, ok := wt["pull_request"]; ok {
			t.Fatal(wt)
		}
		if wt["dirty_files"] != float64(0) || wt["base_sha"] != "base" || wt["branch"] != "run/name" {
			t.Fatal(wt)
		}
		row.Isolation = "shared"
		if contract.SubagentFromDomain(&row).Worktree != nil {
			t.Fatal("shared checkout exposed worktree facts")
		}
	}) // Invariant: child activity is additive on the wire and absent while unknown.
	t.Run("Should map child activity and omit it when unknown", func(t *testing.T) {
		t.Parallel()
		row := session.Subagent{}
		raw, err := json.Marshal(contract.SubagentFromDomain(&row))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(`"child_activity"`)) {
			t.Fatalf("unknown child activity was emitted: %s", raw)
		}
		row.ChildActivity = store.SubagentChildActivityStopped
		raw, err = json.Marshal(contract.SubagentFromDomain(&row))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(raw, []byte(`"child_activity":"stopped"`)) {
			t.Fatalf("child activity = %s", raw)
		}
	})
	// Invariant: a child session deleted leaves a NULL child_session_id, so a
	// terminal row can never still report a live cached child.
	t.Run("Should report a terminal orphaned child activity as stopped", func(t *testing.T) {
		t.Parallel()
		child := "child"
		for _, status := range []string{
			store.SubagentStatusCompleted, store.SubagentStatusFailed,
			store.SubagentStatusCanceled, store.SubagentStatusInterrupted,
		} {
			for _, activity := range []store.SubagentChildActivity{
				store.SubagentChildActivityWorking, store.SubagentChildActivityIdle,
			} {
				row := session.Subagent{}
				row.Status, row.ChildActivity = status, activity
				if got := contract.SubagentFromDomain(&row).ChildActivity; got != "stopped" {
					t.Fatalf("orphan status=%s activity=%s: got %q", status, activity, got)
				}
				row.ChildSessionID = &child
				if got := contract.SubagentFromDomain(&row).ChildActivity; got !=
					contract.SubagentChildActivity(activity.String()) {
					t.Fatalf("live status=%s activity=%s: got %q", status, activity, got)
				}
				row.ChildSessionID = nil
				row.Status = store.SubagentStatusRunning
				if got := contract.SubagentFromDomain(&row).ChildActivity; got !=
					contract.SubagentChildActivity(activity.String()) {
					t.Fatalf("running activity=%s: got %q", activity, got)
				}
			}
		}
	})
}
