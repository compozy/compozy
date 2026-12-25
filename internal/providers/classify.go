package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/providerauth"
)

// ProviderAuthState is the canonical provider authentication state.
type ProviderAuthState string

const (
	ProviderAuthStateAuthenticated     ProviderAuthState = "authenticated"
	ProviderAuthStateNeedsLogin        ProviderAuthState = "needs_login"
	ProviderAuthStateMissingCLI        ProviderAuthState = "missing_cli"
	ProviderAuthStateMissingCredential ProviderAuthState = "missing_credential"
	ProviderAuthStatePermissionDenied  ProviderAuthState = "permission_denied"
	ProviderAuthStateRateLimited       ProviderAuthState = "rate_limited"
	ProviderAuthStateTransient         ProviderAuthState = "transient"
	ProviderAuthStateNone              ProviderAuthState = "none"
	ProviderAuthStateUnknown           ProviderAuthState = "unknown"
)

// ProviderFailureKind identifies a classified provider failure bucket.
type ProviderFailureKind string

const (
	ProviderFailureNone       ProviderFailureKind = ""
	ProviderFailureCLIMissing ProviderFailureKind = "missing_cli"
	// #nosec G101 -- diagnostic enum value, not a credential.
	ProviderFailureCredentialUnresolved ProviderFailureKind = "credential_unresolved"
	ProviderFailureNotAuthenticated     ProviderFailureKind = "not_authenticated"
	ProviderFailurePermissionDenied     ProviderFailureKind = "permission_denied"
	ProviderFailureRateLimited          ProviderFailureKind = "rate_limited"
	ProviderFailureTransient            ProviderFailureKind = "transient"
	ProviderFailureUnknown              ProviderFailureKind = "unknown"
)

// ProviderFailureAction is the agent-facing recovery class for a provider failure.
type ProviderFailureAction string

const (
	ProviderFailureActionNone       ProviderFailureAction = ""
	ProviderFailureActionInstallCLI ProviderFailureAction = "install_cli"
	ProviderFailureActionLogin      ProviderFailureAction = "login"
	ProviderFailureActionBindSecret ProviderFailureAction = "bind_secret"
	ProviderFailureActionRetry      ProviderFailureAction = "retry"
	ProviderFailureActionInspect    ProviderFailureAction = "inspect"
	ProviderFailureActionNoRetry    ProviderFailureAction = "no_retry"
)

// ProviderAuthNoAuthRequiredMessage is the canonical no-auth provider status.
const ProviderAuthNoAuthRequiredMessage = "No auth required."

var providerTransientTransportNeedles = []string{
	"timeout",
	"timed out",
	"connection refused",
	"connection reset",
	"network is unreachable",
	"no such host",
	"enotfound",
	"temporary failure",
	"temporarily unavailable",
	"server error",
	"provider overloaded",
	"overloaded",
	"http 500",
	"status 500",
	"http 502",
	"status 502",
	"http 503",
	"status 503",
	"http 504",
	"status 504",
}

// ProbeOutcome is the redacted output from one provider auth status command.
type ProbeOutcome struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// Classification is one canonical provider-auth classifier result.
type Classification struct {
	State   ProviderAuthState
	Code    string
	Message string
	Kind    ProviderFailureKind
	Action  ProviderFailureAction
	// Unverified marks the native-CLI fallback that only says "run a probe for live status". It is
	// the one declared result a stored live verdict may replace; a resolver error is current and wins.
	Unverified bool
}

// ClassifyDeclared classifies provider readiness without executing a probe.
func ClassifyDeclared(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env *ProbeEnv,
) (Classification, error) {
	authMode := provider.EffectiveAuthMode()
	if authMode == compozyconfig.ProviderAuthModeNone {
		return Classification{
			State:   ProviderAuthStateNone,
			Message: ProviderAuthNoAuthRequiredMessage,
		}, nil
	}
	if provider.VertexEnabled() {
		return classifyVertexDeclared(ctx, provider, env)
	}
	if authMode == compozyconfig.ProviderAuthModeBoundSecret {
		statuses, err := CredentialStatuses(ctx, provider, env)
		if err != nil {
			return Classification{}, err
		}
		if missing, ok := firstMissingRequiredCredential(statuses); ok {
			return missingCredentialClassification(missing), nil
		}
		return Classification{
			State:   ProviderAuthStateAuthenticated,
			Message: "Required CompozyOS-managed provider credentials are present.",
		}, nil
	}
	nativeCLI, err := NativeCLIStatus(ctx, provider, env)
	if err != nil {
		return Classification{}, err
	}
	if nativeCLI != nil && strings.TrimSpace(nativeCLI.Error) != "" {
		return unknownClassification(errors.New(nativeCLI.Error)), nil
	}
	if nativeCLI != nil && nativeCLI.Command != "" && !nativeCLI.Present {
		return missingCLIClassification(env.Normalize().ProviderName, nativeCLI), nil
	}
	return Classification{
		State:      ProviderAuthStateUnknown,
		Code:       diagcontract.CodeProviderClassificationUnknown,
		Message:    "Provider owns authentication through its native CLI; run a provider auth probe for live status.",
		Kind:       ProviderFailureUnknown,
		Action:     ProviderFailureActionInspect,
		Unverified: true,
	}, nil
}

