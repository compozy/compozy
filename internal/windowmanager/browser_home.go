package windowmanager

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// BrowserHomeLookup reads one profile. A false result means the workspace or home is unknown.
type BrowserHomeLookup interface {
	LookupBrowserHome(workspaceID, computerID, tabID, sessionID string) (BrowserHome, bool)
}

type BrowserHome struct {
	SessionID    string
	LastActivity time.Time
	Restorable   bool
	// NextTabID belongs to the saved home, even if the selected page moved.
	NextTabID string
	// Only a confirmed archive or deletion of the saved session sets SessionClosed.
	SessionClosed bool
}

type browserLocation struct {
	workspace string
	computer  string
	tab       string
	session   string
}

type browserHomeCache map[browserLocation]*BrowserHome

func (cache browserHomeCache) resolve(loc browserLocation, lookup BrowserHomeLookup) *BrowserHome {
	if home, cached := cache[loc]; cached {
		return home
	}
	home, known := lookup.LookupBrowserHome(loc.workspace, loc.computer, loc.tab, loc.session)
	if !known {
		cache[loc] = nil
		return nil
	}
	cache[loc] = &home
	return &home
}

func browserRouteLocation(partition WorkspaceID, route RouteIntent) (browserLocation, bool) {
	var loc browserLocation
	for key, dst := range map[string]*string{
		"workspace": &loc.workspace, "computer": &loc.computer, browserSessionSearch: &loc.session,
	} {
		if raw, ok := route.Search[key]; ok {
			if err := json.Unmarshal(raw, dst); err != nil {
				return browserLocation{}, false
			}
			*dst = strings.TrimSpace(*dst)
		}
	}
	if loc.workspace == "" {
		loc.workspace = string(partition)
	}
	if loc.workspace == string(UserDesktopWorkspaceID) {
		loc.workspace = workspaceaccess.UserSelector
	}
	if loc.computer == "local" {
		loc.computer = ""
	}
	if !staticBrowserView(route) {
		match := browserTabRoute.FindStringSubmatch(route.Pathname)
		if len(match) != 2 {
			return browserLocation{}, false
		}
		loc.tab = match[1]
	}
	return loc, true
}

func (loc browserLocation) instanceKey(path string) string {
	key := loc.workspace
	if loc.computer != "" {
		key = loc.computer + ":" + key
	}
	if path == browserJournalPath {
		return key + ":journal"
	}
	if loc.session != "" {
		return key + ":session:" + loc.session
	}
	return key
}

// A navigation entry stores the route, but only the window stores the instance key.
func restoreBrowserInstance(partition WorkspaceID, window *Window) {
	if window.App == BrowserAppID {
		if loc, ok := browserRouteLocation(partition, window.Route); ok {
			window.InstanceKey = new(loc.instanceKey(window.Route.Pathname))
		}
	}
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
