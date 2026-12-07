package transcript

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/toolmeta"
)

func toolInputFromDecoded(decoded *decodedStoredEvent) (json.RawMessage, bool) {
	if decoded == nil {
		return nil, false
	}
	if len(decoded.parsed.ToolInput) == 0 {
		return nil, false
	}
	input := hostedToolArguments(decoded.parsed.ToolName, decoded.parsed.ToolInput)
	var value any
	if err := json.Unmarshal(input, &value); err != nil {
		return acp.CloneRawMessage(input), true
	}
	if !toolInputReadyValue(value) {
		return nil, false
	}
	return acp.CloneRawMessage(input), true
}

func toolInputReadyValue(input any) bool {
	switch value := input.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(value) != ""
	case []any:
		return len(value) > 0
	case map[string]any:
		return len(value) > 0
	default:
		return true
	}
}

func inputMessageID(decoded *decodedStoredEvent, role string) string {
	if decoded != nil {
		if messageID := decoded.agent.MessageIDValue(); messageID != "" {
			return messageID
		}
	}
	suffix := role
	if role == UIRoleSystem {
		suffix = "system"
	}
	return fallbackMessageID(strings.TrimSpace(decoded.stored.ID), strings.TrimSpace(decoded.parsed.TurnID), suffix)
}

func assistantMessageID(decoded *decodedStoredEvent) string {
	if decoded != nil && decoded.parsed.Type == acp.EventTypeError {
		return fallbackMessageID(
			strings.TrimSpace(decoded.stored.ID),
			strings.TrimSpace(decoded.parsed.TurnID),
			"assistant-error",
		)
	}
	return fallbackMessageID(
		strings.TrimSpace(decoded.parsed.TurnID),
		strings.TrimSpace(decoded.stored.ID),
		"assistant",
	)
}

func fallbackMessageID(values ...string) string {
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			return trimmed
		}
	}
	return fmt.Sprintf("msg-%s", CanonicalSchema)
}

func uniqueUIMessageID(id string, used map[string]struct{}) string {
	base := fallbackMessageID(id, "message")
	if _, ok := used[base]; !ok {
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if _, ok := used[candidate]; !ok {
			return candidate
		}
	}
}

func hostedToolArguments(name string, input json.RawMessage) json.RawMessage {
	var envelope struct {
		ServerName string
		ToolName   string
		Arguments  json.RawMessage
	}
	if json.Unmarshal(input, &envelope) != nil || envelope.ServerName != toolmeta.HostedServerName {
		return input
	}
	toolName := toolmeta.NormalizeHostedToolName(name)
	if envelope.ToolName != toolName && envelope.ToolName != "" {
		return input
	}
	if envelope.ToolName == "" && (toolName == "" ||
		name != "mcp__"+toolmeta.HostedServerName+"__"+toolName) {
		return input
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(envelope.Arguments, &arguments) != nil || arguments == nil {
		return input
	}
	return envelope.Arguments
}
