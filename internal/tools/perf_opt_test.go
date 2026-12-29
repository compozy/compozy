package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
)

func TestDigestToolViewsMatchesMarshalToolViews(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		views []ToolView
	}{
		{name: "nil", views: nil},
		{name: "empty", views: []ToolView{}},
		{
			name: "html_and_metadata",
			views: []ToolView{
				{
					Descriptor: Descriptor{
						ID:                    "compozy__alpha",
						Description:           "Compare a < b && c > d",
						ToolPresentation:      NewToolPresentation("Alpha <1>", "read", "p&q"),
						ToolExecutionMetadata: NewToolExecutionMetadata(true, ErrorCodeInvalidInput, 1024),
						Backend:               BackendRef{Kind: BackendNativeGo, NativeName: "alpha"},
						InputSchema: json.RawMessage(
							`{"type":"object","properties":{"q":{"type":"string"}}}`,
						),
						Source:     BuiltinSource(),
						Visibility: VisibilityModel,
						Risk:       RiskRead,
						ReadOnly:   true,
					},
					Availability: Available(),
					Decision: EffectiveToolDecision{
						VisibleToOperator: true,
						VisibleToSession:  true,
						Callable:          true,
						ReasonCodes:       []ReasonCode{ReasonApprovalRequired},
					},
				},
				{
					Descriptor: Descriptor{
						ID:          "mcp__docs__search",
						Description: "Search docs",
						Backend:     BackendRef{Kind: BackendMCP, MCPServer: "docs", MCPTool: "search"},
						InputSchema: json.RawMessage(`{"type":"object"}`),
						Source: SourceRef{
							Kind:          SourceMCP,
							Owner:         "docs",
							RawServerName: "docs",
							RawToolName:   "search",
						},
						Visibility: VisibilityModel,
						Risk:       RiskRead,
						ReadOnly:   true,
					},
					Availability: Unavailable(ReasonMCPAuthRequired),
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := MarshalToolViews(tc.views)
			if err != nil {
				t.Fatalf("MarshalToolViews() error = %v", err)
			}
			wantSum := sha256.Sum256(raw)
			want := hex.EncodeToString(wantSum[:])
			got, err := DigestToolViews(tc.views)
			if err != nil {
				t.Fatalf("DigestToolViews() error = %v", err)
			}
			if got != want {
				t.Fatalf("DigestToolViews() = %q, want %q", got, want)
			}
		})
	}
	bad := []ToolView{{Descriptor: Descriptor{ID: "compozy__bad", InputSchema: json.RawMessage(`{invalid`)}}}
	if _, err := DigestToolViews(bad); err == nil {
		t.Fatal("DigestToolViews(invalid JSON) error = nil, want error")
	}
}

