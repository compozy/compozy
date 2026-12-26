package ginutil

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestQuietDebug(t *testing.T) {
	// Not parallel: Gin mode and DefaultWriter are process-wide.
	t.Run("Should suppress router setup output and leave debug mode", func(t *testing.T) {
		previousMode := gin.Mode()
		previousWriter := gin.DefaultWriter
		var output bytes.Buffer
		gin.SetMode(gin.DebugMode)
		gin.DefaultWriter = &output
		t.Cleanup(func() {
			gin.DefaultWriter = previousWriter
			gin.SetMode(previousMode)
		})

		engine := NewEngine()
		QuietDebug(func() {
			engine.GET("/api/mcp/oauth/callback", func(context *gin.Context) {
				context.Status(http.StatusNoContent)
			})
		})

		if output.Len() != 0 {
			t.Fatalf("Gin setup output = %q, want empty", output.String())
		}
		if got := gin.Mode(); got != gin.ReleaseMode {
			t.Fatalf("Gin mode = %q, want %q", got, gin.ReleaseMode)
		}
	})
}

// Invariant: a panic leaves one diagnosable line without request data, and a cut reply never looks complete.
func TestRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		handler gin.HandlerFunc
		status  int
		cut     bool
		logged  bool
	}{
		{
			name:    "Should answer 500 and log a panic before the reply starts",
			handler: func(*gin.Context) { panic("index out of range") },
			status:  http.StatusInternalServerError, logged: true,
		},
		{
			name: "Should close the connection when a panic cuts the reply",
			handler: func(c *gin.Context) {
				c.String(http.StatusOK, "partial")
				c.Writer.Flush()
				panic("index out of range")
			},
			status: http.StatusOK, cut: true, logged: true,
		},
		{
			name: "Should let the server close an aborted reply",
			handler: func(c *gin.Context) {
				c.String(http.StatusOK, "partial")
				c.Writer.Flush()
				panic(http.ErrAbortHandler)
			},
			status: http.StatusOK, cut: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			engine := gin.New()
			log := RequestLog{Logger: logger, Message: "test: request", Surface: SurfaceHTTP}
			engine.Use(log.Middleware(), Recovery(logger))
			engine.GET("/api/items/:id", tc.handler)
			server := httptest.NewUnstartedServer(engine)
			server.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
			server.Start()
			t.Cleanup(server.Close)

			request, err := http.NewRequestWithContext(
				t.Context(), http.MethodGet, server.URL+"/api/items/private-id?token=private-query", http.NoBody,
			)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Cookie", "session=private-cookie")
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_, readErr := io.ReadAll(response.Body)
			if err := response.Body.Close(); err != nil {
				t.Error(err)
			}
			// The handler ends before Close returns, so the log is complete.
			server.Close()

			if response.StatusCode != tc.status || errors.Is(readErr, io.ErrUnexpectedEOF) != tc.cut {
				t.Fatalf("reply = %d, read error %v", response.StatusCode, readErr)
			}
			output := logs.String()
			if got := strings.Count(output, "api: handler panic"); (got == 1) != tc.logged {
				t.Fatalf("panic lines = %d: %s", got, output)
			}
			if strings.Count(output, "test: request") != 1 || strings.Contains(output, "aborted=true") != tc.cut {
				t.Fatalf("request line = %s", output)
			}
			if strings.Contains(output, "private-") {
				t.Fatalf("log contains request data: %s", output)
			}
		})
	}
}

