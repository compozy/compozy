package acp

import (
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
)

func permissionRequestIDFromMeta(meta acpsdk.Meta) string {
	for _, key := range []string{PermissionRequestIDMetaKey, "requestId", "id"} {
		var value string
		if _, ok := meta[key]; ok && meta.Get(key, &value) == nil && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func permissionRequestName(turnID string, request acpsdk.RequestPermissionRequest) string {
	parts := make([]string, 0, 2)
	if trimmed := strings.TrimSpace(turnID); trimmed != "" {
		parts = append(parts, trimmed)
	}
	if title := toolCallTitle(request.ToolCall); title != "" {
		parts = append(parts, title)
	} else if kind := toolCallKind(request.ToolCall); kind != "" {
		parts = append(parts, kind)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ":")
}

func toolCallTitle(toolCall acpsdk.ToolCallUpdate) string {
	title, _ := toolCall.Title.Value()
	return strings.TrimSpace(title)
}

func toolCallKind(toolCall acpsdk.ToolCallUpdate) string {
	kind, _ := toolCall.Kind.Value()
	return strings.TrimSpace(string(kind))
}
