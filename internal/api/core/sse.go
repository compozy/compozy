package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/ginutil"
	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	defaultSSEBufferCap = 512
	maxPooledSSEBufCap  = 64 * 1024

	contentTypeEventStream = "text/event-stream"
)

var sseBufferPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 0, defaultSSEBufferCap)
		return &buf
	},
}

func acquireSSEBuffer(minCap int) *[]byte {
	bufPtr, ok := sseBufferPool.Get().(*[]byte)
	if !ok || bufPtr == nil {
		buf := make([]byte, 0, max(defaultSSEBufferCap, minCap))
		return &buf
	}
	buf := (*bufPtr)[:0]
	if cap(buf) < minCap {
		buf = make([]byte, 0, minCap)
	}
	*bufPtr = buf
	return bufPtr
}

func releaseSSEBuffer(bufPtr *[]byte) {
	if cap(*bufPtr) <= maxPooledSSEBufCap {
		*bufPtr = (*bufPtr)[:0]
		sseBufferPool.Put(bufPtr)
	}
}

// PrepareSSE configures a Gin response for SSE streaming.
func PrepareSSE(c *gin.Context) (FlushWriter, error) {
	writer, ok := c.Writer.(FlushWriter)
	if !ok {
		return nil, errors.New("response writer does not support flushing")
	}

	c.Header("Content-Type", contentTypeEventStream)
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.WriteHeaderNow()
	writer.Flush()
	ginutil.MarkStreamed(c)

	return writer, nil
}

// WriteSSE writes one SSE message with JSON-encoded data.
func WriteSSE(writer FlushWriter, msg SSEMessage) error {
	if writer == nil {
		return errors.New("sse writer is required")
	}

	payload, err := json.Marshal(msg.Data)
	if err != nil {
		return fmt.Errorf("marshal sse payload: %w", err)
	}
	if len(payload) == 0 {
		payload = []byte("null")
	}

	return writeSSERaw(writer, msg.ID, payload, msg.Name)
}

func newSSEKeepAlive() *time.Ticker {
	return time.NewTicker(sessionStreamKeepAliveInterval)
}

// WriteSSEComment writes one SSE comment frame. EventSource clients ignore
// comment frames, so stream keep-alives must use this helper instead of data events.
func WriteSSEComment(writer FlushWriter, comment string) error {
	if writer == nil {
		return errors.New("sse writer is required")
	}
	trimmed := strings.TrimSpace(comment)
	if trimmed == "" {
		return errors.New("sse comment is required")
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return errors.New("sse comment must be a single line")
	}
	bufPtr := acquireSSEBuffer(len(trimmed) + 4)
	defer releaseSSEBuffer(bufPtr)
	buf := *bufPtr
	buf = append(buf, ": "...)
	buf = append(buf, trimmed...)
	buf = append(buf, "\n\n"...)
	*bufPtr = buf
	if _, err := writer.Write(buf); err != nil {
		return fmt.Errorf("write sse comment: %w", err)
	}
	return flushSSE(writer)
}

func (h *BaseHandlers) writeSSEBestEffort(writer FlushWriter, msg SSEMessage) {
	h.logSSEWriteFailure(msg.Name, WriteSSE(writer, msg))
}

func (h *BaseHandlers) logSSEWriteFailure(eventName string, err error) {
	if err != nil && h != nil && h.Logger != nil {
		h.Logger.Log(
			context.Background(), loggerpkg.ErrorLevel(err, slog.LevelWarn),
			"api: failed to emit sse message", "event", eventName, "error", err,
		)
	}
}

// WriteSSERaw writes one SSE message using a pre-encoded payload.
func WriteSSERaw(writer FlushWriter, id string, raw string, names ...string) error {
	if writer == nil {
		return errors.New("sse writer is required")
	}
	if raw == "" {
		raw = "null"
	}
	eventName := sseEventName(names)
	bufPtr := acquireSSEBuffer(sseFrameSize(id, eventName, len(raw)))
	defer releaseSSEBuffer(bufPtr)
	buf := appendSSEHeader(*bufPtr, id, eventName)
	buf = append(buf, raw...)
	buf = append(buf, "\n\n"...)
	*bufPtr = buf
	if _, err := writer.Write(buf); err != nil {
		return fmt.Errorf("write sse message: %w", err)
	}
	return flushSSE(writer)
}

