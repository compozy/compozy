package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
)

// parseLoopInputValidationAPIError renders the daemon's field-addressed Loop
// input refusal instead of echoing the raw 422 body.
func parseLoopInputValidationAPIError(statusCode int, status string, body []byte) (bool, error) {
	var payload contract.LoopValidationResponse
	if json.Unmarshal(body, &payload) != nil || payload.InputValidation == nil {
		return false, nil
	}
	original := &daemonAPIError{
		statusCode: statusCode,
		status:     status,
		payload: contract.ErrorPayload{
			Error: OutputJSON.loopInputValidationMessage(*payload.InputValidation),
		},
	}
	return true, &cliContextError{cause: original, render: func(format OutputFormat) string {
		if format == OutputHuman && usePortuguese() {
			return format.loopInputValidationMessage(*payload.InputValidation)
		}
		return original.Error()
	}}
}

func loopPromptValidationError(err error) error {
	failure, ok := errors.AsType[*loop.InputValidationError](err)
	if !ok || failure.Error() != err.Error() {
		return err
	}
	return &cliContextError{cause: err, render: func(format OutputFormat) string {
		if format != OutputHuman || !usePortuguese() {
			return err.Error()
		}
		message := format.loopInputValidationMessage(contract.LoopInputValidationErrorPayload{
			Field: failure.Field, Kind: failure.Kind, Origin: string(failure.Origin),
			Value: failure.Value, Reason: string(failure.Reason),
		})
		if failure.Err != nil {
			message += ": " + redactToolDiagnostic(humanCLIErrorText(failure.Err))
		}
		return fmt.Sprintf("Loop %s: %s", redactToolDiagnostic(failure.Loop), message)
	}}
}

const loopInputDomain = "loop_input."

// loopInputKindEnum is how the daemon reports an enum-backed string input.
const loopInputKindEnum = "enum"

func (format OutputFormat) loopInputValidationMessage(failure contract.LoopInputValidationErrorPayload) string {
	field := redactToolDiagnostic(failure.Field)
	kind := cmp.Or(strings.TrimSpace(redactToolDiagnostic(failure.Kind)), "input")
	message := fmt.Sprintf(
		format.label("input %q (%s) at %s: "), field, format.domainLabel(loopInputDomain, kind),
		format.domainLabel(loopInputDomain, redactToolDiagnostic(failure.Origin)),
	)
	if strings.TrimSpace(failure.Reason) != "type_mismatch" {
		reason := strings.ReplaceAll(
			cmp.Or(strings.TrimSpace(failure.Reason), "invalid value"), "_", " ",
		)
		return message + format.domainLabel(loopInputDomain, reason)
	}
	message += format.domainLabel(loopInputDomain, "type mismatch")
	if value := strings.TrimSpace(redactToolDiagnostic(failure.Value)); value != "" {
		message += fmt.Sprintf(format.label(" for value %q"), value)
	}
	if loopInputKindIsTextual(failure.Kind) {
		message += fmt.Sprintf(
			format.label(`; quote it as a JSON string, for example --input '%s="false"'`),
			shellSafeLoopInputField(field),
		)
	}
	return message
}

// loopInputKindIsTextual reports whether the daemon's reported kind accepts
// string text. It mirrors effectiveInputKind, which reports ref kinds and
// "enum" instead of the base declared type.
func loopInputKindIsTextual(kind string) bool {
	trimmed := strings.TrimSpace(kind)
	switch dsl.InputType(trimmed) {
	case dsl.InputTypeString, dsl.InputTypeFile, dsl.InputTypeAgent, dsl.InputTypeRef:
		return true
	}
	switch dsl.InputRefKind(trimmed) {
	case dsl.InputRefKindSkill, dsl.InputRefKindLoop, dsl.InputRefKindWorktree,
		dsl.InputRefKindSession, dsl.InputRefKindWorkspace, dsl.InputRefKindSecret:
		return true
	}
	return trimmed == loopInputKindEnum
}

// shellSafeLoopInputField keeps the example pasteable as one shell word: input
// keys are author-controlled, so redact them, strip terminal controls, and
// close/reopen the single-quoted string around any quote.
func shellSafeLoopInputField(field string) string {
	field = redactToolDiagnostic(strings.TrimSpace(safeLoopPromptText(field)))
	if field == "" {
		return "field"
	}
	return strings.ReplaceAll(field, "'", `'\''`)
}
