//go:build integration && !windows

package acp

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/providerproxy/agybridge"
)

const (
	it015AdapterClaude      = "claude-agent-acp"
	it015DefaultClaudeModel = "claude-sonnet-5-5"
	it015PathModels         = "/v1/models"
	it015HeaderXAPIKey      = "X-Api-Key"
	it015HeaderAuth         = "Authorization"
	it015HeaderCType        = "Content-Type"
	it015CTypeJSON          = "application/json"
	it015CTypeSSE           = "text/event-stream"
)

type adapterProviderProxyFixture struct {
	adapterID       string
	routeID         string
	clientKey       string
	server          *httptest.Server
	bridge          *agybridge.Bridge
	route           *adapterBridgeRoute
	modelHits       atomic.Int32
	inferenceHits   atomic.Int32
	authFailures    atomic.Int32
	leakedTokenHits atomic.Int32
	otherRequests   atomic.Int32
	unexpectedMu    sync.Mutex
	unexpectedCalls []string
	tokensMu        sync.Mutex
	issuedTokens    []string
}

type adapterBridgeRoute struct {
	fixture *adapterProviderProxyFixture
	bridge  *agybridge.Bridge
	mu      sync.Mutex
	lastURL string
	lastTok string
}

var _ BoundProviderRoute = (*adapterBridgeRoute)(nil)

func (r *adapterBridgeRoute) Identity() string { return r.fixture.routeID }

func (r *adapterBridgeRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (r *adapterBridgeRoute) Bind(ctx context.Context) (PreparedProviderRoute, error) {
	isClaude := r.fixture.adapterID == it015AdapterClaude
	family := agybridge.FamilyCodex
	if isClaude {
		family = agybridge.FamilyClaude
	}
	binding, err := r.bridge.BindRoute(ctx, family, agybridge.Upstream{
		RouteID:   r.fixture.routeID,
		BaseURL:   r.fixture.server.URL,
		ClientKey: r.fixture.clientKey,
	})
	if err != nil {
		return PreparedProviderRoute{}, err
	}
	r.mu.Lock()
	r.lastURL = binding.URL
	r.lastTok = binding.Token
	r.mu.Unlock()
	r.fixture.recordIssuedToken(binding.Token)

	req := acpsdk.UnstableSetProviderRequest{
		ProviderId: "openai",
		ApiType:    "openai",
		BaseUrl:    binding.URL + "/v1",
		Headers:    map[string]string{it015HeaderAuth: "Bearer " + binding.Token},
	}
	if isClaude {
		req = acpsdk.UnstableSetProviderRequest{
			ProviderId: "main",
			ApiType:    "anthropic",
			BaseUrl:    binding.URL,
			Headers:    map[string]string{it015HeaderXAPIKey: binding.Token},
		}
	}
	return PreparedProviderRoute{
		Request: req,
		Secrets: []string{binding.Token},
		Release: binding.Release,
	}, nil
}

func (r *adapterBridgeRoute) lastBinding() (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastURL, r.lastTok
}

func (f *adapterProviderProxyFixture) recordIssuedToken(tok string) {
	if tok == "" {
		return
	}
	f.tokensMu.Lock()
	f.issuedTokens = append(f.issuedTokens, tok)
	f.tokensMu.Unlock()
}

func (f *adapterProviderProxyFixture) headerContainsIssuedToken(h http.Header) bool {
	f.tokensMu.Lock()
	tokens := slices.Clone(f.issuedTokens)
	f.tokensMu.Unlock()
	for _, key := range []string{it015HeaderXAPIKey, it015HeaderAuth} {
		val := h.Get(key)
		for _, tok := range tokens {
			if tok != "" && strings.Contains(val, tok) {
				return true
			}
		}
	}
	return false
}

func (f *adapterProviderProxyFixture) unexpectedSummary() string {
	f.unexpectedMu.Lock()
	defer f.unexpectedMu.Unlock()
	if len(f.unexpectedCalls) == 0 {
		return "none"
	}
	return strings.Join(f.unexpectedCalls, ",")
}

func startAdapterProviderProxyFixture(
	t *testing.T,
	adapterID string,
	logger *slog.Logger,
) *adapterProviderProxyFixture {
	t.Helper()
	clientKey := "compozy-provider-proxy-" + rand.Text()
	isClaude := adapterID == it015AdapterClaude
	fixture := &adapterProviderProxyFixture{
		adapterID: adapterID,
		routeID:   "probe-" + adapterID + "-route",
		clientKey: clientKey,
	}

	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fixture.headerContainsIssuedToken(r.Header) {
			fixture.leakedTokenHits.Add(1)
		}
		authorized := r.Header.Get(it015HeaderAuth) == "Bearer "+clientKey
		if isClaude {
			authorized = r.Header.Get(it015HeaderXAPIKey) == clientKey
		}
		if !authorized {
			fixture.authFailures.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fixture.serveAuthorizedUpstream(t, w, r, isClaude)
	}))
	t.Cleanup(fixture.server.Close)

	fixture.bridge = agybridge.New(agybridge.Options{Logger: logger})
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := fixture.bridge.Close(closeCtx); err != nil {
			t.Errorf("close %s bridge: %v", adapterID, err)
		}
	})
	fixture.route = &adapterBridgeRoute{fixture: fixture, bridge: fixture.bridge}
	return fixture
}

