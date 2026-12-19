package corecmds

import (
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/windowmanager"
)

func browserCommands() []cmdpalette.Descriptor {
	return []cmdpalette.Descriptor{
		coreDescriptor("browser.open", "Open Browser", coreSectionBrowser, coreIconGlobe, cmdpalette.Action{
			Kind: cmdpalette.ActionKindNavigate,
			App:  windowmanager.BrowserAppID,
		}),
		coreDescriptor("browser.new_tab", "New Browser tab", coreSectionBrowser, coreIconPlus, cmdpalette.Action{
			Kind: cmdpalette.ActionKindNavigate,
			App:  windowmanager.BrowserAppID,
			Args: map[string]any{coreArgPathname: "/browser"},
		}),
		coreDescriptor("browser.journal", "Open Browser Workspace Journal", coreSectionBrowser, "book-open",
			cmdpalette.Action{
				Kind: cmdpalette.ActionKindNavigate,
				App:  windowmanager.BrowserAppID,
				Args: map[string]any{coreArgPathname: "/browser/journal"},
			}),
		clientCommand("browser.annotate", "Annotate page", coreSectionBrowser, "pencil"),
		clientCommand("browser.toggle_devtools", "Toggle DevTools", coreSectionBrowser, "wrench"),
		coreDescriptor("browser.clear_profile", "Clear browser profile", coreSectionBrowser, coreSettingsKey,
			cmdpalette.Action{
				Kind: cmdpalette.ActionKindNavigate,
				App:  coreSettingsKey,
				Args: map[string]any{coreArgPathname: "/settings/browser"},
			}),
	}
}
