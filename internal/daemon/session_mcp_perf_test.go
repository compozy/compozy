package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestEffectiveScopeToolsCacheAndInvalidation(t *testing.T) {
	t.Parallel()
	nativeDesc := toolspkg.Descriptor{
		ID:          "compozy__tool_a",
		Description: "Native A",
		Backend:     toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "tool_a"},
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Source:      toolspkg.BuiltinSource(),
		Visibility:  toolspkg.VisibilityModel,
		Risk:        toolspkg.RiskRead,
		ReadOnly:    true,
	}
	nativeProvider, err := toolspkg.NewNativeProvider(
		toolspkg.BuiltinSource(),
		toolspkg.NativeTool{
			Descriptor: nativeDesc,
			Call: func(context.Context, toolspkg.Scope, toolspkg.CallRequest) (toolspkg.ToolResult, error) {
				return toolspkg.ToolResult{}, nil
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	mcpDescs := []toolspkg.MCPToolDescriptor{
		{
			RawName:     "read_one",
			Description: "Read one",
			ReadOnly:    true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
		},
	}
	exec := &sessionMCPExecutorStub{descriptors: mcpDescs}
	srvA := toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: "srv_a", RawServerName: "srv_a", Scope: "user"}
	srvB := toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: "srv_b", RawServerName: "srv_b", Scope: "user"}
	mcpProvider, err := toolspkg.NewMCPProvider(
		toolspkg.MCPSourceListerFunc(func(context.Context) ([]toolspkg.SourceRef, error) {
			return []toolspkg.SourceRef{srvA, srvB}, nil
		}),
		exec,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	scope := toolspkg.Scope{ProfileID: "p1", WorkspaceID: "w1"}
	if _, err := mcpProvider.List(t.Context(), scope); err != nil {
		t.Fatal(err)
	}
	inputs := toolspkg.DefaultPolicyInputs()
	inputs.ExternalDefault = toolspkg.ExternalDefaultEnabled
	registry, err := toolspkg.NewRegistry(
		toolspkg.WithProviders(nativeProvider, mcpProvider),
		toolspkg.WithPolicyInputs(inputs, toolspkg.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	resolver := &nativeToolPolicyResolver{scopeTools: registry.PolicyProjection}
	ctx := toolspkg.WithCachedMCPProjection(t.Context())

	planA := mcpAuthorityPlan{
		scope:  scope,
		inputs: inputs,
		policy: store.SessionPermissionPolicy{MCPServers: []string{"srv_a"}},
		root:   true,
	}
	gotA1, cachedA1, err := resolver.materializeMCPAuthorityWithTools(ctx, &planA)
	if err != nil || cachedA1 == nil || !cachedA1.toolsValid {
		t.Fatalf("materialize(planA) = (%+v, %v, %v)", gotA1, cachedA1, err)
	}
	gotA2, cachedA2, err := resolver.materializeMCPAuthorityWithTools(ctx, &planA)
	if err != nil || cachedA2 != cachedA1 || len(gotA2.Tools) != len(gotA1.Tools) {
		t.Fatalf("expected scopeTools cache hit, got %p vs %p (len=%d vs %d, err=%v)",
			cachedA2, cachedA1, len(gotA2.Tools), len(gotA1.Tools), err)
	}
	// Mutating caller policy slice must not corrupt cached entry.
	gotA1.Tools[0] = "MUTATED"
	if cachedA1.normalizedTools[0] == "MUTATED" {
		t.Fatal("cached normalizedTools was mutated by caller")
	}

	// Changing MCPServers must miss cache and return different tool set.
	planB := planA
	planB.policy.MCPServers = []string{"srv_b"}
	gotB, cachedB, err := resolver.materializeMCPAuthorityWithTools(ctx, &planB)
	if err != nil || cachedB == nil || cachedB == cachedA1 {
		t.Fatalf("expected distinct cache entry for srv_b, got %p vs %p (err=%v)", cachedB, cachedA1, err)
	}
	if len(gotB.Tools) != 2 || gotB.Tools[1] != "mcp__srv_b__read_one" {
		t.Fatalf("gotB.Tools = %v, want compozy__tool_a + mcp__srv_b__read_one", gotB.Tools)
	}

	// Custom stub scopeTools must never hit cache.
	customCalls := 0
	resolver.scopeTools = func(_ context.Context, _ toolspkg.Scope, _ toolspkg.PolicyInputs) ([]toolspkg.ToolView, error) {
		customCalls++
		return []toolspkg.ToolView{
			{
				Descriptor: toolspkg.Descriptor{
					ID:     toolspkg.ToolID(fmt.Sprintf("compozy__custom_%d", customCalls)),
					Source: toolspkg.BuiltinSource(),
				},
			},
		}, nil
	}
	custom1, customCached1, err := resolver.materializeMCPAuthorityWithTools(ctx, &planA)
	if err != nil || customCached1 != nil || len(custom1.Tools) != 1 || custom1.Tools[0] != "compozy__custom_1" {
		t.Fatalf("custom1 = (%+v, %v, %v)", custom1, customCached1, err)
	}
	custom2, customCached2, err := resolver.materializeMCPAuthorityWithTools(ctx, &planA)
	if err != nil || customCached2 != nil || len(custom2.Tools) != 1 || custom2.Tools[0] != "compozy__custom_2" {
		t.Fatalf("custom2 = (%+v, %v, %v)", custom2, customCached2, err)
	}
}

func BenchmarkMaterializeMCPAuthorityWarm(b *testing.B) {
	nativeTools := make([]toolspkg.NativeTool, 300)
	for i := range nativeTools {
		d := toolspkg.Descriptor{
			ID:          toolspkg.ToolID(fmt.Sprintf("compozy__native_%03d", i)),
			Description: "Native tool",
			Backend:     toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: fmt.Sprintf("native_%03d", i)},
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Source:      toolspkg.BuiltinSource(),
			Visibility:  toolspkg.VisibilityModel,
			Risk:        toolspkg.RiskRead,
			ReadOnly:    true,
		}
		nativeTools[i] = toolspkg.NativeTool{
			Descriptor: d,
			Call: func(context.Context, toolspkg.Scope, toolspkg.CallRequest) (toolspkg.ToolResult, error) {
				return toolspkg.ToolResult{}, nil
			},
		}
	}
	nativeProvider, err := toolspkg.NewNativeProvider(toolspkg.BuiltinSource(), nativeTools...)
	if err != nil {
		b.Fatal(err)
	}
	const serverCount = 8
	const perServer = 150
	mcpDescs := make([]toolspkg.MCPToolDescriptor, perServer)
	for i := range mcpDescs {
		mcpDescs[i] = toolspkg.MCPToolDescriptor{
			RawName:     fmt.Sprintf("op_%03d", i),
			Description: "MCP op",
			ReadOnly:    true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
		}
	}
	exec := &sessionMCPExecutorStub{descriptors: mcpDescs}
	sources := make([]toolspkg.SourceRef, serverCount)
	serverNames := make([]string, serverCount)
	for i := range sources {
		name := fmt.Sprintf("srv_%02d", i)
		serverNames[i] = name
		sources[i] = toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: name, RawServerName: name, Scope: "user"}
	}
	mcpProvider, err := toolspkg.NewMCPProvider(
		toolspkg.MCPSourceListerFunc(func(context.Context) ([]toolspkg.SourceRef, error) { return sources, nil }),
		exec,
		nil,
	)
	if err != nil {
		b.Fatal(err)
	}
	scope := toolspkg.Scope{ProfileID: "p1", WorkspaceID: "w1"}
	if listed, err := mcpProvider.List(b.Context(), scope); err != nil || len(listed) != serverCount*perServer {
		b.Fatalf("warm MCPProvider = (%d, %v)", len(listed), err)
	}
	inputs := toolspkg.DefaultPolicyInputs()
	inputs.ExternalDefault = toolspkg.ExternalDefaultEnabled
	registry, err := toolspkg.NewRegistry(
		toolspkg.WithProviders(nativeProvider, mcpProvider),
		toolspkg.WithPolicyInputs(inputs, toolspkg.ToolsetCatalog{}),
	)
	if err != nil {
		b.Fatal(err)
	}
	resolver := &nativeToolPolicyResolver{scopeTools: registry.PolicyProjection}
	plan := mcpAuthorityPlan{
		scope:  scope,
		inputs: inputs,
		policy: store.SessionPermissionPolicy{MCPServers: serverNames},
		root:   true,
	}
	ctx := toolspkg.WithCachedMCPProjection(b.Context())
	if pol, err := resolver.materializeMCPAuthority(ctx, &plan); err != nil || len(pol.Tools) != 1500 {
		b.Fatalf("warm materializeMCPAuthority = (%d, %v)", len(pol.Tools), err)
	}
	b.ReportAllocs()
	for b.Loop() {
		pol, err := resolver.materializeMCPAuthority(registry.FreshReadContext(ctx), &plan)
		if err != nil || len(pol.Tools) != 1500 {
			b.Fatalf("materializeMCPAuthority = (%d, %v)", len(pol.Tools), err)
		}
	}
}
