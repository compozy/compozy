package extensionpkg

import (
	"context"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// ExtensionToolCallTracker binds reverse Host API calls to one active tool invocation.
type ExtensionToolCallTracker interface {
	BeginExtensionToolCall(
		ctx context.Context,
		key InstanceKey,
		req toolspkg.ExtensionToolCallRequest,
	) (string, func(), error)
}

// WithExtensionToolCallTracker installs active-call correlation for extension-host tools.
func WithExtensionToolCallTracker(tracker ExtensionToolCallTracker) Option {
	return func(manager *Manager) {
		manager.toolCallTracker = tracker
	}
}
