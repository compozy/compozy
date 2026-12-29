package core

import "github.com/compozy/compozy/internal/sse"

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
