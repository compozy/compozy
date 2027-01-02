package config

import "time"

type daemonRestartOverlay struct {
	AskAfter *time.Duration `toml:"ask_after"`
}

type daemonOverlay struct {
	Restart                             daemonRestartOverlay        `toml:"restart"`
	KeepAwake                           *string                     `toml:"keep_awake"`
	ShutdownGrace                       *time.Duration              `toml:"shutdown_grace"`
	Socket                              *string                     `toml:"socket"`
	MemoryReportInterval                *time.Duration              `toml:"memory_report_interval"`
	SubprocessHealthEscalationThreshold *int                        `toml:"subprocess_health_escalation_threshold"`
	ReloadTimeouts                      daemonReloadTimeoutsOverlay `toml:"reload_timeouts"`
	Load                                daemonLoadOverlay           `toml:"load"`
}

type daemonLoadOverlay struct {
	AgentNiceness      *int           `toml:"agent_niceness"`
	AdmissionThreshold *float64       `toml:"admission_threshold"`
	AdmissionMaxWait   *time.Duration `toml:"admission_max_wait"`
}

type daemonReloadTimeoutsOverlay struct {
	Providers *time.Duration `toml:"providers"`
	MCP       *time.Duration `toml:"mcp"`
}

func (o daemonOverlay) Apply(dst *DaemonConfig) {
	if o.Restart.AskAfter != nil {
		dst.Restart = DaemonRestartConfig{AskAfter: *o.Restart.AskAfter, configured: true}
	}
	if o.KeepAwake != nil {
		dst.KeepAwake = *o.KeepAwake
	}
	if o.ShutdownGrace != nil {
		dst.ShutdownGrace = *o.ShutdownGrace
	}
	if o.Socket != nil {
		dst.Socket = *o.Socket
	}
	if o.MemoryReportInterval != nil {
		dst.MemoryReportInterval = *o.MemoryReportInterval
	}
	if o.SubprocessHealthEscalationThreshold != nil {
		dst.SubprocessHealthEscalationThreshold = *o.SubprocessHealthEscalationThreshold
	}
	o.ReloadTimeouts.Apply(&dst.ReloadTimeouts)
	o.Load.Apply(&dst.Load)
}

func (o daemonLoadOverlay) Apply(dst *DaemonLoadConfig) {
	if o.AgentNiceness != nil {
		dst.AgentNiceness = *o.AgentNiceness
	}
	if o.AdmissionThreshold != nil {
		dst.AdmissionThreshold = *o.AdmissionThreshold
	}
	if o.AdmissionMaxWait != nil {
		dst.AdmissionMaxWait = *o.AdmissionMaxWait
	}
}

func (o daemonReloadTimeoutsOverlay) Apply(dst *DaemonReloadTimeoutsConfig) {
	builtIn := DefaultDaemonReloadTimeoutsConfig()
	applyInertKey(&dst.Providers, o.Providers, builtIn.Providers, providersReloadTimeoutKey)
	applyInertKey(&dst.MCP, o.MCP, builtIn.MCP, mcpReloadTimeoutKey)
}
