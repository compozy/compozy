package core

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

// StatusForToolError maps registry failures to stable transport statuses.
func StatusForToolError(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if validation, ok := errors.AsType[*toolspkg.ValidationError](err); ok && validation != nil {
		return http.StatusBadRequest
	}
	if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		// Remove this boundary translation in v0.8.8, after the v0.8.7 transition release.
		if slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonSessionRequired) {
			return http.StatusBadRequest
		}
		if strings.HasPrefix(string(toolErr.ToolID), "compozy__") && toolErr.PublicMessage == "" {
			if normalized, matched := errors.AsType[*toolspkg.ToolError](
				NativeToolError(toolErr.ToolID, err),
			); matched {
				toolErr = normalized
			}
		}
		if toolErr.HTTPStatus != 0 {
			return toolErr.HTTPStatus
		}
		return statusForToolCode(toolErr.Code, toolErr.ReasonCodes)
	}
	switch {
	case errors.Is(err, toolspkg.ErrToolInvalidInput):
		return http.StatusBadRequest
	case errors.Is(err, toolspkg.ErrToolNotFound):
		return http.StatusNotFound
	case errors.Is(err, toolspkg.ErrToolDenied):
		return http.StatusForbidden
	case errors.Is(err, toolspkg.ErrToolApprovalRequired):
		return http.StatusAccepted
	case errors.Is(err, toolspkg.ErrToolConflict):
		return http.StatusConflict
	case errors.Is(err, toolspkg.ErrToolUnavailable),
		errors.Is(err, toolspkg.ErrToolResultTooLarge):
		return http.StatusUnprocessableEntity
	case errors.Is(err, toolspkg.ErrToolResultPersistence):
		return http.StatusInsufficientStorage
	case errors.Is(err, toolspkg.ErrToolBackendFailed),
		errors.Is(err, toolspkg.ErrToolCanceled),
		errors.Is(err, toolspkg.ErrToolTimedOut):
		return http.StatusBadGateway
	case errors.Is(err, workspacepkg.ErrAgentNotAvailable):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

func statusForToolCode(code toolspkg.ErrorCode, reasons []toolspkg.ReasonCode) int {
	if status, ok := TerminalDomainStatus(terminalpkg.ErrorCode(code)); ok {
		return status
	}
	switch code {
	case toolspkg.ErrorCodeInvalidInput, toolspkg.ErrorCodeInvalidRequest:
		return http.StatusBadRequest
	case toolspkg.ErrorCodeNotFound, toolspkg.ErrorCodeWorktreeNotFound,
		toolspkg.ErrorCodeAgentInstanceNotFound:
		return http.StatusNotFound
	case toolspkg.ErrorCodeDenied:
		return http.StatusForbidden
	case toolspkg.ErrorCodeApprovalRequired:
		if hasToolReason(reasons, toolspkg.ReasonApprovalTokenExpired, toolspkg.ReasonApprovalTokenMismatch,
			toolspkg.ReasonApprovalTokenReplayed) {
			return http.StatusForbidden
		}
		return http.StatusAccepted
	case toolspkg.ErrorCodeConflict,
		toolspkg.ErrorCodeWorkspaceBusy, toolspkg.ErrorCodeWorkspaceArchived,
		toolspkg.ErrorCodeWorktreeNotReady,
		toolspkg.ErrorCodeWorktreeMissing,
		toolspkg.ErrorCodeWorktreeOperationInProgress,
		toolspkg.ErrorCodeWorktreeSessionActive,
		toolspkg.ErrorCodeSessionBusy,
		toolspkg.ErrorCodeSessionWorktreeConflict,
		toolspkg.ErrorCodeCompactionUnsupported,
		toolspkg.ErrorCodeSessionArchiveStopFailed,
		toolspkg.ErrorCodeSessionInLater,
		toolspkg.ErrorCodeSubagentLaterFollowsParent,
		toolspkg.ErrorCodeSessionLaterStopFailed,
		toolspkg.ErrorCodeAttentionRequiresAction,
		toolspkg.ErrorCodeSessionMessageHopLimit,
		toolspkg.ErrorCodeAgentInstanceStarting,
		toolspkg.ErrorCodeProviderDisabled:
		return http.StatusConflict
	case toolspkg.ErrorCodeSessionMessageRateLimited:
		return http.StatusTooManyRequests
	case toolspkg.ErrorCodeUnavailable,
		toolspkg.ErrorCodeResultTooLarge,
		toolspkg.ErrorCodeModelNotFound,
		toolspkg.ErrorCodeReasoningEffortUnsupported,
		toolspkg.ErrorCodeAgentNameReserved:
		return http.StatusUnprocessableEntity
	case toolspkg.ErrorCodeResultPersistenceFailed:
		return http.StatusInsufficientStorage
	case toolspkg.ErrorCodeBackendFailed, toolspkg.ErrorCodeCanceled, toolspkg.ErrorCodeTimedOut:
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

func hasToolReason(reasons []toolspkg.ReasonCode, want ...toolspkg.ReasonCode) bool {
	for _, reason := range reasons {
		if slices.Contains(want, reason) {
			return true
		}
	}
	return false
}

// respondToolError serializes stable tool errors without backend error text.
func (h *BaseHandlers) respondToolError(c *gin.Context, err error) {
	RespondToolError(c, err, h.MaskInternalErrors)
}

// RespondToolError serializes stable tool errors without backend error text.
func RespondToolError(c *gin.Context, err error, maskInternal bool) {
	status := StatusForToolError(err)
	response := ToolErrorResponseForError(err, status, maskInternal)
	c.JSON(FailureStatus(c, status, err), response)
}

// ToolErrorResponseForError builds the stable tool error response payload.
func ToolErrorResponseForError(err error, status int, maskInternal bool) contract.ToolErrorResponse {
	if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); ok &&
		strings.HasPrefix(string(toolErr.ToolID), "compozy__") && toolErr.PublicMessage == "" {
		err = NativeToolError(toolErr.ToolID, err)
	}
	payload := contract.ToolErrorPayload{
		Code:    toolspkg.ErrorCodeBackendFailed,
		Message: http.StatusText(status),
	}
	if err == nil {
		payload.Code = toolErrorCodeForStatus(status)
		payload.Message = http.StatusText(status)
	} else if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		payload.Code = toolErr.Code
		payload.InputSchema = toolErr.InputSchema
		payload.Retryable = toolErr.Retryable
		payload.ClientMessageID = toolErr.ClientMessageID
		payload.ProviderError = toolErr.ProviderError
		payload.ToolID = toolErr.ToolID
		payload.ReasonCodes = append([]toolspkg.ReasonCode(nil), toolErr.ReasonCodes...)
		payload.Message = safeToolErrorMessage(status, toolErr.Code, payload.ReasonCodes)
		if toolErr.PublicMessage != "" {
			payload.Message = toolErr.PublicMessage
		}
		if toolErr.Code == toolspkg.ErrorCodeInvalidRequest ||
			(toolErr.Code == toolspkg.ErrorCodeSessionMessageRateLimited && strings.TrimSpace(toolErr.Message) != "") {
			// The daemon composes both messages; the rate limit names the budget and when to retry.
			payload.Message = toolErr.Message
		}
		payload.Layer = toolErrorLayer(toolErr.ReasonCodes)
		payload.Details = toolFailureDetails(err, toolErr)
		if slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonSessionRequired) {
			payload.Code = toolspkg.ErrorCodeInvalidInput
			payload.ReasonCodes = []toolspkg.ReasonCode{toolspkg.ReasonSchemaInvalid}
			payload.Message = "invalid tool request"
			payload.Layer = ""
			if payload.Details == nil {
				payload.Details = make(map[string]json.RawMessage)
			}
			payload.Details[contract.ToolOperatorRecoveryDetailKey] = json.RawMessage(
				`"Pass a session with --session, or call this tool from a session. In v0.8.8 this error changes to tool_denied / session_required."`,
			)
		}
		if toolErr.PartialResult != nil {
			partial := *toolErr.PartialResult
			payload.PartialResult = &partial
		}
	} else {
		payload = untypedToolErrorPayload(err, status)
	}
	if maskInternal && status >= http.StatusInternalServerError &&
		payload.Code != toolspkg.ErrorCodeResultPersistenceFailed {
		payload.Message = http.StatusText(status)
		if payload.Code == rewindRestoreFailed || payload.Code == rewindOutcomeUnknown {
			payload.Message = rewindRefusals[string(payload.Code)].message
		}
	}
	if strings.TrimSpace(payload.Message) == "" {
		payload.Message = http.StatusText(status)
	}
	return contract.ToolErrorResponse{Error: payload}
}

