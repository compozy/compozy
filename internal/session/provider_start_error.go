package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

// ProviderStartFailedCode names the retryable refusal of a prompt whose provider did not start.
const ProviderStartFailedCode = "provider_start_failed"

// ProviderStartError refuses a prompt because its provider did not start. The provider binds before the
// at-most-once commit, so the agent did not receive the message.
type ProviderStartError struct {
	Provider string
	Cause    error
}

var _ error = (*ProviderStartError)(nil)

func (e *ProviderStartError) Error() string {
	return fmt.Sprintf(
		"%s could not start. Retry, or select another provider. Your message wasn't sent. Cause: %s. (%s)",
		e.ProviderName(),
		strings.TrimRight(e.ProviderError(), ". "),
		ProviderStartFailedCode,
	)
}

func (e *ProviderStartError) Unwrap() error { return e.Cause }

// ProviderName returns the name that the product shows for the provider.
func (e *ProviderStartError) ProviderName() string {
	return cmp.Or(providerDisplayName(e.Provider), "The provider")
}

// ProviderError returns the redacted, bounded cause of the failed start.
func (e *ProviderStartError) ProviderError() string {
	return diagnostics.RedactAndBound(e.Cause.Error(), 2048)
}

// promptRuntimeError marks a prompt that failed before its session had a ready provider. The agent does not
// have the message.
type promptRuntimeError struct{ cause error }

var _ error = (*promptRuntimeError)(nil)

func (e *promptRuntimeError) Error() string { return e.cause.Error() }
func (e *promptRuntimeError) Unwrap() error { return e.cause }

// refuseProviderStart types a failed provider start at the prompt boundary. A failure that already has its
// own public refusal, and a canceled start, stay as they are.
func refuseProviderStart(session *Session, requested *RuntimeSelection, err error) error {
	failure, ok := errors.AsType[*acp.FailureError](err)
	if !ok || failure == nil || failure.Kind == store.FailureProviderAuth || failure.Kind == store.FailureCanceled ||
		hasOwnStartRefusal(err) {
		return err
	}
	provider := session.Info().Provider
	if selection, selectionErr := normalizePromptRuntimeSelection(session, requested); selectionErr == nil {
		provider = cmp.Or(selection.Provider, provider)
	}
	return &ProviderStartError{Provider: provider, Cause: err}
}

func hasOwnStartRefusal(err error) bool {
	if _, ok := errors.AsType[*MCPReloadError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*RebindTimeoutError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*acp.NegotiationError](err); ok {
		return true
	}
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, acp.ErrSessionConfigOptionRejected) ||
		errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) ||
		errors.Is(err, ErrAgentACPOptionRejected)
}
