package terminal

import "time"

type Settings struct {
	SaveOutput bool
	Relaunch   bool
	Inspection [][]string
	// BrowserOpenHome is the absolute Compozy home when browser.terminal_open is enabled.
	BrowserOpenHome  string
	DefaultShell     string
	ShellIntegration bool
	ScrollbackBytes  int
	DetachedTTL      time.Duration
	ExitRetention    time.Duration
	// AgentIdleTTL closes an idle agent shell after its run. Zero turns the rule off.
	AgentIdleTTL           time.Duration
	Recording              bool
	RecordingRetentionDays int
	MaxPerWorkspace        int
	MaxPerDaemon           int
	MaxSubscribers         int
}

func DefaultSettings() Settings {
	return Settings{
		SaveOutput: true, Relaunch: true, ShellIntegration: true,
		ScrollbackBytes:        1 << 20,
		DetachedTTL:            24 * time.Hour,
		ExitRetention:          15 * time.Minute,
		AgentIdleTTL:           10 * time.Minute,
		RecordingRetentionDays: 30,
		MaxPerWorkspace:        32,
		MaxPerDaemon:           128,
		MaxSubscribers:         16,
	}
}
