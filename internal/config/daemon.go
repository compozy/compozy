package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// KeepAwake modes control idle sleep without changing the display timeout.
const (
	KeepAwakeOff     = "off"
	KeepAwakeWorking = "working"
	KeepAwakeAlways  = "always"
)

const (
	daemonConfigKey = "daemon"

	defaultDaemonProviderReloadTimeout = 5 * time.Second
	defaultDaemonMCPReloadTimeout      = 10 * time.Second

	minDaemonReloadTimeout       = time.Second
	maxDaemonProviderReloadLimit = 60 * time.Second
	maxDaemonMCPReloadLimit      = 60 * time.Second

	daemonMemoryReportIntervalPath                = "daemon.memory_report_interval"
	daemonSubprocessHealthEscalationThresholdPath = "daemon.subprocess_health_escalation_threshold"
	daemonReloadTimeoutProvidersPath              = "daemon.reload_timeouts.providers"
	daemonReloadTimeoutMCPPath                    = "daemon.reload_timeouts.mcp"
)

// DefaultDaemonMemoryReportInterval is the built-in process memory sampling cadence.
const DefaultDaemonMemoryReportInterval = 5 * time.Minute

// DefaultDaemonSubprocessHealthEscalationThreshold is the number of consecutive
// failed health checks that escalates a task-bound session.
const DefaultDaemonSubprocessHealthEscalationThreshold = 3

// DaemonConfig controls daemon-local socket, runtime reporting, and hot-reload settings.
type DaemonConfig struct {
	Restart                             DaemonRestartConfig        `toml:"restart"`
	KeepAwake                           string                     `toml:"keep_awake"`
	ShutdownGrace                       time.Duration              `toml:"shutdown_grace"`
	Socket                              string                     `toml:"socket"`
	MemoryReportInterval                time.Duration              `toml:"memory_report_interval"`
	SubprocessHealthEscalationThreshold int                        `toml:"subprocess_health_escalation_threshold"`
	ReloadTimeouts                      DaemonReloadTimeoutsConfig `toml:"reload_timeouts"`
	Load                                DaemonLoadConfig           `toml:"load"`
}

// DaemonReloadTimeoutsConfig holds the released daemon.reload_timeouts keys. Both are deprecated and
// read by no runtime code; see inertConfigKeys.
type DaemonReloadTimeoutsConfig struct {
	Providers time.Duration `toml:"providers"`
	MCP       time.Duration `toml:"mcp"`
}

type DaemonRestartConfig struct {
	// A partial daemon settings payload omits this section. An explicit zero is invalid.
	configured bool
	AskAfter   time.Duration `toml:"ask_after"`
}

func defaultDaemonConfig(homePaths HomePaths) DaemonConfig {
	return DaemonConfig{
		Restart:                             DaemonRestartConfig{AskAfter: time.Hour, configured: true},
		KeepAwake:                           KeepAwakeOff,
		ShutdownGrace:                       30 * time.Second,
		Socket:                              homePaths.DaemonSocket,
		MemoryReportInterval:                DefaultDaemonMemoryReportInterval,
		SubprocessHealthEscalationThreshold: DefaultDaemonSubprocessHealthEscalationThreshold,
		ReloadTimeouts:                      DefaultDaemonReloadTimeoutsConfig(),
		Load:                                DefaultDaemonLoadConfig(),
	}
}

// DefaultDaemonReloadTimeoutsConfig returns daemon hot-reload timeout defaults.
func DefaultDaemonReloadTimeoutsConfig() DaemonReloadTimeoutsConfig {
	return DaemonReloadTimeoutsConfig{
		Providers: defaultDaemonProviderReloadTimeout,
		MCP:       defaultDaemonMCPReloadTimeout,
	}
}

// Validate ensures daemon config values are internally consistent.
func (c DaemonConfig) Validate() error {
	if err := ValidateKeepAwake(c.KeepAwake); err != nil {
		return err
	}
	if (c.Restart.configured || c.Restart.AskAfter != 0) &&
		(c.Restart.AskAfter < 5*time.Minute || c.Restart.AskAfter > 24*time.Hour) {
		return ValidationError{Path: "daemon.restart.ask_after", Message: "must be between 5m and 24h"}
	}
	if c.ShutdownGrace < 0 || c.ShutdownGrace > 5*time.Minute {
		return fmt.Errorf("daemon.shutdown_grace must be between 0s and 5m: %s", c.ShutdownGrace)
	}
	if strings.TrimSpace(c.Socket) == "" {
		return errors.New("daemon.socket is required")
	}
	if c.MemoryReportInterval < 0 {
		return fmt.Errorf(
			"%s must be zero or positive: %s",
			daemonMemoryReportIntervalPath,
			c.MemoryReportInterval,
		)
	}
	if c.SubprocessHealthEscalationThreshold < 0 {
		return fmt.Errorf(
			"%s must be zero or positive: %d",
			daemonSubprocessHealthEscalationThresholdPath,
			c.SubprocessHealthEscalationThreshold,
		)
	}
	if err := c.Load.Validate(); err != nil {
		return err
	}
	return c.ReloadTimeouts.Validate()
}

// Validate ensures daemon reload timeout values stay within bounded retry budgets.
func (c DaemonReloadTimeoutsConfig) Validate() error {
	if err := validateDaemonReloadTimeout(
		daemonReloadTimeoutProvidersPath,
		c.Providers,
		maxDaemonProviderReloadLimit,
	); err != nil {
		return err
	}
	if err := validateDaemonReloadTimeout(
		daemonReloadTimeoutMCPPath,
		c.MCP,
		maxDaemonMCPReloadLimit,
	); err != nil {
		return err
	}
	return nil
}

func validateDaemonReloadTimeout(path string, value time.Duration, maxDuration time.Duration) error {
	if value < minDaemonReloadTimeout || value > maxDuration {
		return fmt.Errorf("%s must be between %s and %s: %s", path, minDaemonReloadTimeout, maxDuration, value)
	}
	return nil
}

// ValidateKeepAwake accepts an omitted mode from older clients.
func ValidateKeepAwake(mode string) error {
	switch mode {
	case "", KeepAwakeOff, KeepAwakeWorking, KeepAwakeAlways:
		return nil
	default:
		return ValidationError{Path: "daemon.keep_awake", Message: "must be off, working, or always"}
	}
}
