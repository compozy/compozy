package core

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

func settingsGeneralConfigPayload(value settingspkg.GeneralSettings) contract.SettingsGeneralConfigPayload {
	payload := contract.SettingsGeneralConfigPayload{
		ProviderFallbackOnLimit: value.ProviderFallbackOnLimit,
		NativeAppsEnabled:       value.NativeAppsEnabled,
		Limits:                  contract.SettingsLimitsPayload{MaxConcurrentAgents: value.Limits.MaxConcurrentAgents},
		Permissions: contract.SettingsPermissionsPayload{
			Mode: contract.SettingsPermissionMode(value.Permissions.Mode),
		},
		SessionTimeout: value.SessionTimeout.String(),
		HTTP: contract.SettingsHTTPPayload{
			Enabled: value.HTTP.Enabled,
			Host:    strings.TrimSpace(value.HTTP.Host),
			Port:    value.HTTP.Port,
		},
		Daemon: settingsDaemonPayload(value.Daemon),
		Redact: contract.SettingsRedactPayload{Enabled: value.Redact.Enabled},
		Terminal: contract.SettingsTerminalPayload{
			Appearance:             terminalAppearancePayload(value),
			DefaultShell:           value.Terminal.DefaultShell,
			ShellIntegration:       value.Terminal.ShellIntegration,
			ScrollbackBytes:        value.Terminal.ScrollbackBytes,
			DetachedTTL:            value.Terminal.DetachedTTL.String(),
			ExitRetention:          value.Terminal.ExitRetention.String(),
			AgentIdleTTL:           terminalAgentIdleTTLPayload(value),
			Recording:              value.Terminal.Recording,
			RecordingRetentionDays: value.Terminal.RecordingRetentionDays,
			MaxPerWorkspace:        value.Terminal.MaxPerWorkspace,
			MaxPerDaemon:           value.Terminal.MaxPerDaemon,
			MaxSubscribers:         value.Terminal.MaxSubscribers,
		},
	}
	if value.ProviderFallbackMinWait != nil {
		payload.ProviderFallbackMinWait = new(value.ProviderFallbackMinWait.String())
	}
	if value.NativeAppsOperatorQuiet != nil {
		payload.NativeAppsOperatorQuiet = new(value.NativeAppsOperatorQuiet.String())
	}
	if value.NativeAppsActionTimeout != nil {
		payload.NativeAppsActionTimeout = new(value.NativeAppsActionTimeout.String())
	}
	if value.IdleReleaseAfter != nil {
		payload.IdleReleaseAfter = value.IdleReleaseAfter.String()
	}
	if b := value.Browser; b != nil {
		payload.Browser = &contract.SettingsBrowserPayload{
			FinishedTabTimeout:   new(b.FinishedTabTimeout.String()),
			IdleTabTimeout:       new(b.IdleTabTimeout.String()),
			HumanControlTimeout:  new(b.HumanControlTimeout.String()),
			DefaultRuntime:       b.DefaultRuntime,
			LinkTarget:           b.LinkTarget,
			TerminalOpen:         b.TerminalOpen,
			SearchEngine:         b.SearchEngine,
			CustomSearchURL:      b.CustomSearchURL,
			DefaultViewport:      b.DefaultViewport,
			DefaultZoom:          b.DefaultZoom,
			DefaultAppearance:    b.DefaultAppearance,
			JournalRetentionDays: b.JournalRetentionDays,
			CookieImportEnabled:  b.CookieImportEnabled,
			Remote:               contract.SettingsBrowserRemotePayload(b.Remote),
		}
	}
	if value.Desktop != nil {
		payload.Desktop = &contract.SettingsDesktopPayload{
			EditorCommand: value.Desktop.EditorCommand,
			CloseBehavior: value.Desktop.CloseBehavior,
		}
	}
	payload.Timezone = value.Timezone
	if value.Voice != nil {
		payload.Voice = settingsVoicePayload(*value.Voice)
	}
	if value.FollowUpMode != nil {
		payload.BusyInput = &contract.SettingsBusyInputPayload{DefaultMode: *value.FollowUpMode}
	}
	return payload
}

// terminalAgentIdleTTLPayload keeps the shape of a request that did not carry the key.
func terminalAgentIdleTTLPayload(value settingspkg.GeneralSettings) string {
	if value.PreserveTerminalAgentIdleTTL {
		return ""
	}
	return value.Terminal.AgentIdleTTL.String()
}

func terminalAppearancePayload(value settingspkg.GeneralSettings) *contract.SettingsTerminalAppearancePayload {
	if value.PreserveTerminalAppearance || value.Terminal.Appearance.CursorStyle == "" {
		return nil
	}
	appearance := value.Terminal.Appearance
	return &contract.SettingsTerminalAppearancePayload{
		CursorStyle: appearance.CursorStyle, CursorBlink: appearance.CursorBlink,
		ScrollbackLines: appearance.ScrollbackLines, MinimumContrastRatio: appearance.MinimumContrastRatio,
	}
}
