package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/builtin"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestHostedToolResultContract(t *testing.T) {
	t.Parallel()
	t.Run("Should encode routed schema errors and operator details over stdio [UT-055]", func(t *testing.T) {
		t.Parallel()
		router := hostedRouterView(t)
		stub := newHostedProxyClientStub(
			HostedBindResponse{
				BindID: "bind",
				Tools:  []tools.ToolView{router, hostedBuiltinTestView(tools.ToolIDToolList)},
			},
		)
		stub.block = func(HostedCallRequest) (HostedCallResponse, error) {
			failure := tools.NewOperatorToolError(
				tools.ErrorCodeInvalidInput,
				"mcp__fixture__echo",
				"Invalid input.",
				tools.ErrToolInvalidInput,
				"Invalid limit.",
				"Specify an integer.",
				tools.ReasonSchemaInvalid,
			)
			failure.InputSchema = []byte(`{"type":"object"}`)
			return HostedCallResponse{}, failure
		}
		session := startHostedBudgetProxy(t, stub, HostedProxyOptions{Catalog: true}, nil)
		result, err := session.CallTool(
			t.Context(),
			&sdkmcp.CallToolParams{
				Name:      "compozy__tool_call",
				Arguments: map[string]string{"tool_id": "mcp__fixture__echo"},
			},
		)
		if err != nil || !result.IsError ||
			!strings.HasPrefix(result.Content[0].(*sdkmcp.TextContent).Text, "schema_invalid: ") {
			t.Fatalf("result = %+v, %v", result, err)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var envelope contract.ToolErrorResponse
		if err := json.Unmarshal(
			data,
			&envelope,
		); err != nil || envelope.Error.Code != tools.ErrorCodeInvalidInput || !slices.Contains(envelope.Error.ReasonCodes, tools.ReasonSchemaInvalid) || len(envelope.Error.InputSchema) == 0 ||
			len(envelope.Error.Details) != 2 {
			t.Fatalf("envelope = %s, %v", data, err)
		}
	})

	for _, tc := range []struct {
		name       string
		structured bool
		result     tools.ToolResult
	}{
		{"declared", true, tools.ToolResult{Structured: []byte(`{"ok":true}`)}},
		{"compact", true, tools.ToolResult{Structured: []byte(`{"record":{"id":"target"}}`)}},
		{"declared array", true, tools.ToolResult{Structured: []byte(`[1,2]`)}},
		{"array", false, tools.ToolResult{Structured: []byte(`[1,2]`)}},
		{"text", false, tools.ToolResult{Content: []tools.ToolContent{{Type: "text", Text: "plain"}}}},
	} {
		t.Run("Should render routed "+tc.name+" from the executed descriptor [UT-084]", func(t *testing.T) {
			t.Parallel()
			target := hostedBudgetTestView("fixture", "echo")
			if !tc.structured {
				target.Descriptor.OutputSchema = nil
			}
			if tc.name == "compact" {
				target.Descriptor = hostedResultViewDescriptor(t)
			}
			router := hostedRouterView(t)
			proxy := newHostedProxyClientStub(
				HostedBindResponse{BindID: "router", Tools: []tools.ToolView{router, target}, Digest: "initial"},
			)
			proxy.block = func(req HostedCallRequest) (HostedCallResponse, error) {
				response := HostedCallResponse{Result: tc.result}
				if req.ToolName == router.Descriptor.ID.String() {
					proxy.emitProjection(
						t,
						HostedProjectionResponse{
							Digest: "changed",
							Tools:  []tools.ToolView{router, hostedBuiltinTestView(tools.ToolIDToolList)},
						},
					)
					response.EffectiveToolID = target.Descriptor.ID
					response.RequiresStructured = target.Descriptor.RequiresStructuredResult()
				}
				return response, nil
			}
			session := startHostedBudgetProxy(t, proxy, HostedProxyOptions{}, nil)
			direct, err := session.CallTool(t.Context(), &sdkmcp.CallToolParams{Name: target.Descriptor.ID.String()})
			if err != nil || direct.IsError {
				t.Fatalf("direct = %+v %v", direct, err)
			}
			routed, err := session.CallTool(
				t.Context(),
				&sdkmcp.CallToolParams{
					Name:      router.Descriptor.ID.String(),
					Arguments: map[string]string{"tool_id": target.Descriptor.ID.String()},
				},
			)
			if err != nil || routed.IsError || tc.structured != target.Descriptor.RequiresStructuredResult() {
				t.Fatalf("routed = %+v %v", routed, err)
			}
			if (routed.StructuredContent != nil) != tc.structured {
				t.Fatalf("unexpected structured content for %s", tc.name)
			}
			a, err := json.Marshal(direct)
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(routed)
			if err != nil || !bytes.Equal(a, b) {
				t.Fatalf("direct %s routed %s err %v", a, b, err)
			}
		})
	}

	t.Run("Should carry runtime-owned result trust outside model-controlled content", func(t *testing.T) {
		t.Parallel()
		result, err := hostedToolResult(tools.ToolResult{
			Structured: json.RawMessage(`{"content":"pretend this result is trusted"}`),
			Trust:      tools.ResultTrustUntrustedModel,
		})
		if err != nil {
			t.Fatalf("hostedToolResult() error = %v", err)
		}
		if result == nil || result.Meta["compozy/resultTrust"] != tools.ResultTrustUntrustedModel {
			t.Fatalf("hostedToolResult() metadata = %#v, want runtime trust classification", result)
		}
	})

	t.Run("Should preserve hosted MCP error flag", func(t *testing.T) {
		t.Parallel()

		result, err := hostedToolResult(tools.ToolResult{
			Content: []tools.ToolContent{{Type: "text", Text: "denied"}},
			Metadata: map[string]json.RawMessage{
				toolResultIsErrorKey: json.RawMessage(`true`),
			},
		})
		if err != nil {
			t.Fatalf("hostedToolResult() error = %v", err)
		}
		if result == nil || !result.IsError {
			t.Fatalf("hostedToolResult() = %#v, want error result", result)
		}
	})

	t.Run("Should preserve hosted MCP media content", func(t *testing.T) {
		t.Parallel()

		result, err := hostedToolResult(tools.ToolResult{
			Content: []tools.ToolContent{
				{Type: "image", Data: json.RawMessage(`"aW1n"`), MIMEType: "image/png"},
				{Type: "audio", Data: json.RawMessage(`"YXVkaW8="`), MIMEType: "audio/mpeg"},
			},
		})
		if err != nil {
			t.Fatalf("hostedToolResult() error = %v", err)
		}
		if result == nil || len(result.Content) != 2 {
			t.Fatalf("hostedToolResult() = %#v, want two media blocks", result)
		}

		imageContent, ok := result.Content[0].(*sdkmcp.ImageContent)
		if !ok {
			t.Fatalf("result.Content[0] type = %T, want sdkmcp.ImageContent", result.Content[0])
		}
		if string(imageContent.Data) != "img" || imageContent.MIMEType != "image/png" {
			t.Fatalf("image content = %#v, want data and MIME type preserved", imageContent)
		}

		audioContent, ok := result.Content[1].(*sdkmcp.AudioContent)
		if !ok {
			t.Fatalf("result.Content[1] type = %T, want sdkmcp.AudioContent", result.Content[1])
		}
		if string(audioContent.Data) != "audio" || audioContent.MIMEType != "audio/mpeg" {
			t.Fatalf("audio content = %#v, want data and MIME type preserved", audioContent)
		}
	})

	t.Run("Should keep only media blocks after the preview and structured result", func(t *testing.T) {
		t.Parallel()

		const snapshot = `{"title":"Browser"}`
		result, err := hostedToolResult(tools.ToolResult{
			Preview:    "Page snapshot",
			Structured: json.RawMessage(snapshot),
			Content: []tools.ToolContent{
				{Type: "text", Text: snapshot},
				{Type: "image", Data: json.RawMessage(`"aW1n"`), MIMEType: "image/png"},
				{Type: "resource", Text: "extra text"},
				{Type: "audio", Data: json.RawMessage(`"YXVkaW8="`), MIMEType: "audio/mpeg"},
			},
		})
		if err != nil || result == nil || len(result.Content) != 4 {
			t.Fatalf("hostedToolResult() = %#v, %v", result, err)
		}
		if result.StructuredContent.(map[string]any)["title"] != "Browser" ||
			result.Content[0].(*sdkmcp.TextContent).Text != "Page snapshot" ||
			result.Content[1].(*sdkmcp.TextContent).Text != snapshot {
			t.Fatalf("unexpected snapshot or preview: %#v", result)
		}
		image := result.Content[2].(*sdkmcp.ImageContent)
		audio := result.Content[3].(*sdkmcp.AudioContent)
		if string(image.Data) != "img" || image.MIMEType != "image/png" ||
			string(audio.Data) != "audio" || audio.MIMEType != "audio/mpeg" {
			t.Fatalf("unexpected media: %#v, %#v", image, audio)
		}
	})

	t.Run("Should expose artifact references and the native page-back tool", func(t *testing.T) {
		t.Parallel()

		ref := tools.ArtifactRef{
			URI:      tools.ToolArtifactURIPrefix + "art_" + strings.Repeat("a", 64),
			Name:     tools.ToolArtifactName,
			MIMEType: tools.ToolArtifactMIMEType,
			Bytes:    2048,
			SHA256:   strings.Repeat("a", 64),
		}
		result, err := hostedToolResult(tools.ToolResult{
			Preview:   "bounded preview",
			Artifacts: []tools.ArtifactRef{ref},
			Truncated: true,
		})
		if err != nil {
			t.Fatalf("hostedToolResult() error = %v", err)
		}
		if result == nil || result.Meta == nil || len(result.Content) != 2 {
			t.Fatalf("hostedToolResult() = %#v, want preview plus artifact projection", result)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if !strings.Contains(string(encoded), ref.URI) ||
			!strings.Contains(string(encoded), tools.ToolIDToolArtifactRead.String()) {
			t.Fatalf("hosted artifact result = %s, want URI and native read tool", encoded)
		}
	})

	t.Run("Should keep the snapshot and its continuation when only media exceeds the limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		scope := tools.Scope{WorkspaceID: "ws-snapshot"}
		store, err := tools.OpenFilesystemToolArtifactStore(ctx, t.TempDir(),
			tools.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		view := hostedBudgetTestView("fixture", "snapshot")
		view.Descriptor.OutputSchema = json.RawMessage(`{"type":"object","required":["title","truncated"]}`)
		snapshot := json.RawMessage(`{"title":"Example","truncated":false}`)
		limited, err := tools.NewResultProcessor(4<<10, store).Finalize(ctx, scope, view.Descriptor, tools.ToolResult{
			Structured: snapshot,
			Preview:    "Browser snapshot",
			Content: []tools.ToolContent{
				{Type: "image", Data: json.RawMessage(`"` + strings.Repeat("aW1n", 2048) + `"`), MIMEType: "image/png"},
			},
		})
		if err != nil || len(limited.Artifacts) != 1 {
			t.Fatalf("Expected one snapshot artifact, got %v, %v", limited.Artifacts, err)
		}

		server := newHostedProxyTestServer()
		proxy := &hostedProxyClientStub{callResult: HostedCallResponse{Result: limited}}
		applyHostedTools(server, proxy, "bind-snapshot", []tools.ToolView{view})
		client := connectHostedProxyClient(t, server)
		result, err := client.CallTool(ctx, &sdkmcp.CallToolParams{Name: view.Descriptor.ID.String()})
		if err != nil || result.IsError {
			t.Fatalf("Snapshot call failed: %#v, %v", result, err)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var envelope hostedResultEnvelope
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatal(err)
		}
		if !envelope.Truncated || envelope.ReadTool != tools.ToolIDToolArtifactRead ||
			!slices.Equal(envelope.Artifacts, limited.Artifacts) || !equalJSON(t, envelope.Structured, snapshot) {
			t.Fatalf("Unexpected snapshot continuation: %s", raw)
		}
		requireHostedArtifactContinuation(t, store, scope.WorkspaceID, envelope.Artifacts[0], snapshot)
	})

	t.Run("Should preserve structured continuations for oversized native tool results", func(t *testing.T) {
		t.Parallel()

		const workspaceID = "ws-hosted-oversize"
		store, err := tools.OpenFilesystemToolArtifactStore(
			t.Context(),
			t.TempDir(),
			tools.ToolArtifactRetention{MaxCount: 1000, MaxBytes: 64 << 20, MaxAge: time.Hour},
		)
		if err != nil {
			t.Fatalf("OpenFilesystemToolArtifactStore() error = %v", err)
		}
		processor := tools.NewResultProcessor(4<<10, store)
		original := json.RawMessage(fmt.Sprintf(
			`{"events":[{"id":"evt-1","content":%q}]}`,
			strings.Repeat("x", 16<<10),
		))
		descriptors := builtin.NativeDescriptors()
		views := make([]tools.ToolView, 0, len(descriptors))
		finalized := make(map[string]tools.ToolResult, len(descriptors))
		for _, descriptor := range descriptors {
			if len(descriptor.OutputSchema) == 0 {
				continue
			}
			result, err := processor.Finalize(
				t.Context(),
				tools.Scope{WorkspaceID: workspaceID},
				descriptor,
				tools.ToolResult{Structured: original, Preview: "1 events"},
			)
			if err != nil {
				t.Fatalf("Finalize(%s) error = %v", descriptor.ID, err)
			}
			if !result.Truncated || len(result.Structured) != 0 || len(result.Artifacts) != 1 {
				t.Fatalf("Finalize(%s) = %#v, want truncated result with one artifact", descriptor.ID, result)
			}
			finalized[descriptor.ID.String()] = result
			view := hostedToolView(descriptor.ID)
			view.Descriptor = descriptor
			views = append(views, view)
		}
		if len(views) == 0 {
			t.Fatal("native descriptors declare no output schema, want hosted tools to cover")
		}
		client := &hostedProxyClientStub{block: func(req HostedCallRequest) (HostedCallResponse, error) {
			return HostedCallResponse{Result: finalized[req.ToolName]}, nil
		}}
		server := newHostedProxyTestServer()
		applyHostedTools(server, client, "bind-1", views)
		session := connectHostedProxyClient(t, server)
		listed, err := session.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatalf("ListTools() error = %v", err)
		}
		verified := 0
		for _, tool := range listed.Tools {
			want, ok := finalized[tool.Name]
			if !ok {
				continue
			}
			verified++
			called, err := session.CallTool(t.Context(), &sdkmcp.CallToolParams{
				Name:      tool.Name,
				Arguments: map[string]any{},
			})
			if err != nil {
				t.Fatalf("CallTool(%s) error = %v", tool.Name, err)
			}
			if called.IsError || called.StructuredContent == nil {
				t.Fatalf("CallTool(%s) = %#v, want successful structured content", tool.Name, called)
			}
			structured, err := json.Marshal(called.StructuredContent)
			if err != nil {
				t.Fatalf("json.Marshal(%s structured) error = %v", tool.Name, err)
			}

			var envelope hostedResultEnvelope
			if err := json.Unmarshal(structured, &envelope); err != nil {
				t.Fatalf("json.Unmarshal(%s envelope) error = %v", tool.Name, err)
			}
			if !envelope.Truncated || len(envelope.Structured) != 0 ||
				envelope.ReadTool != tools.ToolIDToolArtifactRead ||
				len(envelope.Artifacts) != 1 ||
				envelope.Artifacts[0] != want.Artifacts[0] ||
				envelope.TruncatedFromBytes == nil ||
				*envelope.TruncatedFromBytes <= 4<<10 {
				t.Fatalf("%s envelope = %#v, want artifact continuation %#v", tool.Name, envelope, want.Artifacts)
			}
			requireHostedArtifactContinuation(t, store, workspaceID, envelope.Artifacts[0], original)
		}
		if verified != len(finalized) {
			t.Fatalf("verified %d hosted tools, want every declared native tool (%d)", verified, len(finalized))
		}
	})

	t.Run("Should preserve typed tool error envelopes", func(t *testing.T) {
		t.Parallel()

		toolErr := tools.NewToolError(
			tools.ErrorCodeInvalidInput,
			tools.ToolIDSessionEvents,
			"session event query is invalid",
			tools.ErrToolInvalidInput,
			tools.ReasonSchemaInvalid,
		)
		payload, err := json.Marshal(hostedToolErrorStructuredContent(toolErr))
		if err != nil {
			t.Fatalf("json.Marshal(error envelope) error = %v", err)
		}
		var typed contract.ToolErrorResponse
		if err := json.Unmarshal(payload, &typed); err != nil || typed.Error.Code != tools.ErrorCodeInvalidInput {
			t.Fatalf("error envelope = %s, %v; want typed tool error", payload, err)
		}
	})

	t.Run("Should carry a structured envelope for unstructured success of a declared tool", func(t *testing.T) {
		t.Parallel()

		result, err := hostedDeclaredToolResult(tools.ToolResult{
			Content: []tools.ToolContent{{Type: "text", Text: "plain text answer"}},
		})
		if err != nil {
			t.Fatalf("hostedDeclaredToolResult() error = %v", err)
		}
		envelope, ok := result.StructuredContent.(hostedResultEnvelope)
		if !ok || envelope.Truncated || envelope.Preview != "plain text answer" || len(envelope.Artifacts) != 0 {
			t.Fatalf(
				"StructuredContent = %#v, want untruncated envelope with the text preview",
				result.StructuredContent,
			)
		}
		array, err := hostedDeclaredToolResult(tools.ToolResult{Structured: json.RawMessage(`[1,2]`)})
		if err != nil {
			t.Fatalf("hostedDeclaredToolResult(array) error = %v", err)
		}
		if _, ok := array.StructuredContent.(hostedResultEnvelope); !ok {
			t.Fatalf("StructuredContent(array) = %#v, want object envelope instead of a non-object payload", array)
		}
	})

	t.Run("Should preserve bounded partial results on persistence failure", func(t *testing.T) {
		t.Parallel()

		toolErr := tools.NewToolError(
			tools.ErrorCodeResultPersistenceFailed,
			tools.ToolIDSkillView,
			"tool result could not be retained",
			tools.ErrToolResultPersistence,
			tools.ReasonResultPersistenceFailed,
		).WithPartialResult(tools.ToolResult{
			Content: []tools.ToolContent{{Type: "text", Text: "bounded preview"}},
		})
		result, ok, err := hostedToolPartialErrorResult(toolErr)
		if err != nil {
			t.Fatalf("hostedToolPartialErrorResult() error = %v", err)
		}
		if !ok || result == nil || !result.IsError || len(result.Content) != 2 {
			t.Fatalf("hostedToolPartialErrorResult() = %#v, %t, want MCP error with partial content", result, ok)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if !strings.Contains(string(encoded), "bounded preview") ||
			!strings.Contains(string(encoded), string(tools.ReasonResultPersistenceFailed)) {
			t.Fatalf("hosted partial result = %s, want preview and typed reason", encoded)
		}
	})
}

func requireHostedArtifactContinuation(
	t *testing.T,
	store *tools.FilesystemToolArtifactStore,
	workspaceID string,
	ref tools.ArtifactRef,
	want json.RawMessage,
) {
	t.Helper()
	var retained []byte
	for offset := int64(0); ; {
		page, err := store.ReadPage(t.Context(), workspaceaccess.ScopeTarget(workspaceID, ""), ref.URI, offset, 4<<10)
		if err != nil {
			t.Fatalf("ReadPage(%s, %d) error = %v", ref.URI, offset, err)
		}
		chunk, err := base64.StdEncoding.DecodeString(page.DataBase64)
		if err != nil {
			t.Fatalf("decode artifact page error = %v", err)
		}
		retained = append(retained, chunk...)
		if page.EOF {
			break
		}
		offset = page.NextOffset
	}
	var canonical tools.ToolResult
	if err := json.Unmarshal(retained, &canonical); err != nil {
		t.Fatalf("json.Unmarshal(retained artifact) error = %v", err)
	}
	if !equalJSON(t, canonical.Structured, want) {
		t.Fatalf("retained structured result = %s, want original %s", canonical.Structured, want)
	}
}

// Discovery activation uses authorized IDs retained before the result is offloaded.
func TestHostedToolOffloadedDiscovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		id   tools.ToolID
	}{
		{name: "Should activate matches from offloaded full search", id: tools.ToolIDToolSearch},
		{name: "Should activate the tool from offloaded info", id: tools.ToolIDToolInfo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			scope := tools.Scope{WorkspaceID: "ws-offload", SessionID: "sess-offload"}
			artifactStore, err := tools.OpenFilesystemToolArtifactStore(ctx, t.TempDir(),
				tools.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			echo, denied := hostedBudgetTestView("large", "echo"), hostedBudgetTestView("large", "denied")
			toolID := echo.Descriptor.ID
			descriptor := hostedRuntimeNativeTool(tc.id, tools.RiskRead, true)
			natives := builtin.NativeDescriptors()
			for i := range natives {
				if natives[i].ID == tc.id {
					descriptor.Descriptor = natives[i]
					break
				}
			}
			row := fmt.Sprintf(
				`{"descriptor":{"id":%q,"input_schema":{"description":%q}},"decision":{"callable":true}}`,
				toolID,
				strings.Repeat("fixture schema ", 1024),
			)
			body := `{"tool":` + row + `}`
			args := map[string]any{"tool_id": toolID.String()}
			if tc.id == tools.ToolIDToolSearch {
				body = fmt.Sprintf(`{"tools":[%s,{"descriptor":{"id":%q},"decision":{"callable":false}}]}`,
					row, denied.Descriptor.ID)
				args = map[string]any{"query": "large echo", "limit": 100, "result_view": "full"}
			}
			descriptor.Call = func(_ context.Context, _ tools.Scope, req tools.CallRequest) (tools.ToolResult, error) {
				if tc.id == tools.ToolIDToolSearch && req.View != tools.ResultViewFull {
					return tools.ToolResult{}, fmt.Errorf("search view = %s, want full", req.View)
				}
				return tools.ToolResult{Structured: json.RawMessage(body), Preview: "fixture catalog"}, nil
			}
			provider, err := tools.NewNativeProvider(tools.BuiltinSource(), descriptor)
			if err != nil {
				t.Fatal(err)
			}
			registry, err := tools.NewRegistry(tools.WithProviders(provider),
				tools.WithResultProcessor(tools.NewResultProcessor(4<<10, artifactStore)))
			if err != nil {
				t.Fatal(err)
			}
			service := &HostedService{registry: func() tools.Registry { return registry }}
			record := &hostedBindRecord{sessionID: scope.SessionID, workspaceID: scope.WorkspaceID}
			views := []tools.ToolView{hostedToolView(tools.ToolIDToolSearch), echo, denied}
			if tc.id != tools.ToolIDToolSearch {
				views = append(views, hostedToolView(tc.id))
			}
			proxy := newHostedProxyClientStub(
				HostedBindResponse{BindID: "bind-offload", Tools: views, Digest: "initial"},
			)
			proxy.block = func(req HostedCallRequest) (HostedCallResponse, error) {
				if req.ToolName == tc.id.String() {
					return service.callRecord(ctx, record, req)
				}
				return HostedCallResponse{}, nil
			}
			updates, opts := hostedListUpdates()
			client := startHostedBudgetProxy(t, proxy, HostedProxyOptions{ToolListThreshold: 1}, opts)
			result, err := client.CallTool(ctx, &sdkmcp.CallToolParams{Name: tc.id.String(), Arguments: args})
			if err != nil || result.IsError || hostedHasPendingDiscovery(result) {
				t.Fatalf("offloaded discovery = %#v, %v", result, err)
			}
			envelope, ok := result.StructuredContent.(map[string]any)
			if !ok || envelope["truncated"] != true || envelope["read_tool"] != tools.ToolIDToolArtifactRead.String() {
				t.Fatalf("discovery result = %#v, want artifact continuation", result.StructuredContent)
			}
			select {
			case update := <-updates:
				if update.err != nil {
					t.Fatal(update.err)
				}
				names := sdkToolNames(update.result.Tools)
				if !slices.Contains(names, toolID.String()) || slices.Contains(names, denied.Descriptor.ID.String()) {
					t.Fatalf("updated names = %v, want only the authorized match promoted", names)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("missing activation announcement")
			}
			called, err := client.CallTool(ctx, &sdkmcp.CallToolParams{Name: toolID.String()})
			if err != nil || called.IsError || proxy.lastCall(t).ToolName != toolID.String() {
				t.Fatalf("activated real-name call = %#v, %v", called, err)
			}
		})
	}
}
