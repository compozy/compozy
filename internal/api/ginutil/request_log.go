package ginutil

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/gin-gonic/gin"
)

// Surface names the kind of listener that served a request.
type Surface string

const (
	SurfaceHTTP    Surface = "http"
	SurfaceUDS     Surface = "uds"
	SurfaceRemote  Surface = "remote"
	SurfaceWebhook Surface = "webhook"
)

const (
	// statusClientClosedRequest reports a request that its client canceled.
	statusClientClosedRequest = 499
	maxRequestErrorBytes      = 512
	maxRequestLabelBytes      = 80
	unknownRequestLabel       = "unidentified"
)

// RequestLog writes one line for each request of a listener. A line holds the route template and never the raw
// path, a query, a header or a body.
type RequestLog struct {
	Logger *slog.Logger
	// Message starts each line, for example "httpapi: request".
	Message string
	Surface Surface
	// Caller adds the identity of the caller. It must not return a credential.
	Caller func(*gin.Context) []slog.Attr
	// Routes lists the local routes. They name the target of a request for another computer.
	Routes func() gin.RoutesInfo
}

type requestNotesKey struct{}

// requestNotes holds what the handlers of a request tell its line.
type requestNotes struct {
	attrs         []slog.Attr
	failure       error
	failureStatus int
	bridgedPath   string
	streamedAt    time.Time
	expected      bool
	aborted       bool
}

func requestNotesFor(c *gin.Context) *requestNotes {
	if notes := readRequestNotes(c); notes != nil {
		return notes
	}
	notes := new(requestNotes)
	c.Set(requestNotesKey{}, notes)
	return notes
}

func readRequestNotes(c *gin.Context) *requestNotes {
	value, ok := c.Get(requestNotesKey{})
	if !ok {
		return nil
	}
	notes, ok := value.(*requestNotes)
	if !ok {
		return nil
	}
	return notes
}

// AddRequestAttrs adds attributes to the line of a request. Do not pass a credential or text of the client.
func AddRequestAttrs(c *gin.Context, attrs ...slog.Attr) {
	notes := requestNotesFor(c)
	notes.attrs = append(notes.attrs, attrs...)
}

// RecordFailure keeps the first cause of a server error for the line of the request. The status is the one that the
// failure has when the client still waits for the reply.
func RecordFailure(c *gin.Context, status int, err error) {
	notes := requestNotesFor(c)
	if err == nil || notes.failure != nil {
		return
	}
	notes.failure, notes.failureStatus = err, status
}

// ExpectFailure marks a server error that has a cause outside of this daemon, so that its line is a warning.
func ExpectFailure(c *gin.Context) { requestNotesFor(c).expected = true }

// MarkStreamed records the first byte of an event stream. The latency of the line is the life of the stream.
func MarkStreamed(c *gin.Context) { requestNotesFor(c).streamedAt = time.Now() }

// SetBridgedPath keeps the path of a request for another computer. The line holds only its route template.
func SetBridgedPath(c *gin.Context, path string) { requestNotesFor(c).bridgedPath = path }

// Middleware logs each request when its handlers end, also after a panic. Install it outside of Recovery.
func (l *RequestLog) Middleware() gin.HandlerFunc {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		started := time.Now()
		// A handler can leave a canceled context in the request, so keep the context of the connection.
		ctx := c.Request.Context()
		defer func() { l.write(ctx, logger, c, started) }()
		c.Next()
	}
}

func (l *RequestLog) write(ctx context.Context, logger *slog.Logger, c *gin.Context, started time.Time) {
	notes := readRequestNotes(c)
	if notes == nil {
		notes = new(requestNotes)
	}
	method, route, status := c.Request.Method, c.FullPath(), c.Writer.Status()
	target := route
	if notes.bridgedPath != "" {
		target = l.bridgedRoute(method, notes.bridgedPath)
	}
	level := l.level(method, target, status, notes, ctx.Err() != nil)
	elapsed := time.Since(started)
	if observeSlowRequest(elapsed, notes, c.Writer.Header(), route) && method == http.MethodGet &&
		status >= http.StatusOK && status < http.StatusMultipleChoices && level == slog.LevelDebug {
		level = slog.LevelInfo
	}
	if !logger.Enabled(ctx, level) {
		return
	}
	attrs := make([]slog.Attr, 0, 16)
	attrs = append(
		attrs,
		slog.String("surface", string(l.Surface)),
		slog.String("method", method),
		slog.String("path", route),
		slog.Int("status", status),
		slog.Int64("latency_ms", elapsed.Milliseconds()),
	)
	if !notes.streamedAt.IsZero() {
		attrs = append(attrs, slog.Bool("streamed", true),
			slog.Int64("first_byte_ms", notes.streamedAt.Sub(started).Milliseconds()))
	}
	if notes.aborted {
		attrs = append(attrs, slog.Bool("aborted", true))
	}
	if address, err := netip.ParseAddr(c.RemoteIP()); err == nil {
		attrs = append(attrs, slog.String("client_ip", address.String()))
	}
	if l.Caller != nil {
		attrs = append(attrs, l.Caller(c)...)
	}
	if notes.bridgedPath != "" {
		attrs = append(attrs, slog.String("bridge_path", target))
	}
	attrs = append(attrs, notes.attrs...)
	attrs = append(attrs, requestFailureAttrs(c, notes, status)...)
	logger.LogAttrs(ctx, level, l.Message, attrs...)
}

