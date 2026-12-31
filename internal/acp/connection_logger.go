package acp

import (
	"context"
	"log/slog"
	"sync"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	inboundNotificationIgnoredLog = "acp.inbound_notification_ignored"
	// Keep the redacted preview below the SDK log limit.
	unreadableLineLogBytes = 512
)

// Record each unsupported notification once per connection.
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
	safeMethod := diagnostics.Redact(method)
	if _, repeated := h.seen.LoadOrStore(safeMethod, struct{}{}); repeated || !h.Enabled(ctx, slog.LevelDebug) {
		return nil
	}
	ignored := slog.NewRecord(record.Time, slog.LevelDebug, inboundNotificationIgnoredLog, record.PC)
	ignored.AddAttrs(slog.String("method", safeMethod))
	return h.Handler.Handle(ctx, ignored)
}

func (h *notificationLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &notificationLogHandler{Handler: h.Handler.WithAttrs(attrs), seen: h.seen}
}

func (h *notificationLogHandler) WithGroup(name string) slog.Handler {
	return &notificationLogHandler{Handler: h.Handler.WithGroup(name), seen: h.seen}
}

// The SDK logs request errors as strings and reports ignored notifications separately.
func unknownNotificationMethod(record slog.Record) (string, bool) {
	if record.Message != "ignored unhandled notification" {
		return "", false
	}
	var method string
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "method" {
			method = attr.Value.String()
			return false
		}
		return true
	})
	return method, method != ""
}

// boundUnreadableLine replaces the "raw" text of an SDK record with its size and a redacted first part.
func boundUnreadableLine(record slog.Record) slog.Record {
	bounded := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	found := false
	var size int64
	var line string
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "len" && attr.Value.Kind() == slog.KindInt64 {
			size = attr.Value.Int64()
		}
		if attr.Key != "raw" {
			bounded.AddAttrs(attr)
			return true
		}
		found = true
		line = attr.Value.String()
		return true
	})
	if !found {
		return record
	}
	// The SDK can truncate raw before delivery. Its len attribute describes the original frame.
	if size <= 0 {
		size = int64(len(line))
	}
	start := line[:min(len(line), 4*unreadableLineLogBytes)]
	bounded.AddAttrs(
		slog.Int64("raw_bytes", size),
		slog.String("raw_start", diagnostics.RedactAndBound(start, unreadableLineLogBytes)),
	)
	return bounded
}
