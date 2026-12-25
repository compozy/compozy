package core

import "time"

const (
	// transcriptFlushMinDelay joins the events of one burst into one frame.
	transcriptFlushMinDelay = 25 * time.Millisecond
	// transcriptFlushMaxDelay keeps the text of a very long turn in motion.
	transcriptFlushMaxDelay = 250 * time.Millisecond
	// transcriptFlushRestFactor is the rest after a frame, in durations of that frame. Below the
	// maximum delay, a slow read or a slow connection uses at most one fifth of the time.
	transcriptFlushRestFactor = 4
	// transcriptFlushBytesPerSecond is the traffic of one open view below the maximum delay.
	transcriptFlushBytesPerSecond = 2 << 20
)

// transcriptFlushPace spaces the frames of one live transcript stream. A frame carries the
// complete running turn, so with a constant delay a turn costs the square of its length.
type transcriptFlushPace struct {
	timer *time.Timer
	// due is nil while no frame waits.
	due <-chan time.Time
	// rest is the earliest time of the next frame that is not urgent.
	rest time.Time
}

func newTranscriptFlushPace() *transcriptFlushPace {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	return &transcriptFlushPace{timer: timer}
}

// schedule plans the next frame. A frame that already waits keeps its time.
func (p *transcriptFlushPace) schedule() {
	if p.due != nil {
		return
	}
	p.timer.Reset(max(transcriptFlushMinDelay, time.Until(p.rest)))
	p.due = p.timer.C
}

// flush writes one frame now and rests in proportion to its cost.
func (p *transcriptFlushPace) flush(writer FlushWriter, write func(FlushWriter)) {
	p.timer.Stop()
	p.due = nil
	frame := &meteredFlushWriter{FlushWriter: writer}
	startedAt := time.Now()
	write(frame)
	finishedAt := time.Now()
	p.rest = finishedAt.Add(transcriptFlushRest(frame.bytes, finishedAt.Sub(startedAt)))
}

func transcriptFlushRest(frameBytes int64, frameDuration time.Duration) time.Duration {
	bySize := time.Duration(frameBytes) * time.Second / transcriptFlushBytesPerSecond
	byDuration := frameDuration * transcriptFlushRestFactor
	return min(max(transcriptFlushMinDelay, bySize, byDuration), transcriptFlushMaxDelay)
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