func (f *adapterProviderProxyFixture) serveAuthorizedUpstream(
	t *testing.T,
	w http.ResponseWriter,
	r *http.Request,
	isClaude bool,
) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == it015PathModels:
		f.modelHits.Add(1)
		body := `{"object":"list","data":[{"id":"gpt-5.5","object":"model","created":0,"owned_by":"fixture"}]}`
		if isClaude {
			body = fakeClaudeModelsBody(t)
		}
		w.Header().Set(it015HeaderCType, it015CTypeJSON)
		if _, err := io.WriteString(w, body); err != nil && r.Context().Err() == nil {
			t.Errorf("write %s /v1/models response", f.adapterID)
		}
	case isClaude && r.Method == http.MethodPost && r.URL.Path == "/v1/messages/count_tokens":
		w.Header().Set(it015HeaderCType, it015CTypeJSON)
		if _, err := io.WriteString(w, `{"input_tokens":1}`); err != nil && r.Context().Err() == nil {
			t.Errorf("write %s count_tokens response", f.adapterID)
		}
	case isClaude && r.Method == http.MethodPost && r.URL.Path == "/v1/messages":
		f.inferenceHits.Add(1)
		writeFakeClaudeMessageResponse(t, w, r)
	case !isClaude && r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
		f.inferenceHits.Add(1)
		writeFakeCodexResponse(t, w, r)
	case !isClaude && r.Method == http.MethodPost && r.URL.Path == "/v1/responses/compact":
		w.Header().Set(it015HeaderCType, it015CTypeJSON)
		if _, err := io.WriteString(w, `{"id":"cmp_1","object":"response.compaction","output":[]}`); err != nil &&
			r.Context().Err() == nil {
			t.Errorf("write %s compact response", f.adapterID)
		}
	default:
		f.otherRequests.Add(1)
		f.unexpectedMu.Lock()
		f.unexpectedCalls = append(f.unexpectedCalls, r.Method+" "+r.URL.Path)
		f.unexpectedMu.Unlock()
		http.NotFound(w, r)
	}
}

type fakeClaudeModelEntry struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	DisplayName string `json:"display_name"`
	CreatedAt   string `json:"created_at"`
}

