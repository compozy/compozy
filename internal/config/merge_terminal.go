package config

import "time"

type terminalAppearanceOverlay struct {
	CursorStyle          *string  `toml:"cursor_style"`
	CursorBlink          *bool    `toml:"cursor_blink"`
	ScrollbackLines      *int     `toml:"scrollback_lines"`
	MinimumContrastRatio *float64 `toml:"minimum_contrast_ratio"`
}

type terminalOverlay struct {
	Appearance             terminalAppearanceOverlay `toml:"appearance"`
	DefaultShell           *string                   `toml:"default_shell"`
	SaveOutput             *bool                     `toml:"save_output"`
	Relaunch               *bool                     `toml:"relaunch"`
	ShellIntegration       *bool                     `toml:"shell_integration"`
	ScrollbackBytes        *int                      `toml:"scrollback_bytes"`
	DetachedTTL            *time.Duration            `toml:"detached_ttl"`
	ExitRetention          *time.Duration            `toml:"exit_retention"`
	AgentIdleTTL           *time.Duration            `toml:"agent_idle_ttl"`
	Recording              *bool                     `toml:"recording"`
	RecordingRetentionDays *int                      `toml:"recording_retention_days"`
	MaxPerWorkspace        *int                      `toml:"max_per_workspace"`
	MaxPerDaemon           *int                      `toml:"max_per_daemon"`
	MaxSubscribers         *int                      `toml:"max_subscribers"`
}

func (o terminalOverlay) Apply(dst *TerminalConfig) {
	if o.Appearance.CursorStyle != nil {
		dst.Appearance.CursorStyle = *o.Appearance.CursorStyle
	}
	if o.Appearance.CursorBlink != nil {
		dst.Appearance.CursorBlink = *o.Appearance.CursorBlink
	}
	if o.Appearance.ScrollbackLines != nil {
		dst.Appearance.ScrollbackLines = *o.Appearance.ScrollbackLines
	}
	if o.Appearance.MinimumContrastRatio != nil {
		dst.Appearance.MinimumContrastRatio = *o.Appearance.MinimumContrastRatio
	}
	if o.DefaultShell != nil {
		dst.DefaultShell = *o.DefaultShell
	}
	if o.Relaunch != nil {
		dst.Relaunch = *o.Relaunch
	}
	if o.SaveOutput != nil {
		dst.SaveOutput = *o.SaveOutput
	}
	if o.ShellIntegration != nil {
		dst.ShellIntegration = *o.ShellIntegration
	}
	if o.ScrollbackBytes != nil {
		dst.ScrollbackBytes = *o.ScrollbackBytes
	}
	if o.DetachedTTL != nil {
		dst.DetachedTTL = *o.DetachedTTL
	}
	if o.ExitRetention != nil {
		dst.ExitRetention = *o.ExitRetention
	}
	if o.AgentIdleTTL != nil {
		dst.AgentIdleTTL = *o.AgentIdleTTL
	}
	if o.Recording != nil {
		dst.Recording = *o.Recording
	}
	if o.RecordingRetentionDays != nil {
		dst.RecordingRetentionDays = *o.RecordingRetentionDays
	}
	if o.MaxPerWorkspace != nil {
		dst.MaxPerWorkspace = *o.MaxPerWorkspace
	}
	if o.MaxPerDaemon != nil {
		dst.MaxPerDaemon = *o.MaxPerDaemon
	}
	if o.MaxSubscribers != nil {
		dst.MaxSubscribers = *o.MaxSubscribers
	}
}
