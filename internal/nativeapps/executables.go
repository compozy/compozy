package nativeapps

import (
	"regexp"
	"strings"
)

const (
	windowsPlatform = "windows"
	linuxPlatform   = "linux"
)

func (s *Service) supported() bool {
	return s.platform == macPlatform || s.platform == windowsPlatform || s.platform == linuxPlatform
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
		return refusalInvalidApp
	}
	name := parts[2]
	// Prefixes such as "st" and "su" would also block unrelated apps.
	switch name {
	case "st", "xst", "xvt", "mlterm", "eterm", "zutty", "sh", "ash", "ksh", "csh", "tcsh":
		return refusalTerminal
	case "surf", "zen", "vimb", "nyxt", "dillo", "luakit", "lynx", "links", "links2", "elinks", "w3m":
		return refusalBrowser
	case "su", "sudo", "sudoedit", "doas", "gksu", "gksudo", "kdesu", "kdesudo", "lxqt-sudo", "runuser", "runas":
		return refusalSystemSettings
	}
	for _, rule := range []struct{ reason, names string }{
		{refusalCompozy, "compozy"},
		{refusalSystemSettings, "systemsettings control mmc regedit taskmgr msconfig secpol rundll32 " +
			"credentialui consent logonui winlogon securityhealth explorer windowssecurity " +
			"gnome-control-center gnome-settings xfce4-settings xfce4-display xfce4-keyboard xfce4-mouse " +
			"mate-control-center cinnamon-settings system-config nm-connection-editor pavucontrol kcmshell " +
			"polkit pkexec gnome-shell gnome-tweaks synaptic gparted lxqt-config lxappearance dconf-editor"},
		{refusalTerminal, "cmd powershell pwsh wt windowsterminal openconsole conhost mintty wsl " +
			"bash git-bash putty ssh wezterm alacritty hyper tabby warp ghostty kitty cmder conemu cygwin tterm " +
			"gnome-terminal gnome-console gnome-pty kgx ptyxis konsole yakuake tilix guake terminator " +
			"xfce4-terminal mate-terminal lxterminal qterminal stterm rxvt urxvt xterm uxterm sakura " +
			"x-terminal-emulator cool-retro-term elementary-terminal blackbox foot tilda terminus " +
			"x-terminal io.elementary.terminal terminix deepin-terminal terminology"},
		{refusalBrowser, "chrome chromium firefox msedge iexplore brave opera vivaldi safari arc browser waterfox " +
			"librewolf tor-browser zen-browser duckduckgo yandex palemoon floorp comet " +
			"google-chrome microsoft-edge epiphany falkon qutebrowser midori konqueror torbrowser " +
			"brave-browser gnome-web webkit iceweasel seamonkey ungoogled-chromium puffin"},
		{refusalPasswordManager, "1password onepassword bitwarden dashlane keepass lastpass enpass keeper protonpass " +
			"nordpass roboform passwordsafe pwsafe seahorse kwallet gnome-password gnome-keyring gnome-secrets " +
			"password-store gopass kpass passbolt secret-service pinentry"},
		{refusalInvalidApp, "applicationframehost runtimebroker shellexperiencehost dllhost svchost " +
			"wscript cscript mshta python node java ruby perl electron update launcher msiexec dotnet " +
			"script host appinstaller msedgewebview webview code devenv flatpak snap appimage wine xdg-open gtk-launch " +
			"busybox mono wish tclsh zsh fish dash lua xdg-desktop-portal xdg-run gxmessage gjs " +
			"x-www-browser sensible-browser x-session-manager"},
	} {
		for prefix := range strings.FieldsSeq(rule.names) {
			if strings.HasPrefix(name, prefix) {
				return rule.reason
			}
		}
	}
	return ""
}