func fakeClaudeModelsBody(t *testing.T) string {
	t.Helper()
	catalog := []struct {
		id   string
		name string
	}{
		{id: "claude-sonnet-5-6", name: "Claude Sonnet 5.6"},
		{id: it015DefaultClaudeModel, name: "Claude Sonnet 5.5"},
		{id: "claude-sonnet-5", name: "Claude Sonnet 5"},
		{id: "claude-opus-5-6", name: "Claude Opus 5.6"},
		{id: "claude-opus-5-5", name: "Claude Opus 5.5"},
		{id: "claude-opus-5", name: "Claude Opus 5"},
		{id: "claude-haiku-5-5", name: "Claude Haiku 5.5"},
		{id: "claude-haiku-4-5-20251001", name: "Claude Haiku 4.5"},
		{id: "claude-fable-5-2", name: "Claude Fable 5.2"},
		{id: "claude-opus-4-7", name: "Claude Opus 4.7"},
		{id: "claude-opus-4-6", name: "Claude Opus 4.6"},
		{id: "claude-sonnet-4-6", name: "Claude Sonnet 4.6"},
	}
	data := make([]fakeClaudeModelEntry, 0, len(catalog))
	for _, entry := range catalog {
		data = append(data, fakeClaudeModelEntry{
			ID:          entry.id,
			Type:        "model",
			DisplayName: entry.name,
			CreatedAt:   "2026-04-01T00:00:00Z",
		})
	}
	raw, err := json.Marshal(struct {
		Data    []fakeClaudeModelEntry `json:"data"`
		FirstID string                 `json:"first_id"`
		LastID  string                 `json:"last_id"`
		HasMore bool                   `json:"has_more"`
	}{
		Data:    data,
		FirstID: data[0].ID,
		LastID:  data[len(data)-1].ID,
		HasMore: false,
	})
	if err != nil {
		t.Errorf("marshal fake Claude models: %v", err)
		return "{}"
	}
	return string(raw)
}

type fakeInferenceRequest struct {
	wantsStream bool
	model       string
}

func parseFakeInferenceRequest(r *http.Request) fakeInferenceRequest {
	req := fakeInferenceRequest{
		wantsStream: strings.Contains(strings.ToLower(r.Header.Get("Accept")), it015CTypeSSE),
	}
	var reader io.Reader = r.Body
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Content-Encoding")), "gzip") {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			return req
		}
		defer func() {
			// Best-effort close on an incoming request gzip decoder in the test fixture.
			if closeErr := gz.Close(); closeErr != nil {
				return
			}
		}()
		reader = gz
	}
	raw, err := io.ReadAll(reader)
	if err != nil || len(raw) == 0 {
		return req
	}
	var payload struct {
		Stream bool   `json:"stream"`
		Model  string `json:"model"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return req
	}
	req.wantsStream = req.wantsStream || payload.Stream
	req.model = strings.TrimSpace(payload.Model)
	return req
}

func writeFakeClaudeMessageResponse(t *testing.T, w http.ResponseWriter, r *http.Request) {
	req := parseFakeInferenceRequest(r)
	model := req.model
	if model == "" {
		model = it015DefaultClaudeModel
	}
	modelJSON, err := json.Marshal(model)
	if err != nil {
		t.Errorf("marshal fake Claude model: %v", err)
		return
	}
	if !req.wantsStream {
		w.Header().Set(it015HeaderCType, it015CTypeJSON)
		body := `{"id":"msg_it015","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],` +
			`"model":` + string(modelJSON) + `,"stop_reason":"end_turn","stop_sequence":null,` +
			`"usage":{"input_tokens":1,"output_tokens":2}}`
		if _, err := io.WriteString(w, body); err != nil && r.Context().Err() == nil {
			t.Errorf("write fake Claude JSON response")
		}
		return
	}
	w.Header().Set(it015HeaderCType, it015CTypeSSE)
	events := []string{
		"event: message_start\ndata: " +
			`{"type":"message_start","message":{"id":"msg_it015","type":"message","role":"assistant",` +
			`"content":[],"model":` + string(modelJSON) + `,"stop_reason":null,"stop_sequence":null,` +
			`"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n",
		"event: content_block_start\ndata: " +
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n",
		"event: content_block_delta\ndata: " +
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n",
		"event: content_block_stop\ndata: " +
			`{"type":"content_block_stop","index":0}` + "\n\n",
		"event: message_delta\ndata: " +
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},` +
			`"usage":{"output_tokens":2}}` + "\n\n",
		"event: message_stop\ndata: " + `{"type":"message_stop"}` + "\n\n",
	}
	writeSSEEvents(t, w, r, events)
}

