// Suite: prompt tool identity
// Invariant: the ledger, notifier and prompt consumer share one workspace-scoped snapshot.
// Boundary IN: provider tool events and the runtime descriptor index.
// Boundary OUT: transcript folding and transport frames.
package session

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

type identityProvider struct{ removed bool }

func (*identityProvider) ID() tools.SourceRef {
	return tools.SourceRef{Kind: tools.SourceMCP, Owner: "catalog", RawServerName: "catalog", RawToolName: "list"}
}

func (p *identityProvider) List(_ context.Context, scope tools.Scope) ([]tools.Descriptor, error) {
	if p.removed {
		return nil, nil
	}
	source := p.ID()
	source.WorkspaceID = scope.WorkspaceID
	label := "Global"
	if scope.WorkspaceID != "" {
		source.Scope = "workspace"
		label = scope.WorkspaceID
	}
	return []tools.Descriptor{{
		ID: "mcp__catalog__list", ToolPresentation: tools.NewToolPresentation("List", label, "arg:status"),
		Description: "List items", InputSchema: json.RawMessage(`{"type":"object"}`),
		Backend: tools.BackendRef{Kind: tools.BackendMCP, MCPServer: "catalog", MCPTool: "list"},
		Source:  source, Visibility: tools.VisibilityModel, Risk: tools.RiskRead, ReadOnly: true, ConcurrencySafe: true,
	}}, nil
}

func (*identityProvider) Resolve(context.Context, tools.Scope, tools.ToolID) (tools.Handle, bool, error) {
	return nil, false, nil
}

type identityReader struct {
	MCPReader
	registry   *tools.RuntimeRegistry
	descriptor *toolmeta.DescriptorMetadata
	calls      int
}

func (r *identityReader) LookupToolMetadata(workspaceID, id string) (toolmeta.DescriptorMetadata, bool) {
	r.calls++
	if r.descriptor != nil {
		return *r.descriptor, true
	}
	return r.registry.LookupToolMetadata(workspaceID, id)
}

func TestPromptToolIdentitySnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should correlate routed results by turn and call ID [UT-059]", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{}
		s := &Session{currentTurnID: "a"}
		for _, name := range []string{"compozy__skill_view", "ext__swarm__done"} {
			call := acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				ToolCallID: name,
				TurnID:     "a",
			}.WithTool(
				toolmeta.RouterToolID,
				[]byte(`{"tool_id":"`+name+`"}`),
				false,
			)
			if got := manager.enrichToolIdentity(s, call).ToolIdentity().CanonicalToolID; got != name {
				t.Fatalf("call identity %q", got)
			}
		}
		for _, name := range []string{"ext__swarm__done", "compozy__skill_view"} {
			result := acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				ToolCallID: name,
				TurnID:     "a",
			}.WithTool(
				toolmeta.RouterToolID,
				nil,
				false,
			)
			if got := manager.enrichToolIdentity(s, result).ToolIdentity().CanonicalToolID; got != name {
				t.Fatalf("result identity %q", got)
			}
			late := result.WithTool("", nil, true)
			got := manager.enrichToolIdentity(s, late).ToolIdentity()
			if got.CanonicalToolID != name || got.Outcome != toolmeta.OutcomeFailed {
				t.Fatalf("late result identity = %+v", got)
			}
		}
		result := acp.AgentEvent{Type: acp.EventTypeToolResult, ToolCallID: "compozy__skill_view", TurnID: "b"}
		if got := manager.enrichToolIdentity(s, result).ToolIdentity().CanonicalToolID; got != "" {
			t.Fatalf("another turn reused identity %q", got)
		}
		if !clearPromptState(s, "a") {
			t.Fatal("failed to release the turn")
		}
		result.TurnID = "a"
		if got := manager.enrichToolIdentity(s, result).ToolIdentity().CanonicalToolID; got != "" {
			t.Fatalf("released turn retained identity %q", got)
		}
	})

	h := newHarness(t)
	provider := &identityProvider{}
	registry, err := tools.NewRegistry(tools.WithProviders(provider))
	if err != nil {
		t.Fatal(err)
	}
	reader := &identityReader{registry: registry}
	h.manager.SetMCPReader(reader)
	index := func(workspace string) {
		t.Helper()
		if _, err := registry.DiagnosticProjection(
			t.Context(),
			tools.Scope{WorkspaceID: workspace, Operator: true},
		); err != nil {
			t.Fatal(err)
		}
	}
	for _, ws := range []string{"", "ws-a", "ws-b"} {
		index(ws)
	}
	for _, tc := range []struct{ ws, label, input string }{
		{"ws-a", "ws-a", `{"ServerName":"catalog","ToolName":"list","Arguments":{"status":"scheduled"}}`},
		{"ws-b", "ws-b", `{"server":"catalog","tool":"list","arguments":{"status":"scheduled"}}`},
		{"", "Global", `{"status":"scheduled"}`},
		{"ws-a", "", `{"status":"scheduled"}`},
	} {
		before := reader.calls
		recorder := &orderedRecorder{onRecord: func(store.SessionEvent) {
			provider.removed = tc.label != ""
			index(tc.ws)
		}}
		session := &Session{
			ID:          "session-" + tc.label,
			WorkspaceID: tc.ws,
			Workspace:   h.workspace,
			AgentName:   "coder",
			recorder:    recorder,
		}
		state := &promptTurnDispatchState{session: session, turnID: "turn-1"}
		loop := &promptPumpLoopState{}
		event := acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			ToolCallID: "tc",
		}.WithTool("mcp__catalog__list", json.RawMessage(tc.input), false).
			WithToolKind("read")
		prepared, skip := h.manager.preparePromptPumpEventForDelivery(
			t.Context(),
			session,
			state,
			loop,
			event,
			false,
			false,
			&promptPumpFatal{},
		)
		if skip || !prepared.ToolIdentityEnriched() || reader.calls != before+1 {
			t.Fatalf("unexpected preparation: skip=%t calls=%d", skip, reader.calls-before)
		}
		if err := h.manager.recordPromptEventWithCost(t.Context(), state, loop, &prepared, false); err != nil {
			t.Fatal(err)
		}
		out := make(chan acp.AgentEvent, 1)
		if h.manager.sendPromptPumpEvent(t.Context(), t.Context(), out, loop, prepared, false) {
			t.Fatal("unexpected pump stop")
		}
		delivered := receivePromptEvent(t, out)
		observed := h.notifier.eventsForSession(session.ID)
		if len(recorder.events) != 1 || len(observed) != 1 {
			t.Fatalf("recorded=%d notified=%d", len(recorder.events), len(observed))
		}
		stored, err := transcript.UnmarshalAgentEvent(recorder.events[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		var want *toolmeta.ToolPresentationSnapshot
		if tc.label != "" {
			want = &toolmeta.ToolPresentationSnapshot{Source: "descriptor", Label: tc.label, Preview: "scheduled"}
		}
		if cloned := delivered.ToolPresentation(); cloned != nil {
			cloned.Label = "changed"
		}
		for _, got := range []acp.AgentEvent{delivered, observed[0], stored} {
			if !got.ToolIdentityEnriched() || got.ToolIdentity() != prepared.ToolIdentity() ||
				got.ToolIdentity().Strength != 4 ||
				!reflect.DeepEqual(got.ToolPresentation(), want) ||
				!json.Valid(got.ToolInput()) {
				t.Fatalf(
					"%s: identity=%+v presentation=%+v, want %+v",
					tc.ws,
					got.ToolIdentity(),
					got.ToolPresentation(),
					want,
				)
			}
			var outer, original map[string]any
			if json.Unmarshal(got.ToolInput(), &outer) != nil || json.Unmarshal([]byte(tc.input), &original) != nil ||
				!reflect.DeepEqual(outer, original) {
				t.Fatalf("changed input: %s", got.ToolInput())
			}
		}
		if reader.calls != before+1 {
			t.Fatalf("performed %d descriptor reads", reader.calls-before)
		}
	}
}

