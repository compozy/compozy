package logger

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/redact"
)

// redactingHandler resolves the process engine per record instead of capturing it at
// construction. The daemon builds its logger before it can read the active profile's
// config layer, and the profile can change redact.enabled, so the handler must follow the
// snapshot taken from the effective boot config.
type redactingHandler struct {
	next slog.Handler
}

func newRedactingHandler(next slog.Handler) slog.Handler {
	return &redactingHandler{next: next}
}

func (h *redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	engine := redact.ProcessEngine()
	redacted := slog.NewRecord(record.Time, record.Level, engine.RedactString(record.Message), record.PC)
	attrs := make([]slog.Attr, 0, record.NumAttrs())
	record.Attrs(func(attr slog.Attr) bool {
		attrs = append(attrs, attr)
		return true
	})
	redacted.AddAttrs(engine.RedactLogAttrs(attrs)...)
	return h.next.Handle(ctx, redacted)
}

func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &redactingHandler{next: h.next.WithAttrs(redact.ProcessEngine().RedactLogAttrs(attrs))}
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	return &redactingHandler{next: h.next.WithGroup(name)}
}

var _ slog.Handler = (*redactingHandler)(nil)
