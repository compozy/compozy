package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"

	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	looppkg "github.com/compozy/compozy/internal/loop"

	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

// responseMessageError preserves the fixed sentence returned to API clients.
type responseMessageError string

func (e responseMessageError) Error() string { return string(e) }

const (
	personOnlyErrorCode            = "person_only"
	errorsInternalServerErrorValue = "internal server error"
	errorsUnknownErrorValue        = "unknown error"
	// Public repairs never echo the internal error chain or provider command.
	runtimeReselectionGuidance = "The current route rejected this session's runtime options. " +
		"Reselect this session's runtime to confirm its provider, model, reasoning effort, and ACP options, " +
		"then retry."
	nativeAgyPolicyGuidance = "Antigravity CLI cannot enforce the selected host permission policy. " +
		"Ask the operator to choose a runtime that enforces the intended policy; permissions were not widened."
	agentOptionGuidance = "The current route rejected ACP options from this session's agent definition. " +
		"Change the agent definition's ACP options for this route, then retry; reselecting the runtime cannot remove them."
	sessionModeGuidance = "The current route rejected the session mode chosen for this session's permission policy. " +
		"Choose a different permission policy or runtime for this session, then retry."
	nativeToolPolicyUnsupportedCode = "native_tool_policy_unsupported"
	sessionConfigOptionRejectedCode = "session_config_option_rejected"
)

func runtimeRefusalGuidance(err error) (code, message string, ok bool) {
	switch {
	case errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported):
		return nativeToolPolicyUnsupportedCode, nativeAgyPolicyGuidance, true
	case errors.Is(err, session.ErrAgentACPOptionRejected):
		return sessionConfigOptionRejectedCode, agentOptionGuidance, true
	case errors.Is(err, acp.ErrSessionModeRejected):
		// The policy chose the refused mode, so neither option repair applies.
		return sessionConfigOptionRejectedCode, sessionModeGuidance, true
	case errors.Is(err, acp.ErrSessionConfigOptionRejected):
		return sessionConfigOptionRejectedCode, runtimeReselectionGuidance, true
	default:
		return "", "", false
	}
}

type normalizedErrorStatus struct {
	status             int
	err                error
	maskInternalErrors bool
}

// ErrRequestBodyTooLarge is the shared transport sentinel for request bodies
// rejected by HTTP MaxBytesReader enforcement.
var ErrRequestBodyTooLarge = errors.New("request body too large")

// RespondError writes a transport error response, optionally masking internal error details.
func RespondError(c *gin.Context, status int, err error, maskInternalErrors bool) {
	respondErrorWithGuidance(c, status, err, maskInternalErrors, "")
}

func respondErrorWithGuidance(c *gin.Context, status int, err error, maskInternalErrors bool, guidance string) {
	recordServerError(c, normalizeErrorStatus(status, err, false).status, err)
	if c.Request != nil {
		ctx := c.Request.Context()
		if _, ok := remotehost.PrincipalFromContext(ctx); ok {
			err = remoteRequestError(ctx, err)
			if errors.Is(err, remotehost.ErrDeviceRevoked) || errors.Is(err, remotehost.ErrEntitlement) ||
				errors.Is(err, remotehost.ErrPlanRequired) || errors.Is(err, remotehost.ErrSessionExpired) {
				RespondRemoteError(c, err)
				return
			}
		}
	}
	status, err = requestErrorStatus(c, status, err)
	if c.Request != nil {
		if _, ok := AppTokenFromContext(c.Request.Context()); ok && errors.Is(err, remotehost.ErrDeviceRevoked) {
			RespondAppTokenError(c, err, true)
			return
		}
	}
	if respondProfileAdmissionError(c, err) {
		return
	}
	normalized := normalizeErrorStatus(status, err, maskInternalErrors)
	payload := errorPayloadForNormalizedStatus(normalized.status, normalized.err, normalized.maskInternalErrors)
	if guidance != "" && normalized.status != statusClientClosedRequest {
		payload.Error = guidance
	}
	setAdmissionRetryAfter(c, normalized)
	c.JSON(normalized.status, payload)
}

func requestErrorStatus(c *gin.Context, status int, err error) (int, error) {
	if errors.Is(err, remotehost.ErrDeviceRevoked) {
		return status, err
	}
	if errors.Is(err, context.Canceled) ||
		(c != nil && c.Request != nil && errors.Is(c.Request.Context().Err(), context.Canceled)) {
		return statusClientClosedRequest, context.Canceled
	}
	return status, err
}

