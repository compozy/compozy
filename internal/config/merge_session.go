package config

import (
	"log/slog"
	"strings"
	"time"
)

func (o sessionOverlay) Apply(dst *SessionConfig) {
	if o.ComponentCatalog != nil {
		dst.ComponentCatalog = *o.ComponentCatalog
	}
	o.Restart.Apply(&dst.Restart)
	if o.ProviderFallback.OnLimit != nil {
		dst.ProviderFallback.OnLimit = *o.ProviderFallback.OnLimit
	}
	if o.ProviderFallback.MinWait != nil {
		dst.ProviderFallback.MinWait = *o.ProviderFallback.MinWait
	}
	o.AuthRecovery.Apply(&dst.AuthRecovery)
	if o.Stop.CooperativeGrace != nil {
		dst.Stop.CooperativeGrace = *o.Stop.CooperativeGrace
	}
	o.Limits.Apply(&dst.Limits)
	o.Supervision.Apply(&dst.Supervision)
	o.BusyInput.Apply(&dst.BusyInput)
	o.Messaging.Apply(&dst.Messaging)
	o.Attachments.Apply(&dst.Attachments)
	o.Derive.Apply(&dst.Derive)
	o.Spawn.Apply(&dst.Spawn)
	o.Move.apply(&dst.Move)
	o.Checkpoints.apply(&dst.Checkpoints)
	o.Voice.Apply(&dst.Voice)
}

func (o sessionLimitsOverlay) Apply(dst *SessionLimitsConfig) {
	applyInertKey(&dst.Timeout, o.Timeout, 0, sessionTimeoutKey)
}

func (o sessionSupervisionOverlay) Apply(dst *SessionSupervisionConfig) {
	if o.ActivityHeartbeatInterval != nil {
		dst.ActivityHeartbeatInterval = *o.ActivityHeartbeatInterval
	}
	if o.ProgressNotifyInterval != nil {
		dst.ProgressNotifyInterval = *o.ProgressNotifyInterval
	}
	if o.PromptDeadline != nil {
		dst.PromptDeadline = *o.PromptDeadline
	}
	applySupervisionCompatibility(o, dst)
	if o.QuietAfter != nil {
		dst.QuietAfter = *o.QuietAfter
	}
	if o.StopGrace != nil {
		dst.StopGrace = *o.StopGrace
	}
	if o.IdleReleaseAfter != nil {
		dst.IdleReleaseAfter = *o.IdleReleaseAfter
	}
	if o.TimeoutCancelGrace != nil {
		dst.TimeoutCancelGrace = *o.TimeoutCancelGrace
	}
}

// Apply preserves explicit zero timeouts while leaving omitted busy-input settings intact.
func (o sessionBusyInputOverlay) Apply(dst *SessionBusyInputConfig) {
	if o.SteerBoundaryTimeout != nil {
		dst.SteerBoundaryTimeout = *o.SteerBoundaryTimeout
	}
	if o.DefaultMode != nil {
		dst.DefaultMode = *o.DefaultMode
		// Keep the released value for saved configurations.
		if strings.TrimSpace(dst.DefaultMode) == "interrupt" {
			slog.Warn("session.busy_input.default_mode=interrupt is deprecated; use steer or queue")
		}
	}
	if o.QueueCap != nil {
		dst.QueueCap = *o.QueueCap
	}
	if o.MaxTextBytes != nil {
		dst.MaxTextBytes = *o.MaxTextBytes
	}
}

type sessionProviderFallbackOverlay struct {
	OnLimit *bool          `toml:"on_limit"`
	MinWait *time.Duration `toml:"min_wait"`
}
