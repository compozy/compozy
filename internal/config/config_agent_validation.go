package config

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// DefaultSoulConfig returns the built-in Agent Soul resolver limits.
func DefaultSoulConfig() SoulConfig {
	return SoulConfig{
		Enabled:                true,
		MaxBodyBytes:           32768,
		ContextProjectionBytes: 2048,
	}
}

// DefaultHeartbeatConfig returns built-in Agent Heartbeat wake-policy limits.
func DefaultHeartbeatConfig() HeartbeatConfig {
	return HeartbeatConfig{
		Sources:                      DefaultHeartbeatSourcesConfig(),
		MaxInterval:                  24 * time.Hour,
		MaxConcurrentTriage:          2,
		QuietBackoffCap:              4 * time.Hour,
		FatigueLimit:                 10,
		Enabled:                      true,
		MaxBodyBytes:                 32768,
		ContextProjectionBytes:       4096,
		MinInterval:                  5 * time.Minute,
		DefaultInterval:              30 * time.Minute,
		WakeCooldown:                 time.Minute,
		MaxWakesPerCycle:             25,
		ActiveSessionOnly:            true,
		AllowActiveHoursPreferences:  true,
		WakeEventRetention:           168 * time.Hour,
		SessionHealthStaleAfter:      2 * time.Minute,
		SessionHealthHookMinInterval: time.Minute,
	}
}

// Validate ensures authored agent context settings are internally consistent.
func (c AgentsConfig) Validate() error {
	if err := c.AlwaysOn.validateCheckInTools(); err != nil {
		return err
	}
	if err := c.AlwaysOn.Move.Validate(); err != nil {
		return err
	}
	if err := c.AlwaysOn.validateMonthlyLimits(); err != nil {
		return err
	}
	if c.AlwaysOn.HoldTimeout < time.Millisecond {
		return errors.New("agents.always_on.hold_timeout must be at least 1ms")
	}
	if c.AlwaysOn.ApprovalTimeout < time.Minute || c.AlwaysOn.ApprovalTimeout > 72*time.Hour {
		return fmt.Errorf("agents.always_on.approval_timeout must be between 1m and 72h")
	}
	if c.AlwaysOn.MaxProposals < 1 || c.AlwaysOn.MaxProposals > 20 || c.AlwaysOn.TriageTimeout <= 0 {
		return fmt.Errorf("agents.always_on requires positive triage limits and max_proposals between 1 and 20")
	}
	if !(c.AlwaysOn.RotationThreshold > 0 && c.AlwaysOn.RotationThreshold <= 1) {
		return fmt.Errorf("agents.always_on.rotation_threshold must be greater than zero and at most one")
	}
	if c.AlwaysOn.UnattendedTurnLimit < 0 {
		return fmt.Errorf("agents.always_on.unattended_turn_limit must be nonnegative")
	}
	if err := c.AlwaysOn.validateTeamAndCallLimits(); err != nil {
		return err
	}
	if err := c.Soul.Validate(); err != nil {
		return err
	}
	if err := validateAgentOverrides(c.Overrides); err != nil {
		return err
	}
	return c.Heartbeat.Validate()
}

func (c AlwaysOnConfig) validateTeamAndCallLimits() error {
	if n := c.NoticesPerDay; n < 0 || n > 50 {
		return errors.New("agents.always_on.notices_per_day must be between 0 and 50")
	}
	if n := c.Swarm.MaxLiveMembers; n < 1 || n > 16 {
		return errors.New("agents.always_on.swarm.max_live_members must be between 1 and 16")
	}
	if n := c.RepeatLimit; n != 0 && (n < 2 || n > 20) {
		return fmt.Errorf("agents.always_on.repeat_limit must be 0 or between 2 and 20")
	}
	if c.MaxActiveInstances <= 0 {
		return fmt.Errorf("agents.always_on.max_active_instances must be positive")
	}
	return nil
}