func writeFakeCodexResponse(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if !parseFakeInferenceRequest(r).wantsStream {
		w.Header().Set(it015HeaderCType, it015CTypeJSON)
		body := `{"id":"resp_it015","object":"response","status":"completed","model":"gpt-5.5",` +
			`"output":[{"id":"msg_it015","type":"message","status":"completed","role":"assistant",` +
			`"content":[{"type":"output_text","text":"ok","annotations":[]}]}],` +
			`"usage":{"input_tokens":1,"output_tokens":2,"total_tokens":3}}`
		if _, err := io.WriteString(w, body); err != nil && r.Context().Err() == nil {
			t.Errorf("write fake Codex JSON response")
		}
		return
	}
	w.Header().Set(it015HeaderCType, it015CTypeSSE)
	events := []string{
		"event: response.created\ndata: " +
			`{"type":"response.created","response":{"id":"resp_it015","object":"response",` +
			`"status":"in_progress","model":"gpt-5.5","output":[]}}` + "\n\n",
		"event: response.output_item.added\ndata: " +
			`{"type":"response.output_item.added","output_index":0,"item":{"id":"msg_it015",` +
			`"type":"message","status":"in_progress","role":"assistant","content":[]}}` + "\n\n",
		"event: response.content_part.added\ndata: " +
			`{"type":"response.content_part.added","item_id":"msg_it015","output_index":0,` +
			`"content_index":0,"part":{"type":"output_text","text":"","annotations":[]}}` + "\n\n",
		"event: response.output_text.delta\ndata: " +
			`{"type":"response.output_text.delta","item_id":"msg_it015","output_index":0,` +
			`"content_index":0,"delta":"ok"}` + "\n\n",
		"event: response.output_text.done\ndata: " +
			`{"type":"response.output_text.done","item_id":"msg_it015","output_index":0,` +
			`"content_index":0,"text":"ok"}` + "\n\n",
		"event: response.content_part.done\ndata: " +
			`{"type":"response.content_part.done","item_id":"msg_it015","output_index":0,` +
			`"content_index":0,"part":{"type":"output_text","text":"ok","annotations":[]}}` + "\n\n",
		"event: response.output_item.done\ndata: " +
			`{"type":"response.output_item.done","output_index":0,"item":{"id":"msg_it015",` +
			`"type":"message","status":"completed","role":"assistant",` +
			`"content":[{"type":"output_text","text":"ok","annotations":[]}]}}` + "\n\n",
		"event: response.completed\ndata: " +
			`{"type":"response.completed","response":{"id":"resp_it015","object":"response",` +
			`"status":"completed","model":"gpt-5.5","output":[{"id":"msg_it015","type":"message",` +
			`"status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok","annotations":[]}]}],` +
			`"usage":{"input_tokens":1,"output_tokens":2,"total_tokens":3}}}` + "\n\n",
	}
	writeSSEEvents(t, w, r, events)
}

func writeSSEEvents(t *testing.T, w http.ResponseWriter, r *http.Request, events []string) {
	flusher, canFlush := w.(http.Flusher)
	for _, ev := range events {
		if _, err := io.WriteString(w, ev); err != nil {
			if r.Context().Err() == nil {
				t.Errorf("write SSE response event")
			}
			return
		}
		if canFlush {
			flusher.Flush()
		}
	}
}

func assertBridgeTokenRevoked(t *testing.T, adapterID, bridgeURL, token string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bridgeURL+it015PathModels, http.NoBody)
	if err != nil {
		t.Fatalf("build revoked token request: %v", err)
	}
	if adapterID == it015AdapterClaude {
		req.Header.Set(it015HeaderXAPIKey, token)
	} else {
		req.Header.Set(it015HeaderAuth, "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("revoked token request error = %v", err)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Errorf("close revoked token response body: %v", closeErr)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("%s revoked process token returned status %d, want 401", adapterID, resp.StatusCode)
	}
}

func runAdapterProbePrompt(
	ctx context.Context,
	t *testing.T,
	driver *Driver,
	process *AgentProcess,
	turnID string,
) {
	t.Helper()
	events, err := driver.Prompt(ctx, process, PromptRequest{
		TurnID:  turnID,
		Message: "Reply with ok.",
	})
	if err != nil {
		t.Fatalf("Prompt(%s) error = %v", turnID, err)
	}
	for ev := range events {
		if ev.Type == EventTypeError {
			t.Fatalf("Prompt(%s) emitted error event: %v", turnID, ev.Error)
		}
	}
}

type adapterBridgeRestartSpec struct {
	adapterID      string
	command        string
	cwd            string
	runtimeEnv     []string
	sessionID      string
	priorURL       string
	priorTok       string
	hitsAfterStart int32
	fixture        *adapterProviderProxyFixture
}

