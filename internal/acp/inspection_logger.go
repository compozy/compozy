package acp

import (
	"context"
	"log/slog"
)

// inspectionLogger serves the disposable drivers that only read provider facts. Catalog refreshes
// and sign-in checks repeat them all day, so their routine progress is debug information.
func inspectionLogger() *slog.Logger {
	return slog.New(routineProgressHandler{next: slog.Default().Handler()})
}

// routineProgressHandler records information as debug and keeps every other level.
type routineProgressHandler struct{ next slog.Handler }

func (h routineProgressHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, routineProgressLevel(level))
}

func (h routineProgressHandler) Handle(ctx context.Context, record slog.Record) error {
	record.Level = routineProgressLevel(record.Level)
	return h.next.Handle(ctx, record)
}

func (h routineProgressHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return routineProgressHandler{next: h.next.WithAttrs(attrs)}
}

func (h routineProgressHandler) WithGroup(name string) slog.Handler {
	return routineProgressHandler{next: h.next.WithGroup(name)}
}

func routineProgressLevel(level slog.Level) slog.Level {
	if level == slog.LevelInfo {
		return slog.LevelDebug
	}
	return level
}
