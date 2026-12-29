package udsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

func TestHostedMCPStreamErrorData(t *testing.T) {
	t.Parallel()

	// Invariant: bind failures report the projection phase with a safe cause class.
	// Owner: hosted MCP projection routes; canonical suite: TestHostedMCPStreamErrorData.
	for _, stage := range []string{"bind", "stream"} {
		t.Run("Should log a redacted projection cause for "+stage, func(t *testing.T) {
			t.Parallel()
			base, err := toolspkg.NewRegistry()
			if err != nil {
				t.Fatal(err)
			}
			registry := &countingHostedMCPRegistry{Registry: base}
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			router, service, peer := newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
				Registry: func() toolspkg.Registry { return registry },
				Logger:   logger,
			}, &core.BaseHandlerConfig{Logger: logger})
			request, token := hostedProjectionFailureRequest(t, service, peer, stage)
			const privateText = "private-upstream-credential"
			registry.listErr = fmt.Errorf("upstream sent %s: %w", privateText, context.DeadlineExceeded)
			request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusInternalServerError ||
				!strings.Contains(recorder.Body.String(), "backend error") {
				t.Fatalf("projection error = %d %s", recorder.Code, recorder.Body)
			}
			for _, output := range []string{logs.String(), recorder.Body.String()} {
				if strings.Contains(output, privateText) || strings.Contains(output, token) {
					t.Fatal("projection error exposed private upstream text or the binding token")
				}
			}
			if !strings.Contains(logs.String(), `"cause_class":"deadline_exceeded"`) {
				t.Fatal("missing projection cause class in logs")
			}
			if stage == "bind" && (!strings.Contains(logs.String(), `"phase":"projection"`) ||
				!strings.Contains(logs.String(), `"projection_ms":`)) {
				t.Fatal("bind failure missing projection phase or duration")
			}
		})
	}

	t.Run("Should not report a projection request that its client ended", func(t *testing.T) {
		t.Parallel()
		registry, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		router, service, peer := newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
			Registry: func() toolspkg.Registry { return registry },
		}, &core.BaseHandlerConfig{Logger: logger})
		request, _ := hostedProjectionFailureRequest(t, service, peer, "stream")
		ctx, cancel := context.WithCancel(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
		cancel()
		router.ServeHTTP(httptest.NewRecorder(), request.WithContext(ctx))
		output := logs.String()
		if strings.Contains(output, `"level":"WARN"`) || strings.Contains(output, `"status"`) ||
			!strings.Contains(output, `"cause_class":"canceled"`) {
			t.Fatalf("log of an ended request = %s, want no warning and no status", output)
		}
	})

	t.Run("Should emit stable stream error without raw backend details", func(t *testing.T) {
		t.Parallel()

		payload := hostedMCPStreamErrorData(
			fmt.Errorf("bind failed for compozy_claim_secret: %w", mcppkg.ErrHostedBindNotFound),
		)
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal(hosted MCP stream error) error = %v", err)
		}
		if strings.Contains(string(encoded), "compozy_claim_secret") ||
			strings.Contains(string(encoded), "bind failed") {
			t.Fatalf("hosted MCP stream error payload leaked backend detail: %s", encoded)
		}
		if payload.Error != "hosted_mcp_projection_failed" ||
			payload.Status != http.StatusForbidden ||
			payload.Message != http.StatusText(http.StatusForbidden) {
			t.Fatalf("hosted MCP stream error payload = %#v, want stable forbidden error", payload)
		}
	})
}

