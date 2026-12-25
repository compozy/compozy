package cli

import (
	"encoding/json"
	"errors"
	"strings"
)

const (
	appNotInstalledCode       = "app_not_installed"
	appNotRunningCode         = "app_not_running"
	appLaunchFailedCode       = "app_launch_failed"
	invalidTargetPathCode     = "invalid_target_path"
	appStateSchemaUnknownCode = "app_state_schema_unknown"
	appControlUnavailableCode = "app_control_unavailable"
	appControlPermissionCode  = "app_control_permission_denied"
)

// These messages end with a detail, so the catalog translates only the label.
const (
	appStateSchemaUnknownLabel = "unsupported app state schema version "
	appControlPermissionLabel  = "unexpected permissions on the CompozyOS desktop app control file: "
)

type appCommandError struct {
	code    string
	message string
	cause   error
}

type appCommandErrorEnvelope struct {
	Error appCommandErrorPayload `json:"error"`
}

type appCommandErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func newAppCommandError(code string, message string, cause error) error {
	return &appCommandError{code: code, message: message, cause: cause}
}

// newAppControlPermissionError names the control file that the CLI must not trust or cannot read.
func newAppControlPermissionError(path string, cause error) error {
	return newAppCommandError(appControlPermissionCode, appControlPermissionLabel+path, cause)
}

func isAppControlPermissionError(err error) bool {
	appErr, ok := errors.AsType[*appCommandError](err)
	return ok && appErr.code == appControlPermissionCode
}

func (e *appCommandError) Error() string {
	if e == nil {
		return "desktop app command failed"
	}
	return e.message
}

func (e *appCommandError) humanMessage() string {
	for _, label := range []string{appStateSchemaUnknownLabel, appControlPermissionLabel} {
		if detail, ok := strings.CutPrefix(e.message, label); ok {
			return humanLabel(label) + detail
		}
	}
	return humanAppErrorMessage(e.message)
}

func humanAppErrorMessage(message string) string {
	if usePortuguese() {
		if translated, ok := portugueseOutput()["app_error."+message]; ok {
			return translated
		}
	}
	return message
}

func (e *appCommandError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func (e *appCommandError) payload() appCommandErrorEnvelope {
	if e == nil {
		return appCommandErrorEnvelope{}
	}
	return appCommandErrorEnvelope{Error: appCommandErrorPayload{Code: e.code, Message: e.message}}
}

func marshalAppCommandExecutionError(args []string, appErr *appCommandError) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(appErr.payload())
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(struct {
			Type  string                 `json:"type"`
			Error appCommandErrorPayload `json:"error"`
		}{Type: clientErrorKey, Error: appErr.payload().Error})
		return append(encoded, '\n'), err == nil
	case OutputToon:
		payload := appErr.payload().Error
		return []byte(renderToonObject(
			"error",
			[]string{cliCodeKey, clientMessageKey},
			[]string{payload.Code, payload.Message},
		)), true
	default:
		return nil, false
	}
}
