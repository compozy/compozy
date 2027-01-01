package session

import "time"

// WithRestartMaxAge overrides the 24-hour automatic continuation window.
func WithRestartMaxAge(age time.Duration) Option {
	return func(m *Manager) {
		if age > 0 {
			m.restartMaxAge = age
		}
	}
}

// Boot sets this policy before repair. A delayed recovery still uses the boot time.
type restartBootPolicy struct {
	at             time.Time
	paused         bool
	stoppedThrough time.Time
}

func (m *Manager) SetRestartPolicy(at, stoppedThrough time.Time, paused bool) {
	m.restartBoot = restartBootPolicy{at: at, paused: paused, stoppedThrough: stoppedThrough}
}

// The operator stop covers prior interruptions even if the next boot also crashes.
func (p restartBootPolicy) stopped(at time.Time) bool {
	return !p.stoppedThrough.IsZero() && !at.IsZero() && !at.After(p.stoppedThrough)
}
