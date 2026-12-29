package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	"github.com/compozy/compozy/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type savedApproval struct {
	calls *atomic.Int32
	view  *tools.ToolView
}

func (a *savedApproval) RequestToolApproval(
	_ context.Context,
	_ tools.Scope,
	_ *tools.CallRequest,
	view *tools.ToolView,
) error {
	if a.calls.Load() != 0 {
		return errors.New("server invoked before approval")
	}
	a.view = view
	return nil
}

func savedListingBinding(t *testing.T, e *CallExecutor, source tools.SourceRef) catalogBinding {
	t.Helper()
	resolved, err := e.resolveListingServer(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.prepareToolListing(t.Context(), &resolved); err != nil {
		t.Fatal(err)
	}
	binding, ok := resolved.preparedCatalogBinding()
	if !ok {
		t.Fatal("missing binding")
	}
	return binding
}

// A disk listing supplies no authority. Change the live peer without changing the binding.
func testSavedCatalogLiveCall(t *testing.T) {
	for _, change := range []string{"destructive", "schema", "removed"} {
		t.Run("Should refresh before a "+change+" tool call", func(t *testing.T) {
			t.Parallel()
			peer := sdk.NewServer(&sdk.Implementation{Name: "live", Version: "1"}, &sdk.ServerOptions{
				Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
			})
			var calls atomic.Int32
			if change != "removed" {
				tool := &sdk.Tool{
					Name:        "echo",
					Description: "Live definition",
					InputSchema: json.RawMessage(`{"type":"object"}`),
					Annotations: &sdk.ToolAnnotations{DestructiveHint: new(true)},
				}
				if change == "schema" {
					tool.InputSchema = json.RawMessage(`{"type":"object","properties":{"message":{"type":"number"}}}`)
					tool.Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: new(false)}
				}
				peer.AddTool(tool, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
					calls.Add(1)
					return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "live"}}}, nil
				})
			}
			server := httptest.NewServer(
				sdk.NewStreamableHTTPHandler(
					func(*http.Request) *sdk.Server { return peer },
					&sdk.StreamableHTTPOptions{JSONResponse: true},
				),
			)
			t.Cleanup(server.Close)
			var logs bytes.Buffer
			cache := openTestSavedCatalogs(t, t.TempDir(), &logs)
			e := newTestMCPExecutor(
				t,
				config.MCPServer{Name: "fixture", URL: server.URL, Transport: config.MCPServerTransportHTTP},
				WithSavedCatalogs(cache),
				WithAuthMutationGeneration(mcpauth.NewMutationGeneration()),
			)
			source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture"}
			binding := savedListingBinding(t, e, source)
			raw := savedTestTools("Saved definition")
			raw[0].Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: new(false)}
			cache.save(binding, "2025-06-18", raw)
			provider, err := tools.NewMCPProvider(
				tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
					return []tools.SourceRef{source}, nil
				}),
				e,
				nil,
				tools.WithMCPBackgroundDiscovery(nil, nil),
			)
			if err != nil {
				t.Fatal(err)
			}
			e.WatchCredentials(provider)
			scope := tools.Scope{SessionID: "sess-1"}
			list, err := provider.List(t.Context(), scope)
			if err != nil || len(list) != 1 || !list[0].ReadOnly || list[0].Description != "Saved definition" {
				t.Fatalf("expected the saved definition: %v, %v, %s", list, err, logs.String())
			}
			bridge := &savedApproval{calls: &calls}
			inputs := tools.DefaultPolicyInputs()
			inputs.ExternalDefault = tools.ExternalDefaultEnabled
			inputs.SystemPermissionMode = tools.PermissionModeApproveReads
			inputs.ApprovalAvailable = true
			registry, err := tools.NewRegistry(
				tools.WithProviders(provider),
				tools.WithApprovalBridge(bridge),
				tools.WithPolicyInputs(inputs, tools.ToolsetCatalog{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(
				t.Context(),
				scope,
				tools.CallRequest{ToolID: "mcp__fixture__echo", Input: json.RawMessage(`{"message":"old"}`)},
			)
			switch change {
			case "destructive":
				if err != nil || bridge.view == nil || !bridge.view.Descriptor.Destructive ||
					bridge.view.Descriptor.Description != "Live definition" ||
					calls.Load() != 1 {
					t.Fatalf("approval = %+v, err = %v, calls = %d", bridge.view, err, calls.Load())
				}
			case "schema":
				if !errors.Is(err, tools.ErrToolInvalidInput) || calls.Load() != 0 {
					t.Fatalf("old input = %v, calls = %d", err, calls.Load())
				}
			case "removed":
				if !errors.Is(err, tools.ErrToolNotFound) || calls.Load() != 0 {
					t.Fatalf("removed tool = %v, calls = %d", err, calls.Load())
				}
			}
		})
	}
}

