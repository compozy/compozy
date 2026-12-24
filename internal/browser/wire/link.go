package wire

import "time"

// Each bucket holds the fastest acknowledgment in one second. A short
// queue cannot raise the minimum, but a route change ages out old samples.
type roundTripWindow [5]struct {
	at    time.Time
	delay time.Duration
}

func (w *roundTripWindow) record(now time.Time, elapsed time.Duration) {
	second := now.Truncate(time.Second)
	index := second.Unix() % int64(len(w))
	if index < 0 {
		index += int64(len(w))
	}
	b := &w[index]
	if !b.at.Equal(second) || elapsed < b.delay {
		b.at, b.delay = second, elapsed
	}
}

func (w *roundTripWindow) minimum(now time.Time) time.Duration {
	var best time.Duration
	found := false
	for _, b := range w {
		if !b.at.IsZero() && now.Sub(b.at) < time.Duration(len(w))*time.Second && (!found || b.delay < best) {
			best, found = b.delay, true
		}
	}
	return best
}

const lateLinkWait = 150 * time.Millisecond

func stillDelay() time.Duration { return time.Duration(spec.Limits.StillMS) * time.Millisecond }

type linkState struct {
	wait, late, ack time.Time
	pending, held   bool
}

func (l *linkState) idle() bool { return !l.pending && !l.held && !l.ack.IsZero() }

func (l *linkState) backlogged(now time.Time) bool {
	if !l.wait.IsZero() && now.Sub(l.wait) >= lateLinkWait {
		l.late = now
	}
	if l.idle() && now.Sub(l.ack) >= stillDelay() {
		l.late = time.Time{}
	}
	return !l.late.IsZero() && now.Sub(l.late) < 5*time.Second
}

// Replacements keep the first wait. A rate limit alone never marks a link late.
func (w *FrameWindow) Picture(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.link.backlogged(now)
	w.link.pending = true
	w.link.held = true
	if w.link.wait.IsZero() && !w.credit(now) {
		w.link.wait = now
	}
}

func (w *FrameWindow) TakePicture(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.link.backlogged(now)
	w.link.pending = false
	w.link.wait = time.Time{}
}

// CastRestart retires the cancelled CDP slot. Keep the credit history and the late viewer's deadline.
func (w *FrameWindow) CastRestart(now time.Time, restore bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.link.held || w.link.pending {
		w.link.ack = now
		w.stillAt = now.Add(stillDelay())
	}
	w.link.held, w.link.pending, w.link.wait = false, false, time.Time{}
	if restore {
		// Request normal first-picture recovery if the larger cast sends nothing.
		w.pending, w.crisp, w.last = nil, nil, nil
		w.version++
	}
	w.wakeWriter()
}

func (w *FrameWindow) CastAck(now time.Time, initial bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.link.held = false
	// Chromium repeats the current surface after a start, even when the page is still.
	if !initial || w.link.ack.IsZero() {
		w.link.ack = now
		w.stillAt = now.Add(stillDelay())
	}
	w.wakeWriter()
}

func (w *FrameWindow) Backlogged(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	wasLate := !w.link.late.IsZero()
	late := w.link.backlogged(now)
	if wasLate && w.link.late.IsZero() {
		w.wakeWriter()
	}
	return late
}

func (w *FrameWindow) IdleDeadline() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.link.ack.Add(stillDelay()), w.link.idle()
}
