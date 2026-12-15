package daemon

import (
	"context"
	"errors"
	"fmt"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) clarifyToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDClarify: {
			call:         n.clarify,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) clarify(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	broker := n.clarifyBroker()
	if broker == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "clarification broker is unavailable")
	}
	var input toolspkg.ClarifyQuestion
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	normalized, err := input.Normalize()
	if err != nil {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			req.ToolID,
			"clarification input is invalid",
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		)
	}
	if normalized.Mode == toolspkg.ClarifyModeNonblocking && (scope.RunID == "" || scope.Generation <= 0) {
		return toolspkg.ToolResult{}, nativeUnavailableError(
			req.ToolID,
			"nonblocking questions require a live session run",
		)
	}
	answer, err := broker.Ask(ctx, scope, normalized)
	if err != nil {
		switch {
		case errors.Is(err, toolspkg.ErrClarifyInvalid):
			return toolspkg.ToolResult{}, toolspkg.NewToolError(
				toolspkg.ErrorCodeInvalidInput, req.ToolID, "invalid clarification",
				fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err), toolspkg.ReasonSchemaInvalid,
			)
		case errors.Is(err, toolspkg.ErrClarifyPending):
			return toolspkg.ToolResult{}, toolspkg.NewToolError(
				toolspkg.ErrorCodeConflict,
				req.ToolID,
				"only one question request can be open per session. Wait for the current request to close.",
				err,
			)
		case errors.Is(err, toolspkg.ErrClarifyCanceled), errors.Is(err, context.Canceled):
			return toolspkg.ToolResult{}, fmt.Errorf("daemon: clarification canceled: %w", err)
		default:
			return toolspkg.ToolResult{}, fmt.Errorf("daemon: ask clarification: %w", err)
		}
	}
	return structuredResult(answer, clarifyPreview(answer))
}

func (n *daemonNativeTools) clarifyBroker() toolspkg.ClarifyBroker {
	if n == nil || n.deps == nil || n.deps.Clarify == nil {
		return nil
	}
	return n.deps.Clarify()
}

func clarifyPreview(answer toolspkg.ClarifyAnswer) string {
	switch {
	case answer.Pending:
		return "Question submitted. Continue independent work. If the user answers, you will receive a follow-up."
	case answer.Canceled:
		return "The user canceled the request. Do not assume answers or repeat the question."
	case len(answer.Answers) > 0:
		return fmt.Sprintf("Received %d answers in question order.", len(answer.Answers))
	case answer.Fallback:
		return "No clarification answer received before timeout."
	case answer.Choice != nil:
		return fmt.Sprintf("Clarification answered with choice %d.", *answer.Choice)
	case len(answer.ChoiceIndices) > 0:
		return fmt.Sprintf("Clarification answered with choices %v.", answer.ChoiceIndices)
	default:
		return "Clarification answered."
	}
}