func (c AlwaysOnConfig) validateMonthlyLimits() error {
	if c.MonthlyTokenLimit < 0 {
		return errors.New("agents.always_on.monthly_token_limit must be nonnegative")
	}
	if usd := c.MonthlyUSDLimit; usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		return errors.New("agents.always_on.monthly_usd_limit must be finite and nonnegative")
	}
	return nil
}

// Validate ensures SOUL.md limits are internally consistent.
func (c SoulConfig) Validate() error {
	switch {
	case c.MaxBodyBytes <= 0:
		return fmt.Errorf("agents.soul.max_body_bytes must be positive: %d", c.MaxBodyBytes)
	case c.ContextProjectionBytes <= 0:
		return fmt.Errorf(
			"agents.soul.context_projection_bytes must be positive: %d",
			c.ContextProjectionBytes,
		)
	case c.ContextProjectionBytes > c.MaxBodyBytes:
		return fmt.Errorf(
			"agents.soul.context_projection_bytes must be <= agents.soul.max_body_bytes: %d > %d",
			c.ContextProjectionBytes,
			c.MaxBodyBytes,
		)
	case c.ContextProjectionBytes < minSoulContextProjectionBytes:
		if !c.Enabled {
			return nil
		}
		return fmt.Errorf(
			"agents.soul.context_projection_bytes must be >= %d bytes: %d",
			minSoulContextProjectionBytes,
			c.ContextProjectionBytes,
		)
	default:
		return nil
	}
}

// Validate ensures HEARTBEAT.md limits and timing bounds are internally consistent.
func (c HeartbeatConfig) Validate() error {
	if err := c.Sources.Validate(); err != nil {
		return err
	}
	if err := validateHeartbeatTriageSettings(c.TriageProvider, c.TriageModels); err != nil {
		return err
	}
	if c.MaxConcurrentTriage < 1 {
		return fmt.Errorf("agents.heartbeat.max_concurrent_triage must be positive")
	}
	if c.MaxInterval < c.QuietBackoffCap {
		return fmt.Errorf("agents.heartbeat.max_interval must be at least quiet_backoff_cap")
	}
	if c.QuietBackoffCap <= 0 {
		return fmt.Errorf("agents.heartbeat.quiet_backoff_cap must be positive")
	}
	if c.FatigueLimit < 1 {
		return fmt.Errorf("agents.heartbeat.fatigue_limit must be positive")
	}
	const (
		maxHeartbeatBodyBytes = int64(1 << 20)
		minWakeEventRetention = time.Hour
	)
	switch {
	case c.MaxBodyBytes <= 0:
		return fmt.Errorf("agents.heartbeat.max_body_bytes must be positive: %d", c.MaxBodyBytes)
	case c.MaxBodyBytes > maxHeartbeatBodyBytes:
		return fmt.Errorf(
			"agents.heartbeat.max_body_bytes must be <= %d: %d",
			maxHeartbeatBodyBytes,
			c.MaxBodyBytes,
		)
	case c.ContextProjectionBytes <= 0:
		return fmt.Errorf(
			"agents.heartbeat.context_projection_bytes must be positive: %d",
			c.ContextProjectionBytes,
		)
	case c.ContextProjectionBytes > c.MaxBodyBytes:
		return fmt.Errorf(
			"agents.heartbeat.context_projection_bytes must be <= agents.heartbeat.max_body_bytes: %d > %d",
			c.ContextProjectionBytes,
			c.MaxBodyBytes,
		)
	case c.MinInterval <= 0:
		return fmt.Errorf("agents.heartbeat.min_interval must be positive: %s", c.MinInterval)
	case c.DefaultInterval <= 0:
		return fmt.Errorf("agents.heartbeat.default_interval must be positive: %s", c.DefaultInterval)
	case c.MinInterval > c.DefaultInterval:
		return fmt.Errorf(
			"agents.heartbeat.min_interval must be <= agents.heartbeat.default_interval: %s > %s",
			c.MinInterval,
			c.DefaultInterval,
		)
	case c.WakeCooldown <= 0:
		return fmt.Errorf("agents.heartbeat.wake_cooldown must be positive: %s", c.WakeCooldown)
	case c.MaxWakesPerCycle <= 0:
		return fmt.Errorf("agents.heartbeat.max_wakes_per_cycle must be positive: %d", c.MaxWakesPerCycle)
	case c.WakeEventRetention < minWakeEventRetention:
		return fmt.Errorf(
			"agents.heartbeat.wake_event_retention must be >= %s: %s",
			minWakeEventRetention,
			c.WakeEventRetention,
		)
	case c.SessionHealthStaleAfter <= 0:
		return fmt.Errorf(
			"agents.heartbeat.session_health_stale_after must be positive: %s",
			c.SessionHealthStaleAfter,
		)
	case c.SessionHealthHookMinInterval <= 0:
		return fmt.Errorf(
			"agents.heartbeat.session_health_hook_min_interval must be positive: %s",
			c.SessionHealthHookMinInterval,
		)
	default:
		return nil
	}
}

