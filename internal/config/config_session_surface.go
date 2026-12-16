package config

import (
	"fmt"
)

// SessionSurfaceConfig bounds the durable surface replay.
// The bound is global-only: the daemon reads it once from its global
// configuration into the session manager, so a workspace overlay cannot supply
// it and a workspace-scope write is rejected.
type SessionSurfaceConfig struct {
	// ReplayPageSize is the number of durable surface events one replay page reads.
	// The replay loop stops on a short page, so the read limit and the termination
	// check read the same value.
	ReplayPageSize int `toml:"replay_page_size,omitempty"`
}

const (
	minSessionSurfaceReplayPageSize = 10
	maxSessionSurfaceReplayPageSize = 10000
)

// sessionSurfaceConfigKey names the section that holds the durable surface replay bounds.
const sessionSurfaceConfigKey = "surface"

// sessionSurfaceConfigSegments prefixes the daemon-wide surface replay bound paths.
var sessionSurfaceConfigSegments = []string{sessionConfigKey, sessionSurfaceConfigKey}

// DefaultSessionSurfaceConfig returns the default surface replay bounds.
func DefaultSessionSurfaceConfig() SessionSurfaceConfig {
	return SessionSurfaceConfig{ReplayPageSize: 500}
}

// Normalize returns a config copy with implicit defaults applied.
func (c SessionSurfaceConfig) Normalize() SessionSurfaceConfig {
	if c.ReplayPageSize == 0 {
		c.ReplayPageSize = DefaultSessionSurfaceConfig().ReplayPageSize
	}
	return c
}

// Validate ensures the surface replay bounds stay inside their supported range.
func (c SessionSurfaceConfig) Validate() error {
	normalized := c.Normalize()
	if normalized.ReplayPageSize < minSessionSurfaceReplayPageSize ||
		normalized.ReplayPageSize > maxSessionSurfaceReplayPageSize {
		return fmt.Errorf(
			"session.surface.replay_page_size must be between %d and %d: %d",
			minSessionSurfaceReplayPageSize,
			maxSessionSurfaceReplayPageSize,
			normalized.ReplayPageSize,
		)
	}
	return nil
}

type sessionSurfaceOverlay struct {
	ReplayPageSize *int `toml:"replay_page_size"`
}

func (o sessionSurfaceOverlay) Apply(dst *SessionSurfaceConfig) {
	if o.ReplayPageSize != nil {
		dst.ReplayPageSize = *o.ReplayPageSize
	}
}
