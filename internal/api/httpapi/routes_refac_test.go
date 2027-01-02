package httpapi

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apispec "github.com/compozy/compozy/internal/api/spec"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/gin-gonic/gin"
)

func TestHandlerBoundHostReachesCore(t *testing.T) {
	t.Parallel()
	cfg := &handlerConfig{
		boundHost: "127.0.0.1:4321",
		config:    compozyconfig.Config{HTTP: compozyconfig.HTTPConfig{Host: "localhost"}},
	}
	handlers := newHandlers(cfg)
	if handlers.boundHost != handlerBoundHost(cfg) || handlers.Config.HTTP.Host != handlers.boundHost {
		t.Fatalf("bound host %q, core host %q", handlers.boundHost, handlers.Config.HTTP.Host)
	}
}

type phoneDayCards struct {
	agentinstance.InstanceStore
	revision int64
}

func (r *phoneDayCards) Get(_ context.Context, id string) (agentinstance.Instance, error) {
	return agentinstance.Instance{ID: id, ProfileID: store.DefaultProfileID}, nil
}

func (r *phoneDayCards) ListDayCards(_ context.Context, id string, _ int) ([]agentinstance.DayCard, error) {
	return []agentinstance.DayCard{{InstanceID: id, Day: "2027-01-01", Revision: r.revision}}, nil
}

