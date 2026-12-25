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
	"testing/synctest"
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
		expected := slices.Clone(legacyBlockTypes)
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
	t.Run("Should accept only a known presentation [UT-007]", func(t *testing.T) {
		t.Parallel()
		if _, err := validateTree(&protocol.Panel{Presentation: "team"}, "swarm"); err != nil {
			t.Fatal(err)
		}
		_, err := validateTree(&protocol.Panel{Presentation: "board"}, "swarm")
		if err == nil || !strings.Contains(err.Error(), "presentation") || !strings.Contains(err.Error(), "board") {
			t.Fatalf("validateTree error = %v, want the path presentation", err)
		}
	})
	t.Run("Should accept the smallest team tree of another producer [UT-061]", func(t *testing.T) {
		t.Parallel()
		wire, err := json.Marshal(smallestTeamTree())
		if err != nil {
			t.Fatal(err)
		}
		var tree protocol.Panel
		if err := json.Unmarshal(wire, &tree); err != nil {
			t.Fatal(err)
		}
		if _, err := validateTree(&tree, "nightly"); err != nil {
			t.Fatal(err)
		}
		var roles []string
		walkPanel(&tree, func(block *protocol.PanelBlock) bool {
			if block.Role != "" {
				roles = append(roles, block.Role)
				if !slices.Contains(legacyBlockTypes, block.Type) {
					t.Errorf("role %q uses the block type %q, which an older host cannot draw", block.Role, block.Type)
				}
			}
			return true
		})
		if want := []string{"tasks", "entries", "feed", "team"}; !slices.Equal(roles, want) {
			t.Fatalf("roles = %v, want %v", roles, want)
		}
	})
}