func hostedProjectionFailureRequest(
	t *testing.T, service *mcppkg.HostedService, peer mcppkg.PeerInfo, stage string,
) (*http.Request, string) {
	t.Helper()
	const id = "sess-projection-cause"
	if stage == "stream" {
		bind := launchAndBindHostedMCP(t, service, peer, id)
		return httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/api/internal/hosted-mcp/projection/stream?bind_id="+bind.BindID, http.NoBody), bind.BindID
	}
	launch, err := service.Launch(t.Context(), mcppkg.HostedLaunchRequest{SessionID: id, EagerTools: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ArmLaunch(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	nonce := hostedMCPTestNonce(t, launch.Args)
	body, err := json.Marshal(mcppkg.HostedBindRequest{SessionID: id, Nonce: nonce})
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/internal/hosted-mcp/bind", bytes.NewReader(body)), nonce
}

func TestHostedMCPProjectionStreamGenerationCache(t *testing.T) {
	t.Parallel()

	t.Run("Should refresh a bound list while the stream remains paused", func(t *testing.T) {
		t.Parallel()
		base, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		registry := &switchingHostedMCPRegistry{Registry: base}
		registry.setTool("compozy__alpha")
		router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
		bind := launchAndBindHostedMCP(t, service, peer, "sess-list-refresh")
		refresh := func(digest string) mcppkg.HostedProjectionResponse {
			t.Helper()
			path := "/api/internal/hosted-mcp/projection?bind_id=" + bind.BindID + "&installed_digest=" + digest
			request := httptest.NewRequestWithContext(
				mcppkg.ContextWithPeerInfo(t.Context(), peer, nil),
				http.MethodGet,
				path,
				http.NoBody,
			)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			var result mcppkg.HostedProjectionResponse
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
				result.Digest == "" {
				t.Fatalf("refresh status=%d body=%s", response.Code, response.Body.String())
			}
			return result
		}
		first := refresh("")
		if len(first.Tools) != 1 || first.Tools[0].Descriptor.ID != "compozy__alpha" {
			t.Fatalf("first = %+v", first)
		}
		if same := refresh(first.Digest); same.Digest != first.Digest || same.Tools != nil {
			t.Fatalf("unchanged = %+v", same)
		}
		registry.setTool("compozy__beta")
		after := refresh(first.Digest)
		if after.Digest == first.Digest || len(after.Tools) != 1 || after.Tools[0].Descriptor.ID != "compozy__beta" {
			t.Fatalf("refresh = %+v", after)
		}
	})

	t.Run("Should reuse one registry projection across stable stream polls", func(t *testing.T) {
		t.Parallel()

		registry, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		countingRegistry := &countingHostedMCPRegistry{Registry: registry}
		done := make(chan struct{})
		var projectionSamples atomic.Int32
		closeDone := sync.OnceFunc(func() { close(done) })
		generation := func(context.Context, toolspkg.Scope) (string, bool) {
			if projectionSamples.Add(1) >= 5 {
				closeDone()
			}
			return "stable", true
		}
		router, service, peer := newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
			Registry: func() toolspkg.Registry {
				return countingRegistry
			},
			ProjectionGeneration: generation,
			StreamRefresh:        time.Millisecond,
		}, &core.BaseHandlerConfig{
			PollInterval: time.Millisecond,
			StreamDone:   done,
		})
		bind := launchAndBindHostedMCP(t, service, peer, "sess-stream-cache")

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/internal/hosted-mcp/projection/stream?bind_id="+bind.BindID,
			http.NoBody,
		)
		request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
		}
		if got, want := recorder.Header().Get("Content-Type"), "text/event-stream"; got != want {
			t.Fatalf("Content-Type = %q, want %q", got, want)
		}
		if got := projectionSamples.Load(); got < 5 {
			t.Fatalf("projection generation samples = %d, want at least 5", got)
		}
		if got, want := countingRegistry.listCalls.Load(), int32(1); got != want {
			t.Fatalf("registry List() calls = %d, want %d", got, want)
		}
		records := parseSSE(t, recorder.Body.String())
		if len(records) != 1 || records[0].Event != "projection" {
			t.Fatalf("stream records = %#v, want one projection event", records)
		}
	})
}

