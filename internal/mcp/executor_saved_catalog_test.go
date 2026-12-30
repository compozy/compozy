package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func openTestSavedCatalogs(t *testing.T, home string, logs *bytes.Buffer) *SavedCatalogs {
	t.Helper()
	cache, err := NewSavedCatalogs(home, slog.New(slog.NewJSONHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cache.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return cache
}

func savedTestBinding() catalogBinding {
	return catalogBinding{
		identity: catalogIdentity{
			Profile:   "first",
			Workspace: "one",
			Server:    "fixture",
			Target:    userMCPExecutorTarget("fixture"),
		},
		definition: "server-digest",
		material:   []byte("resolved-value-12345"),
	}
}

func savedTestTools(description string) []*sdk.Tool {
	return []*sdk.Tool{{Name: "echo", Description: description, InputSchema: json.RawMessage(`{"type":"object"}`)}}
}

func savedTestRead(cache *SavedCatalogs, binding catalogBinding) bool {
	return cache.load(
		binding,
		mcpauth.CredentialEpoch{},
		func(entry *savedCatalog) bool { return len(entry.Tools) == 1 },
	)
}

// The executor can restore only private files for the same installation, definition, and secret values.
func testSavedCatalogIdentity(t *testing.T) {
	cases := []string{"invalid_json", "format", "identity", "definition_digest", "material_digest"}
	if runtime.GOOS != "windows" {
		cases = append(cases, "permissions")
	}
	for _, reason := range cases {
		t.Run("Should ignore "+reason, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			c := openTestSavedCatalogs(t, t.TempDir(), &logs)
			binding := savedTestBinding()
			c.save(binding, "2025-06-18", savedTestTools("first"))
			path := c.path(binding.identity)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, binding.material) ||
				bytes.Contains(data, fmt.Appendf(nil, "%x", sha256.Sum256(binding.material))) {
				t.Fatal("saved listing contains credential material")
			}
			if !savedTestRead(c, binding) {
				t.Fatalf("valid listing rejected: %s", logs.String())
			}
			other := binding
			other.identity.Profile = "second"
			if savedTestRead(c, other) {
				t.Fatal("other profile read this listing")
			}
			var entry savedCatalog
			if err := json.Unmarshal(data, &entry); err != nil {
				t.Fatal(err)
			}
			switch reason {
			case "invalid_json":
				data = []byte("{")
			case "format":
				entry.Format++
			case "identity":
				entry.Identity.Workspace = "other"
			case "definition_digest":
				binding.definition = "new"
			case "material_digest":
				binding.material = []byte("new")
			case "permissions":
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if reason == "format" || reason == "identity" {
				data, err = json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if savedTestRead(c, binding) || strings.Count(logs.String(), "mcp_catalog.cache_ignored") != 1 ||
				!strings.Contains(logs.String(), `"reason":"`+reason+`"`) {
				t.Fatalf("unexpected cache result for %s: %s", reason, logs.String())
			}
		})
	}
}

// A short registration survives release until a sweep examines each file, including failed deletions.
func testSavedCatalogSecrets(t *testing.T) {
	binding := savedTestBinding()
	absent := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%q exists or stat failed: %v", path, err)
		}
	}
	t.Run("Should refuse a secret before and during publication", func(t *testing.T) {
		var logs bytes.Buffer
		c := openTestSavedCatalogs(t, t.TempDir(), &logs)
		release := redact.RegisterRequiredSecret("tok-123")
		c.save(binding, "v1", savedTestTools("tok-123"))
		release()
		absent(t, c.path(binding.identity))
		renamed := false
		c.rename = func(old, path string) error {
			renamed = true
			redact.RegisterRequiredSecret("tok-456")()
			return os.Rename(old, path)
		}
		c.save(binding, "v1", savedTestTools("tok-456"))
		if !renamed {
			t.Fatal("save never reached the rename")
		}
		absent(t, c.path(binding.identity))
	})
	t.Run("Should report another deletion failure after a successful retry", func(t *testing.T) {
		var logs bytes.Buffer
		c := openTestSavedCatalogs(t, t.TempDir(), &logs)
		path := c.path(binding.identity)
		c.mu.Lock()
		defer c.mu.Unlock()
		fail := func(string) error { return os.ErrPermission }
		c.remove = fail
		c.delete(path, "fixture")
		c.delete(path, "fixture")
		c.remove = os.Remove
		c.delete(path, "fixture")
		c.remove = fail
		c.delete(path, "fixture")
		c.remove = os.Remove
		c.delete(path, "fixture")
		if strings.Count(logs.String(), `"reason":"delete_failed"`) != 2 || len(c.warned) != 0 {
			t.Fatal("a successful deletion did not reset the warning")
		}
	})
	t.Run("Should retain a refusal until deletion succeeds after restart", func(t *testing.T) {
		var logs bytes.Buffer
		home := t.TempDir()
		c := openTestSavedCatalogs(t, home, &logs)
		c.save(binding, "v1", savedTestTools("tok-567"))
		if !savedTestRead(c, binding) {
			t.Fatal("initial listing is absent")
		}
		redact.RegisterRequiredSecret("tok-567")()
		if savedTestRead(c, binding) {
			t.Fatal("released secret escaped before sweep")
		}
		c.mu.Lock()
		c.remove = func(string) error { return os.ErrPermission }
		c.sweep(false, false)
		c.mu.Unlock()
		if savedTestRead(c, binding) {
			t.Fatal("failed deletion made a file readable")
		}
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logs.String(), "delete_failed") {
			t.Fatal("missing deletion diagnostic")
		}
		absent(t, filepath.Join(c.dir, "clean"))
		c = openTestSavedCatalogs(t, home, &logs)
		absent(t, c.path(binding.identity))
	})
	t.Run("Should inspect an earlier process listing and discard every file on unclean startup", func(t *testing.T) {
		var logs bytes.Buffer
		home := t.TempDir()
		c := openTestSavedCatalogs(t, home, &logs)
		c.save(binding, "v1", savedTestTools("tok-789"))
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		c = openTestSavedCatalogs(t, home, &logs)
		absent(t, filepath.Join(c.dir, "clean"))
		if !savedTestRead(c, binding) {
			t.Fatal("clean restart lost a safe listing")
		}
		redact.RegisterRequiredSecret("tok-789")()
		if savedTestRead(c, binding) {
			t.Fatal("previous listing exposed a new secret")
		}
		c.mu.Lock()
		c.sweep(false, false)
		c.mu.Unlock()
		absent(t, c.path(binding.identity))
		c.save(binding, "v1", savedTestTools("safe"))
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(c.dir, "clean")); err != nil {
			t.Fatal(err)
		}
		c = openTestSavedCatalogs(t, home, &logs)
		absent(t, c.path(binding.identity))
	})
}

