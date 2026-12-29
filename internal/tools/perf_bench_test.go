package tools

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
)

var (
	benchmarkCanonicalToolJSON = []byte(`{
		"id":"compozy__skill_view",
		"display_title":"Skill View",
		"description":"View one skill",
		"backend":{"kind":"native_go","native_name":"skill_view"},
		"input_schema":{"type":"object","properties":{"path":{"type":"string"}}},
		"source":{"kind":"builtin","owner":"daemon"},
		"visibility":"model",
		"risk":"read",
		"read_only":true,
		"concurrency_safe":true
	}`)
	benchmarkToolScope = resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
	benchmarkToolSpec  = Tool{
		ID:               "ext__linear__search",
		ToolPresentation: NewToolPresentation("Search", "", ""),
		Description:      "Search files",
		Backend: BackendRef{
			Kind:        BackendExtensionHost,
			ExtensionID: "linear",
			Handler:     "search",
		},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		Source: SourceRef{
			Kind:  SourceExtension,
			Owner: "linear",
		},
		Visibility: VisibilityOperator,
		Risk:       RiskRead,
		ReadOnly:   true,
	}
)

func BenchmarkCachedMCPExternalProjectionObservation(b *testing.B) {
	descriptors := make([]MCPToolDescriptor, 806)
	for i := range descriptors {
		descriptors[i] = MCPToolDescriptor{
			RawName: fmt.Sprintf("tool_%03d", i), ReadOnly: true, InputSchema: json.RawMessage(`{"type":"object"}`),
		}
	}
	executor := newFakeMCPExecutor(descriptors)
	source := SourceRef{Kind: SourceMCP, Owner: "bench", RawServerName: "bench", Scope: "user"}
	provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
		return []SourceRef{source}, nil
	}), executor, executor)
	if err != nil {
		b.Fatal(err)
	}
	registry, err := NewRegistry(WithProviders(provider))
	if err != nil {
		b.Fatal(err)
	}
	scope := Scope{ProfileID: "profile", WorkspaceID: "workspace"}
	if listed, err := provider.List(b.Context(), scope); err != nil || len(listed) != len(descriptors) {
		b.Fatalf("warm catalog tools=%d error=%v", len(listed), err)
	}
	ctx := WithCachedMCPProjection(b.Context())
	expected, err := registry.ExternalProjectionFingerprint(ctx, scope)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		fingerprint, err := registry.ExternalProjectionFingerprint(registry.FreshReadContext(ctx), scope)
		if err != nil {
			b.Fatal(err)
		}
		if fingerprint != expected {
			b.Fatal("idle fingerprint changed")
		}
	}
}

// A temporary credential can disappear between two reads of the same catalog.
func BenchmarkMCPDiscoverySecretRotation(b *testing.B) {
	const value = "benchmark-transient-credential"
	source := SourceRef{Kind: SourceMCP, Owner: "bench", RawServerName: "bench", Scope: "user"}
	var provider MCPProvider
	var inputs []MCPToolDescriptor
	for i := range 64 {
		raw := MCPToolDescriptor{
			RawName: fmt.Sprintf("search_%02d", i), ReadOnly: true, Description: value,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`),
		}
		inputs = append(inputs, raw)
	}
	if _, err := provider.normalizeDiscoveryMode(source, inputs, false); err != nil {
		b.Fatal(err)
	}
	valueSnapshot, _ := provider.discovered.Load(source)
	catalog := valueSnapshot.(*mcpDiscoverySnapshot)
	b.Run("Recurring", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			release := redact.RegisterRequiredSecret(value)
			masked := catalog.currentDescriptors()
			release()
			plain := catalog.currentDescriptors()
			if len(masked) != 64 || masked[0].Description != redact.Marker ||
				len(plain) != 64 || plain[0].Description != value {
				b.Fatal("catalog descriptions did not follow the active credential")
			}
		}
	})
	b.Run("Distinct", func(b *testing.B) {
		b.Cleanup(redact.RegisterRequiredSecret(value))
		sequence := 0
		b.ReportAllocs()
		for b.Loop() {
			sequence++
			release := redact.RegisterRequiredSecret(fmt.Sprintf("unrelated-request-%d", sequence))
			during := catalog.currentDescriptors()
			release()
			after := catalog.currentDescriptors()
			if len(during) != 64 || len(after) != 64 ||
				during[0].Description != redact.Marker || after[0].Description != redact.Marker {
				b.Fatal("catalog descriptions lost redaction during credential rotation")
			}
		}
	})
}

// Discovery masks credential-shaped text. Unrelated credentials must not rebuild such a catalog.
func BenchmarkMCPMaskedCatalogSecretRotation(b *testing.B) {
	source := SourceRef{Kind: SourceMCP, Owner: "bench", RawServerName: "bench", Scope: "user"}
	var raw, listed []MCPToolDescriptor
	for i := range 308 {
		tool := MCPToolDescriptor{
			RawName: fmt.Sprintf("tool_%03d", i), Description: "Reads one entry of the shared workspace.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`),
		}
		if i == 0 {
			tool.Description = "- element_token: AX action path."
		}
		masked, err := RedactMCPToolDescriptor(tool, redact.RegisteredSecretSnapshot())
		if err != nil {
			b.Fatal(err)
		}
		raw, listed = append(raw, tool), append(listed, masked)
	}
	shared, err := InternMCPCatalog(toolcatalog.Digest{}, raw)
	if err != nil {
		b.Fatal(err)
	}
	provider := &MCPProvider{catalog: &mcpCatalogRefresh{}}
	listing := MCPToolListing{Descriptors: listed, Catalog: shared}
	if _, err := provider.normalizeDiscoveredCatalog(source, listing, false); err != nil {
		b.Fatal(err)
	}
	b.Run("Unchanged", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if provider.SecretRevision() != ([sha256.Size]byte{}) {
				b.Fatal("masked text changed the secret revision")
			}
		}
	})
	b.Run("Unrelated", func(b *testing.B) {
		sequence := 0
		b.ReportAllocs()
		for b.Loop() {
			sequence++
			release := redact.RegisterRequiredSecret(fmt.Sprintf("unrelated-request-%d", sequence))
			during := provider.SecretRevision()
			release()
			if during != ([sha256.Size]byte{}) || len(provider.cachedSourceDescriptorsBorrowed(source)) != len(raw) {
				b.Fatal("an unrelated credential changed the masked catalog")
			}
		}
	})
}

