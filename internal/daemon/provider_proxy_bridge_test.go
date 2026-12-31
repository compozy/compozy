package daemon

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/agybridge"
	"github.com/compozy/compozy/internal/testutil"
)

const (
	ut038ClientKey         = "sk-real-client-key-ut038-never-expose"
	ut038PathModels        = "/v1/models"
	ut038PathMessages      = "/v1/messages"
	ut038PathResponses     = "/v1/responses"
	ut038HeaderXAPIKey     = "X-Api-Key"
	ut038HeaderAuth        = "Authorization"
	ut038HeaderContentType = "Content-Type"
	ut038HeaderContentEnc  = "Content-Encoding"
	ut038HeaderAcceptEnc   = "Accept-Encoding"
	ut038HeaderSession     = "X-Session-Affinity"
	ut038ContentTypeJSON   = "application/json"
	ut038EncodingGzip      = "gzip"
	ut038EncodingIdentity  = "identity"
	ut038PassthroughAnswer = `{"ok":true}`
	ut038ModelsPayload     = `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"},{"id":"gpt-5.4","owned_by":"openai"}]}`
)

type bridgeTestHarness struct {
	t          *testing.T
	upstream   *httptest.Server
	clientKey  string
	svc        *providerproxy.Service
	bridge     *agybridge.Bridge
	source     acp.ProviderRouteSource
	directHits atomic.Int32
}

func writeTestString(t *testing.T, w io.Writer, text string) {
	t.Helper()
	if _, err := io.WriteString(w, text); err != nil {
		t.Errorf("write test response: %v", err)
	}
}

func writeTestBytes(t *testing.T, w io.Writer, data []byte) {
	t.Helper()
	if _, err := w.Write(data); err != nil {
		t.Errorf("write test bytes: %v", err)
	}
}

func closeTestBody(t *testing.T, resp *http.Response) {
	t.Helper()
	if err := resp.Body.Close(); err != nil {
		t.Errorf("close response body: %v", err)
	}
}

func gzipTestPayload(t *testing.T, plain string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := io.WriteString(gz, plain); err != nil {
		t.Fatalf("gzip write error = %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close error = %v", err)
	}
	return buf.Bytes()
}

func writeUT038Models(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	w.Header().Set("X-CPA-VERSION", "8.1.36")
	w.Header().Set(ut038HeaderContentType, ut038ContentTypeJSON)
	writeTestString(t, w, ut038ModelsPayload)
}