func savedCatalogHostedClient(t *testing.T, registry *tools.RuntimeRegistry) *sdk.ClientSession {
	t.Helper()
	executable := hostedTestExecutable(t, "compozy")
	peer := hostedTestPeer(executable)
	service := newHostedTestService(t, executable, registry, time.Now)
	bind := hostedTestBind(t, service, "sess-budget", peer)
	t.Cleanup(func() { service.ReleaseBind(bind.BindID) })
	proxy := newHostedProxyClientStub(bind)
	proxy.refresh = func(ctx context.Context, id, digest string) (HostedProjectionResponse, error) {
		return service.RefreshProjectionReadOnly(ctx, id, peer, digest)
	}
	return startHostedBudgetProxy(
		t,
		proxy,
		HostedProxyOptions{},
		&sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}},
		executorToolListCache,
	)
}

func savedCatalogRegistry(
	t *testing.T,
	e *CallExecutor,
	source tools.SourceRef,
) (*tools.MCPProvider, *tools.RuntimeRegistry) {
	t.Helper()
	provider, err := tools.NewMCPProvider(
		tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
			return []tools.SourceRef{source}, nil
		}),
		e, nil, tools.WithMCPBackgroundDiscovery(nil, nil),
	)
	if err != nil {
		t.Fatal(err)
	}
	e.WatchCredentials(provider)
	inputs := tools.DefaultPolicyInputs()
	inputs.ExternalDefault = tools.ExternalDefaultEnabled
	inputs.SystemPermissionMode = tools.PermissionModeApproveAll
	registry, err := tools.NewRegistry(
		tools.WithProviders(provider),
		tools.WithPolicyInputs(inputs, tools.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return provider, registry
}

func testSavedCatalogCredentialRace(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	home := t.TempDir()
	c := openTestSavedCatalogs(t, home, &logs)
	generations := mcpauth.NewMutationGeneration()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	e := newTestMCPExecutor(
		t,
		config.MCPServer{Name: "fixture", URL: server.URL, Transport: config.MCPServerTransportHTTP},
		WithSavedCatalogs(c),
		WithAuthMutationGeneration(generations),
	)
	source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture"}
	binding := savedListingBinding(t, e, source)
	c.save(binding, "2025-06-18", savedTestTools("first account"))
	if !savedTestRead(c, binding) {
		t.Fatalf("cannot prepare account listing: %s", logs.String())
	}
	_, registry := savedCatalogRegistry(t, e, source)
	client := savedCatalogHostedClient(t, registry)
	first, err := client.ListTools(t.Context(), nil)
	if err != nil || len(first.Tools) != 1 || first.Tools[0].Name != "mcp__fixture__echo" {
		t.Fatalf("first account list = %v, %v", first, err)
	}
	// Keep the proxy bound while a second read of the same file waits for its credential lock.
	decoded, resume := make(chan struct{}), make(chan struct{})
	c.decode = func(data []byte, binding catalogBinding) (*savedCatalog, string) {
		entry, reason := decodeCatalog(data, binding)
		close(decoded)
		<-resume
		return entry, reason
	}
	result := make(chan bool, 1)
	go func() {
		result <- e.RestoreCatalog(t.Context(), source, func(tools.MCPToolListing, time.Time, [sha256.Size]byte) bool {
			return true
		})
	}()
	select {
	case <-decoded:
	case <-result:
		t.Fatal("the catalog read did not reach credential verification")
	}
	changed, err := generations.CommitAndAdvanceIfCurrent(binding.identity.Target, 0, func() error {
		if _, err := os.Stat(c.path(binding.identity)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("credential committed before file removal")
		}
		return nil
	})
	close(resume)
	if <-result || !changed || err != nil {
		t.Fatalf("credential race published stale data or failed: %v", err)
	}
	next, err := client.ListTools(t.Context(), nil)
	if err != nil || len(next.Tools) != 0 {
		t.Fatalf("the next hosted list retained the first account: %v, %v", next, err)
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	c = openTestSavedCatalogs(t, home, &logs)
	if savedTestRead(c, binding) {
		t.Fatal("restarted with a previous account listing")
	}
}

func testSavedCatalogStdioRestart(t *testing.T) {
	t.Parallel()
	f := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
	home := t.TempDir()
	var logs bytes.Buffer
	open := func(pool *StdioSessionPool) (*SavedCatalogs, *tools.MCPProvider, *tools.RuntimeRegistry) {
		t.Helper()
		c := openTestSavedCatalogs(t, home, &logs)
		e := newTestMCPExecutor(t, f.server, WithStdioSessionPool(pool), WithSecretLookup(stdioPoolSecretLookup),
			WithAuthMutationGeneration(mcpauth.NewMutationGeneration()), WithSavedCatalogs(c))
		provider, registry := savedCatalogRegistry(t, e, f.source())
		return c, provider, registry
	}
	list := func(provider *tools.MCPProvider) {
		t.Helper()
		list, err := provider.List(t.Context(), tools.Scope{})
		if err != nil || len(list) != 1 || list[0].ID != "mcp__pooled__echo" || f.launches() != 1 {
			t.Fatalf("list = %v, err = %v, starts = %d, logs = %s", list, err, f.launches(), logs.String())
		}
	}
	cache, provider, _ := open(f.pool)
	list(provider)
	if err := f.pool.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := cache.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	pool, err := NewStdioSessionPool(StdioPoolConfig{Root: f.root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	_, provider, registry := open(pool)
	scope := tools.Scope{SessionID: "sess-1"}
	if !registry.RestoreHostedCatalog(t.Context(), scope) {
		t.Fatalf("boot did not restore the listing: %s", logs.String())
	}
	hosted, _ := registry.HostedProjectionContext(t.Context())
	views, err := registry.BootstrapSessionProjection(hosted, scope)
	if err != nil || len(views) != 1 || views[0].Descriptor.ID != "mcp__pooled__echo" || f.launches() != 1 {
		t.Fatalf("bootstrap = %v, err = %v, starts = %d", views, err, f.launches())
	}
	list(provider)
	_, err = registry.Call(t.Context(), scope, tools.CallRequest{
		ToolID: "mcp__pooled__echo", Input: json.RawMessage(`{"message":"hello"}`),
	})
	if err != nil || f.launches() != 2 {
		t.Fatalf("first call = %v, starts = %d", err, f.launches())
	}
}

func testSavedCatalogDescriptions(t *testing.T) {
	t.Parallel()
	const path = "element_token: AX action path"
	const role = "instead of carrying a token: role (button, textfield, link, checkbox)"
	upstream := newFakeSDKServerWithSchemas(nil,
		json.RawMessage(`{"type":"object","description":"`+role+`"}`), nil, path, "", nil)
	const schema = `{"type":"object","properties":{"fal_request_id":{"type":"string"},"hf_transformers":{"type":"string"}}}`
	upstream.AddTool(&sdk.Tool{Name: "exa_findsimilar", Description: role, InputSchema: json.RawMessage(schema)},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{}, nil
		})
	server := newTestMCPHTTPServer(upstream)
	t.Cleanup(server.Close)
	var logs bytes.Buffer
	home := t.TempDir()
	source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture"}
	open := func() (*SavedCatalogs, *CallExecutor) {
		t.Helper()
		cache := openTestSavedCatalogs(t, home, &logs)
		executor := newTestMCPExecutor(t,
			config.MCPServer{Name: "fixture", URL: server.URL, Transport: config.MCPServerTransportHTTP},
			WithSavedCatalogs(cache), WithAuthMutationGeneration(mcpauth.NewMutationGeneration()))
		return cache, executor
	}
	cache, executor := open()
	list, err := executor.ListTools(t.Context(), source)
	if err != nil || len(list) != 2 || list[0].Description != path || list[1].Description != role ||
		!bytes.Contains(list[0].InputSchema, []byte(role)) || list[1].RawName != "exa_findsimilar" ||
		!bytes.Contains(list[1].InputSchema, []byte("fal_request_id")) ||
		!bytes.Contains(list[1].InputSchema, []byte("hf_transformers")) {
		t.Fatalf("live list = %+v, %v", list, err)
	}
	server.Close()
	if err := cache.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, restarted := open()
	_, registry := savedCatalogRegistry(t, restarted, source)
	if !registry.RestoreHostedCatalog(t.Context(), tools.Scope{SessionID: "sess-budget"}) {
		t.Fatalf("no saved list after a clean restart: %s", logs.String())
	}
	client := savedCatalogHostedClient(t, registry)
	restored, err := client.ListTools(t.Context(), nil)
	if err != nil || len(restored.Tools) != 2 {
		t.Fatalf("hosted list = %+v, %v", restored, err)
	}
	want := map[string]string{"mcp__fixture__echo": path, "mcp__fixture__exa_findsimilar": role}
	for _, tool := range restored.Tools {
		if want[tool.Name] == "" || !strings.Contains(tool.Description, want[tool.Name]) ||
			strings.Contains(tool.Description, redact.Marker) {
			t.Fatalf("hosted description for %q = %q", tool.Name, tool.Description)
		}
		delete(want, tool.Name)
	}
	if logs.Len() != 0 {
		t.Fatalf("safe catalog produced warnings: %s", logs.String())
	}
}

func testSavedCatalogMetadata(t *testing.T) {
	const registered = "fixtureword"
	const segmented = "SG.firsttestpart.secondtestpart"
	t.Cleanup(redact.RegisterRequiredSecret(registered))
	t.Cleanup(redact.RegisterRequiredSecret(segmented))
	for _, tc := range []struct{ name, value, rule string }{
		{"Should protect a registered word", registered, "registered_secret"},
		{"Should protect all segments of a registered key", segmented, "registered_secret"},
		{"Should protect an API key", "sk-proj-1234567890sample", "provider_token"},
		{"Should protect a GitHub token", "ghp_0123456789sample", "provider_token"},
		{"Should protect a bearer token", "Bearer shortfixture", "credential"},
		{"Should protect a JWT", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.fixture", "jwt"},
		{"Should protect a private key", "-----BEGIN PRIVATE KEY-----\nZml4dHVyZQ==\n-----END PRIVATE KEY-----", "private_key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			cache := openTestSavedCatalogs(t, t.TempDir(), &logs)
			binding := savedTestBinding()
			raw := savedTestTools("example token: " + tc.value)
			raw[0].Annotations = &sdk.ToolAnnotations{Title: tc.value}
			schema := map[string]string{"type": "object", "description": tc.value}
			raw[0].InputSchema, raw[0].OutputSchema = schema, schema
			source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture"}
			resolved := &ResolvedServer{Server: config.MCPServer{Name: "fixture"}}
			executor := newTestMCPExecutor(t, resolved.Server)
			for range 2 {
				list, err := executor.normalizeToolListing("fixture", source, resolved, protocolVersionModern, raw)
				if err != nil || len(list.Descriptors) != 1 {
					t.Fatalf("normalized list size = %d, %v", len(list.Descriptors), err)
				}
				d := list.Descriptors[0]
				if !strings.HasPrefix(d.Description, "example token: ") ||
					!strings.HasSuffix(d.Description, redact.Marker) ||
					d.Title != redact.Marker && d.Title != "Bearer "+redact.Marker {
					t.Fatal("a live or cached descriptor exposed a credential")
				}
				requireSecretAbsentFromJSON(t, "descriptor", d, tc.value)
				for _, encoded := range []json.RawMessage{d.InputSchema, d.OutputSchema} {
					if !bytes.Contains(encoded, []byte(redact.Marker)) {
						t.Fatal("a schema retained the credential")
					}
				}
				cache.save(binding, "v1", raw)
			}
			files, err := os.ReadDir(cache.dir)
			if err != nil || len(files) != 0 {
				t.Fatalf("unsafe catalog produced files: %v, %v", files, err)
			}
			var warning map[string]string
			if err := json.Unmarshal(logs.Bytes(), &warning); err != nil {
				t.Fatalf("expected one warning: %v", err)
			}
			if warning["msg"] != "mcp_catalog.cache_ignored" || warning["server"] != "fixture" ||
				warning["reason"] != "secret" || warning["rule"] != tc.rule || len(warning) != 6 ||
				strings.Contains(logs.String(), "example token") || strings.Contains(logs.String(), tc.value) {
				t.Fatal("expected only the server and rule in the catalog warning")
			}
		})
	}
}

func testSavedCatalogWarnings(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	cache := openTestSavedCatalogs(t, t.TempDir(), &logs)
	binding := savedTestBinding()
	const value = "catalog-warning-fixture-value"
	raw := savedTestTools(value)
	cache.save(binding, "v1", raw)
	redact.RegisterRequiredSecret(value)()
	for range 2 {
		if savedTestRead(cache, binding) {
			t.Fatal("a held secret reached the reader")
		}
	}
	cache.CredentialsLoaded()
	if strings.Count(logs.String(), "mcp_catalog.cache_ignored") != 1 {
		t.Fatal("repeated reads or the sweep repeated the same warning")
	}
	first := savedTestTools("Bearer sample")[0]
	second := savedTestTools("ghp_0123456789sample")[0]
	lookup := savedTestTools("safe")[0]
	lookup.Name = "lookup"
	cache.save(binding, "v1", []*sdk.Tool{first, second, lookup})
	reordered := []*sdk.Tool{lookup, second, first}
	cache.save(binding, "v1", reordered)
	cache.save(binding, "v1", []*sdk.Tool{second, first, lookup})
	if reordered[0] != lookup || reordered[1] != second || reordered[2] != first ||
		strings.Count(logs.String(), "mcp_catalog.cache_ignored") != 2 {
		t.Fatal("reordering tools changed the input or repeated the refusal")
	}
	cache.save(binding, "v1", savedTestTools("Bearer different"))
	other := binding
	other.identity.Workspace = "other"
	cache.save(other, "v1", savedTestTools("Bearer different"))
	cache.save(binding, "v1", savedTestTools("safe"))
	cache.save(binding, "v1", savedTestTools("Bearer different"))
	if strings.Count(logs.String(), "mcp_catalog.cache_ignored") != 5 ||
		strings.Contains(logs.String(), value) || strings.Contains(logs.String(), "different") {
		t.Fatal("a changed list, binding or successful save did not reset the warning")
	}
	const hidden = "catalog-hidden-server"
	other.identity.Server = hidden
	redact.RegisterRequiredSecret(hidden)()
	cache.save(other, "v1", savedTestTools("safe"))
	if strings.Contains(logs.String(), hidden) || !strings.Contains(logs.String(), `"server":"[REDACTED]"`) {
		t.Fatal("the warning did not protect a transient server credential")
	}
}