// untypedToolErrorPayload describes a registry failure without a ToolError.
func untypedToolErrorPayload(err error, status int) contract.ToolErrorPayload {
	if status == http.StatusNotFound && errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		return contract.ToolErrorPayload{
			Code:    toolspkg.ErrorCodeAgentNotFound,
			Message: "The agent of this request does not exist. " + agentListGuidance,
		}
	}
	payload := contract.ToolErrorPayload{Code: toolErrorCodeForStatus(status)}
	if reason, ok := toolspkg.ReasonOf(err); ok {
		payload.ReasonCodes = []toolspkg.ReasonCode{reason}
		payload.Layer = toolErrorLayer(payload.ReasonCodes)
	}
	payload.Message = safeToolErrorMessage(status, payload.Code, payload.ReasonCodes)
	return payload
}

func toolFailureDetails(err error, toolErr *toolspkg.ToolError) map[string]json.RawMessage {
	details := contract.ToolOperatorFailureDetails(toolErr.Operator)
	if len(toolErr.RemoteDetails) > 0 {
		if details == nil {
			details = make(map[string]json.RawMessage, len(toolErr.RemoteDetails))
		}
		maps.Copy(details, toolErr.RemoteDetails)
	}
	if terminalErr, terminal := errors.AsType[*terminalpkg.Error](err); terminal &&
		contract.IsTerminalErrorCode(contract.TerminalErrorCode(terminalErr.Code)) {
		for key, value := range contract.TerminalErrorToolDetailsFromDomain(terminalErr) {
			if details == nil {
				details = make(map[string]json.RawMessage)
			}
			details[key] = value
		}
	}
	return details
}

