package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func hostedSchemaView(size int) tools.ToolView {
	view := hostedBudgetTestView("alpha", "read")
	const prefix = `{"type":"object","description":"`
	const suffix = `"}`
	view.Descriptor.InputSchema = json.RawMessage(prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix)
	return view
}

// The listed form cannot change native tools, the complete catalog, or the entitlement digest.
func testHostedShortSchema(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		size, limit int
		kind        tools.SourceKind
		short       bool
	}{
		{5000, 5000, tools.SourceMCP, false},
		{5001, 5000, tools.SourceMCP, true},
		{5001, 5000, tools.SourceExtension, true},
		{5001, 0, tools.SourceMCP, false},
		{5001, 5000, tools.SourceBuiltin, false},
	} {
		view := hostedSchemaView(tc.size)
		view.Descriptor.Source.Kind = tc.kind
		response := hostedProjectionResponse([]tools.ToolView{view}, nil)
		listed := listedProjection(response, tc.limit)
		d := listed.Tools[0].Descriptor
		if len(response.Tools[0].Descriptor.InputSchema) != tc.size || !json.Valid(d.InputSchema) ||
			(len(d.InputSchema) < tc.size) != tc.short || strings.HasSuffix(hostedToolDescription(d), shortSchemaNotice) != tc.short ||
			tools.AdvertisedCatalogDigest(response.Tools) != tools.AdvertisedCatalogDigest(listed.Tools) {
			t.Fatalf("unexpected listing for %+v, size=%d", tc, len(d.InputSchema))
		}
	}
	raw := json.RawMessage(fmt.Sprintf(`{
        "type":"object","required":["first"],"$defs":{"flag":{"type":"boolean"}},
        "properties":{"first":{"type":"object","properties":{"second":{"type":"object","properties":{
            "third":{"type":"object","properties":{"value":{"type":"number","default":1}},"default":{"padding":"%s"}},
            "guard":{"type":"object","properties":{"fourth":{"type":"object","required":["n"],"properties":{"n":{"type":"number"}}}}},
            "fixed":{"type":"object","properties":{"fourth":{"type":"object","properties":{"key":{"const":"fixed"}}}}},
            "choice":{"type":"object","properties":{"fourth":{"enum":[1,2]}}},
            "link":{"type":"object","properties":{"fourth":{"$ref":"#/$defs/flag"}}}
        }}}}}}`, strings.Repeat("X", 5100)))
	view := hostedBudgetTestView("alpha", "read")
	view.Descriptor.InputSchema = raw
	full := hostedProjectionResponse([]tools.ToolView{view}, nil)
	listed := listedProjection(full, 5000)
	short := listed.Tools[0].Descriptor.InputSchema
	if len(short) >= len(raw) {
		t.Fatal("deep schema was not shortened")
	}
	assertHostedSchemaValidation(t, full.Tools[0].Descriptor.InputSchema, short)
	for _, fragment := range []string{`"required":["first"]`, `"first":{"properties"`, `"second":{"properties"`, `"third":{"type":"object"}`,
		`"required":["n"]`, `"const":"fixed"`, `"enum":[1,2]`, `"$ref":"#/$defs/flag"`, `"$defs":{"flag":{"type":"boolean"}}`} {
		if !bytes.Contains(short, []byte(fragment)) {
			t.Fatalf("missing %s in %s", fragment, short)
		}
	}
	for _, raw := range []string{
		`{"enum":["` + strings.Repeat("x", 5100) + `"]}`,
		`{"$ref":"#/$defs/missing","title":"` + strings.Repeat("x", 5100) + `"}`,
	} {
		if compactSchema(json.RawMessage(raw), 5000).raw != nil {
			t.Fatal("replaced an unsimplifiable schema")
		}
	}
}

