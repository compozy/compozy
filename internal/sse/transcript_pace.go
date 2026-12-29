package sse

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

// TranscriptPace spaces live frames by their measured cost. A full turn or
// a large changed tool result can take much longer to send than a text patch.
type TranscriptPace struct {
	timer *time.Timer
	// due is nil while no frame waits.
	due <-chan time.Time
	// rest is the earliest time of the next frame that is not urgent.
	rest time.Time
}

// NewTranscriptPace starts with no delay for the first frame.
func NewTranscriptPace() *TranscriptPace {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	return &TranscriptPace{timer: timer}
}

// Schedule waits only for the rest of the previous frame. A cold stream can write at once.
func (p *TranscriptPace) Schedule() {
	if p.due != nil {
		return
	}
	p.timer.Reset(time.Until(p.rest))
	p.due = p.timer.C
}

// Flush writes one frame now. The callback returns the number of bytes it wrote.
func (p *TranscriptPace) Flush(write func() int64) {
	p.timer.Stop()
	p.due = nil
	start := time.Now()
	n := write()
	end := time.Now()
	p.rest = end.Add(transcriptFlushRest(n, end.Sub(start)))
}

// Due returns a nil channel until the next scheduled frame.
func (p *TranscriptPace) Due() <-chan time.Time { return p.due }

// Stop releases the timer when the client disconnects.
func (p *TranscriptPace) Stop() { p.timer.Stop() }

func transcriptFlushRest(frameBytes int64, frameDuration time.Duration) time.Duration {
	bySize := time.Duration(frameBytes) * time.Second / transcriptFlushBytesPerSecond
	byDuration := frameDuration * transcriptFlushRestFactor
	return min(max(transcriptFlushMinDelay, bySize, byDuration), transcriptFlushMaxDelay)
}
