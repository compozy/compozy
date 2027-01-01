package settings

import (
	"reflect"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	sectionsDaemonKey        = "daemon"
	sectionsTerminalKey      = "terminal"
	sectionsDesktopKey       = "desktop"
	sectionsEditorCommandKey = "editor_command"
	sectionsTimezoneKey      = "timezone"

	generalAgentLimitPath             = "limits.max_concurrent_agents"
	generalSessionTimeoutPath         = "session.limits.timeout"
	generalReloadTimeoutProvidersPath = "daemon.reload_timeouts.providers"
	generalReloadTimeoutMCPPath       = "daemon.reload_timeouts.mcp"
)

func diffGeneralSettings(cfg *compozyconfig.Config, desired GeneralSettings) []string {
	var changed []string
	if desired.FollowUpMode != nil && cfg.Session.BusyInput.Normalize().DefaultMode != *desired.FollowUpMode {
		changed = append(changed, "session.busy_input.default_mode")
	}
	if cfg.Limits.MaxConcurrentAgents != desired.Limits.MaxConcurrentAgents {
		changed = append(changed, generalAgentLimitPath)
	}
	if cfg.Session.Limits.Timeout != desired.SessionTimeout {
		changed = append(changed, generalSessionTimeoutPath)
	}
	if desired.IdleReleaseAfter != nil && cfg.Session.Supervision.IdleReleaseAfter != *desired.IdleReleaseAfter {
		changed = append(changed, "session.supervision.idle_release_after")
	}
	if cfg.Permissions.Mode != desired.Permissions.Mode {
		changed = append(changed, "permissions.mode")
	}
	changed = append(changed, diffHTTPSettings(cfg.HTTP, desired.HTTP)...)
	changed = append(changed, diffBackgroundSettings(cfg, desired)...)
	if cfg.Daemon.Socket != desired.Daemon.Socket {
		changed = append(changed, "daemon.socket")
	}
	if cfg.Daemon.MemoryReportInterval != desired.Daemon.MemoryReportInterval {
		changed = append(changed, "daemon.memory_report_interval")
	}
	if cfg.Daemon.ReloadTimeouts.Providers != desired.Daemon.ReloadTimeouts.Providers {
		changed = append(changed, generalReloadTimeoutProvidersPath)
	}
	if cfg.Daemon.ReloadTimeouts.MCP != desired.Daemon.ReloadTimeouts.MCP {
		changed = append(changed, generalReloadTimeoutMCPPath)
	}
	if cfg.Redact.Enabled != desired.Redact.Enabled {
		changed = append(changed, "redact.enabled")
	}
	changed = append(changed, diffTerminalSettings(cfg.Terminal, desired.Terminal)...)
	if desired.Desktop != nil && cfg.Desktop.EditorCommand != desired.Desktop.EditorCommand {
		changed = append(changed, sectionsDesktopKey+"."+sectionsEditorCommandKey)
	}
	if desired.Timezone != nil && cfg.Defaults.Timezone != *desired.Timezone {
		changed = append(changed, sectionsDefaultsKey+"."+sectionsTimezoneKey)
	}
	if desired.NativeAppsEnabled != nil && *desired.NativeAppsEnabled != cfg.NativeApps.Enabled {
		changed = append(changed, "native_apps.enabled")
	}
	changed = append(changed, diffBrowserSettings(cfg.Browser, desired.Browser)...)
	changed = append(changed, diffVoiceSettings(cfg.Session.Voice, desired.Voice)...)
	return changed
}

func diffHTTPSettings(current, desired compozyconfig.HTTPConfig) []string {
	var changed []string
	if desired.Enabled != nil && current.TCPEnabled() != *desired.Enabled {
		changed = append(changed, "http.enabled")
	}
	if current.Host != desired.Host {
		changed = append(changed, "http.host")
	}
	if current.Port != desired.Port {
		changed = append(changed, "http.port")
	}
	return changed
}

func diffBackgroundSettings(cfg *compozyconfig.Config, desired GeneralSettings) []string {
	var changed []string
	if desired.Daemon.KeepAwake != "" && cfg.Daemon.KeepAwake != desired.Daemon.KeepAwake {
		changed = append(changed, "daemon.keep_awake")
	}
	if desired.Desktop != nil && desired.Desktop.CloseBehavior != "" &&
		cfg.Desktop.CloseBehavior != desired.Desktop.CloseBehavior {
		changed = append(changed, "desktop.close_behavior")
	}
	return changed
}

