package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/windowmanager"
)

type windowManagerCLIValidationKind string

const (
	windowManagerCLIValidationRequired     windowManagerCLIValidationKind = "required"
	windowManagerCLIValidationConflicting  windowManagerCLIValidationKind = "conflicting"
	windowManagerCLIValidationUnsupported  windowManagerCLIValidationKind = "unsupported"
	windowManagerCLIValidationInvalidValue windowManagerCLIValidationKind = "invalid_value"
	windowManagerCLIValidationOutOfBounds  windowManagerCLIValidationKind = "out_of_bounds"
)

type windowManagerCLIValidationError struct {
	Kind  windowManagerCLIValidationKind
	Field string
	cause error
}

func (e *windowManagerCLIValidationError) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return fmt.Sprintf("cli: invalid window-manager %s field %q", e.Kind, e.Field)
}

func (e *windowManagerCLIValidationError) Unwrap() error {
	return e.cause
}

func newWindowManagerCLIValidationError(
	kind windowManagerCLIValidationKind,
	field string,
	cause error,
) error {
	return &windowManagerCLIValidationError{Kind: kind, Field: field, cause: cause}
}

func windowManagerRouteError(err error) error {
	return &cliContextError{cause: err, render: func(format OutputFormat) string {
		message := err.Error()
		if format == OutputHuman {
			message = humanLayoutDiagnostic(message)
		}
		return format.label("cli: invalid window route") + ": " + message
	}}
}

// Layout validation returns English diagnostics over the wire. Match the
// daemon's templates and keep unknown details, quoted values and IDs intact.
func humanLayoutDiagnostic(message string) string {
	if !usePortuguese() {
		return message
	}
	if detail, ok := strings.CutSuffix(message, ": "+windowmanager.ErrInvalidCommand.Error()); ok {
		return humanLayoutConfigError(detail) + ": " + humanLabel(windowmanager.ErrInvalidCommand.Error())
	}
	if key, detail, ok := layoutDiagnosticDetail(message, "route search key "); ok {
		return fmt.Sprintf(humanLabel("route search key %s: %s"), key, humanLayoutRouteMessage(detail))
	}
	if version, ok := strings.CutPrefix(message, "document version must be "); ok {
		return fmt.Sprintf(humanLabel("document version must be %s"), version)
	}
	return humanLayoutRouteMessage(message)
}

func layoutDiagnosticDetail(message, prefix string) (string, string, bool) {
	rest, found := strings.CutPrefix(message, prefix)
	if !found {
		return "", "", false
	}
	key, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return "", "", false
	}
	detail, ok := strings.CutPrefix(rest, key+": ")
	return key, detail, ok
}

func humanLayoutRouteMessage(message string) string {
	for _, prefix := range []string{
		"parse route pathname", "decode JSON value", "decode trailing JSON value", "encode route string",
		"encode route search key", "parse route JSON number", "decode route intent", "decode trailing route intent",
	} {
		if detail, ok := strings.CutPrefix(message, prefix+": "); ok {
			return OutputHuman.domainLabel("layout.", prefix) + ": " + detail
		}
	}
	return OutputHuman.domainLabel("layout.", message)
}

func humanLayoutConfigError(message string) string {
	if action, reason, ok := layoutDiagnosticDetail(message, "shortcut "); ok {
		return fmt.Sprintf(humanLabel("shortcut %s: %s"), action, humanLayoutShortcutError(reason))
	}
	for _, prefix := range []string{
		"new window policy ", "small viewport policy ", "focus policy ", "desktop transition ", "swap modifier ",
	} {
		if value, ok := strings.CutPrefix(message, prefix); ok {
			return humanLabel(prefix) + value
		}
	}
	for _, pattern := range []string{
		"history limit %d must be between 1 and %d",
		"nav stack limit %d must be between 1 and %d",
		"closed entry limit %d must be between 1 and %d",
	} {
		var value, limit int
		if _, err := fmt.Sscanf(message, pattern, &value, &limit); err == nil &&
			fmt.Sprintf(pattern, value, limit) == message {
			return fmt.Sprintf(humanLabel(pattern), value, limit)
		}
	}
	return OutputHuman.domainLabel("layout.", message)
}

func humanLayoutShortcutError(message string) string {
	for _, pattern := range []string{
		"action %q repeats chord %q",
		"range %s is outside %s",
		"range alternates must cover the same members; got %s and %s",
		"range family %q requires bindings such as %s",
	} {
		var left, right string
		if _, err := fmt.Sscanf(message, pattern, &left, &right); err == nil &&
			fmt.Sprintf(pattern, left, right) == message {
			return fmt.Sprintf(humanLabel(pattern), left, right)
		}
	}
	for _, pattern := range []string{
		"chord repeats modifier %q",
		"chord token %q is unsupported",
		"binding member %s is empty; use an empty string or array to disable the action",
	} {
		var value string
		if _, err := fmt.Sscanf(message, pattern, &value); err == nil && fmt.Sprintf(pattern, value) == message {
			return fmt.Sprintf(humanLabel(pattern), value)
		}
	}
	return OutputHuman.domainLabel("layout.", message)
}
