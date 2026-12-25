package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/requestorigin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/gin-gonic/gin"
)

func TestCanonicalHostNormalizesBoundHostPorts(t *testing.T) {
	t.Run("Should normalize TCP host port forms", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name     string
			raw      string
			want     string
			loopback bool
			wildcard bool
		}{
			{name: "Should normalize loopback IPv4", raw: "127.0.0.1:2123", want: "127.0.0.1", loopback: true},
			{name: "Should normalize loopback name", raw: "localhost:2123", want: "localhost", loopback: true},
			{name: "Should normalize loopback IPv6", raw: "[::1]:2123", want: "::1", loopback: true},
			{name: "Should normalize loopback URL", raw: "http://127.0.0.1:2123", want: "127.0.0.1", loopback: true},
			{name: "Should normalize wildcard IPv4", raw: "0.0.0.0:2123", want: "0.0.0.0", wildcard: true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				got := requestorigin.CanonicalHost(tt.raw)
				if got != tt.want {
					t.Fatalf("requestorigin.CanonicalHost(%q) = %q, want %q", tt.raw, got, tt.want)
				}
				if requestorigin.IsLoopbackHost(got) != tt.loopback {
					t.Fatalf(
						"requestorigin.IsLoopbackHost(%q) = %v, want %v",
						got,
						requestorigin.IsLoopbackHost(got),
						tt.loopback,
					)
				}
				if requestorigin.IsWildcardHost(got) != tt.wildcard {
					t.Fatalf(
						"requestorigin.IsWildcardHost(%q) = %v, want %v",
						got,
						requestorigin.IsWildcardHost(got),
						tt.wildcard,
					)
				}
			})
		}
	})
}

func TestCORSMiddlewareAllowsPatchPreflight(t *testing.T) {
	t.Run("Should advertise PATCH for API preflight", func(t *testing.T) {
		t.Parallel()

		engine := gin.New()
		engine.Use(corsMiddleware("127.0.0.1:2123"))
		engine.OPTIONS("/api/settings/general", func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodOptions,
			"/api/settings/general",
			http.NoBody,
		)
		request.Host = "127.0.0.1:2123"
		request.Header.Set("Origin", "http://127.0.0.1:2123")
		request.Header.Set("Access-Control-Request-Method", http.MethodPatch)
		request.Header.Set("Access-Control-Request-Headers", "Cache-Control")

		engine.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusNoContent, recorder.Body.String())
		}
		if got := recorder.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, http.MethodPatch) {
			t.Fatalf("Access-Control-Allow-Methods = %q, want it to include %q", got, http.MethodPatch)
		}
		if got, want := recorder.Header().Get("Access-Control-Allow-Origin"), "http://127.0.0.1:2123"; got != want {
			t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, want)
		}
		if got := recorder.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Cache-Control") {
			t.Fatalf("refresh header not allowed: %q", got)
		}
		if got := recorder.Body.String(); got != "" {
			t.Fatalf("body = %q, want empty body", got)
		}
	})
}

func TestCORSMiddlewareRejectsReboundRequestHost(t *testing.T) {
	t.Run("Should reject matching attacker controlled Host and Origin on a loopback bind", func(
		t *testing.T,
	) {
		t.Parallel()

		engine := gin.New()
		engine.Use(corsMiddleware("127.0.0.1:2123"))
		engine.GET("/api/status", func(c *gin.Context) { c.Status(http.StatusNoContent) })

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"http://evil.example:2123/api/status",
			http.NoBody,
		)
		request.Host = "evil.example:2123"
		request.Header.Set("Origin", "http://evil.example:2123")
		engine.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusForbidden {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				recorder.Code,
				http.StatusForbidden,
				recorder.Body.String(),
			)
		}
		var payload contract.ErrorPayload
		decodeJSONResponse(t, recorder, &payload)
		if payload.Error != errOriginNotAllowed.Error() {
			t.Fatalf("error = %q, want %q", payload.Error, errOriginNotAllowed.Error())
		}
	})
}

