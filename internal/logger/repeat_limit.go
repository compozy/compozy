package logger

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

const (
	repeatLimitWindow    = time.Minute
	repeatLimitPerWindow = 300
	// repeatLimitMessages bounds the table. A message that finds it full is not limited.
	repeatLimitMessages = 1024
)

// repeatLimitHandler drops a message that repeats too often, so one failing loop cannot rotate the
// evidence of every other event away. Debug records have no limit.
type repeatLimitHandler struct {
	next    slog.Handler
	limiter *repeatLimiter
}

type repeatedMessage struct {
	level slog.Level
	text  string
}

// repeatLimiter counts the messages of one window for a logger and every logger derived from it.
type repeatLimiter struct {
	root slog.Handler

	mu      sync.Mutex
	started time.Time
	counts  map[repeatedMessage]int
}

func newRepeatLimitHandler(next slog.Handler) *repeatLimitHandler {
	return &repeatLimitHandler{
		next:    next,
		limiter: &repeatLimiter{root: next, counts: make(map[repeatedMessage]int)},
	}
}

func (h *repeatLimitHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *repeatLimitHandler) Handle(ctx context.Context, record slog.Record) error {
	if record.Level < slog.LevelInfo {
		return h.next.Handle(ctx, record)
	}
	admitted, dropped := h.limiter.admit(record.Time, repeatedMessage{level: record.Level, text: record.Message})
	err := h.limiter.report(ctx, record.Time, dropped)
	if admitted {
		err = errors.Join(err, h.next.Handle(ctx, record))
	}
	return err
}

func (h *repeatLimitHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &repeatLimitHandler{next: h.next.WithAttrs(attrs), limiter: h.limiter}
}

func (h *repeatLimitHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &repeatLimitHandler{next: h.next.WithGroup(name), limiter: h.limiter}
}

// admit counts one record. It also returns the dropped lines of the window that the record ends.
func (l *repeatLimiter) admit(now time.Time, message repeatedMessage) (bool, map[repeatedMessage]int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var dropped map[repeatedMessage]int
	if now.Sub(l.started) >= repeatLimitWindow {
		dropped = l.takeDropped()
		l.started = now
	}
	count, known := l.counts[message]
	if !known && len(l.counts) >= repeatLimitMessages {
		return true, dropped
	}
	l.counts[message] = count + 1
	return count < repeatLimitPerWindow, dropped
}

// flush reports the dropped lines of the current window.
func (l *repeatLimiter) flush() error {
	l.mu.Lock()
	dropped := l.takeDropped()
	l.mu.Unlock()
	return l.report(context.Background(), time.Now(), dropped)
}

// takeDropped empties the table. The caller holds the mutex.
func (l *repeatLimiter) takeDropped() map[repeatedMessage]int {
	var dropped map[repeatedMessage]int
	for message, count := range l.counts {
		if count <= repeatLimitPerWindow {
			continue
		}
		if dropped == nil {
			dropped = make(map[repeatedMessage]int)
		}
		dropped[message] = count - repeatLimitPerWindow
	}
	clear(l.counts)
	return dropped
}

func (l *repeatLimiter) report(ctx context.Context, now time.Time, dropped map[repeatedMessage]int) error {
	var errs []error
	for message, count := range dropped {
		record := slog.NewRecord(now, slog.LevelWarn, "logger: repeated message limited", 0)
		record.AddAttrs(
			slog.Group("limited", "message", message.text, "level", message.level.String()),
			slog.Int("dropped", count),
			slog.Int("limit_per_minute", repeatLimitPerWindow),
		)
		if l.root.Enabled(ctx, slog.LevelWarn) {
			errs = append(errs, l.root.Handle(ctx, record))
		}
	}
	return errors.Join(errs...)
}