func TestHostedMCPProjectionStreamPush(t *testing.T) {
	t.Parallel()

	t.Run("Should notify without embedding the tool catalog when requested", func(t *testing.T) {
		t.Parallel()
		registry, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		close(done)
		router, service, peer := newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
			Registry: func() toolspkg.Registry { return registry },
		}, &core.BaseHandlerConfig{StreamDone: done})
		bind := launchAndBindHostedMCP(t, service, peer, "sess-stream-notification")
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/api/internal/hosted-mcp/projection/stream?bind_id="+bind.BindID+"&notifications_only=true", http.NoBody)
		request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
		router.ServeHTTP(recorder, request)
		records := parseSSE(t, recorder.Body.String())
		if recorder.Code != http.StatusOK || len(records) != 1 || records[0].Event != "projection_changed" {
			t.Fatalf("notification status=%d records=%#v", recorder.Code, records)
		}
		var notification mcppkg.HostedProjectionResponse
		decodeSSEData(t, records[0], &notification)
		if string(records[0].Data) != fmt.Sprintf(`{"digest":%q}`, bind.Digest) {
			t.Fatalf("notification payload = %s, want only digest", records[0].Data)
		}
		if notification.Digest == "" || notification.Digest != bind.Digest || len(notification.Tools) != 0 {
			t.Fatalf("notification = %#v, want only current digest", notification)
		}
	})

	t.Run("Should read the projection at once when an idle session starts a run", func(t *testing.T) {
		t.Parallel()

		base, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		registry := &switchingHostedMCPRegistry{Registry: base}
		registry.setTool("compozy__alpha")
		done := make(chan struct{})
		router, service, peer := newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
			Registry: func() toolspkg.Registry { return registry },
			ProjectionGeneration: func(context.Context, toolspkg.Scope) (string, bool) {
				return registry.tool.Load().String(), true
			},
			StreamRefresh: time.Hour,
		}, &core.BaseHandlerConfig{PollInterval: time.Millisecond, StreamDone: done})
		const sessionID = "sess-stream-run-start"
		bind := launchAndBindHostedMCP(t, service, peer, sessionID)
		service.ReleaseRun(sessionID, "run-"+sessionID, 1)

		recorder := &flushSignalRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: make(chan struct{}, 8)}
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/api/internal/hosted-mcp/projection/stream?bind_id="+bind.BindID+"&last_digest="+bind.Digest, http.NoBody)
		request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
		served := make(chan struct{})
		go func() {
			defer close(served)
			router.ServeHTTP(recorder, request)
		}()
		recorder.awaitFlush(t, "SSE headers")

		registry.setTool("compozy__beta")
		if err := service.BindRun(t.Context(), sessionID, "run-next", 2); err != nil {
			t.Fatalf("BindRun() error = %v", err)
		}
		recorder.awaitFlush(t, "projection after the run start")
		close(done)
		<-served
		records := parseSSE(t, recorder.Body.String())
		if len(records) != 1 || records[0].Event != "projection" {
			t.Fatalf("stream records = %#v, want one pushed projection event", records)
		}
		var pushed mcppkg.HostedProjectionResponse
		decodeSSEData(t, records[0], &pushed)
		if len(pushed.Tools) != 1 || pushed.Tools[0].Descriptor.ID != "compozy__beta" {
			t.Fatalf("pushed projection = %#v, want the tool set at the run start", pushed)
		}
	})

	t.Run("Should push a projection on epoch advance and not rebuild while the epoch is unchanged", func(t *testing.T) {
		t.Parallel()

		base, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		registry := &switchingHostedMCPRegistry{Registry: base}
		registry.setTool("compozy__alpha")
		epoch := mcppkg.NewProjectionEpoch()
		done := make(chan struct{})
		router, service, peer := newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
			Registry:          func() toolspkg.Registry { return registry },
			ProjectionEpoch:   epoch.Current,
			ProjectionChanges: epoch.Changes,
			StreamRefresh:     time.Hour,
		}, &core.BaseHandlerConfig{
			PollInterval: time.Millisecond,
			StreamDone:   done,
		})
		bind := launchAndBindHostedMCP(t, service, peer, "sess-stream-push")
		baselineLists := registry.listCalls.Load()

		recorder := &flushSignalRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: make(chan struct{}, 8)}
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/internal/hosted-mcp/projection/stream?bind_id="+bind.BindID+"&last_digest="+bind.Digest,
			http.NoBody,
		)
		request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
		served := make(chan struct{})
		go func() {
			defer close(served)
			router.ServeHTTP(recorder, request)
		}()

		recorder.awaitFlush(t, "SSE headers")
		select {
		case <-recorder.flushed:
			t.Fatal("stream emitted an unchanged projection before any epoch advance")
		case <-time.After(20 * time.Millisecond):
		}
		if got, want := registry.listCalls.Load(), baselineLists+1; got != want {
			t.Fatalf("registry List() calls = %d, want %d while the epoch is unchanged", got, want)
		}

		registry.setTool("compozy__beta")
		epoch.Advance()
		recorder.awaitFlush(t, "projection after epoch advance")
		close(done)
		<-served

		if got, want := registry.listCalls.Load(), baselineLists+2; got != want {
			t.Fatalf("registry List() calls = %d, want %d: one rebuild per epoch advance", got, want)
		}
		records := parseSSE(t, recorder.Body.String())
		if len(records) != 1 || records[0].Event != "projection" {
			t.Fatalf("stream records = %#v, want one pushed projection event", records)
		}
		var pushed mcppkg.HostedProjectionResponse
		decodeSSEData(t, records[0], &pushed)
		if len(pushed.Tools) != 1 || pushed.Tools[0].Descriptor.ID != "compozy__beta" || pushed.Digest == bind.Digest {
			t.Fatalf("pushed projection = %#v, want the post-advance tool set", pushed)
		}
	})
}

type switchingHostedMCPRegistry struct {
	toolspkg.Registry
	tool      atomic.Pointer[toolspkg.ToolID]
	listCalls atomic.Int32
}

func (r *switchingHostedMCPRegistry) setTool(id toolspkg.ToolID) {
	r.tool.Store(&id)
}

func (r *switchingHostedMCPRegistry) List(context.Context, toolspkg.Scope) ([]toolspkg.ToolView, error) {
	r.listCalls.Add(1)
	return []toolspkg.ToolView{{Descriptor: toolspkg.Descriptor{ID: *r.tool.Load()}}}, nil
}

// flushSignalRecorder reports each SSE flush so tests can sequence pushes without reading the body
// while the handler is still writing it.
type flushSignalRecorder struct {
	*httptest.ResponseRecorder
	flushed chan struct{}
}

func (r *flushSignalRecorder) Flush() {
	r.ResponseRecorder.Flush()
	r.flushed <- struct{}{}
}