func diffTerminalSettings(current, desired compozyconfig.TerminalConfig) []string {
	if current == desired {
		return nil
	}
	paths := make([]string, 0, 15)
	currentFields := terminalSettingUpdates(current)
	desiredFields := terminalSettingUpdates(desired)
	for index, field := range desiredFields {
		if !reflect.DeepEqual(currentFields[index].value, field.value) {
			paths = append(paths, strings.Join(field.path, "."))
		}
	}
	return paths
}

func applyGeneralSettings(
	editor *compozyconfig.OverlayEditor,
	settings GeneralSettings,
	changed []string,
) error {
	if err := applyChangedGeneralSettings(editor, settings, changed); err != nil {
		return err
	}
	updates := []struct {
		path  []string
		value any
	}{
		{path: []string{"permissions", sectionsModeKey}, value: string(settings.Permissions.Mode)},
		{path: []string{sectionsHTTPKey, "host"}, value: settings.HTTP.Host},
		{path: []string{sectionsHTTPKey, "port"}, value: settings.HTTP.Port},
		{path: []string{sectionsDaemonKey, "socket"}, value: settings.Daemon.Socket},
		{
			path:  []string{sectionsDaemonKey, "memory_report_interval"},
			value: settings.Daemon.MemoryReportInterval.String(),
		},
		{path: []string{"redact", sectionsEnabledKey}, value: settings.Redact.Enabled},
	}
	updates = append(updates, terminalSettingUpdates(settings.Terminal)...)
	if settings.NativeAppsEnabled != nil && slices.Contains(changed, "native_apps.enabled") {
		if err := editor.SetValue(
			[]string{"native_apps", sectionsEnabledKey},
			*settings.NativeAppsEnabled,
		); err != nil {
			return err
		}
	}
	if settings.Browser != nil {
		updates = append(updates, browserSettingUpdates(*settings.Browser)...)
	}
	if settings.FollowUpMode != nil {
		if err := editor.SetValue(
			[]string{"session", "busy_input", "default_mode"},
			*settings.FollowUpMode,
		); err != nil {
			return err
		}
	}
	if settings.Desktop != nil {
		if err := editor.SetValue(
			[]string{sectionsDesktopKey, sectionsEditorCommandKey},
			settings.Desktop.EditorCommand,
		); err != nil {
			return err
		}
	}
	if settings.Timezone != nil {
		timezonePath := []string{sectionsDefaultsKey, sectionsTimezoneKey}
		if err := setOrDeleteValue(editor, timezonePath, *settings.Timezone); err != nil {
			return err
		}
	}
	if settings.Voice != nil {
		if err := applyVoiceSettings(editor, *settings.Voice); err != nil {
			return err
		}
	}
	if settings.IdleReleaseAfter != nil {
		if err := editor.SetValue(
			[]string{sectionsSessionKey, "supervision", "idle_release_after"},
			settings.IdleReleaseAfter.String(),
		); err != nil {
			return err
		}
	}
	return applyValueUpdates(editor, updates)
}

// applyChangedGeneralSettings writes the fields for which the presence of the key has a meaning: the
// agent limit applies only when the file sets it, and a deprecated key must not come back. A save
// that changes other fields leaves these keys as they are.
func applyChangedGeneralSettings(
	editor *compozyconfig.OverlayEditor,
	settings GeneralSettings,
	changed []string,
) error {
	if slices.Contains(changed, generalAgentLimitPath) {
		path := strings.Split(generalAgentLimitPath, ".")
		limit := settings.Limits.MaxConcurrentAgents
		if limit == 0 {
			if err := editor.DeleteKeyPruningEmptyTable(path); err != nil {
				return err
			}
		} else if err := editor.SetValue(path, limit); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		path  string
		value time.Duration
	}{
		{path: generalSessionTimeoutPath, value: settings.SessionTimeout},
		{path: generalReloadTimeoutProvidersPath, value: settings.Daemon.ReloadTimeouts.Providers},
		{path: generalReloadTimeoutMCPPath, value: settings.Daemon.ReloadTimeouts.MCP},
	} {
		if !slices.Contains(changed, field.path) {
			continue
		}
		if err := editor.SetValue(strings.Split(field.path, "."), field.value.String()); err != nil {
			return err
		}
	}
	// Omitted fields from older clients must leave the existing preferences intact.
	if settings.HTTP.Enabled != nil && slices.Contains(changed, "http.enabled") {
		if err := editor.SetValue([]string{sectionsHTTPKey, sectionsEnabledKey}, *settings.HTTP.Enabled); err != nil {
			return err
		}
	}
	if slices.Contains(changed, "daemon.keep_awake") {
		if err := editor.SetValue([]string{sectionsDaemonKey, "keep_awake"}, settings.Daemon.KeepAwake); err != nil {
			return err
		}
	}
	if settings.Desktop != nil && slices.Contains(changed, "desktop.close_behavior") {
		return editor.SetValue([]string{sectionsDesktopKey, "close_behavior"}, settings.Desktop.CloseBehavior)
	}
	return nil
}