// smallestTeamTree uses only the public builders, as an extension author does.
func smallestTeamTree() contracts.Panel {
	feed := panel.Feed("feed", contracts.PanelWindow{})
	feed.Role = "feed"
	tree := panel.New(
		panel.Header(contracts.PanelBlock{
			ID: "run-1", Title: "Nightly build",
			State: &contracts.PanelState{Word: "Working", Tone: "info", Code: "open"},
		}),
		panel.Tabs(
			panel.Tab("overview", "Overview", panel.Progress(contracts.PanelBlock{Role: "tasks", Total: 0})),
			panel.Tab("activity", "Activity", panel.Timeline(contracts.PanelBlock{
				ID: "entries", Role: "entries", Range: &contracts.PanelRange{From: 1, To: 2},
			})),
			panel.Tab("messages", "Conversation", feed),
			panel.Tab("members", "Team", panel.List(contracts.PanelBlock{ID: "team", Role: "team"})),
		),
	)
	tree.Presentation = contracts.PanelPresentationTeam
	return tree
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
			func(string, cmdpalette.ProfileLens) ([]Contribution, error) { return items, nil }, nil, nil, nil, nil)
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
		enabled := items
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
		items = enabled
		info.Annotation = &store.SessionAnnotation{Namespace: "swarm", Key: "next", Kind: "lead"}
		result, err = service.List(t.Context(), scope)
		if err != nil || len(result.Panels) != 3 || result.Panels[0].Badge != nil {
			t.Fatalf("a new annotation has the badge of the removed one: %+v, %v", result, err)
		}
	})

	t.Run("Should read scoped attention summaries and render citations once [UT-028]", func(t *testing.T) {
		t.Parallel()
		scope := fixtureScope()
		registry := &actionFixtureRegistry{result: json.RawMessage(`{"tree":{"blocks":[
			{"type":"attention","sessions":["member","foreign","missing","member"],
			 "items":[{"id":"notice","text":"Read the report"}]},
			{"type":"text","spans":[{"type":"cite","ref":"12","text":"#12"},
			 {"type":"text","text":" and "},{"type":"cite","ref":"34"}]}
		]}}`)}
		item := fixtureContribution("swarm", "main")
		item.Manifest.Source.Tool = "ext__swarm__read"
		var reads []string
		service := New(func(_ context.Context, id string) (*session.Info, error) {
			info := fixtureSession(scope)
			info.ID = id
			switch id {
			case "foreign":
				info.ProfileID = "another-profile"
			case "missing":
				return nil, session.ErrSessionNotFound
			}
			return info, nil
		}, func(string, cmdpalette.ProfileLens) ([]Contribution, error) {
			return []Contribution{item}, nil
		}, nil, registry, nil, func(_ context.Context, id string, _ []string) ([]store.PendingInteraction, error) {
			reads = append(reads, id)
			return []store.PendingInteraction{
				{
					SessionID:     id,
					InteractionID: "permission",
					Kind:          store.PendingInteractionKindPermission,
					Title:         "Approve the deploy",
					Payload:       store.PendingInteractionPayload{Decisions: []string{"allow", "deny"}},
					CreatedAt:     time.Unix(20, 0),
				},
				{
					SessionID:     id,
					InteractionID: "question",
					Kind:          store.PendingInteractionKindClarify,
					Title:         "Choose a region",
					Payload:       store.PendingInteractionPayload{Choices: []string{"East", "West"}},
					CreatedAt:     time.Unix(10, 0),
				},
			}, nil
		})
		result, err := service.Read(t.Context(), scope, "ext.swarm.main", PanelReadQuery{})
		if err != nil {
			t.Fatal(err)
		}
		attention := result.Tree.Blocks[0].Attention
		if !slices.Equal(reads, []string{"member"}) || attention == nil || attention.UnavailableSessions != 2 ||
			len(attention.Pending) != 2 || attention.Pending[0].InteractionID != "question" ||
			!slices.Equal(attention.Pending[0].Choices, []string{"East", "West"}) ||
			!slices.Equal(attention.Pending[1].Choices, []string{"allow", "deny"}) {
			t.Fatalf("attention = %+v, pending reads = %v", attention, reads)
		}
		expected := "Choose a region\nChoices: East, West\nApprove the deploy\nChoices: allow, deny\n" +
			"Read the report\n2 sessions are unavailable.\n#12 and #34"
		if result.Text != expected {
			t.Fatalf("Read() text = %q, want %q", result.Text, expected)
		}
	})

	t.Run("Should print each continuation of a part once", func(t *testing.T) {
		t.Parallel()
		page := protocol.PanelBlock{Type: "timeline", ID: "entries", Part: "activity:sw_1", Next: "10"}
		nested := protocol.PanelBlock{Type: "text", Text: "Schema", Part: "text:sw_1:message:41", Truncated: true}
		cases := []struct {
			name string
			part protocol.PanelPart
			want []string
		}{
			{"the block has the same page as the part",
				protocol.PanelPart{Ref: page.Part, Next: page.Next, Blocks: []protocol.PanelBlock{page, nested}},
				[]string{"--part 'activity:sw_1' --cursor '10'", "--part 'text:sw_1:message:41'"}},
			{"only the part has a next page",
				protocol.PanelPart{Ref: "notes:sw_1:1:90", Next: "41", Blocks: []protocol.PanelBlock{nested}},
				[]string{"--part 'text:sw_1:message:41'", "--part 'notes:sw_1:1:90' --cursor '41'"}},
			{"the block and the part have different pages",
				protocol.PanelPart{Ref: page.Part, Next: "20", Blocks: []protocol.PanelBlock{page}},
				[]string{"--part 'activity:sw_1' --cursor '10'", "--part 'activity:sw_1' --cursor '20'"}},
		}
		for i := range cases {
			tc := &cases[i]
			var got []string
			for text := range strings.Lines(renderText(&protocol.Panel{Part: &tc.part})) {
				if command, ok := strings.CutPrefix(strings.TrimSpace(text), "More: "); ok {
					got = append(got, command)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("%s: continuations = %q, want %q", tc.name, got, tc.want)
			}
		}
	})

	t.Run("Should print the command of each pair of a graph once", func(t *testing.T) {
		t.Parallel()
		text := renderText(&protocol.Panel{Blocks: []protocol.PanelBlock{
			{
				Type: "graph",
				ID:   "pairs",
				Part: "pairs:sw_1",
				Next: "9:2",
				Nodes: []protocol.PanelNode{
					{ID: "lead", Title: "Lead"},
					{ID: "api", Title: "api"},
					{ID: "web", Title: "web"},
				},
				Edges: []protocol.PanelEdge{
					{From: "api", To: "lead", Weight: 1, Part: "talk:sw_1:api:lead"},
					{From: "lead", To: "api", Weight: 2, Part: "talk:sw_1:api:lead"},
					{From: "web", To: "lead", Weight: 1, Part: "talk:sw_1:lead:web"},
					{From: "web", To: "api", Weight: 1},
				},
			},
		}})
		want := "Lead\napi\nweb\n" +
			"api – Lead\nMore: --part 'talk:sw_1:api:lead'\n" +
			"web – Lead\nMore: --part 'talk:sw_1:lead:web'\n" +
			"More: --part 'pairs:sw_1' --cursor '9:2'"
		if text != want {
			t.Fatalf("graph text = %q, want %q", text, want)
		}
	})
}

