package nativeapps

import (
	"context"
	"regexp"
	"strings"
)

const (
	refusalInvalidApp      = "invalid_app"
	refusalTerminal        = "terminal"
	refusalBrowser         = "browser"
	refusalSystemSettings  = "system_settings"
	refusalCompozy         = "compozy"
	refusalPasswordManager = "password_manager"
)

var bundleID = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)

// Match bundle identifiers independently of the localized name or installation directory.
func Refusal(id string) string {
	if len(id) > 255 || !bundleID.MatchString(id) {
		return refusalInvalidApp
	}
	lower := strings.ToLower(id)
	for _, rule := range []struct{ reason, ids string }{
		{refusalSystemSettings,
			"com.apple.systempreferences com.apple.systemsettings com.apple.securityagent " +
				"com.apple.loginwindow com.apple.authorizationhost " +
				"com.apple.security.keychain-circle-notification"},
		{refusalCompozy, "com.compozy.os com.compozy.desktop"},
		{refusalTerminal,
			"com.apple.scripteditor2 com.apple.automator com.apple.shortcuts " +
				"com.apple.terminal com.googlecode.iterm2 com.mitchellh.ghostty dev.warp.warp-stable " +
				"org.alacritty net.kovidgoyal.kitty com.github.wez.wezterm co.zeit.hyper org.tabby " +
				"org.contourterminal.contour"},
		{refusalBrowser,
			"com.apple.safari com.google.chrome org.mozilla.firefox com.microsoft.edgemac " +
				"com.brave.browser company.thebrowser.browser company.thebrowser.dia " +
				"com.kagi.kagimac com.kagi.orion ai.perplexity.comet " +
				"com.perplexity.comet com.operasoftware com.opera com.vivaldi.vivaldi " +
				"org.chromium.chromium com.duckduckgo.macos " +
				"app.zen-browser.zen net.waterfox.waterfox com.openai.atlas"},
		{refusalPasswordManager,
			"com.apple.passwords com.apple.keychainaccess com.1password com.agilebits " +
				"com.bitwarden.desktop com.dashlane com.lastpass com.apple.passwordsapp " +
				"org.keepassxc.keepassxc com.keepassium com.enpass"},
	} {
		for prefix := range strings.FieldsSeq(rule.ids) {
			if strings.HasPrefix(lower, prefix) {
				return rule.reason
			}
		}
	}
	return ""
}

func (s *Service) Grants(ctx context.Context, a Scope) ([]Grant, error) {
	if s == nil || s.store == nil || a.Remote || a.ProfileID == "" ||
		!a.Operator && (a.SessionID == "" || a.AgentName == "") ||
		a.Operator && (a.SessionID != "" || a.AgentName == "" && a.WorkspaceID != "") {
		return nil, Denied()
	}
	rows, err := s.store.NativeAppGrants(ctx, a, s.platform)
	if err != nil {
		return nil, Disabled("store_unavailable")
	}
	return rows, nil
}

func (s *Service) Change(ctx context.Context, a Scope, app App, remove bool) error {
	if s == nil || s.store == nil || !a.Operator || a.Remote || a.ProfileID == "" || a.AgentName == "" ||
		a.SessionID != "" {
		return Denied()
	}
	if !remove {
		if err := s.validateGrant(ctx, a, &app); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.ChangeNativeAppGrant(ctx, a, s.platform, app, remove); err != nil {
		return Disabled("store_unavailable")
	}
	s.stopLocked()
	return nil
}

func (s *Service) validateGrant(ctx context.Context, a Scope, app *App) error {
	if s.refusal(app.AppID) != "" || app.Access != "read" && app.Access != "control" {
		return Denied()
	}
	if !s.supported() {
		return Disabled(stateUnsupportedPlatform)
	}
	if !s.config().Enabled {
		return Disabled(stateOff)
	}
	app.DisplayName = app.AppID
	status := s.Status(ctx, a)
	if s.platform != macPlatform && status.State != stateReady && status.State != Active {
		return Disabled(status.State)
	}
	for _, installed := range status.Apps {
		if installed.AppID == app.AppID {
			if installed.Refusal != "" {
				return Denied()
			}
			if installed.DisplayName != "" {
				app.DisplayName = installed.DisplayName
			}
			return nil
		}
	}
	if s.platform != macPlatform {
		return Denied()
	}
	return nil
}
