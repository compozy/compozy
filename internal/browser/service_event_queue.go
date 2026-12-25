package browser

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/browser/driver"
)

const (
	maxQueuedEvents     = 8192
	maxQueuedEventBytes = 64 << 20
	// A driver subscription holds this many events. The byte limit applies only above it.
	driverEventCapacity = 256
)

// eventQueue keeps the events of one tab in order while its worker waits for Chromium.
type eventQueue struct {
	pending []CDPEvent
	bytes   int
	dropped uint64
}

// add reports false when the queue is full. The tab must then close, because a lost event can bypass a guard.
func (q *eventQueue) add(e CDPEvent, runtime RuntimeKind) bool {
	if driver.DiscardTelemetry(e.Method, len(q.pending), driverEventCapacity) {
		q.dropped++
		driver.LogTelemetryDrop(string(runtime), q.dropped)
		return true
	}
	if len(q.pending) >= maxQueuedEvents ||
		len(q.pending) >= driverEventCapacity && q.bytes+len(e.Params) > maxQueuedEventBytes {
		return false
	}
	q.pending = append(q.pending, e)
	q.bytes += len(e.Params)
	return true
}

func (q *eventQueue) pop() {
	q.bytes -= len(q.pending[0].Params)
	q.pending[0] = CDPEvent{}
	q.pending = q.pending[1:]
}

// queueEvents always drains the driver. The event worker makes one Chromium call for each paused request,
// so a page that starts hundreds of requests in one task would otherwise fill the driver subscription.
func (t *liveTab) queueEvents(ctx context.Context, source <-chan CDPEvent, out chan<- CDPEvent) {
	defer close(out)
	t.mu.Lock()
	runtime := t.info.Runtime
	t.mu.Unlock()
	var q eventQueue
	for open := true; open || len(q.pending) != 0; {
		var send chan<- CDPEvent
		var next CDPEvent
		if len(q.pending) != 0 {
			send, next = out, q.pending[0]
		}
		select {
		case <-ctx.Done():
			return
		case send <- next:
			q.pop()
		case e, ok := <-source:
			if !ok {
				source, open = nil, false
				continue
			}
			if !q.add(e, runtime) {
				slog.WarnContext(ctx, "The browser event queue is full.", fieldTabID, t.id,
					"method", e.Method, "queued_events", len(q.pending), "queued_bytes", q.bytes)
				// The worker can still wait for Chromium. Stop it with the tab.
				t.failEventWorker(ctx, eventQueueFull)
				return
			}
		}
	}
}