// ErrorPayloadForError builds a redacted error payload for stream frames and other non-status envelopes.
func ErrorPayloadForError(err error) contract.ErrorPayload {
	message := errorsUnknownErrorValue
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = err.Error()
	}
	return errorPayloadForMessage(message, err)
}

// ErrorPayloadForStatus builds a redacted HTTP/UDS error payload for status.
func ErrorPayloadForStatus(status int, err error, maskInternalErrors bool) contract.ErrorPayload {
	normalized := normalizeErrorStatus(status, err, maskInternalErrors)
	return errorPayloadForNormalizedStatus(
		normalized.status,
		normalized.err,
		normalized.maskInternalErrors,
	)
}

func normalizeErrorStatus(status int, err error, maskInternalErrors bool) normalizedErrorStatus {
	if detail, ok := errors.AsType[*workspaceDetailResolutionError](err); ok {
		err = detail.cause
	}
	if session.MoveErrorCode(err) != "" {
		return normalizedErrorStatus{status: http.StatusConflict, err: err}
	}
	if errors.Is(err, context.Canceled) {
		return normalizedErrorStatus{status: statusClientClosedRequest, err: err}
	}
	if _, ok := errors.AsType[*session.RebindTimeoutError](err); ok {
		return normalizedErrorStatus{status: http.StatusGatewayTimeout, err: err, maskInternalErrors: false}
	}
	if isPromptStartRefusal(err) {
		return normalizedErrorStatus{status: http.StatusConflict, err: err}
	}
	if errors.Is(err, admission.ErrLocalExecutionDisabled) {
		return normalizedErrorStatus{status: http.StatusConflict, err: err}
	}
	if errors.Is(err, compozyconfig.ErrWorkspaceConfigInvalid) {
		status = http.StatusUnprocessableEntity
		maskInternalErrors = false
	}
	if maxBytesErr, ok := errors.AsType[*http.MaxBytesError](err); ok && maxBytesErr != nil {
		status = http.StatusRequestEntityTooLarge
		err = ErrRequestBodyTooLarge
		maskInternalErrors = false
	}
	if isAdmissionPause(err) {
		status = http.StatusServiceUnavailable
		maskInternalErrors = false
	}
	if errors.Is(err, remotehost.ErrDeviceRevoked) {
		status = http.StatusUnauthorized
		maskInternalErrors = false
	}
	switch {
	case status >= http.StatusInternalServerError && errors.Is(err, workspacepkg.ErrWorkspaceRootMissing):
		status = http.StatusGone
	case requestTimedOut(status, err):
		status = http.StatusGatewayTimeout
		err = &requestTimeoutError{cause: err, hideCause: maskInternalErrors}
		maskInternalErrors = false
	}
	return normalizedErrorStatus{
		status:             status,
		err:                err,
		maskInternalErrors: maskInternalErrors,
	}
}

func errorPayloadForNormalizedStatus(
	status int,
	err error,
	maskInternalErrors bool,
) contract.ErrorPayload {
	message := http.StatusText(status)
	refusalCode, refusalMessage, isRuntimeRefusal := runtimeRefusalGuidance(err)
	switch {
	case status == http.StatusUnprocessableEntity && isRuntimeRefusal:
		message = refusalMessage
	case status >= http.StatusInternalServerError && WorktreeErrorCode(err) != "":
		message = WorktreeErrorCode(err)
	case maskInternalErrors && status >= http.StatusInternalServerError:
		if strings.TrimSpace(message) == "" {
			message = errorsInternalServerErrorValue
		}
	case err != nil && strings.TrimSpace(err.Error()) != "":
		message = err.Error()
	case strings.TrimSpace(message) == "":
		message = errorsUnknownErrorValue
	}

	payload := errorPayloadForMessage(message, err)
	if status == http.StatusUnprocessableEntity && isRuntimeRefusal {
		payload.Code = refusalCode
	}
	if errors.Is(err, settingspkg.ErrProjectHookPublication) {
		if payload.Code == "" {
			payload.Code = settingspkg.ProjectHookPublicationFailedCode
		}
		if payload.Details == nil {
			payload.Details = make(map[string]string)
		}
		payload.Details["hook_publication"] = settingspkg.ProjectHookPublicationFailedCode
		payload.Error = strings.TrimSuffix(payload.Error, ".") + ". " + settingspkg.ProjectHookPublicationMessage
	}
	return payload
}

