package sessionpanel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

func TestPanelTreeValidation(t *testing.T) {
	t.Parallel()
	t.Run("Should cap tree size and reject foreign tools and misplaced hints [UT-026]", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			tree protocol.Panel
			want string
		}{
			{protocol.Panel{Blocks: slices.Repeat([]protocol.PanelBlock{{Type: "empty"}}, 1501)}, "1500 blocks"},
			{protocol.Panel{Tabs: make([]protocol.PanelTab, 9)}, "8 tabs"},
			{protocol.Panel{Blocks: []protocol.PanelBlock{{Type: "empty", Text: strings.Repeat("x", 256<<10)}}}, "256 KiB"},
			{protocol.Panel{Blocks: []protocol.PanelBlock{{Type: "action", Action: &protocol.PanelAction{
				ID: "remove", Tool: "ext__foreign__remove", Label: "Remove",
			}}}}, ".tool"},
			{protocol.Panel{Blocks: []protocol.PanelBlock{{Type: "feed", ID: "f", Roster: true,
				Window: &protocol.PanelWindow{}}}}, ".roster"},
			{protocol.Panel{Blocks: []protocol.PanelBlock{{Type: "list", Rail: true}}}, ".rail"},
		} {
			_, err := validateTree(&tc.tree, "swarm")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateTree error = %v, want %q", err, tc.want)
			}
		}
	})
	t.Run("Should accept a future block with a fallback [UT-026]", func(t *testing.T) {
		t.Parallel()
		tree := &protocol.Panel{Blocks: []protocol.PanelBlock{{
			Type: "future", Fallback: &protocol.PanelBlock{Type: "empty", Text: "Fallback"},
		}}}
		if _, err := validateTree(tree, "swarm"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should validate original assets with the same rules as thumbnails", func(t *testing.T) {
		t.Parallel()
		series := protocol.PanelMediaSeries{
			ID: "billing", Title: "Billing", Items: []protocol.PanelMedia{{Asset: "thumb.png"}},
			Originals: []string{"original.png"},
		}
		tree := &protocol.Panel{Blocks: []protocol.PanelBlock{{
			Type: "media_strip", Series: []protocol.PanelMediaSeries{series},
		}}}
		if _, err := validateTree(tree, "swarm"); err != nil {
			t.Fatal(err)
		}
		tree.Blocks[0].Series[0].Originals = []string{"https://example.com/original.png"}
		if _, err := validateTree(tree, "swarm"); err == nil || !strings.Contains(err.Error(), ".series.originals") {
			t.Fatalf("remote original error = %v", err)
		}
		tree.Blocks[0].Series[0].Originals = []string{"original.png", "extra.png"}
		if _, err := validateTree(
			tree,
			"swarm",
		); err == nil ||
			!strings.Contains(err.Error(), "match the media items") {
			t.Fatalf("mismatched series error = %v", err)
		}
	})
	t.Run("Should identify malformed feed items [UT-026]", func(t *testing.T) {
		t.Parallel()
		var tree protocol.Panel
		err := json.Unmarshal([]byte(`{"blocks":[{"type":"feed","items":"invalid"}]}`), &tree)
		typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err)
		if !ok || typeErr.Field != "blocks.0.items" || typeErr.Type != reflect.TypeFor[[]protocol.PanelItem]() {
			t.Fatalf("decode error = %v", err)
		}
	})
	t.Run("Should validate and diff a panel authored with the Go SDK [UT-052]", func(t *testing.T) {
		t.Parallel()

		previous := sdkPanelTree("Working")
		next := sdkPanelTree("Waiting")
		wire, err := json.Marshal(previous)
		if err != nil {
			t.Fatal(err)
		}
		var tree protocol.Panel
		if err := json.Unmarshal(wire, &tree); err != nil {
			t.Fatal(err)
		}
		if _, err := validateTree(&tree, "swarm"); err != nil {
			t.Fatal(err)
		}
		var found []string
		walkPanel(&tree, func(block *protocol.PanelBlock) bool {
			found = append(found, block.Type)
			return true
		})
		slices.Sort(found)
		expected := slices.Clone(blockTypes)
		slices.Sort(expected)
		if !slices.Equal(found, expected) {
			t.Fatalf("builder block types = %v, want %v", found, expected)
		}
		ops, err := panel.Diff(previous, next)
		if err != nil {
			t.Fatal(err)
		}
		if len(ops) != 1 || ops[0].Op != "replace" || ops[0].Path != "/header/state/word" ||
			string(ops[0].Value) != `"Waiting"` {
			t.Fatalf("Diff() = %#v, want one replacement of the header state word", ops)
		}
		patched, err := cmdpalette.ApplyPanelPatch(&tree, cmdpalette.ViewPatch{Ops: []cmdpalette.PatchOp{{
			Op: ops[0].Op, Path: ops[0].Path, Value: ops[0].Value,
		}}})
		if err != nil || patched.Header.State.Word != "Waiting" {
			t.Fatalf("ApplyPanelPatch() = %#v, %v, want Waiting", patched, err)
		}
	})
}

