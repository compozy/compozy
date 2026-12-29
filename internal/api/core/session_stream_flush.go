package core

import (
	"github.com/compozy/compozy/internal/sse"
	"github.com/compozy/compozy/internal/store"
)

// A cold timer can win the select while a durable stop is already in the queue.
// Capture the buffered watermark before reading status. Do not wait for another event.
func (h *BaseHandlers) drainTranscriptWakes(
	writer FlushWriter, sessionID string, cursor int64, pending *store.SessionEvent, events <-chan store.SessionEvent,
) error {
	// The broadcaster can replace a queued wake. Never wait for its replacement.
	for range len(events) {
		var event store.SessionEvent
		select {
		case next, ok := <-events:
			if !ok {
				return nil
			}
			event = next
		default:
			return nil
		}
		immediate, err := h.prepareTranscriptWake(writer, sessionID, cursor, event)
		if err != nil {
			return err
		}
		if event.Sequence >= pending.Sequence {
			*pending = event
		}
		if immediate {
			break
		}
	}
	return nil
}

func flushTranscriptFrame(pace *sse.TranscriptPace, writer FlushWriter, write func(FlushWriter)) {
	pace.Flush(func() int64 {
		frame := &meteredFlushWriter{FlushWriter: writer}
		write(frame)
		return frame.bytes
	})
}

// meteredFlushWriter counts the bytes that one frame writes.
type meteredFlushWriter struct {
	FlushWriter
	bytes int64
}

func (w *meteredFlushWriter) Write(data []byte) (int, error) {
	written, err := w.FlushWriter.Write(data)
	w.bytes += int64(written)
	return written, err
}

// FlushError keeps the error that a WebSocket or a compressed connection reports at the flush.
func (w *meteredFlushWriter) FlushError() error {
	return flushSSE(w.FlushWriter)
}
