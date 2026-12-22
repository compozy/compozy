package mcp

import "time"

// hostedMemoryTrimDelay outlasts a provider's startup burst of list pages.
const hostedMemoryTrimDelay = 2 * time.Second

// hostedMemoryTrim runs one release after the last projection work of a burst. It never ticks while idle.
type hostedMemoryTrim struct {
	timer *time.Timer
}

func newHostedMemoryTrim(release func()) *hostedMemoryTrim {
	if release == nil {
		return nil
	}
	timer := time.AfterFunc(hostedMemoryTrimDelay, release)
	timer.Stop()
	return &hostedMemoryTrim{timer: timer}
}

func (t *hostedMemoryTrim) schedule() {
	if t != nil {
		t.timer.Reset(hostedMemoryTrimDelay)
	}
}

func (t *hostedMemoryTrim) stop() {
	if t != nil {
		t.timer.Stop()
	}
}
