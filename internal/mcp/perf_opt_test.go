package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCloneToolViewsSlabIsolation(t *testing.T) {
	t.Parallel()
	if cloneToolViews(nil) != nil {
		t.Fatal("cloneToolViews(nil) should return nil")
	}
	empty := cloneToolViews([]tools.ToolView{})
	if empty == nil || len(empty) != 0 {
		t.Fatalf("cloneToolViews(empty) = %#v, want non-nil empty", empty)
	}

	src := []tools.ToolView{
		{
			Descriptor: tools.Descriptor{
				ID:               "compozy__one",
				ToolPresentation: tools.NewToolPresentation("One", "run", "preview"),
				ToolExecutionMetadata: tools.NewToolExecutionMetadata(
					true,
					tools.ErrorCodeInvalidInput,
					4096,
					&tools.ResultViews{
						Compact: tools.ResultViewContract{Schema: json.RawMessage(`{"type":"object"}`)},
						Full:    tools.ResultViewContract{Schema: json.RawMessage(`{"type":"array"}`)},
					},
				),
				Backend: tools.BackendRef{
					Kind:                 tools.BackendNativeGo,
					NativeName:           "one",
					RequiresCapabilities: []string{"cap_a"},
				},
				InputSchema:  json.RawMessage(`{"type":"object"}`),
				OutputSchema: json.RawMessage(`{"type":"string"}`),
				Toolsets:     []tools.ToolsetID{"compozy__core"},
				Tags:         []string{"t1", "t2"},
				SearchHints:  []string{"h1"},
			},
			Availability: tools.Availability{
				Registered:  true,
				ReasonCodes: []tools.ReasonCode{tools.ReasonBackendUnhealthy},
			},
			Decision: tools.EffectiveToolDecision{
				ReasonCodes: []tools.ReasonCode{tools.ReasonPolicyDenied},
			},
		},
		{
			Descriptor: tools.Descriptor{
				ID:               "compozy__two",
				ToolPresentation: tools.NewToolPresentation("Two", "", ""),
				Backend: tools.BackendRef{
					Kind:                 tools.BackendNativeGo,
					NativeName:           "two",
					RequiresCapabilities: []string{},
				},
				InputSchema: json.RawMessage(`{"type":"array"}`),
				Toolsets:    []tools.ToolsetID{"compozy__extra"},
				Tags:        []string{"t3"},
				SearchHints: []string{"h2"},
			},
			Availability: tools.Availability{
				Registered:  true,
				ReasonCodes: []tools.ReasonCode{tools.ReasonMCPAuthRequired},
			},
			Decision: tools.EffectiveToolDecision{
				ReasonCodes: []tools.ReasonCode{tools.ReasonSessionDenied},
			},
		},
	}

	cloned := cloneToolViews(src)
	if len(cloned) != 2 {
		t.Fatalf("len(cloned) = %d, want 2", len(cloned))
	}
	if cloned[1].Descriptor.Backend.RequiresCapabilities == nil {
		t.Fatal("empty non-nil RequiresCapabilities became nil")
	}

	// Mutate and append to every slice/pointer on cloned[0] and verify neither src nor cloned[1] changes.
	cloned[0].Descriptor.DisplayTitle = "MUTATED"
	cloned[0].Descriptor.OutputViews.Compact.Schema[0] = '!'
	cloned[0].Descriptor.InputSchema[0] = '!'
	cloned[0].Descriptor.InputSchema = append(cloned[0].Descriptor.InputSchema, 'X')
	cloned[0].Descriptor.Tags[0] = "MUTATED"
	cloned[0].Descriptor.Tags = append(cloned[0].Descriptor.Tags, "OVERFLOW")
	cloned[0].Descriptor.SearchHints = append(cloned[0].Descriptor.SearchHints, "OVERFLOW")
	cloned[0].Descriptor.Toolsets = append(cloned[0].Descriptor.Toolsets, "compozy__overflow")
	cloned[0].Availability.ReasonCodes = append(cloned[0].Availability.ReasonCodes, tools.ReasonScopeMismatch)
	cloned[0].Decision.ReasonCodes = append(cloned[0].Decision.ReasonCodes, tools.ReasonScopeMismatch)

	if src[0].Descriptor.DisplayTitle != "One" {
		t.Fatal("src presentation mutated")
	}
	if string(src[0].Descriptor.OutputViews.Compact.Schema) != `{"type":"object"}` {
		t.Fatal("src execution metadata OutputViews mutated")
	}
	if string(src[0].Descriptor.InputSchema) != `{"type":"object"}` {
		t.Fatal("src InputSchema mutated")
	}
	if string(cloned[1].Descriptor.InputSchema) != `{"type":"array"}` {
		t.Fatalf("neighbor cloned[1].InputSchema corrupted: %q", string(cloned[1].Descriptor.InputSchema))
	}
	if cloned[1].Descriptor.Tags[0] != "t3" || cloned[1].Descriptor.SearchHints[0] != "h2" {
		t.Fatalf("neighbor cloned[1] string slabs corrupted: tags=%v hints=%v",
			cloned[1].Descriptor.Tags, cloned[1].Descriptor.SearchHints)
	}
	if cloned[1].Descriptor.Toolsets[0] != "compozy__extra" {
		t.Fatalf("neighbor cloned[1] toolsets corrupted: %v", cloned[1].Descriptor.Toolsets)
	}
	if cloned[1].Availability.ReasonCodes[0] != tools.ReasonMCPAuthRequired ||
		cloned[1].Decision.ReasonCodes[0] != tools.ReasonSessionDenied {
		t.Fatalf("neighbor cloned[1] reason codes corrupted")
	}
}

