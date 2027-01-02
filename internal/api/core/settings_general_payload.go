package core

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

type settingsGeneralUpdateConfigPayload struct {
	contract.SettingsGeneralConfigPayload
	Redact   *settingsGeneralUpdateRedactPayload `json:"redact"`
	Terminal *contract.SettingsTerminalPayload   `json:"terminal"`
	// IdleReleaseAfter shadows the embedded string so a supplied blank value is
	// rejected instead of being mistaken for an omitted field.
	IdleReleaseAfter *string `json:"idle_release_after"`
	// Desktop shadows the embedded block so `"desktop": {}` is rejected instead of clearing the
	// command; omit desktop to keep the current value, or send "" to clear it.
	Desktop *settingsGeneralUpdateDesktopPayload `json:"desktop"`
}

type settingsGeneralUpdateDesktopPayload struct {
	CloseBehavior string  `json:"close_behavior"`
	EditorCommand *string `json:"editor_command"`
}

type settingsGeneralUpdateRedactPayload struct {
	Enabled *bool `json:"enabled"`
}

func (p settingsGeneralUpdateConfigPayload) validatedPayload() (contract.SettingsGeneralConfigPayload, bool, error) {
	if p.Redact == nil {
		return contract.SettingsGeneralConfigPayload{}, false, NewSettingsValidationError(
			errors.New("general.config.redact is required"),
		)
	}
	if p.Redact.Enabled == nil {
		return contract.SettingsGeneralConfigPayload{}, false, NewSettingsValidationError(
			errors.New("general.config.redact.enabled is required"),
		)
	}
	p.SettingsGeneralConfigPayload.Redact.Enabled = *p.Redact.Enabled
	if p.IdleReleaseAfter != nil {
		if strings.TrimSpace(*p.IdleReleaseAfter) == "" {
			return contract.SettingsGeneralConfigPayload{}, false, NewSettingsValidationError(
				errors.New("general.config.idle_release_after must be a duration; omit it to keep the current value"),
			)
		}
		p.SettingsGeneralConfigPayload.IdleReleaseAfter = *p.IdleReleaseAfter
	}
	if p.Terminal != nil {
		p.SettingsGeneralConfigPayload.Terminal = *p.Terminal
	}
	p.SettingsGeneralConfigPayload.Desktop = nil
	if p.Desktop != nil {
		if p.Desktop.EditorCommand == nil {
			return contract.SettingsGeneralConfigPayload{}, false, NewSettingsValidationError(
				compozyconfig.ValidationError{
					Path:    "desktop.editor_command",
					Message: `is required; omit desktop to keep the current value or send "" to clear it`,
				},
			)
		}
		p.SettingsGeneralConfigPayload.Desktop = &contract.SettingsDesktopPayload{
			EditorCommand: *p.Desktop.EditorCommand, CloseBehavior: p.Desktop.CloseBehavior,
		}
	}
	return p.SettingsGeneralConfigPayload, p.Terminal != nil, nil
}

func generalSettingsFromPayload(
	payload contract.SettingsGeneralConfigPayload,
	terminalProvided bool,
) (settingspkg.GeneralSettings, error) {
	sessionTimeout, err := time.ParseDuration(strings.TrimSpace(payload.SessionTimeout))
	if err != nil {
		return settingspkg.GeneralSettings{}, NewSettingsValidationError(
			fmt.Errorf("general.config.session_timeout: %w", err),
		)
	}
	daemonConfig, err := daemonConfigFromPayload(payload.Daemon)
	if err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	value := settingspkg.GeneralSettings{
		ProviderFallbackOnLimit: payload.ProviderFallbackOnLimit,
		NativeAppsEnabled:       payload.NativeAppsEnabled,
		Limits:                  compozyconfig.LimitsConfig{MaxConcurrentAgents: payload.Limits.MaxConcurrentAgents},
		Permissions: compozyconfig.PermissionsConfig{
			Mode: compozyconfig.PermissionMode(payload.Permissions.Mode),
		},
		SessionTimeout: sessionTimeout,
		HTTP: compozyconfig.HTTPConfig{
			Enabled: payload.HTTP.Enabled, Host: strings.TrimSpace(payload.HTTP.Host), Port: payload.HTTP.Port,
		},
		Daemon: daemonConfig,
		Redact: compozyconfig.RedactConfig{Enabled: payload.Redact.Enabled},
	}
	if err := parseGeneralDurations(&payload, &value); err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	value.FollowUpMode, err = followUpModeFromPayload(payload.BusyInput)
	if err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	value.IdleReleaseAfter, err = idleReleaseAfterFromPayload(payload.IdleReleaseAfter)
	if err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	if terminalProvided {
		value.PreserveTerminalAppearance = payload.Terminal.Appearance == nil
		value.PreserveTerminalAgentIdleTTL = strings.TrimSpace(payload.Terminal.AgentIdleTTL) == ""
		value.Terminal, err = terminalSettingsFromPayload(payload.Terminal)
		if err != nil {
			return settingspkg.GeneralSettings{}, err
		}
	}
	if err := validateGeneralSettings(&value, terminalProvided); err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	value.Desktop, err = desktopSettingsFromPayload(payload.Desktop)
	if err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	if err := applyBrowserSettingsPayload(&value, payload.Browser); err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	value.Voice, err = voiceSettingsFromPayload(payload.Voice)
	if err != nil {
		return settingspkg.GeneralSettings{}, err
	}
	if payload.Timezone != nil {
		timezone := strings.TrimSpace(*payload.Timezone)
		if err := compozyconfig.ValidateTimezone("defaults.timezone", timezone); err != nil {
			return settingspkg.GeneralSettings{}, NewSettingsValidationError(err)
		}
		value.Timezone = &timezone
	}
	return value, nil
}

