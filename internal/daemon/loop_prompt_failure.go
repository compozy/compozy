package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
)

// loopProviderFailureKind reads the class that ACP attached to a prompt failure. A text without that
// metadata goes through the same provider classifier.
func loopProviderFailureKind(eventError string) acp.ProviderFailureKind {
	diagnostic, ok := acp.ProviderFailureDiagnosticFromSummary(eventError)
	if !ok {
		diagnostic, ok = acp.ProviderFailureDiagnosticFromError(errors.New(eventError))
	}
	if !ok {
		return ""
	}
	return diagnostic.Kind
}

// classifyProviderEventErrorCode maps a provider failure to a public Loop reason code. The provider
// class decides the limit and sign-in codes. The text rules decide the codes that have no class.
func classifyProviderEventErrorCode(eventError string) string {
	kind := loopProviderFailureKind(eventError)
	normalized := strings.ToLower(eventError)
	switch {
	case kind == acp.ProviderFailureRateLimited, strings.Contains(normalized, "quota"):
		return "quota_exceeded"
	case kind == acp.ProviderFailureUnauthenticated,
		strings.Contains(normalized, "authenticate"),
		strings.Contains(normalized, "unauthorized"),
		strings.Contains(normalized, "oauth"),
		strings.Contains(normalized, "forbidden"),
		strings.Contains(normalized, "access token"),
		strings.Contains(normalized, "auth token"),
		strings.Contains(normalized, "authentication token"),
		strings.Contains(normalized, "api token"),
		strings.Contains(normalized, "bearer token"),
		strings.Contains(normalized, "token expired"),
		strings.Contains(normalized, "expired token"),
		strings.Contains(normalized, "token refresh"),
		strings.Contains(normalized, "refresh token"):
		return "provider_auth_failure"
	case strings.Contains(normalized, daemonTimeoutKey),
		strings.Contains(normalized, "deadline"):
		return daemonTimeoutKey
	case strings.Contains(normalized, "disconnect"),
		strings.Contains(normalized, "connection"),
		strings.Contains(normalized, "transport"),
		strings.Contains(normalized, "eof"):
		return "transport_failure"
	default:
		return "provider_error"
	}
}

func evaluatePromptProviderFailure(
	promptFailure *store.SessionFailure,
	eventError string,
	stopReason acp.PromptStopReason,
) error {
	if promptFailure != nil {
		code := string(promptFailure.Kind)
		if promptFailure.Kind == store.FailurePrompt {
			classified := classifyProviderEventErrorCode(eventError + " " + promptFailure.Summary)
			if classified != "provider_error" {
				code = classified
			}
		}
		if code == "" {
			code = "provider_failure"
		}
		cause := promptFailure.Summary
		if cause == "" {
			cause = "provider session failure"
		}
		return looppkg.NewSafeActionFailureError(
			fmt.Errorf("daemon: prompt session failure (%s): %s", code, cause),
			looppkg.NewActionFailure(
				code,
				cause,
				"check provider credentials, quota, or network connectivity",
			),
		)
	}

	if eventError != "" {
		code := classifyProviderEventErrorCode(eventError)
		return looppkg.NewSafeActionFailureError(
			fmt.Errorf("daemon: prompt provider error (%s): %s", code, eventError),
			looppkg.NewActionFailure(
				code,
				eventError,
				"check provider service status, quota, or credentials",
			),
		)
	}

	if stopReason == acp.PromptStopReasonCancelled {
		return looppkg.NewSafeActionFailureError(
			fmt.Errorf("daemon: prompt canceled: %w", context.Canceled),
			looppkg.NewActionFailure(
				string(store.FailureCanceled),
				"The worker prompt was canceled.",
				"Start a new run when you are ready to continue the work.",
			),
		)
	}

	if stopReason == acp.PromptStopReasonRefusal {
		return looppkg.NewSafeActionFailureError(
			errors.New("daemon: prompt model refusal"),
			looppkg.NewActionFailure(
				"model_refusal",
				"the model refused the prompt request",
				"adjust prompt parameters or safety boundaries",
			),
		)
	}

	return nil
}
