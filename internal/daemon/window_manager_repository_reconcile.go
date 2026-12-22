package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/cmdpalette/corecmds"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (r *windowManagerRepository) reconcileLoadedSnapshot(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
	snapshot windowmanager.Snapshot,
	entry clientstate.Entry,
	lookup windowmanager.BrowserHomeLookup,
) (windowmanager.Snapshot, []windowmanager.WindowID, error) {
	// Decoding already applied any snapshot-version migration, so reconciliation
	// sees retired app ids only after they were rewritten to their replacements.
	reconciled, changed := windowmanager.ReconcileRegisteredApps(snapshot, corecmds.RegisteredApp)
	reconciled, repaired, err := r.reconcileBrowserWindows(ctx, workspaceID, reconciled, lookup)
	if err != nil {
		return windowmanager.Snapshot{}, nil, err
	}
	pending, err := r.emptyDesktopsPending(ctx, workspaceID)
	if err != nil {
		return windowmanager.Snapshot{}, nil, err
	}
	retired := false
	if pending {
		reconciled, retired = windowmanager.RetireEmptyDesktopPlaceholders(reconciled)
	}
	// Only boot and the one-time retirement must save hidden changes before the next commit.
	var visible []windowmanager.WindowID
	changed = changed || repaired || retired
	if changed {
		visible = windowmanager.RepairedWindowIDs(snapshot, reconciled)
	}
	persist := retired || len(visible) > 0 || (lookup != nil && changed)
	var ops []clientstate.Op
	if persist {
		revision, err := windowmanager.NextTopologyRevision(snapshot.Revision)
		if err != nil {
			return windowmanager.Snapshot{}, nil, fmt.Errorf("reconciled snapshot revision: %w", err)
		}
		reconciled.Revision = revision
		if err := windowmanager.ValidateSnapshot(reconciled); err != nil {
			return windowmanager.Snapshot{}, nil, fmt.Errorf("daemon: validate reconciled snapshot: %w", err)
		}
		encoded, err := json.Marshal(reconciled)
		if err != nil {
			return windowmanager.Snapshot{}, nil, fmt.Errorf("daemon: encode reconciled snapshot: %w", err)
		}
		ops = append(ops, clientstate.Op{Kind: clientstate.OpPut, Key: windowManagerSnapshotKey(r.profileID),
			Value: encoded, IfRev: entry.Rev})
	}
	if pending {
		ops = append(ops, r.emptyDesktopsMarker())
	}
	if len(ops) == 0 {
		return reconciled, nil, nil
	}
	if _, err := r.service.Apply(ctx, clientstate.WorkspaceID(workspaceID), windowManagerStateDomain, ops,
		clientstate.ApplyOptions{Origin: "window-manager.snapshot.reconcile"}); err != nil {
		return windowmanager.Snapshot{}, nil, mapWindowManagerStoreError("persist reconciled snapshot", err)
	}
	r.emptyDesktopsSettled.Store(workspaceID, struct{}{})
	if !persist {
		return reconciled, nil, nil
	}
	droppedApps, rewrittenRoutes := windowManagerReconciliationAudit(snapshot)
	r.logger.Info("windowmanager.snapshot_reconciled", "workspace_id", workspaceID,
		"profile_id", r.profileID, "dropped_apps", droppedApps, "rewritten_routes", rewrittenRoutes,
		"retired_placeholders", retired, "revision", reconciled.Revision)
	return reconciled, visible, nil
}

// emptyDesktopsPending reports whether this profile's aggregate in the workspace may still hold the
// New Tabs that releases up to v0.7.4 seeded into every empty desktop (#1799). The retirement runs
// once per stored aggregate: its durable marker is written with the first load or commit after the
// upgrade, so a New Tab someone opens later on an empty desktop is never mistaken for a seeded one.
// Remove the marker and RetireEmptyDesktopPlaceholders in v0.9.0.
func (r *windowManagerRepository) emptyDesktopsPending(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
) (bool, error) {
	if _, settled := r.emptyDesktopsSettled.Load(workspaceID); settled {
		return false, nil
	}
	_, err := r.service.Get(ctx, clientstate.WorkspaceID(workspaceID), windowManagerStateDomain,
		statekeys.EmptyDesktops(r.profileID))
	if errors.Is(err, clientstate.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, mapWindowManagerStoreError("read empty-desktop marker", err)
	}
	r.emptyDesktopsSettled.Store(workspaceID, struct{}{})
	return false, nil
}

func (r *windowManagerRepository) emptyDesktopsMarker() clientstate.Op {
	return clientstate.Op{Kind: clientstate.OpPut, Key: statekeys.EmptyDesktops(r.profileID),
		Value: []byte(`{"issue":1799}`)}
}

