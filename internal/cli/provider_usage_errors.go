package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

// Keep the shared HTTP decoder and give this experimental command its specified
// exit-one and human code suffix, without changing other CLI families.
type providerUsageCommandError struct {
	cause   error
	payload contract.ErrorPayload
}

func (e *providerUsageCommandError) Error() string {
	return fmt.Sprintf("%s (%s)", e.payload.Error, e.payload.Code)
}
func (e *providerUsageCommandError) Unwrap() error                       { return e.cause }
func (*providerUsageCommandError) cliExitCode() int                      { return 1 }
func (e *providerUsageCommandError) errorPayload() contract.ErrorPayload { return e.payload }

func providerUsageCLIError(err error) error {
	if flat, ok := errors.AsType[interface {
		error
		errorPayload() contract.ErrorPayload
	}](err); ok {
		return &providerUsageCommandError{cause: err, payload: flat.errorPayload()}
	}
	if profile, ok := errors.AsType[interface {
		error
		profileErrorPayload() contract.ProfileErrorPayload
	}](err); ok {
		value := profile.profileErrorPayload().Error
		return &providerUsageCommandError{
			cause:   err,
			payload: contract.ErrorPayload{Error: value.Message, Code: value.Code},
		}
	}
	return err
}

func renderProviderUsageExecutionError(err error) (string, bool) {
	usage, ok := errors.AsType[*providerUsageCommandError](err)
	if !ok || !usePortuguese() || usage.Error() != err.Error() {
		return "", false
	}
	message := providerUsageMessage(usage.payload.Error)
	if message == usage.payload.Error {
		return "", false
	}
	return fmt.Sprintf("%s%s (%s)", humanLabel(humanErrorPrefix), message, usage.payload.Code), true
}

func providerUsageMessage(message string) string {
	if !usePortuguese() {
		return message
	}
	if translated, ok := portugueseOutput()["usage_error."+message]; ok {
		return translated
	}
	if address, ok := strings.CutPrefix(message, "The provider proxy at "); ok {
		if address, ok = strings.CutSuffix(address, " does not answer."); ok {
			return fmt.Sprintf(humanLabel("The provider proxy at %s does not answer."), address)
		}
	}
	for _, pattern := range []string{"provider %q not found", "profile %q not found"} {
		var value string
		if _, err := fmt.Sscanf(message, pattern, &value); err == nil && fmt.Sprintf(pattern, value) == message {
			return fmt.Sprintf(humanLabel(pattern), value)
		}
	}
	return message
}
