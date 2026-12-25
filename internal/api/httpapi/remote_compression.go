package httpapi

import (
	"compress/gzip"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/core"
)

// minCompressedBody is the smallest JSON body that compression makes smaller in practice.
const minCompressedBody = 1 << 10

var remoteGzipPool = sync.Pool{New: func() any {
	encoder, err := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	if err != nil {
		panic(fmt.Sprintf("invariant: gzip accepts its own fastest level: %v", err))
	}
	return encoder
}}

// remoteCompression compresses the JSON and event-stream responses of a remote caller that accepts gzip:
// a phone, a hosted browser, and the bridge of another computer, which forwards the request of its client.
// The tunnel carries end-to-end encrypted bytes, so no proxy on the route can compress them. A caller
// that does not ask for gzip gets the same bytes as before.
func remoteCompression(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !core.AcceptsGzip(c.GetHeader("Accept-Encoding")) {
			c.Next()
			return
		}
		original := c.Writer
		writer := &gzipResponseWriter{ResponseWriter: original}
		c.Writer = writer
		defer func() {
			c.Writer = original
			// A caller that left the stream early makes this write fail.
			if err := writer.close(); err != nil && logger != nil {
				logger.DebugContext(c.Request.Context(), "api: finish compressed remote response", "error", err)
			}
		}()
		c.Next()
	}
}

// gzipResponseWriter decides at the first byte or at the header write, when the content type and the
// status are known. A flush ends the current block, so each stream frame reaches the caller at once.
type gzipResponseWriter struct {
	gin.ResponseWriter
	encoder *gzip.Writer
	decided bool
}

func (w *gzipResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *gzipResponseWriter) WriteHeaderNow() {
	w.decide(minCompressedBody)
	w.ResponseWriter.WriteHeaderNow()
}

func (w *gzipResponseWriter) Write(data []byte) (int, error) {
	w.decide(len(data))
	if w.encoder == nil {
		return w.ResponseWriter.Write(data)
	}
	return w.encoder.Write(data)
}

func (w *gzipResponseWriter) WriteString(data string) (int, error) {
	w.decide(len(data))
	if w.encoder == nil {
		return w.ResponseWriter.WriteString(data)
	}
	return io.WriteString(w.encoder, data)
}

func (w *gzipResponseWriter) Flush() {
	if err := w.FlushError(); err != nil {
		// Flush has no result. The next write reports the closed connection.
		return
	}
}

func (w *gzipResponseWriter) FlushError() error {
	w.decide(minCompressedBody)
	if w.encoder != nil {
		if err := w.encoder.Flush(); err != nil {
			return fmt.Errorf("flush compressed response: %w", err)
		}
	}
	w.ResponseWriter.Flush()
	return nil
}

func (w *gzipResponseWriter) decide(size int) {
	if w.decided || w.Written() {
		return
	}
	w.decided = true
	header := w.Header()
	if !compressibleResponse(w.Status(), header, size) {
		return
	}
	header.Set("Content-Encoding", "gzip")
	header.Add("Vary", "Accept-Encoding")
	header.Del("Content-Length")
	encoder, ok := remoteGzipPool.Get().(*gzip.Writer)
	if !ok {
		panic("invariant: the gzip pool holds only gzip writers")
	}
	encoder.Reset(w.ResponseWriter)
	w.encoder = encoder
}

func (w *gzipResponseWriter) close() error {
	if w.encoder == nil {
		return nil
	}
	err := w.encoder.Close()
	w.encoder.Reset(io.Discard)
	remoteGzipPool.Put(w.encoder)
	w.encoder = nil
	if err != nil {
		return fmt.Errorf("close compressed response: %w", err)
	}
	return nil
}

func compressibleResponse(status int, header http.Header, size int) bool {
	// A byte range counts plain bytes, so a partial response keeps them.
	if status < http.StatusOK || status == http.StatusNoContent || status == http.StatusPartialContent ||
		status == http.StatusNotModified || header.Get("Content-Encoding") != "" {
		return false
	}
	contentType, _, _ := strings.Cut(header.Get("Content-Type"), ";")
	switch strings.TrimSpace(contentType) {
	case "text/event-stream":
		return true
	case "application/json":
		return size >= minCompressedBody
	default:
		return false
	}
}