func BenchmarkSourceKindString(b *testing.B) {
	b.ReportAllocs()

	source := SourceExtension
	for b.Loop() {
		if source.String() == "" {
			b.Fatal("SourceKind.String() returned empty string")
		}
	}
}

func BenchmarkToolIDMarshalText(b *testing.B) {
	b.ReportAllocs()

	id := ToolID("mcp__github__create_issue")
	for b.Loop() {
		data, err := id.MarshalText()
		if err != nil {
			b.Fatalf("ToolID.MarshalText() error = %v", err)
		}
		if len(data) == 0 {
			b.Fatal("ToolID.MarshalText() returned empty data")
		}
	}
}

func BenchmarkToolIDUnmarshalText(b *testing.B) {
	b.ReportAllocs()

	text := []byte("mcp__github__create_issue")
	for b.Loop() {
		var id ToolID
		if err := (&id).UnmarshalText(text); err != nil {
			b.Fatalf("ToolID.UnmarshalText() error = %v", err)
		}
	}
}

func BenchmarkToolUnmarshalJSON(b *testing.B) {
	b.ReportAllocs()

	benchmarks := []struct {
		name string
		data []byte
	}{
		{name: "canonical", data: benchmarkCanonicalToolJSON},
	}

	for _, bench := range benchmarks {
		b.Run(bench.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var tool Tool
				if err := json.Unmarshal(bench.data, &tool); err != nil {
					b.Fatalf("json.Unmarshal(Tool) error = %v", err)
				}
			}
		})
	}
}

func BenchmarkValidateToolSpec(b *testing.B) {
	b.ReportAllocs()

	ctx := b.Context()
	for b.Loop() {
		if _, err := validateToolSpec(ctx, benchmarkToolScope, benchmarkToolSpec); err != nil {
			b.Fatalf("validateToolSpec() error = %v", err)
		}
	}
}

