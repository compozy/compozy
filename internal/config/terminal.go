package config

import (
	"math"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultTerminalScrollbackBytes        = 1 << 20
	DefaultTerminalDetachedTTL            = 24 * time.Hour
	DefaultTerminalExitRetention          = 15 * time.Minute
	DefaultTerminalAgentIdleTTL           = 10 * time.Minute
	DefaultTerminalRecordingRetentionDays = 30
	DefaultTerminalMaxPerWorkspace        = 32
	DefaultTerminalMaxPerDaemon           = 128
	DefaultTerminalMaxSubscribers         = 16
	positiveValueMessage                  = "must be greater than zero"
)

// TerminalAppearanceConfig controls the emulator. Zero contrast follows the theme.
type TerminalAppearanceConfig struct {
	CursorStyle          string  `toml:"cursor_style"`
	CursorBlink          bool    `toml:"cursor_blink"`
	ScrollbackLines      int     `toml:"scrollback_lines"`
	MinimumContrastRatio float64 `toml:"minimum_contrast_ratio"`
}

func (a TerminalAppearanceConfig) Validate() error {
	switch a.CursorStyle {
	case "block", "bar", "underline":
	default:
		return ValidationError{Path: "terminal.appearance.cursor_style", Message: "must be block, bar, or underline"}
	}
	if a.ScrollbackLines < 1000 || a.ScrollbackLines > 50000 {
		return ValidationError{Path: "terminal.appearance.scrollback_lines", Message: "must be between 1000 and 50000"}
	}
	ratio := a.MinimumContrastRatio
	if ratio != 0 && (math.IsNaN(ratio) || ratio < 1 || ratio > 21) {
		return ValidationError{
			Path:    "terminal.appearance.minimum_contrast_ratio",
			Message: "must be zero or between 1 and 21",
		}
	}
	return nil
}

// TerminalConfig controls terminal process, retention, and capacity policy.
type TerminalConfig struct {
	Appearance             TerminalAppearanceConfig `toml:"appearance"`
	DefaultShell           string                   `toml:"default_shell"`
	SaveOutput             bool                     `toml:"save_output"`
	Relaunch               bool                     `toml:"relaunch"`
	ShellIntegration       bool                     `toml:"shell_integration"`
	ScrollbackBytes        int                      `toml:"scrollback_bytes"`
	DetachedTTL            time.Duration            `toml:"detached_ttl"`
	ExitRetention          time.Duration            `toml:"exit_retention"`
	AgentIdleTTL           time.Duration            `toml:"agent_idle_ttl"`
	Recording              bool                     `toml:"recording"`
	RecordingRetentionDays int                      `toml:"recording_retention_days"`
	MaxPerWorkspace        int                      `toml:"max_per_workspace"`
	MaxPerDaemon           int                      `toml:"max_per_daemon"`
	MaxSubscribers         int                      `toml:"max_subscribers"`
}

// DefaultTerminalConfig returns the built-in terminal policy.
func DefaultTerminalConfig() TerminalConfig {
	return TerminalConfig{
		Appearance: TerminalAppearanceConfig{
			CursorStyle:     "block",
			CursorBlink:     true,
			ScrollbackLines: 5000,
		},
		SaveOutput: true, Relaunch: true, ShellIntegration: true,
		ScrollbackBytes:        DefaultTerminalScrollbackBytes,
		DetachedTTL:            DefaultTerminalDetachedTTL,
		ExitRetention:          DefaultTerminalExitRetention,
		AgentIdleTTL:           DefaultTerminalAgentIdleTTL,
		RecordingRetentionDays: DefaultTerminalRecordingRetentionDays,
		MaxPerWorkspace:        DefaultTerminalMaxPerWorkspace,
		MaxPerDaemon:           DefaultTerminalMaxPerDaemon,
		MaxSubscribers:         DefaultTerminalMaxSubscribers,
	}
}

// Validate checks terminal policy without probing the local executable set.
func (c TerminalConfig) Validate() error {
	if err := validateTerminalShell(c.DefaultShell); err != nil {
		return err
	}
	checks := []struct {
		path  string
		value int
	}{
		{"terminal.scrollback_bytes", c.ScrollbackBytes},
		{"terminal.recording_retention_days", c.RecordingRetentionDays},
		{"terminal.max_per_workspace", c.MaxPerWorkspace},
		{"terminal.max_per_daemon", c.MaxPerDaemon},
		{"terminal.max_subscribers", c.MaxSubscribers},
	}
	for _, check := range checks {
		if check.value <= 0 {
			return ValidationError{Path: check.path, Message: positiveValueMessage}
		}
	}
	if c.DetachedTTL <= 0 {
		return ValidationError{Path: "terminal.detached_ttl", Message: positiveValueMessage}
	}
	if c.ExitRetention <= 0 {
		return ValidationError{Path: "terminal.exit_retention", Message: positiveValueMessage}
	}
	if c.AgentIdleTTL < 0 {
		return ValidationError{Path: "terminal.agent_idle_ttl", Message: "must be zero or greater"}
	}
	return c.Appearance.Validate()
}

func validateTerminalShell(shell string) error {
	if shell == "" {
		return nil
	}
	if strings.ContainsRune(shell, '\x00') || strings.TrimSpace(shell) != shell {
		return ValidationError{
			Path:    "terminal.default_shell",
			Message: "must be a bare executable name or absolute path",
		}
	}
	if strings.ContainsAny(shell, `/\\`) && !filepath.IsAbs(shell) {
		return ValidationError{
			Path:    "terminal.default_shell",
			Message: "must be a bare executable name or absolute path",
		}
	}
	return nil
}
