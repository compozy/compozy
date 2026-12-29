package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

type terminalTransportError struct {
	code    string
	message string
	err     error
}

const (
	terminalTransportCodeInvalidRequest = "invalid_request"
	terminalTransportCodeUnavailable    = "service_unavailable"
	terminalTransportCodeInternal       = "internal_error"
)

func newTerminalTransportError(code, message string, err error) *terminalTransportError {
	return &terminalTransportError{code: strings.TrimSpace(code), message: strings.TrimSpace(message), err: err}
}

func terminalInvalidRequest(message string, cause error) error {
	return newTerminalTransportError(terminalTransportCodeInvalidRequest, message, cause)
}

func (e *terminalTransportError) Error() string {
	if e == nil {
		return "terminal transport error"
	}
	if e.message != "" {
		return e.message
	}
	if e.err != nil {
		return e.err.Error()
	}
	return e.code
}

func (e *terminalTransportError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func (e *terminalTransportError) TerminalErrorEnvelope() contract.TerminalErrorResponse {
	if e == nil {
		return contract.TerminalErrorResponse{}
	}
	return contract.TerminalErrorResponse{Error: contract.TerminalErrorDetail{
		Code: e.code, Message: e.Error(),
	}}
}

func (format OutputFormat) renderTerminalExecutionError(err error) (string, bool) {
	if api, ok := errors.AsType[*terminalAPIError](err); ok && format == OutputHuman {
		detail := api.payload.Error
		if strings.HasPrefix(detail.Code, "credential_") {
			return format.label(humanErrorPrefix) + detail.Code + " — " + humanLabel(detail.Message), true
		}
	}
	if transport, ok := errors.AsType[*terminalTransportError](err); ok && format == OutputHuman && usePortuguese() {
		if text, found := portugueseOutput()[transport.message]; found && err.Error() == transport.message {
			return format.label(humanErrorPrefix) + text, true
		}
	}
	terminalErr, ok := errors.AsType[*terminalpkg.Error](err)
	if !ok || !contract.IsTerminalErrorCode(contract.TerminalErrorCode(terminalErr.Code)) {
		return "", false
	}
	code := string(terminalErr.Code)
	message := format.terminalErrorMessage(terminalErr)
	if message == "" || message == code {
		return format.label(humanErrorPrefix) + code, true
	}
	return format.label(humanErrorPrefix) + code + " — " + message, true
}

func (format OutputFormat) terminalErrorMessage(err *terminalpkg.Error) string {
	message := strings.TrimSpace(err.Error())
	if format != OutputHuman {
		return message
	}
	switch err.Code {
	case terminalpkg.ErrorCodeTimeoutOutOfRange:
		return humanLabel(message)
	case terminalpkg.ErrorCodeInputRequestNotFound:
		ref, found := strings.CutPrefix(message, "expected one pending request on ")
		if id, ok := strings.CutSuffix(ref, ", found 0"); found && ok {
			return fmt.Sprintf(humanLabel("expected one pending request on %s, found 0"), id)
		}
	}
	return message
}

func terminalExecutionErrorPayload(err *terminalpkg.Error) contract.TerminalErrorResponse {
	return contract.TerminalErrorResponse{Error: contract.TerminalErrorDetail{
		Code:    string(err.Code),
		Message: err.Error(),
		Details: contract.TerminalErrorDetailsFromDomain(err),
	}}
}

func marshalTerminalExecutionError(args []string, payload contract.TerminalErrorResponse) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(payload)
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(payload)
		return append(encoded, '\n'), err == nil
	case OutputToon:
		return []byte(renderToonObject(
			"error",
			[]string{cliCodeKey, clientMessageKey},
			[]string{payload.Error.Code, payload.Error.Message},
		)), true
	default:
		return nil, false
	}
}

func marshalTerminalDiagnosticExecutionError(args []string, err error) ([]byte, bool) {
	if len(args) == 0 || args[0] != terminalCommandKey {
		return nil, false
	}
	terminalErr, ok := errors.AsType[*terminalpkg.Error](err)
	if ok && contract.IsTerminalErrorCode(contract.TerminalErrorCode(terminalErr.Code)) {
		payload := terminalExecutionErrorPayload(terminalErr)
		payload.Error.Message = diagnosticspkg.Redact(err.Error())
		return marshalTerminalExecutionError(args, payload)
	}
	transportErr, transport := errors.AsType[*terminalTransportError](err)
	if !transport {
		transportErr = newTerminalTransportError(
			terminalTransportCodeInternal,
			diagnosticspkg.Redact(err.Error()),
			fmt.Errorf("terminal command: %w", err),
		)
	}
	payload := transportErr.TerminalErrorEnvelope()
	return marshalTerminalExecutionError(args, payload)
}
