package windowmanager

import (
	"maps"
	"slices"
)

// RepairedWindowIDs excludes history, closed entries and changes to navigation stacks.
// Reconciliation can remove a current window or change its route and instance.
func RepairedWindowIDs(before, after Snapshot) []WindowID {
	var ids []WindowID
	for id, w := range before.Windows {
		next, ok := after.Windows[id]
		if !ok || !routeIntentsEqual(w.Route, next.Route) ||
			valueOrZero(w.InstanceKey) != valueOrZero(next.InstanceKey) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// ReconcileRegisteredApps removes retired apps and repairs their durable topology without mutating its input.
func ReconcileRegisteredApps(snapshot Snapshot, registered func(app string) bool) (Snapshot, bool) {
	return reconcileWindows(snapshot, func(window Window) bool { return registered(window.App) })
}

func reconcileWindows(snapshot Snapshot, keep func(Window) bool) (Snapshot, bool) {
	return reconcileWindowBindings(snapshot, keep, reconcileAppRoutes, reconcileAppRoutes)
}

func reconcileWindowBindings(
	snapshot Snapshot, keep func(Window) bool, repairCurrent, repairStored func(*Window) bool,
) (Snapshot, bool) {
	// Most commands retain every window. Copy only the collections that need a repair.
	changed := reconcileAppWindows(&snapshot.Windows, keep, repairCurrent)
	for _, stack := range []*[]HistoryEntry{&snapshot.History.Undo, &snapshot.History.Redo} {
		copied := false
		for index, entry := range *stack {
			for _, state := range []*State{&entry.Before, &entry.After} {
				candidate, stateChanged := reconcileWindowBindings(
					Snapshot{
						Version:       SnapshotVersion,
						WorkspaceID:   snapshot.WorkspaceID,
						Desktops:      state.Desktops,
						Windows:       state.Windows,
						ClosedEntries: state.ClosedEntries,
					},
					keep, repairStored, repairStored,
				)
				if !stateChanged {
					continue
				}
				if !copied {
					*stack = slices.Clone(*stack)
					copied = true
				}
				state.Desktops, state.Windows, state.ClosedEntries = candidate.Desktops, candidate.Windows, candidate.ClosedEntries
				(*stack)[index] = entry
				changed = true
			}
		}
	}
	if reconcileClosedWindows(&snapshot.ClosedEntries, keep, repairStored) {
		changed = true
	}
	if !changed {
		return snapshot, false
	}
	return NormalizeSnapshot(snapshot), true
}

func reconcileClosedWindows(entries *[]ClosedEntry, keep func(Window) bool, repair func(*Window) bool) bool {
	var updated []ClosedEntry
	for index, entry := range *entries {
		var windows []Window
		for i, window := range entry.Windows {
			retain := keep(window)
			if (retain && !repair(&window)) && windows == nil {
				continue
			}
			if windows == nil {
				windows = make([]Window, i, len(entry.Windows))
				copy(windows, entry.Windows[:i])
			}
			if retain {
				windows = append(windows, window)
			}
		}
		if windows != nil {
			if updated == nil {
				updated = make([]ClosedEntry, index, len(*entries))
				copy(updated, (*entries)[:index])
			}
			if len(windows) == 0 {
				continue
			}
			removed := len(windows) < len(entry.Windows)
			entry.Windows = windows
			if removed {
				entry.Tabs = slices.Clone(entry.Tabs)
				entry = pruneClosedEntry(entry)
			}
		}
		if updated != nil {
			updated = append(updated, entry)
		}
	}
	if updated == nil {
		return false
	}
	*entries = updated
	return true
}

func reconcileAppWindows(windows *map[WindowID]Window, keep func(Window) bool, repair func(*Window) bool) bool {
	changed := false
	for id, window := range *windows {
		retain := keep(window)
		if retain && !repair(&window) {
			continue
		}
		if !changed {
			*windows = maps.Clone(*windows)
			changed = true
		}
		if retain {
			(*windows)[id] = window
		} else {
			delete(*windows, id)
		}
	}
	return changed
}

func reconcileAppRoutes(window *Window) bool {
	if window.App != "settings" {
		return false
	}
	changed := false
	if window.Route.Pathname == "/settings/memory" {
		window.Route.Pathname = "/settings"
		changed = true
	}
	copied := false
	for index := range window.NavStack {
		if window.NavStack[index].Pathname == "/settings/memory" {
			if !copied {
				window.NavStack = slices.Clone(window.NavStack)
				copied = true
			}
			window.NavStack[index].Pathname = "/settings"
			changed = true
		}
	}
	return changed
}
