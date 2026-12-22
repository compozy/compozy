package tunnelfixture

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// StreamPath serves a numbered SSE stream in DefaultApp.
const StreamPath = "/api/fixture/stream"

const maxStreamEvents = 10_000

// DefaultApp serves GET /api/sessions with an empty list and GET StreamPath.
//
// StreamPath emits events with ids after Last-Event-ID up to the count query value (default 5),
// one every interval_ms milliseconds (default 0), then holds the stream open until the client leaves.
func DefaultApp() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/sessions", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"sessions":[]}`)); err != nil {
			slog.Debug("Could not write fixture sessions", "error", err)
		}
	})
	mux.HandleFunc("GET "+StreamPath, serveStream)
	return mux
}

func serveStream(w http.ResponseWriter, req *http.Request) {
	count := queryInt(req, "count", 5, maxStreamEvents)
	interval := time.Duration(queryInt(req, "interval_ms", 0, 60_000)) * time.Millisecond
	after, err := strconv.Atoi(req.Header.Get("Last-Event-ID"))
	if err != nil || after < 0 {
		after = 0
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeFailure(w, http.StatusInternalServerError, "stream_unsupported", "Streaming is not supported.")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	for seq := after + 1; seq <= count; seq++ {
		if interval > 0 {
			select {
			case <-req.Context().Done():
				return
			case <-time.After(interval):
			}
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: fixture\ndata: {\"seq\":%d}\n\n", seq, seq); err != nil {
			return
		}
		flusher.Flush()
	}
	<-req.Context().Done()
}

func queryInt(req *http.Request, name string, fallback, limit int) int {
	value, err := strconv.Atoi(req.URL.Query().Get(name))
	if err != nil || value < 0 {
		return fallback
	}
	return min(value, limit)
}