func TestPanelActions(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the action on a quiet live panel until its revision is released", func(t *testing.T) {
		t.Parallel()
		scope := fixtureScope()
		now := time.Unix(1000, 0)
		registry := &actionFixtureRegistry{call: func(context.Context, toolspkg.Scope, toolspkg.CallRequest) error {
			return nil
		}}
		service := New(func(context.Context, string) (*session.Info, error) { return fixtureSession(scope), nil },
			func(string, cmdpalette.ProfileLens) ([]Contribution, error) {
				return []Contribution{fixtureContribution("swarm", "main")}, nil
			}, nil, registry, func() time.Time { return now }, nil)
		key := panelKey{scope, "ext.swarm.main"}
		rememberAction(t, service, key, 0)
		release := service.retainRevision(key, "r0")
		now = now.Add(idleRetention + time.Second)
		request := PanelActionRequest{Revision: "r0", ActionID: "run", IdempotencyKey: "quiet", Confirmed: true}
		if _, err := service.Action(t.Context(), scope, key.panel, request); err != nil {
			t.Fatalf("action for live revision: %v", err)
		}
		release()
		request.IdempotencyKey = "released"
		if _, err := service.Action(t.Context(), scope, key.panel, request); panelErrorCode(err) != "action_stale" {
			t.Fatalf("action for released revision: %v, want action_stale", err)
		}
	})
	t.Run("Should retain bound inputs and deduplicate actions by idempotency key [UT-065]", func(t *testing.T) {
		t.Parallel()
		scope := fixtureScope()
		now := time.Unix(1000, 0)
		var inputs []string
		registry := &actionFixtureRegistry{
			call: func(_ context.Context, scope toolspkg.Scope, req toolspkg.CallRequest) error {
				if !scope.Operator || scope.ActorKind != "human" || req.SessionID != "session" {
					t.Errorf("call scope = %+v, request = %+v", scope, req)
				}
				inputs = append(inputs, string(req.Input))
				return nil
			},
		}
		service := New(func(context.Context, string) (*session.Info, error) { return fixtureSession(scope), nil },
			func(string, cmdpalette.ProfileLens) ([]Contribution, error) {
				return []Contribution{fixtureContribution("swarm", "main")}, nil
			}, nil, registry, func() time.Time { return now }, nil)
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

	t.Run("Should finish a disconnected action and reuse its result [UT-065]", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			started := make(chan context.Context, 1)
			release := make(chan struct{})
			registry := &actionFixtureRegistry{
				call: func(ctx context.Context, _ toolspkg.Scope, _ toolspkg.CallRequest) error {
					started <- ctx
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				},
			}
			service, key := actionTestService(t, registry)
			req := PanelActionRequest{Revision: "r0", ActionID: "run", IdempotencyKey: "once"}
			requestCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			first := make(chan error, 1)
			go func() {
				_, err := service.Action(requestCtx, key.Scope, key.panel, req)
				first <- err
			}()
			execution := <-started
			cancel()
			synctest.Wait()
			select {
			case err := <-first:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("disconnected request returned %v", err)
				}
			default:
				t.Error("disconnected request is still waiting for the action")
			}
			if _, bounded := execution.Deadline(); !bounded || execution.Err() != nil {
				t.Errorf("execution needs a live, bounded context after disconnect: %v", execution.Err())
			}
			close(release)
			result, err := service.Action(t.Context(), key.Scope, key.panel, req)
			if err != nil || string(result.Result.Structured) != `{"ok":true}` || len(started) != 0 {
				t.Fatalf("retry = %+v, %v, new calls = %d", result, err, len(started))
			}
		})
	})

	t.Run("Should retry a canceled tool outcome under the same key [UT-065]", func(t *testing.T) {
		t.Parallel()
		attempts := 0
		registry := &actionFixtureRegistry{call: func(context.Context, toolspkg.Scope, toolspkg.CallRequest) error {
			attempts++
			if attempts == 1 {
				return fmt.Errorf("tool interrupted: %w", context.Canceled)
			}
			return nil
		}}
		service, key := actionTestService(t, registry)
		req := PanelActionRequest{Revision: "r0", ActionID: "run", IdempotencyKey: "retry"}
		if _, err := service.Action(t.Context(), key.Scope, key.panel, req); !errors.Is(err, context.Canceled) {
			t.Fatalf("first action error = %v", err)
		}
		if _, err := service.Action(t.Context(), key.Scope, key.panel, req); err != nil || attempts != 2 {
			t.Fatalf("retry error = %v, attempts = %d", err, attempts)
		}
	})
}

func actionTestService(t *testing.T, registry toolspkg.Registry) (*Service, panelKey) {
	t.Helper()
	key := panelKey{fixtureScope(), "ext.swarm.main"}
	service := New(func(context.Context, string) (*session.Info, error) { return fixtureSession(key.Scope), nil },
		func(string, cmdpalette.ProfileLens) ([]Contribution, error) {
			return []Contribution{fixtureContribution("swarm", "main")}, nil
		}, nil, registry, nil, nil)
	rememberAction(t, service, key, 0)
	return service, key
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
	call   func(context.Context, toolspkg.Scope, toolspkg.CallRequest) error
	result json.RawMessage
}

func (r *actionFixtureRegistry) Call(
	ctx context.Context, scope toolspkg.Scope, request toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if r.call != nil {
		if err := r.call(ctx, scope, request); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	result := r.result
	if result == nil {
		result = json.RawMessage(`{"ok":true}`)
	}
	return toolspkg.ToolResult{Structured: result}, nil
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