func sdkPanelTree(word string) contracts.Panel {
	action := contracts.PanelAction{ID: "inspect", Label: "Inspect", Tool: "ext__swarm__inspect"}
	return panel.New(
		panel.Header(contracts.PanelBlock{Title: "Swarm", State: &contracts.PanelState{Word: word, Tone: "neutral"}}),
		panel.Section(contracts.PanelBlock{Blocks: []contracts.PanelBlock{
			panel.Tabs(panel.Tab("overview", "Overview")),
		}}),
		panel.Banner(contracts.PanelBlock{Text: "Working", Tone: "neutral"}),
		panel.Split(contracts.PanelBlock{}),
		panel.MetricGrid(
			contracts.PanelBlock{Metrics: []contracts.PanelMetric{{Label: "Members", Value: json.RawMessage("2")}}},
		),
		panel.Progress(
			contracts.PanelBlock{Segments: []contracts.PanelSegment{{Value: 1, Tone: "neutral", Label: "Done"}}},
		),
		panel.List(contracts.PanelBlock{Groups: []contracts.PanelRowGroup{{
			Title: "Members", Count: 1, Rows: []contracts.PanelRow{{ID: "member", Title: "Member"}},
		}}}),
		panel.Feed("feed", contracts.PanelWindow{First: 1, Last: 1, Total: 1}, contracts.PanelItem{Key: "message-1"}),
		panel.Timeline(contracts.PanelBlock{Range: &contracts.PanelRange{From: 0, To: 1}}),
		panel.Graph(contracts.PanelBlock{Nodes: []contracts.PanelNode{{ID: "lead", Title: "Lead"}}}),
		panel.MediaStrip(contracts.PanelBlock{Series: []contracts.PanelMediaSeries{{
			ID: "captures", Title: "Captures", Items: []contracts.PanelMedia{{Asset: "capture.png"}},
		}}}),
		panel.Compare(contracts.PanelBlock{
			Before: &contracts.PanelMedia{Asset: "before.png"}, After: &contracts.PanelMedia{Asset: "after.png"},
		}),
		panel.Text(contracts.PanelBlock{Spans: []contracts.PanelSpan{{Type: "text", Text: "Update"}}}),
		panel.Form(contracts.PanelBlock{
			Fields: []contracts.PanelField{{ID: "title", Type: "text", Label: "Title"}},
			Submit: &contracts.PanelSubmit{Action: contracts.PanelAction{
				ID: "plan", Label: "Save", Tool: "ext__swarm__plan", Fields: []string{"title"},
			}},
		}),
		panel.Action(contracts.PanelBlock{Action: &action}),
		panel.Menu(contracts.PanelBlock{}),
		panel.Composer(contracts.PanelBlock{
			Placeholder: "Add a note",
			Submit: &contracts.PanelSubmit{
				Action: contracts.PanelAction{
					ID: "post", Label: "Post", Tool: "ext__swarm__post", Fields: []string{"text"},
				},
				Field: "text",
			},
		}),
		panel.Attention(contracts.PanelBlock{Sessions: []string{"sess_lead"}}),
		panel.Empty(contracts.PanelBlock{Text: "No pending work"}),
	)
}

func TestPanelProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should project matching enabled panels with scoped badges in stable order [UT-028]", func(t *testing.T) {
		t.Parallel()
		scope := fixtureScope()
		info := fixtureSession(scope)
		items := []Contribution{
			fixtureContribution("swarm", "second"),
			fixtureContribution("zebra", "first"),
			fixtureContribution("swarm", "first"),
		}
		service := New(func(context.Context, string) (*session.Info, error) { return info, nil },
			func(string, cmdpalette.ProfileLens) ([]Contribution, error) { return items, nil }, nil, nil, nil)
		if err := service.Badge(t.Context(), scope, "swarm", protocol.PanelBadgeParams{
			Panel: "first", Count: 2, Tone: "attention",
		}); err != nil {
			t.Fatal(err)
		}
		result, err := service.List(t.Context(), scope)
		if err != nil || len(result.Panels) != 3 {
			t.Fatalf("List() = %+v, %v", result, err)
		}
		actual := []string{result.Panels[0].ID, result.Panels[1].ID, result.Panels[2].ID}
		if !slices.Equal(actual, []string{"ext.swarm.first", "ext.swarm.second", "ext.zebra.first"}) {
			t.Fatalf("panel order = %v", actual)
		}
		if badge := result.Panels[0].Badge; badge == nil || badge.Count != 2 || badge.Tone != "attention" {
			t.Fatalf("badge = %+v", badge)
		}
		foreign := scope
		foreign.Profile = cmdpalette.ScopedProfileLens("00000000000000000000000001", "other")
		if _, err := service.List(t.Context(), foreign); panelErrorCode(err) != "session_not_found" {
			t.Fatalf("foreign profile List() error = %v", err)
		}
		items = nil
		result, err = service.List(t.Context(), scope)
		if err != nil || len(result.Panels) != 0 {
			t.Fatalf("disabled panels List() = %+v, %v", result, err)
		}
		info.Annotation = nil
		result, err = service.List(t.Context(), scope)
		if err != nil || result.Panels == nil || len(result.Panels) != 0 {
			t.Fatalf("unannotated List() = %+v, %v", result, err)
		}
	})
}