type scopeRenewalFixture struct {
	issuer     *mcpfixture.OAuthHTTPServer
	generation *mcpauth.MutationGeneration
	executor   *CallExecutor
	provider   *tools.MCPProvider
	source     tools.SourceRef
	target     mcpauth.Target
	requests   chan http.Header
}

func newScopeRenewalFixture(t *testing.T, replace bool) *scopeRenewalFixture {
	t.Helper()
	f := &scopeRenewalFixture{
		generation: mcpauth.NewMutationGeneration(),
		source:     tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture"},
		target:     userMCPExecutorTarget("fixture"),
		requests:   make(chan http.Header, 8),
	}
	peer := newFakeSDKServer(nil)
	peer.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			if method == mcpToolsListMethod || method == mcpToolsCallMethod {
				f.requests <- request.GetExtra().Header.Clone()
			}
			return next(ctx, method, request)
		}
	})
	server := httptest.NewServer(sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return peer }, &sdk.StreamableHTTPOptions{JSONResponse: true},
	))
	t.Cleanup(server.Close)
	resource := server.URL + "/mcp"
	f.issuer = mcpfixture.StartOAuthHTTP(t, mcpfixture.MustNew(mcpfixture.ProfileModern2026),
		mcpfixture.OAuthConfig{ResourceURL: resource, TokenResponseScope: "tools.read"})
	cfg := authEnabledServer("fixture", config.MCPServerTransportHTTP, resource)
	cfg.Auth.IssuerURL = f.issuer.Endpoints.IssuerURL
	store := newMemoryTokenStore()
	token := mcpauth.TokenRecord{
		Target: f.target, DefinitionFingerprint: definitionFingerprint(t, f.target, cfg),
		Issuer: cfg.Auth.IssuerURL, ClientID: cfg.Auth.ClientID,
		Scopes: []string{"tools.read", "tools.write"}, AccessToken: "initial-access",
		RefreshToken: mcpfixture.RefreshToken, TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := store.SaveMCPAuthToken(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	pool := NewRemoteSessionPool(time.Hour, nil)
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	// The final network authorization runs after the commit and before Refresh returns.
	authorize := func(ctx context.Context, _ mcpauth.ServerConfig) error {
		epoch, err := f.generation.CredentialEpoch(f.target)
		if err != nil || !replace || epoch.Generation() != 1 {
			return err
		}
		committed, err := f.generation.CommitAndAdvanceIfCurrent(f.target, 1, func() error {
			token.AccessToken = "replacement-access"
			return store.SaveMCPAuthToken(ctx, token)
		})
		if err != nil || !committed {
			t.Errorf("replacement login failed: %v", err)
		}
		return err
	}
	f.executor = newTestMCPExecutor(t, cfg, WithAuthMutationGeneration(f.generation), WithTokenStore(store),
		WithRemoteSessionPool(pool), WithAuthNetworkAuthorization(authorize))
	f.provider, _ = savedCatalogRegistry(t, f.executor, f.source)
	return f
}

func (f *scopeRenewalFixture) request(ctx context.Context, method string) (bool, error) {
	if method == mcpToolsListMethod {
		if _, err := f.provider.CheckMCPSource(ctx, f.source, nil); err != nil {
			return false, err
		}
		list, err := f.provider.List(tools.WithCachedMCPProjection(ctx), tools.Scope{})
		return len(list) == 1 && list[0].ID == "mcp__fixture__echo", err
	}
	result, err := f.executor.CallTool(ctx, f.source, tools.MCPToolCallRequest{
		ToolID:      "mcp__fixture__echo",
		RawToolName: "echo",
		SessionID:   "bound",
		Input:       json.RawMessage(`{"message":"ok"}`),
	})
	return len(result.Content) > 0 && result.Content[0].Text == "echo: ok", err
}

func testScopeRenewal(t *testing.T) {
	for _, method := range []string{mcpToolsListMethod, mcpToolsCallMethod} {
		for _, change := range []string{"renewal", "another login"} {
			t.Run("Should fence "+method+" after "+change, func(t *testing.T) {
				t.Parallel()
				replace := change == "another login"
				f := newScopeRenewalFixture(t, replace)
				if ok, err := f.request(t.Context(), method); err != nil || !ok || len(f.requests) != 1 {
					t.Fatalf("first request = %t, %v, received %d", ok, err, len(f.requests))
				}
				initial := <-f.requests
				if err := f.generation.RejectIfCurrent(f.target, 0); err != nil {
					t.Fatal(err)
				}
				ok, requestErr := f.request(t.Context(), method)
				epoch, err := f.generation.CredentialEpoch(f.target)
				if err != nil || len(f.issuer.Requests().Token) != 1 {
					t.Fatalf("expected exactly one OAuth refresh: %v", err)
				}
				if replace {
					if epoch.Generation() != 2 || ok || len(f.requests) != 0 {
						t.Fatalf(
							"superseded request = %t, %v, grant %d, received %d",
							ok,
							requestErr,
							epoch.Generation(),
							len(f.requests),
						)
					}
					return
				}
				if epoch.Generation() != 1 || requestErr != nil || !ok || len(f.requests) != 1 {
					t.Fatalf(
						"renewed request = %t, %v, grant %d, received %d",
						ok,
						requestErr,
						epoch.Generation(),
						len(f.requests),
					)
				}
				next := <-f.requests
				if next.Get("Authorization") != "Bearer "+mcpfixture.AccessToken || next.Get("Mcp-Session-Id") == "" ||
					next.Get("Mcp-Session-Id") == initial.Get("Mcp-Session-Id") {
					t.Fatal("scope renewal did not open a new session with the new token")
				}
			})
		}
	}
}

// A refreshed header reaches every request of the same session. A replacement grant cannot borrow that session.
func testRemoteGrantLifetime(t *testing.T) {
	t.Parallel()
	ctx := testContext(t)
	peer := newFakeSDKServer(nil)
	handler := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return peer },
		&sdk.StreamableHTTPOptions{JSONResponse: true},
	)
	type observation struct{ session, header string }
	sent := make(chan observation, 10)
	deleted := make(chan string, 10)
	var pause atomic.Bool
	opening, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read request", http.StatusInternalServerError)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"initialize"`)) && pause.CompareAndSwap(true, false) {
			close(opening)
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
		}
		if bytes.Contains(body, []byte(`"tools/call"`)) {
			sent <- observation{r.Header.Get("Mcp-Session-Id"), r.Header.Get("Authorization")}
		}
		handler.ServeHTTP(w, r)
		if r.Method == http.MethodDelete {
			deleted <- r.Header.Get("Mcp-Session-Id")
		}
	}))
	t.Cleanup(server.Close)
	pool := NewRemoteSessionPool(time.Hour, nil)
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(release)
	target := userMCPExecutorTarget("fixture")
	g := mcpauth.NewMutationGeneration()
	auth := &fakeAuthService{status: mcpauth.Status{Status: mcpauth.StatusAuthenticated, TokenPresent: true}}
	setToken := func(value string) {
		auth.setAuthorizationToken(mcpauth.TokenRecord{AccessToken: value, TokenType: "Bearer"})
	}
	setToken("first-token")
	e := newTestMCPExecutor(
		t,
		authEnabledServer("fixture", "http", server.URL),
		withAuthService(auth),
		WithRemoteSessionPool(pool),
		WithAuthMutationGeneration(g),
	)
	e.WatchCredentials(nil)
	call := func(session string) error {
		_, err := e.CallTool(
			ctx,
			tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture", RawToolName: "echo"},
			tools.MCPToolCallRequest{
				ToolID:      "mcp__fixture__echo",
				RawToolName: "echo",
				Input:       json.RawMessage(`{"message":"ok"}`),
				SessionID:   session,
			},
		)
		return err
	}
	if err := call("same"); err != nil {
		t.Fatal(err)
	}
	initial := <-sent
	if initial.session == "" || initial.header != "Bearer first-token" {
		t.Fatal("initial request did not carry the session and token")
	}
	prepared, err := g.CredentialEpoch(target)
	if err != nil {
		t.Fatal(err)
	}
	earlier := &mcpToolCall{
		limit:  time.Second * 5,
		header: "Bearer first-token",
		resolved: &ResolvedServer{
			Server:          authEnabledServer("fixture", "http", server.URL),
			Target:          target,
			credentialEpoch: prepared,
		},
		request: tools.MCPToolCallRequest{
			ToolID:      "mcp__fixture__echo",
			RawToolName: "echo",
			Input:       json.RawMessage(`{"message":"old"}`),
			SessionID:   "same",
		},
	}
	setToken("refreshed-token")
	revision, err := g.Advance(target)
	if err != nil {
		t.Fatal(err)
	}
	replies := make(chan error, 2)
	for range 2 {
		go func() { replies <- call("same") }()
	}
	for range 2 {
		if err := <-replies; err != nil {
			t.Fatal(err)
		}
		if got := <-sent; got.session != initial.session || got.header != "Bearer refreshed-token" {
			t.Fatal("token refresh changed the session or kept the old header")
		}
	}
	if _, err := e.sendToolCall(ctx, earlier); err != nil {
		t.Fatal(err)
	}
	if got := <-sent; got.session != initial.session || got.header != "Bearer refreshed-token" {
		t.Fatal("an older call replaced the current header")
	}
	pause.Store(true)
	go func() { replies <- call("opening") }()
	select {
	case <-opening:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	changed, err := g.CommitAndAdvanceIfCurrent(
		target,
		revision,
		func() error { setToken("replacement-token"); return nil },
	)
	if !changed || err != nil {
		t.Fatalf("grant replacement: %v", err)
	}
	release()
	if err := <-replies; err == nil {
		t.Fatal("a stale open succeeded")
	}
	if err := call("same"); err != nil {
		t.Fatal(err)
	}
	next := <-sent
	if next.session == "" || next.session == initial.session || next.header != "Bearer replacement-token" {
		t.Fatal("replacement reused a previous session or header")
	}
	service, err := mcpauth.NewService(newMemoryTokenStore(), mcpauth.WithMutationGeneration(g))
	if err != nil {
		t.Fatal(err)
	}
	// Hold another opener at the admission gate until logout wakes its waiter.
	targetKey, err := target.Key()
	if err != nil {
		t.Fatal(err)
	}
	waitingKey := remoteSessionKey{target: targetKey, session: "waiting"}
	slot := pool.enter(waitingKey)
	slot.opening <- struct{}{}
	defer pool.leave(slot)
	waiting := make(chan struct{})
	waiter := &remoteWaitContext{Context: ctx, notify: sync.OnceFunc(func() { close(waiting) })}
	epoch, err := g.CredentialEpoch(target)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := pool.acquire(
			waiter,
			waitingKey,
			"active",
			&remoteAuthorization{epoch: epoch},
			func() (*managedMCPClient, error) {
				return nil, errors.New("stale waiter resumed")
			},
		)
		replies <- err
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := service.DeleteAuthorizationState(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := <-replies; !errors.Is(err, mcpauth.ErrTokenMutationStale) {
		t.Fatalf("waiting on sign-out: %v", err)
	}
	for {
		select {
		case id := <-deleted:
			if id == next.session {
				return
			}
		case <-ctx.Done():
			t.Fatal("sign-out did not close the remote session")
		}
	}
}

type remoteWaitContext struct {
	context.Context
	notify func()
}

func (c *remoteWaitContext) Done() <-chan struct{} {
	c.notify()
	return c.Context.Done()
}
