package windowmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// A link names a page, not a home. Resolve it only when the operator supplies a route.
// An activation has no new route. A later page move must leave the old Browser in place.
type browserLinkRepository interface {
	BrowserLinkLookup(context.Context) BrowserHomeLookup
}

func (m *Manager) resolveBrowserLink(
	ctx context.Context, snapshot *Snapshot, request CommandRequest, client *ClientView,
) (Command, error) {
	source, ok := m.repository.(browserLinkRepository)
	if !ok {
		return request.Payload, nil
	}
	open, ok := browserLinkOpen(snapshot, request.Payload)
	if !ok {
		return request.Payload, nil
	}
	route := open.Window.Route
	loc, valid := browserRouteLocation(snapshot.WorkspaceID, route)
	if !valid || loc.tab == "" || loc.session != "" || loc.computer != "" || route.Search == nil {
		return request.Payload, nil
	}
	if snapshot.WorkspaceID == GlobalDesktopWorkspaceID {
		if loc.workspace == string(GlobalDesktopWorkspaceID) {
			return request.Payload, nil
		}
		if err := m.validateRouteBinding(ctx, route); err != nil {
			return nil, err
		}
	} else if loc.workspace != browserWorkspace(snapshot.WorkspaceID) {
		return request.Payload, nil
	}
	lookup := source.BrowserLinkLookup(ctx)
	home, known := lookup.LookupBrowserHome(loc.workspace, "", loc.tab, "")
	if !known || !home.Restorable || home.SessionID == "" {
		return request.Payload, nil
	}
	loc.session = home.SessionID
	// The first read found the page. Check its session against the same catalog.
	home, known = lookup.LookupBrowserHome(loc.workspace, "", loc.tab, loc.session)
	if !known || home.SessionClosed {
		return request.Payload, nil
	}
	if open.activates() {
		switch request.Actor.Kind {
		case "web", "cli", "operator", "desktop", "":
		default:
			return nil, fmt.Errorf("only an operator can activate a Browser page link: %w", ErrInvalidCommand)
		}
	}
	return resolveBrowserLinkTarget(snapshot, client, open, loc)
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
	session, err := json.Marshal(loc.session)
	if err != nil {
		return nil, fmt.Errorf("encode Browser session: %w", err)
	}
	route := cloneRouteIntent(open.Window.Route)
	route.Search[browserSessionSearch] = session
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
