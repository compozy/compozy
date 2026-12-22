package windowmanager

import "regexp"

const (
	BrowserAppID         = "browser"
	browserStartPath     = "/browser"
	browserJournalPath   = "/browser/journal"
	browserSessionSearch = "session"
)

var browserTabRoute = regexp.MustCompile(`^/browser/(brw_[0-9a-z]+)$`)

func staticBrowserView(route RouteIntent) bool {
	return route.Pathname == browserStartPath || route.Pathname == browserJournalPath
}

// ReconcileBrowserLayout changes the selected page without closing its Browser.
func ReconcileBrowserLayout(snapshot Snapshot, lookup BrowserHomeLookup) (Snapshot, bool) {
	homes := make(browserHomeCache)
	resolve := func(w Window) (browserLocation, *BrowserHome) {
		if w.App != BrowserAppID || w.Route.Pathname == browserJournalPath {
			return browserLocation{}, nil
		}
		loc, valid := browserRouteLocation(snapshot.WorkspaceID, w.Route)
		if !valid || (loc.session == "" && loc.tab == "") {
			return browserLocation{}, nil
		}
		return loc, homes.resolve(loc, lookup)
	}
	keep := func(w Window) bool {
		loc, home := resolve(w)
		return home == nil || loc.session == "" || !home.SessionClosed
	}
	repair := func(w *Window) bool {
		loc, home := resolve(*w)
		if home == nil || loc.tab == "" || (home.Restorable && home.SessionID == loc.session) {
			return false
		}
		path := browserStartPath
		if home.NextTabID != "" {
			path += "/" + home.NextTabID
			if !browserTabRoute.MatchString(path) {
				return false
			}
		}
		if path == w.Route.Pathname {
			return false
		}
		w.Route.Pathname = path
		w.InstanceKey = new(loc.instanceKey(path))
		return true
	}
	return reconcileWindowBindings(snapshot, keep, repair)
}
