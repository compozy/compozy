package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// Invariant: no-origin requests bypass origin resolution while own-origin requests resolve once
// and propagate the verified Access-Control-Allow-Origin header through CORS middleware.
// Owning layer: internal/api/httpapi middleware.
func TestAppTokenOriginFastPath(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should allow no-origin requests without setting own-origin cache and preserve own-origin CORS",
		func(t *testing.T) {
			t.Parallel()

			server := &Server{host: "127.0.0.1"}
			engine := gin.New()
			var cached string
			engine.Use(server.appTokenAuthMiddleware())
			engine.Use(corsMiddleware(server.host))
			engine.GET("/api/status/identity", func(c *gin.Context) {
				cached = c.GetString(resolvedOwnOriginKey)
				c.Status(http.StatusNoContent)
			})

			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"http://127.0.0.1:2123/api/status/identity",
				http.NoBody,
			)
			req.Host = "127.0.0.1:2123"
			engine.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent || cached != "" ||
				rec.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf(
					"no-origin response code=%d cached=%q acao=%q",
					rec.Code,
					cached,
					rec.Header().Get("Access-Control-Allow-Origin"),
				)
			}

			rec = httptest.NewRecorder()
			req = httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"http://127.0.0.1:2123/api/status/identity",
				http.NoBody,
			)
			req.Host = "127.0.0.1:2123"
			req.Header.Set("Origin", "http://127.0.0.1:2123")
			engine.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent || cached != "http://127.0.0.1:2123" ||
				rec.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:2123" {
				t.Fatalf(
					"own-origin response code=%d cached=%q acao=%q",
					rec.Code,
					cached,
					rec.Header().Get("Access-Control-Allow-Origin"),
				)
			}
		},
	)
}

type benchMiddlewareWriter struct {
	header http.Header
	code   int
}

func (w *benchMiddlewareWriter) Header() http.Header         { return w.header }
func (w *benchMiddlewareWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *benchMiddlewareWriter) WriteHeader(code int)        { w.code = code }

func BenchmarkAppTokenMiddlewareNoOrigin(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	server := &Server{host: "127.0.0.1"}
	engine := gin.New()
	engine.Use(server.appTokenAuthMiddleware())
	engine.Use(corsMiddleware(server.host))
	engine.GET("/api/status/identity", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequestWithContext(
		b.Context(),
		http.MethodGet,
		"http://127.0.0.1:2123/api/status/identity",
		http.NoBody,
	)
	req.Host = "127.0.0.1:2123"
	writer := &benchMiddlewareWriter{header: make(http.Header)}
	b.ReportAllocs()
	for b.Loop() {
		clear(writer.header)
		writer.code = 0
		engine.ServeHTTP(writer, req)
		if writer.code != http.StatusNoContent {
			b.Fatalf("status = %d, want %d", writer.code, http.StatusNoContent)
		}
	}
}

func BenchmarkAppTokenMiddlewareOwnOrigin(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	server := &Server{host: "127.0.0.1"}
	engine := gin.New()
	engine.Use(server.appTokenAuthMiddleware())
	engine.Use(corsMiddleware(server.host))
	engine.GET("/api/sessions", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequestWithContext(
		b.Context(),
		http.MethodGet,
		"http://127.0.0.1:2123/api/sessions",
		http.NoBody,
	)
	req.Host = "127.0.0.1:2123"
	req.Header.Set("Origin", "http://127.0.0.1:2123")
	writer := &benchMiddlewareWriter{header: make(http.Header)}
	b.ReportAllocs()
	for b.Loop() {
		clear(writer.header)
		writer.code = 0
		engine.ServeHTTP(writer, req)
		if writer.code != http.StatusNoContent {
			b.Fatalf("status = %d, want %d", writer.code, http.StatusNoContent)
		}
	}
}