func (r *flushSignalRecorder) awaitFlush(t *testing.T, label string) {
	t.Helper()
	select {
	case <-r.flushed:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func TestHostedMCPJSONToolErrors(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a routed schema and safe discovery guidance [UT-055]", func(t *testing.T) {
		t.Parallel()
		router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(
			t,
			newApprovalRequiredHostedMCPToolRegistry(t),
		)
		bind := launchAndBindHostedMCP(t, service, peer, "sess-routed")
		for _, id := range []string{"compozy__hosted_approval", "mcp__fixture__missing"} {
			body := fmt.Sprintf(
				`{"bind_id":%q,"tool_name":"compozy__tool_call","input":{"tool_id":%q,"arguments":{"extra":1}}}`,
				bind.BindID,
				id,
			)
			recorder := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/internal/hosted-mcp/tools/call",
				strings.NewReader(body),
			)
			router.ServeHTTP(recorder, req.WithContext(mcppkg.ContextWithPeerInfo(req.Context(), peer, nil)))
			payload := decodeHostedMCPToolError(t, recorder).Error
			if payload.ToolID.String() != id {
				t.Fatalf("target = %s", payload.ToolID)
			}
			if id == "compozy__hosted_approval" {
				if recorder.Code != http.StatusBadRequest || payload.Code != toolspkg.ErrorCodeInvalidInput ||
					!slices.Contains(payload.ReasonCodes, toolspkg.ReasonSchemaInvalid) ||
					!strings.Contains(string(payload.InputSchema), "additionalProperties") {
					t.Fatalf("schema error = %d %+v", recorder.Code, payload)
				}
			} else if recorder.Code != http.StatusNotFound || !strings.HasSuffix(payload.Message, "Call compozy__tool_search to find the tool ID.") {
				t.Fatalf("missing = %d %+v", recorder.Code, payload)
			}
		}
	})

	for _, tc := range []struct {
		name    string
		code    toolspkg.ErrorCode
		message string
	}{
		{"Should classify busy compaction as a conflict", toolspkg.ErrorCodeSessionBusy, "session is busy"},
		{"Should classify unsupported compaction as a conflict", toolspkg.ErrorCodeCompactionUnsupported, "session compaction is unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := newCompactionFailureHostedMCPToolRegistry(t, tc.code)
			router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
			bind := launchAndBindHostedMCP(t, service, peer, "sess-"+string(tc.code))
			recorder := postHostedMCPToolCall(t, router, peer, bind.BindID, string(toolspkg.ToolIDSessionCompact))
			payload := decodeHostedMCPToolError(t, recorder)
			if recorder.Code != http.StatusConflict || payload.Error.Code != tc.code ||
				payload.Error.ToolID != toolspkg.ToolIDSessionCompact || payload.Error.Message != tc.message {
				t.Fatalf("hosted refusal status=%d payload=%#v, want safe typed 409", recorder.Code, payload)
			}
			if strings.Contains(recorder.Body.String(), "compozy_claim_secret") {
				t.Fatalf("hosted refusal leaked backend details: %s", recorder.Body)
			}
		})
	}

	t.Run("Should return structured not found tool errors from hosted tool calls", func(t *testing.T) {
		t.Parallel()

		registry, err := toolspkg.NewRegistry()
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
		bind := launchAndBindHostedMCP(t, service, peer, "sess-tool-not-found")

		recorder := postHostedMCPToolCall(t, router, peer, bind.BindID, "compozy__missing_tool")

		if recorder.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusNotFound, recorder.Body.String())
		}
		payload := decodeHostedMCPToolError(t, recorder)
		if payload.Error.Code != toolspkg.ErrorCodeNotFound {
			t.Fatalf("error code = %q, want %q; payload=%#v", payload.Error.Code, toolspkg.ErrorCodeNotFound, payload)
		}
		if payload.Error.ToolID != "compozy__missing_tool" {
			t.Fatalf("tool_id = %q, want compozy__missing_tool; payload=%#v", payload.Error.ToolID, payload)
		}
		if !slices.Contains(payload.Error.ReasonCodes, toolspkg.ReasonToolUnknown) {
			t.Fatalf("reason_codes = %#v, want %q", payload.Error.ReasonCodes, toolspkg.ReasonToolUnknown)
		}
		if strings.Contains(recorder.Body.String(), "hosted-mcp backend error") {
			t.Fatalf("tool error payload used opaque backend fallback: %s", recorder.Body.String())
		}
	})

	t.Run("Should return structured denied tool errors from hosted tool calls", func(t *testing.T) {
		t.Parallel()

		registry := newDeniedHostedMCPToolRegistry(t)
		router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
		bind := launchAndBindHostedMCP(t, service, peer, "sess-tool-denied")

		recorder := postHostedMCPToolCall(t, router, peer, bind.BindID, "compozy__hosted_denied")

		if recorder.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusForbidden, recorder.Body.String())
		}
		payload := decodeHostedMCPToolError(t, recorder)
		if payload.Error.Code != toolspkg.ErrorCodeDenied {
			t.Fatalf("error code = %q, want %q; payload=%#v", payload.Error.Code, toolspkg.ErrorCodeDenied, payload)
		}
		if payload.Error.ToolID != "compozy__hosted_denied" {
			t.Fatalf("tool_id = %q, want compozy__hosted_denied; payload=%#v", payload.Error.ToolID, payload)
		}
		if !slices.Contains(payload.Error.ReasonCodes, toolspkg.ReasonPolicyDenied) {
			t.Fatalf("reason_codes = %#v, want %q", payload.Error.ReasonCodes, toolspkg.ReasonPolicyDenied)
		}
		if strings.Contains(recorder.Body.String(), "hosted-mcp backend error") {
			t.Fatalf("tool error payload used opaque backend fallback: %s", recorder.Body.String())
		}
	})

	t.Run("Should keep terminal approval failures out of the success status range", func(t *testing.T) {
		t.Parallel()

		registry := newApprovalRequiredHostedMCPToolRegistry(t)
		router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
		bind := launchAndBindHostedMCP(t, service, peer, "sess-tool-approval")

		recorder := postHostedMCPToolCall(t, router, peer, bind.BindID, "compozy__hosted_approval")

		if recorder.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusForbidden, recorder.Body.String())
		}
		payload := decodeHostedMCPToolError(t, recorder)
		if payload.Error.Code != toolspkg.ErrorCodeApprovalRequired {
			t.Fatalf(
				"error code = %q, want %q; payload=%#v",
				payload.Error.Code,
				toolspkg.ErrorCodeApprovalRequired,
				payload,
			)
		}
		if !slices.Contains(payload.Error.ReasonCodes, toolspkg.ReasonApprovalUnreachable) {
			t.Fatalf("reason_codes = %#v, want %q", payload.Error.ReasonCodes, toolspkg.ReasonApprovalUnreachable)
		}
	})

	t.Run("Should preserve terminal domain envelopes through hosted MCP calls", func(t *testing.T) {
		t.Parallel()

		registry := newTerminalFailureHostedMCPToolRegistry(t)
		router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
		bind := launchAndBindHostedMCP(t, service, peer, "sess-terminal-failure")

		recorder := postHostedMCPToolCall(t, router, peer, bind.BindID, "compozy__hosted_terminal_failure")
		if recorder.Code != http.StatusConflict {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusConflict, recorder.Body.String())
		}
		var payload contract.TerminalErrorResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("Unmarshal(terminal error response) error = %v; body=%s", err, recorder.Body.String())
		}
		if payload.Error.Code != string(terminalpkg.ErrorCodeLimitReached) || payload.Error.Details == nil ||
			payload.Error.Details.Current == nil || *payload.Error.Details.Current != 3 ||
			payload.Error.Details.Max == nil || *payload.Error.Details.Max != 3 {
			t.Fatalf("terminal error payload = %#v, want limit_reached with current/max 3", payload)
		}
	})
}