// Validate rejects a negative limit. Zero means no limit.
func (c LimitsConfig) Validate() error {
	if c.MaxConcurrentAgents < 0 {
		return fmt.Errorf("limits.max_concurrent_agents must be zero or positive: %d", c.MaxConcurrentAgents)
	}
	return nil
}

// Validate ensures session-scoped controls are internally consistent.
func (c SessionConfig) Validate() error {
	if err := c.Restart.Validate(); err != nil {
		return err
	}
	if wait := c.ProviderFallback.MinWait; wait < time.Minute || wait > 24*time.Hour {
		return fmt.Errorf("session.provider_fallback.min_wait must be between 1m and 24h: %s", wait)
	}
	if err := c.AuthRecovery.Validate(); err != nil {
		return err
	}
	if err := c.Stop.Validate(); err != nil {
		return err
	}
	if err := c.Limits.Validate(); err != nil {
		return err
	}
	if err := c.Supervision.Validate(); err != nil {
		return err
	}
	if err := c.BusyInput.Validate(); err != nil {
		return err
	}
	if err := c.Messaging.Validate(); err != nil {
		return err
	}
	if err := c.Derive.Validate(); err != nil {
		return err
	}
	if err := c.Spawn.Validate(); err != nil {
		return err
	}
	if err := c.Attachments.Validate(); err != nil {
		return err
	}
	if err := c.Checkpoints.Validate(); err != nil {
		return err
	}
	if err := c.Move.Validate(); err != nil {
		return err
	}

	return c.Voice.Validate()
}

// Validate keeps the deprecated session.limits.timeout value well formed.
func (c SessionLimitsConfig) Validate() error {
	if c.Timeout < 0 {
		return fmt.Errorf("session.limits.timeout must be zero or positive: %s", c.Timeout)
	}
	return nil
}

// DefaultSessionSupervisionConfig returns the default runtime activity supervision settings.
func DefaultSessionSupervisionConfig() SessionSupervisionConfig {
	return SessionSupervisionConfig{
		ActivityHeartbeatInterval: 30 * time.Second,
		ProgressNotifyInterval:    10 * time.Minute,
		PromptDeadline:            0,
		QuietAfter:                30 * time.Minute,
		StopGrace:                 10 * time.Minute,
		IdleReleaseAfter:          30 * time.Minute,
		TimeoutCancelGrace:        30 * time.Second,
	}
}

// DefaultSessionBusyInputConfig returns the default busy-input behavior.
func DefaultSessionBusyInputConfig() SessionBusyInputConfig {
	return SessionBusyInputConfig{
		DefaultMode:          "steer",
		SteerBoundaryTimeout: 45 * time.Second,
		QueueCap:             10,
		MaxTextBytes:         64 << 10,
	}
}

