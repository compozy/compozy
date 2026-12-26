package compozysdk

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	// CapabilitySessionSubscriber advertises session change notifications.
	CapabilitySessionSubscriber = "session.subscriber"
	// ExtensionServiceMethodSessionsChanged identifies an incoming session change.
	ExtensionServiceMethodSessionsChanged = "sessions/changed"
)

// SessionChangedNotification describes a session change for a subscriber.
type SessionChangedNotification = contracts.SessionChangedNotification

// SessionSubscriber registers a handler for at-most-once session change notifications.
func SessionSubscriber(
	extension *Extension,
	handler func(context.Context, ExtensionContext, SessionChangedNotification) error,
) error {
	if extension == nil || handler == nil {
		return NewInvalidParamsError("extension and session change handler are required", nil)
	}
	extension.mu.Lock()
	defer extension.mu.Unlock()
	if extension.initialized {
		return NewInvalidParamsError("extension registration is closed after initialize", nil)
	}
	method := ExtensionServiceMethodSessionsChanged
	if extension.handlers[method] != nil {
		return NewInvalidParamsError("sessions/changed is already registered", nil)
	}
	extension.handlers[method] = func(ctx context.Context, scope ExtensionContext, raw json.RawMessage) (any, error) {
		var frame SessionChangedNotification
		if err := json.Unmarshal(raw, &frame); err != nil {
			scope.Logf("decode session change: %v", err)
			return nil, NewInvalidParamsError("invalid session change notification", nil)
		}
		if err := handler(ctx, scope, frame); err != nil {
			scope.Logf("session change handler failed: %v", err)
			return nil, err
		}
		return nil, nil
	}
	extension.transport.Handle(method, extension.dispatch)
	extension.definition.Capabilities.Provides = normalizeStrings(append(
		extension.definition.Capabilities.Provides, CapabilitySessionSubscriber,
	))
	return nil
}