func windowManagerReconciliationAudit(snapshot windowmanager.Snapshot) ([]string, int) {
	dropped := make(map[string]bool)
	rewritten := 0
	inspect := func(window windowmanager.Window) {
		if !corecmds.RegisteredApp(window.App) {
			dropped[window.App] = true
			return
		}
		if window.App != "settings" {
			return
		}
		if window.Route.Pathname == "/settings/memory" {
			rewritten++
		}
		for _, route := range window.NavStack {
			if route.Pathname == "/settings/memory" {
				rewritten++
			}
		}
	}
	for _, window := range snapshot.Windows {
		inspect(window)
	}
	for _, entries := range [][]windowmanager.HistoryEntry{snapshot.History.Undo, snapshot.History.Redo} {
		for _, entry := range entries {
			for _, state := range []windowmanager.State{entry.Before, entry.After} {
				for _, window := range state.Windows {
					inspect(window)
				}
			}
		}
	}
	for _, entry := range snapshot.ClosedEntries {
		for _, window := range entry.Windows {
			inspect(window)
		}
	}
	apps := make([]string, 0, len(dropped))
	for app := range dropped {
		apps = append(apps, app)
	}
	slices.Sort(apps)
	return apps, rewritten
}

func (r *windowManagerRepository) pendingBrowserLinks(ws windowmanager.WorkspaceID) map[string]bool {
	value, _ := r.liveBrowserLayouts.Load(ws)
	links, ok := value.(map[string]bool)
	if !ok {
		return nil
	}
	return links
}

// Only new, unresolved project links need protection. A tab that exists at
// commit can close before the next load, even if the window never gets focus.
func (r *windowManagerRepository) trackBrowserLinks(ctx context.Context, before, after *windowmanager.Snapshot) {
	ws := after.WorkspaceID
	if r.browserHomes == nil || ws == windowmanager.GlobalDesktopWorkspaceID {
		return
	}
	pending := r.pendingBrowserLinks(ws)
	links := make(map[string]bool)
	added := false
	for id, win := range after.Windows {
		route := win.Route
		if win.App != windowmanager.BrowserAppID || !strings.HasPrefix(route.Pathname, "/browser/brw_") ||
			route.Search["workspace"] != nil || browserWindowWorkspace(ws, route) != ws {
			continue
		}
		tabID := path.Base(route.Pathname)
		if before.Windows[id].Route.Pathname != route.Pathname {
			added = true
			links[tabID] = true
		} else if pending[tabID] {
			links[tabID] = true
		}
	}
	if added {
		// The layout is durable. Leave links pending if the catalog is temporarily unavailable.
		owner := string(ws)
		if ws == windowmanager.UserDesktopWorkspaceID {
			owner = workspaceaccess.UserSelector
		}
		index, err := r.browserHomes(ctx, r.profileID, owner)
		if err != nil {
			r.logger.WarnContext(ctx, "Cannot confirm new Browser windows", "workspace_id", ws, "error", err)
		} else if index != nil {
			for id := range index.tabs {
				delete(links, id)
			}
		}
	}
	if len(links) == 0 {
		r.liveBrowserLayouts.Delete(ws)
		return
	}
	r.liveBrowserLayouts.Store(ws, links)
}

// BrowserLinkLookup reads the current profile without consuming pending links.
func (r *windowManagerRepository) BrowserLinkLookup(ctx context.Context) windowmanager.BrowserHomeLookup {
	return &browserLayoutLookup{
		ctx: ctx, profile: r.profileID, read: r.browserHomes, indexes: make(map[string]*browserLayoutIndex),
	}
}

func (r *windowManagerRepository) reconcileBrowserWindows(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
	snapshot windowmanager.Snapshot,
	lookup windowmanager.BrowserHomeLookup,
) (windowmanager.Snapshot, bool, error) {
	if _, deferred := r.deferredBrowserLayouts.Load(workspaceID); deferred {
		return snapshot, false, nil
	}
	if lookup == nil {
		if r.browserHomes == nil {
			return snapshot, false, nil
		}
		lookup = &browserLayoutLookup{
			ctx:     ctx,
			profile: r.profileID,
			read:    r.browserHomes,
			indexes: make(map[string]*browserLayoutIndex),
			pending: r.pendingBrowserLinks(workspaceID),
		}
	}
	out, changed := windowmanager.ReconcileBrowserLayout(snapshot, lookup)
	return out, changed, ctx.Err()
}

func (r *windowManagerRepository) migrateBrowserLayout(
	ctx context.Context,
	ws windowmanager.WorkspaceID,
	lookup windowmanager.BrowserHomeLookup,
) error {
	lock := r.lockFor(ws)
	lock.Lock()
	defer lock.Unlock()
	r.writeMu.RLock()
	defer r.writeMu.RUnlock()
	if r.sealed {
		return errWindowManagerProfileDeleted
	}
	removed, err := windowmanager.MigrateBrowserLayout(ctx, r.service, r.profileID, ws, lookup)
	if err != nil {
		r.deferredBrowserLayouts.Store(ws, struct{}{})
		return err
	}
	r.deferredBrowserLayouts.Delete(ws)
	if removed > 0 {
		r.logger.InfoContext(
			ctx,
			"browser.layout.collapsed",
			"profile_id",
			r.profileID,
			"workspace_id",
			ws,
			"windows_removed",
			removed,
		)
	}
	_, _, err = r.loadBrowserLayout(ctx, ws, lookup)
	return err
}