func TestFilterUnsafeMCPMetadataDirectEquivalence(t *testing.T) {
	plainSecret := "filter-unsafe-plain-secret-42"
	encodedSecret := "filter-unsafe-b64-secret-99"
	rel1 := redact.RegisterRequiredSecret(plainSecret)
	defer rel1()
	rel2 := redact.RegisterRequiredSecret(encodedSecret)
	defer rel2()

	b64Payload := base64.StdEncoding.EncodeToString([]byte(encodedSecret))
	response := HostedProjectionResponse{
		Tools: []tools.ToolView{
			{
				Descriptor: tools.Descriptor{
					ID:          "compozy__native_keep",
					Description: plainSecret, // Native tools are not filtered by MCP metadata filter.
					Source:      tools.SourceRef{Kind: tools.SourceBuiltin, Owner: "daemon"},
				},
			},
			{
				Descriptor: tools.Descriptor{
					ID:          "mcp__srv__safe",
					Description: "completely clean tool",
					InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
					Source:      tools.SourceRef{Kind: tools.SourceMCP, Owner: "srv", RawServerName: "srv"},
				},
			},
			{
				Descriptor: tools.Descriptor{
					ID:          "mcp__srv__plain_leak",
					Description: "leaks " + plainSecret,
					InputSchema: json.RawMessage(`{"type":"object"}`),
					Source:      tools.SourceRef{Kind: tools.SourceMCP, Owner: "srv", RawServerName: "srv"},
				},
			},
			{
				Descriptor: tools.Descriptor{
					ID:          "mcp__srv__b64_leak",
					Description: "clean",
					InputSchema: json.RawMessage(fmt.Sprintf(`{"type":"object","description":%q}`, b64Payload)),
					Source:      tools.SourceRef{Kind: tools.SourceMCP, Owner: "srv", RawServerName: "srv"},
				},
			},
		},
	}
	record := &hostedBindRecord{digestMemo: new(hostedProjectionDigestMemo)}
	filtered := filterUnsafeMCPMetadata(response, record)
	if len(filtered.Tools) != 2 {
		t.Fatalf("len(filtered.Tools) = %d, want 2: %+v", len(filtered.Tools), filtered.Tools)
	}
	if filtered.Tools[0].Descriptor.ID != "compozy__native_keep" ||
		filtered.Tools[1].Descriptor.ID != "mcp__srv__safe" {
		t.Fatalf("unexpected kept tools: %s, %s", filtered.Tools[0].Descriptor.ID, filtered.Tools[1].Descriptor.ID)
	}

	// Secret matching a JSON struct field key ("description") must fall back and drop MCP tools.
	relKey := redact.RegisterRequiredSecret("description")
	defer relKey()
	keyFiltered := filterUnsafeMCPMetadata(HostedProjectionResponse{
		Tools: []tools.ToolView{response.Tools[0], response.Tools[1]},
	}, record)
	if len(keyFiltered.Tools) != 1 || keyFiltered.Tools[0].Descriptor.ID != "compozy__native_keep" {
		t.Fatalf("expected JSON key secret fallback to drop MCP view, got %+v", keyFiltered.Tools)
	}
}

