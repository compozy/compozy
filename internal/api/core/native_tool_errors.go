package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// NativeToolError preserves domain classifications at the native provider boundary.
func NativeToolError(id toolspkg.ToolID, err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if code := session.MoveErrorCode(err); code != "" {
		message := sanitizeNativeToolMessage(err.Error())
		refusal := toolspkg.NewToolError(toolspkg.ErrorCode(code), id, message, err)
		refusal.HTTPStatus, refusal.PublicMessage = http.StatusConflict, message
		return refusal
	}
	if replaced, ok := errors.AsType[*store.SessionReplacedError](err); ok {
		return nativeReplacedSessionError(id, err, replaced)
	}
	cause := err
	mapped := toolspkg.NewToolError(toolspkg.ErrorCodeBackendFailed, id, "",
		fmt.Errorf("%w: %w", toolspkg.ErrToolBackendFailed, err), toolspkg.ReasonBackendUnhealthy)
	if existing, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		// Specialized adapters already expose their domain outcome through a
		// specific code/reason or a structured partial result. Preserve that contract.
		if existing.PartialResult != nil || !genericNativeToolCode(existing.Code) ||
			!genericNativeToolReasons(existing.ReasonCodes) {
			return existing
		}
		cloned := *existing
		mapped = &cloned
		if existing.Err != nil {
			cause = existing.Err
		}
	} else if errors.Is(err, ErrSkillNotFound) {
		message := sanitizeNativeToolMessage(err.Error())
		skillError := toolspkg.NewToolError(toolspkg.ErrorCodeNotFound, id, message,
			fmt.Errorf("%w: %w", toolspkg.ErrToolNotFound, err))
		skillError.PublicMessage = message
		return skillError
	}
	cause = nativeToolDomainCause(cause)
	payload := ErrorPayloadForError(cause)
	if existing, ok := errors.AsType[*toolspkg.ToolError](err); ok && payload.Code == "" &&
		preserveUnclassifiedNativeError(existing, cause) {
		return existing
	}
	if payload.Code != "" && genericNativeToolCode(mapped.Code) {
		mapped.Code = toolspkg.ErrorCode(payload.Code)
		mapped.HTTPStatus = nativeDomainErrorStatus(cause)
		mapped.ReasonCodes = nil
		mapped.Retryable = payload.Retryable
		mapped.ClientMessageID = payload.ClientMessageID
		mapped.ProviderError = payload.ProviderError
		if err := setNativeRewindDetails(mapped, cause, payload.Details); err != nil {
			return err
		}
	}
	if mapped.ToolID == "" {
		mapped.ToolID = id
	}
	mapped.PublicMessage = nativePublicToolErrorMessage(mapped, payload.Code, payload.Error)
	mapped.Message = mapped.PublicMessage
	return mapped
}

func setNativeRewindDetails(mapped *toolspkg.ToolError, cause error, details map[string]string) error {
	if rewindCode(cause) == "" || len(details) == 0 {
		return nil
	}
	mapped.RemoteDetails = make(map[string]json.RawMessage, len(details))
	for key, value := range details {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		mapped.RemoteDetails[key] = encoded
	}
	return nil
}

func nativePublicToolErrorMessage(mapped *toolspkg.ToolError, code, fallback string) string {
	message := mapped.Message
	if message == "" || code != "" {
		message = fallback
	}
	if message == string(mapped.Code) {
		if readable := safeSessionToolErrorMessage(mapped.Code); readable != "" {
			message = readable
		}
	}
	return sanitizeNativeToolMessage(message)
}

