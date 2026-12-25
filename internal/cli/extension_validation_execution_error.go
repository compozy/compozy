package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

type localExtensionManifestDecodeError struct {
	*extensionpkg.ManifestDecodeError
}

func (e localExtensionManifestDecodeError) Error() string {
	return redactToolDiagnostic(e.ManifestDecodeError.Error())
}

func (e localExtensionManifestDecodeError) Unwrap() error { return e.ManifestDecodeError }

func (e localExtensionManifestDecodeError) extensionValidationErrorPayload() contract.ExtensionValidationErrorPayload {
	message := e.Error()
	return contract.ExtensionValidationErrorPayload{
		Error:  message,
		Issues: []contract.ValidationIssue{e.Issue(message)},
	}
}

func marshalExtensionValidationExecutionError(
	args []string,
	payload contract.ExtensionValidationErrorPayload,
) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(payload)
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(struct {
			Type  string                                   `json:"type"`
			Error contract.ExtensionValidationErrorPayload `json:"error"`
		}{Type: clientErrorKey, Error: payload})
		return append(encoded, '\n'), err == nil
	case OutputToon:
		issues, err := json.Marshal(payload.Issues)
		if err != nil {
			return nil, false
		}
		code := ""
		if payload.Diagnostic != nil {
			code = payload.Diagnostic.Code
		}
		return []byte(renderToonObject(
			"error",
			[]string{cliCodeKey, clientMessageKey, cliIssuesKey},
			[]string{code, payload.Error, string(issues)},
		)), true
	default:
		return nil, false
	}
}

func (format OutputFormat) extensionErrorText(message string) string {
	if format == OutputHuman && usePortuguese() {
		if translated, ok := portugueseOutput()["extension_error."+message]; ok {
			return translated
		}
	}
	return message
}

func renderExtensionAPIExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	prefix := humanLabel(humanErrorPrefix)
	if invalid, ok := errors.AsType[*extensionValidationAPIError](err); ok {
		if invalid == nil || invalid.payload.Diagnostic != nil || invalid.Error() != err.Error() {
			return "", false
		}
		return prefix + OutputHuman.extensionErrorText(invalid.Error()), true
	}
	operation, ok := errors.AsType[*extensionOperationAPIError](err)
	if !ok || operation == nil || operation.payload.Diagnostic != nil || operation.Error() != err.Error() {
		return "", false
	}
	payload := operation.payload
	if message, found := OutputHuman.extensionDependencyErrorMessage(payload, operation.enabling); found {
		return prefix + message, true
	}
	switch payload.Code {
	case diagnosticcontract.CodeExtensionInputsRequired:
		label := humanLabel("extension inputs required: %s. Pass --input id=value or --input-file inputs.json. (%s)")
		return prefix + fmt.Sprintf(label, strings.Join(payload.Inputs, ", "), payload.Code), true
	case diagnosticcontract.CodeExtensionInputOverwriteDenied:
		label := "extension: inputs already set; only the operator can overwrite them: %s"
		if inputs := strings.Join(payload.InputIDs, ", "); operation.Error() == fmt.Sprintf(label, inputs) {
			return prefix + fmt.Sprintf(humanLabel(label), inputs), true
		}
	case diagnosticcontract.CodeExtensionInputInvalid:
		start := fmt.Sprintf("extension: input %q: ", payload.InputID)
		if reason, found := strings.CutPrefix(operation.Error(), start); found {
			return renderExtensionInputExecutionError(&extensionpkg.InputValidationError{
				InputID: payload.InputID, Reason: reason,
			})
		}
	}
	return prefix + OutputHuman.extensionErrorText(operation.Error()), true
}

func renderExtensionManifestExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	prefix := humanLabel(humanErrorPrefix)
	if invalid, ok := errors.AsType[*extensionpkg.ManifestValidationError](err); ok && invalid.Error() == err.Error() {
		return prefix + humanExtensionIssue(invalid.Field, invalid.Error()), true
	}
	if missing, ok := errors.AsType[*extensionpkg.ManifestNotFoundError](err); ok && missing.Error() == err.Error() {
		message := fmt.Sprintf(humanLabel("extension: manifest not found in %q"), missing.Dir)
		if len(missing.Paths) > 0 {
			message += fmt.Sprintf(humanLabel(" (tried %s)"), strings.Join(missing.Paths, ", "))
		}
		return prefix + message, true
	}
	incompatible, ok := errors.AsType[*extensionpkg.ManifestCompatibilityError](err)
	if !ok || incompatible.Error() != err.Error() {
		return "", false
	}
	label := "extension: incompatible manifest: current daemon version %q does not satisfy min_compozy_version %q"
	return prefix + fmt.Sprintf(humanLabel(label), incompatible.CurrentVersion, incompatible.MinVersion), true
}

// Validation reports store the original diagnostic alongside a separate field name.
// Match only the manifest's own prefix and leave quoted data and unknown details intact.
func humanExtensionIssue(field, message string) string {
	if !usePortuguese() {
		return message
	}
	const fieldLabel = "extension: invalid manifest field %q"
	detail, ok := strings.CutPrefix(message, fmt.Sprintf(fieldLabel, field))
	if !ok {
		return OutputHuman.extensionErrorText(message)
	}
	title := fmt.Sprintf(humanLabel(fieldLabel), field)
	if rest, hasValue := strings.CutPrefix(detail, " (value "); hasValue {
		quoted, err := strconv.QuotedPrefix(rest)
		if err != nil || !strings.HasPrefix(rest[len(quoted):], ")") {
			return message
		}
		title += fmt.Sprintf(humanLabel(" (value %s)"), quoted)
		detail = rest[len(quoted)+1:]
	}
	if reason, found := strings.CutPrefix(detail, ": "); found {
		return title + ": " + OutputHuman.extensionErrorText(reason)
	}
	return title + detail
}
