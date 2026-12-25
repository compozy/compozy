package providers

import (
	"fmt"
	"strings"
)

const (
	// ProviderFailureInvalidModel reports a model that the provider does not know.
	ProviderFailureInvalidModel ProviderFailureKind = "invalid_model"
	// ProviderFailureContentPolicy reports a request that the provider refused for its content.
	ProviderFailureContentPolicy ProviderFailureKind = "content_policy"
	// ProviderFailureActionChangeModel asks for another model of the same provider.
	ProviderFailureActionChangeModel ProviderFailureAction = "change_model"
)

// codexConnectionErrors are the codexErrorInfo objects that carry an HTTP status.
var codexConnectionErrors = []string{
	"httpConnectionFailed",
	"responseStreamConnectionFailed",
	"responseStreamDisconnected",
	"responseTooManyFailedAttempts",
}

// ClassifyRefusalData classifies the structured data of a refused provider request. The Claude
// adapter sends errorKind, the Codex adapter sends codexErrorInfo, and OpenCode sends errorName.
// It matches only the classes that name the cause, so a caller can trust it before the error text.
// The result has a kind and an action, and no provider sign-in state.
func ClassifyRefusalData(data any) (Classification, bool) {
	fields, ok := data.(map[string]any)
	if !ok {
		return Classification{}, false
	}
	switch refusalText(fields["errorKind"]) {
	case "rate_limit":
		return rateLimitedRefusal(), true
	case "authentication_failed":
		return signInRefusal(), true
	case "model_not_found":
		return modelRefusal(), true
	}
	if refusalText(fields["errorName"]) == "provider.rate-limit" {
		return rateLimitedRefusal(), true
	}
	name, status := codexErrorClass(fields["codexErrorInfo"])
	switch {
	case name == "usageLimitExceeded", name == "rateLimitExceeded",
		strings.HasSuffix(name, "SpendLimitExceeded"), status == "429":
		return rateLimitedRefusal(), true
	case name == "unauthorized", status == "401":
		return signInRefusal(), true
	case name == "modelNotFound":
		return modelRefusal(), true
	case name == "cyberPolicy", name == "bioPolicy", name == "misalignmentPolicyViolation":
		return Classification{Kind: ProviderFailureContentPolicy, Action: ProviderFailureActionNoRetry}, true
	}
	return Classification{}, false
}

// ClassifyGeneralRefusalData classifies structured data that only says that the request failed.
// The adapters also send these classes when only the text names a limit, so a caller must classify
// the text first.
func ClassifyGeneralRefusalData(data any) (Classification, bool) {
	fields, ok := data.(map[string]any)
	if !ok {
		return Classification{}, false
	}
	transient := Classification{Kind: ProviderFailureTransient, Action: ProviderFailureActionRetry}
	switch refusalText(fields["errorKind"]) {
	case "server_error", "overloaded", "transport_lost":
		return transient, true
	}
	name, status := codexErrorClass(fields["codexErrorInfo"])
	if status != "" || name == "serverOverloaded" || name == "internalServerError" {
		return transient, true
	}
	return Classification{}, false
}

// codexErrorClass reads codexErrorInfo, which is a name or an object with one connection error.
// The status is "0" when a connection error has no HTTP status.
func codexErrorClass(info any) (name string, status string) {
	object, ok := info.(map[string]any)
	if !ok {
		return refusalText(info), ""
	}
	for _, connection := range codexConnectionErrors {
		detail, found := object[connection]
		if !found {
			continue
		}
		fields, isObject := detail.(map[string]any)
		if !isObject || fields["httpStatusCode"] == nil {
			return connection, "0"
		}
		return connection, fmt.Sprint(fields["httpStatusCode"])
	}
	return "", ""
}

func refusalText(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func rateLimitedRefusal() Classification {
	return Classification{Kind: ProviderFailureRateLimited, Action: ProviderFailureActionRetry}
}

func signInRefusal() Classification {
	return Classification{Kind: ProviderFailureNotAuthenticated, Action: ProviderFailureActionLogin}
}

func modelRefusal() Classification {
	return Classification{Kind: ProviderFailureInvalidModel, Action: ProviderFailureActionChangeModel}
}