func TestBrowserRequestProtectionRouteBoundary(t *testing.T) {
	t.Parallel()

	for _, method := range []string{
		http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodTrace,
	} {
		t.Run("Should reject a foreign Host without browser metadata on "+method+" [UT-046]", func(t *testing.T) {
			t.Parallel()
			for _, guard := range []gin.HandlerFunc{
				corsMiddleware("127.0.0.1:2123"),
				browserRequestProtectionMiddleware("[::1]:2123"),
			} {
				engine := gin.New()
				engine.Use(guard)
				engine.Handle(method, "/api/status", func(c *gin.Context) { c.Status(http.StatusNoContent) })
				req := httptest.NewRequestWithContext(t.Context(), method, "/api/status", http.NoBody)
				req.Host = "evil.example:2123"
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, req)
				if response.Code != http.StatusForbidden {
					t.Fatalf("%s status = %d, want 403", method, response.Code)
				}
				var payload contract.ErrorPayload
				decodeJSONResponse(t, response, &payload)
				if payload.Error != errRequestHostNotAllowed.Error() {
					t.Fatalf("%s error = %q", method, payload.Error)
				}
			}
		})
	}

	for _, host := range []string{"localhost:2123", "127.0.0.1:2123", "[::1]:2123"} {
		t.Run("Should accept the configured request target "+host, func(t *testing.T) {
			t.Parallel()
			engine := gin.New()
			engine.Use(corsMiddleware("127.0.0.1:2123"), browserRequestProtectionMiddleware("127.0.0.1:2123"))
			engine.GET("/api/status", func(c *gin.Context) { c.Status(http.StatusNoContent) })
			response := performRequest(t, engine, http.MethodGet, "http://"+host+"/api/status", nil)
			if response.Code != http.StatusNoContent {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
		})
	}

	t.Run("Should reject cross-site unsafe requests on ordinary API routes", func(t *testing.T) {
		t.Parallel()

		engine := newTestRouter(
			t,
			newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)),
		)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"http://127.0.0.1/api/workspaces/resolve",
			strings.NewReader(`{}`),
		)
		request.Host = "127.0.0.1"
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				recorder.Code,
				http.StatusForbidden,
				recorder.Body.String(),
			)
		}
	})

	t.Run("Should reject same-site browser metadata for an unapproved request Host", func(
		t *testing.T,
	) {
		t.Parallel()

		handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		engine := gin.New()
		RegisterRoutes(engine, handlers)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"http://evil.example/api/workspaces/resolve",
			strings.NewReader(`{}`),
		)
		request.Host = "evil.example"
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				recorder.Code,
				http.StatusForbidden,
				recorder.Body.String(),
			)
		}
	})

	t.Run("Should allow same-origin browser metadata for a loopback request Host", func(t *testing.T) {
		t.Parallel()

		handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		engine := gin.New()
		RegisterRoutes(engine, handlers)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"http://127.0.0.1/api/workspaces/resolve",
			strings.NewReader(`{}`),
		)
		request.Host = "127.0.0.1"
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		engine.ServeHTTP(recorder, request)
		if recorder.Code == http.StatusForbidden {
			t.Fatalf(
				"same-origin request status = %d, want route handler response; body=%s",
				recorder.Code,
				recorder.Body.String(),
			)
		}
	})

	t.Run("Should leave public webhooks outside browser CSRF middleware", func(t *testing.T) {
		t.Parallel()

		handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		engine := gin.New()
		RegisterRoutes(engine, handlers)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"http://127.0.0.1/api/webhooks/global/missing",
			http.NoBody,
		)
		request.Host = "127.0.0.1"
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		engine.ServeHTTP(recorder, request)
		if recorder.Code == http.StatusForbidden {
			t.Fatalf(
				"public webhook status = %d, want route handler response; body=%s",
				recorder.Code,
				recorder.Body.String(),
			)
		}
	})

	// Cross-origin protection admits every GET, so Fetch Metadata fences the reads. Only the return of an
	// MCP sign-in and a preview page, which has an opaque origin, answer a read from another site.
	t.Run("Should refuse each read that another site started", func(t *testing.T) {
		t.Parallel()

		handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		engine := newTestRouter(t, handlers)
		reads := 0
		for _, route := range engine.Routes() {
			if route.Method != http.MethodGet || route.Path == "/api/mcp/oauth/callback" ||
				route.Path == core.FilePreviewRoute {
				continue
			}
			reads++
			segments := strings.Split(route.Path, "/")
			for index, segment := range segments {
				if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
					segments[index] = "ws"
				}
			}
			for _, site := range []string{"cross-site", "same-site"} {
				response := performRequestWithHeaders(t, engine, http.MethodGet, strings.Join(segments, "/"), nil,
					map[string]string{"Sec-Fetch-Site": site})
				if response.Code != http.StatusForbidden ||
					!strings.Contains(response.Body.String(), errCrossSiteRequestForbidden.Error()) {
					t.Errorf("GET %s from a %s page = %d %s", route.Path, site, response.Code, response.Body)
				}
			}
		}
		if reads == 0 {
			t.Fatal("the router registered no read")
		}

		callback := performRequestWithHeaders(t, engine, http.MethodGet, "/api/mcp/oauth/callback", nil,
			map[string]string{"Sec-Fetch-Site": "cross-site"})
		if strings.Contains(callback.Body.String(), errCrossSiteRequestForbidden.Error()) {
			t.Fatalf("the return of an MCP sign-in = %d %s", callback.Code, callback.Body)
		}
		remote := performRequestWithHeaders(t, newRemoteOperatorRouter(handlers, false), http.MethodGet,
			"/api/workspaces/ws/files/raw/docs/a.png", nil, map[string]string{"Sec-Fetch-Site": "cross-site"})
		if remote.Code != http.StatusForbidden ||
			!strings.Contains(remote.Body.String(), errCrossSiteRequestForbidden.Error()) {
			t.Fatalf("remote file bytes from another site = %d %s", remote.Code, remote.Body)
		}
		assertBrowserIsolationHeaders(t, remote.Header())
	})

	t.Run("Should serve file bytes to the app and to a typed address", func(t *testing.T) {
		t.Parallel()

		handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		engine := gin.New()
		RegisterRoutes(engine, handlers)
		for _, route := range []string{
			"/api/workspaces/ws/files/raw/docs/a.png",
			"/api/workspaces/ws/worktrees/wt/files/raw/docs/a.png",
			"/api/workspaces/ws/sessions/sess/files/raw/docs/a.png",
		} {
			for site, refused := range map[string]bool{
				"cross-site": true, "same-site": true, "same-origin": false, "none": false, "": false,
			} {
				recorder := httptest.NewRecorder()
				request := httptest.NewRequestWithContext(
					t.Context(),
					http.MethodGet,
					"http://127.0.0.1"+route,
					http.NoBody,
				)
				request.Host = "127.0.0.1"
				if site != "" {
					request.Header.Set("Sec-Fetch-Site", site)
				}
				engine.ServeHTTP(recorder, request)
				guarded := recorder.Code == http.StatusForbidden &&
					strings.Contains(recorder.Body.String(), errCrossSiteRequestForbidden.Error())
				if guarded != refused {
					t.Fatalf("%s site=%q status=%d body=%s", route, site, recorder.Code, recorder.Body.String())
				}
			}
		}

		appEngine := gin.New()
		appEngine.GET("/raw/*path", func(c *gin.Context) {
			c.Request = c.Request.WithContext(core.ContextWithAppToken(c.Request.Context(), apptoken.Token{}))
		}, sameOriginFetchGuard, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/raw/a.png", http.NoBody)
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		appEngine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("app-token cross-site status = %d, want %d", recorder.Code, http.StatusNoContent)
		}

		socketEngine := gin.New()
		socketEngine.GET("/stream", sameOriginFetchGuard, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		handshake := performRequestWithHeaders(t, socketEngine, http.MethodGet, "/stream", nil, map[string]string{
			"Sec-Fetch-Site": "same-site", "Connection": "Upgrade", "Upgrade": "websocket",
		})
		if handshake.Code != http.StatusNoContent {
			t.Fatalf("WebSocket handshake status = %d, want %d", handshake.Code, http.StatusNoContent)
		}
	})

	t.Run("Should preserve OpenAI compatible cross-origin errors", func(t *testing.T) {
		t.Parallel()

		engine := gin.New()
		engine.Use(browserRequestProtectionMiddleware("127.0.0.1"))
		engine.POST("/api/openai/v1/responses", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"http://127.0.0.1/api/openai/v1/responses",
			http.NoBody,
		)
		request.Host = "127.0.0.1"
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				recorder.Code,
				http.StatusForbidden,
				recorder.Body.String(),
			)
		}
		var payload contract.OpenAIErrorResponse
		decodeJSONResponse(t, recorder, &payload)
		if payload.Error.Code != "forbidden" ||
			payload.Error.Message != errCrossOriginNotAllowed.Error() {
			t.Fatalf("OpenAI error = %#v, want cross-origin forbidden", payload.Error)
		}
	})
}

