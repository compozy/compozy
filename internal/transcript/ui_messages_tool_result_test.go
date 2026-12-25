package transcript

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
)

func TestToUIMessagesToolResultContract(t *testing.T) {
	t.Parallel()

	t.Run("Should project only the canonical Browser page fields for a live prompt", func(t *testing.T) {
		t.Parallel()
		const name = "compozy__browser_save_screenshot"
		event := acp.AgentEvent{
			Type: acp.EventTypeToolResult, ToolCallID: "capture", Title: name,
			Raw: json.RawMessage(`{"rawOutput":{
				"tab_id":"brw_Uppercase","title":"hidden","artifact_id":"bart_leak",
				"browser_artifact":{"tab_id":"brw_abc123","title":"Photo","url":"https://example.org/compozy_claim_secret",
					"artifact_id":"bart_Art123","browser_profile":"incognito","ephemeral":true,"screenshot_path":"hidden"}
			}}`),
		}
		for _, identity := range []toolmeta.IdentityInput{
			{Title: name}, {ToolName: "compozy__session_list"}, {ToolName: "mcp__external__browser_open"},
			{ToolName: name},
		} {
			id := toolmeta.InferCanonicalIdentity(identity)
			row := mustUIAgentSessionEvent(t, "result", 1, time.Time{}, event.WithToolIdentity(id, nil))
			live, err := UnmarshalPromptEvent(row.Content)
			if err != nil || len(live.Raw) != 0 {
				t.Fatalf("prompt decode restored provider data or failed: %v", err)
			}
			if identity.ToolName != name {
				if live.BrowserToolResult(id) != nil {
					t.Fatalf("unexpected Browser result for %v", identity)
				}
				continue
			}
			replay, err := UnmarshalAgentEvent(row.Content)
			if err != nil || replay.Raw != nil || replay.BrowserToolResult(id) != nil {
				t.Fatalf("ordinary decode changed: %v", err)
			}
			clear(live.BrowserToolResult(id))
			var got map[string]any
			if err := json.Unmarshal(live.BrowserToolResult(id), &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"raw_output": map[string]any{"browser_artifact": map[string]any{
				"tab_id": "brw_abc123", "title": "Photo", "url": "https://example.org/compozy_claim_[REDACTED]",
				"artifact_id": "bart_Art123", "browser_profile": "incognito", "ephemeral": true,
			}}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("unexpected Browser projection: %v", got)
			}
		}
	})

	t.Run("Should omit invalid or secret Browser handles from the live result", func(t *testing.T) {
		t.Parallel()
		id := toolmeta.InferCanonicalIdentity(toolmeta.IdentityInput{ToolName: "compozy__browser_open"})
		event := (acp.AgentEvent{Type: acp.EventTypeToolResult}).WithToolIdentity(id, nil)
		t.Cleanup(diagnostics.RegisterRequiredSecret("bart_RegisteredSensitiveHandle"))
		t.Cleanup(diagnostics.RegisterRequiredSecret("brw_registeredprivatetab"))
		for _, raw := range []string{
			`{"tab_id":"brw_registeredprivatetab","url":"https://example.org"}`,
			`{"tab_id":"brw_bad/id","artifact_id":"bart_valid"}`,
			`{"tab_id":"brw_compozy_claim_secret"}`,
			`{"result":{"metadata":{"tab_id":"brw_private"}}}`,
			`{"result":{"result":{"result":{"result":{"result":{"result":{"tab_id":"brw_deep"}}}}}}}`,
		} {
			if event.WithBrowserToolResult([]byte(raw), "", "").BrowserToolResult(id) != nil {
				t.Fatal("invalid tab exposed a Browser result")
			}
		}
		for _, handle := range []string{
			"bart_RegisteredSensitiveHandle", "bart_invalid-id", "bart_", "bart_compozy_claim_secret",
		} {
			raw := json.RawMessage(`{"tab_id":"brw_ok","artifact_id":"` + handle + `"}`)
			got := event.WithBrowserToolResult(raw, "", "").BrowserToolResult(id)
			if string(got) != `{"raw_output":{"tab_id":"brw_ok"}}` {
				t.Fatal("the result must retain only the valid tab")
			}
		}
	})

	t.Run("Should replace a provisional tool label with the provider result identity", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 9, 6, 10, 0, 0, 0, time.UTC)
		messages, err := ToUIMessages([]store.SessionEvent{
			mustUIAgentSessionEvent(t, "preparing", 1, at, acp.AgentEvent{
				Type: acp.EventTypeToolCall, SessionID: "session", TurnID: "turn", Timestamp: at,
				Title: "Preparing file…", ToolCallID: "write-chapter",
				Raw: json.RawMessage(`{"rawInput":{"file_path":"chapter.md","content":"Chapter"}}`),
			}),
			mustUIAgentSessionEvent(t, "written", 2, at.Add(time.Second), acp.AgentEvent{
				Type: acp.EventTypeToolResult, SessionID: "session", TurnID: "turn", Timestamp: at.Add(time.Second),
				Title: "Write", ToolCallID: "write-chapter",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":"File written"}`),
			}),
		})
		if err != nil || len(messages) != 1 {
			t.Fatalf("projected write=%#v/%v", messages, err)
		}
		part := findUIToolPart(messages[0].Parts, "tool-Write", "write-chapter")
		if part == nil || part.Title != "Write" || part.State != uiToolStateOutput ||
			!strings.Contains(string(part.Input), "chapter.md") {
			t.Fatalf("completed tool identity/input=%#v", messages[0].Parts)
		}
	})

	t.Run("Should mark failed tool result as error part", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 5, 14, 16, 0, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-call", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-tool-error",
				TurnID:     "turn-tool-error",
				Timestamp:  timestamp,
				Title:      "Bash",
				ToolCallID: "tool-error",
				Raw:        json.RawMessage("{\"rawInput\":{\"command\":\"pwd\"}}"),
			}),
			mustUIAgentSessionEvent(t, "ev-tool-result", 2, timestamp.Add(time.Second), acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-error",
				TurnID:     "turn-tool-error",
				Timestamp:  timestamp.Add(time.Second),
				Title:      "Bash",
				ToolCallID: "tool-error",
				Raw: json.RawMessage(
					"{\"sessionUpdate\":\"tool_call_update\",\"status\":\"failed\"," +
						"\"rawOutput\":{\"stderr\":\"boom\"}," +
						"\"content\":[{\"type\":\"content\",\"content\":{\"type\":\"text\",\"text\":\"boom\"}}]," +
						"\"_meta\":{\"claudeCode\":{\"toolName\":\"Bash\"}}," +
						"\"rawInput\":{\"command\":\"pwd\"}}",
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 1; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}

		toolPart := findUIToolPart(messages[0].Parts, "tool-Bash", "tool-error")
		if toolPart == nil {
			t.Fatalf("tool-Bash part not found; parts=%#v", messages[0].Parts)
		}
		if got, want := toolPart.State, uiToolStateError; got != want {
			t.Fatalf("tool part state = %q, want %q; part=%#v", got, want, *toolPart)
		}
		if !strings.Contains(toolPart.ErrorText, "boom") {
			t.Fatalf("tool part ErrorText = %q, want boom", toolPart.ErrorText)
		}
		if len(toolPart.Output) == 0 {
			t.Fatal("tool part Output = empty, want structured failure payload")
		}
	})

	t.Run("Should preserve tool input when result crosses an assistant flush", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 5, 17, 17, 0, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-call-cross", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-tool-cross",
				TurnID:     "turn-tool-cross",
				Timestamp:  timestamp,
				Title:      "Bash",
				ToolCallID: "tool-cross",
				Raw:        json.RawMessage("{\"rawInput\":{\"command\":\"pwd\"}}"),
			}),
			mustUIAgentSessionEvent(t, "ev-synthetic-cross", 2, timestamp.Add(time.Second), acp.AgentEvent{
				Type:      acp.EventTypeSyntheticReentry,
				SessionID: "sess-tool-cross",
				TurnID:    "turn-synthetic-cross",
				Timestamp: timestamp.Add(time.Second),
				Text:      "network prompt",
			}),
			mustUIAgentSessionEvent(t, "ev-tool-result-cross", 3, timestamp.Add(2*time.Second), acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-cross",
				TurnID:     "turn-tool-cross",
				Timestamp:  timestamp.Add(2 * time.Second),
				Title:      "Bash",
				ToolCallID: "tool-cross",
				Raw: json.RawMessage(
					"{\"sessionUpdate\":\"tool_call_update\",\"status\":\"completed\"," +
						"\"rawOutput\":{\"stdout\":\"workspace\"}," +
						"\"_meta\":{\"claudeCode\":{\"toolName\":\"Bash\"}}}",
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 2; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}
		resultPart := findUIToolPart(messages[0].Parts, "tool-Bash", "tool-cross")
		if resultPart == nil {
			t.Fatalf("result tool part not found in historical entry; parts=%#v", messages[0].Parts)
		}
		if got, want := resultPart.State, uiToolStateOutput; got != want {
			t.Fatalf("result tool part state = %q, want %q; part=%#v", got, want, *resultPart)
		}
		assertUIToolInput(t, resultPart, "pwd")
	})

	t.Run("Should preserve tool input when result omits turn id", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 5, 17, 17, 30, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-call-omitted-turn", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolCall,
				SessionID:  "sess-tool-omitted-turn",
				TurnID:     "turn-tool-omitted-turn",
				Timestamp:  timestamp,
				Title:      "Bash",
				ToolCallID: "tool-omitted-turn",
				Raw:        json.RawMessage("{\"rawInput\":{\"command\":\"pwd\"}}"),
			}),
			mustUIAgentSessionEvent(t, "ev-tool-result-omitted-turn", 2, timestamp.Add(time.Second), acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-omitted-turn",
				Timestamp:  timestamp.Add(time.Second),
				Title:      "Bash",
				ToolCallID: "tool-omitted-turn",
				Raw: json.RawMessage(
					"{\"sessionUpdate\":\"tool_call_update\",\"status\":\"completed\"," +
						"\"rawOutput\":{\"stdout\":\"workspace\"}," +
						"\"_meta\":{\"claudeCode\":{\"toolName\":\"Bash\"}}}",
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 1; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}
		resultPart := findUIToolPart(messages[0].Parts, "tool-Bash", "tool-omitted-turn")
		if resultPart == nil {
			t.Fatalf("result tool part not found; parts=%#v", messages[0].Parts)
		}
		if got, want := resultPart.State, uiToolStateOutput; got != want {
			t.Fatalf("result tool part state = %q, want %q; part=%#v", got, want, *resultPart)
		}
		assertUIToolInput(t, resultPart, "pwd")
	})

	t.Run("Should preserve canonical tool result output for UI replay", func(t *testing.T) {
		t.Parallel()

		timestamp := time.Date(2026, 7, 19, 5, 0, 0, 0, time.UTC)
		events := []store.SessionEvent{
			mustUIAgentSessionEvent(t, "ev-tool-result-artifact", 1, timestamp, acp.AgentEvent{
				Type:       acp.EventTypeToolResult,
				SessionID:  "sess-tool-artifact",
				TurnID:     "turn-tool-artifact",
				Timestamp:  timestamp,
				Title:      "compozy__memory_recall",
				ToolCallID: "tool-artifact",
				Raw: json.RawMessage(
					`{"sessionUpdate":"tool_call_update","status":"completed",` +
						`"content":[{"type":"content","content":{"type":"text","text":"bounded preview"}}],` +
						`"rawOutput":{"preview":"bounded preview","truncated":true,` +
						`"artifacts":[{"uri":"compozy://tool-artifacts/art_abc"}]}}`,
				),
			}),
		}

		messages, err := ToUIMessages(events)
		if err != nil {
			t.Fatalf("ToUIMessages() error = %v", err)
		}
		if got, want := len(messages), 1; got != want {
			t.Fatalf("len(messages) = %d, want %d; messages=%#v", got, want, messages)
		}
		part := findUIToolPart(messages[0].Parts, "tool-compozy__memory_recall", "tool-artifact")
		if part == nil {
			t.Fatalf("tool artifact part not found; parts=%#v", messages[0].Parts)
		}

		var payload UIAgentEventPayload
		if err := json.Unmarshal(part.Output, &payload); err != nil {
			t.Fatalf("json.Unmarshal(part.Output) error = %v; output=%s", err, string(part.Output))
		}
		var result ToolResult
		if err := json.Unmarshal(payload.Raw, &result); err != nil {
			t.Fatalf("json.Unmarshal(payload.Raw) error = %v; raw=%s", err, string(payload.Raw))
		}
		if got, want := result.Content, "bounded preview"; got != want {
			t.Fatalf("result.Content = %q, want %q", got, want)
		}
		var rawOutput map[string]any
		if err := json.Unmarshal(result.RawOutput, &rawOutput); err != nil {
			t.Fatalf("json.Unmarshal(result.RawOutput) error = %v; raw_output=%s", err, string(result.RawOutput))
		}
		if got, want := rawOutput["truncated"], true; got != want {
			t.Fatalf("raw_output.truncated = %#v, want %#v", got, want)
		}
	})
}

