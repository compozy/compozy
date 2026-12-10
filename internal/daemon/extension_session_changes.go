package daemon

import (
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
)

func registerExtensionSessionChanges(sessions SessionManager, extensions *extensionpkg.Manager) {
	source, ok := sessions.(interface {
		extensionpkg.SessionChangedReader
		SetExtensionSessionCatalogObserver(func(session.CatalogEvent))
	})
	if ok {
		source.SetExtensionSessionCatalogObserver(func(event session.CatalogEvent) {
			extensions.QueueSessionChange(source, event)
		})
	}
}