// assertBrowserIsolationHeaders checks that another site can neither frame, embed nor reinterpret a response.
func assertBrowserIsolationHeaders(t *testing.T, headers http.Header) {
	t.Helper()
	for name, want := range map[string]string{
		"X-Frame-Options": "DENY", "X-Content-Type-Options": "nosniff", "Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := strings.Join(headers.Values(name), ", "); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestLoopbackGuardsHandleBoundHostPorts(t *testing.T) {
	tests := []struct {
		name       string
		boundHost  string
		wantStatus int
		wantError  string
	}{
		{
			name:       "Should allow loopback host with port",
			boundHost:  "127.0.0.1:2123",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "Should block non-loopback bind",
			boundHost:  "192.0.2.1:2123",
			wantStatus: http.StatusForbidden,
			wantError:  errLoopbackAPIRequired.Error(),
		},
		{
			name:       "Should block wildcard host with port",
			boundHost:  "0.0.0.0:2123",
			wantStatus: http.StatusForbidden,
			wantError:  errLoopbackAPIRequired.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			engine := gin.New()
			engine.GET("/guarded", loopbackAPIGuard(tt.boundHost), func(c *gin.Context) {
				c.Status(http.StatusNoContent)
			})

			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/guarded", http.NoBody)
			engine.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, tt.wantStatus, recorder.Body.String())
			}
			if tt.wantError == "" {
				if got := recorder.Body.String(); got != "" {
					t.Fatalf("body = %q, want empty body", got)
				}
				return
			}

			var payload contract.ErrorPayload
			decodeJSONResponse(t, recorder, &payload)
			if payload.Error != tt.wantError {
				t.Fatalf("payload.Error = %q, want %q", payload.Error, tt.wantError)
			}
		})
	}
}
