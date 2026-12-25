package windowmanager

// BrowserLinks belongs to one live desktop. A restart restores the saved
// layout without the links that the user followed in the previous process.
type BrowserLinks map[WindowID]browserPageLink

type browserPageLink struct {
	location browserLocation
	closed   bool
	life     int64
}

// AfterCommit records links only after the repository accepts the command.
func (links BrowserLinks) AfterCommit(
	before, after *Snapshot, command CommandID, lookup BrowserHomeLookup,
) BrowserLinks {
	switch command {
	case CommandLayoutUndo, CommandLayoutRedo, CommandLayoutReplace:
		return nil
	}
	next := make(BrowserLinks)
	for id, w := range after.Windows {
		if w.App != BrowserAppID {
			continue
		}
		if prior, ok := before.Windows[id]; ok && routeIntentsEqual(prior.Route, w.Route) {
			if link, ok := links[id]; ok {
				next[id] = link
			}
			continue
		}
		loc, valid := localBrowserPage(after.WorkspaceID, w.Route)
		if !valid {
			continue
		}
		home, known := lookup.LookupBrowserHome(loc.workspace, "", loc.tab, "")
		switch {
		case known && home.Closed && (command == CommandWindowOpen || command == CommandWindowNavigate):
			next[id] = browserPageLink{location: loc, closed: true, life: home.Life}
		case (!known || home.Missing) && w.Route.Search["workspace"] == nil:
			// A new project page can reach the window before its catalog row.
			next[id] = browserPageLink{location: loc}
		}
	}
	return next
}

func (links BrowserLinks) retain(id WindowID, loc browserLocation, home *BrowserHome) bool {
	link := links[id]
	if loc == link.location {
		if home == nil {
			return true
		}
		if link.closed && home.Closed && link.life == home.Life {
			return true
		}
		if !link.closed && home.Missing {
			return true
		}
	}
	delete(links, id)
	return false
}
