package extensionpkg

import (
	"context"
	"fmt"
)

// ExtensionActivationError reports an extension whose process did not start.
// Message is safe to show to a person or an agent.
type ExtensionActivationError struct {
	Cause   error
	Message string
}

func (e *ExtensionActivationError) Error() string { return e.Message }

func (e *ExtensionActivationError) Unwrap() error { return e.Cause }

// newActivationError builds the text while the secrets of the launch are still registered for redaction.
// A request that ended is not a failure of the extension.
func newActivationError(ctx context.Context, name string, cause error) error {
	if ctx.Err() != nil {
		return cause
	}
	return &ExtensionActivationError{
		Cause:   cause,
		Message: fmt.Sprintf("%s did not start: %s", name, safeExtensionFailure(cause)),
	}
}
