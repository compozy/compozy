package hooks

const (
	HookWindowManagerTabSplit       HookEvent = "window_manager.tab.split"
	HookWindowManagerTabUnsplit     HookEvent = "window_manager.tab.unsplit"
	HookWindowManagerTabActivated   HookEvent = "window_manager.tab.activated"
	HookWindowManagerLayoutApplied  HookEvent = "window_manager.layout.applied"
	HookWindowManagerDesktopCreated HookEvent = "window_manager.desktop.created"
	HookWindowManagerDesktopDeleted HookEvent = "window_manager.desktop.deleted"
	HookWindowManagerWindowMoved    HookEvent = "window_manager.window.moved"
	HookWindowManagerWindowOpened   HookEvent = "window_manager.window.opened"
	HookWindowManagerWindowClosed   HookEvent = "window_manager.window.closed"
)

func windowManagerHookEventDefinitions() []hookEventDefinition {
	return []hookEventDefinition{
		{event: HookWindowManagerTabSplit, family: HookEventFamilyWindowManager, syncEligible: false},
		{event: HookWindowManagerTabUnsplit, family: HookEventFamilyWindowManager, syncEligible: false},
		{event: HookWindowManagerTabActivated, family: HookEventFamilyWindowManager, syncEligible: false},
		{event: HookWindowManagerLayoutApplied,
			family:       HookEventFamilyWindowManager,
			syncEligible: false,
		},
		{event: HookWindowManagerDesktopCreated,
			family:       HookEventFamilyWindowManager,
			syncEligible: false,
		},
		{event: HookWindowManagerDesktopDeleted,
			family:       HookEventFamilyWindowManager,
			syncEligible: false,
		},
		{event: HookWindowManagerWindowMoved,
			family:       HookEventFamilyWindowManager,
			syncEligible: false,
		},
		{event: HookWindowManagerWindowOpened,
			family:       HookEventFamilyWindowManager,
			syncEligible: false,
		},
		{event: HookWindowManagerWindowClosed,
			family:       HookEventFamilyWindowManager,
			syncEligible: false,
		},
	}
}
