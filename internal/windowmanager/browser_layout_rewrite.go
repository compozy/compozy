package windowmanager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

type browserMigration struct {
	partition WorkspaceID
	lookup    BrowserHomeLookup
	homes     browserHomeCache
	changed   bool
}

// The snapshot belongs to the pending transaction. An incomplete lookup discards the entire candidate.
func migrateBrowserWindows(snapshot *Snapshot, lookup BrowserHomeLookup) (int, bool, error) {
	m := browserMigration{
		partition: snapshot.WorkspaceID,
		lookup:    lookup,
		homes:     make(browserHomeCache),
	}
	activity := make(map[WindowID]time.Time)
	if err := m.rewriteWindows(snapshot.Windows, snapshot.ClosedEntries, activity); err != nil {
		return 0, false, err
	}
	for _, entries := range [][]HistoryEntry{snapshot.History.Undo, snapshot.History.Redo} {
		for i := range entries {
			for _, state := range []*State{&entries[i].Before, &entries[i].After} {
				if err := m.rewriteWindows(state.Windows, state.ClosedEntries, nil); err != nil {
					return 0, false, err
				}
			}
		}
	}
	before := len(snapshot.Windows)
	for i := range snapshot.Desktops {
		collapseBrowserWindows(&snapshot.Desktops[i], snapshot.Windows, activity)
	}
	removed := before - len(snapshot.Windows)
	return removed, m.changed || removed != 0, nil
}

func (m *browserMigration) rewriteWindows(
	windows map[WindowID]Window,
	closed []ClosedEntry,
	activity map[WindowID]time.Time,
) error {
	for id, window := range windows {
		if window.App != BrowserAppID {
			continue
		}
		last, err := m.rewriteWindow(&window)
		if err != nil {
			return err
		}
		windows[id] = window
		if activity != nil {
			activity[id] = last
		}
	}
	for _, entry := range closed {
		for i := range entry.Windows {
			if entry.Windows[i].App == BrowserAppID {
				if _, err := m.rewriteWindow(&entry.Windows[i]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (m *browserMigration) rewriteWindow(w *Window) (time.Time, error) {
	key, last, err := m.rewriteRoute(&w.Route)
	if err != nil {
		return time.Time{}, err
	}
	if valueOrZero(w.InstanceKey) != key {
		w.InstanceKey = new(key)
		m.changed = true
	}
	for i := range w.NavStack {
		if _, _, err := m.rewriteRoute(&w.NavStack[i]); err != nil {
			return time.Time{}, err
		}
	}
	return last, nil
}

func (m *browserMigration) rewriteRoute(route *RouteIntent) (string, time.Time, error) {
	// Before v0.8.14, static views in All projects inherited the last focused workspace.
	if m.partition == GlobalDesktopWorkspaceID && staticBrowserView(*route) {
		if _, pinned := route.Search["workspace"]; pinned {
			delete(route.Search, "workspace")
			m.changed = true
		}
	}
	loc, valid := browserRouteLocation(m.partition, *route)
	if !valid {
		return "", time.Time{}, ErrBrowserLayoutDeferred
	}
	if route.Pathname == browserJournalPath {
		loc.session = ""
	}
	var activity time.Time
	if loc.tab != "" || loc.workspace != string(GlobalDesktopWorkspaceID) {
		home := m.homes.resolve(loc, m.lookup)
		if home == nil {
			return "", time.Time{}, ErrBrowserLayoutDeferred
		}
		if loc.tab != "" {
			loc.session = home.SessionID
			activity = home.LastActivity
		}
	}
	if loc.session == "" {
		if _, exists := route.Search[browserSessionSearch]; exists {
			delete(route.Search, browserSessionSearch)
			m.changed = true
		}
	} else {
		encoded, err := json.Marshal(loc.session)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("encode Browser home: %w", err)
		}
		if !bytes.Equal(route.Search[browserSessionSearch], encoded) {
			route.Search[browserSessionSearch] = encoded
			m.changed = true
		}
	}
	return loc.instanceKey(route.Pathname), activity, nil
}

func collapseBrowserWindows(d *Desktop, windows map[WindowID]Window, activity map[WindowID]time.Time) {
	groups := make(map[string][]WindowID)
	for _, tab := range d.Tabs {
		if tab.Pinned || tab.Root.Kind != NodeKindLeaf {
			continue
		}
		w := windows[*tab.Root.WindowID]
		if w.App == BrowserAppID && w.Route.Pathname != browserJournalPath {
			key := valueOrZero(w.InstanceKey)
			groups[key] = append(groups[key], w.ID)
		}
	}
	for _, ids := range groups {
		if len(ids) > 1 {
			mergeBrowserWindows(ids, d.ActiveTabID, windows, activity)
		}
	}
	d.Tabs = slices.DeleteFunc(d.Tabs, func(tab Tab) bool {
		if tab.Root.Kind != NodeKindLeaf {
			return false
		}
		_, exists := windows[*tab.Root.WindowID]
		return !exists
	})
}

func mergeBrowserWindows(ids []WindowID, active TabID, windows map[WindowID]Window, activity map[WindowID]time.Time) {
	keep := ids[0]
	for _, id := range ids {
		if windows[id].TabID == active {
			keep = id
			break
		}
		if activity[id].After(activity[keep]) {
			keep = id
		}
	}
	slices.SortStableFunc(ids, func(a, b WindowID) int { return activity[a].Compare(activity[b]) })
	var stack []RouteIntent
	for _, id := range ids {
		if id == keep {
			continue
		}
		w := windows[id]
		stack = append(stack, w.NavStack...)
		stack = append(stack, w.Route)
		delete(windows, id)
	}
	w := windows[keep]
	stack = append(stack, w.NavStack...)
	w.NavStack = slices.Clone(stack[max(0, len(stack)-absoluteNavStackLimit):])
	windows[keep] = w
}
