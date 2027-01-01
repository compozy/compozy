package cli

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/browser"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/nativeapps"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

func marshalStructuredPayload(args []string, payload any) ([]byte, bool) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, false
	}
	switch requestedOutputFormat(args) {
	case OutputJSON:
		return encoded, true
	case OutputJSONL:
		return append(encoded, '\n'), true
	default:
		return nil, false
	}
}

func marshalStructuredExecutionError(args []string, err error) ([]byte, bool) {
	if failure, ok := errors.AsType[*nativeapps.Error](err); ok {
		return marshalStructuredPayload(args, nativeapps.Result{Error: failure})
	}
	if limit, ok := errors.AsType[*browserLimitAPIError](err); ok {
		return marshalBrowserLimitError(args, limit)
	}
	if partial, ok := errors.AsType[*sideDeleteAPIError](err); ok {
		return marshalStructuredPayload(args, partial.payload)
	}
	if stale, ok := errors.AsType[*releaseCheckoutStale](err); ok {
		return marshalStructuredPayload(args, stale)
	}
	if panel, ok := errors.AsType[*sessionPanelAPIError](err); ok {
		return marshalStructuredPayload(args, panel.payload)
	}
	if refreshErr, ok := errors.AsType[*providerModelRefreshAPIError](err); ok {
		return marshalStructuredPayload(args, refreshErr.payload)
	}
	if payload, ok := marshalSkillExposureExecutionError(args, err); ok {
		return payload, true
	}
	if payload, ok := marshalMarketplaceSourceExecutionError(args, err); ok {
		return payload, true
	}
	if payload, ok := marshalSkillSourceExecutionError(args, err); ok {
		return payload, true
	}
	if profileErr, ok := errors.AsType[interface {
		error
		profileErrorPayload() contract.ProfileErrorPayload
	}](err); ok {
		return marshalProfileExecutionError(args, profileErr.profileErrorPayload())
	}
	if appErr, ok := errors.AsType[*appCommandError](err); ok {
		return marshalAppCommandExecutionError(args, appErr)
	}
	if extensionErr, ok := errors.AsType[interface {
		error
		extensionOperationErrorPayload() contract.ExtensionOperationErrorPayload
	}](err); ok {
		return marshalExtensionOperationExecutionError(args, extensionErr.extensionOperationErrorPayload())
	}
	if validationErr, ok := errors.AsType[interface {
		error
		extensionValidationErrorPayload() contract.ExtensionValidationErrorPayload
	}](err); ok {
		return marshalExtensionValidationExecutionError(args, validationErr.extensionValidationErrorPayload())
	}
	if windowManagerErr, ok := errors.AsType[interface {
		error
		windowManagerErrorPayload() contract.WindowManagerErrorPayload
	}](err); ok {
		return marshalWindowManagerExecutionError(args, windowManagerErr.windowManagerErrorPayload())
	}
	if worktreeRemovalErr, ok := errors.AsType[interface {
		error
		worktreeRemovalErrorPayload() contract.WorktreeRemovalRefusalPayload
	}](err); ok {
		return marshalWorktreeRemovalExecutionError(args, worktreeRemovalErr.worktreeRemovalErrorPayload())
	}
	if goalErr, ok := errors.AsType[*goalCommandAPIError](err); ok {
		return marshalGoalCommandExecutionError(args, goalErr)
	}
	if terminalErr, ok := errors.AsType[interface {
		error
		TerminalErrorEnvelope() contract.TerminalErrorResponse
	}](err); ok {
		return marshalTerminalExecutionError(args, terminalErr.TerminalErrorEnvelope())
	}
	if deriveErr, ok := errors.AsType[*sessionDeriveAPIError](err); ok {
		return marshalSessionDeriveExecutionError(args, deriveErr.sessionDeriveErrorPayload())
	}
	if apiErr, ok := errors.AsType[interface {
		error
		errorPayload() contract.ErrorPayload
	}](err); ok {
		return marshalDaemonAPIExecutionError(args, apiErr.errorPayload())
	}
	return marshalLocalExecutionError(args, err)
}