func TestHostedSharedProjectionPreservesPreviousAcrossEpoch(t *testing.T) {
	t.Parallel()
	var cache hostedSharedProjectionCache
	now := time.Now()
	visKey := hostedVisibilityKey{class: "class-a"}
	key1 := hostedSharedFlightKey{hostedVisibilityKey: visKey, fence: hostedProjectionFence{epoch: 1}, builtAt: now}
	_, flight1, leader1 := cache.begin(key1, now, time.Second, true)
	if !leader1 || flight1 == nil {
		t.Fatal("expected first call to lead")
	}
	resp := HostedProjectionResponse{Digest: "digest-v1"}
	cache.finish(key1, resp, nil, true, true)

	// Advance fence epoch: begin() must evict stale entry yet preserve resp as flight2.previous.
	key2 := hostedSharedFlightKey{
		hostedVisibilityKey: visKey,
		fence:               hostedProjectionFence{epoch: 2},
		builtAt:             now.Add(time.Second),
	}
	cached, flight2, leader2 := cache.begin(key2, now.Add(time.Second), time.Second, true)
	if cached != nil || !leader2 || flight2 == nil {
		t.Fatalf("expected epoch-2 rebuild flight, got cached=%v leader=%v", cached != nil, leader2)
	}
	if flight2.previous.Digest != "digest-v1" {
		t.Fatalf("flight2.previous.Digest = %q, want %q", flight2.previous.Digest, "digest-v1")
	}
	cache.finish(key2, resp, nil, true, true)
}

func BenchmarkNormalizeToolListingUnrelatedSecretChurn(b *testing.B) {
	exec := &CallExecutor{}
	source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "bench", RawServerName: "bench", Scope: "user"}
	resolved := &ResolvedServer{Server: compozyconfig.MCPServer{Name: "bench"}}
	raw := make([]*sdkmcp.Tool, 128)
	for i := range raw {
		raw[i] = &sdkmcp.Tool{
			Name:        fmt.Sprintf("tool_%03d", i),
			Title:       fmt.Sprintf("Tool %d", i),
			Description: fmt.Sprintf("Search records in index %d.", i),
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string"},
					"limit": map[string]any{"type": "integer"},
				},
			},
		}
	}
	// Warm the cache once.
	if _, err := exec.normalizeToolListing("bench-key", source, resolved, "2025-03-26", raw); err != nil {
		b.Fatal(err)
	}
	seq := 0
	b.ReportAllocs()
	for b.Loop() {
		seq++
		release := redact.RegisterRequiredSecret(fmt.Sprintf("unrelated-oauth-token-%06d-xyz", seq))
		got, err := exec.normalizeToolListing("bench-key", source, resolved, "2025-03-26", raw)
		release()
		if err != nil || len(got.Descriptors) != len(raw) {
			b.Fatalf("normalizeToolListing = (%d, %v)", len(got.Descriptors), err)
		}
	}
}

