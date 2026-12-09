package daemon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const nativeProfileToolsProfileKey = "profile"

func decodeNativeInput(req toolspkg.CallRequest, dst any) error {
	raw := req.Input
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			req.ToolID,
			fmt.Sprintf("tool %q input is invalid", req.ToolID),
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		)
	}
	return nil
}

func requiredNativeString(id toolspkg.ToolID, field string, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nativeRequiredInputError(id, field)
	}
	return trimmed, nil
}

func nativeRequiredInputError(id toolspkg.ToolID, field string) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		fmt.Sprintf("%s is required", field),
		toolspkg.ErrToolInvalidInput,
		toolspkg.ReasonSchemaInvalid,
	)
}

func nativeUnavailableError(id toolspkg.ToolID, message string) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeUnavailable,
		id,
		strings.TrimSpace(message),
		fmt.Errorf("%w: %s", toolspkg.ErrToolUnavailable, strings.TrimSpace(message)),
		toolspkg.ReasonBackendUnhealthy,
	)
}

func nativeInputError(id toolspkg.ToolID, err error) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		actorpkg.RedactClaimTokens(err.Error()),
		fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
		toolspkg.ReasonSchemaInvalid,
	)
}
