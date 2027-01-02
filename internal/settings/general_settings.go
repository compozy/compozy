package settings

import (
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// GeneralSettings groups the editable general section config.
type GeneralSettings struct {
	FollowUpMode   *string
	Limits         compozyconfig.LimitsConfig
	Permissions    compozyconfig.PermissionsConfig
	SessionTimeout time.Duration
	// IdleReleaseAfter is nil when an update leaves the current value unchanged.
	IdleReleaseAfter *time.Duration
	HTTP             compozyconfig.HTTPConfig
	Daemon           compozyconfig.DaemonConfig
	Redact           compozyconfig.RedactConfig
	Terminal         compozyconfig.TerminalConfig
	// PreserveTerminalAppearance keeps the current rendering preferences on older clients.
	PreserveTerminalAppearance bool
	// PreserveTerminalAgentIdleTTL keeps the current value for clients that predate the key.
	PreserveTerminalAgentIdleTTL bool
	PreserveIdleTabTimeout       bool
	PreserveFinishedTabTimeout   bool
	PreserveHumanControlTimeout  bool
	ProviderFallbackOnLimit      *bool
	ProviderFallbackMinWait      *time.Duration
	NativeAppsOperatorQuiet      *time.Duration
	NativeAppsActionTimeout      *time.Duration
	NativeAppsEnabled            *bool
	Browser                      *compozyconfig.BrowserConfig
	// Desktop is nil when an update leaves the current [desktop] values unchanged.
	Desktop *compozyconfig.DesktopConfig
	// Timezone is defaults.timezone; nil leaves it unchanged and "" removes it.
	Timezone *string
	// Voice is [session.voice]; nil leaves it unchanged.
	Voice *compozyconfig.SessionVoiceConfig
}

func generalSettingsFromConfig(cfg *compozyconfig.Config) GeneralSettings {
	return GeneralSettings{
		FollowUpMode:            new(cfg.Session.BusyInput.Normalize().DefaultMode),
		Limits:                  cfg.Limits,
		Permissions:             cfg.Permissions,
		SessionTimeout:          cfg.Session.Limits.Timeout,
		IdleReleaseAfter:        new(cfg.Session.Supervision.IdleReleaseAfter),
		HTTP:                    cfg.HTTP,
		Daemon:                  cfg.Daemon,
		Redact:                  cfg.Redact,
		Terminal:                cfg.Terminal,
		ProviderFallbackOnLimit: new(cfg.Session.ProviderFallback.OnLimit),
		ProviderFallbackMinWait: new(cfg.Session.ProviderFallback.MinWait),
		NativeAppsOperatorQuiet: new(cfg.NativeApps.OperatorQuiet),
		NativeAppsActionTimeout: new(cfg.NativeApps.ActionTimeout),
		NativeAppsEnabled:       new(cfg.NativeApps.Enabled),
		Browser:                 new(cfg.Browser),
		Desktop:                 new(cfg.Desktop),
		Timezone:                new(cfg.Defaults.Timezone),
		Voice:                   new(cfg.Session.Voice),
	}
}