func BenchmarkFilterUnsafeMCPMetadata(b *testing.B) {
	releases := make([]func(), 0, 12)
	for i := range 12 {
		releases = append(releases, redact.RegisterRequiredSecret(fmt.Sprintf("bench-filter-secret-%02d-abcdef", i)))
	}
	b.Cleanup(func() {
		for _, release := range releases {
			release()
		}
	})
	views := make([]tools.ToolView, 128)
	schema := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}}}`)
	for i := range views {
		views[i] = tools.ToolView{
			Descriptor: tools.Descriptor{
				ID:          tools.ToolID(fmt.Sprintf("mcp__srv__tool_%03d", i)),
				Description: fmt.Sprintf("Search item %d in workspace.", i),
				InputSchema: schema,
				Source:      tools.SourceRef{Kind: tools.SourceMCP, Owner: "srv", RawServerName: "srv"},
			},
			Availability: tools.Available(),
		}
	}
	resp := HostedProjectionResponse{Tools: views, Digest: "bench-digest"}
	record := &hostedBindRecord{digestMemo: new(hostedProjectionDigestMemo)}
	b.ReportAllocs()
	for b.Loop() {
		got := filterUnsafeMCPMetadata(resp, record)
		if len(got.Tools) != len(views) {
			b.Fatalf("len(got.Tools) = %d, want %d", len(got.Tools), len(views))
		}
	}
}

// Every production registry carries extension tools, so the fleet benchmark includes one provider of them.
// One operation is a cold read for each bound session after a change, as on an epoch advance.
func BenchmarkHostedProjectionFleetWithExtension(b *testing.B) {
	const sessions, extensionTools = 37, 40
	resolver := hostedPolicyResolver(func(context.Context, tools.Scope) (tools.PolicyInputs, error) {
		inputs := tools.DefaultPolicyInputs()
		inputs.ExternalDefault = tools.ExternalDefaultEnabled
		return inputs, nil
	})
	extension := hostedExtensionProvider{availability: make(map[tools.ToolID]tools.Availability)}
	for i := range extensionTools {
		view := hostedToolView(tools.ToolID(fmt.Sprintf("ext__notes__tool_%02d", i)))
		view.Descriptor.Source = tools.SourceRef{Kind: tools.SourceExtension, Owner: "notes"}
		view.Descriptor.Backend = tools.BackendRef{
			Kind: tools.BackendExtensionHost, ExtensionID: "notes", Handler: "run",
		}
		extension.descriptors = append(extension.descriptors, view.Descriptor)
		extension.availability[view.Descriptor.ID] = tools.Available()
	}
	registry := runtimeHostedRegistry(b, 309, 806, resolver, extension)
	records := make([]*hostedBindRecord, sessions)
	for i := range records {
		records[i] = &hostedBindRecord{
			bindID: fmt.Sprintf("bind-%d", i), sessionID: fmt.Sprintf("session-%d", i),
			workspaceID: "workspace", profileID: "profile", digestMemo: new(hostedProjectionDigestMemo),
		}
	}
	project := func(b *testing.B) {
		ctx := tools.WithCachedMCPProjection(b.Context())
		for _, record := range records {
			response, err := buildHostedProjection(registry.FreshReadContext(ctx), registry, record)
			if err != nil || len(response.Tools) != 309+806+extensionTools {
				b.Fatalf("projection tools=%d, err=%v", len(response.Tools), err)
			}
		}
	}
	if _, err := buildHostedProjection(registry.FreshReadContext(b.Context()), registry, records[0]); err != nil {
		b.Fatal(err)
	}
	project(b)
	b.Run("UnchangedMemo", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			project(b)
		}
	})
	b.Run("NewBinds", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, record := range records {
				record.digestMemo = new(hostedProjectionDigestMemo)
			}
			project(b)
		}
	})
}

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

// Invariant: sessions share the JSON of one immutable snapshot, and never the JSON of a different snapshot.
// Owner: hosted projection snapshots; canonical suite: hosted projection sharing.
func TestEncodeSnapshotSharesOnlyIdenticalSnapshots(t *testing.T) {
	t.Parallel()
	service := new(HostedService)
	encode := func(response HostedProjectionResponse) []byte {
		t.Helper()
		body, err := service.EncodeSnapshot(response)
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(body, want) {
			t.Fatalf("snapshot JSON = %s, want %s", body, want)
		}
		return body
	}
	snapshot := func(views ...tools.ToolView) HostedProjectionResponse {
		return new(hostedProjectionDigestMemo).snapshot(views)
	}
	full := snapshot(hostedToolView("compozy__alpha"), hostedToolView("compozy__beta"))
	// Hold the weak entry as a concurrent reader does, so a collection cannot end the sharing here.
	held := service.snapshotEncodings.entry(hostedSnapshotKey{
		first: weak.Make(&full.Tools[0]), count: len(full.Tools), digest: full.Digest,
	})
	first := encode(full)
	if second := encode(full); &second[0] != &first[0] {
		t.Fatal("an identical snapshot was encoded again")
	}
	narrow := encode(snapshot(hostedToolView("compozy__alpha")))
	prefix := full
	prefix.Tools = full.Tools[:1]
	for name, body := range map[string][]byte{"separate": narrow, "prefix": encode(prefix)} {
		if bytes.Contains(body, []byte("compozy__beta")) {
			t.Fatalf("%s snapshot exposed a tool that it does not contain", name)
		}
	}
	encode(HostedProjectionResponse{Digest: full.Digest})
	runtime.KeepAlive(held)
}

func BenchmarkHostedSnapshotEncodeFleet(b *testing.B) {
	const sessions = 37
	views := make([]tools.ToolView, 1139)
	for i := range views {
		views[i] = hostedToolView(tools.ToolID(fmt.Sprintf("compozy__tool_%04d", i)))
		views[i].Descriptor.InputSchema = json.RawMessage(
			`{"type":"object","properties":{"value":{"type":"string","description":"` +
				strings.Repeat("x", 3000) + `"}}}`,
		)
	}
	response := new(hostedProjectionDigestMemo).snapshot(views)
	service := new(HostedService)
	b.ReportAllocs()
	for b.Loop() {
		for range sessions {
			if _, err := service.EncodeSnapshot(response); err != nil {
				b.Fatal(err)
			}
		}
	}
}
