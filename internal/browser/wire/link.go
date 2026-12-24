package wire

import "time"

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
	if w.link.wait.IsZero() && w.inFlight() >= w.limit(now) {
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

func (w *FrameWindow) CastAck(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.link.held = false
	w.link.ack = now
	w.stillAt = now.Add(stillDelay())
	w.wakeWriter()
}

func (w *FrameWindow) Backlogged(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.link.backlogged(now)
}

func (w *FrameWindow) IdleDeadline() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.link.ack.Add(stillDelay()), w.link.idle()
}