func findUIToolPart(parts []UIMessagePart, partType string, toolCallID string) *UIMessagePart {
	for index := range parts {
		part := &parts[index]
		if part.Type == partType && part.ToolCallID == toolCallID {
			return part
		}
	}
	return nil
}

func assertUIToolInput(t *testing.T, part *UIMessagePart, wantCommand string) {
	t.Helper()

	if part == nil {
		t.Fatal("tool part = nil, want input payload")
	}
	var input map[string]string
	if err := json.Unmarshal(part.Input, &input); err != nil {
		t.Fatalf("json.Unmarshal(part.Input) error = %v; input=%s", err, string(part.Input))
	}
	if input["command"] != wantCommand {
		t.Fatalf("tool part input command = %q, want %q; input=%s", input["command"], wantCommand, string(part.Input))
	}
}

func TestToolIdentityProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the call target and raw output after a weaker cross-turn failure", func(t *testing.T) {
		t.Parallel()
		events := []store.SessionEvent{
			{
				ID:       "call",
				Sequence: 1,
				TurnID:   "first",
				Type:     acp.EventTypeToolCall,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_call","tool_call_id":"id","tool_name":"File lib.go","tool_kind":"read","tool_input":{"Path":"lib.go"}}`,
			},
			{
				ID:       "update",
				Sequence: 2,
				TurnID:   "next",
				Type:     acp.EventTypeToolCall,
				Content:  `{"type":"tool_call","tool_call_id":"id"}`,
			},
			{
				ID:       "result",
				Sequence: 3,
				TurnID:   "next",
				Type:     acp.EventTypeToolResult,
				Content:  `{"schema":"compozy.session.event.v1","type":"tool_result","tool_call_id":"id","tool_name":"File not found","tool_error":true,"tool_result":{"raw_output":{"code":2}}}`,
			},
		}
		messages, err := ToUIMessages(events)
		if err != nil || len(messages) != 1 {
			t.Fatalf("projected messages = %#v, %v", messages, err)
		}
		part := findUIToolPart(messages[0].Parts, "tool-File lib.go", "id")
		if part == nil || part.ToolName != "" || part.ToolIdentityStrength != 3 || part.ToolTarget != "lib.go" ||
			part.CanonicalToolID != "Read" ||
			part.ToolOutcome != "failed" ||
			part.ToolVisibility != "visible" {
			t.Fatalf("part = %#v", part)
		}
		var output UIAgentEventPayload
		if err := json.Unmarshal(
			part.Output,
			&output,
		); err != nil || output.Type != "tool_result" ||
			!strings.Contains(string(output.Raw), `"raw_output":{"code":2}`) {
			t.Fatalf("output = %s, %v", part.Output, err)
		}
	})
	t.Run("Should replace presentation without mutating the previous header", func(t *testing.T) {
		t.Parallel()
		fold, err := NewEntryPartFold(
			EntryIdentity{
				Key:           "entry",
				Kind:          EntryKindAssistant,
				MessageID:     "turn",
				LogicalID:     "turn",
				StartSequence: 1,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		call := acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			TurnID:     "turn",
			ToolCallID: "call",
			Title:      "ext__test__list",
		}
		id := toolmeta.ToolIdentity{
			CanonicalToolID: call.Title,
			Category:        toolmeta.CategoryMCP,
			Strength:        4,
			Visibility:      toolmeta.VisibilityVisible,
		}
		snapshot := toolmeta.ToolPresentationSnapshot{
			Source: toolmeta.PresentationSourceDescriptor,
			Label:  "List files",
		}
		add := func(seq int64) ProjectedPartChange {
			t.Helper()
			event := mustUIAgentSessionEvent(t, call.ToolCallID, seq, time.Now(), call.WithToolIdentity(id, &snapshot))
			changes, err := fold.AppendPartChanges([]store.SessionEvent{event})
			if err != nil || len(changes) != 2 || changes[1].Part.Type != uiPartDataEvent {
				t.Fatalf("changes = %#v, %v", changes, err)
			}
			return changes[0]
		}
		initial := add(1).Part
		snapshot.Preview = "src"
		update := add(2)
		if initial.ToolPresentation == nil || initial.ToolPresentation.Preview != "" ||
			update.Before.ToolPresentation != initial.ToolPresentation ||
			update.Part.ToolPresentation == nil ||
			update.Part.ToolPresentation.Preview != "src" ||
			update.Part.ToolPresentation.Label != "List files" ||
			update.Part.ToolIdentityStrength != 4 {
			t.Fatalf("initial = %#v, update = %#v", initial, update)
		}
	})
	t.Run("Should refine prose call part type to canonical provider tool name on result", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 9, 6, 10, 0, 0, 0, time.UTC)
		call := acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "session",
			TurnID:     "turn",
			Timestamp:  at,
			Title:      "Review the diff (high effort)",
			ToolCallID: "toolu_agent",
			Raw: json.RawMessage(
				`{"rawInput":{"description":"Review the diff (high effort)","prompt":"Review the diff"}}`,
			),
		}.WithProviderToolMetadata("", "Agent", "pending").WithToolKind("think")
		result := acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			SessionID:  "session",
			TurnID:     "turn",
			Timestamp:  at.Add(time.Second),
			ToolCallID: "toolu_agent",
			Raw:        json.RawMessage(`{"status":"completed","rawOutput":"No issues found."}`),
		}.WithProviderToolMetadata("", "Agent", "completed").WithTool("Agent", nil, false)
		messages, err := ToUIMessages([]store.SessionEvent{
			mustUIAgentSessionEvent(t, "call", 1, at, call),
			mustUIAgentSessionEvent(t, "result", 2, at.Add(time.Second), result),
		})
		if err != nil || len(messages) != 1 {
			t.Fatalf("projected agent = %#v, %v", messages, err)
		}
		part := findUIToolPart(messages[0].Parts, "tool-Agent", "toolu_agent")
		if part == nil || part.Title != "Agent" ||
			part.CanonicalToolID != "Agent" || part.ToolIdentityStrength != 4 ||
			part.ToolOutcome != "completed" || part.State != uiToolStateOutput {
			t.Fatalf("agent part = %#v (all=%#v)", part, messages[0].Parts)
		}
	})
}

