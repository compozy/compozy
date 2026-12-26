package windowmanager

import (
	"fmt"
	"strings"
)

// Saved layout resources can predate the current app IDs.
func migrateLayoutApps(document LayoutDocument) LayoutDocument {
	if document.Version != PreviousSnapshotVersion && document.Version != SnapshotVersion {
		return document
	}
	if document.Version == SnapshotVersion {
		found := false
		for _, window := range document.Windows {
			if _, retired := RetiredApp(window.App); retired || window.App == automationsApp {
				found = true
				break
			}
		}
		if !found {
			return document
		}
	}
	document = cloneLayoutDocument(document)
	document.Version = SnapshotVersion
	migrateSavedWindows(document.Windows, nil)
	return document
}

func migrateLayoutCommand(request CommandRequest) CommandRequest {
	if c, ok := request.Payload.(ReplaceLayoutCommand); ok {
		c.Document = migrateLayoutApps(c.Document)
		request.Payload = c
	}
	return request
}

func (m *Manager) validateOpenApp(payload Command) error {
	command, opening := payload.(OpenWindowCommand)
	if opening && m.registeredApp != nil && !m.registeredApp(strings.TrimSpace(command.Window.App)) {
		return fmt.Errorf("unregistered window app %q: %w", command.Window.App, ErrInvalidCommand)
	}
	return nil
}

// Restore every saved route before the command catalog discards unknown applications.
func migrateSavedWindows(windows map[WindowID]Window, closed []ClosedEntry) {
	for id, window := range windows {
		windows[id] = rewriteRetiredWindow(window)
	}
	for _, entry := range closed {
		for i, window := range entry.Windows {
			entry.Windows[i] = rewriteRetiredWindow(window)
		}
	}
}
