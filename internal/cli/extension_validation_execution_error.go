package cli

import (
	"encoding/json"
	"errors"
	"fmt"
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