// Normalize returns a config copy with implicit defaults applied.
func (c SessionBusyInputConfig) Normalize() SessionBusyInputConfig {
	normalized := c
	if strings.TrimSpace(normalized.DefaultMode) == "" {
		normalized.DefaultMode = DefaultSessionBusyInputConfig().DefaultMode
	} else {
		normalized.DefaultMode = strings.TrimSpace(normalized.DefaultMode)
	}
	if normalized.QueueCap == 0 {
		normalized.QueueCap = DefaultSessionBusyInputConfig().QueueCap
	}
	if normalized.MaxTextBytes == 0 {
		normalized.MaxTextBytes = DefaultSessionBusyInputConfig().MaxTextBytes
	}
	return normalized
}

// Validate ensures busy-input controls are internally consistent.
func (c SessionBusyInputConfig) Validate() error {
	normalized := c.Normalize()
	if normalized.SteerBoundaryTimeout < 0 {
		return errors.New("session.busy_input.steer_boundary_timeout must be zero or positive")
	}

	switch strings.TrimSpace(normalized.DefaultMode) {
	case "queue", "interrupt", "steer":
	case "":
		return errors.New("session.busy_input.default_mode is required")
	default:
		return fmt.Errorf(
			"session.busy_input.default_mode must be queue, interrupt, or steer: %q",
			normalized.DefaultMode,
		)
	}
	if normalized.QueueCap < minSessionBusyInputQueueCap || normalized.QueueCap > maxSessionBusyInputQueueCap {
		return fmt.Errorf(
			"session.busy_input.queue_cap must be between %d and %d: %d",
			minSessionBusyInputQueueCap,
			maxSessionBusyInputQueueCap,
			normalized.QueueCap,
		)
	}
	if normalized.MaxTextBytes < minSessionBusyInputTextBytes ||
		normalized.MaxTextBytes > maxSessionBusyInputTextBytes {
		return fmt.Errorf(
			"session.busy_input.max_text_bytes must be between %d and %d: %d",
			minSessionBusyInputTextBytes,
			maxSessionBusyInputTextBytes,
			normalized.MaxTextBytes,
		)
	}
	return nil
}

// Validate ensures session supervision settings are internally consistent.
func (c SessionSupervisionConfig) Validate() error {
	if err := c.validateQuietCompatibility(); err != nil {
		return err
	}
	switch {
	case c.ActivityHeartbeatInterval <= 0:
		return fmt.Errorf(
			"session.supervision.activity_heartbeat_interval must be positive: %s",
			c.ActivityHeartbeatInterval,
		)
	case c.ProgressNotifyInterval < 0:
		return fmt.Errorf(
			"session.supervision.progress_notify_interval "+
				"must be zero or positive: %s",
			c.ProgressNotifyInterval,
		)
	case c.PromptDeadline < 0:
		return fmt.Errorf(
			"session.supervision.prompt_deadline must be zero or positive: %s",
			c.PromptDeadline,
		)
	case c.QuietAfter < 0:
		return fmt.Errorf(
			"session.supervision.quiet_after "+
				"must be zero or positive: %s",
			c.QuietAfter,
		)
	case c.StopGrace < 0:
		return fmt.Errorf("session.supervision.stop_grace must be zero or positive: %s", c.StopGrace)
	case c.IdleReleaseAfter < 0:
		return fmt.Errorf(
			"session.supervision.idle_release_after must be zero or positive: %s",
			c.IdleReleaseAfter,
		)
	case c.TimeoutCancelGrace <= 0:
		return fmt.Errorf("session.supervision.timeout_cancel_grace must be positive: %s", c.TimeoutCancelGrace)
	default:
		return nil
	}
}

// Validate ensures the permission mode is supported.
func (c PermissionsConfig) Validate() error {
	return c.Mode.Validate("permissions.mode")
}

