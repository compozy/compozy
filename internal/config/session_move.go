package config

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	sessionMoveConfigKey = "move"
	sessionConfigKey     = "session"
)

// SessionMoveConfig controls computer move limits on this daemon.
type SessionMoveConfig struct {
	MaxBundleBytes     int64         `toml:"max_bundle_bytes"`
	MaxTranscriptBytes int64         `toml:"max_transcript_bytes"`
	Retention          time.Duration `toml:"retention"`
	PhaseTimeout       time.Duration `toml:"phase_timeout"`
	WriterStopTimeout  time.Duration `toml:"writer_stop_timeout"`
	CloneRoot          string        `toml:"clone_root"`
	IgnoredRegenerable []string      `toml:"ignored_regenerable"`
}

func DefaultSessionMoveConfig() SessionMoveConfig {
	return SessionMoveConfig{
		MaxBundleBytes:     200 << 20,
		MaxTranscriptBytes: 8 << 20,
		Retention:          336 * time.Hour,
		PhaseTimeout:       10 * time.Minute,
		WriterStopTimeout:  10 * time.Second,
		CloneRoot:          "~/Code",
		IgnoredRegenerable: []string{
			"node_modules",
			".venv",
			"venv",
			"target",
			"dist",
			"build",
			".next",
			".turbo",
			".cache",
		},
	}
}

// ResolveCloneRoot expands the configured path using the daemon operator's home.
func (c SessionMoveConfig) ResolveCloneRoot(home HomePaths) string {
	if c.CloneRoot == "~" {
		return filepath.Clean(home.OperatorHomeDir)
	}
	if path, ok := strings.CutPrefix(c.CloneRoot, "~/"); ok {
		return filepath.Join(home.OperatorHomeDir, path)
	}
	return filepath.Clean(c.CloneRoot)
}

func (c SessionMoveConfig) Validate() error {
	switch {
	case c.MaxBundleBytes < 1<<20 || c.MaxBundleBytes > 2<<30:
		return fmt.Errorf("session.move.max_bundle_bytes must be between 1 MiB and 2 GiB")
	case c.MaxTranscriptBytes < 64<<10 || c.MaxTranscriptBytes > 64<<20:
		return fmt.Errorf("session.move.max_transcript_bytes must be between 64 KiB and 64 MiB")
	case c.Retention < 0:
		return fmt.Errorf("session.move.retention must be nonnegative")
	case c.PhaseTimeout < time.Minute || c.PhaseTimeout > 15*time.Minute:
		return fmt.Errorf("session.move.phase_timeout must be between 1m and 15m")
	case c.WriterStopTimeout < time.Second || c.WriterStopTimeout > 2*time.Minute:
		return fmt.Errorf("session.move.writer_stop_timeout must be between 1s and 2m")
	case !filepath.IsAbs(c.CloneRoot) && c.CloneRoot != "~" && !strings.HasPrefix(c.CloneRoot, "~/"):
		return fmt.Errorf("session.move.clone_root must be absolute after home expansion")
	}
	for _, folder := range c.IgnoredRegenerable {
		if strings.TrimSpace(folder) == "" || folder == "." || folder == ".." ||
			strings.ContainsAny(folder, "/\\\x00") {
			return fmt.Errorf("session.move.ignored_regenerable contains an invalid folder name %q", folder)
		}
	}
	return nil
}

type sessionMoveOverlay struct {
	MaxBundleBytes     *int64         `toml:"max_bundle_bytes"`
	MaxTranscriptBytes *int64         `toml:"max_transcript_bytes"`
	Retention          *time.Duration `toml:"retention"`
	PhaseTimeout       *time.Duration `toml:"phase_timeout"`
	WriterStopTimeout  *time.Duration `toml:"writer_stop_timeout"`
	CloneRoot          *string        `toml:"clone_root"`
	IgnoredRegenerable []string       `toml:"ignored_regenerable"`
}

func (o sessionMoveOverlay) apply(dst *SessionMoveConfig) {
	if o.MaxBundleBytes != nil {
		dst.MaxBundleBytes = *o.MaxBundleBytes
	}
	if o.MaxTranscriptBytes != nil {
		dst.MaxTranscriptBytes = *o.MaxTranscriptBytes
	}
	if o.Retention != nil {
		dst.Retention = *o.Retention
	}
	if o.PhaseTimeout != nil {
		dst.PhaseTimeout = *o.PhaseTimeout
	}
	if o.WriterStopTimeout != nil {
		dst.WriterStopTimeout = *o.WriterStopTimeout
	}
	if o.CloneRoot != nil {
		dst.CloneRoot = *o.CloneRoot
	}
	if o.IgnoredRegenerable != nil {
		dst.IgnoredRegenerable = slices.Clone(o.IgnoredRegenerable)
	}
}
