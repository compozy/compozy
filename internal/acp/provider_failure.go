package acp

import (
	"errors"
	"fmt"
	execpkg "os/exec"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

// ProviderFailureKind classifies provider-facing failures into the recovery
// branches operators and agents need at the CLI/API boundary.
type ProviderFailureKind string

const (
	ProviderFailureMissingCLI       ProviderFailureKind = "missing_cli"
	ProviderFailureUnauthenticated  ProviderFailureKind = "not_authenticated"
	ProviderFailureInvalidModel     ProviderFailureKind = "invalid_model"
	ProviderFailureModelUnavailable ProviderFailureKind = "model_unavailable"
	ProviderFailurePermissionDenied ProviderFailureKind = "permission_denied"
	ProviderFailureRateLimited      ProviderFailureKind = "rate_limited"
	ProviderFailureTransient        ProviderFailureKind = "transient"
	// ProviderFailureContentPolicy reports a request that the provider refused for its content.
	ProviderFailureContentPolicy ProviderFailureKind = "content_policy"
)

// requestErrorQuotaExceededCode is the ACP code of a refused request over an exhausted quota. The
// extension protocol uses the same number with another meaning.
const requestErrorQuotaExceededCode = -32003

// ProviderFailureAction is the stable next action paired with a provider
// failure classification.
type ProviderFailureAction string

const (
	ProviderFailureActionInstallCLI        ProviderFailureAction = "install_cli"
	ProviderFailureActionLogin             ProviderFailureAction = "login"
	ProviderFailureActionBindSecret        ProviderFailureAction = "bind_secret"
	ProviderFailureActionInspect           ProviderFailureAction = "inspect"
	ProviderFailureActionChangeModel       ProviderFailureAction = "change_model"
	ProviderFailureActionRequestPermission ProviderFailureAction = "request_permission"
	ProviderFailureActionWait              ProviderFailureAction = "wait"
	ProviderFailureActionRetry             ProviderFailureAction = "retry"
	ProviderFailureActionNoRetry           ProviderFailureAction = "no_retry"
	// ProviderFailureActionUseFallback marks a refused pre-acceptance attempt after which
	// the session layer advances to the next configured route (never set by the classifier).
	ProviderFailureActionUseFallback ProviderFailureAction = "use_fallback"
	// ProviderFailureActionHandoff prescribes continuing a user session with another agent
	// or route after a post-acceptance prompt failure; decorated by the session owner
	// (never set by the classifier, which has no session type).
	ProviderFailureActionHandoff ProviderFailureAction = "handoff"
)

// ProviderFailureDiagnostic is the typed provider-specific recovery metadata
// embedded into redacted session failure summaries.
type ProviderFailureDiagnostic struct {
	Kind     ProviderFailureKind
	Action   ProviderFailureAction
	Guidance string
	// RetryAt is the reset time that the provider gave with a rate limit. Zero means unknown.
	RetryAt time.Time
}

type providerFailurePattern struct {
	kind     ProviderFailureKind
	action   ProviderFailureAction
	guidance string
	needles  []string
}

var providerFailurePatterns = []providerFailurePattern{
	{
		kind:     ProviderFailureInvalidModel,
		action:   ProviderFailureActionChangeModel,
		guidance: "choose a model configured for this provider",
		needles: []string{
			"invalid model",
			"unknown model",
			"model not found",
			"model does not exist",
			"unsupported model",
			"invalid model id",
		},
	},
	{
		kind:     ProviderFailureModelUnavailable,
		action:   ProviderFailureActionChangeModel,
		guidance: "choose an available model or refresh the provider model catalog",
		needles: []string{
			"model unavailable",
			"model is unavailable",
			"model not available",
			"model is not available",
			"unknown provider for model",
			"not available for this provider",
			"not available in your region",
		},
	},
}

// ProviderFailureDiagnosticFromError returns stable provider recovery metadata
// for known ACP/native-provider failure signals.
func ProviderFailureDiagnosticFromError(err error) (ProviderFailureDiagnostic, bool) {
	return providerFailureDiagnosticAt(err, time.Now())
}

// providerFailureDiagnosticAt classifies a failure that the provider reported at now. A relative
// reset time counts from now.
func providerFailureDiagnosticAt(err error, now time.Time) (ProviderFailureDiagnostic, bool) {
	diagnostic, ok := classifyProviderFailure(err)
	if !ok || diagnostic.Kind != ProviderFailureRateLimited {
		return diagnostic, ok
	}
	data, text := providerFailureEvidence(err)
	// The Codex CLI writes the reset time in the zone of its host, which is the host of the daemon.
	if at, known := authproviders.RetryAt(data, text, now.In(time.Local)); known {
		diagnostic.RetryAt = at
	}
	return diagnostic, true
}

// classifyProviderFailure uses this order: typed errors and codes, structured data that names the
// cause, the text, and last the structured data that only says that the request failed.
func classifyProviderFailure(err error) (ProviderFailureDiagnostic, bool) {
	if err == nil {
		return ProviderFailureDiagnostic{}, false
	}
	if errors.Is(err, execpkg.ErrNotFound) {
		return providerFailureDiagnosticFromClassification(authproviders.ClassifyError(err))
	}
	// ACP reserves -32000 for auth_required, so the code classifies even without auth wording.
	if IsAuthRequiredError(err) {
		return providerFailureDiagnosticFromClassification(authproviders.Classification{
			Kind:   authproviders.ProviderFailureNotAuthenticated,
			Action: authproviders.ProviderFailureActionLogin,
		})
	}
	if isQuotaExceededError(err) {
		return providerFailureDiagnosticFromClassification(authproviders.Classification{
			Kind:   authproviders.ProviderFailureRateLimited,
			Action: authproviders.ProviderFailureActionRetry,
		})
	}
	if negotiation, ok := errors.AsType[*NegotiationError](err); ok &&
		negotiation.Code == NegotiationCodeModelUnavailable && IsConfigurationRejection(err) {
		return providerFailureDiagnostic(
			ProviderFailureModelUnavailable,
			ProviderFailureActionChangeModel,
			"choose an available model or refresh the provider model catalog",
		), true
	}
	data, text := providerFailureEvidence(err)
	if classification, matched := authproviders.ClassifyRefusalData(data); matched {
		return providerFailureDiagnosticFromClassification(classification)
	}
	if diagnostic, matched := providerFailureDiagnosticFromText(text); matched {
		return diagnostic, true
	}
	if diagnostic, matched := providerAuthFailureDiagnosticFromText(text); matched {
		return diagnostic, true
	}
	if classification, matched := authproviders.ClassifyGeneralRefusalData(data); matched {
		return providerFailureDiagnosticFromClassification(classification)
	}
	return ProviderFailureDiagnostic{}, false
}

func isQuotaExceededError(err error) bool {
	reqErr, ok := errors.AsType[*acpsdk.RequestError](err)
	return ok && reqErr != nil && reqErr.Code == requestErrorQuotaExceededCode
}

// providerFailureEvidence returns the structured data of a provider error and its complete text.
func providerFailureEvidence(err error) (any, string) {
	if reqErr, ok := errors.AsType[*acpsdk.RequestError](err); ok && reqErr != nil {
		return requestErrorEvidence(reqErr)
	}
	return nil, err.Error()
}

func providerAuthFailureDiagnosticFromError(err error) (ProviderFailureDiagnostic, bool) {
	if errors.Is(err, execpkg.ErrNotFound) {
		return providerFailureDiagnosticFromClassification(authproviders.ClassifyError(err))
	}
	_, text := providerFailureEvidence(err)
	classification := authproviders.ClassifyProbeResult(
		compozyconfig.ProviderConfig{
			AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			Command:  defaultProviderLabel,
		},
		authproviders.ProbeOutcome{ExitCode: 1, Stderr: text},
		&authproviders.ProbeEnv{
			ProviderName: defaultProviderLabel,
			LookPath: func(string) (string, error) {
				return "/provider", nil
			},
		},
	)
	return providerFailureDiagnosticFromClassification(classification)
}

func providerAuthFailureDiagnosticFromText(text string) (ProviderFailureDiagnostic, bool) {
	if strings.TrimSpace(text) == "" {
		return ProviderFailureDiagnostic{}, false
	}
	return providerAuthFailureDiagnosticFromError(errors.New(text))
}

func providerFailureDiagnosticFromClassification(
	classification authproviders.Classification,
) (ProviderFailureDiagnostic, bool) {
	if classification.Kind == "" || classification.Kind == authproviders.ProviderFailureUnknown {
		return ProviderFailureDiagnostic{}, false
	}
	return providerFailureDiagnostic(
		ProviderFailureKind(classification.Kind),
		ProviderFailureAction(classification.Action),
		providerFailureGuidance(classification),
	), true
}

func providerFailureGuidance(classification authproviders.Classification) string {
	if classification.Kind == authproviders.ProviderFailureContentPolicy {
		return "the provider refused the content of this message, so change the message before you send it again"
	}
	switch classification.Action {
	case authproviders.ProviderFailureActionChangeModel:
		return "choose a model configured for this provider"
	case authproviders.ProviderFailureActionInstallCLI:
		return "install the provider CLI and retry"
	case authproviders.ProviderFailureActionLogin:
		return "run provider auth login for this provider"
	case authproviders.ProviderFailureActionBindSecret:
		return "bind the required provider credential and retry"
	case authproviders.ProviderFailureActionRetry:
		return "retry after the provider recovers"
	case authproviders.ProviderFailureActionNoRetry:
		return "inspect provider access before retrying"
	case authproviders.ProviderFailureActionInspect:
		return "inspect provider auth status output"
	default:
		return strings.TrimSpace(classification.Message)
	}
}

func providerFailureDiagnosticFromText(text string) (ProviderFailureDiagnostic, bool) {
	normalized := strings.ToLower(strings.TrimSpace(text))
	if normalized == "" {
		return ProviderFailureDiagnostic{}, false
	}
	for _, pattern := range providerFailurePatterns {
		if !providerTextContainsAny(normalized, pattern.needles...) {
			continue
		}
		return providerFailureDiagnostic(pattern.kind, pattern.action, pattern.guidance), true
	}
	return ProviderFailureDiagnostic{}, false
}

func providerFailureDiagnostic(
	kind ProviderFailureKind,
	action ProviderFailureAction,
	guidance string,
) ProviderFailureDiagnostic {
	return ProviderFailureDiagnostic{
		Kind:     kind,
		Action:   action,
		Guidance: strings.TrimSpace(guidance),
	}
}

func providerFailureDiagnosticSummary(err error, summary string, now time.Time) string {
	diagnostic, ok := providerFailureDiagnosticAt(err, now)
	if !ok {
		return summary
	}
	return diagnostic.Summary(summary)
}

// Summary attaches stable recovery metadata to the redacted failure text.
func (d ProviderFailureDiagnostic) Summary(summary string) string {
	trimmed := strings.TrimSpace(summary)
	if providerTextContainsAny(strings.ToLower(trimmed), "provider_failure_kind=") {
		return trimmed
	}
	metadata := fmt.Sprintf(
		"provider_failure_kind=%s; next_action=%s",
		strings.TrimSpace(string(d.Kind)),
		strings.TrimSpace(string(d.Action)),
	)
	if !d.RetryAt.IsZero() {
		metadata += "; " + providerFailureRetryAtKey + d.RetryAt.UTC().Format(time.RFC3339)
	}
	if guidance := strings.TrimSpace(d.Guidance); guidance != "" {
		metadata += "; guidance=" + guidance
	}
	if trimmed == "" {
		return metadata
	}
	return trimmed + "; " + metadata
}

func providerTextContainsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