func validateGeneralSettings(value *settingspkg.GeneralSettings, terminalProvided bool) error {
	if err := value.Limits.Validate(); err != nil {
		return NewSettingsValidationError(err)
	}
	if err := value.Permissions.Validate(); err != nil {
		return NewSettingsValidationError(err)
	}
	if err := (compozyconfig.SessionLimitsConfig{Timeout: value.SessionTimeout}).Validate(); err != nil {
		return NewSettingsValidationError(err)
	}
	if err := value.HTTP.Validate(); err != nil {
		return NewSettingsValidationError(err)
	}
	if err := value.Daemon.Validate(); err != nil {
		return NewSettingsValidationError(err)
	}
	if terminalProvided {
		if err := value.Terminal.Validate(); err != nil {
			return NewSettingsValidationError(err)
		}
	}
	return nil
}

func parseGeneralDurations(payload *contract.SettingsGeneralConfigPayload, value *settingspkg.GeneralSettings) error {
	for _, field := range []struct {
		path string
		raw  *string
		dest **time.Duration
	}{
		{"session.provider_fallback.min_wait", payload.ProviderFallbackMinWait, &value.ProviderFallbackMinWait},
		{"native_apps.operator_quiet", payload.NativeAppsOperatorQuiet, &value.NativeAppsOperatorQuiet},
		{"native_apps.action_timeout", payload.NativeAppsActionTimeout, &value.NativeAppsActionTimeout},
	} {
		if field.raw == nil {
			continue
		}
		duration, err := time.ParseDuration(strings.TrimSpace(*field.raw))
		if err != nil {
			return NewSettingsValidationError(fmt.Errorf("%s: %w", field.path, err))
		}
		*field.dest = &duration
	}
	return nil
}

func terminalSettingsFromPayload(payload contract.SettingsTerminalPayload) (compozyconfig.TerminalConfig, error) {
	detachedTTL, err := time.ParseDuration(strings.TrimSpace(payload.DetachedTTL))
	if err != nil {
		return compozyconfig.TerminalConfig{}, NewSettingsValidationError(
			fmt.Errorf("general.config.terminal.detached_ttl: %w", err),
		)
	}
	exitRetention, err := time.ParseDuration(strings.TrimSpace(payload.ExitRetention))
	if err != nil {
		return compozyconfig.TerminalConfig{}, NewSettingsValidationError(
			fmt.Errorf("general.config.terminal.exit_retention: %w", err),
		)
	}
	agentIdleTTL := compozyconfig.DefaultTerminalAgentIdleTTL
	if raw := strings.TrimSpace(payload.AgentIdleTTL); raw != "" {
		agentIdleTTL, err = time.ParseDuration(raw)
		if err != nil {
			return compozyconfig.TerminalConfig{}, NewSettingsValidationError(
				fmt.Errorf("general.config.terminal.agent_idle_ttl: %w", err),
			)
		}
	}
	appearance := compozyconfig.DefaultTerminalConfig().Appearance
	if input := payload.Appearance; input != nil {
		appearance = compozyconfig.TerminalAppearanceConfig{
			CursorStyle: input.CursorStyle, CursorBlink: input.CursorBlink,
			ScrollbackLines: input.ScrollbackLines, MinimumContrastRatio: input.MinimumContrastRatio,
		}
	}
	return compozyconfig.TerminalConfig{
		Appearance:             appearance,
		DefaultShell:           strings.TrimSpace(payload.DefaultShell),
		ShellIntegration:       payload.ShellIntegration,
		ScrollbackBytes:        payload.ScrollbackBytes,
		DetachedTTL:            detachedTTL,
		ExitRetention:          exitRetention,
		AgentIdleTTL:           agentIdleTTL,
		Recording:              payload.Recording,
		RecordingRetentionDays: payload.RecordingRetentionDays,
		MaxPerWorkspace:        payload.MaxPerWorkspace,
		MaxPerDaemon:           payload.MaxPerDaemon,
		MaxSubscribers:         payload.MaxSubscribers,
	}, nil
}