func safeToolErrorMessage(status int, code toolspkg.ErrorCode, reasons []toolspkg.ReasonCode) string {
	if slices.Contains(reasons, toolspkg.ReasonSessionRequired) {
		return "tool requires a session"
	}
	if message := safeSessionToolErrorMessage(code); message != "" {
		return message
	}
	switch code {
	case toolspkg.ErrorCodeNotFound:
		if slices.Contains(reasons, toolspkg.ReasonConfigPathNotFound) {
			return "config path not found"
		}
		if slices.Contains(reasons, toolspkg.ReasonSkillResourceNotFound) {
			return "skill resource not found"
		}
		return "tool not found"
	case toolspkg.ErrorCodeConflict:
		return "tool conflict"
	case toolspkg.ErrorCodeUnavailable:
		return "tool unavailable"
	case toolspkg.ErrorCodeDenied:
		return "tool invocation denied"
	case toolspkg.ErrorCodeApprovalRequired:
		return "tool approval required"
	case toolspkg.ErrorCodeInvalidInput, toolspkg.ErrorCodeInvalidRequest:
		if slices.Contains(reasons, toolspkg.ReasonSkillDefinitionInvalid) {
			return "skill definition is invalid"
		}
		return "invalid tool request"
	case toolspkg.ErrorCodeModelNotFound:
		return "provider model not found"
	case toolspkg.ErrorCodeReasoningEffortUnsupported:
		return "reasoning effort unsupported"
	case toolspkg.ErrorCodeResultTooLarge:
		return "tool result too large"
	case toolspkg.ErrorCodeResultPersistenceFailed:
		return "tool result could not be retained"
	case toolspkg.ErrorCodeCanceled:
		return "tool call canceled"
	case toolspkg.ErrorCodeTimedOut:
		return "tool call timed out"
	case toolspkg.ErrorCodeBackendFailed:
		return "tool backend failed"
	default:
		message := http.StatusText(status)
		if strings.TrimSpace(message) == "" {
			return "tool request failed"
		}
		return message
	}
}

