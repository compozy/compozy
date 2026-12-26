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
			if _, found = RetiredApp(window.App); found {
				break
			}
		}
		if !found {
			return document
		}
	}
	document = cloneLayoutDocument(document)
	document.Version = SnapshotVersion
	for id, window := range document.Windows {
		document.Windows[id] = rewriteRetiredWindow(window)
	}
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