// UT-039. Safety Invariants 5, 11 and 20.
// The HTTP route table owns scope enforcement and remote rejection before the SPA.
func TestRemoteOperatorRoutes(t *testing.T) {
	t.Run("Should allow a settings token to read but not change the provider proxy", func(t *testing.T) {
		t.Parallel()
		handler := NewRemoteOperatorHandler(
			false,
			WithProviderProxyService(
				providerproxy.New(providerproxy.Options{Config: compozyconfig.DefaultProviderProxyConfig()}),
			),
		)
		settings := apitestutil.RemoteRequestContext(t, remoteproto.ScopeSettings)
		restricted := apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
		for _, tc := range []struct {
			name           string
			ctx            context.Context
			method, suffix string
			want           int
			wantCode       string
		}{
			{"Should allow settings token GET", settings, http.MethodGet, "", http.StatusOK, ""},
			{"Should deny sessions token GET", restricted, http.MethodGet, "", http.StatusForbidden, "remote_scope_denied"},
			{
				"Should deny remote PUT",
				settings,
				http.MethodPut,
				"",
				http.StatusForbidden,
				providerproxy.ProblemCodeOperatorOnly,
			},
			{
				"Should deny remote PATCH",
				settings,
				http.MethodPatch,
				"",
				http.StatusForbidden,
				providerproxy.ProblemCodeOperatorOnly,
			},
			{
				"Should deny remote DELETE",
				settings,
				http.MethodDelete,
				"",
				http.StatusForbidden,
				providerproxy.ProblemCodeOperatorOnly,
			},
			{
				"Should deny remote POST check",
				settings,
				http.MethodPost,
				"/check",
				http.StatusForbidden,
				providerproxy.ProblemCodeOperatorOnly,
			},
			{
				"Should deny remote POST account recheck",
				settings,
				http.MethodPost,
				"/accounts/acc_1/recheck",
				http.StatusForbidden,
				providerproxy.ProblemCodeOperatorOnly,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reply := httptest.NewRecorder()
				handler.ServeHTTP(
					reply,
					httptest.NewRequestWithContext(tc.ctx, tc.method, "/api/provider-proxy"+tc.suffix, http.NoBody),
				)
				if reply.Code != tc.want {
					t.Fatalf("%s%s returned %d, want %d", tc.method, tc.suffix, reply.Code, tc.want)
				}
				if tc.wantCode != "" {
					var payload contract.ErrorPayload
					if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil {
						t.Fatalf("decode error payload: %v", err)
					}
					if payload.Code != tc.wantCode {
						t.Fatalf("error code = %q, want %q", payload.Code, tc.wantCode)
					}
				}
			})
		}
	})
	t.Run("Should require a declared scope on every mounted operator route", func(t *testing.T) {
		t.Parallel()
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		routes := router.Routes()
		if len(routes) == 0 {
			t.Fatal("the tunnel has no operator routes")
		}
		for _, route := range routes {
			parts := strings.Split(route.Path, "/")
			for i, part := range parts {
				if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
					parts[i] = "fixture"
				}
			}
			path := strings.Join(parts, "/")
			if err := remotehost.OperatorRouteRejection(path, false); err != nil {
				t.Fatalf("registered a forbidden route %s %s", route.Method, route.Path)
			}
			if route.Path == contract.RemoteAgentReachPath {
				// This route needs a verified device but no scope.
				expectRemoteRouteError(t, router, route.Method, path, http.StatusForbidden, "remote_caller_invalid")
				continue
			}
			if route.Path == "/api/tools/:id/invoke" {
				path = "/api/tools/compozy__session_list/invoke"
			}
			payload := expectRemoteRouteError(
				t,
				router,
				route.Method,
				path,
				http.StatusForbidden,
				"remote_scope_denied",
			)
			if !remoteproto.Scope(payload.Details["scope"]).Valid() {
				t.Fatalf("scope for %s %s is missing or invalid: %+v", route.Method, route.Path, payload)
			}
		}
	})

	t.Run("Should refuse every route outside the mobile operation set for a phone", func(t *testing.T) {
		t.Parallel()
		// IT-030. Safety Invariant 3: a new route without a mobile decision fails this walk.
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		registered := make(map[string]bool)
		for _, route := range router.Routes() {
			registered[route.Method+" "+route.Path] = true
			if _, admitted := remotehost.MobileOperationFor(route.Method, route.Path); admitted {
				continue
			}
			path := remoteRouteFixturePath(route.Path)
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, httptest.NewRequestWithContext(phone, route.Method, path, http.NoBody))
			var payload contract.ErrorPayload
			if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil ||
				reply.Code != http.StatusForbidden || payload.Code != "operation_not_allowed_for_device_kind" {
				t.Fatalf("phone %s %s = HTTP %d %s, want 403 operation_not_allowed_for_device_kind",
					route.Method, route.Path, reply.Code, reply.Body)
			}
		}
		for _, op := range remotehost.MobileOperations {
			if !registered[op.Method+" "+op.Route] {
				t.Fatalf("mobile operation %s %s is not registered on the remote router", op.Method, op.Route)
			}
		}
	})

	t.Run("Should admit only scoped phone reads of the current day card [IT-033]", func(t *testing.T) {
		t.Parallel()
		cards := &phoneDayCards{revision: 1}
		handlers := newHandlers(nil)
		handlers.AgentInstances = &core.AgentInstanceAPI{Store: cards}
		router := newRemoteOperatorRouter(handlers, false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		read := func(query string) *httptest.ResponseRecorder {
			t.Helper()
			response := httptest.NewRecorder()
			router.ServeHTTP(
				response,
				httptest.NewRequestWithContext(phone, http.MethodGet, "/api/agent-instances/a/day-cards"+query, nil),
			)
			return response
		}
		for _, revision := range []int64{1, 2} {
			cards.revision = revision
			res := read("?limit=1")
			var result contract.AgentInstanceDayCardsResponse
			err := json.Unmarshal(res.Body.Bytes(), &result)
			if err != nil || res.Code != http.StatusOK || len(result.DayCards) != 1 ||
				result.DayCards[0].Revision != revision || result.DayCards[0].InstanceID != "a" {
				t.Fatalf("day card %d: %d %s (%v)", revision, res.Code, res.Body, err)
			}
		}
		for _, tc := range []struct{ query, code string }{
			{"?unknown=true", "field_not_allowed_for_device_kind"},
			{"", "remote_scope_denied"},
		} {
			if tc.query == "" {
				principal, ok := remotehost.PrincipalFromContext(phone)
				if !ok {
					t.Fatal("missing phone principal")
				}
				delete(principal.Scopes, remoteproto.ScopeSessions)
			}
			res := read(tc.query)
			var problem contract.ErrorPayload
			if err := json.Unmarshal(
				res.Body.Bytes(),
				&problem,
			); err != nil || res.Code != http.StatusForbidden ||
				problem.Code != tc.code {
				t.Fatalf("expected %s, got %d %s (%v)", tc.code, res.Code, res.Body, err)
			}
		}
	})

	t.Run("Should pass the query and the body of a phone request to the mobile gate", func(t *testing.T) {
		t.Parallel()
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		const path = "/api/workspaces/ws/sessions/sess"
		for _, refused := range []struct{ method, path, body, field string }{
			{http.MethodPatch, "/api/settings/always-on", `{"config":{"inspection":[]}}`, "config.inspection"},
			{http.MethodPatch, "/api/settings/always-on", `{"config":{"monthly_token_limit":0}}`, "config.monthly_token_limit"},
			{http.MethodGet, path + "/changes?reveal=true", "", "reveal"},
			{http.MethodPut, path + "/runtime", `{"runtime":{"acp_options":[]}}`, "runtime.acp_options"},
		} {
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, httptest.NewRequestWithContext(
				phone, refused.method, refused.path, strings.NewReader(refused.body),
			))
			var payload contract.ErrorPayload
			if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil ||
				reply.Code != http.StatusForbidden || payload.Code != "field_not_allowed_for_device_kind" ||
				payload.Field != refused.field {
				t.Fatalf("phone %s %s = HTTP %d %s, want 403 for the field %s",
					refused.method, refused.path, reply.Code, reply.Body, refused.field)
			}
		}
	})

	t.Run("Should admit a phone to a transcript without the bytes of tool images", func(t *testing.T) {
		t.Parallel()
		const imageBytes = "c2NyZWVuc2hvdC1ieXRlcw=="
		manager := &stubSessionManager{
			TranscriptPageFn: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
				return transcript.Page{Entries: []transcript.Entry{{Message: transcript.UIMessage{
					ID: "turn-1", Role: transcript.UIRoleAssistant,
					Parts: []transcript.UIMessagePart{{
						Type: "tool-Read", ToolCallID: "call-1", State: "output-available",
						Output: []byte(`{"raw":{"raw_output":[{"type":"image","mimeType":"image/png","data":"` +
							imageBytes + `"}]}}`),
					}},
				}}}}, nil
			},
		}
		router := newRemoteOperatorRouter(newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t)), false)
		for _, caller := range []struct {
			name  string
			ctx   context.Context
			bytes bool
		}{
			{"phone", apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions), false},
			{"desktop", apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions), true},
		} {
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, httptest.NewRequestWithContext(
				caller.ctx, http.MethodGet, "/api/workspaces/ws-workspace/sessions/sess-a/transcript", http.NoBody,
			))
			body := reply.Body.String()
			if reply.Code != http.StatusOK || !strings.Contains(body, `"mimeType":"image/png"`) ||
				strings.Contains(body, imageBytes) != caller.bytes {
				t.Fatalf("%s transcript = HTTP %d %s, want image bytes %t", caller.name, reply.Code, body, caller.bytes)
			}
		}
	})

	t.Run("Should compress a transcript for each remote caller that accepts gzip", func(t *testing.T) {
		t.Parallel()
		text := strings.Repeat("One line of a long answer. ", 200)
		manager := &stubSessionManager{
			TranscriptPageFn: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
				return transcript.Page{Entries: []transcript.Entry{{Message: transcript.UIMessage{
					ID: "turn-1", Role: transcript.UIRoleAssistant,
					Parts: []transcript.UIMessagePart{{Type: "text", Text: text}},
				}}}}, nil
			},
		}
		router := newRemoteOperatorRouter(newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t)), false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		desktop := apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
		read := func(ctx context.Context, path, encoding string) *httptest.ResponseRecorder {
			request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, http.NoBody)
			request.Header.Set("Accept-Encoding", encoding)
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, request)
			return reply
		}
		const path = "/api/workspaces/ws-workspace/sessions/sess-a/transcript"
		plain := read(phone, path, "")
		if plain.Code != http.StatusOK || plain.Header().Get("Content-Encoding") != "" ||
			!strings.Contains(plain.Body.String(), text) {
			t.Fatalf("phone transcript = HTTP %d %v %s, want the plain page", plain.Code, plain.Header(), plain.Body)
		}
		for _, reply := range []*httptest.ResponseRecorder{
			read(desktop, path, ""), read(phone, path, "gzip;q=0"),
		} {
			if reply.Header().Get("Content-Encoding") != "" || reply.Body.String() != plain.Body.String() {
				t.Fatalf("transcript = %v %s, want the plain page", reply.Header(), reply.Body)
			}
		}
		for name, caller := range map[string]context.Context{"phone": phone, "desktop": desktop} {
			compressed := read(caller, path, "gzip, deflate, br")
			if compressed.Code != http.StatusOK || compressed.Header().Get("Content-Encoding") != "gzip" ||
				compressed.Header().Get("Vary") != "Accept-Encoding" || compressed.Body.Len() >= plain.Body.Len()/2 {
				t.Fatalf("%s: compressed transcript = HTTP %d %v, %d bytes of %d",
					name, compressed.Code, compressed.Header(), compressed.Body.Len(), plain.Body.Len())
			}
			reader, err := gzip.NewReader(compressed.Body)
			if err != nil {
				t.Fatalf("%s: gzip.NewReader() error = %v", name, err)
			}
			decoded, err := io.ReadAll(reader)
			if err != nil || string(decoded) != plain.Body.String() {
				t.Fatalf("%s: decoded transcript = %s, error %v, want the plain page", name, decoded, err)
			}
		}
		refused := read(phone, path+"?limit=x", "gzip")
		if refused.Code != http.StatusBadRequest || refused.Header().Get("Content-Encoding") != "" {
			t.Fatalf("small refusal = HTTP %d %v, want a plain 400", refused.Code, refused.Header())
		}
	})

	t.Run("Should send a byte range of a JSON file without compression", func(t *testing.T) {
		t.Parallel()
		content := strings.Repeat(`{"line":"value"}`, 400)
		router := gin.New()
		router.Use(remoteCompression(nil))
		router.GET("/file.json", func(c *gin.Context) {
			c.Header("Content-Type", "application/json")
			http.ServeContent(c.Writer, c.Request, "file.json", time.Time{}, strings.NewReader(content))
		})
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/file.json", http.NoBody)
		request.Header.Set("Accept-Encoding", "gzip")
		request.Header.Set("Range", "bytes=16-4111")
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, request)
		if reply.Code != http.StatusPartialContent || reply.Header().Get("Content-Encoding") != "" ||
			reply.Body.String() != content[16:4112] {
			t.Fatalf("range = HTTP %d %v, %d bytes, want the 4096 plain bytes",
				reply.Code, reply.Header(), reply.Body.Len())
		}
	})

	t.Run("Should deliver each compressed stream event before the next one", func(t *testing.T) {
		t.Parallel()
		router := gin.New()
		router.Use(remoteCompression(nil))
		next := make(chan struct{})
		router.GET("/stream", func(c *gin.Context) {
			writer, err := core.PrepareSSE(c)
			if err != nil {
				t.Errorf("PrepareSSE() error = %v", err)
				return
			}
			for sequence := 1; sequence <= 2; sequence++ {
				if err := core.WriteSSE(writer, core.SSEMessage{ID: strconv.Itoa(sequence), Data: "x"}); err != nil {
					t.Errorf("WriteSSE(%d) error = %v", sequence, err)
					return
				}
				select {
				case <-next:
				case <-c.Request.Context().Done():
					return
				}
			}
		})
		caller := apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
		server := httptest.NewUnstartedServer(router)
		server.Config.BaseContext = func(net.Listener) context.Context { return caller }
		server.Start()
		t.Cleanup(server.Close)
		// A lost flush blocks both sides, so the deadline turns it into a failure of this test.
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		t.Cleanup(cancel)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/stream", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		// The client of the bridge also lets the transport ask for gzip and decode it.
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatalf("GET /stream error = %v", err)
		}
		t.Cleanup(func() {
			if err := response.Body.Close(); err != nil {
				t.Errorf("close stream: %v", err)
			}
		})
		if !response.Uncompressed {
			t.Fatalf("stream headers = %v, want a compressed stream", response.Header)
		}
		frames := bufio.NewReader(response.Body)
		for _, want := range []string{"id: 1\ndata: \"x\"\n\n", "id: 2\ndata: \"x\"\n\n"} {
			if frame := readExtensionSSEFrame(t, frames); frame != want {
				t.Fatalf("stream frame = %q, want %q", frame, want)
			}
			select {
			case next <- struct{}{}:
			case <-ctx.Done():
				t.Fatalf("the stream handler left before event %q", want)
			}
		}
	})

	t.Run("Should gate session controls and checkpoint recovery on their declared scopes", func(t *testing.T) {
		t.Parallel()
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		routes := map[string]remoteproto.Scope{
			http.MethodGet + " /api/workspaces/ws/sessions/sess/checkpoints":     remoteproto.ScopeSessions,
			http.MethodPost + " /api/workspaces/ws/sessions/sess/rewind/preview": remoteproto.ScopeSessions,
			http.MethodPost + " /api/workspaces/ws/sessions/sess/rewind":         remoteproto.ScopeSessions,
			http.MethodPost + " /api/workspaces/ws/checkpoints/recover":          remoteproto.ScopeFilesW,
			http.MethodGet + " /api/cmd-palette/view-sessions/fixture/stream":    remoteproto.ScopeSessions,
			http.MethodPost + " /api/cmd-palette/view-sessions/fixture/events":   remoteproto.ScopeSessions,
			http.MethodDelete + " /api/cmd-palette/view-sessions/fixture":        remoteproto.ScopeSessions,
			http.MethodPost + " /api/cmd-palette/views/fixture/open":             remoteproto.ScopeSettings,
			http.MethodGet + " /api/sessions/agent-choices":                      remoteproto.ScopeSessions,
			http.MethodGet + " /api/agents":                                      remoteproto.ScopeSettings,
			http.MethodGet + " /api/agent-instances":                             remoteproto.ScopeSettings,

			http.MethodGet + " /api/settings/project-declarations":                    remoteproto.ScopeSettings,
			http.MethodPut + " /api/settings/project-declarations/deploy/approval":    remoteproto.ScopeSettings,
			http.MethodDelete + " /api/settings/project-declarations/deploy/approval": remoteproto.ScopeSettings,
		}
		for route, want := range routes {
			method, path, _ := strings.Cut(route, " ")
			payload := expectRemoteRouteError(t, router, method, path, http.StatusForbidden, "remote_scope_denied")
			if got := remoteproto.Scope(payload.Details["scope"]); got != want {
				t.Fatalf("scope for %s = %q, want %q", route, got, want)
			}
		}
	})

	t.Run("Should reject excluded routes before the SPA can serve them", func(t *testing.T) {
		t.Parallel()
		for _, browser := range []bool{false, true} {
			router := newRemoteOperatorRouter(newHandlers(nil), browser)
			router.NoRoute(func(c *gin.Context) { c.String(http.StatusOK, "SPA fixture") })
			expectRemoteRouteError(t, router, http.MethodGet, "/api/account/x", http.StatusNotFound, "route_not_remote")
			expectRemoteRouteError(t, router, http.MethodGet, "/api/computers", http.StatusNotFound, "route_not_remote")
			expectRemoteRouteError(t, router, http.MethodPost, "/api/agent/tasks/claim-next",
				http.StatusNotFound, "route_not_remote")
			// A preview URL has no device sign-in behind it, so the tunnel neither mints nor reads one.
			for _, route := range []string{
				"/api/workspaces/ws/files/previews", "/api/workspaces/ws/worktrees/wt/files/previews",
			} {
				expectRemoteRouteError(t, router, http.MethodPost, route, http.StatusNotFound, "route_not_remote")
			}
			expectRemoteRouteError(t, router, http.MethodGet, contract.FilePreviewPathPrefix+"token/docs/a.html",
				http.StatusNotFound, "route_not_remote")
			// A project file can end in the segments of a mint route and stays readable.
			for _, route := range []string{
				"/api/workspaces/ws/files/raw/files/previews",
				"/api/workspaces/ws/worktrees/wt/files/raw/files/previews",
			} {
				expectRemoteRouteError(t, router, http.MethodGet, route, http.StatusForbidden, "remote_scope_denied")
			}
			code := "remote_bridge_not_transitive"
			if browser {
				code = "remote_bridge_browser_denied"
			}
			expectRemoteRouteError(t, router, http.MethodGet, "/c/cmp_x/api/sessions", http.StatusForbidden, code)
		}
	})

	t.Run("Should panic at registration when a remote group lacks a scope", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if recovered := recover(); recovered != "invariant: remote route group requires a declared scope" {
				t.Fatalf("registration panic = %v", recovered)
			}
		}()
		NewRemoteRoutes(func(routes *RemoteRoutes) {
			routes.Group("/api/fixture", "").GET("", func(c *gin.Context) { c.Status(http.StatusOK) })
		})
	})
}