func requestFailureAttrs(c *gin.Context, notes *requestNotes, status int) []slog.Attr {
	cause := notes.failure
	if last := c.Errors.Last(); cause == nil && last != nil {
		cause = last.Err
	}
	if cause == nil {
		return nil
	}
	attrs := []slog.Attr{slog.String("error", diagnostics.RedactAndBound(cause.Error(), maxRequestErrorBytes))}
	if notes.failure != nil && notes.failureStatus != status {
		attrs = append(attrs, slog.Int("original_status", notes.failureStatus))
	}
	return attrs
}

const clientPerformancePath = "/api/client-performance"

// level receives the route that serves the request, which is the target route for a request to another computer.
func (l *RequestLog) level(method, route string, status int, notes *requestNotes, clientGone bool) slog.Level {
	routine := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions ||
		routineMutation(route)
	switch {
	case status == statusClientClosedRequest && notes.failure != nil:
		// The client left, but the server failed before that.
		return slog.LevelWarn
	case status >= http.StatusInternalServerError && !notes.expected:
		return slog.LevelError
	case l.Surface == SurfaceWebhook && strangerRefusal(route, status):
		return slog.LevelDebug
	case route == clientPerformancePath && status == http.StatusTooManyRequests:
		return slog.LevelDebug
	case status >= http.StatusBadRequest && status != statusClientClosedRequest:
		return slog.LevelWarn
	case notes.aborted && !clientGone:
		return slog.LevelWarn
	case routine:
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// strangerRefusal reports the refusals that anyone can cause without limit through the public webhook address. The rate
// limit counts each path separately, so invented paths and endpoints must not fill the log.
func strangerRefusal(route string, status int) bool {
	return route == "" || status == http.StatusBadRequest || status == http.StatusNotFound ||
		status == http.StatusTooManyRequests
}

// routineMutation reports requests that repeat while the user changes nothing.
func routineMutation(route string) bool {
	return route == clientPerformancePath || strings.HasSuffix(route, "/sessions/:session_id/presence") ||
		strings.HasPrefix(route, "/api/internal/")
}

// bridgedRoute returns the template of the local route that matches path. A remote computer can have other routes.
func (l *RequestLog) bridgedRoute(method, path string) string {
	template, best := unknownRequestLabel, -1
	if l.Routes == nil {
		return template
	}
	segments := strings.Split(path, "/")
	for _, route := range l.Routes() {
		if route.Method != method {
			continue
		}
		if literals, ok := matchRoute(route.Path, segments); ok && literals > best {
			template, best = route.Path, literals
		}
	}
	return template
}

// matchRoute compares a Gin route template with the segments of a path and counts the equal literal segments.
func matchRoute(template string, segments []string) (int, bool) {
	index, literals := 0, 0
	for part := range strings.SplitSeq(template, "/") {
		switch {
		case strings.HasPrefix(part, "*"):
			return literals, index < len(segments)
		case index >= len(segments):
			return 0, false
		case strings.HasPrefix(part, ":"):
			if segments[index] == "" {
				return 0, false
			}
		case part != segments[index]:
			return 0, false
		default:
			literals++
		}
		index++
	}
	return literals, index == len(segments)
}

// RequestLabel returns an identifier of the client only when it has the shape of an opaque label, never arbitrary text.
func RequestLabel(value string) string {
	if value == "" || len(value) > maxRequestLabelBytes {
		return unknownRequestLabel
	}
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9', char == '-', char == '_':
		default:
			return unknownRequestLabel
		}
	}
	return value
}