func TestPromptToolPresentation(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := &Session{WorkspaceID: "ws-a", Workspace: h.workspace}
	encoded, err := tools.Canonicalize("catalog", "list:open")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, input, hint, want, label string }{
		{"compozy__tool_search", `{"ServerName":"compozy-hosted-tools","ToolName":"compozy__tool_search","Arguments":{"query":"abc"}}`, "query", "abc", ""},
		{"ext__app__list", `{"server":"compozy-hosted-tools","tool":"ext__app__list","arguments":{"status":"new"}}`, "arg:status", "new", "List records"},
		{encoded.String(), `{"server":"catalog","tool":"list:open","arguments":{"status":"new"}}`, "arg:status", "new", "List records"},
		{"compozy__config_show", `{"query":"hidden"}`, "query", "", ""},
		{"mcp__app__search", `{"server":"app","tool":"search","arguments":{"query":"hidden"}}`, "none", "", "List records"},
		{"mcp__app__search", `{"ServerName":"app","ToolName":"search","Arguments":{"query":"hidden","password":"hidden"}}`, "arg:password", "", ""},
	} {
		reader := &identityReader{
			descriptor: &toolmeta.DescriptorMetadata{FriendlyVerb: "List records", Preview: tc.hint},
		}
		h.manager.SetMCPReader(reader)
		event := acp.AgentEvent{Type: acp.EventTypeToolCall}.WithTool(tc.name, json.RawMessage(tc.input), false)
		got := h.manager.enrichToolIdentity(s, event)
		snap := got.ToolPresentation()
		if got.ToolIdentity().CanonicalToolID != tc.name || got.ToolIdentity().Target != tc.want || snap == nil ||
			snap.Preview != tc.want || snap.Label != tc.label || strings.HasPrefix(tc.name, "compozy__") && snap.Source != "curated" {
			t.Fatalf("%s: identity=%+v snapshot=%+v", tc.name, got.ToolIdentity(), snap)
		}
	}
}

func TestRetainedToolSnapshotSafety(t *testing.T) {
	t.Parallel()
	preview := "api_key=raw-snapshot-secret\n" + strings.Repeat("a", 300)
	wire, err := json.Marshal(map[string]any{
		"schema":                 transcript.CanonicalSchema,
		"type":                   acp.EventTypeToolCall,
		"tool_target":            preview,
		"tool_identity_strength": 4,
		"tool_presentation": toolmeta.ToolPresentationSnapshot{
			Source:  "descriptor",
			Label:   "Invalid\nlabel",
			Preview: preview,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	event, err := transcript.UnmarshalAgentEvent(string(wire))
	if err != nil {
		t.Fatal(err)
	}
	presentation := event.ToolPresentation()
	if presentation == nil || presentation.Label != "" || presentation.Preview != event.ToolIdentity().Target ||
		strings.Contains(
			presentation.Preview,
			"raw-snapshot-secret",
		) || strings.Contains(presentation.Preview, "\n") || len([]rune(presentation.Preview)) > 256 {
		t.Fatalf("unsafe restored snapshot: %+v", presentation)
	}
}