func remoteRouteFixturePath(route string) string {
	if route == "/api/tools/:id/invoke" {
		return "/api/tools/compozy__session_list/invoke"
	}
	parts := strings.Split(route, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
			parts[i] = "fixture"
		}
	}
	return strings.Join(parts, "/")
}

func expectRemoteRouteError(
	t *testing.T, handler http.Handler, method, path string, status int, code string,
) contract.ErrorPayload {
	t.Helper()
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
	var payload contract.ErrorPayload
	if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil || reply.Code != status || payload.Code != code {
		t.Fatalf("%s %s = HTTP %d %s, want HTTP %d %s", method, path, reply.Code, reply.Body, status, code)
	}
	return payload
}

func TestHTTPAgentKernelRoutesMatchDocumentedSpecOperations(t *testing.T) {
	t.Run("Should register every HTTP agent operation in the spec", func(t *testing.T) {
		t.Parallel()

		engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)))

		got := registeredHTTPAgentKernelRoutes(engine.Routes())
		want := documentedHTTPAgentKernelRoutes()
		if !slices.Equal(got, want) {
			t.Fatalf("HTTP agent routes = %v, want documented agent routes %v", got, want)
		}
	})
}

func registeredHTTPAgentKernelRoutes(routes gin.RoutesInfo) []string {
	filtered := make([]string, 0)
	for _, route := range routes {
		if isHTTPAgentKernelRoute(route.Path) {
			filtered = append(filtered, route.Method+" "+route.Path)
		}
	}
	slices.Sort(filtered)
	return filtered
}

func documentedHTTPAgentKernelRoutes() []string {
	routes := make([]string, 0)
	for _, operation := range apispec.Operations() {
		if !slices.Contains(operation.Transports, apispec.TransportHTTP) {
			continue
		}
		if !isHTTPAgentKernelRoute(operation.Path) {
			continue
		}
		routes = append(routes, operation.Method+" "+normalizeHTTPAgentSpecRoutePath(operation.Path))
	}
	slices.Sort(routes)
	return routes
}

func isHTTPAgentKernelRoute(routePath string) bool {
	return routePath == "/api/agent" || strings.HasPrefix(routePath, "/api/agent/")
}

func normalizeHTTPAgentSpecRoutePath(routePath string) string {
	parts := strings.Split(routePath, "/")
	for index, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") && len(part) > 2 {
			parts[index] = ":" + part[1:len(part)-1]
		}
	}
	return strings.Join(parts, "/")
}
