package windowmanager

import (
	"regexp"
	"slices"
)

const BrowserAppID = "browser"

var browserTabRoute = regexp.MustCompile(`^/browser/(brw_[0-9a-z]+)$`)

// ReconcileBrowserWindows retains static views and tabs that the workspace can restore.
func ReconcileBrowserWindows(snapshot Snapshot, restorable func(RouteIntent, string) bool) (Snapshot, bool) {
	keepRoute := func(route RouteIntent) bool {
		switch route.Pathname {
		case "/browser", "/browser/journal":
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
		// Static views can outlive the tab that opened them.
		if window.InstanceKey != nil &&
			(window.Route.Pathname == "/browser" || window.Route.Pathname == "/browser/journal") {
			window.InstanceKey = nil
			return true
		}
		return before != len(window.NavStack)
	}
	return reconcileWindowBindings(snapshot, keep, repair)
}