func newBridgeTestHarness(
	t *testing.T,
	handler http.HandlerFunc,
) *bridgeTestHarness {
	t.Helper()
	h := &bridgeTestHarness{
		t:         t,
		clientKey: ut038ClientKey,
	}
	h.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.directHits.Add(1)
		if r.URL.Path == ut038PathModels &&
			r.Header.Get(ut038HeaderAuth) == "Bearer "+ut038ClientKey &&
			handler == nil {
			writeUT038Models(t, w)
			return
		}
		if handler != nil {
			handler(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(h.upstream.Close)

	cfg := compozyconfig.DefaultProviderProxyConfig()
	h.svc = providerproxy.New(providerproxy.Options{
		Config: cfg,
		Save:   func(context.Context, compozyconfig.ProviderProxyConfig, map[string]string) error { return nil },
	})
	if _, err := h.svc.Connect(testutil.Context(t), providerproxy.ConnectRequest{
		BaseURL:   h.upstream.URL,
		ClientKey: ut038ClientKey,
		Providers: map[string]string{
			providerproxy.ProviderClaude: providerproxy.RouteAutomatic,
			providerproxy.ProviderCodex:  providerproxy.RouteAutomatic,
		},
	}); err != nil {
		t.Fatalf("proxy.Connect() error = %v", err)
	}
	h.bridge = agybridge.New(agybridge.Options{Logger: discardLogger()})
	t.Cleanup(func() {
		if err := h.bridge.Close(context.Background()); err != nil {
			t.Errorf("bridge.Close() error = %v", err)
		}
	})
	h.source = daemonProviderRouteSource(h.svc, h.bridge)
	return h
}

func bindRouteForTest(
	t *testing.T,
	source acp.ProviderRouteSource,
	providerID string,
) (acp.ProviderRoute, acp.PreparedProviderRoute) {
	t.Helper()
	route, err := source.Route(testutil.Context(t), providerID)
	if err != nil {
		t.Fatalf("Route(%q) error = %v", providerID, err)
	}
	boundRoute, ok := route.(acp.BoundProviderRoute)
	if !ok {
		t.Fatalf("Route(%q) type = %T, want acp.BoundProviderRoute", providerID, route)
	}
	prepared, err := boundRoute.Bind(testutil.Context(t))
	if err != nil {
		t.Fatalf("Bind(%q) error = %v", providerID, err)
	}
	if prepared.Release != nil {
		t.Cleanup(prepared.Release)
	}
	return route, prepared
}

// Invariant: Claude Code and Codex routes bind per-process local bridge tokens, replace credentials
// without exposing the client key, preserve wire fidelity and streaming, enforce allowlists and
// revocation, fail closed on redirects/outages, and preserve origin-only route identity.
// Owner: daemon provider proxy adapter and shared loopback bridge (UT-038).
func TestProviderProxyLocalBridgeClaudeAndCodex(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should replace credentials and preserve body query encoding and session headers for Claude and Codex [UT-038]",
		func(t *testing.T) {
			t.Parallel()
			assertBridgeClaudeAndCodexPassthrough(t)
		},
	)

	t.Run(
		"Should stream responses before upstream completes and preserve 429 Retry-After [UT-038]",
		func(t *testing.T) {
			t.Parallel()
			assertBridgeStreamingAndRateLimit(t)
		},
	)

	t.Run(
		"Should refuse wrong-family revoked missing disallowed redirect and stopped proxy [UT-038]",
		func(t *testing.T) {
			t.Parallel()
			assertBridgeRefusalsAndOutage(t)
		},
	)

	t.Run(
		"Should keep stable route identity across bridge restarts and never leak client key [UT-038]",
		func(t *testing.T) {
			t.Parallel()
			assertBridgeRestartIdentityAndPrivacy(t)
		},
	)

	t.Run("Should fail closed when bridge is unavailable [UT-038]", func(t *testing.T) {
		t.Parallel()
		h := newBridgeTestHarness(t, nil)
		sourceWithoutBridge := daemonProviderRouteSource(h.svc, nil)
		_, err := sourceWithoutBridge.Route(testutil.Context(t), providerproxy.ProviderClaude)
		if !errors.Is(err, agybridge.ErrRouteUnavailable) {
			t.Fatalf("Route(nil bridge) error = %v, want ErrRouteUnavailable", err)
		}
	})
}

type capturedUpstreamReq struct {
	path            string
	rawQuery        string
	xAPIKey         string
	authorization   string
	sessionHeader   string
	contentEncoding string
	acceptEncoding  string
	body            []byte
}

func assertBridgeClaudeAndCodexPassthrough(t *testing.T) {
	t.Helper()
	var (
		mu       sync.Mutex
		captured []capturedUpstreamReq
	)
	h := newBridgeTestHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ut038PathModels && r.Header.Get(ut038HeaderAuth) == "Bearer "+ut038ClientKey {
			writeUT038Models(t, w)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		mu.Lock()
		captured = append(captured, capturedUpstreamReq{
			path:            r.URL.Path,
			rawQuery:        r.URL.RawQuery,
			xAPIKey:         r.Header.Get(ut038HeaderXAPIKey),
			authorization:   r.Header.Get(ut038HeaderAuth),
			sessionHeader:   r.Header.Get(ut038HeaderSession),
			contentEncoding: r.Header.Get(ut038HeaderContentEnc),
			acceptEncoding:  r.Header.Get(ut038HeaderAcceptEnc),
			body:            body,
		})
		mu.Unlock()
		w.Header().Set(ut038HeaderContentType, ut038ContentTypeJSON)
		w.Header().Set(ut038HeaderContentEnc, ut038EncodingGzip)
		w.WriteHeader(http.StatusOK)
		writeTestBytes(t, w, gzipTestPayload(t, ut038PassthroughAnswer))
	})

	_, claudePrep := bindRouteForTest(t, h.source, providerproxy.ProviderClaude)
	_, codexPrep := bindRouteForTest(t, h.source, providerproxy.ProviderCodex)
	claudeToken, codexToken := assertBoundTargets(t, claudePrep, codexPrep)

	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	claudeBody := gzipTestPayload(t, `{"model":"claude-sonnet-5","messages":[{"role":"user","content":"hi"}]}`)
	sendBridgedPassthrough(
		t,
		client,
		claudePrep.Request.BaseUrl+ut038PathMessages+"?beta=true",
		claudeBody,
		map[string]string{
			ut038HeaderXAPIKey:    claudeToken,
			ut038HeaderAuth:       "Bearer placeholder-not-a-token",
			ut038HeaderSession:    "claude-sticky-1",
			ut038HeaderContentEnc: ut038EncodingGzip,
			ut038HeaderAcceptEnc:  ut038EncodingGzip,
		},
	)

	codexBody := []byte(`{"model":"gpt-5.4","input":"hi"}`)
	sendBridgedPassthrough(t, client, codexPrep.Request.BaseUrl+"/responses?store=false", codexBody, map[string]string{
		ut038HeaderAuth:      "Bearer " + codexToken,
		ut038HeaderSession:   "codex-sticky-2",
		ut038HeaderAcceptEnc: ut038EncodingGzip,
	})

	mu.Lock()
	defer mu.Unlock()
	if len(captured) != 2 {
		t.Fatalf("captured upstream requests = %d, want 2", len(captured))
	}
	if captured[0].path != ut038PathMessages || captured[0].rawQuery != "beta=true" ||
		captured[0].xAPIKey != ut038ClientKey || captured[0].authorization != "" ||
		captured[0].sessionHeader != "claude-sticky-1" ||
		captured[0].contentEncoding != ut038EncodingGzip || captured[0].acceptEncoding != ut038EncodingIdentity ||
		!bytes.Equal(captured[0].body, claudeBody) {
		t.Fatalf("unexpected upstream Claude request: %+v", captured[0])
	}
	if captured[1].path != ut038PathResponses || captured[1].rawQuery != "store=false" ||
		captured[1].authorization != "Bearer "+ut038ClientKey || captured[1].xAPIKey != "" ||
		captured[1].sessionHeader != "codex-sticky-2" ||
		captured[1].acceptEncoding != ut038EncodingIdentity || !bytes.Equal(captured[1].body, codexBody) {
		t.Fatalf("unexpected upstream Codex request: %+v", captured[1])
	}
}

