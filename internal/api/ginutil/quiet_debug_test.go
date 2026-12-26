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
	for _, tc := range []struct {
		name          string
		threshold     time.Duration
		handler       gin.HandlerFunc
		slow          bool
		manualProfile bool
	}{
		{"Should promote a slow GET with only its route template", time.Nanosecond, nil, true, false},
		{"Should log a manual profile without triggering another capture", time.Nanosecond, nil, true, true},
		{"Should keep a fast GET at debug", time.Hour, nil, false, false},
		{"Should exclude a marked event stream", time.Nanosecond, MarkStreamed, false, false},
		{"Should exclude an event stream by media type", time.Nanosecond, func(c *gin.Context) { c.Header("Content-Type", "text/event-stream; charset=utf-8") }, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			SetSlowRequestThreshold(tc.threshold)
			SetSlowRequestObserver(func(duration time.Duration) {
				calls++
				if duration < tc.threshold {
					t.Errorf("duration = %s", duration)
				}
			})
			t.Cleanup(func() { SetSlowRequestThreshold(0); SetSlowRequestObserver(nil) })
			var logs bytes.Buffer
			log := RequestLog{
				Logger:  slog.New(slog.NewTextHandler(&logs, nil)),
				Message: "request",
				Surface: SurfaceHTTP,
			}
			engine := gin.New()
			engine.Use(log.Middleware())
			route, path := "/items/:id", "/items/private-id?key=private-key"
			if tc.manualProfile {
				route, path = "/api/daemon/profile/:kind", "/api/daemon/profile/cpu"
			}
			engine.GET(route, func(c *gin.Context) {
				if tc.handler != nil {
					tc.handler(c)
				}
				c.String(http.StatusOK, "ok")
			})
			rec := httptest.NewRecorder()
			engine.ServeHTTP(
				rec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodGet,
					path,
					http.NoBody,
				),
			)
			if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
				t.Fatalf("response = %d %q", rec.Code, rec.Body.String())
			}
			if tc.slow {
				wantCalls := 1
				if tc.manualProfile {
					wantCalls = 0
				}
				if calls != wantCalls || !strings.Contains(logs.String(), "level=INFO") ||
					!strings.Contains(logs.String(), route) ||
					strings.Contains(logs.String(), "private-") {
					t.Fatalf("calls = %d, log = %q", calls, logs.String())
				}
			} else if calls != 0 || logs.Len() != 0 {
				t.Fatalf("calls = %d, log = %q", calls, logs.String())
			}
		})
	}
}