func TestRuntimeRegistryCachesAndInvalidation(t *testing.T) {
	t.Parallel()
	var nativeAvail atomic.Bool
	nativeAvail.Store(true)
	nativeDesc := descriptorWithID("compozy__toggle", "Toggle")
	nativeDesc.Source = BuiltinSource()
	nativeProvider, err := NewNativeProvider(
		BuiltinSource(),
		NativeTool{
			Descriptor: nativeDesc,
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				return ToolResult{Preview: "ok"}, nil
			},
			Availability: &NativeAvailabilityGroup{
				Check: func(context.Context, Scope) Availability {
					if nativeAvail.Load() {
						return Available()
					}
					return Unavailable(ReasonDependencyMissing)
				},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	mcpDescs := []MCPToolDescriptor{
		{
			RawName:     "list_items",
			Description: "List items",
			ReadOnly:    true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
		},
	}
	exec := newFakeMCPExecutor(mcpDescs)
	source := SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs", Scope: "user", ResourceID: "res-1"}
	mcpProvider, err := NewMCPProvider(
		MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
		exec,
		exec,
	)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{ProfileID: "p1", WorkspaceID: "w1", SessionID: "s1"}
	if _, err := mcpProvider.List(t.Context(), scope); err != nil {
		t.Fatal(err)
	}
	inputs := DefaultPolicyInputs()
	inputs.ExternalDefault = ExternalDefaultEnabled
	registry, err := NewRegistry(
		WithProviders(nativeProvider, mcpProvider),
		WithPolicyInputs(inputs, ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := WithCachedMCPProjection(t.Context())

	// 1. PolicyProjection caches and exposes snapshot ID, and distinguishes nil vs empty MCPResourceNames.
	pInputsNil := inputs
	pInputsNil.Session.Enforced = true
	pInputsNil.Session.MCPServers = []string{"docs"}
	pInputsNil.Session.MCPByServer = true
	pInputsNil.MCPResourceNames = nil
	views1, err := registry.PolicyProjection(ctx, scope, pInputsNil)
	if err != nil {
		t.Fatal(err)
	}
	snap1, ok1 := PolicyProjectionSnapshotID(views1)
	if !ok1 || snap1 == 0 {
		t.Fatalf("PolicyProjectionSnapshotID(views1) = (%d, %v), want cached snapshot", snap1, ok1)
	}
	views1Again, err := registry.PolicyProjection(ctx, scope, pInputsNil)
	if err != nil {
		t.Fatal(err)
	}
	snap1Again, ok1Again := PolicyProjectionSnapshotID(views1Again)
	if !ok1Again || snap1Again != snap1 {
		t.Fatalf("expected cache hit snapshot %d, got (%d, %v)", snap1, snap1Again, ok1Again)
	}

	pInputsEmptyMap := pInputsNil
	pInputsEmptyMap.MCPResourceNames = map[string]string{}
	viewsEmptyMap, err := registry.PolicyProjection(ctx, scope, pInputsEmptyMap)
	if err != nil {
		t.Fatal(err)
	}
	snapEmptyMap, _ := PolicyProjectionSnapshotID(viewsEmptyMap)
	if snapEmptyMap == snap1 {
		t.Fatal("nil vs empty MCPResourceNames collided in policyCache")
	}
	// With empty non-nil MCPResourceNames, res-1 has no logical name so MCP tool must be session-denied.
	for _, v := range viewsEmptyMap {
		if v.Descriptor.Source.Kind == SourceMCP && v.Decision.Callable {
			t.Fatalf("expected MCP tool denied with empty MCPResourceNames, got %+v", v.Decision)
		}
	}

	// 2. HostedSessionProjection caches metadata and invalidates when native availability flips.
	hosted1, err := registry.HostedSessionProjection(WithImmutableProjection(ctx), scope)
	if err != nil || len(hosted1) != 2 {
		t.Fatalf("hosted1 = (%d, %v), want 2", len(hosted1), err)
	}
	cat1, dig1, metaOK := CachedHostedProjectionMetadata(hosted1)
	if !metaOK || dig1 == "" || cat1.Servers["docs"] != 1 {
		t.Fatalf("CachedHostedProjectionMetadata = (%+v, %q, %v)", cat1, dig1, metaOK)
	}
	nativeAvail.Store(false)
	hosted2, err := registry.HostedSessionProjection(WithImmutableProjection(registry.FreshReadContext(ctx)), scope)
	if err != nil || len(hosted2) != 1 || hosted2[0].Descriptor.Source.Kind != SourceMCP {
		t.Fatalf("hosted2 after native unavailable = (%+v, %v), want only MCP tool", hosted2, err)
	}

	// 3. SessionMCPCatalog caches and isolates returned maps from caller mutation.
	sc1, err := registry.SessionMCPCatalog(ctx, scope)
	if err != nil || sc1.ToolCounts["docs"] != 1 || sc1.CallableCounts["docs"] != 1 {
		t.Fatalf("SessionMCPCatalog = (%+v, %v)", sc1, err)
	}
	sc1.ToolCounts["docs"] = 999
	sc1.CallableCounts["docs"] = 999
	sc1.Advertised.Servers["docs"] = 999
	sc2, err := registry.SessionMCPCatalog(registry.FreshReadContext(ctx), scope)
	if err != nil || sc2.ToolCounts["docs"] != 1 || sc2.CallableCounts["docs"] != 1 ||
		sc2.Advertised.Servers["docs"] != 1 {
		t.Fatalf("SessionMCPCatalog corrupted by caller mutation: %+v", sc2)
	}
}

// Invariant: an entry over the limit evicts the least recently used entry and keeps the others.
// Owner: registry projection caches; canonical suite: registry caches and invalidation.
func TestRegistryCachesEvictOneEntry(t *testing.T) {
	t.Parallel()

	t.Run("Should retain active evaluators and policy views at capacity", func(t *testing.T) {
		t.Parallel()
		var evaluators registryEvaluatorCache
		var policies registryPolicyCache
		store := func(i uint64) {
			evaluators.store(
				evaluatorCacheKey{indexVersion: i},
				evaluatorCacheEntry{evaluator: new(EffectivePolicyEvaluator)},
			)
			policies.store(policyCacheKey{indexVersion: i}, nil)
		}
		check := func(i uint64, want bool) {
			t.Helper()
			evaluator, evalOK := evaluators.lookup(evaluatorCacheKey{indexVersion: i})
			views, viewsOK := policies.lookup(policyCacheKey{indexVersion: i})
			if evalOK != want || viewsOK != want || (want && (evaluator.evaluator == nil || views.snapshotID == 0)) {
				t.Fatalf("index %d: evaluator=%t views=%t, want both %t", i, evalOK, viewsOK, want)
			}
		}
		for i := range uint64(64) {
			store(i)
		}
		store(63)
		check(0, true)
		store(64)
		for i := range uint64(65) {
			check(i, i != 1)
		}
	})

	t.Run("Should keep the scopes in use in a full index cache", func(t *testing.T) {
		t.Parallel()
		var cache registryIndexCache
		scope := func(i int) indexCacheScopeKey {
			return indexCacheScopeKey{workspaceID: fmt.Sprintf("ws-%d", i)}
		}
		for i := range indexCacheCapacity {
			cache.store(scope(i), nil, nil, new(registryIndex))
		}
		if cache.lookup(scope(0), nil) == nil {
			t.Fatal("the index cache dropped an entry before its limit")
		}
		cache.store(scope(indexCacheCapacity), nil, nil, new(registryIndex))
		for i := range indexCacheCapacity + 1 {
			if found := cache.lookup(scope(i), nil) != nil; found != (i != 1) {
				t.Errorf("index %d found = %t, want only the least recently used entry evicted", i, found)
			}
		}
	})

	t.Run("Should keep the plans in use in a full hosted cache", func(t *testing.T) {
		t.Parallel()
		var cache registryHostedCache
		key := func(i int) hostedPolicyKey { return hostedPolicyKey{indexVersion: uint64(i)} }
		for i := range hostedCachePlanCapacity {
			cache.storePlan(key(i), new(hostedPolicyPlan))
		}
		if cache.lookupPlan(key(0)) == nil {
			t.Fatal("the hosted cache dropped a plan before its limit")
		}
		cache.storePlan(key(hostedCachePlanCapacity), new(hostedPolicyPlan))
		for i := range hostedCachePlanCapacity + 1 {
			if found := cache.lookupPlan(key(i)) != nil; found != (i != 1) {
				t.Errorf("plan %d found = %t, want only the least recently used plan evicted", i, found)
			}
		}
	})

	t.Run("Should drop the first availability variant of a full plan", func(t *testing.T) {
		t.Parallel()
		var plan hostedPolicyPlan
		for i := range hostedCacheVariantsPerPlan + 1 {
			plan.storeVariant([sha256.Size]byte{byte(i)}, new(hostedCacheEntry))
		}
		for i := range hostedCacheVariantsPerPlan + 1 {
			if found := plan.lookupVariant([sha256.Size]byte{byte(i)}) != nil; found != (i != 0) {
				t.Errorf("variant %d found = %t, want only the first variant dropped", i, found)
			}
		}
	})
}

func BenchmarkPolicyProjectionWarm(b *testing.B) {
	registry, scope, inputs := benchmarkLargeRegistry(b, 300, 1200)
	ctx := WithCachedMCPProjection(b.Context())
	if views, err := registry.PolicyProjection(ctx, scope, inputs); err != nil || len(views) != 1500 {
		b.Fatalf("warm PolicyProjection = (%d, %v)", len(views), err)
	}
	b.ReportAllocs()
	for b.Loop() {
		views, err := registry.PolicyProjection(registry.FreshReadContext(ctx), scope, inputs)
		if err != nil || len(views) != 1500 {
			b.Fatalf("PolicyProjection = (%d, %v)", len(views), err)
		}
	}
}

func BenchmarkSessionMCPCatalogWarm(b *testing.B) {
	registry, scope, _ := benchmarkLargeRegistry(b, 300, 1200)
	ctx := WithCachedMCPProjection(b.Context())
	if cat, err := registry.SessionMCPCatalog(ctx, scope); err != nil || cat.CallableCounts["srv_00"] == 0 {
		b.Fatalf("warm SessionMCPCatalog = (%+v, %v)", cat, err)
	}
	b.ReportAllocs()
	for b.Loop() {
		cat, err := registry.SessionMCPCatalog(registry.FreshReadContext(ctx), scope)
		if err != nil || cat.CallableCounts["srv_00"] == 0 {
			b.Fatalf("SessionMCPCatalog = (%+v, %v)", cat, err)
		}
	}
}

func benchmarkLargeRegistry(b *testing.B, nativeCount, mcpCount int) (*RuntimeRegistry, Scope, PolicyInputs) {
	b.Helper()
	nativeTools := make([]NativeTool, nativeCount)
	for i := range nativeTools {
		d := validDescriptor()
		d.Source = BuiltinSource()
		d.ID = ToolID(fmt.Sprintf("compozy__bench_%03d", i))
		d.Backend.NativeName = fmt.Sprintf("bench_%03d", i)
		d.InputSchema = json.RawMessage(`{"type":"object"}`)
		nativeTools[i] = NativeTool{
			Descriptor: d,
			Call:       func(context.Context, Scope, CallRequest) (ToolResult, error) { return ToolResult{}, nil },
		}
	}
	nativeProvider, err := NewNativeProvider(BuiltinSource(), nativeTools...)
	if err != nil {
		b.Fatal(err)
	}
	const serverCount = 8
	perServer := mcpCount / serverCount
	descs := make([]MCPToolDescriptor, perServer)
	for i := range descs {
		descs[i] = MCPToolDescriptor{
			RawName:     fmt.Sprintf("op_%03d", i),
			Description: fmt.Sprintf("Operation %d", i),
			ReadOnly:    true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
		}
	}
	exec := newFakeMCPExecutor(descs)
	sources := make([]SourceRef, serverCount)
	for i := range sources {
		name := fmt.Sprintf("srv_%02d", i)
		sources[i] = SourceRef{Kind: SourceMCP, Owner: name, RawServerName: name, Scope: "user"}
	}
	mcpProvider, err := NewMCPProvider(
		MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return sources, nil }),
		exec,
		exec,
	)
	if err != nil {
		b.Fatal(err)
	}
	scope := Scope{ProfileID: "p1", WorkspaceID: "w1", SessionID: "s1"}
	if listed, err := mcpProvider.List(b.Context(), scope); err != nil || len(listed) != serverCount*perServer {
		b.Fatalf("warm MCPProvider = (%d, %v)", len(listed), err)
	}
	inputs := DefaultPolicyInputs()
	inputs.ExternalDefault = ExternalDefaultEnabled
	registry, err := NewRegistry(
		WithProviders(nativeProvider, mcpProvider),
		WithPolicyInputs(inputs, ToolsetCatalog{}),
	)
	if err != nil {
		b.Fatal(err)
	}
	return registry, scope, inputs
}