func terminalSettingUpdates(settings compozyconfig.TerminalConfig) []struct {
	path  []string
	value any
} {
	return []struct {
		path  []string
		value any
	}{
		{path: []string{sectionsTerminalKey, "default_shell"}, value: settings.DefaultShell},
		{path: []string{sectionsTerminalKey, "shell_integration"}, value: settings.ShellIntegration},
		{path: []string{sectionsTerminalKey, "scrollback_bytes"}, value: settings.ScrollbackBytes},
		{path: []string{sectionsTerminalKey, "detached_ttl"}, value: settings.DetachedTTL.String()},
		{path: []string{sectionsTerminalKey, "exit_retention"}, value: settings.ExitRetention.String()},
		{path: []string{sectionsTerminalKey, "agent_idle_ttl"}, value: settings.AgentIdleTTL.String()},
		{path: []string{sectionsTerminalKey, "recording"}, value: settings.Recording},
		{path: []string{sectionsTerminalKey, "recording_retention_days"}, value: settings.RecordingRetentionDays},
		{path: []string{sectionsTerminalKey, "max_per_workspace"}, value: settings.MaxPerWorkspace},
		{path: []string{sectionsTerminalKey, "max_per_daemon"}, value: settings.MaxPerDaemon},
		{path: []string{sectionsTerminalKey, "max_subscribers"}, value: settings.MaxSubscribers},
		{
			path:  []string{sectionsTerminalKey, shellAppearanceKey, "cursor_style"},
			value: settings.Appearance.CursorStyle,
		},
		{
			path:  []string{sectionsTerminalKey, shellAppearanceKey, "cursor_blink"},
			value: settings.Appearance.CursorBlink,
		},
		{
			path:  []string{sectionsTerminalKey, shellAppearanceKey, "scrollback_lines"},
			value: settings.Appearance.ScrollbackLines,
		},
		{
			path:  []string{sectionsTerminalKey, shellAppearanceKey, "minimum_contrast_ratio"},
			value: settings.Appearance.MinimumContrastRatio,
		},
	}
}

func normalizeDaemonReloadTimeouts(
	value compozyconfig.DaemonReloadTimeoutsConfig,
) compozyconfig.DaemonReloadTimeoutsConfig {
	defaults := compozyconfig.DefaultDaemonReloadTimeoutsConfig()
	if value.Providers == 0 {
		value.Providers = defaults.Providers
	}
	if value.MCP == 0 {
		value.MCP = defaults.MCP
	}
	return value
}

func diffBrowserSettings(current compozyconfig.BrowserConfig, desired *compozyconfig.BrowserConfig) []string {
	if desired == nil {
		return nil
	}
	var changed []string
	before := browserSettingUpdates(current)
	for i, field := range browserSettingUpdates(*desired) {
		if before[i].value != field.value {
			changed = append(changed, strings.Join(field.path, "."))
		}
	}
	return changed
}

// Only the editable browser fields can enter the general settings overlay.
func browserSettingUpdates(b compozyconfig.BrowserConfig) []struct {
	path  []string
	value any
} {
	const root = "browser"
	path := func(key string) []string { return []string{root, key} }
	remote := func(key string) []string { return []string{root, "remote", key} }
	return []struct {
		path  []string
		value any
	}{
		{path: path("default_runtime"), value: b.DefaultRuntime},
		{path: path("idle_tab_timeout"), value: b.IdleTabTimeout.String()},
		{path: path("finished_tab_timeout"), value: b.FinishedTabTimeout.String()},
		{path: path("human_control_timeout"), value: b.HumanControlTimeout.String()},
		{path: path("link_target"), value: b.LinkTarget},
		{path: path("terminal_open"), value: b.TerminalOpen},
		{path: path("search_engine"), value: b.SearchEngine},
		{path: path("custom_search_url"), value: b.CustomSearchURL},
		{path: path("default_viewport"), value: b.DefaultViewport},
		{path: path("default_zoom"), value: b.DefaultZoom},
		{path: path("default_appearance"), value: b.DefaultAppearance},
		{path: path("journal_retention_days"), value: b.JournalRetentionDays},
		{path: path("cookie_import_enabled"), value: b.CookieImportEnabled},
		{path: remote(sectionsEnabledKey), value: b.Remote.Enabled},
		{path: remote("max_fps"), value: b.Remote.MaxFPS},
		{path: remote("max_quality"), value: b.Remote.MaxQuality},
		{path: remote("max_width"), value: b.Remote.MaxWidth},
	}
}