type browserLimitPayload struct {
	Error     string            `json:"error"`
	Code      browser.ErrorCode `json:"code"`
	Message   string            `json:"message"`
	Scope     string            `json:"scope"`
	Limit     int               `json:"limit"`
	Awake     *int              `json:"awake,omitempty"`
	OwnTabIDs []string          `json:"own_tab_ids"`
}

func marshalBrowserLimitError(args []string, err *browserLimitAPIError) ([]byte, bool) {
	payload := err.limit
	payload.Error = err.payload.Error
	payload.Message = redactToolDiagnostic(payload.Message)
	if payload.OwnTabIDs == nil {
		payload.OwnTabIDs = []string{}
	}
	switch requestedOutputFormat(args) {
	case OutputJSON:
		return marshalStructuredPayload(args, payload)
	case OutputJSONL:
		return marshalStructuredPayload(args, struct {
			Type  string              `json:"type"`
			Error browserLimitPayload `json:"error"`
		}{Type: automationErrorKey, Error: payload})
	default:
		return marshalDaemonAPIExecutionError(args, err.payload)
	}
}

func marshalLocalExecutionError(args []string, err error) ([]byte, bool) {
	if terminalErr, ok := errors.AsType[*terminalpkg.Error](err); ok &&
		contract.IsTerminalErrorCode(contract.TerminalErrorCode(terminalErr.Code)) {
		return marshalTerminalExecutionError(args, terminalExecutionErrorPayload(terminalErr))
	}
	if !isStructuredAgentCommandError(err) {
		return marshalDiagnosticExecutionError(args, err)
	}

	return marshalAgentIdentityExecutionError(args, err)
}

func marshalAgentIdentityExecutionError(args []string, err error) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		payload, marshalErr := agentidentity.MarshalErrorJSON(err)
		if marshalErr != nil {
			return nil, false
		}
		return payload, true
	case OutputJSONL:
		payload, marshalErr := agentidentity.MarshalErrorJSONL(err)
		if marshalErr != nil {
			return nil, false
		}
		return payload, true
	default:
		return nil, false
	}
}

// marshalDiagnosticExecutionError gives an envelope to each error that has no richer payload, so a
// script can always decode the failure of a JSON command.
func marshalDiagnosticExecutionError(args []string, err error) ([]byte, bool) {
	format := requestedOutputFormat(args)
	if format != OutputJSON && format != OutputJSONL {
		return nil, false
	}
	if encoded, terminalError := marshalTerminalDiagnosticExecutionError(args, err); terminalError {
		return encoded, true
	}
	payload := localErrorPayload(err)
	if format == OutputJSON {
		return marshalStructuredPayload(args, payload)
	}
	return marshalStructuredPayload(args, struct {
		Type  string                `json:"type"`
		Error contract.ErrorPayload `json:"error"`
	}{Type: clientErrorKey, Error: payload})
}

func localErrorPayload(err error) contract.ErrorPayload {
	payload := contract.ErrorPayload{Error: diagnosticspkg.Redact(err.Error())}
	if item, ok := diagnosticspkg.ItemFromError(err); ok {
		payload.Code = item.Code
		payload.Diagnostic = &item
		return payload
	}
	if tool, ok := toolErrorResponseForError(err); ok && tool.Error.Code != "" {
		payload.Code = string(tool.Error.Code)
		return payload
	}
	switch {
	case errors.Is(err, context.Canceled):
		payload.Code = cliCanceledKey
	case errors.Is(err, context.DeadlineExceeded):
		payload.Code = cliTimeoutKey
	case cliExitCodeForError(err) == 2:
		payload.Code = "usage_error"
	case cliExitCodeForError(err) == agentidentity.ExitUnavailable:
		payload.Code = "unavailable"
	default:
		payload.Code = "command_failed"
	}
	return payload
}