// TestHostedMCPJSONRouteErrors owns transport refusals that must remain actionable without exposing backend details.
func TestHostedMCPJSONRouteErrors(t *testing.T) {
	t.Parallel()

	for _, toolID := range []toolspkg.ToolID{toolspkg.ToolIDTerminalRead, toolspkg.ToolIDTerminalExec} {
		t.Run("Should diagnose missing active run for "+toolID.String(), func(t *testing.T) {
			t.Parallel()
			registry, err := toolspkg.NewRegistry()
			if err != nil {
				t.Fatal(err)
			}
			router, service, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
			const sessionID = "sess-terminal-run"
			bind := launchAndBindHostedMCP(t, service, peer, sessionID)
			service.ReleaseRun(sessionID, "run-"+sessionID, 1)
			for _, generation := range []int64{2, 3} {
				recorder := postHostedMCPToolCall(t, router, peer, bind.BindID, toolID.String())
				var payload contract.ErrorPayload
				if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if recorder.Code != http.StatusForbidden ||
					!strings.Contains(payload.Error, "hosted_mcp_run_required") ||
					!strings.Contains(payload.Error, "active prompt turn") {
					t.Fatalf("inactive terminal response status=%d payload=%#v", recorder.Code, payload)
				}
				if err := service.BindRun(t.Context(), sessionID, "run-next", generation); err != nil {
					t.Fatal(err)
				}
				recorder = postHostedMCPToolCall(t, router, peer, bind.BindID, toolID.String())
				toolPayload := decodeHostedMCPToolError(t, recorder)
				if recorder.Code != http.StatusNotFound || toolPayload.Error.Code != toolspkg.ErrorCodeNotFound {
					t.Fatalf("active run did not reach registry: status=%d payload=%#v", recorder.Code, toolPayload)
				}
				service.ReleaseRun(sessionID, "run-next", generation)
			}
		})
	}

	t.Run("Should return actionable Windows requirements on every peer gated route", func(t *testing.T) {
		t.Parallel()
		router, _ := newHostedMCPRouteTestHarness(t)
		for _, route := range []struct{ method, path string }{
			{http.MethodPost, "/bind"}, {http.MethodGet, "/projection"},
			{http.MethodGet, "/projection/stream"}, {http.MethodPost, "/tools/call"},
			{http.MethodPost, "/release"},
		} {
			t.Run("Should diagnose peer inspection for "+route.path, func(t *testing.T) {
				t.Parallel()
				request := httptest.NewRequestWithContext(t.Context(), route.method,
					"/api/internal/hosted-mcp"+route.path, strings.NewReader(`{}`))
				request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), mcppkg.PeerInfo{},
					fmt.Errorf("%w: private diagnostic", mcppkg.ErrWindowsPeerCredentialsUnsupported)))
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, request)
				var payload contract.ErrorPayload
				if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if recorder.Code != http.StatusServiceUnavailable ||
					payload.Code != "windows_peer_credentials_unsupported" ||
					!strings.Contains(payload.Error, "SIO_AF_UNIX_GETPEERPID") ||
					!strings.Contains(payload.Error, "update Windows") ||
					strings.Contains(payload.Error, "private diagnostic") {
					t.Fatalf("peer inspection response status=%d payload=%#v", recorder.Code, payload)
				}
			})
		}
	})

	t.Run("Should expose stable caller-correctable errors without backend details", func(t *testing.T) {
		t.Parallel()

		router, peer := newHostedMCPRouteTestHarness(t)
		for _, tt := range []struct {
			name       string
			method     string
			path       string
			body       string
			statusCode int
			wantError  string
		}{
			{
				name:       "Should report missing session id on bind",
				method:     http.MethodPost,
				path:       "/api/internal/hosted-mcp/bind",
				body:       `{}`,
				statusCode: http.StatusBadRequest,
				wantError:  "hosted_mcp_session_required",
			},
			{
				name:       "Should report missing bind id on projection",
				method:     http.MethodGet,
				path:       "/api/internal/hosted-mcp/projection?bind_id=",
				statusCode: http.StatusBadRequest,
				wantError:  "hosted_mcp_bind_required",
			},
			{
				name:       "Should report missing bind id on tool call",
				method:     http.MethodPost,
				path:       "/api/internal/hosted-mcp/tools/call",
				body:       `{"tool_name":"shell.exec"}`,
				statusCode: http.StatusBadRequest,
				wantError:  "hosted_mcp_bind_required",
			},
			{
				name:       "Should report missing bind id on release",
				method:     http.MethodPost,
				path:       "/api/internal/hosted-mcp/release",
				body:       `{}`,
				statusCode: http.StatusBadRequest,
				wantError:  "hosted_mcp_bind_required",
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				recorder := httptest.NewRecorder()
				request := httptest.NewRequestWithContext(
					t.Context(),
					tt.method,
					tt.path,
					bytes.NewBufferString(tt.body),
				)
				request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
				router.ServeHTTP(recorder, request)

				if recorder.Code != tt.statusCode {
					t.Fatalf("status = %d, want %d; body=%s", recorder.Code, tt.statusCode, recorder.Body.String())
				}
				var payload contract.ErrorPayload
				if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
					t.Fatalf("Unmarshal(error payload) error = %v; body=%s", err, recorder.Body.String())
				}
				if !strings.Contains(payload.Error, tt.wantError) {
					t.Fatalf("error payload = %#v, want %q", payload, tt.wantError)
				}
				if strings.Contains(payload.Error, "hosted-mcp backend error") {
					t.Fatalf("error payload used opaque backend fallback for 4xx: %#v", payload)
				}
			})
		}
	})

	t.Run("Should keep unexpected backend errors redacted", func(t *testing.T) {
		t.Parallel()

		if got := hostedMCPSafeError().Error(); got != errHostedMCPBackend.Error() {
			t.Fatalf("hostedMCPSafeError().Error() = %q, want generic backend error", got)
		}
		if strings.Contains(hostedMCPSafeError().Error(), errors.New("database leaked compozy_claim_secret").Error()) {
			t.Fatal("hostedMCPSafeError leaked backend details")
		}
	})
}

