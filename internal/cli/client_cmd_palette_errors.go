package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

const approvalEditNotAllowed = "approval_edit_not_allowed"

type cmdPaletteAPIError struct {
	statusCode int
	status     string
	payload    contract.CmdPaletteError
}

func (e *cmdPaletteAPIError) Error() string {
	if e == nil {
		return nilToolErrorString
	}
	return e.message(OutputJSON)
}

func renderCmdPaletteExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	failure, ok := errors.AsType[*cmdPaletteAPIError](err)
	if !ok || failure == nil || failure.Error() != err.Error() {
		return "", false
	}
	return humanLabel(humanErrorPrefix) + failure.message(OutputHuman), true
}

func (e *cmdPaletteAPIError) message(format OutputFormat) string {
	switch e.payload.Error {
	case cmdPaletteInvalidArgs:
		return format.cmdPaletteInvalidArgumentsMessage(e.payload.Fields)
	case cmdPaletteNoShell:
		return format.label("no attached shell client — ") + format.paletteDetail(strings.TrimSpace(e.payload.Message))
	case "multiple_clients":
		clients := make([]string, len(e.payload.Clients))
		for index, client := range e.payload.Clients {
			clients[index] = string(client)
		}
		return fmt.Sprintf(format.label("multiple attached clients — pass --client (%s)"), strings.Join(clients, ", "))
	case "command_unavailable":
		return format.label("command unavailable — ") + format.paletteDetail(strings.TrimSpace(e.payload.Reason))
	default:
		if message := strings.TrimSpace(e.payload.Message); message != "" {
			if format == OutputHuman {
				return humanPaletteFailure(e.payload.Error, message)
			}
			return message
		}
		return apiErrorMessage(e.payload.Error, e.status)
	}
}

func (e *cmdPaletteAPIError) cliExitCode() int {
	if e != nil && (e.statusCode == 422 || e.payload.Error == approvalEditNotAllowed) {
		return 2
	}
	return 1
}

func (e *cmdPaletteAPIError) errorPayload() contract.ErrorPayload {
	if e == nil {
		return contract.ErrorPayload{}
	}
	details := map[string]string{}
	maps.Copy(details, e.payload.Fields)
	if e.payload.ApprovalStatus != "" {
		details["approval_status"] = string(e.payload.ApprovalStatus)
		details["decided_by"] = e.payload.DecidedBy
		if e.payload.Edited != nil {
			details["edited"] = strconv.FormatBool(*e.payload.Edited)
		}
	}
	if reason := strings.TrimSpace(e.payload.Reason); reason != "" {
		details["reason"] = reason
	}
	if message := strings.TrimSpace(e.payload.Message); message != "" {
		details["message"] = message
	}
	if len(e.payload.Clients) > 0 {
		clients := make([]string, len(e.payload.Clients))
		for index, client := range e.payload.Clients {
			clients[index] = string(client)
		}
		slices.Sort(clients)
		details["clients"] = strings.Join(clients, ",")
	}
	payload := contract.ErrorPayload{Error: e.payload.Error, Code: e.payload.Error}
	if len(details) > 0 {
		payload.Details = details
	}
	return payload
}

func cmdPaletteCommandNotFoundError(commandID string) error {
	return &cmdPaletteAPIError{
		statusCode: 404,
		payload: contract.CmdPaletteError{
			Error: cmdPaletteNotFound, Message: "command not found: " + commandID,
		},
	}
}

func parseCmdPaletteAPIError(statusCode int, status string, body []byte) (bool, error) {
	var payload contract.CmdPaletteError
	if json.Unmarshal(body, &payload) != nil || !cmdPaletteErrorCode(payload.Error) {
		return false, nil
	}
	payload.Message = redactToolDiagnostic(payload.Message)
	payload.Reason = redactToolDiagnostic(payload.Reason)
	return true, &cmdPaletteAPIError{statusCode: statusCode, status: status, payload: payload}
}

func cmdPaletteErrorCode(code string) bool {
	switch strings.TrimSpace(code) {
	case cmdPaletteNotFound, cmdPaletteInvalidArgs, "command_unavailable", cmdPaletteNoShell,
		"multiple_clients", "already_running", "cannot_defer_secrets", "client_unauthorized",
		"approval_not_found", "approval_terminal", approvalEditNotAllowed,
		"approval_no_longer_valid", "person_only", "runtime_unavailable":
		return true
	default:
		return false
	}
}

func (format OutputFormat) cmdPaletteInvalidArgumentsMessage(fields map[string]string) string {
	if len(fields) == 1 {
		for field, reason := range fields {
			if reason == configRequiredKey {
				return fmt.Sprintf(format.label("invalid arguments — missing required %q"), field)
			}
		}
	}
	keys := slices.Sorted(maps.Keys(fields))
	details := make([]string, 0, len(keys))
	for _, field := range keys {
		details = append(details, field+": "+format.paletteDetail(fields[field]))
	}
	if len(details) == 0 {
		return format.label("invalid arguments")
	}
	return format.label("invalid arguments — ") + strings.Join(details, ", ")
}

func (format OutputFormat) paletteDetail(text string) string {
	if format == OutputHuman && usePortuguese() {
		if translated, ok := portugueseOutput()["palette_detail."+text]; ok {
			return translated
		}
	}
	return text
}

func humanPaletteFailure(code, message string) string {
	switch code {
	case cmdPaletteNotFound:
		for _, prefix := range []string{"command not found: unknown command: ", "command not found: "} {
			if id, ok := strings.CutPrefix(message, prefix); ok {
				if id == "empty command id" {
					return humanLabel("command not found: empty command id")
				}
				return humanLabel(prefix) + id
			}
		}
	case "already_running":
		if text, ok := strings.CutPrefix(message, "command already running: "); ok {
			if id, found := strings.CutSuffix(text, " is already in flight"); found {
				return fmt.Sprintf(humanLabel("command already running: %s is already in flight"), id)
			}
		}
	}
	return OutputHuman.paletteDetail(message)
}