// These cases own the process-wide request threshold and observer.
func TestSlowRequestLog(t *testing.T) {
	const (
		items         = "/items/:id"
		itemPath      = "/items/private-id?key=private-key"
		workspace     = "/api/workspaces/:workspace_id"
		computerSetup = "/api/computers/setups/:setup_id"
		trigger       = "/api/automation/jobs/:id/trigger"
	)
	for _, tc := range []struct {
		name        string
		route       string
		path        string
		post        bool
		fast        bool
		upgrade     bool
		handler     gin.HandlerFunc
		wantInfo    bool
		wantCapture bool
	}{
		{
			name: "Should promote a slow GET with only its route template", route: items, path: itemPath,
			wantInfo: true, wantCapture: true,
		},
		{
			name:  "Should log a manual profile without triggering another capture",
			route: "/api/daemon/profile/:kind", path: "/api/daemon/profile/cpu", wantInfo: true,
		},
		{name: "Should keep a fast GET at debug", route: items, path: itemPath, fast: true},
		{name: "Should exclude a marked event stream", route: items, path: itemPath, handler: MarkStreamed},
		{
			name: "Should exclude an event stream by media type", route: items, path: itemPath,
			handler: func(c *gin.Context) { c.Header("Content-Type", "text/event-stream; charset=utf-8") },
		},
		{
			name:  "Should exclude a WebSocket upgrade even when Gin reports 200",
			route: workspace + "/terminals/:id/stream",
			path:  "/api/workspaces/ws/terminals/private-id/stream", upgrade: true,
		},
		{
			name: "Should log a session wait without capture", route: workspace + "/sessions/:session_id/wait",
			path: "/api/workspaces/ws/sessions/private-id/wait", post: true, wantInfo: true,
		},
		{
			name: "Should log a terminal wait without capture", route: workspace + "/terminals/:id/wait",
			path: "/api/workspaces/ws/terminals/private-id/wait", post: true, wantInfo: true,
		},
		{
			name: "Should log a browser wait without capture", route: workspace + "/browsers/:tab_id/wait",
			path: "/api/workspaces/ws/browsers/private-id/wait", post: true, wantInfo: true,
		},
		{
			name: "Should honor the target route of a bridged wait", route: "/c/:computer_id/*path",
			path: "/c/remote/api/workspaces/ws/terminals/private-id/wait", post: true, wantInfo: true,
			handler: func(c *gin.Context) { SetBridgedPath(c, "/api/workspaces/ws/terminals/private-id/wait") },
		},
		{
			name: "Should capture a slow POST when the item ID is wait", route: items,
			path: "/items/wait", post: true, wantInfo: true, wantCapture: true,
		},
		{
			name: "Should not capture a setup progress poll", route: computerSetup,
			path: "/api/computers/setups/private-id?wait_ms=5000", wantInfo: true,
		},
		{
			name: "Should capture a slow setup read without a wait", route: computerSetup,
			path: "/api/computers/setups/private-id?wait_ms=0", wantInfo: true, wantCapture: true,
		},
		{
			name: "Should not capture a terminal command yield", route: workspace + "/terminals/exec",
			path: "/api/workspaces/ws/terminals/exec", post: true, wantInfo: true,
		},
		{
			name: "Should not capture a scheduler drain", route: "/api/scheduler/drain",
			path: "/api/scheduler/drain", post: true, wantInfo: true,
		},
		{
			name: "Should not capture a synchronous session stop", route: workspace + "/sessions/:session_id/stop",
			path: "/api/workspaces/ws/sessions/private-id/stop", post: true, wantInfo: true,
		},
		{
			name: "Should not capture a tool wait", route: "/api/tools/:id/invoke",
			path: "/api/tools/compozy__terminal_wait/invoke", post: true, wantInfo: true,
		},
		{
			name: "Should not capture a hosted MCP call", route: "/api/internal/hosted-mcp/tools/call",
			path: "/api/internal/hosted-mcp/tools/call", post: true,
		},
		{
			name: "Should not capture a provider refresh", route: "/api/provider-usage/refresh",
			path: "/api/provider-usage/refresh", post: true, wantInfo: true,
		},
		{
			name: "Should not capture a live MCP status probe", route: "/api/settings/mcp-servers",
			path: "/api/settings/mcp-servers", wantInfo: true,
		},
		{
			name: "Should capture a slow cached MCP read", route: "/api/settings/mcp-servers",
			path: "/api/settings/mcp-servers?status=cached", wantInfo: true, wantCapture: true,
		},
		{
			name: "Should not capture a job completion wait", route: trigger,
			path: "/api/automation/jobs/private-id/trigger?wait=true", post: true, wantInfo: true,
		},
		{
			name: "Should capture slow job admission", route: trigger,
			path: "/api/automation/jobs/private-id/trigger", post: true, wantInfo: true, wantCapture: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			threshold := time.Nanosecond
			if tc.fast {
				threshold = time.Hour
			}
			var calls int
			SetSlowRequestThreshold(threshold)
			SetSlowRequestObserver(func(duration time.Duration) {
				calls++
				if duration < threshold {
					t.Errorf("duration = %s", duration)
				}
			})
			t.Cleanup(func() { SetSlowRequestThreshold(0); SetSlowRequestObserver(nil) })
			var logs bytes.Buffer
			engine := gin.New()
			log := RequestLog{
				Logger:  slog.New(slog.NewTextHandler(&logs, nil)),
				Message: "request",
				Surface: SurfaceHTTP,
				Routes:  engine.Routes,
			}
			engine.Use(log.Middleware())
			if tc.route == "/c/:computer_id/*path" {
				engine.POST(workspace+"/terminals/:id/wait", func(*gin.Context) {})
			}
			method := http.MethodGet
			if tc.post {
				method = http.MethodPost
			}
			engine.Handle(method, tc.route, func(c *gin.Context) {
				if tc.handler != nil {
					tc.handler(c)
				}
				c.String(http.StatusOK, "ok")
			})
			rec := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), method, tc.path, http.NoBody)
			if tc.upgrade {
				request.Header.Set("Connection", "keep-alive, Upgrade")
				request.Header.Set("Upgrade", "websocket")
			}
			engine.ServeHTTP(rec, request)
			if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
				t.Fatalf("response = %d %q", rec.Code, rec.Body.String())
			}
			wantCalls := 0
			if tc.wantCapture {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("capture calls = %d, want %d", calls, wantCalls)
			}
			if tc.wantInfo {
				if !strings.Contains(logs.String(), "level=INFO") || !strings.Contains(logs.String(), tc.route) ||
					strings.Contains(logs.String(), "private-") {
					t.Fatalf("log = %q", logs.String())
				}
			} else if logs.Len() != 0 {
				t.Fatalf("unexpected log = %q", logs.String())
			}
		})
	}
}
