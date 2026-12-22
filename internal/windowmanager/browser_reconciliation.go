package windowmanager

import (
	"regexp"
	"slices"
)

const (
	BrowserAppID         = "browser"
	browserStartPath     = "/browser"
	browserJournalPath   = "/browser/journal"
	browserSessionSearch = "session"
)

var browserTabRoute = regexp.MustCompile(`^/browser/(brw_[0-9a-z]+)$`)

// ReconcileBrowserWindows retains static views and tabs that the workspace can restore.
func ReconcileBrowserWindows(snapshot Snapshot, restorable func(RouteIntent, string) bool) (Snapshot, bool) {
	keepRoute := func(route RouteIntent) bool {
		if staticBrowserView(route) {
			return true
		}
		match := browserTabRoute.FindStringSubmatch(route.Pathname)
		return len(match) == 2 && restorable(route, match[1])
	}
	keep := func(window Window) bool {
		return window.App != BrowserAppID || keepRoute(window.Route)
	}
	repair := func(window *Window) bool {
		if window.App != BrowserAppID {
			return false
		}
		before := len(window.NavStack)
		window.NavStack = slices.DeleteFunc(window.NavStack, func(route RouteIntent) bool {
			return !keepRoute(route)
		})
		changed := before != len(window.NavStack)
		if snapshot.WorkspaceID == GlobalDesktopWorkspaceID {
			changed = unpinBrowserView(window.Route) || changed
			for _, route := range window.NavStack {
				changed = unpinBrowserView(route) || changed
			}
		}
		// Static views can outlive the tab that opened them.
		if window.InstanceKey != nil && staticBrowserView(window.Route) {
			window.InstanceKey = nil
			return true
		}
		return changed
	}
	return reconcileWindowBindings(snapshot, keep, repair)
}

func staticBrowserView(route RouteIntent) bool {
	return route.Pathname == browserStartPath || route.Pathname == browserJournalPath
}

func unpinBrowserView(route RouteIntent) bool {
	if !staticBrowserView(route) {
		return false
	}
	_, pinned := route.Search["workspace"]
	delete(route.Search, "workspace")
	return pinned
}