func TestPanelActions(t *testing.T) {
	t.Parallel()
	t.Run("Should retain bound inputs and deduplicate actions by idempotency key [UT-065]", func(t *testing.T) {
		t.Parallel()
		scope := fixtureScope()
		now := time.Unix(1000, 0)
		var inputs []string
		registry := &actionFixtureRegistry{call: func(scope toolspkg.Scope, req toolspkg.CallRequest) {
			if !scope.Operator || scope.ActorKind != "human" || req.SessionID != "session" {
				t.Fatalf("call scope = %+v, request = %+v", scope, req)
			}
			inputs = append(inputs, string(req.Input))
		}}
		service := New(func(context.Context, string) (*session.Info, error) { return fixtureSession(scope), nil },
			func(string, cmdpalette.ProfileLens) ([]Contribution, error) {
				return []Contribution{fixtureContribution("swarm", "main")}, nil
			}, nil, registry, func() time.Time { return now })
		key := panelKey{scope, "ext.swarm.main"}
		for i := range 2 {
			rememberAction(t, service, key, i)
		}
		req := PanelActionRequest{Revision: "r0", ActionID: "run", IdempotencyKey: "once", Confirmed: true}
		req.Fields = map[string]json.RawMessage{"target": json.RawMessage(`"changed"`)}
		if _, err := service.Action(t.Context(), scope, key.panel, req); panelErrorCode(err) != "invalid_input" {
			t.Fatalf("field overwrite error = %v", err)
		}
		req.Fields = nil
		for range 2 {
			if _, err := service.Action(t.Context(), scope, key.panel, req); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(inputs, []string{`{"target":0}`}) {
			t.Fatalf("calls = %v", inputs)
		}
		for i := 2; i <= 9; i++ {
			rememberAction(t, service, key, i)
		}
		now = now.Add(time.Minute)
		req.IdempotencyKey = "new"
		if _, err := service.Action(t.Context(), scope, key.panel, req); panelErrorCode(err) != "action_stale" {
			t.Fatalf("evicted revision error = %v", err)
		}
	})
}

func rememberAction(t *testing.T, service *Service, key panelKey, number int) {
	t.Helper()
	action := protocol.PanelAction{ID: "run", Label: "Run", Tool: "ext__swarm__run",
		Input: map[string]json.RawMessage{"target": json.RawMessage(fmt.Sprint(number))}}
	if err := service.remember(
		key,
		fmt.Sprintf("r%d", number),
		map[string]binding{"run": {action: action}},
	); err != nil {
		t.Fatal(err)
	}
}

type actionFixtureRegistry struct {
	toolspkg.Registry
	call func(toolspkg.Scope, toolspkg.CallRequest)
}

func (r *actionFixtureRegistry) Call(
	_ context.Context, scope toolspkg.Scope, request toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	r.call(scope, request)
	return toolspkg.ToolResult{Structured: json.RawMessage(`{"ok":true}`)}, nil
}

func fixtureScope() Scope {
	return Scope{
		Profile:   cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(store.DefaultProfileID), "default"),
		Workspace: "workspace", Session: "session",
	}
}

func fixtureSession(scope Scope) *session.Info {
	return &session.Info{
		ID: scope.Session, ProfileID: string(scope.Profile.ID), WorkspaceID: scope.Workspace,
		Annotation: &store.SessionAnnotation{Namespace: "swarm", Kind: "member"},
	}
}

func fixtureContribution(extension, id string) Contribution {
	return Contribution{
		Extension: extension, Healthy: true,
		Manifest: protocol.SessionPanelManifest{
			ID: id, Title: "Swarm", Icon: "network",
			Activation: &protocol.PanelActivation{Annotation: protocol.PanelAnnotationMatch{
				Namespace: "swarm", Kinds: []string{"lead", "member"},
			}},
		},
	}
}

func panelErrorCode(err error) string {
	if panel, ok := errors.AsType[*PanelError](err); ok {
		return panel.Code
	}
	return ""
}