func nativeReplacedSessionError(id toolspkg.ToolID, cause error, replaced *store.SessionReplacedError) error {
	const code = "session_replaced"
	result := toolspkg.NewToolError(code, id, replaced.Error(), errors.Join(toolspkg.ErrToolConflict, cause))
	result.HTTPStatus = http.StatusConflict
	result.PublicMessage = replaced.Error()
	successor, err := json.Marshal(replaced.SuccessorID)
	if err != nil {
		return result
	}
	result.RemoteDetails = map[string]json.RawMessage{successorSessionIDKey: successor}
	if existing, ok := errors.AsType[*toolspkg.ToolError](cause); ok && existing.PartialResult != nil {
		return withReplacementDetails(result, existing.PartialResult, successor)
	}
	payload, err := json.Marshal(map[string]string{"code": code, successorSessionIDKey: replaced.SuccessorID})
	if err != nil {
		return result
	}
	return result.WithPartialResult(toolspkg.ToolResult{Structured: payload, Preview: code})
}

func withReplacementDetails(
	result *toolspkg.ToolError, partial *toolspkg.ToolResult, successor json.RawMessage,
) *toolspkg.ToolError {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(partial.Structured, &payload); err != nil || payload == nil {
		return result.WithPartialResult(*partial)
	}
	payload[successorSessionIDKey] = successor
	encoded, err := json.Marshal(payload)
	if err != nil {
		return result.WithPartialResult(*partial)
	}
	merged := *partial
	merged.Structured = encoded
	return result.WithPartialResult(merged)
}

func preserveUnclassifiedNativeError(existing *toolspkg.ToolError, cause error) bool {
	return existing.Code != toolspkg.ErrorCodeBackendFailed && existing.Code != toolspkg.ErrorCodeConflict ||
		cause == toolspkg.ErrToolBackendFailed || cause == toolspkg.ErrToolConflict
}

func genericNativeToolReasons(reasons []toolspkg.ReasonCode) bool {
	for _, reason := range reasons {
		switch reason {
		case toolspkg.ReasonBackendUnhealthy, toolspkg.ReasonConflictedID,
			toolspkg.ReasonConfigValidationFailed, toolspkg.ReasonToolUnknown,
			toolspkg.ReasonDependencyMissing, toolspkg.ReasonSchemaInvalid:
		default:
			return false
		}
	}
	return true
}

func nativeToolDomainCause(err error) error {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return err
	}
	causes := joined.Unwrap()
	if len(causes) != 2 {
		return err
	}
	switch causes[0] {
	case toolspkg.ErrToolBackendFailed, toolspkg.ErrToolConflict, toolspkg.ErrToolInvalidInput,
		toolspkg.ErrToolNotFound, toolspkg.ErrToolUnavailable, toolspkg.ErrToolDenied:
		return causes[1]
	default:
		return err
	}
}

func genericNativeToolCode(code toolspkg.ErrorCode) bool {
	switch code {
	case toolspkg.ErrorCodeBackendFailed, toolspkg.ErrorCodeConflict, toolspkg.ErrorCodeInvalidInput,
		toolspkg.ErrorCodeNotFound, toolspkg.ErrorCodeUnavailable:
		return true
	default:
		return false
	}
}

func nativeDomainErrorStatus(err error) int {
	if WorktreeErrorCode(err) != "" {
		return StatusForWorktreeError(err)
	}
	for _, classify := range []func(error) int{
		StatusForSessionError, StatusForWorkspaceError, StatusForIngressError,
		StatusForLoopError, StatusForSettingsError,
	} {
		if status := classify(err); status != http.StatusInternalServerError {
			return status
		}
	}
	return http.StatusInternalServerError
}

// Unquoted paths may contain spaces. Conservatively redact through the next
// error-chain separator rather than exposing the remaining path components.
var nativeToolHostPath = regexp.MustCompile(
	`"(?:[A-Za-z]:[\\/]|\\\\|~/|/)[^"]*"|'(?:[A-Za-z]:[\\/]|\\\\|~/|/)[^']*'|(?:[A-Za-z]:[\\/]|\\\\|~/|/)[^:\r\n"'<>]*`,
)

func sanitizeNativeToolMessage(message string) string {
	message = diagnostics.Redact(message)
	message = nativeToolHostPath.ReplaceAllString(message, "[path]")
	return diagnostics.RedactAndBound(strings.TrimSpace(message), 2048)
}