func TestOmitToolImages(t *testing.T) {
	t.Parallel()

	const data = "c2NyZWVuc2hvdC1ieXRlcw=="
	// The signature of a PNG file, followed by filler bytes.
	png := "iVBORw0KGgoAAAANSUhEUgAA" + strings.Repeat("QUJD", 16)
	// The next line of the same file, with the same length.
	line := strings.Repeat("QUJD", 22)
	toolEntry := func(output string) []Entry {
		return []Entry{{Message: UIMessage{ID: "turn", Role: UIRoleAssistant, Parts: []UIMessagePart{
			{Type: uiPartText, Text: "data:image/png;base64," + data},
			{Type: "tool-Read", ToolCallID: "call", Output: json.RawMessage(output)},
		}}}}
	}

	for _, tt := range []struct{ name, output, want string }{
		{
			"Should empty a Claude image block",
			`{"raw_output":[{"source":{"data":"` + data + `","media_type":"image/png","type":"base64"},"type":"image"}]}`,
			`{"raw_output":[{"source":{"data":"","media_type":"image/png","type":"base64"},"type":"image"}]}`,
		},
		{
			"Should empty a Claude file result",
			`{"file":{"base64":"` + data + `","originalSize":9007199254740993,"type":"image/png"},"type":"image"}`,
			`{"file":{"base64":"","originalSize":9007199254740993,"type":"image/png"},"type":"image"}`,
		},
		{
			"Should empty an ACP image inside a tool content wrapper",
			`[{"content":{"data":"` + data + `","mimeType":"image/jpeg","type":"image"},"type":"content"}]`,
			`[{"content":{"data":"","mimeType":"image/jpeg","type":"image"},"type":"content"}]`,
		},
		{
			"Should empty a hosted tool image",
			`{"content":[{"data":"` + data + `","mime_type":"image/webp","type":"image"}]}`,
			`{"content":[{"data":"","mime_type":"image/webp","type":"image"}]}`,
		},
		{
			"Should empty an embedded image resource",
			`{"resource":{"blob":"` + data + `","mimeType":"image/png","uri":"file:///a.png"},"type":"resource"}`,
			`{"resource":{"blob":"","mimeType":"image/png","uri":"file:///a.png"},"type":"resource"}`,
		},
		{
			"Should empty an image with an uppercase media type",
			`{"resource":{"blob":"` + data + `","mimeType":"IMAGE/SVG+XML"},"type":"resource"}`,
			`{"resource":{"blob":"","mimeType":"IMAGE/SVG+XML"},"type":"resource"}`,
		},
		{
			"Should empty Gemini inline data",
			`{"parts":[{"inlineData":{"data":"` + data + `","mimeType":"image/png"}}]}`,
			`{"parts":[{"inlineData":{"data":"","mimeType":"image/png"}}]}`,
		},
		{
			"Should empty an image data URI",
			`[{"image_url":"data:image/png;base64,` + data + `","type":"input_image"}]`,
			`[{"image_url":"data:image/png;base64,","type":"input_image"}]`,
		},
		{
			"Should empty encoded image bytes that no block declares",
			`{"data":[{"b64_json":"` + png + `"}]}`,
			`{"data":[{"b64_json":""}]}`,
		},
		{
			"Should keep the line after encoded image bytes with padding",
			`{"stdout":"` + png + `QUI=\nFAILED","wrapped":"` + png + `\n` + line + `\nQUI=\nFAILED"}`,
			`{"stdout":"\nFAILED","wrapped":"\nFAILED"}`,
		},
		{
			"Should keep the line after encoded image bytes without padding",
			`{"stderr":"` + png + `\n` + line + `\nDONE","stdout":"` + png + `\nFAILED: exit 1"}`,
			`{"stderr":"\nDONE","stdout":"\nFAILED: exit 1"}`,
		},
		{
			"Should empty a data URI with an uppercase media type",
			`{"stdout":"data:IMAGE/PNG;BASE64,` + data + `"}`,
			`{"stdout":"data:IMAGE/PNG;BASE64,"}`,
		},
		{
			"Should empty an image in a JSON text copy and keep its markup",
			`{"content":"{\"content\":[{\"data\":\"` + data + `\",\"mimeType\":\"image/png\"}],\"text\":\"<b>\"}"}`,
			`{"content":"{\"content\":[{\"data\":\"\",\"mimeType\":\"image/png\"}],\"text\":\"<b>\"}"}`,
		},
		{
			"Should empty a data URI between other text",
			`{"stdout":"Output: data:image/gif;base64,` + data + ` done"}`,
			`{"stdout":"Output: data:image/gif;base64, done"}`,
		},
		{
			"Should keep the line after a data URI",
			`{"stdout":"data:image/gif;base64,` + data + `\nNext line\ndata:image/gif;base64,QUJD\nLast"}`,
			`{"stdout":"data:image/gif;base64,\nNext line\ndata:image/gif;base64,\nLast"}`,
		},
		{
			"Should empty image bytes that the encoder wrapped into lines",
			`{"data":"QUJDQUJDQUJDQUJDQUJDQUJD\r\n` + data + `\n","mimeType":"image/png"}`,
			`{"data":"","mimeType":"image/png"}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			entries := toolEntry(tt.output)
			got := OmitToolImages(entries)
			if string(got[0].Message.Parts[1].Output) != tt.want {
				t.Fatalf("filtered output = %s, want %s", got[0].Message.Parts[1].Output, tt.want)
			}
			if !reflect.DeepEqual(entries, toolEntry(tt.output)) {
				t.Fatalf("input entries changed: %#v", entries)
			}
			if got[0].Message.Parts[0].Text != entries[0].Message.Parts[0].Text {
				t.Fatalf("message text changed: %q", got[0].Message.Parts[0].Text)
			}
		})
	}

	for _, tt := range []struct{ name, output string }{
		{"Should keep an image link", `{"type":"image","url":"https://example.org/a.png","data":"https://example.org/a.png"}`},
		{"Should keep the bytes of another media type", `{"data":"` + data + `","mimeType":"audio/wav","note":"image"}`},
		{"Should keep a file path", `{"file_path":"/tmp/image/shot.png","stdout":"saved an image"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := OmitToolImages(toolEntry(tt.output))
			if string(got[0].Message.Parts[1].Output) != tt.output {
				t.Fatalf("filtered output = %s, want %s", got[0].Message.Parts[1].Output, tt.output)
			}
		})
	}

	t.Run("Should leave the input of a stored tool event and a user message unchanged", func(t *testing.T) {
		t.Parallel()
		image := `{"data":"` + data + `","mimeType":"image/png"}`
		got := OmitEventToolImages(
			acp.EventTypeToolResult, `{"tool_input":`+image+`,"tool_result":{"raw_output":`+image+`}}`,
		)
		if want := `{"tool_input":` + image +
			`,"tool_result":{"raw_output":{"data":"","mimeType":"image/png"}}}`; got != want {
			t.Fatalf("filtered event = %s, want %s", got, want)
		}
		if got := OmitEventToolImages(acp.EventTypeUserMessage, image); got != image {
			t.Fatalf("user message = %s, want %s", got, image)
		}
	})
}