func assertBoundTargets(
	t *testing.T,
	claudePrep acp.PreparedProviderRoute,
	codexPrep acp.PreparedProviderRoute,
) (string, string) {
	t.Helper()
	if claudePrep.Request.ProviderId != "main" || claudePrep.Request.ApiType != "anthropic" {
		t.Fatalf("unexpected Claude providers/set target: %+v", claudePrep.Request)
	}
	if codexPrep.Request.ProviderId != "openai" || codexPrep.Request.ApiType != "openai" ||
		!strings.HasSuffix(codexPrep.Request.BaseUrl, "/v1") {
		t.Fatalf("unexpected Codex providers/set target: %+v", codexPrep.Request)
	}
	claudeToken := claudePrep.Request.Headers[ut038HeaderXAPIKey]
	codexToken := strings.TrimPrefix(codexPrep.Request.Headers[ut038HeaderAuth], "Bearer ")
	if claudeToken == "" || codexToken == "" || claudeToken == ut038ClientKey || codexToken == ut038ClientKey {
		t.Fatal("bridge routes must issue distinct ephemeral tokens instead of the client key")
	}
	return claudeToken, codexToken
}

// sendBridgedPassthrough requires a decoded answer: the bridge asks for identity encoding and
// decodes gzip, because it cannot redact the client key in compressed bytes.
func sendBridgedPassthrough(
	t *testing.T,
	client *http.Client,
	targetURL string,
	payload []byte,
	headers map[string]string,
) {
	t.Helper()
	req, err := http.NewRequestWithContext(testutil.Context(t), http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s error = %v", targetURL, err)
	}
	body, readErr := io.ReadAll(resp.Body)
	closeTestBody(t, resp)
	if readErr != nil {
		t.Fatalf("read response %s error = %v", targetURL, readErr)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s status = %d, want 200", targetURL, resp.StatusCode)
	}
	if resp.Header.Get(ut038HeaderContentEnc) != "" || string(body) != ut038PassthroughAnswer {
		t.Fatalf("POST %s encoding=%q body=%q, want the decoded answer",
			targetURL, resp.Header.Get(ut038HeaderContentEnc), body)
	}
}

