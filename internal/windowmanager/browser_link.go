package windowmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// A link names a page. Resolve its home only when the command supplies a route.
// An activation has no new route. A later page move must leave the old Browser in place.
type browserLinkRepository interface {
	BrowserLinkLookup(context.Context) BrowserHomeLookup
}

func (m *Manager) resolveBrowserLink(
	ctx context.Context, snapshot *Snapshot, request CommandRequest, client *ClientView,
) (Command, error) {
	open, ok := browserLinkOpen(snapshot, request.Payload)
	if !ok {
		return request.Payload, nil
	}
	route := open.Window.Route
	switch request.Actor.Kind {
	case "web", cliActorKind, "operator", "desktop", "cmd_palette", "":
		// Keep the operator's activation choice. API clients can omit the kind.
	default:
		// Keep the operator's layout intact even when the desktop policy
		// or the request would place the new Browser beside the active window.
		open.Activate = new(false)
		open.policy = NewWindowTab
		open.Window.InsertTiled = false
		open.Window.InsertEdge = ""
		open.Window.StackTargetWindowID = nil
		open.Window.BesideWindowID = nil
		if loc, valid := browserRouteLocation(snapshot.WorkspaceID, route); valid {
			open.Window.InstanceKey = new(loc.instanceKey(route.Pathname))
		}
		request.Payload = open
	}
	source, ok := m.repository.(browserLinkRepository)
	loc, valid := localBrowserPage(snapshot.WorkspaceID, route)
	if !ok || !valid {
		return request.Payload, nil
	}
	if snapshot.WorkspaceID == GlobalDesktopWorkspaceID {
		if err := m.validateRouteBinding(ctx, route); err != nil {
			return nil, err
		}
	}
	session, resolved := browserLinkSession(source.BrowserLinkLookup(ctx), loc)
	if !resolved {
		return request.Payload, nil
	}
	if open.activates() && loc.session == session {
		return request.Payload, nil
	}
	loc.session = session
	return resolveBrowserLinkTarget(snapshot, client, open, loc)
}

// Resolve a closed link before Reopen so the page stays in its own Browser.
// A closed session cannot own a window. Its close reason stays in the workspace.
func browserLinkSession(lookup BrowserHomeLookup, loc browserLocation) (string, bool) {
	home, known := lookup.LookupBrowserHome(loc.workspace, "", loc.tab, "")
	if !known {
		return "", false
	}
	if home.SessionID == "" {
		return "", home.Closed
	}
	if !home.Closed && (!home.Restorable || loc.session != "") {
		return "", false
	}
	// Check the session against the same catalog that supplied the page.
	session, known := lookup.LookupBrowserHome(loc.workspace, "", loc.tab, home.SessionID)
	if !known {
		return "", false
	}
	if session.SessionClosed {
		return "", home.Closed
	}
	return home.SessionID, true
}

func browserLinkOpen(snapshot *Snapshot, payload Command) (OpenWindowCommand, bool) {
	switch c := payload.(type) {
	case OpenWindowCommand:
		return c, strings.TrimSpace(c.Window.App) == BrowserAppID
	case NavigateWindowCommand:
		w, ok := snapshot.Windows[c.WindowID]
		validMode := c.Mode == NavigateReplace || (c.Mode == NavigatePush && c.InstanceKey == nil)
		if !ok || w.App != BrowserAppID || !validMode {
			return OpenWindowCommand{}, false
		}
		return OpenWindowCommand{Window: WindowSpec{
			App: BrowserAppID, DesktopID: w.DesktopID, Route: c.Route,
		}}, true
	default:
		return OpenWindowCommand{}, false
	}
}

func resolveBrowserLinkTarget(
	snapshot *Snapshot, client *ClientView, open OpenWindowCommand, loc browserLocation,
) (Command, error) {
	route := cloneRouteIntent(open.Window.Route)
	if loc.session == "" {
		delete(route.Search, browserSessionSearch)
	} else {
		session, err := json.Marshal(loc.session)
		if err != nil {
			return nil, fmt.Errorf("encode Browser session: %w", err)
		}
		route.Search[browserSessionSearch] = session
	}
	key := loc.instanceKey(route.Pathname)
	open.Window.Route = route
	open.Window.InstanceKey = &key
	if !open.activates() {
		return open, nil
	}
	// Several views of one home can survive an upgrade. Prefer the client's most recent view.
	ids := sortedWindowIDs(snapshot.Windows)
	if client != nil {
		ids = slices.Concat(client.FocusOrder, ids)
	}
	for _, id := range ids {
		w := snapshot.Windows[id]
		if w.App != BrowserAppID || w.Route.Pathname == browserJournalPath {
			continue
		}
		owner, ok := browserRouteLocation(snapshot.WorkspaceID, w.Route)
		if ok && owner.workspace == loc.workspace && owner.computer == loc.computer && owner.session == loc.session {
			return NavigateWindowCommand{
				WindowID: id, Route: route, InstanceKey: &key, Mode: NavigateReplace, activateTab: true,
			}, nil
		}
	}
	return open, nil
}
