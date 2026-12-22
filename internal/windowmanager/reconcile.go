package windowmanager

import "slices"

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
	reconciled := cloneSnapshot(snapshot)
	changed := reconcileAppWindows(reconciled.Windows, keep, repairCurrent)
	for _, entries := range [][]HistoryEntry{reconciled.History.Undo, reconciled.History.Redo} {
		for index := range entries {
			for _, state := range []*State{&entries[index].Before, &entries[index].After} {
				candidate, stateChanged := reconcileWindowBindings(
					Snapshot{
						Version:       SnapshotVersion,
						WorkspaceID:   reconciled.WorkspaceID,
						Desktops:      state.Desktops,
						Windows:       state.Windows,
						ClosedEntries: state.ClosedEntries,
					},
					keep, repairStored, repairStored,
				)
				if stateChanged {
					changed = true
					state.Desktops, state.Windows, state.ClosedEntries = candidate.Desktops, candidate.Windows, candidate.ClosedEntries
				}
			}
		}
	}
	closed := reconciled.ClosedEntries[:0]
	for _, entry := range reconciled.ClosedEntries {
		windows := entry.Windows[:0]
		for _, window := range entry.Windows {
			if !keep(window) {
				changed = true
				continue
			}
			if repairStored(&window) {
				changed = true
			}
			windows = append(windows, window)
		}
		entry.Windows = windows
		if len(windows) == 0 {
			continue
		}

		closed = append(closed, pruneClosedEntry(entry))
	}
	reconciled.ClosedEntries = closed
	if !changed {
		return snapshot, false
	}
	return NormalizeSnapshot(reconciled), true
}

func reconcileAppWindows(windows map[WindowID]Window, keep func(Window) bool, repair func(*Window) bool) bool {
	changed := false
	for id, window := range windows {
		if !keep(window) {
			delete(windows, id)
			changed = true
			continue
		}
		if repair(&window) {
			windows[id] = window
			changed = true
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
	for index := range window.NavStack {
		if window.NavStack[index].Pathname == "/settings/memory" {
			window.NavStack[index].Pathname = "/settings"
			changed = true
		}
	}
	return changed
}