func assertBridgeStreamingAndRateLimit(t *testing.T) {
	t.Helper()
	releaseStream := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(releaseStream) })
	t.Cleanup(releaseOnce)

	h := newBridgeTestHarness(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case ut038PathModels:
			writeUT038Models(t, w)
		case ut038PathMessages:
			w.Header().Set(ut038HeaderContentType, "text/event-stream")
			w.WriteHeader(http.StatusOK)
			writeTestString(t, w, "data: first-chunk\n\n")
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			select {
			case <-releaseStream:
			case <-r.Context().Done():
				return
			}
			writeTestString(t, w, "data: second-chunk\n\n")
		case ut038PathResponses:
			w.Header().Set("Retry-After", "42")
			w.Header().Set(ut038HeaderContentType, ut038ContentTypeJSON)
			w.WriteHeader(http.StatusTooManyRequests)
			writeTestString(t, w, `{"error":{"type":"rate_limit_error"}}`)
		default:
			http.NotFound(w, r)
		}
	})

	_, claudePrep := bindRouteForTest(t, h.source, providerproxy.ProviderClaude)
	_, codexPrep := bindRouteForTest(t, h.source, providerproxy.ProviderCodex)

	assertStreamingFlushBeforeClose(t, claudePrep, releaseOnce)
	assertRateLimitRetryAfter(t, codexPrep)
}

