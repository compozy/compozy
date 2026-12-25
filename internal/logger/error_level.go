package logger

import (
	"context"
	"errors"
	"log/slog"
)

// ErrorLevel returns DEBUG for a call that its caller canceled, because that is not a failure. Each other error gets
// the fallback.
func ErrorLevel(err error, fallback slog.Level) slog.Level {
	if errors.Is(err, context.Canceled) {
		return slog.LevelDebug
	}
	return fallback
}
