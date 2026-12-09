package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func drainNativeSessionPromptEvents(ctx context.Context, events <-chan acp.AgentEvent) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, open := <-events:
			if !open {
				if err := ctx.Err(); err != nil {
					return err
				}
				return nativeSessionPromptIncompleteError()
			}
			switch event.Type {
			case acp.EventTypeDone:
				return nil
			case acp.EventTypeError:
				return nativeSessionPromptEventError(event)
			}
		}
	}
}

func nativeSessionPromptIncompleteError() error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeBackendFailed,
		toolspkg.ToolIDSessionPrompt,
		acp.ErrPromptStreamIncomplete.Error(),
		fmt.Errorf("%w: %w", toolspkg.ErrToolBackendFailed, acp.ErrPromptStreamIncomplete),
		toolspkg.ReasonBackendUnhealthy,
	)
}

func nativeSessionPromptEventError(event acp.AgentEvent) error {
	message := "session prompt ended with a runtime error"
	reason := toolspkg.ReasonBackendUnhealthy
	if event.Failure != nil && event.Failure.Kind == store.FailureProcess {
		message = "session prompt failed because the runtime process exited"
		reason = toolspkg.ReasonBackendDead
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeBackendFailed,
		toolspkg.ToolIDSessionPrompt,
		message,
		fmt.Errorf("%w: session prompt terminal error", toolspkg.ErrToolBackendFailed),
		reason,
	)
}