func assertStreamingFlushBeforeClose(t *testing.T, claudePrep acp.PreparedProviderRoute, releaseOnce func()) {
	t.Helper()
	streamReq, err := http.NewRequestWithContext(
		testutil.Context(t),
		http.MethodPost,
		claudePrep.Request.BaseUrl+ut038PathMessages,
		strings.NewReader(`{"stream":true}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	streamReq.Header.Set(ut038HeaderXAPIKey, claudePrep.Request.Headers[ut038HeaderXAPIKey])
	streamResp, err := http.DefaultClient.Do(streamReq)
	if err != nil {
		t.Fatalf("streaming POST /v1/messages error = %v", err)
	}
	defer func() {
		if closeErr := streamResp.Body.Close(); closeErr != nil {
			t.Errorf("close response body: %v", closeErr)
		}
	}()
	if streamResp.StatusCode != http.StatusOK {
		t.Fatalf("streaming status = %d, want 200", streamResp.StatusCode)
	}
	firstChunk := make([]byte, len("data: first-chunk\n\n"))
	readDone := make(chan error, 1)
	go func() {
		_, readErr := io.ReadFull(streamResp.Body, firstChunk)
		readDone <- readErr
	}()
	select {
	case readErr := <-readDone:
		if readErr != nil || string(firstChunk) != "data: first-chunk\n\n" {
			t.Fatalf("first chunk = %q, err = %v", string(firstChunk), readErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("bridge buffered streaming response instead of flushing before upstream completed")
	}
	releaseOnce()
	rest, err := io.ReadAll(streamResp.Body)
	if err != nil || string(rest) != "data: second-chunk\n\n" {
		t.Fatalf("remaining stream = %q, err = %v", string(rest), err)
	}
}

func assertRateLimitRetryAfter(t *testing.T, codexPrep acp.PreparedProviderRoute) {
	t.Helper()
	rateReq, err := http.NewRequestWithContext(
		testutil.Context(t),
		http.MethodPost,
		codexPrep.Request.BaseUrl+"/responses",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	rateReq.Header.Set(ut038HeaderAuth, codexPrep.Request.Headers[ut038HeaderAuth])
	rateResp, err := http.DefaultClient.Do(rateReq)
	if err != nil {
		t.Fatalf("429 POST /v1/responses error = %v", err)
	}
	closeTestBody(t, rateResp)
	if rateResp.StatusCode != http.StatusTooManyRequests || rateResp.Header.Get("Retry-After") != "42" {
		t.Fatalf("rate-limit response = status=%d Retry-After=%q, want 429 / 42",
			rateResp.StatusCode, rateResp.Header.Get("Retry-After"))
	}
}

func assertBridgeRefusalsAndOutage(t *testing.T) {
	t.Helper()
	var redirectNext atomic.Bool
	h := newBridgeTestHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ut038PathModels && r.Header.Get(ut038HeaderAuth) == "Bearer "+ut038ClientKey {
			writeUT038Models(t, w)
			return
		}
		if redirectNext.Load() {
			w.Header().Set("Location", "https://evil.example/steal")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	_, claudePrep := bindRouteForTest(t, h.source, providerproxy.ProviderClaude)
	_, codexPrep := bindRouteForTest(t, h.source, providerproxy.ProviderCodex)
	claudeToken := claudePrep.Request.Headers[ut038HeaderXAPIKey]
	codexToken := strings.TrimPrefix(codexPrep.Request.Headers[ut038HeaderAuth], "Bearer ")
	bridgeURL := h.bridge.URL()

	doReq := func(method, path string, headers map[string]string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(testutil.Context(t), method, bridgeURL+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s error = %v", method, path, err)
		}
		closeTestBody(t, resp)
		return resp.StatusCode
	}

	assertStatus := func(label string, got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %d, want %d", label, got, want)
		}
	}

	// Wrong-family token, missing token, ambiguous tokens -> 401.
	assertStatus("Claude token on /v1/responses",
		doReq(http.MethodPost, ut038PathResponses, map[string]string{ut038HeaderXAPIKey: claudeToken}),
		http.StatusUnauthorized)
	assertStatus("Codex token on /v1/messages",
		doReq(http.MethodPost, ut038PathMessages, map[string]string{ut038HeaderAuth: "Bearer " + codexToken}),
		http.StatusUnauthorized)
	assertStatus("missing token",
		doReq(http.MethodGet, ut038PathModels, nil),
		http.StatusUnauthorized)
	assertStatus("ambiguous tokens",
		doReq(http.MethodGet, ut038PathModels, map[string]string{
			ut038HeaderXAPIKey: claudeToken,
			ut038HeaderAuth:    "Bearer " + codexToken,
		}),
		http.StatusUnauthorized)

	// Disallowed paths and methods -> 404.
	assertStatus("GET /v1/messages",
		doReq(http.MethodGet, ut038PathMessages, map[string]string{ut038HeaderXAPIKey: claudeToken}),
		http.StatusNotFound)
	assertStatus("POST /v1/chat/completions",
		doReq(http.MethodPost, "/v1/chat/completions", map[string]string{ut038HeaderAuth: "Bearer " + codexToken}),
		http.StatusNotFound)
	assertStatus("GET /v8/management/credentials",
		doReq(http.MethodGet, "/v8/management/credentials", map[string]string{ut038HeaderAuth: "Bearer " + codexToken}),
		http.StatusNotFound)

	// Upstream redirect -> 502, revoked token -> 401, stopped proxy -> 502 with 0 direct hits.
	redirectNext.Store(true)
	assertStatus("redirected /v1/messages",
		doReq(http.MethodPost, ut038PathMessages, map[string]string{ut038HeaderXAPIKey: claudeToken}),
		http.StatusBadGateway)
	redirectNext.Store(false)

	claudePrep.Release()
	assertStatus("revoked Claude token",
		doReq(http.MethodPost, ut038PathMessages, map[string]string{ut038HeaderXAPIKey: claudeToken}),
		http.StatusUnauthorized)

	h.upstream.Close()
	hitsBefore := h.directHits.Load()
	assertStatus("stopped upstream /v1/responses",
		doReq(http.MethodPost, ut038PathResponses, map[string]string{ut038HeaderAuth: "Bearer " + codexToken}),
		http.StatusBadGateway)
	if got := h.directHits.Load(); got != hitsBefore {
		t.Fatalf("upstream hits after stop = %d, want %d", got, hitsBefore)
	}
}

func assertBridgeRestartIdentityAndPrivacy(t *testing.T) {
	t.Helper()
	h := newBridgeTestHarness(t, nil)
	route1, prep1 := bindRouteForTest(t, h.source, providerproxy.ProviderCodex)
	url1 := prep1.Request.BaseUrl
	token1 := prep1.Request.Headers[ut038HeaderAuth]

	encoded, err := json.Marshal(route1)
	if err != nil {
		t.Fatalf("json.Marshal(route) error = %v", err)
	}
	if req := route1.SetRequest(); len(req.Headers) != 0 || req.BaseUrl != "" {
		t.Fatalf("bridgeProviderRoute.SetRequest() = %+v, want empty", req)
	}
	for surface, text := range map[string]string{
		"format_v":    fmt.Sprintf("%v", route1),
		"format_plus": fmt.Sprintf("%+v", route1),
		"json":        string(encoded),
	} {
		if strings.Contains(text, h.clientKey) {
			t.Fatalf("bridge route leaked client key in %s", surface)
		}
	}

	if err := h.bridge.Close(context.Background()); err != nil {
		t.Fatalf("bridge1.Close() error = %v", err)
	}
	bridge2 := agybridge.New(agybridge.Options{Logger: discardLogger()})
	t.Cleanup(func() {
		if closeErr := bridge2.Close(context.Background()); closeErr != nil {
			t.Errorf("bridge2.Close() error = %v", closeErr)
		}
	})
	source2 := daemonProviderRouteSource(h.svc, bridge2)
	route2, prep2 := bindRouteForTest(t, source2, providerproxy.ProviderCodex)

	if route2.Identity() != route1.Identity() {
		t.Fatalf("route identity changed across bridge restart: %q != %q", route2.Identity(), route1.Identity())
	}
	if prep2.Request.BaseUrl == url1 {
		t.Fatalf("bridge2 reused bridge1 address %q, want a new loopback port", url1)
	}
	if prep2.Request.Headers[ut038HeaderAuth] == token1 {
		t.Fatal("bridge2 reused bridge1 ephemeral token")
	}
}

// Invariant: loopback bridge calls bypass HTTP_PROXY/HTTPS_PROXY when NO_PROXY lists loopback hosts.
// Owner: daemon provider proxy adapter and shared loopback bridge (UT-038).
func TestProviderProxyLocalBridgeHTTPProxyBypass(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost,::1")
	t.Setenv("no_proxy", "127.0.0.1,localhost,::1")

	h := newBridgeTestHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ut038PathModels {
			writeUT038Models(t, w)
			return
		}
		if r.URL.Path == ut038PathMessages && r.Header.Get(ut038HeaderXAPIKey) == ut038ClientKey {
			w.WriteHeader(http.StatusOK)
			writeTestString(t, w, `{"ok":true}`)
			return
		}
		http.NotFound(w, r)
	})
	_, claudePrep := bindRouteForTest(t, h.source, providerproxy.ProviderClaude)

	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	req, err := http.NewRequestWithContext(
		testutil.Context(t),
		http.MethodPost,
		claudePrep.Request.BaseUrl+ut038PathMessages,
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(ut038HeaderXAPIKey, claudePrep.Request.Headers[ut038HeaderXAPIKey])
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("bridge request with dead HTTP_PROXY and loopback NO_PROXY failed: %v", err)
	}
	closeTestBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bridge status with loopback NO_PROXY = %d, want 200", resp.StatusCode)
	}
}
