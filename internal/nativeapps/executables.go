package nativeapps

import (
	"regexp"
	"strings"
)

const windowsPlatform = "windows"

func (s *Service) supported() bool {
	return s.platform == macPlatform || s.platform == windowsPlatform
}

// The desktop derives this ID from the executable, never from the shortcut name.
// The digest binds the grant to the installation without exposing a local path.
var executableID = regexp.MustCompile(`^([a-z]+):([a-z0-9_+.-]{1,128}):[a-f0-9]{64}$`)

func (s *Service) refusal(id string) string {
	if s.platform == macPlatform {
		return Refusal(id)
	}
	parts := executableID.FindStringSubmatch(id)
	if !s.supported() || parts == nil || parts[1] != s.platform {
		return "invalid_app"
	}
	name := parts[2]
	for _, rule := range []struct{ reason, names string }{
		{"compozy", "compozy"},
		{"system_settings", "systemsettings control mmc regedit taskmgr msconfig secpol rundll32 " +
			"credentialui consent logonui winlogon securityhealth explorer windowssecurity"},
		{"terminal", "cmd powershell pwsh wt windowsterminal openconsole conhost mintty wsl " +
			"bash git-bash putty ssh wezterm alacritty hyper tabby warp ghostty kitty cmder conemu cygwin tterm"},
		{"browser", "chrome chromium firefox msedge iexplore brave opera vivaldi safari arc browser waterfox " +
			"librewolf tor-browser zen-browser duckduckgo yandex palemoon floorp comet"},
		{"password_manager", "1password onepassword bitwarden dashlane keepass lastpass enpass keeper protonpass " +
			"nordpass roboform passwordsafe pwsafe"},
		{"invalid_app", "applicationframehost runtimebroker shellexperiencehost dllhost svchost " +
			"wscript cscript mshta python node java ruby perl electron update launcher msiexec dotnet " +
			"script host appinstaller msedgewebview webview code devenv"},
	} {
		for prefix := range strings.FieldsSeq(rule.names) {
			if strings.HasPrefix(name, prefix) {
				return rule.reason
			}
		}
	}
	return ""
}