// The daemon applies the full schema to this input in TestNativeSessionAwareToolInfo.
func assertHostedSchemaValidation(t *testing.T, full, listed json.RawMessage) {
	t.Helper()
	input, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"first":{"second":{"third":{"value":"x"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	const resource = "https://compozy.invalid/tool.json"
	for _, tc := range []struct {
		raw   json.RawMessage
		valid bool
	}{{listed, true}, {full, false}} {
		schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(tc.raw))
		if err != nil {
			t.Fatal(err)
		}
		compiler := jsonschema.NewCompiler()
		compiler.DefaultDraft(jsonschema.Draft2020)
		compiler.UseLoader(jsonschema.SchemeURLLoader{})
		if err := compiler.AddResource(resource, schema); err != nil {
			t.Fatal(err)
		}
		validator, err := compiler.Compile(resource)
		if err != nil {
			t.Fatal(err)
		}
		if err := validator.Validate(input); (err == nil) != tc.valid {
			t.Fatalf("validation error = %v, want valid = %t", err, tc.valid)
		}
	}
}

func testHostedSchemaSharing(t *testing.T) {
	t.Parallel()
	for _, size := range []int{900, 3000} {
		view := hostedSchemaView(size)
		original := bytes.Clone(view.Descriptor.InputSchema)
		full := hostedProjectionResponse([]tools.ToolView{view}, nil)
		register := func(limit int) *sdk.Tool {
			t.Helper()
			registry := &countingHostedToolRegistry{}
			result := listedProjection(full, limit)
			reconcileHostedTools(registry, &hostedProxyClientStub{}, "bind", nil, result.Tools)
			if registry.last == nil {
				t.Fatal("missing SDK tool")
			}
			return registry.last
		}
		a, b := register(1000), register(5000)
		if (a == b) != (size == 900) || !bytes.Equal(full.Tools[0].Descriptor.InputSchema, original) {
			t.Fatalf("SDK sharing or catalog mutation for %d bytes", size)
		}
	}

	limit := 1000
	service := &HostedService{schemaMaxBytes: func() int { return limit }}
	full := hostedProjectionResponse([]tools.ToolView{hostedSchemaView(3000)}, nil)
	first := &hostedBindRecord{digestMemo: new(hostedProjectionDigestMemo)}
	second := &hostedBindRecord{digestMemo: new(hostedProjectionDigestMemo)}
	short := service.listedProjectionForBind(first, full)
	if &short.Tools[0] == &full.Tools[0] || len(short.Tools[0].Descriptor.InputSchema) > limit {
		t.Fatal("the listed form kept the full schema")
	}
	if shared := service.listedProjectionForBind(second, full); &shared.Tools[0] != &short.Tools[0] {
		t.Fatal("binds of one snapshot did not share its listed form")
	}
	runtime.KeepAlive(first)
	limit = 5000
	if listed := service.listedProjectionForBind(second, full); &listed.Tools[0] != &full.Tools[0] {
		t.Fatal("a new limit kept the listed form of the previous limit")
	}
}

func testHostedSchemaReload(t *testing.T) {
	for _, transport := range []string{"stdio", "http"} {
		t.Run("Should reload on "+transport, func(t *testing.T) {
			t.Parallel()
			var limit atomic.Int64
			view := hostedSchemaView(3000)
			full := hostedProjectionResponse([]tools.ToolView{view}, nil)
			proxy := newHostedProxyClientStub(
				HostedBindResponse{BindID: "bound", Tools: full.Tools, Digest: full.Digest, Catalog: full.Catalog},
			)
			record := &hostedBindRecord{
				sessionID:  "session",
				bindID:     "bound",
				digestMemo: &hostedProjectionDigestMemo{},
			}
			svc := &HostedService{schemaMaxBytes: func() int { return int(limit.Load()) }, proxyClient: proxy,
				binds: map[string]*hostedBindRecord{"bound": record}}
			proxy.refresh = func(_ context.Context, _, digest string) (HostedProjectionResponse, error) {
				current := svc.listedProjectionForBind(record, full)
				if digest == current.Digest {
					return HostedProjectionResponse{Digest: digest}, nil
				}
				return current, nil
			}
			var client *sdk.ClientSession
			if transport == "stdio" {
				client = startHostedBudgetProxy(
					t,
					proxy,
					HostedProxyOptions{},
					&sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}},
					executorToolListCache,
				)
			} else {
				ctx, cancel := context.WithCancel(t.Context())
				handler := &hostedHTTPServer{
					service:   svc,
					ctx:       ctx,
					cancel:    cancel,
					sessionID: "session",
					nonce:     "nonce",
				}
				server := httptest.NewServer(handler)
				t.Cleanup(server.Close)
				t.Cleanup(func() {
					if err := handler.Close(); err != nil {
						t.Error(err)
					}
				})
				httpClient := sdk.NewClient(&sdk.Implementation{Name: "schema", Version: "test"}, nil)
				httpClient.AddSendingMiddleware(executorToolListCache)
				conn, err := httpClient.Connect(ctx,
					&sdk.StreamableClientTransport{Endpoint: server.URL, DisableStandaloneSSE: true}, nil)
				if err != nil {
					t.Fatal(err)
				}
				client = conn
				t.Cleanup(func() {
					if err := conn.Close(); err != nil {
						t.Error(err)
					}
				})
			}
			for _, value := range []int64{5000, 1000, 0} {
				limit.Store(value)
				result, err := client.ListTools(t.Context(), nil)
				if err != nil || len(result.Tools) != 1 {
					t.Fatalf("list at %d: %v, %v", value, result, err)
				}
				raw, err := json.Marshal(result.Tools[0].InputSchema)
				if err != nil || (len(raw) < 3000) != (value == 1000) ||
					strings.HasSuffix(result.Tools[0].Description, shortSchemaNotice) != (value == 1000) {
					t.Fatalf("list at %d has size %d, error %v", value, len(raw), err)
				}
			}
		})
	}
}