// Validate ensures the permission mode is supported.
func (m PermissionMode) Validate(path string) error {
	switch m {
	case PermissionModeDenyAll,
		PermissionModeApproveReads,
		PermissionModeApproveEdits,
		PermissionModeAuto,
		PermissionModeApproveAll:
		return nil
	default:
		return fmt.Errorf(
			"%s must be one of %q, %q, %q, %q, %q: %q",
			path,
			PermissionModeDenyAll,
			PermissionModeApproveReads,
			PermissionModeApproveEdits,
			PermissionModeAuto,
			PermissionModeApproveAll,
			m,
		)
	}
}

// Validate ensures observability settings are sensible.
func (c ObservabilityConfig) Validate() error {
	if c.RetentionDays < 0 {
		return fmt.Errorf("observability.retention_days must be zero or positive: %d", c.RetentionDays)
	}
	if c.MaxGlobalBytes <= 0 {
		return fmt.Errorf("observability.max_global_bytes must be positive: %d", c.MaxGlobalBytes)
	}
	if c.AgentProbeTimeout < 0 {
		return fmt.Errorf("observability.agent_probe_timeout must be zero or positive: %s", c.AgentProbeTimeout)
	}

	if err := c.Slow.validate(); err != nil {
		return err
	}
	return c.Transcripts.Validate()
}

// AgentProbeTimeoutOrDefault returns the configured agent probe timeout or the default.
func (c ObservabilityConfig) AgentProbeTimeoutOrDefault() time.Duration {
	if c.AgentProbeTimeout <= 0 {
		return DefaultObservabilityAgentProbeTimeout
	}
	return c.AgentProbeTimeout
}

// Validate ensures transcript retention settings are sensible.
func (c ObservabilityTranscriptConfig) Validate() error {
	if c.SegmentBytes <= 0 {
		return fmt.Errorf("observability.transcripts.segment_bytes must be positive: %d", c.SegmentBytes)
	}
	if c.MaxBytesPerSession <= 0 {
		return fmt.Errorf("observability.transcripts.max_bytes_per_session must be positive: %d", c.MaxBytesPerSession)
	}

	return nil
}

func validateHeartbeatTriageSettings(provider string, models map[string]string) error {
	if provider != "" && provider != strings.TrimSpace(provider) {
		return fmt.Errorf("agents.heartbeat.triage_provider must not have leading or trailing whitespace")
	}
	return validateTriageModelNames(models)
}

func validateTriageModelNames(models map[string]string) error {
	for provider, model := range models {
		if strings.TrimSpace(provider) == "" || provider != strings.TrimSpace(provider) ||
			strings.TrimSpace(model) == "" ||
			model != strings.TrimSpace(model) {
			return fmt.Errorf("agents.heartbeat.triage_models requires nonempty trimmed provider and model names")
		}
	}
	return nil
}

func (c AlwaysOnConfig) validateCheckInTools() error {
	if c.AutoAcceptPerDay < 0 || c.AutoAcceptPerDay > 200 {
		return fmt.Errorf("agents.always_on.auto_accept_per_day must be between 0 and 200")
	}
	if c.CheckInTools != checkInToolsEnabled && c.CheckInTools != "disabled" {
		return fmt.Errorf("agents.always_on.check_in_tools must be enabled or disabled")
	}
	if c.CheckInMaxToolCalls < 1 || c.CheckInMaxToolCalls > 100 ||
		c.CheckInMaxWriteCalls < 0 ||
		c.CheckInMaxWriteCalls > 50 {
		return fmt.Errorf("agents.always_on check-in tool caps out of range")
	}
	if c.CheckInAuditRetention < 24*time.Hour || c.CheckInAuditRetention > 8760*time.Hour {
		return fmt.Errorf("agents.always_on.check_in_audit_retention must be between 24h and 8760h")
	}
	return nil
}
