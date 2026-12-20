package cli

import (
	"encoding/json"
	"strings"
)

func renderJSONPreview(value any) (string, error) {
	content, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", wrapCLIError("cli: render JSON preview", err)
	}
	return string(content), nil
}

func firstCLIValue(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
