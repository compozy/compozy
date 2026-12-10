package extensionpkg

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

var extensionDomainCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func restoreExtensionDomainError(toolErr *toolspkg.ToolError, raw json.RawMessage) {
	var data struct {
		Code    string                     `json:"domain_code"`
		Details map[string]json.RawMessage `json:"details"`
	}
	if json.Unmarshal(raw, &data) != nil || !extensionDomainCode.MatchString(data.Code) ||
		strings.HasPrefix(data.Code, "tool_") {
		return
	}
	switch toolErr.Code {
	case toolspkg.ErrorCodeInvalidInput:
		toolErr.HTTPStatus = http.StatusBadRequest
	case toolspkg.ErrorCodeDenied:
		toolErr.HTTPStatus = http.StatusForbidden
	case toolspkg.ErrorCodeNotFound:
		toolErr.HTTPStatus = http.StatusNotFound
	case toolspkg.ErrorCodeConflict:
		toolErr.HTTPStatus = http.StatusConflict
	case toolspkg.ErrorCodeUnavailable:
		toolErr.HTTPStatus = http.StatusUnprocessableEntity
	default:
		return
	}
	toolErr.Code = toolspkg.ErrorCode(data.Code)
	toolErr.PublicMessage = diagnostics.RedactAndBound(toolErr.Message, 2048)
	toolErr.RemoteDetails = make(map[string]json.RawMessage, len(data.Details))
	for key, value := range data.Details {
		redacted := json.RawMessage(diagnostics.RedactAndBound(string(value), 2048))
		if extensionDomainCode.MatchString(key) && json.Valid(redacted) {
			toolErr.RemoteDetails[key] = redacted
		}
	}
}