func BenchmarkRuntimeRegistryNativeSessionProjection(b *testing.B) {
	nativeTools := make([]NativeTool, 128)
	for i := range nativeTools {
		descriptor := validDescriptor()
		descriptor.ID = ToolID(fmt.Sprintf("compozy__native_%03d", i))
		descriptor.Backend.NativeName = fmt.Sprintf("native_%03d", i)
		descriptor.InputSchema = json.RawMessage(`{
			"type":"object",
			"properties":{
				"workspace_id":{"type":"string"},
				"session_id":{"type":"string"},
				"query":{"type":"string"},
				"limit":{"type":"integer","minimum":1,"maximum":100},
				"filters":{"type":"array","items":{"type":"object","properties":{
					"name":{"type":"string"},"value":{"type":"string"}
				},"required":["name","value"],"additionalProperties":false}}
			},
			"additionalProperties":false
		}`)
		nativeTools[i] = NativeTool{
			Descriptor: descriptor,
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				return ToolResult{}, nil
			},
		}
	}
	provider, err := NewNativeProvider(nativeTools[0].Descriptor.Source, nativeTools...)
	if err != nil {
		b.Fatalf("NewNativeProvider() error = %v", err)
	}
	scope := Scope{WorkspaceID: "workspace-1", SessionID: "session-1"}
	for _, allowed := range []int{128, 8} {
		b.Run(fmt.Sprintf("Allowed%d", allowed), func(b *testing.B) {
			inputs := DefaultPolicyInputs()
			inputs.Session.Enforced = true
			for toolIndex := range allowed {
				inputs.Session.Tools = append(inputs.Session.Tools, nativeTools[toolIndex].Descriptor.ID)
			}
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				b.Fatalf("NewRegistry() error = %v", err)
			}
			b.ReportAllocs()
			for b.Loop() {
				views, projectionErr := registry.SessionProjection(b.Context(), scope)
				if projectionErr != nil {
					b.Fatalf("SessionProjection() error = %v", projectionErr)
				}
				if len(views) != allowed {
					b.Fatalf("SessionProjection() returned %d tools, want %d", len(views), allowed)
				}
			}
		})
	}
}

type benchMCPExecutor struct {
	*fakeMCPExecutor
}

func (b *benchMCPExecutor) CallTool(
	_ context.Context,
	_ SourceRef,
	_ MCPToolCallRequest,
) (ToolResult, error) {
	return ToolResult{Preview: "ok"}, nil
}

func BenchmarkRegistryDispatchSingleTool(b *testing.B) {
	nativeTools := make([]NativeTool, 128)
	for i := range nativeTools {
		descriptor := validDescriptor()
		descriptor.ID = ToolID(fmt.Sprintf("compozy__native_%03d", i))
		descriptor.Backend.NativeName = fmt.Sprintf("native_%03d", i)
		descriptor.InputSchema = json.RawMessage(`{"type":"object"}`)
		nativeTools[i] = NativeTool{
			Descriptor: descriptor,
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				return ToolResult{Preview: "ok"}, nil
			},
		}
	}
	nativeProvider, err := NewNativeProvider(nativeTools[0].Descriptor.Source, nativeTools...)
	if err != nil {
		b.Fatalf("NewNativeProvider() error = %v", err)
	}
	mcpDescriptors := make([]MCPToolDescriptor, 64)
	for i := range mcpDescriptors {
		mcpDescriptors[i] = MCPToolDescriptor{
			RawName:     fmt.Sprintf("op_%02d", i),
			ReadOnly:    true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
		}
	}
	executor := &benchMCPExecutor{fakeMCPExecutor: newFakeMCPExecutor(mcpDescriptors)}
	sources := make([]SourceRef, 4)
	for i := range sources {
		name := fmt.Sprintf("server_%02d", i)
		sources[i] = SourceRef{Kind: SourceMCP, Owner: name, RawServerName: name, Scope: "user"}
	}
	mcpProvider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
		return sources, nil
	}), executor, executor)
	if err != nil {
		b.Fatalf("NewMCPProvider() error = %v", err)
	}
	scope := Scope{ProfileID: "profile", WorkspaceID: "workspace-1", SessionID: "session-1"}
	listed, err := mcpProvider.List(b.Context(), scope)
	if err != nil || len(listed) != len(sources)*len(mcpDescriptors) {
		b.Fatalf("warm MCP provider len=%d err=%v", len(listed), err)
	}
	inputs := DefaultPolicyInputs()
	inputs.SystemPermissionMode = PermissionModeApproveAll
	inputs.ExternalDefault = ExternalDefaultEnabled
	registry, err := NewRegistry(
		WithProviders(nativeProvider, mcpProvider),
		WithPolicyInputs(inputs, ToolsetCatalog{}),
	)
	if err != nil {
		b.Fatalf("NewRegistry() error = %v", err)
	}
	ctx := WithCachedMCPProjection(b.Context())
	for _, tc := range []struct {
		name   string
		toolID ToolID
	}{
		{name: "Native", toolID: "compozy__native_064"},
		{name: "MCP", toolID: "mcp__server_02__op_32"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			req := CallRequest{ToolID: tc.toolID, Input: json.RawMessage(`{}`)}
			b.ReportAllocs()
			for b.Loop() {
				res, callErr := registry.Call(ctx, scope, req)
				if callErr != nil || res.Preview != "ok" {
					b.Fatalf("Call(%s) = (%+v, %v)", tc.toolID, res, callErr)
				}
			}
		})
	}
}
