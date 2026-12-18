package config

import (
	"errors"
	"time"
)

type SessionCheckpointsConfig struct {
	Enabled                  bool          `toml:"enabled"`
	CaptureTimeout           time.Duration `toml:"capture_timeout"`
	MaxUntrackedFileBytes    int64         `toml:"max_untracked_file_bytes"`
	MaxCheckpointsPerSession int           `toml:"max_checkpoints_per_session"`
	Retention                time.Duration `toml:"retention"`
}

func DefaultSessionCheckpointsConfig() SessionCheckpointsConfig {
	return SessionCheckpointsConfig{
		Enabled: true, CaptureTimeout: 5 * time.Second, MaxUntrackedFileBytes: 2 << 20,
		MaxCheckpointsPerSession: 100, Retention: 14 * 24 * time.Hour,
	}
}

func (c SessionCheckpointsConfig) Validate() error {
	switch {
	case c.CaptureTimeout < 500*time.Millisecond || c.CaptureTimeout > 30*time.Second:
		return errors.New("session.checkpoints.capture_timeout must be between 500ms and 30s")
	case c.MaxUntrackedFileBytes < 64<<10 || c.MaxUntrackedFileBytes > 64<<20:
		return errors.New("session.checkpoints.max_untracked_file_bytes must be between 64 KiB and 64 MiB")
	case c.MaxCheckpointsPerSession < 10 || c.MaxCheckpointsPerSession > 1000:
		return errors.New("session.checkpoints.max_checkpoints_per_session must be between 10 and 1000")
	case c.Retention < time.Hour || c.Retention > 2160*time.Hour:
		return errors.New("session.checkpoints.retention must be between 1h and 2160h")
	}
	return nil
}

type sessionCheckpointsOverlay struct {
	Enabled                  *bool          `toml:"enabled"`
	CaptureTimeout           *time.Duration `toml:"capture_timeout"`
	MaxUntrackedFileBytes    *int64         `toml:"max_untracked_file_bytes"`
	MaxCheckpointsPerSession *int           `toml:"max_checkpoints_per_session"`
	Retention                *time.Duration `toml:"retention"`
}

func (o sessionCheckpointsOverlay) apply(c *SessionCheckpointsConfig) {
	if o.Enabled != nil {
		c.Enabled = *o.Enabled
	}
	if o.CaptureTimeout != nil {
		c.CaptureTimeout = *o.CaptureTimeout
	}
	if o.MaxUntrackedFileBytes != nil {
		c.MaxUntrackedFileBytes = *o.MaxUntrackedFileBytes
	}
	if o.MaxCheckpointsPerSession != nil {
		c.MaxCheckpointsPerSession = *o.MaxCheckpointsPerSession
	}
	if o.Retention != nil {
		c.Retention = *o.Retention
	}
}