// desktopSettingsFromPayload returns nil for an omitted block so the current value is kept.
func desktopSettingsFromPayload(payload *contract.SettingsDesktopPayload) (*compozyconfig.DesktopConfig, error) {
	if payload == nil {
		return nil, nil
	}
	desktop := compozyconfig.DesktopConfig{
		EditorCommand: strings.TrimSpace(payload.EditorCommand),
		CloseBehavior: payload.CloseBehavior,
	}
	if err := desktop.Validate(); err != nil {
		return nil, NewSettingsValidationError(err)
	}
	return &desktop, nil
}

func followUpModeFromPayload(payload *contract.SettingsBusyInputPayload) (*string, error) {
	if payload == nil {
		return nil, nil
	}
	busy := compozyconfig.DefaultSessionBusyInputConfig()
	busy.DefaultMode = strings.TrimSpace(payload.DefaultMode)
	if busy.DefaultMode == "" {
		return nil, NewSettingsValidationError(errors.New("general.config.busy_input.default_mode is required"))
	}
	if err := busy.Validate(); err != nil {
		return nil, NewSettingsValidationError(err)
	}
	return new(busy.DefaultMode), nil
}

func idleReleaseAfterFromPayload(raw string) (*time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	after, err := time.ParseDuration(trimmed)
	if err != nil {
		return nil, NewSettingsValidationError(fmt.Errorf("general.config.idle_release_after: %w", err))
	}
	if after < 0 {
		return nil, NewSettingsValidationError(
			fmt.Errorf("general.config.idle_release_after must be zero or positive: %s", after),
		)
	}
	return &after, nil
}

func applyBrowserSettingsPayload(value *settingspkg.GeneralSettings, p *contract.SettingsBrowserPayload) error {
	if p == nil {
		return nil
	}
	b, err := browserSettingsFromPayload(p)
	if err != nil {
		return err
	}
	value.Browser = b
	value.PreserveFinishedTabTimeout = p.FinishedTabTimeout == nil
	value.PreserveIdleTabTimeout = p.IdleTabTimeout == nil
	value.PreserveHumanControlTimeout = p.HumanControlTimeout == nil
	return nil
}

func browserSettingsFromPayload(p *contract.SettingsBrowserPayload) (*compozyconfig.BrowserConfig, error) {
	if p == nil {
		return nil, nil
	}
	b := compozyconfig.DefaultBrowserConfig()
	b.DefaultRuntime = p.DefaultRuntime
	b.LinkTarget = p.LinkTarget
	b.TerminalOpen = p.TerminalOpen
	b.SearchEngine = p.SearchEngine
	b.CustomSearchURL = p.CustomSearchURL
	b.DefaultViewport = p.DefaultViewport
	b.DefaultZoom = p.DefaultZoom
	b.DefaultAppearance = p.DefaultAppearance
	b.JournalRetentionDays = p.JournalRetentionDays
	b.CookieImportEnabled = p.CookieImportEnabled
	b.Remote = compozyconfig.BrowserRemoteConfig(p.Remote)
	for _, field := range []struct {
		name string
		raw  *string
		dst  *time.Duration
	}{
		{"finished_tab_timeout", p.FinishedTabTimeout, &b.FinishedTabTimeout},
		{"idle_tab_timeout", p.IdleTabTimeout, &b.IdleTabTimeout},
		{"human_control_timeout", p.HumanControlTimeout, &b.HumanControlTimeout},
	} {
		if field.raw == nil {
			continue
		}
		duration, err := time.ParseDuration(strings.TrimSpace(*field.raw))
		if err != nil {
			return nil, NewSettingsValidationError(fmt.Errorf("general.config.browser.%s: %w", field.name, err))
		}
		*field.dst = duration
	}
	if err := b.Validate(); err != nil {
		return nil, NewSettingsValidationError(err)
	}
	return &b, nil
}
