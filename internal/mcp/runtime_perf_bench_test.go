package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/tools"
)

// Copy this file unchanged to the baseline. Discovery and registry setup happen before timing.
// Each build reads fresh policy and availability over a warm catalog. A cold memo only resets
// the bind's projection snapshot. The detached variant also pays for the caller's private copy.
func BenchmarkRuntimeHostedProjection(b *testing.B) {
	const nativeCount = 309
	for _, count := range []int{1115, 1542} {
		b.Run(fmt.Sprintf("Tools%d", count), func(b *testing.B) {
			record := &hostedBindRecord{
				bindID: "bench-bind", sessionID: "bench-session", workspaceID: "bench-workspace",
				profileID: "bench-profile", digestMemo: new(hostedProjectionDigestMemo),
			}
			policyReads := 0
			resolver := hostedPolicyResolver(func(_ context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
				policyReads++
				if scope != record.scope() {
					return tools.PolicyInputs{}, fmt.Errorf("unexpected projection scope %v", scope)
				}
				inputs := tools.DefaultPolicyInputs()
				inputs.ExternalDefault = tools.ExternalDefaultEnabled
				return inputs, nil
			})
			registry := runtimeHostedRegistry(b, nativeCount, count-nativeCount, resolver)
			initial, err := buildHostedProjection(registry.FreshReadContext(b.Context()), registry, record)
			if err != nil || len(initial.Tools) != count || initial.Digest == "" || initial.Catalog.Digest == "" {
				b.Fatalf("initial projection tools=%d, digest=%q, err=%v", len(initial.Tools), initial.Digest, err)
			}
			external := 0
			for server, size := range initial.Catalog.Servers {
				if size == 0 || initial.Catalog.ServerDigests[server] == "" {
					b.Fatalf("missing advertised tools or digest for %s", server)
				}
				external += size
			}
			if external != count-nativeCount || len(initial.Catalog.Servers) != runtimeHostedServers {
				b.Fatalf("unexpected external catalog %v", initial.Catalog.Servers)
			}

			for _, mode := range []string{"WarmRegistryColdMemo", "UnchangedRefresh", "UnchangedRefreshDetached"} {
				b.Run(mode, func(b *testing.B) {
					ctx := tools.WithCachedMCPProjection(b.Context())
					before := policyReads
					b.ReportAllocs()
					for b.Loop() {
						if mode == "WarmRegistryColdMemo" {
							record.digestMemo = new(hostedProjectionDigestMemo)
						}
						response, err := buildHostedProjection(registry.FreshReadContext(ctx), registry, record)
						if err != nil {
							b.Fatal(err)
						}
						if mode == "UnchangedRefreshDetached" {
							snapshot := response.Tools
							response = cloneHostedProjectionResponse(response)
							if len(snapshot) > 0 && len(response.Tools) > 0 && &response.Tools[0] == &snapshot[0] {
								b.Fatal("detached response shares the snapshot's tool slice")
							}
						}
						if len(response.Tools) != count || response.Digest != initial.Digest ||
							response.Catalog.Digest != initial.Catalog.Digest {
							b.Fatalf("projection tools=%d, digest=%q, catalog=%q",
								len(response.Tools), response.Digest, response.Catalog.Digest)
						}
					}
					if reads := policyReads - before; reads != b.N {
						b.Fatalf("policy reads = %d, want %d", reads, b.N)
					}
				})
			}
		})
	}
}

// The baseline has no such provider, so this copied file declares it.
type hostedExtensionProvider struct {
	descriptors  []tools.Descriptor
	availability map[tools.ToolID]tools.Availability
}

func (hostedExtensionProvider) ID() tools.SourceRef {
	return tools.SourceRef{Kind: tools.SourceExtension, Owner: "extensions"}
}

