package core

import (
	"errors"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
)

// isPromptStartRefusal reports a prompt that the daemon refused before the dispatch commit because the
// coding agent did not start. The agent has no message, so the status must not read as an unknown outcome.
func isPromptStartRefusal(err error) bool {
	if _, ok := errors.AsType[*session.MCPReloadError](err); ok {
		return true
	}
	_, ok := errors.AsType[*session.ProviderStartError](err)
	return ok
}

// enrichPromptStartRefusal names the retryable refusals that precede the dispatch commit and their provider cause.
func enrichPromptStartRefusal(payload *contract.ErrorPayload, err error) bool {
	if refusal, ok := errors.AsType[*session.RebindTimeoutError](err); ok && refusal != nil {
		payload.Error = diagnosticspkg.RedactAndBound(refusal.Error(), 2048)
		payload.Code, payload.Retryable = session.SessionRebindTimeoutCode, true
		payload.ProviderError = refusal.ProviderError()
		return true
	}
	if refusal, ok := errors.AsType[*session.MCPReloadError](err); ok {
		payload.Error = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(refusal.Error()))
		payload.Code, payload.Retryable = session.MCPReloadFailedCode, true
		payload.ClientMessageID = refusal.ClientMessageID
		payload.ProviderError = diagnosticspkg.RedactAndBound(refusal.Cause.Error(), 2048)
		return true
	}
	if refusal, ok := errors.AsType[*session.ProviderStartError](err); ok {
		payload.Error = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(refusal.Error()))
		payload.Code, payload.Retryable = session.ProviderStartFailedCode, true
		payload.ProviderError = refusal.ProviderError()
		payload.Details = map[string]string{
			"provider": refusal.Provider, "provider_name": refusal.ProviderName(),
		}
		payload.Diagnostic = errorDiagnosticItem(payload.Error, err)
		return true
	}
	return false
}