// ClassifyProbe classifies a live provider auth status command outcome.
func ClassifyProbe(
	provider compozyconfig.ProviderConfig,
	outcome ProbeOutcome,
	env *ProbeEnv,
) (state string, code string, message string) {
	result := ClassifyProbeResultContext(context.Background(), provider, outcome, env)
	return string(result.State), result.Code, result.Message
}

// ClassifyProbeResult returns the full canonical classifier result.
func ClassifyProbeResult(
	provider compozyconfig.ProviderConfig,
	outcome ProbeOutcome,
	env *ProbeEnv,
) Classification {
	return ClassifyProbeResultContext(context.Background(), provider, outcome, env)
}

// ClassifyProbeResultContext classifies a live probe with a cancelable command resolver.
func ClassifyProbeResultContext(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	outcome ProbeOutcome,
	env *ProbeEnv,
) Classification {
	authMode := provider.EffectiveAuthMode()
	if authMode == compozyconfig.ProviderAuthModeNone {
		return Classification{
			State:   ProviderAuthStateNone,
			Message: ProviderAuthNoAuthRequiredMessage,
		}
	}
	outcome.Stdout = RedactAuthProbeOutput(outcome.Stdout, 4096)
	outcome.Stderr = RedactAuthProbeOutput(outcome.Stderr, 4096)
	combined := strings.ToLower(outcome.Stdout + "\n" + outcome.Stderr)
	nativeCLI, classification, classified := classifyNativeCLIProbePrecondition(ctx, provider, env, authMode)
	if classified {
		return classification
	}
	if classification, classified := classifyProbeOutput(combined); classified {
		return classification
	}
	if outcome.Stdout == probeJSONNeedsLogin || outcome.Stderr == probeJSONNeedsLogin {
		return Classification{
			State:   ProviderAuthStateNeedsLogin,
			Code:    diagcontract.CodeProviderNotAuthenticated,
			Message: loginGuidance(),
			Kind:    ProviderFailureNotAuthenticated,
			Action:  ProviderFailureActionLogin,
		}
	}
	if outcome.ExitCode == 0 && outputLooksAuthenticated(outcome) {
		return Classification{
			State:   ProviderAuthStateAuthenticated,
			Message: "Provider status command completed successfully.",
		}
	}
	if nativeCLI != nil && nativeCLI.Command != "" && !nativeCLI.Present &&
		hasAny(combined, "not found on path", "not found", "not installed") {
		return missingCLIClassification(env.Normalize().ProviderName, nativeCLI)
	}
	return Classification{
		State:   ProviderAuthStateUnknown,
		Code:    diagcontract.CodeProviderClassificationUnknown,
		Message: unknownProbeMessage(outcome),
		Kind:    ProviderFailureUnknown,
		Action:  ProviderFailureActionInspect,
	}
}

func unknownProbeMessage(outcome ProbeOutcome) string {
	message := "Provider auth probe completed but CompozyOS could not classify the result."
	detail := strings.TrimSpace(outcome.Stderr)
	if detail == "" {
		detail = strings.TrimSpace(outcome.Stdout)
	}
	if detail == "" {
		return message
	}
	return message + " Output: " + diagnostics.RedactAndBound(detail, 1024)
}

func classifyNativeCLIProbePrecondition(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env *ProbeEnv,
	authMode compozyconfig.ProviderAuthMode,
) (*providerauth.NativeCLIStatus, Classification, bool) {
	if authMode != compozyconfig.ProviderAuthModeNativeCLI {
		return nil, Classification{}, false
	}
	nativeCLI, err := NativeCLIStatus(ctx, provider, env)
	if err != nil {
		return nil, unknownClassification(err), true
	}
	if nativeCLI != nil && strings.TrimSpace(nativeCLI.Error) != "" {
		return nativeCLI, unknownClassification(errors.New(nativeCLI.Error)), true
	}
	if nativeCLI != nil && nativeCLI.Command != "" && !nativeCLI.Present {
		return nativeCLI, missingCLIClassification(env.Normalize().ProviderName, nativeCLI), true
	}
	return nativeCLI, Classification{}, false
}