func toolErrorCodeForStatus(status int) toolspkg.ErrorCode {
	switch status {
	case http.StatusBadRequest:
		return toolspkg.ErrorCodeInvalidInput
	case http.StatusNotFound:
		return toolspkg.ErrorCodeNotFound
	case http.StatusForbidden:
		return toolspkg.ErrorCodeDenied
	case http.StatusAccepted:
		return toolspkg.ErrorCodeApprovalRequired
	case http.StatusConflict:
		return toolspkg.ErrorCodeConflict
	case http.StatusUnprocessableEntity:
		return toolspkg.ErrorCodeUnavailable
	case http.StatusInsufficientStorage:
		return toolspkg.ErrorCodeResultPersistenceFailed
	default:
		return toolspkg.ErrorCodeBackendFailed
	}
}

func toolErrorLayer(reasons []toolspkg.ReasonCode) string {
	for _, reason := range reasons {
		switch reason {
		case toolspkg.ReasonSourceDisabled,
			toolspkg.ReasonMCPAuthUnconfigured,
			toolspkg.ReasonMCPAuthRequired,
			toolspkg.ReasonMCPAuthExpired,
			toolspkg.ReasonMCPAuthInvalid,
			toolspkg.ReasonMCPAuthRefreshFailed:
			return "source_policy"
		case toolspkg.ReasonSessionRequired:
			return "session_scope"
		case toolspkg.ReasonSessionDenied:
			return "session_lineage"
		case toolspkg.ReasonPolicyDenied, toolspkg.ReasonVisibilityDenied:
			return "registry_policy"
		case toolspkg.ReasonHookDenied:
			return "hook"
		case toolspkg.ReasonApprovalRequired,
			toolspkg.ReasonApprovalUnreachable,
			toolspkg.ReasonApprovalTimedOut,
			toolspkg.ReasonApprovalCanceled,
			toolspkg.ReasonApprovalTokenMissing,
			toolspkg.ReasonApprovalTokenExpired,
			toolspkg.ReasonApprovalTokenMismatch,
			toolspkg.ReasonApprovalTokenReplayed:
			return "approval"
		case toolspkg.ReasonBackendUnhealthy,
			toolspkg.ReasonBackendNotExecutable,
			toolspkg.ReasonConflictedID,
			toolspkg.ReasonConflictedSanitizedName:
			return "availability"
		}
	}
	return ""
}

func safeSessionToolErrorMessage(code toolspkg.ErrorCode) string {
	switch code {
	case toolspkg.ErrorCodeSessionBusy:
		return "session is busy"
	case toolspkg.ErrorCodeWorktreeNotFound:
		return "worktree not found"
	case toolspkg.ErrorCodeWorktreeNotReady:
		return "worktree is not ready"
	case toolspkg.ErrorCodeWorktreeMissing:
		return "worktree checkout is missing"
	case toolspkg.ErrorCodeWorktreeOperationInProgress:
		return "worktree operation is in progress"
	case toolspkg.ErrorCodeWorktreeSessionActive:
		return "worktree has an active session"
	case toolspkg.ErrorCodeSessionWorktreeConflict:
		return "session worktree binding changed; refresh the session and retry"
	case toolspkg.ErrorCodeSessionMessageHopLimit:
		return "Message chain limit reached (8 hops). Ask the operator to continue."
	case toolspkg.ErrorCodeSessionMessageRateLimited:
		return "Message rate limit reached. Send fewer, milestone-level messages."
	case toolspkg.ErrorCodeCompactionUnsupported:
		return "session compaction is unsupported"
	case toolspkg.ErrorCodeSessionArchiveStopFailed:
		return "session could not be stopped before archiving"
	case toolspkg.ErrorCodeSessionInLater:
		return "session is in Later; bring it back first"
	case toolspkg.ErrorCodeSubagentLaterFollowsParent:
		return "subagent sessions move to Later with their parent"
	case toolspkg.ErrorCodeSessionLaterStopFailed:
		return "session could not be stopped before moving to Later"
	case toolspkg.ErrorCodeAttentionRequiresAction:
		return "session still needs an answer, a sign-in, or a stop before it can be marked as seen"
	case toolspkg.ErrorCodeAgentInstanceNotFound:
		return "No instance exists for this agent in this scope."
	case toolspkg.ErrorCodeAgentInstanceStarting:
		return "The instance has no main session yet."
	}
	return ""
}