func newHostedMCPRouteTestHarness(t *testing.T) (*gin.Engine, mcppkg.PeerInfo) {
	t.Helper()

	registry, err := toolspkg.NewRegistry()
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	router, _, peer := newHostedMCPRouteTestHarnessWithRegistry(t, registry)
	return router, peer
}

func newHostedMCPRouteTestHarnessWithRegistry(
	t *testing.T,
	registry toolspkg.Registry,
) (*gin.Engine, *mcppkg.HostedService, mcppkg.PeerInfo) {
	t.Helper()

	return newHostedMCPRouteTestHarnessWithConfig(t, &mcppkg.HostedConfig{
		Registry: func() toolspkg.Registry {
			return registry
		},
	}, nil)
}

func newHostedMCPRouteTestHarnessWithConfig(
	t *testing.T,
	config *mcppkg.HostedConfig,
	baseConfig *core.BaseHandlerConfig,
) (*gin.Engine, *mcppkg.HostedService, mcppkg.PeerInfo) {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("Executable() error = %v", err)
	}
	ownedConfig := *config
	ownedConfig.Enabled = true
	ownedConfig.ExpectedBinary = executable
	service, err := mcppkg.NewHostedService(&ownedConfig)
	if err != nil {
		t.Fatalf("NewHostedService() error = %v", err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerHostedMCPRoutes(router.Group("/api"), &Handlers{
		BaseHandlers: core.NewBaseHandlers(baseConfig),
		HostedMCP:    service,
	})
	peer := mcppkg.PeerInfo{
		PID:            os.Getpid(),
		UID:            os.Getuid(),
		GID:            os.Getgid(),
		ExecutablePath: executable,
		Supported:      true,
	}
	return router, service, peer
}

type countingHostedMCPRegistry struct {
	toolspkg.Registry
	listCalls atomic.Int32
	listErr   error
}

func (r *countingHostedMCPRegistry) List(
	ctx context.Context,
	scope toolspkg.Scope,
) ([]toolspkg.ToolView, error) {
	r.listCalls.Add(1)
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.Registry.List(ctx, scope)
}

func launchAndBindHostedMCP(
	t *testing.T,
	service *mcppkg.HostedService,
	peer mcppkg.PeerInfo,
	sessionID string,
) mcppkg.HostedBindResponse {
	t.Helper()

	launch, err := service.Launch(t.Context(), mcppkg.HostedLaunchRequest{
		SessionID:   sessionID,
		WorkspaceID: "ws-tool-errors",
		AgentName:   "coder",
	})
	if err != nil {
		t.Fatalf("HostedService.Launch() error = %v", err)
	}
	if err = service.ArmLaunch(t.Context(), sessionID); err != nil {
		t.Fatalf("HostedService.ArmLaunch() error = %v", err)
	}
	bind, err := service.Bind(t.Context(), mcppkg.HostedBindRequest{
		SessionID: sessionID,
		Nonce:     hostedMCPTestNonce(t, launch.Args),
	}, peer)
	if err != nil {
		t.Fatalf("HostedService.Bind() error = %v", err)
	}
	if err := service.BindRun(t.Context(), sessionID, "run-"+sessionID, 1); err != nil {
		t.Fatalf("HostedService.BindRun() error = %v", err)
	}
	return bind
}

func hostedMCPTestNonce(t *testing.T, args []string) string {
	t.Helper()

	for i := range args {
		if args[i] == "--bind-nonce" && i+1 < len(args) {
			return args[i+1]
		}
	}
	t.Fatalf("launch args = %#v, want --bind-nonce", args)
	return ""
}

func postHostedMCPToolCall(
	t *testing.T,
	router *gin.Engine,
	peer mcppkg.PeerInfo,
	bindID string,
	toolName string,
) *httptest.ResponseRecorder {
	t.Helper()

	body := fmt.Sprintf(`{"bind_id":%q,"tool_name":%q,"input":{}}`, bindID, toolName)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/api/internal/hosted-mcp/tools/call",
		bytes.NewBufferString(body),
	)
	request = request.WithContext(mcppkg.ContextWithPeerInfo(request.Context(), peer, nil))
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeHostedMCPToolError(t *testing.T, recorder *httptest.ResponseRecorder) contract.ToolErrorResponse {
	t.Helper()

	var payload contract.ToolErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("Unmarshal(tool error response) error = %v; body=%s", err, recorder.Body.String())
	}
	if payload.Error.Code == "" {
		t.Fatalf("tool error payload missing code: %#v; body=%s", payload, recorder.Body.String())
	}
	return payload
}

