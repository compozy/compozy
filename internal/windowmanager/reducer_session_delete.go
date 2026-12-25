package windowmanager

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const (
	sessionWindowApp      = "session"
	sessionEmptyRoutePath = "/sessions"
	agentRoutePrefix      = "/agents/"
)

func (r *reducer) retireDeletedSessionWindows(snapshot *Snapshot, sessionIDs map[string]bool) (bool, error) {
	if len(sessionIDs) == 0 {
		return false, fmt.Errorf("deleted session id is required: %w", ErrInvalidCommand)
	}
	changed := historyContainsDeletedSession(snapshot.History, sessionIDs)
	for windowID, window := range snapshot.Windows {
		if window.App != sessionWindowApp {
			continue
		}
		if windowShowsSession(window, sessionIDs) {
			if _, err := r.navigateWindow(snapshot, NavigateWindowCommand{
				WindowID:    windowID,
				Mode:        NavigateReplace,
				InstanceKey: new(""),
				Route:       RouteIntent{Pathname: sessionEmptyRoutePath, Search: RouteSearch{}},
			}); err != nil {
				return false, err
			}
			changed = true
			continue
		}
		stack := slices.DeleteFunc(window.NavStack, func(route RouteIntent) bool {
			return routeShowsSession(route, sessionIDs)
		})
		if len(stack) != len(window.NavStack) {
			window.NavStack = stack
			snapshot.Windows[windowID] = window
			r.changes.window(windowID)
			changed = true
		}
	}
	if removeDeletedSessionClosedEntries(snapshot, sessionIDs) {
		changed = true
	}
	if changed {
		// Deletion must not be undone: leftover history would resurrect the session tab.
		snapshot.History.Undo = []HistoryEntry{}
		snapshot.History.Redo = []HistoryEntry{}
	}
	return changed, nil
}

// snapshotReferencesSessions reports whether any window, closed entry or history state of the layout
// belongs to one of the sessions.
func snapshotReferencesSessions(snapshot Snapshot, sessionIDs map[string]bool) bool {
	for _, window := range snapshot.Windows {
		if windowBelongsToSession(window, sessionIDs) {
			return true
		}
	}
	for _, entry := range snapshot.ClosedEntries {
		if slices.ContainsFunc(entry.Windows, func(window Window) bool {
			return windowBelongsToSession(window, sessionIDs)
		}) {
			return true
		}
	}
	return historyContainsDeletedSession(snapshot.History, sessionIDs)
}

func historyContainsDeletedSession(history History, sessionIDs map[string]bool) bool {
	for _, entries := range [][]HistoryEntry{history.Undo, history.Redo} {
		for _, entry := range entries {
			if stateContainsDeletedSession(entry.Before, sessionIDs) ||
				stateContainsDeletedSession(entry.After, sessionIDs) {
				return true
			}
		}
	}
	return false
}

func stateContainsDeletedSession(state State, sessionIDs map[string]bool) bool {
	for _, window := range state.Windows {
		if windowBelongsToSession(window, sessionIDs) {
			return true
		}
	}
	return false
}

func windowBelongsToSession(window Window, sessionIDs map[string]bool) bool {
	if window.App != sessionWindowApp {
		return false
	}
	return windowShowsSession(window, sessionIDs) || slices.ContainsFunc(window.NavStack, func(route RouteIntent) bool {
		return routeShowsSession(route, sessionIDs)
	})
}

func windowShowsSession(window Window, sessionIDs map[string]bool) bool {
	return sessionIDs[valueOrZero(window.InstanceKey)] || routeShowsSession(window.Route, sessionIDs)
}

// routeShowsSession reads the session of "/agents/<agent>/sessions/<id>" and of "/sessions/<id>". A route
// of a remote computer shows a session that this computer does not own.
func routeShowsSession(route RouteIntent, sessionIDs map[string]bool) bool {
	path := route.Pathname
	if rest, ok := strings.CutPrefix(path, agentRoutePrefix); ok {
		_, session, _ := strings.Cut(rest, "/")
		path = "/" + session
	}
	rest, ok := strings.CutPrefix(path, sessionEmptyRoutePath+"/")
	if !ok {
		return false
	}
	segment, _, _ := strings.Cut(rest, "/")
	sessionID, err := url.PathUnescape(segment)
	if err != nil || !sessionIDs[sessionID] {
		return false
	}
	computer, err := remoteRouteComputer(route)
	return err != nil || computer == ""
}

func removeDeletedSessionClosedEntries(snapshot *Snapshot, sessionIDs map[string]bool) bool {
	if len(snapshot.ClosedEntries) == 0 {
		return false
	}
	changed := false
	entries := make([]ClosedEntry, 0, len(snapshot.ClosedEntries))
	for _, entry := range snapshot.ClosedEntries {
		remaining := make([]Window, 0, len(entry.Windows))
		for _, window := range entry.Windows {
			if windowBelongsToSession(window, sessionIDs) {
				changed = true
				continue
			}
			remaining = append(remaining, window)
		}
		if len(remaining) == 0 {
			continue
		}

		entry.Windows = remaining
		entries = append(entries, pruneClosedEntry(entry))
	}
	if !changed {
		return false
	}
	snapshot.ClosedEntries = entries
	return true
}