// verifyAdapterBridgeLifecycle exercises IT-015 on the real adapter: start turn, fork,
// process-exit token revocation, bridge restart on another port with HTTP_PROXY set,
// resumed thread turn on the new bridge address and token, and final client-key privacy.
func verifyAdapterBridgeLifecycle(
	t *testing.T,
	adapterID string,
	command string,
	cwd string,
	runtimeEnv []string,
	roots []string,
	driver *Driver,
	process1 *AgentProcess,
	sessionID1 string,
	fixture *adapterProviderProxyFixture,
	logs ...*adapterTrace,
) {
	t.Helper()
	if sessionID1 == "" {
		t.Fatalf("%s did not create a session id for IT-015", adapterID)
	}
	url1, tok1 := fixture.route.lastBinding()
	if url1 == "" || tok1 == "" {
		t.Fatalf("%s missing bridge1 binding before IT-015 prompt", adapterID)
	}

	turnCtx, cancelTurn := context.WithTimeout(t.Context(), 30*time.Second)
	runAdapterProbePrompt(turnCtx, t, driver, process1, "it015-start")
	cancelTurn()
	hitsAfterStart := fixture.inferenceHits.Load()
	if hitsAfterStart == 0 {
		t.Fatalf("%s started session did not send an inference request through bridge1", adapterID)
	}

	forkCtx, cancelFork := context.WithTimeout(t.Context(), 30*time.Second)
	forked, forkErr := process1.ForkSession(forkCtx, cwd, nil)
	cancelFork()
	if forkErr != nil {
		t.Fatalf("%s session/fork error = %v", adapterID, forkErr)
	}
	if forked.SessionID == "" || string(forked.SessionID) == sessionID1 {
		t.Fatalf("%s session/fork returned invalid clone id %q", adapterID, forked.SessionID)
	}

	stopProcess(t, driver, process1)
	assertBridgeTokenRevoked(t, adapterID, url1, tok1)

	restartTraces := verifyAdapterBridgeRestartResume(t, adapterBridgeRestartSpec{
		adapterID:      adapterID,
		command:        command,
		cwd:            cwd,
		runtimeEnv:     runtimeEnv,
		sessionID:      sessionID1,
		priorURL:       url1,
		priorTok:       tok1,
		hitsAfterStart: hitsAfterStart,
		fixture:        fixture,
	})
	allLogs := append(slices.Clone(logs), restartTraces...)
	verifyAdapterBridgePrivacy(t, adapterID, roots, fixture, allLogs)
}

func verifyAdapterBridgeRestartResume(
	t *testing.T,
	spec adapterBridgeRestartSpec,
) []*adapterTrace {
	t.Helper()
	closeCtx, cancelClose := context.WithTimeout(t.Context(), 5*time.Second)
	if err := spec.fixture.bridge.Close(closeCtx); err != nil {
		t.Fatalf("close bridge1: %v", err)
	}
	cancelClose()

	var logs2, output2, stderr2 adapterTrace
	logger2 := slog.New(slog.NewTextHandler(&logs2, &slog.HandlerOptions{Level: slog.LevelDebug}))
	bridge2 := agybridge.New(agybridge.Options{Logger: logger2})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := bridge2.Close(ctx); err != nil {
			t.Errorf("close %s bridge2: %v", spec.adapterID, err)
		}
	})
	route2 := &adapterBridgeRoute{fixture: spec.fixture, bridge: bridge2}

	// Inject failing HTTP_PROXY/HTTPS_PROXY to prove launchEnv NO_PROXY bypasses loopback.
	resumeEnv := append(slices.Clone(spec.runtimeEnv),
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
	)
	opts2, err := normalizeAuthStartOpts(SessionInspectionRequest{
		AgentName: spec.adapterID, Command: spec.command, Cwd: spec.cwd, Env: resumeEnv,
	})
	if err != nil {
		t.Fatal(err)
	}
	opts2.ProviderRouting = &StartProviderRouting{Route: route2}
	opts2.ResumeSessionID = spec.sessionID
	launcher2 := newLocalLauncher(logger2, defaultStopTimeout, 0)
	launcher2.stderrSink = &stderr2
	opts2.Launcher = adapterCaptureLauncher{localLauncher: launcher2, output: &output2}
	driver2 := New(WithLogger(logger2))

	resumeCtx, cancelResume := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancelResume()
	process2, err := driver2.startInitializedProcess(resumeCtx, opts2)
	if process2 != nil {
		defer stopProcess(t, driver2, process2)
	}
	if err != nil {
		t.Fatalf("%s restart initialize error = %v", spec.adapterID, err)
	}

	done2 := make(chan struct{})
	var observed2 adapterArgvObservations
	var monitor2 sync.WaitGroup
	monitor2.Go(func() {
		observed2 = observeAdapterArgv(resumeCtx, process2.PID, done2, spec.fixture.clientKey)
	})
	if err := driver2.applyProviderRoute(resumeCtx, process2, opts2); err != nil {
		close(done2)
		monitor2.Wait()
		t.Fatalf("%s restart applyProviderRoute error = %v", spec.adapterID, err)
	}
	if err := driver2.loadSession(resumeCtx, process2, opts2); err != nil {
		close(done2)
		monitor2.Wait()
		t.Fatalf("%s restart loadSession(%q) error = %v", spec.adapterID, spec.sessionID, err)
	}
	runAdapterProbePrompt(resumeCtx, t, driver2, process2, "it015-resume")
	close(done2)
	monitor2.Wait()

	assertAdapterBridgeRestartBinding(t, spec, route2, process2, observed2)
	url2, tok2 := route2.lastBinding()
	stopProcess(t, driver2, process2)
	assertBridgeTokenRevoked(t, spec.adapterID, url2, tok2)
	return []*adapterTrace{&logs2, &output2, &stderr2}
}