func newDeniedHostedMCPToolRegistry(t *testing.T) toolspkg.Registry {
	t.Helper()

	source := toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: toolspkg.BuiltinSourceOwner}
	descriptor := toolspkg.Descriptor{
		ID:               "compozy__hosted_denied",
		ToolPresentation: toolspkg.NewToolPresentation("Hosted Denied", "", ""),
		Description:      "Denied hosted test tool.",
		InputSchema:      json.RawMessage(`{"type":"object","additionalProperties":false}`),
		OutputSchema:     json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}}}`),
		Backend: toolspkg.BackendRef{
			Kind:       toolspkg.BackendNativeGo,
			NativeName: "hosted_denied",
		},
		Source:          source,
		Visibility:      toolspkg.VisibilityModel,
		Risk:            toolspkg.RiskRead,
		ReadOnly:        true,
		ConcurrencySafe: true,
		Toolsets:        []toolspkg.ToolsetID{toolspkg.ToolsetIDLoops},
	}
	provider, err := toolspkg.NewNativeProvider(source, toolspkg.NativeTool{
		Descriptor: descriptor,
		Call: func(
			context.Context,
			toolspkg.Scope,
			toolspkg.CallRequest,
		) (toolspkg.ToolResult, error) {
			return toolspkg.ToolResult{Structured: json.RawMessage(`{"ok":true}`)}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewNativeProvider() error = %v", err)
	}
	denyPattern, err := toolspkg.ParseToolPattern(descriptor.ID.String())
	if err != nil {
		t.Fatalf("ParseToolPattern() error = %v", err)
	}
	registry, err := toolspkg.NewRegistry(
		toolspkg.WithProviders(provider),
		toolspkg.WithPolicyInputs(toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveAll,
			ApprovalAvailable:    true,
			DenyTools:            []toolspkg.ToolPattern{denyPattern},
		}, toolspkg.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

func newTerminalFailureHostedMCPToolRegistry(t *testing.T) toolspkg.Registry {
	t.Helper()

	source := toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: toolspkg.BuiltinSourceOwner}
	descriptor := toolspkg.Descriptor{
		ID:               "compozy__hosted_terminal_failure",
		ToolPresentation: toolspkg.NewToolPresentation("Hosted Terminal Failure", "", ""),
		Description:      "Terminal failure test tool.",
		InputSchema:      json.RawMessage(`{"type":"object","additionalProperties":false}`),
		OutputSchema:     json.RawMessage(`{"type":"object"}`),
		Backend:          toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "hosted_terminal_failure"},
		Source:           source,
		Visibility:       toolspkg.VisibilityModel,
		Risk:             toolspkg.RiskRead,
		ReadOnly:         true,
		ConcurrencySafe:  true,
		Toolsets:         []toolspkg.ToolsetID{toolspkg.ToolsetIDLoops},
	}
	provider, err := toolspkg.NewNativeProvider(source, toolspkg.NativeTool{
		Descriptor: descriptor,
		Call: func(context.Context, toolspkg.Scope, toolspkg.CallRequest) (toolspkg.ToolResult, error) {
			return toolspkg.ToolResult{}, &terminalpkg.Error{
				Code: terminalpkg.ErrorCodeLimitReached, Message: "terminal limit reached",
				Current: 3, Max: 3, Err: terminalpkg.ErrLimitReached,
			}
		},
	})
	if err != nil {
		t.Fatalf("NewNativeProvider() error = %v", err)
	}
	registry, err := toolspkg.NewRegistry(toolspkg.WithProviders(provider))
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

func newApprovalRequiredHostedMCPToolRegistry(t *testing.T) toolspkg.Registry {
	t.Helper()

	source := toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: toolspkg.BuiltinSourceOwner}
	descriptor := toolspkg.Descriptor{
		ID:               "compozy__hosted_approval",
		ToolPresentation: toolspkg.NewToolPresentation("Hosted Approval", "", ""),
		Description:      "Approval-gated hosted test tool.",
		InputSchema:      json.RawMessage(`{"type":"object","additionalProperties":false}`),
		OutputSchema:     json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}}}`),
		Backend:          toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "hosted_approval"},
		Source:           source,
		Visibility:       toolspkg.VisibilityModel,
		Risk:             toolspkg.RiskMutating,
		ConcurrencySafe:  true,
		Toolsets:         []toolspkg.ToolsetID{toolspkg.ToolsetIDLoops},
	}
	provider, err := toolspkg.NewNativeProvider(source, toolspkg.NativeTool{
		Descriptor: descriptor,
		Call: func(
			context.Context,
			toolspkg.Scope,
			toolspkg.CallRequest,
		) (toolspkg.ToolResult, error) {
			return toolspkg.ToolResult{Structured: json.RawMessage(`{"ok":true}`)}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewNativeProvider() error = %v", err)
	}
	registry, err := toolspkg.NewRegistry(
		toolspkg.WithProviders(provider),
		toolspkg.WithPolicyInputs(toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveReads,
			ApprovalAvailable:    true,
		}, toolspkg.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

func newCompactionFailureHostedMCPToolRegistry(t *testing.T, code toolspkg.ErrorCode) toolspkg.Registry {
	t.Helper()
	source := toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: toolspkg.BuiltinSourceOwner}
	provider, err := toolspkg.NewNativeProvider(source, toolspkg.NativeTool{
		Descriptor: toolspkg.Descriptor{
			ID:               toolspkg.ToolIDSessionCompact,
			ToolPresentation: toolspkg.NewToolPresentation("Compact", "", ""),
			Description:      "Compaction refusal test tool.",
			InputSchema:      json.RawMessage(`{"type":"object"}`),
			Backend:          toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "session_compact"},
			Source:           source, Visibility: toolspkg.VisibilityModel, Risk: toolspkg.RiskRead, ReadOnly: true,
		},
		Call: func(context.Context, toolspkg.Scope, toolspkg.CallRequest) (toolspkg.ToolResult, error) {
			return toolspkg.ToolResult{}, toolspkg.NewToolError(code, toolspkg.ToolIDSessionCompact,
				"backend compozy_claim_secret", toolspkg.ErrToolConflict)
		},
	})
	if err != nil {
		t.Fatalf("NewNativeProvider() error = %v", err)
	}
	registry, err := toolspkg.NewRegistry(toolspkg.WithProviders(provider))
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}
