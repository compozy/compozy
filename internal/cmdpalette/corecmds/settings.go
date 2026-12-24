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
	{Slug: "roles", Title: "Roles", Icon: coreIconRoute, Keywords: []string{"coordinator", "routing", "model"}},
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
	{Slug: "attention", Title: "Attention", Icon: "bell", Keywords: []string{"notifications", "sound", "mute"}},
	{
		Slug:     "observability",
		Title:    "Observability",
		Icon:     coreIconActivity,
		Keywords: []string{"logs", "capture", "support bundle"},
	},
	{Slug: "hooks", Title: "Hooks", Icon: coreKeywordWebhook, Keywords: []string{"lifecycle", "events", "presets"}},
	{Slug: "palette", Title: "Palette", Icon: coreIconCommand, Keywords: []string{"commands", "shortcuts", "search"}},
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
