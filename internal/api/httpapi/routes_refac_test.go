package httpapi

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	apispec "github.com/compozy/compozy/internal/api/spec"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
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

// UT-039. Safety Invariants 5, 11 and 20.
// The HTTP route table owns scope enforcement and remote rejection before the SPA.
func TestRemoteOperatorRoutes(t *testing.T) {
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

	t.Run("Should pass the query and the body of a phone request to the mobile gate", func(t *testing.T) {
		t.Parallel()
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		const path = "/api/workspaces/ws/sessions/sess"
		for _, refused := range []struct{ method, path, body, field string }{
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