// Invariant: a reference takes the place of each different image, and its digest finds the same
// bytes in the stored tool call.
func TestReferenceToolImages(t *testing.T) {
	t.Parallel()

	const svg = "<svg xmlns='http://www.w3.org/2000/svg'/>"
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("pixels", 16)
	avif := strings.Repeat("\xfb\xff\xbf", 20)
	encoded := base64.StdEncoding.EncodeToString([]byte(png))
	encodedSVG := base64.StdEncoding.EncodeToString([]byte(svg))
	// The URL alphabet, two lines, and no padding.
	encodedAVIF := base64.RawURLEncoding.EncodeToString([]byte(avif))
	encodedAVIF = encodedAVIF[:40] + `\n` + encodedAVIF[40:]
	entriesOf := func(part UIMessagePart) []Entry {
		part.Type, part.ToolCallID = "tool-Read", "call"
		return []Entry{{Message: UIMessage{ID: "turn", Role: UIRoleAssistant, Parts: []UIMessagePart{part}}}}
	}
	type image struct{ mime, data string }

	for _, tt := range []struct {
		name, output, errorText string
		// want is the output before its references.
		want      string
		wantError string
		images    []image
	}{
		{
			name:   "Should reference the image of a provider block",
			output: `{"raw":{"raw_output":[{"source":{"data":"` + encoded + `","media_type":"image/png"},"type":"image"}]}`,
			want:   `{"raw":{"raw_output":[{"source":{"data":"","media_type":"image/png"},"type":"image"}]}`,
			images: []image{{"image/png", png}},
		},
		{
			name: "Should reference an image once when the provider repeats it as JSON text",
			output: `{"raw":{"content":"{\"data\":\"` + encoded + `\",\"mimeType\":\"image/png\"}",` +
				`"raw_output":{"data":"` + encoded + `","mimeType":"image/png"}}`,
			want: `{"raw":{"content":"{\"data\":\"\",\"mimeType\":\"image/png\"}",` +
				`"raw_output":{"data":"","mimeType":"image/png"}}`,
			images: []image{{"image/png", png}},
		},
		{
			name: "Should reference two images in the order of the output",
			output: `{"raw":{"stdout":"data:image/svg+xml;base64,` + encodedSVG +
				` and data:image/png;base64,` + encoded + `"}`,
			want:   `{"raw":{"stdout":"data:image/svg+xml;base64, and data:image/png;base64,"}`,
			images: []image{{"image/svg+xml", svg}, {"image/png", png}},
		},
		{
			name:   "Should name the type of the bytes before a wrong declared type",
			output: `{"raw":{"data":"` + encoded + `","mimeType":"image/jpeg"}`,
			want:   `{"raw":{"data":"","mimeType":"image/jpeg"}`,
			images: []image{{"image/png", png}},
		},
		{
			name:   "Should read wrapped URL base64 without padding",
			output: `{"raw":{"data":"` + encodedAVIF + `","mimeType":"image/avif"}`,
			want:   `{"raw":{"data":"","mimeType":"image/avif"}`,
			images: []image{{"image/avif", avif}},
		},
		{
			name:   "Should reference the readable start of a damaged image",
			output: `{"raw":{"data":"` + encoded[:41] + `","mimeType":"image/png"}`,
			want:   `{"raw":{"data":"","mimeType":"image/png"}`,
			images: []image{{"image/png", png[:30]}},
		},
		{
			name:      "Should reference the image of an error text",
			output:    `{"type":"tool_result"`,
			errorText: "failed: data:image/png;base64," + encoded,
			want:      `{"type":"tool_result"`,
			wantError: "failed: data:image/png;base64,",
			images:    []image{{"image/png", png}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stored := UIMessagePart{Output: json.RawMessage(tt.output + "}"), ErrorText: tt.errorText}
			entries := entriesOf(stored)
			got := ReferenceToolImages(entries)[0].Message.Parts[0]
			refs := make([]string, 0, len(tt.images))
			for _, want := range tt.images {
				digest := fmt.Sprintf("%x", sha256.Sum256([]byte(want.data)))
				refs = append(
					refs,
					fmt.Sprintf(`{"mime":%q,"digest":%q,"bytes":%d}`, want.mime, digest, len(want.data)),
				)
				found, ok := ToolPartImage(entries[0].Message.Parts[0], digest)
				if !ok || found.MIME != want.mime || string(found.Data) != want.data {
					t.Fatalf("image %s = %#v, %t, want %s with %d bytes", digest, found, ok, want.mime, len(want.data))
				}
			}
			wanted := tt.want + `,"tool_images":[` + strings.Join(refs, ",") + `]}`
			if string(got.Output) != wanted || got.ErrorText != tt.wantError {
				t.Fatalf("referenced part = %s, error %q, want %s, error %q",
					got.Output, got.ErrorText, wanted, tt.wantError)
			}
			if !reflect.DeepEqual(entries, entriesOf(stored)) {
				t.Fatalf("input entries changed: %#v", entries)
			}
		})
	}

	t.Run("Should leave an output without an image or without a place for references", func(t *testing.T) {
		t.Parallel()
		for _, output := range []string{
			`{"raw":{"stdout":"saved the image"}}`,
			`[{"data":"` + encoded + `","mimeType":"image/png"}]`,
		} {
			entries := entriesOf(UIMessagePart{Output: json.RawMessage(output)})
			if got := ReferenceToolImages(entries)[0].Message.Parts[0].Output; string(got) != output {
				t.Fatalf("referenced output = %s, want %s", got, output)
			}
			if _, ok := ToolPartImage(entries[0].Message.Parts[0], "unknown"); ok {
				t.Fatalf("ToolPartImage() found an unknown digest in %s", output)
			}
		}
	})
}
