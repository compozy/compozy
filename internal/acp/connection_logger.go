package acp

import (
	"context"
	"log/slog"
	"sync"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	requestErrorMethodNotFoundCode = -32601
	inboundNotificationIgnoredLog  = "acp.inbound_notification_ignored"
	// unreadableLineLogBytes bounds the text of a line that is not a message. The SDK logs the complete
	// line, and an agent can print a file or a secret to its output.
	unreadableLineLogBytes = 512
)

// newConnectionLogger returns the logger of one ACP connection. The SDK gives an inbound handler no
// request id, so the handler must answer -32601 for each unknown method. For a request the SDK sends
// that answer. For a notification it logs an ERROR for every frame. This logger records such a
// notification once for each method, at debug level.
func newConnectionLogger(base *slog.Logger) *slog.Logger {
	if base == nil {
		return nil
	}
	return slog.New(&notificationLogHandler{Handler: base.Handler(), seen: &sync.Map{}})
}

type notificationLogHandler struct {
	slog.Handler
	seen *sync.Map
}

func (h *notificationLogHandler) Handle(ctx context.Context, record slog.Record) error {
	method, unknown := unknownNotificationMethod(record)
	if !unknown {
		return h.Handler.Handle(ctx, boundUnreadableLine(record))
	}
	if _, repeated := h.seen.LoadOrStore(method, struct{}{}); repeated || !h.Enabled(ctx, slog.LevelDebug) {
		return nil
	}
	ignored := slog.NewRecord(record.Time, slog.LevelDebug, inboundNotificationIgnoredLog, record.PC)
	ignored.AddAttrs(slog.String("method", method))
	return h.Handler.Handle(ctx, ignored)
}

func (h *notificationLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &notificationLogHandler{Handler: h.Handler.WithAttrs(attrs), seen: h.seen}
}

func (h *notificationLogHandler) WithGroup(name string) slog.Handler {
	return &notificationLogHandler{Handler: h.Handler.WithGroup(name), seen: h.seen}
}

// unknownNotificationMethod reads the method of a record that the SDK writes when a handler refuses a
// notification. The SDK logs a method together with a -32601 error only for a notification.
func unknownNotificationMethod(record slog.Record) (string, bool) {
	var method string
	var refused bool
	record.Attrs(func(attr slog.Attr) bool {
		switch attr.Key {
		case "method":
			method = attr.Value.String()
		case "err":
			reqErr, ok := attr.Value.Any().(*acpsdk.RequestError)
			refused = ok && reqErr != nil && reqErr.Code == requestErrorMethodNotFoundCode
		}
		return true
	})
	return method, refused && method != ""
}

// boundUnreadableLine replaces the "raw" text of an SDK record with its size and a redacted first part.
func boundUnreadableLine(record slog.Record) slog.Record {
	bounded := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	found := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != "raw" {
			bounded.AddAttrs(attr)
			return true
		}
		found = true
		line := attr.Value.String()
		start := line[:min(len(line), 4*unreadableLineLogBytes)]
		bounded.AddAttrs(
			slog.Int("raw_bytes", len(line)),
			slog.String("raw_start", diagnostics.RedactAndBound(start, unreadableLineLogBytes)),
		)
		return true
	})
	if !found {
		return record
	}
	return bounded
}
