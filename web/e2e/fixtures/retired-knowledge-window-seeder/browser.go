package main

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/windowmanager"
)

// legacyBrowser names the tabs that each had a window of its own through v0.8.14.
type legacyBrowser struct {
	plain, pinned, split []windowmanager.WindowID
}

func (b legacyBrowser) tabs() []windowmanager.WindowID {
	return slices.Concat(b.plain, b.pinned, b.split)
}

// legacyBrowserSnapshot adds the Browser windows of v0.8.14 to the first desktop: the tab id is the
// instance key, and the route names no session. The first plain window is active. A split window
// joins the tab that was active before.
func legacyBrowserSnapshot(current []byte, parsed options) ([]byte, error) {
	var snapshot windowmanager.Snapshot
	if err := json.Unmarshal(current, &snapshot); err != nil {
		return nil, fmt.Errorf("decode current snapshot: %w", err)
	}
	if len(snapshot.Desktops) == 0 || len(parsed.browser.plain) == 0 {
		return nil, errors.New("legacy Browser windows require a desktop and one plain window")
	}
	desktop := &snapshot.Desktops[0]
	workspace, err := json.Marshal(parsed.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("encode workspace: %w", err)
	}
	addWindow := func(browserTab windowmanager.WindowID, osTab windowmanager.TabID) windowmanager.LayoutNode {
		id := legacyBrowserWindow(browserTab)
		snapshot.Windows[id] = windowmanager.Window{
			ID: id, App: windowmanager.BrowserAppID, InstanceKey: new(string(browserTab)),
			Route: windowmanager.RouteIntent{
				Pathname: "/browser/" + string(browserTab),
				Search:   windowmanager.RouteSearch{"workspace": workspace},
			},
			NavStack: []windowmanager.RouteIntent{}, DesktopID: desktop.ID, TabID: osTab,
		}
		return windowmanager.LayoutNode{
			ID: windowmanager.NodeID("node-" + id), Kind: windowmanager.NodeKindLeaf, WindowID: new(id),
		}
	}
	for _, browserTab := range parsed.browser.split {
		index := slices.IndexFunc(desktop.Tabs, func(tab windowmanager.Tab) bool {
			return tab.ID == desktop.ActiveTabID
		})
		if index < 0 || desktop.Tabs[index].Root.Kind != windowmanager.NodeKindLeaf {
			return nil, errors.New("a split Browser window requires an active tab with one window")
		}
		tab := &desktop.Tabs[index]
		tab.Root = windowmanager.LayoutNode{
			ID: windowmanager.NodeID("split-" + browserTab), Kind: windowmanager.NodeKindSplit,
			Axis:     new(windowmanager.AxisHorizontal),
			Children: []windowmanager.LayoutNode{tab.Root, addWindow(browserTab, tab.ID)},
			Weights:  []float64{0.5, 0.5},
		}
	}
	addTab := func(browserTab windowmanager.WindowID, pinned bool) windowmanager.Tab {
		id := windowmanager.TabID("tab-" + browserTab)
		return windowmanager.Tab{ID: id, Pinned: pinned, Root: addWindow(browserTab, id)}
	}
	// Pinned tabs come first in the tab bar.
	for _, browserTab := range parsed.browser.pinned {
		desktop.Tabs = slices.Insert(desktop.Tabs, 0, addTab(browserTab, true))
	}
	for _, browserTab := range parsed.browser.plain {
		desktop.Tabs = append(desktop.Tabs, addTab(browserTab, false))
	}
	desktop.ActiveTabID = windowmanager.TabID("tab-" + parsed.browser.plain[0])
	if snapshot.Revision, err = windowmanager.NextTopologyRevision(snapshot.Revision); err != nil {
		return nil, err
	}
	snapshot.UpdatedAt = time.Now().UTC()
	if err := windowmanager.ValidateSnapshot(snapshot); err != nil {
		return nil, fmt.Errorf("validate legacy Browser windows: %w", err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode legacy Browser windows: %w", err)
	}
	return encoded, nil
}

func legacyBrowserWindow(browserTab windowmanager.WindowID) windowmanager.WindowID {
	return "legacy-" + browserTab
}

// forgetBrowserHomes returns the listed tabs to the row of v0.8.14, which had no home, no anchor
// and no position.
func forgetBrowserHomes(ctx context.Context, database *globaldb.GlobalDB, parsed options) (err error) {
	workspace, err := database.GetWorkspace(ctx, parsed.workspaceID)
	if err != nil {
		return fmt.Errorf("read registered workspace: %w", err)
	}
	db, err := workspacedb.Open(ctx, workspacedb.Options{
		HomeDir: parsed.homeDir, WorkspaceID: workspace.ID, WorkspaceRoot: workspace.RootDir,
	})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(ctx)) }()
	rows, err := db.ListBrowserTabs(ctx, parsed.profileID)
	if err != nil {
		return fmt.Errorf("list Browser tabs: %w", err)
	}
	wanted := parsed.browser.tabs()
	rows = slices.DeleteFunc(rows, func(row workspacedb.BrowserTab) bool {
		return !slices.Contains(wanted, windowmanager.WindowID(row.ID))
	})
	if len(rows) != len(wanted) {
		return fmt.Errorf("found %d of %d Browser tabs", len(rows), len(wanted))
	}
	for i := range rows {
		rows[i].HomeSessionID, rows[i].AnchorSessionID, rows[i].Position = sql.NullString{}, "", 0
		rows[i].Group = workspacedb.BrowserTabGroup{}
	}
	return db.SaveBrowserPlacements(ctx, parsed.profileID, rows)
}
