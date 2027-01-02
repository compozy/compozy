package corecmds

import "github.com/compozy/compozy/internal/cmdpalette"

type settingsDestination struct {
	Slug     string
	Title    string
	Icon     string
	Keywords []string
}

var settingsDestinations = []settingsDestination{
	{
		Slug:     "general",
		Title:    "General",
		Icon:     "sliders-horizontal",
		Keywords: []string{"defaults", "agent", "provider", "model", "reasoning", "permissions", "updates"},
	},
	{
		Slug:     "appearance",
		Title:    "Appearance",
		Icon:     "palette",
		Keywords: []string{"theme", "dark mode", "light mode", "wallpaper", "motion"},
	},
	{
		Slug:     coreAppTerminal,
		Title:    "Terminal",
		Icon:     coreIconTerminal,
		Keywords: []string{"shell", "scrollback", "recording", "cursor"},
	},
	{
		Slug:     "browser",
		Title:    "Browser",
		Icon:     coreIconGlobe,
		Keywords: []string{"logins", "downloads", "cookies", "history"},
	},
	{Slug: "labels", Title: "Labels", Icon: "tag", Keywords: []string{"session labels", "groups"}},
	{Slug: coreProfilesKey, Title: "Profiles", Icon: "users", Keywords: []string{"identity", "context", "switch"}},
	{
		Slug:     "layouts",
		Title:    "Layouts",
		Icon:     coreIconPanelTop,
		Keywords: []string{"window manager", "desktops", "saved layouts"},
	},
	{
		Slug:     "shortcuts",
		Title:    "Shortcuts",
		Icon:     coreIconKeyboard,
		Keywords: []string{coreIconKeyboard, "keymap", "keybindings", "hotkeys", "aliases"},
	},
	{Slug: "providers", Title: "Providers", Icon: "cpu", Keywords: []string{"models", "auth", "codex", "claude"}},
	{
		Slug:     "provider-usage",
		Title:    "Provider usage",
		Icon:     "gauge",
		Keywords: []string{"quota", "limits", "subscription"},
	},
	{Slug: "roles", Title: "Roles", Icon: coreIconRoute, Keywords: []string{"coordinator", "routing", "model"}},
	{Slug: "mcp", Title: "MCP servers", Icon: "cable", Keywords: []string{"tools", "connections", "transport"}},
	{Slug: "skills", Title: "Skills", Icon: "wrench", Keywords: []string{"registry", coreAppMarketplace, "install"}},
	{
		Slug:     "automation",
		Title:    "Automation",
		Icon:     coreIconZap,
		Keywords: []string{coreAppAutomations, "jobs", "triggers", "scheduler", "cron"},
	},
	{
		Slug:     "computers",
		Title:    "Computers",
		Icon:     coreIconMonitor,
		Keywords: []string{"remote access", "SSH", "devices"},
	},
	{
		Slug:     "desktop-apps",
		Title:    "Desktop apps",
		Icon:     "app-window",
		Keywords: []string{"macOS", "computer use", "accessibility", "permissions"},
	},
	{
		Slug:     "account",
		Title:    "Account",
		Icon:     "user-round",
		Keywords: []string{"sign in", "plan", "billing", "devices"},
	},
	{Slug: "attention", Title: "Notifications", Icon: "bell", Keywords: []string{"attention", "sound", "mute"}},
	{
		Slug:     "observability",
		Title:    "Diagnostics",
		Icon:     coreIconActivity,
		Keywords: []string{"observability", "logs", "capture", "support bundle"},
	},
	{Slug: "hooks", Title: "Hooks", Icon: coreKeywordWebhook, Keywords: []string{"lifecycle", "events", "presets"}},
	{Slug: "palette", Title: "Palette", Icon: coreIconCommand, Keywords: []string{"commands", "shortcuts", "search"}},
	{
		Slug:     coreAppMarketplace,
		Title:    "Marketplace",
		Icon:     "store",
		Keywords: []string{"sources", "registries", "catalog"},
	},
	{Slug: coreAppExtensions, Title: "Extensions", Icon: "puzzle", Keywords: []string{"policy", "registry", "trust"}},
}

func settingsCommands() []cmdpalette.Descriptor {
	commands := make([]cmdpalette.Descriptor, 0, len(settingsDestinations))
	for _, destination := range settingsDestinations {
		command := coreDescriptor(
			cmdpalette.CommandID("settings."+destination.Slug),
			"Settings → "+destination.Title,
			coreSectionSettings,
			destination.Icon,
			cmdpalette.Action{
				Kind: cmdpalette.ActionKindNavigate,
				App:  coreSettingsKey,
				Args: map[string]any{coreArgPathname: "/settings/" + destination.Slug},
			},
		)
		command.Keywords = append([]string(nil), destination.Keywords...)
		commands = append(commands, command)
	}
	return commands
}