// StatusForSessionError maps session and workspace-domain errors to transport statuses.
func StatusForSessionError(err error) int {
	if session.MoveErrorCode(err) != "" {
		return http.StatusConflict
	}
	return statusForSessionError(err)
}

// StatusForWorkspaceError maps workspace-domain errors to transport statuses.
func StatusForWorkspaceError(err error) int {
	return statusForWorkspaceError(err)
}

func StatusForVaultError(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, vault.ErrSecretNotFound):
		return http.StatusNotFound
	case errors.Is(err, vault.ErrUnsupportedSecretRef),
		errors.Is(err, vault.ErrMissingSecret):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func StatusForResourceError(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, resources.ErrPermissionDenied),
		errors.Is(err, resources.ErrDirectMutationNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, resources.ErrConflict),
		errors.Is(err, resources.ErrSessionNotActive),
		errors.Is(err, resources.ErrStaleSourceVersion):
		return http.StatusConflict
	case errors.Is(err, resources.ErrPayloadTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, resources.ErrRateLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, resources.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, resources.ErrValidation),
		errors.Is(err, resources.ErrInvalidScopeBinding),
		errors.Is(err, resources.ErrCodecNotFound),
		errors.Is(err, resources.ErrCodecTypeMismatch):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ErrSkillNotFound is the sentinel for a missing skill.
var ErrSkillNotFound = errors.New("skill not found")

// ErrSkillValidation is the sentinel for skill request validation failures.
var ErrSkillValidation = errors.New("skill validation error")

// ErrSkillUnprocessable is the sentinel for semantically invalid skill layers.
var ErrSkillUnprocessable = errors.New("skill unprocessable")

// ErrAutomationValidation is the sentinel for automation request validation failures.
var ErrAutomationValidation = errors.New("automation validation error")

// ErrModelCatalogValidation is the sentinel for malformed model catalog requests.
var ErrModelCatalogValidation = errors.New("model catalog validation error")

// ErrModelCatalogUnavailable reports that the daemon model catalog surface is not configured.
var ErrModelCatalogUnavailable = errors.New("model catalog service unavailable")

// StatusForSkillError maps skill-domain errors to transport statuses.
func StatusForSkillError(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, ErrSkillNotFound):
		return http.StatusNotFound
	case errors.Is(err, ErrSkillValidation):
		return http.StatusBadRequest
	case errors.Is(err, ErrSkillUnprocessable):
		return http.StatusUnprocessableEntity
	case errors.Is(err, workspacepkg.ErrWorkspaceNotFound):
		return http.StatusNotFound
	case errors.Is(err, workspacepkg.ErrWorkspaceRootMissing):
		return http.StatusGone
	case errors.Is(err, workspacepkg.ErrWorkspaceResolverUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// NewAutomationValidationError wraps an automation validation failure with the shared sentinel.
func NewAutomationValidationError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrAutomationValidation, err)
}