func classifyProbeOutput(combined string) (Classification, bool) {
	switch {
	case hasHTTPStatus(combined, "429") || hasAny(
		combined,
		"rate limit",
		"rate_limit",
		"too many requests",
		"quota exceeded",
		"quota exhausted",
		"quota reached",
		"quota_exhausted",
		"insufficient_quota",
		"usage limit",
		"usage_limit",
		"usagelimitexceeded",
		"session limit",
		"5-hour limit",
		"weekly limit",
		"cooling down",
		"resource has been exhausted",
		"out of credits",
		"spend cap",
	):
		return Classification{
			State:   ProviderAuthStateRateLimited,
			Code:    diagcontract.CodeProviderRateLimited,
			Message: "Provider auth probe was rate limited; retry later.",
			Kind:    ProviderFailureRateLimited,
			Action:  ProviderFailureActionRetry,
		}, true
	case hasHTTPStatus(combined, "403") || hasAny(
		combined,
		"forbidden",
		"permission denied",
		"access denied",
		"not entitled",
		"entitlement",
	):
		return Classification{
			State:   ProviderAuthStatePermissionDenied,
			Code:    diagcontract.CodeProviderPermissionDenied,
			Message: "Provider auth probe was denied by the provider.",
			Kind:    ProviderFailurePermissionDenied,
			Action:  ProviderFailureActionNoRetry,
		}, true
	case hasHTTPStatus(combined, "529") || hasAny(combined, providerTransientTransportNeedles...):
		return Classification{
			State:   ProviderAuthStateTransient,
			Code:    diagcontract.CodeProviderTransientFailure,
			Message: "Provider auth probe failed with a transient transport error.",
			Kind:    ProviderFailureTransient,
			Action:  ProviderFailureActionRetry,
		}, true
	case hasHTTPStatus(combined, "401") || hasAny(
		combined,
		"not logged in",
		"not authenticated",
		"unauthorized",
		"authentication required",
		"authentication failed",
		"login required",
		"invalid api key",
		"missing api key",
		"no api key",
		"expired token",
		"sign in again",
		"sign-in token",
	):
		return Classification{
			State:   ProviderAuthStateNeedsLogin,
			Code:    diagcontract.CodeProviderNotAuthenticated,
			Message: loginGuidance(),
			Kind:    ProviderFailureNotAuthenticated,
			Action:  ProviderFailureActionLogin,
		}, true
	}
	return Classification{}, false
}

// ClassifyError maps provider startup errors onto the canonical auth taxonomy when possible.
func ClassifyError(err error) Classification {
	if err == nil {
		return Classification{State: ProviderAuthStateAuthenticated}
	}
	if isProviderAuthCommandNotFound(err) {
		return Classification{
			State:   ProviderAuthStateMissingCLI,
			Code:    diagcontract.CodeProviderCLIMissing,
			Message: "Provider CLI is not installed or not available on PATH.",
			Kind:    ProviderFailureCLIMissing,
			Action:  ProviderFailureActionInstallCLI,
		}
	}
	return unknownClassification(err)
}

func outputLooksAuthenticated(outcome ProbeOutcome) bool {
	if outcome.Stdout == probeJSONUnknown || outcome.Stderr == probeJSONUnknown {
		return false
	}
	if outcome.Stdout == probeJSONAuthenticated || outcome.Stderr == probeJSONAuthenticated {
		return true
	}
	combined := strings.ToLower(strings.TrimSpace(outcome.Stdout + "\n" + outcome.Stderr))
	return combined == "" || hasAny(
		combined,
		"authenticated",
		"logged in",
		"login ok",
		"authorized",
	)
}

// hasHTTPStatus recognizes standalone status codes, excluding digits embedded in
// request IDs, model names, and paths that a provider may echo in an error.
func hasHTTPStatus(text, code string) bool {
	for token := range strings.FieldsFuncSeq(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_./-\\", r)
	}) {
		if strings.TrimRight(token, ".") == code {
			return true
		}
	}
	return false
}

func hasAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

// MissingCredentialClassification builds the canonical missing-credential classifier.
func MissingCredentialClassification(missing CredentialStatus) Classification {
	return missingCredentialClassification(missing)
}

func missingCredentialClassification(missing CredentialStatus) Classification {
	target := strings.TrimSpace(missing.TargetEnv)
	if target == "" {
		target = strings.TrimSpace(missing.Name)
	}
	message := "Required CompozyOS-managed provider credential is unresolved."
	if target != "" {
		message = fmt.Sprintf("Required CompozyOS-managed provider credential %q is unresolved.", target)
	}
	return Classification{
		State:   ProviderAuthStateMissingCredential,
		Code:    diagcontract.CodeProviderCredentialUnresolved,
		Message: message,
		Kind:    ProviderFailureCredentialUnresolved,
		Action:  ProviderFailureActionBindSecret,
	}
}

func missingCLIClassification(
	providerName string,
	nativeCLI *providerauth.NativeCLIStatus,
) Classification {
	action := ProviderFailureActionInstallCLI
	message := providerauth.StandaloneAgyCommandHint(providerName, nativeCLI)
	if message != "" {
		action = ProviderFailureActionInspect
	} else {
		message = providerauth.NativeCLIMissingMessage(providerName, nativeCLI)
	}
	return Classification{
		State:   ProviderAuthStateMissingCLI,
		Code:    diagcontract.CodeProviderCLIMissing,
		Message: message,
		Kind:    ProviderFailureCLIMissing,
		Action:  action,
	}
}

func loginGuidance() string {
	return "Provider is not authenticated; run its configured native login flow in a local terminal."
}

func unknownClassification(err error) Classification {
	message := "Provider auth status is unknown."
	if err != nil {
		message = diagnostics.RedactAndBound(err.Error(), 1024)
	}
	return Classification{
		State:   ProviderAuthStateUnknown,
		Code:    diagcontract.CodeProviderClassificationUnknown,
		Message: message,
		Kind:    ProviderFailureUnknown,
		Action:  ProviderFailureActionInspect,
	}
}
