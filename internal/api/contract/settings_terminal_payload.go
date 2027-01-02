package contract

// SettingsTerminalPayload projects the complete [terminal] policy block.
type SettingsTerminalPayload struct {
	Appearance       *SettingsTerminalAppearancePayload `json:"appearance,omitempty"`
	SaveOutput       *bool                              `json:"save_output,omitempty"`
	Relaunch         *bool                              `json:"relaunch,omitempty"`
	DefaultShell     string                             `json:"default_shell"`
	ShellIntegration bool                               `json:"shell_integration"`
	ScrollbackBytes  int                                `json:"scrollback_bytes"`
	DetachedTTL      string                             `json:"detached_ttl"`
	ExitRetention    string                             `json:"exit_retention"`
	// AgentIdleTTL is optional so that a client that predates the key keeps the current value.
	AgentIdleTTL           string `json:"agent_idle_ttl,omitempty"`
	Recording              bool   `json:"recording"`
	RecordingRetentionDays int    `json:"recording_retention_days"`
	MaxPerWorkspace        int    `json:"max_per_workspace"`
	MaxPerDaemon           int    `json:"max_per_daemon"`
	MaxSubscribers         int    `json:"max_subscribers"`
}

// SettingsTerminalAppearancePayload is optional for clients that predate emulator settings.
type SettingsTerminalAppearancePayload struct {
	CursorStyle          string  `json:"cursor_style"`
	CursorBlink          bool    `json:"cursor_blink"`
	ScrollbackLines      int     `json:"scrollback_lines"`
	MinimumContrastRatio float64 `json:"minimum_contrast_ratio"`
}
