package session

import "time"

const (
	checkpointCaptureTimeout = "capture_timeout"
	checkpointProbeBudget    = 500 * time.Millisecond
	checkpointProbeWindow    = 30 * time.Second
)

// A slow checkout must not consume the full prompt budget on every turn.
// An immutable import can continue in the background. Working files must stop
// contributing to the baseline before the provider can write them.
func (c *checkpointServices) baselineBudget(root string, now time.Time, configured time.Duration) time.Duration {
	c.captureMu.Lock()
	defer c.captureMu.Unlock()
	if now.Before(c.slowUntil[root]) {
		return min(configured, c.probeBudget)
	}
	delete(c.slowUntil, root)
	return configured
}

func (c *checkpointServices) recordCapture(root string, now time.Time, reason string, queued bool) {
	c.captureMu.Lock()
	defer c.captureMu.Unlock()
	c.health.record(now, reason)
	switch reason {
	case "":
		delete(c.slowUntil, root)
	case checkpointCaptureTimeout:
		// A queued capture had less time to finish its snapshot. Only an
		// uncontended timeout measures the checkout against its full budget.
		if queued {
			return
		}
		if c.slowUntil == nil {
			c.slowUntil = make(map[string]time.Time)
		}
		if now.Before(c.slowUntil[root]) {
			return
		}
		for path, until := range c.slowUntil {
			if !now.Before(until) {
				delete(c.slowUntil, path)
			}
		}
		c.slowUntil[root] = now.Add(c.probeWindow)
	}
}
