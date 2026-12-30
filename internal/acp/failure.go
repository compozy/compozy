package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

const (
	maxFailureSummaryBytes   = 2048
	requestErrorCanceledCode = -32800
)

// FailureError carries a typed lifecycle classification beside the wrapped ACP
// error so session orchestration can persist the failure without parsing text.
type FailureError struct {
	Kind    store.FailureKind
	Summary string
	Err     error
}

func (e *FailureError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return strings.TrimSpace(e.Summary)
}

func (e *FailureError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WrapFailure annotates err with a typed ACP/session failure classification.
func WrapFailure(kind store.FailureKind, summary string, err error) error {
	if err == nil {
		return nil
	}
	if existing, ok := errors.AsType[*FailureError](err); ok {
		// Preserve the original wrapper chain even for typed-nil FailureError matches.
		if existing == nil {
			return err
		}
		return err
	}
	if !store.ValidFailureKind(kind) {
		kind = failureKindForError(err, store.FailureUnknown)
	}
	summary = providerFailureDiagnosticSummary(err, failureDiagnosticSummary(summary, err.Error()), time.Now())
	return &FailureError{
		Kind:    kind,
		Summary: diagnostics.RedactAndBound(summary, maxFailureSummaryBytes),
		Err:     err,
	}
}

// FailureFromError extracts a redacted session failure from a typed or
// classifiable error.
func FailureFromError(err error, fallback store.FailureKind) (*store.SessionFailure, bool) {
	return failureFromErrorAt(err, fallback, time.Now())
}

func failureFromErrorAt(err error, fallback store.FailureKind, now time.Time) (*store.SessionFailure, bool) {
	if err == nil {
		return nil, false
	}
	if failureErr, ok := errors.AsType[*FailureError](err); ok && failureErr != nil {
		kind := failureErr.Kind
		if !store.ValidFailureKind(kind) {
			kind = store.FailureUnknown
		}
		failure := store.SessionFailure{
			Kind:       kind,
			ReasonCode: npxFailureReason(err),
			Summary: diagnostics.RedactAndBound(
				providerFailureDiagnosticSummary(
					err,
					firstTrimmedNonEmpty(failureErr.Summary, err.Error()),
					now,
				),
				maxFailureSummaryBytes,
			),
		}
		return &failure, true
	}

	kind := failureKindForError(err, fallback)
	if !store.ValidFailureKind(kind) || kind == "" {
		return nil, false
	}
	failure := store.SessionFailure{
		Kind:       kind,
		ReasonCode: npxFailureReason(err),
		Summary: diagnostics.RedactAndBound(
			providerFailureDiagnosticSummary(err, err.Error(), now),
			maxFailureSummaryBytes,
		),
	}
	return &failure, true
}

func failureKindForError(err error, fallback store.FailureKind) store.FailureKind {
	switch {
	case errors.Is(err, context.Canceled):
		return store.FailureCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return store.FailureTimeout
	case errors.Is(err, io.ErrClosedPipe), errors.Is(err, io.EOF):
		return store.FailureTransport
	}

	if reqErr, ok := errors.AsType[*acpsdk.RequestError](err); ok {
		if requestErrorIndicatesCancellation(reqErr) {
			return store.FailureCanceled
		}
		if requestErrorIndicatesPeerDisconnect(reqErr) {
			return store.FailureTransport
		}
		if fallback == store.FailurePrompt && requestErrorIndicatesSessionLoss(reqErr) {
			return store.FailureProcess
		}
		switch fallback {
		case store.FailurePrompt, store.FailureLoad:
			return fallback
		default:
			return store.FailureProtocol
		}
	}

	if store.ValidFailureKind(fallback) {
		return fallback
	}
	return store.FailureUnknown
}

func requestErrorIndicatesCancellation(reqErr *acpsdk.RequestError) bool {
	if reqErr == nil {
		return false
	}
	if reqErr.Code == requestErrorCanceledCode {
		return true
	}

	text := strings.ToLower(strings.TrimSpace(requestErrorDiagnosticText(reqErr)))
	return strings.Contains(text, "request canceled") || strings.Contains(text, "context canceled")
}

func requestErrorIndicatesSessionLoss(reqErr *acpsdk.RequestError) bool {
	if reqErr == nil {
		return false
	}

	text := strings.ToLower(strings.TrimSpace(requestErrorDiagnosticText(reqErr)))
	switch {
	case strings.Contains(text, "process exited unexpectedly"):
		return true
	case strings.Contains(text, "please start a new session"):
		return true
	case strings.Contains(text, "session not found"):
		return true
	case strings.Contains(text, "resource not found"):
		return true
	default:
		return false
	}
}

func requestErrorIndicatesDeadline(err error) bool {
	reqErr, ok := errors.AsType[*acpsdk.RequestError](err)
	if !ok || reqErr == nil {
		return false
	}
	text := strings.ToLower(strings.TrimSpace(requestErrorDiagnosticText(reqErr)))
	return strings.Contains(text, "context deadline exceeded") ||
		strings.Contains(text, "deadline exceeded")
}

// IsLoadSessionProviderMismatch reports whether session/load was refused because the stored
// provider thread belongs to a different provider account or backend than the one the agent
// process runs under now. codex-acp answers this way after `model_provider` changes:
// "This chat uses openai, but your current provider is <name>. Switch to openai to continue."
// The refusal is permanent for the current configuration: the same thread never loads again,
// so a retry only repeats the failure.
func IsLoadSessionProviderMismatch(err error) bool {
	return errors.Is(err, ErrLoadSessionFailed) && requestErrorIndicatesProviderMismatch(err)
}

// LoadSessionRequiresFreshThread reports the classified session/load failures after which the
// stored provider session id can never be loaded again: the agent has no session/load, the
// provider no longer knows the id, or the id belongs to another provider account or backend.
// Only these failures may clear the stored id and fall back to a fresh provider thread with
// replayed context; every other load failure keeps the id and stays retryable.
func LoadSessionRequiresFreshThread(err error) bool {
	return errors.Is(err, ErrAgentDoesNotSupportSession) ||
		IsLoadSessionResourceMissing(err) ||
		IsLoadSessionProviderMismatch(err)
}

// IsLoadSessionTimeout reports a transient session/load or session/resume deadline
// classified while the caller's context was still alive.
func IsLoadSessionTimeout(err error) bool {
	return errors.Is(err, ErrLoadSessionTimeout) && !LoadSessionRequiresFreshThread(err)
}

// requestErrorIndicatesProviderMismatch is the single matcher for the provider's
// account/backend mismatch. The current codex-acp names it in data.reason, and the app-server
// names it in a fixed sentence. An older adapter sends only the wording of a chat, and both of its
// phrases must be present so an unrelated error that merely mentions a provider is never
// classified as permanent.
func requestErrorIndicatesProviderMismatch(err error) bool {
	reqErr, ok := errors.AsType[*acpsdk.RequestError](err)
	if !ok || reqErr == nil {
		return false
	}
	data, evidence := requestErrorEvidence(reqErr)
	if fields, structured := data.(map[string]any); structured {
		switch fields["reason"] {
		case "model_provider_mismatch", "model_provider_not_configured", "model_provider_policy_conflict":
			return true
		}
	}
	text := strings.ToLower(strings.TrimSpace(evidence))
	return strings.Contains(text, "cannot change this thread's model provider") ||
		strings.Contains(text, "this chat uses ") && strings.Contains(text, "but your current provider is ")
}

// missingThreadPhrases are the texts with which codex-acp, the Claude CLI, and native Antigravity
// report a stored thread that no longer exists. codex-acp sends them in the details of a generic
// internal error.
var missingThreadPhrases = []string{
	"no rollout found for thread id",
	"no rollout found for conversation id",
	"thread not loaded:",
	"thread not found:",
	"no conversation found with session id",
	"session not found:",
}

func requestErrorIndicatesMissingThread(reqErr *acpsdk.RequestError) bool {
	return providerTextContainsAny(strings.ToLower(requestErrorDiagnosticText(reqErr)), missingThreadPhrases...)
}

func requestErrorIndicatesPeerDisconnect(reqErr *acpsdk.RequestError) bool {
	if reqErr == nil {
		return false
	}
	text := strings.ToLower(strings.TrimSpace(requestErrorDiagnosticText(reqErr)))
	return strings.Contains(text, "peer disconnected before response")
}

func requestErrorDiagnosticText(reqErr *acpsdk.RequestError) string {
	_, text := requestErrorEvidence(reqErr)
	return text
}

func requestErrorEvidence(reqErr *acpsdk.RequestError) (any, string) {
	if reqErr == nil {
		return nil, ""
	}
	if len(reqErr.Data) == 0 {
		return nil, reqErr.Message
	}
	var data any
	if err := json.Unmarshal(reqErr.Data, &data); err != nil {
		return nil, reqErr.Message
	}
	// Classifiers need decoded fields and unescaped text. Keep the original digits in the raw evidence.
	return data, strings.Join([]string{reqErr.Message, fmt.Sprint(data), string(reqErr.Data)}, " ")
}

func requestErrorRaw(err error) json.RawMessage {
	reqErr, ok := errors.AsType[*acpsdk.RequestError](err)
	if !ok || reqErr == nil {
		return nil
	}
	payload, marshalErr := json.Marshal(reqErr)
	if marshalErr != nil {
		return nil
	}
	return payload
}

func firstTrimmedNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func failureDiagnosticSummary(summary string, detail string) string {
	summary = strings.TrimSpace(summary)
	detail = strings.TrimSpace(detail)
	switch {
	case summary == "":
		return detail
	case detail == "":
		return summary
	case strings.Contains(summary, detail):
		return summary
	default:
		return summary + ": " + detail
	}
}

func failureSummary(failure *store.SessionFailure) string {
	if failure == nil {
		return ""
	}
	return failure.Normalize().Summary
}
