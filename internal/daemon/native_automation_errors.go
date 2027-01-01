package daemon

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"

	automationpkg "github.com/compozy/compozy/internal/automation"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func nativeAutomationToolError(id toolspkg.ToolID, err error) error {
	if cause, ok := errors.AsType[*source.Error](err); ok && cause.Code == "source_params_invalid" {
		return nativeAutomationValidationError(id, err)
	}
	switch {
	case errors.Is(err, automationpkg.ErrActionNeedsCheckMode), errors.Is(err, automationpkg.ErrActionNotFound):
		return nativeAutomationValidationError(id, err)
	case errors.Is(err, automationpkg.ErrPrecheckNotApproved):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodePrecheckNotApproved,
			id,
			automationpkg.ErrPrecheckNotApproved.Error(),
			err,
		)
	case errors.Is(err, automationpkg.ErrPrecheckPrivateAddress):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodePrecheckPrivateAddress,
			id,
			automationpkg.ErrPrecheckPrivateAddress.Error(),
			err,
		)
	case errors.Is(err, automationpkg.ErrJobExpired):
		return toolspkg.NewToolError(toolspkg.ErrorCode("automation_job_expired"), id, err.Error(), err)
	case errors.Is(err, store.ErrWorkspaceArchived), errors.Is(err, admission.ErrLocalExecutionDisabled):
		return nativeHTTPStatusToolError(id, err, http.StatusConflict)
	case err == nil:
		return nil
	case isAutomationNotFound(err):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeNotFound,
			id,
			err.Error(),
			fmt.Errorf("%w: %w", toolspkg.ErrToolNotFound, err),
			toolspkg.ReasonToolUnknown,
		)
	case errors.Is(err, automationpkg.ErrDefinitionReadOnly):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied,
			id,
			err.Error(),
			fmt.Errorf("%w: %w", toolspkg.ErrToolDenied, err),
			toolspkg.ReasonAutomationScopeForbidden,
		)
	case errors.Is(err, automationpkg.ErrSuggestionScope),
		errors.Is(err, automationpkg.ErrDaemonLifecycleCommandBlocked),
		errors.Is(err, automationpkg.ErrInvalidScheduleTime):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			id,
			err.Error(),
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonAutomationValidationFailed,
		)
	case errors.Is(err, automationpkg.ErrManagerNotRunning):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable,
			id,
			err.Error(),
			fmt.Errorf("%w: %w", toolspkg.ErrToolUnavailable, err),
			toolspkg.ReasonDependencyMissing,
		)
	case isAutomationConflict(err):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeConflict,
			id,
			err.Error(),
			fmt.Errorf("%w: %w", toolspkg.ErrToolConflict, err),
			toolspkg.ReasonAutomationValidationFailed,
		)
	case errors.Is(err, automationpkg.ErrJobNameTaken),
		errors.Is(err, automationpkg.ErrTriggerNameTaken),
		errors.Is(err, automationpkg.ErrTriggerWebhookIDTaken),
		errors.Is(err, automationpkg.ErrWebhookSecretRequired),
		errors.Is(err, automationpkg.ErrOverlayRequiresConfigSource),
		errors.Is(err, automationpkg.ErrListCursorInvalid):
		return nativeAutomationValidationError(id, err)
	default:
		return err
	}
}

func isAutomationNotFound(err error) bool {
	return errors.Is(err, automationpkg.ErrDiscardedEventNotFound) ||
		errors.Is(err, automationpkg.ErrJobNotFound) ||
		errors.Is(err, automationpkg.ErrSuggestionNotFound) ||
		errors.Is(err, automationpkg.ErrTriggerNotFound) ||
		errors.Is(err, automationpkg.ErrRunNotFound) ||
		errors.Is(err, automationpkg.ErrJobOverlayNotFound) ||
		errors.Is(err, automationpkg.ErrTriggerOverlayNotFound)
}

func isAutomationConflict(err error) bool {
	return errors.Is(err, automationpkg.ErrRunActive) ||
		errors.Is(err, automationpkg.ErrRunReservationConflict) ||
		errors.Is(err, automationpkg.ErrFireLimitReached) ||
		errors.Is(err, automationpkg.ErrSuggestionResolved) ||
		errors.Is(err, automationpkg.ErrSuggestionEqualSchedule) ||
		errors.Is(err, automationpkg.ErrSuggestionPendingCap) ||
		errors.Is(err, automationpkg.ErrConcurrencyLimitReached) ||
		errors.Is(err, automationpkg.ErrScheduledFireAlreadyClaimed)
}

func nativeAutomationValidationError(id toolspkg.ToolID, err error) error {
	for _, code := range []error{automationpkg.ErrActionNeedsCheckMode, automationpkg.ErrActionNotFound} {
		if errors.Is(err, code) {
			return toolspkg.NewToolError(toolspkg.ErrorCode(code.Error()), id, code.Error(), err)
		}
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		"automation validation failed",
		fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
		toolspkg.ReasonAutomationValidationFailed,
	)
}

func nativeAutomationScopeError(
	id toolspkg.ToolID,
	resource string,
	resourceID string,
	source automationpkg.JobSource,
) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeDenied,
		id,
		fmt.Sprintf("automation %s %q source %q is immutable by tools", resource, resourceID, source),
		toolspkg.ErrToolDenied,
		toolspkg.ReasonAutomationScopeForbidden,
	)
}
