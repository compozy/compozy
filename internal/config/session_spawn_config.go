package config

import "errors"

const (
	// DefaultSessionSpawnMaxChildren is the default live governed-child cap of a session
	// whose stored spawn budget leaves max_children unset.
	DefaultSessionSpawnMaxChildren = 5

	minSessionSpawnMaxChildren = 1
)

var errSessionSpawnMaxChildren = errors.New("session.spawn.max_children must be at least 1")

// SessionSpawnConfig sets the default spawn budget of sessions without a stored cap.
type SessionSpawnConfig struct {
	// MaxChildren is the live governed-child cap of a session whose stored budget
	// leaves max_children unset. Spawned children copy the cap of their parent.
	MaxChildren int `toml:"max_children"`
}

type sessionSpawnOverlay struct {
	MaxChildren *int `toml:"max_children"`
}

// DefaultSessionSpawnConfig returns the default spawn budget settings.
func DefaultSessionSpawnConfig() SessionSpawnConfig {
	return SessionSpawnConfig{MaxChildren: DefaultSessionSpawnMaxChildren}
}

// Validate ensures the default spawn budget is usable.
func (c SessionSpawnConfig) Validate() error {
	if c.MaxChildren < minSessionSpawnMaxChildren {
		return errSessionSpawnMaxChildren
	}
	return nil
}

func (o sessionSpawnOverlay) Apply(dst *SessionSpawnConfig) {
	if o.MaxChildren != nil {
		dst.MaxChildren = *o.MaxChildren
	}
}