func writeSSERaw(writer FlushWriter, id string, raw []byte, names ...string) error {
	if writer == nil {
		return errors.New("sse writer is required")
	}
	if len(raw) == 0 {
		raw = sseNullPayload
	}
	eventName := sseEventName(names)
	bufPtr := acquireSSEBuffer(sseFrameSize(id, eventName, len(raw)))
	defer releaseSSEBuffer(bufPtr)
	buf := appendSSEHeader(*bufPtr, id, eventName)
	buf = append(buf, raw...)
	buf = append(buf, "\n\n"...)
	*bufPtr = buf
	if _, err := writer.Write(buf); err != nil {
		return fmt.Errorf("write sse message: %w", err)
	}
	return flushSSE(writer)
}

var sseNullPayload = []byte("null")

func sseEventName(names []string) string {
	if len(names) > 0 && strings.TrimSpace(names[0]) != "" {
		return names[0]
	}
	return ""
}

func sseFrameSize(id, eventName string, payloadLen int) int {
	size := len("data: ") + payloadLen + len("\n\n")
	if id != "" {
		size += len("id: ") + len(id) + 1
	}
	if eventName != "" {
		size += len("event: ") + len(eventName) + 1
	}
	return size
}

func appendSSEHeader(buf []byte, id, eventName string) []byte {
	if id != "" {
		buf = append(buf, "id: "...)
		buf = append(buf, id...)
		buf = append(buf, '\n')
	}
	if eventName != "" {
		buf = append(buf, "event: "...)
		buf = append(buf, eventName...)
		buf = append(buf, '\n')
	}
	return append(buf, "data: "...)
}

func flushSSE(writer FlushWriter) error {
	if flusher, ok := writer.(interface{ FlushError() error }); ok {
		return flusher.FlushError()
	}
	writer.Flush()
	return nil
}

// EmitLogs writes log events newer than the supplied cursor.
func EmitLogs(writer FlushWriter, events []store.EventSummary, cursor LogsCursor) LogsCursor {
	next := cursor
	for _, event := range events {
		if !LogEventAfterCursor(event, next) {
			continue
		}
		if err := WriteSSE(writer, SSEMessage{
			ID:   LogEventID(event),
			Name: event.Type,
			Data: LogEventPayloadFromSummary(event),
		}); err != nil {
			return next
		}
		next = LogsCursor{
			Timestamp: event.Timestamp.UTC(),
			Sequence:  event.Sequence,
			ID:        event.ID,
		}
	}
	return next
}

// LogEventAfterCursor reports whether a log event should be emitted after the cursor.
func LogEventAfterCursor(event store.EventSummary, cursor LogsCursor) bool {
	if cursor.Timestamp.IsZero() && cursor.Sequence == 0 && strings.TrimSpace(cursor.ID) == "" {
		return true
	}

	if cursor.Sequence > 0 && event.Sequence > 0 {
		return event.Sequence > cursor.Sequence
	}
	timestamp := event.Timestamp.UTC()
	switch {
	case timestamp.After(cursor.Timestamp):
		return true
	case timestamp.Before(cursor.Timestamp):
		return false
	default:
		if cursor.Sequence > 0 && event.Sequence > 0 {
			return event.Sequence > cursor.Sequence
		}
		return event.ID > cursor.ID
	}
}

// LogEventID builds a stable Last-Event-ID value for logs streaming.
func LogEventID(event store.EventSummary) string {
	buffer := make([]byte, 0, len(time.RFC3339Nano)+1+20)
	buffer = event.Timestamp.UTC().AppendFormat(buffer, time.RFC3339Nano)
	buffer = append(buffer, '|')
	if event.Sequence > 0 {
		buffer = appendZeroPaddedInt64(buffer, event.Sequence, 20)
		return string(buffer)
	}
	buffer = append(buffer, event.ID...)
	return string(buffer)
}

func appendZeroPaddedInt64(buffer []byte, value int64, width int) []byte {
	for digitCount := decimalDigitCount(value); digitCount < width; digitCount++ {
		buffer = append(buffer, '0')
	}
	return strconv.AppendInt(buffer, value, 10)
}

func decimalDigitCount(value int64) int {
	count := 1
	for value >= 10 {
		value /= 10
		count++
	}
	return count
}