func (hostedExtensionProvider) ProjectionScope(scope tools.Scope) tools.Scope {
	return tools.Scope{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
}

func (p hostedExtensionProvider) List(context.Context, tools.Scope) ([]tools.Descriptor, error) {
	return p.descriptors, nil
}

func (hostedExtensionProvider) Resolve(
	context.Context, tools.Scope, tools.ToolID,
) (tools.Handle, bool, error) {
	return nil, false, nil
}

func (p hostedExtensionProvider) ProjectionAvailability(
	context.Context, tools.Scope, []tools.ToolID,
) map[tools.ToolID]tools.Availability {
	return p.availability
}

// Every projection observation fingerprints the extension listing of its scope, changed or not.
func BenchmarkRuntimeExtensionObservation(b *testing.B) {
	extension := hostedExtensionProvider{availability: make(map[tools.ToolID]tools.Availability)}
	schema := json.RawMessage(`{"type":"object","description":"` + strings.Repeat("x", 1500) + `"}`)
	for i := range 60 {
		view := hostedToolView(tools.ToolID(fmt.Sprintf("ext__notes__tool_%02d", i)))
		view.Descriptor.InputSchema = schema
		view.Descriptor.Source = tools.SourceRef{Kind: tools.SourceExtension, Owner: "notes"}
		view.Descriptor.Backend = tools.BackendRef{
			Kind: tools.BackendExtensionHost, ExtensionID: "notes", Handler: "run",
		}
		extension.descriptors = append(extension.descriptors, view.Descriptor)
		extension.availability[view.Descriptor.ID] = tools.Available()
	}
	registry, err := tools.NewRegistry(tools.WithProviders(extension))
	if err != nil {
		b.Fatal(err)
	}
	expected, err := registry.ExternalProjectionFingerprint(b.Context(), tools.Scope{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		fingerprint, err := registry.ExternalProjectionFingerprint(b.Context(), tools.Scope{})
		if err != nil || fingerprint != expected {
			b.Fatalf("unchanged listing fingerprint = %q, want %q: %v", fingerprint, expected, err)
		}
	}
}

// One bridge process per session retains its registered tools for its whole life.
func BenchmarkRuntimeHostedProxyRetention(b *testing.B) {
	resolver := hostedPolicyResolver(func(context.Context, tools.Scope) (tools.PolicyInputs, error) {
		inputs := tools.DefaultPolicyInputs()
		inputs.ExternalDefault = tools.ExternalDefaultEnabled
		return inputs, nil
	})
	registry := runtimeHostedRegistry(b, 309, 806, resolver)
	record := &hostedBindRecord{
		bindID: "bench-bind", sessionID: "bench-session", workspaceID: "bench-workspace",
		profileID: "bench-profile", digestMemo: new(hostedProjectionDigestMemo),
	}
	projection, err := buildHostedProjection(registry.FreshReadContext(b.Context()), registry, record)
	if err != nil {
		b.Fatal(err)
	}
	live := func() uint64 {
		var stats runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	var retained float64
	b.ReportAllocs()
	for b.Loop() {
		before := live()
		server, catalog := newHostedProxyTestServer(), newHostedProxyCatalog(HostedProxyOptions{})
		catalog.apply(server, &hostedProxyClientStub{}, record.bindID, projection)
		if after := live(); after > before {
			retained += float64(after - before)
		}
		runtime.KeepAlive(catalog)
		hostedServerToolFingerprints.Delete(server)
	}
	b.ReportMetric(retained/float64(b.N), "retained-B")
}

const runtimeHostedServers = 8

func runtimeHostedRegistry(
	b *testing.B, nativeCount, externalCount int, resolver hostedPolicyResolver, extra ...tools.Provider,
) *tools.RuntimeRegistry {
	b.Helper()
	input := json.RawMessage(`{
		"type":"object","additionalProperties":false,"required":["query"],
		"properties":{
			"query":{"type":"string","description":"Search titles and document contents."},
			"filters":{"type":"object","properties":{"owners":{"type":"array","items":{"type":"string"}},
				"state":{"type":"string","enum":["open","closed","all"]}}},
			"cursor":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":100}
		}
	}`)
	output := json.RawMessage(`{
		"type":"object","required":["items"],"properties":{
			"items":{"type":"array","items":{"type":"object",
				"properties":{"id":{"type":"string"},"title":{"type":"string"}}}},
			"next_cursor":{"type":"string"}
		}
	}`)
	native := make([]tools.NativeTool, nativeCount)
	for i := range native {
		id := tools.ToolID(fmt.Sprintf("compozy__search_%03d", i))
		native[i] = hostedRuntimeNativeTool(id, tools.RiskRead, true)
		d := &native[i].Descriptor
		d.InputSchema, d.OutputSchema = input, output
		d.Description = fmt.Sprintf("Find documents in collection %d by owner and state.", i)
		d.Tags = []string{"documents", "search"}
		d.SearchHints = []string{"find by owner", "filter by state"}
	}
	builtin, err := tools.NewNativeProvider(tools.BuiltinSource(), native...)
	if err != nil {
		b.Fatal(err)
	}

	sources := make([]tools.SourceRef, runtimeHostedServers)
	catalog := make(runtimeHostedCatalog, len(sources))
	for i := range sources {
		name := fmt.Sprintf("docs_%02d", i)
		sources[i] = tools.SourceRef{Kind: tools.SourceMCP, Owner: name, RawServerName: name, Scope: "user"}
		for j := i; j < externalCount; j += len(sources) {
			catalog[name] = append(catalog[name], tools.MCPToolDescriptor{
				RawName: fmt.Sprintf("search_%04d", j), Title: fmt.Sprintf("Search collection %d", j),
				Description: fmt.Sprintf("Search collection %d on %s. Use the cursor for more results.", j, name),
				InputSchema: input, OutputSchema: output, ReadOnly: true,
			})
		}
	}
	external, err := tools.NewMCPProvider(tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
		return sources, nil
	}), catalog, nil)
	if err != nil {
		b.Fatal(err)
	}
	registry, err := tools.NewRegistry(tools.WithProviders(append([]tools.Provider{builtin, external}, extra...)...),
		tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}))
	if err != nil {
		b.Fatal(err)
	}
	return registry
}

// Only upstream I/O is synthetic. The MCP provider normalizes and caches each server's listing.
type runtimeHostedCatalog map[string][]tools.MCPToolDescriptor

func (c runtimeHostedCatalog) ListTools(
	_ context.Context, source tools.SourceRef,
) ([]tools.MCPToolDescriptor, error) {
	return c[source.RawServerName], nil
}

func (runtimeHostedCatalog) CallTool(
	context.Context, tools.SourceRef, tools.MCPToolCallRequest,
) (tools.ToolResult, error) {
	return tools.ToolResult{}, errors.New("unexpected tool call during hosted projection")
}
