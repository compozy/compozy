package delegation

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

type retries struct {
	mu      sync.Mutex
	entries map[string]retry
}
type retry struct {
	errorText string
	delay     time.Duration
	next      time.Time
}

func (r *retries) ready(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !now.Before(r.entries[key].next)
}

func (r *retries) record(ctx context.Context, logger *slog.Logger, key string, now time.Time, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		delete(r.entries, key)
		return
	}
	if r.entries == nil {
		r.entries = map[string]retry{}
	}
	entry := r.entries[key]
	if entry.errorText != err.Error() {
		logger.WarnContext(ctx, "Cannot advance a delegation", "delegation_id", key, "error", err)
		entry = retry{errorText: err.Error()}
	}
	entry.delay = min(time.Minute, max(2*time.Second, 2*entry.delay))
	entry.next = now.Add(entry.delay)
	r.entries[key] = entry
}

func (r *retries) clear(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.entries, key)
}
