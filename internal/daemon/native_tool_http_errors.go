package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/compozy/compozy/internal/admission"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func nativeHTTPStatusToolError(id toolspkg.ToolID, err error, status int) error {
	if replaced, ok := errors.AsType[*store.SessionReplacedError](err); ok {
		return nativeSessionReplacedToolError(id, replaced)
	}
	if errors.Is(err, admission.ErrLocalExecutionDisabled) {
		result := toolspkg.NewToolError(
			admission.LocalExecutionDisabledCode,
			id,
			admission.LocalExecutionDisabledMessage,
			err,
		)
		result.HTTPStatus = http.StatusConflict
		result.PublicMessage = admission.LocalExecutionDisabledMessage
		return result
	}
	if errors.Is(err, admission.ErrStarting) {
		result := toolspkg.NewToolError(toolspkg.ErrorCode(admission.StartingCode), id,
			admission.ErrStarting.Error(), errors.Join(toolspkg.ErrToolUnavailable, err))
		result.HTTPStatus = http.StatusServiceUnavailable
		result.PublicMessage = admission.ErrStarting.Error()
		result.Retryable = true
		return result
	}
	if refusal, ok := errors.AsType[*session.MCPReloadError](err); ok {
		result := toolspkg.NewToolError(toolspkg.ErrorCode(session.MCPReloadFailedCode), id, refusal.Error(), err)
		result.HTTPStatus = http.StatusConflict
		result.PublicMessage = refusal.Error()
		result.Retryable = true
		result.ClientMessageID = refusal.ClientMessageID
		result.ProviderError = diagnostics.RedactAndBound(refusal.Cause.Error(), 2048)
		return result
	}
	if errors.Is(err, workspace.ErrWorkspaceRootMissing) {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeWorkspaceRootMissing,
			id,
			err.Error(),
			errors.Join(toolspkg.ErrToolNotFound, err),
		)
	}
	if errors.Is(err, store.ErrWorkspaceArchived) {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeWorkspaceArchived,
			id,
			err.Error(),
			errors.Join(toolspkg.ErrToolConflict, err),
		)
	}
	code := toolspkg.ErrorCodeBackendFailed
	cause := toolspkg.ErrToolBackendFailed
	reason := toolspkg.ReasonBackendUnhealthy
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
		code = toolspkg.ErrorCodeInvalidInput
		cause = toolspkg.ErrToolInvalidInput
		reason = toolspkg.ReasonConfigValidationFailed
	case http.StatusForbidden:
		code = toolspkg.ErrorCodeDenied
		cause = toolspkg.ErrToolDenied
		reason = toolspkg.ReasonPolicyDenied
	case http.StatusNotFound:
		code = toolspkg.ErrorCodeNotFound
		cause = toolspkg.ErrToolNotFound
		reason = toolspkg.ReasonToolUnknown
	case http.StatusConflict:
		code = toolspkg.ErrorCodeConflict
		cause = toolspkg.ErrToolConflict
		reason = toolspkg.ReasonConflictedID
	case http.StatusServiceUnavailable:
		code = toolspkg.ErrorCodeUnavailable
		cause = toolspkg.ErrToolUnavailable
		reason = toolspkg.ReasonDependencyMissing
	}
	return toolspkg.NewToolError(
		code,
		id,
		err.Error(),
		fmt.Errorf("%w: %w", cause, err),
		reason,
	)
}

func nativeSessionReplacedToolError(id toolspkg.ToolID, replaced *store.SessionReplacedError) error {
	const code = "session_replaced"
	result := toolspkg.NewToolError(code, id, replaced.Error(), errors.Join(toolspkg.ErrToolConflict, replaced))
	result.HTTPStatus = http.StatusConflict
	payload, marshalErr := json.Marshal(map[string]string{
		"code": code, "successor_session_id": replaced.SuccessorID,
	})
	if marshalErr == nil {
		return result.WithPartialResult(toolspkg.ToolResult{Structured: payload, Preview: code})
	}
	return result
}