func assertAdapterBridgeRestartBinding(
	t *testing.T,
	spec adapterBridgeRestartSpec,
	route2 *adapterBridgeRoute,
	process2 *AgentProcess,
	observed2 adapterArgvObservations,
) {
	t.Helper()
	url2, tok2 := route2.lastBinding()
	if url2 == "" || url2 == spec.priorURL {
		t.Fatalf("%s bridge2 URL = %q, want new port distinct from %q", spec.adapterID, url2, spec.priorURL)
	}
	if tok2 == "" || tok2 == spec.priorTok {
		t.Fatalf("%s bridge2 reused process token from bridge1", spec.adapterID)
	}
	if process2.ProviderRouteIdentity() != spec.fixture.routeID {
		t.Fatalf("%s restarted route identity = %q, want %q",
			spec.adapterID, process2.ProviderRouteIdentity(), spec.fixture.routeID)
	}
	if spec.fixture.inferenceHits.Load() <= spec.hitsAfterStart {
		t.Fatalf("%s resumed session did not reach upstream through bridge2", spec.adapterID)
	}
	if observed2.leaked[0] {
		t.Errorf("%s exposed provider proxy client key in restarted process arguments", spec.adapterID)
	}
	if observed2.samples == 0 {
		t.Errorf("%s produced no process argument sample on restarted process", spec.adapterID)
	}
}

func verifyAdapterBridgePrivacy(
	t *testing.T,
	adapterID string,
	roots []string,
	fixture *adapterProviderProxyFixture,
	allLogs []*adapterTrace,
) {
	t.Helper()
	if fixture.authFailures.Load() > 0 {
		t.Errorf("%s sent %d unauthorized upstream requests", adapterID, fixture.authFailures.Load())
	}
	if fixture.leakedTokenHits.Load() > 0 {
		t.Errorf("%s forwarded process token to upstream %d time(s)", adapterID, fixture.leakedTokenHits.Load())
	}
	for _, trace := range allLogs {
		if bytes.Contains([]byte(trace.String()), []byte(fixture.clientKey)) {
			t.Errorf("%s exposed provider proxy client key in output", adapterID)
		}
	}
	files, persisted := countAdapterFiles(t, roots, fixture.clientKey, adapterID+" provider proxy client key")
	t.Logf(
		"%s IT-015 inference_hits=%d model_hits=%d auth_failures=%d unexpected=%s files=%d persisted_client_key=%d",
		adapterID,
		fixture.inferenceHits.Load(),
		fixture.modelHits.Load(),
		fixture.authFailures.Load(),
		fixture.unexpectedSummary(),
		files,
		persisted,
	)
}