// StatusForAutomationError maps automation-domain failures to transport statuses.
func StatusForAutomationError(err error) int {
	if errors.Is(err, store.ErrWorkspaceArchived) || errors.Is(err, admission.ErrLocalExecutionDisabled) {
		return http.StatusConflict
	}
	if err == nil {
		return http.StatusOK
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge
	}
	switch {
	case diagnosticCodeFromError(err) == "source_params_invalid":
		return http.StatusBadRequest
	case errors.Is(err, automationpkg.ErrJobExpired):
		return http.StatusConflict
	case errors.Is(err, automationpkg.ErrPrecheckNotApproved), errors.Is(err, automationpkg.ErrPrecheckPrivateAddress),
		errors.Is(err, automationpkg.ErrActionNotFound), errors.Is(err, automationpkg.ErrActionNeedsCheckMode),
		errors.Is(err, automationpkg.ErrInvalidRequiredRead),
		errors.Is(err, automationpkg.ErrInvalidScheduleTimezone),
		errors.Is(err, automationpkg.ErrInvalidScheduleTime),
		errors.Is(err, automationpkg.ErrInvalidExpiresAt):
		return http.StatusUnprocessableEntity
	case errors.Is(err, ErrAutomationValidation), errors.Is(err, automationpkg.ErrSuggestionScope):
		return http.StatusBadRequest
	case errors.Is(err, automationpkg.ErrDaemonLifecycleCommandBlocked):
		return http.StatusBadRequest
	case errors.Is(err, automationpkg.ErrListCursorInvalid):
		return http.StatusBadRequest
	case errors.Is(err, looppkg.ErrValidation):
		return http.StatusUnprocessableEntity
	case errors.Is(err, automationpkg.ErrWebhookSecretRequired):
		return http.StatusBadRequest
	case errors.Is(err, automationpkg.ErrWebhookEndpointInvalid):
		return http.StatusBadRequest
	case errors.Is(err, automationpkg.ErrDiscardedEventNotFound),
		errors.Is(err, automationpkg.ErrTriggerTargetInstanceNotFound),
		errors.Is(err, automationpkg.ErrJobNotFound),
		errors.Is(err, automationpkg.ErrSuggestionNotFound),
		errors.Is(err, automationpkg.ErrTriggerNotFound),
		errors.Is(err, automationpkg.ErrRunNotFound),
		errors.Is(err, automationpkg.ErrWebhookTriggerNotRegistered),
		errors.Is(err, automationpkg.ErrJobOverlayNotFound),
		errors.Is(err, automationpkg.ErrTriggerOverlayNotFound),
		errors.Is(err, workspacepkg.ErrWorkspaceNotFound),
		errors.Is(err, looppkg.ErrDefinitionNotFound):
		return http.StatusNotFound
	case errors.Is(err, automationpkg.ErrRunActive),
		errors.Is(err, automationpkg.ErrRunReservationConflict),
		errors.Is(err, automationpkg.ErrJobNameTaken),
		errors.Is(err, automationpkg.ErrSuggestionResolved), errors.Is(err, automationpkg.ErrSuggestionEqualSchedule),
		errors.Is(err, automationpkg.ErrSuggestionPendingCap),
		errors.Is(err, automationpkg.ErrTriggerNameTaken),
		errors.Is(err, automationpkg.ErrTriggerWebhookIDTaken),
		errors.Is(err, automationpkg.ErrConcurrencyLimitReached),
		errors.Is(err, automationpkg.ErrFireLimitReached),
		errors.Is(err, automationpkg.ErrDefinitionReadOnly),
		errors.Is(err, automationpkg.ErrOverlayRequiresConfigSource),
		errors.Is(err, automationpkg.ErrWebhookTriggerDisabled),
		errors.Is(err, automationpkg.ErrWebhookReplayDetected):
		return http.StatusConflict
	case errors.Is(err, automationpkg.ErrWebhookSignatureInvalid),
		errors.Is(err, automationpkg.ErrWebhookTimestampInvalid):
		return http.StatusUnauthorized
	case errors.Is(err, automationpkg.ErrManagerNotRunning):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// RespondOpenAIError writes an OpenAI-compatible error response envelope.
func RespondOpenAIError(c *gin.Context, status int, err error, maskInternalErrors bool) {
	recordServerError(c, normalizeErrorStatus(status, err, false).status, err)
	status, err = requestErrorStatus(c, status, err)
	normalized := normalizeErrorStatus(status, err, maskInternalErrors)
	status, err, maskInternalErrors = normalized.status, normalized.err, normalized.maskInternalErrors
	message := http.StatusText(status)
	switch {
	case maskInternalErrors && status >= http.StatusInternalServerError:
		if strings.TrimSpace(message) == "" {
			message = errorsInternalServerErrorValue
		}
	case err != nil && strings.TrimSpace(err.Error()) != "":
		message = err.Error()
	case strings.TrimSpace(message) == "":
		message = errorsUnknownErrorValue
	}
	message = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(message))
	c.JSON(status, contract.OpenAIErrorResponse{
		Error: contract.OpenAIErrorPayload{
			Message: message,
			Type:    openAIErrorTypeForStatus(status),
			Param:   nil,
			Code:    openAIErrorCodeForStatus(status),
		},
	})
}

func openAIErrorTypeForStatus(status int) string {
	if status >= http.StatusInternalServerError {
		return "server_error"
	}
	return "invalid_request_error"
}

const openAIInvalidRequestCode = "invalid_request"

func openAIErrorCodeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return openAIInvalidRequestCode
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusRequestEntityTooLarge:
		return "request_too_large"
	case http.StatusServiceUnavailable:
		return "service_unavailable"
	default:
		if status >= http.StatusInternalServerError {
			return "internal_error"
		}
		return "api_error"
	}
}
