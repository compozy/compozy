package windowmanager

const (
	retiredWindowMinimize  = "window.minimize"
	retiredWindowMergeAll  = "window.merge_all"
	retiredWindowTabDetach = "window.tab.detach"
)

// RetiredShortcut accepts stored bindings without assigning an action.
func RetiredShortcut(id string) bool {
	switch id {
	case openAppShortcutPrefix + retiredJobsApp, openAppShortcutPrefix + retiredTriggersApp,
		viewShortcutPrefix + retiredJobsApp, viewShortcutPrefix + retiredTriggersApp,
		retiredWindowMinimize, "window.zoom", "window.toggle_floating",
		retiredWindowMergeAll, retiredWindowTabDetach,
		"window.tile.top-left", "window.tile.top-right", "window.tile.bottom-left", "window.tile.bottom-right":
		return true
	default:
		return false
	}
}

// CommandAlias preserves the intent of old key bindings in saved settings.
func CommandAlias(id string) (string, bool) {
	switch CommandID(id) {
	case "window.stack.reorder":
		return string(CommandWindowTabReorder), true
	case "window.stack.set_active":
		return string(CommandWindowTabActivate), true
	default:
		return id, false
	}
}
