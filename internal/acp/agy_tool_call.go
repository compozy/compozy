package acp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/toolmeta"
)

const agyEditToolName = "Edit"

func normalizeAgyToolCall(event AgentEvent, previous toolCallProjection) (AgentEvent, error) {
	if event.Type != EventTypeToolCall && event.Type != EventTypeToolResult {
		return event, nil
	}
	kind := firstTrimmedNonEmpty(event.ToolKind(), previous.kind)
	title := firstTrimmedNonEmpty(event.Title, previous.title)
	name := firstTrimmedNonEmpty(event.ToolName(), previous.name)
	raw, ok := decodeAgyToolUpdate(event.Raw)
	if !ok {
		// Normalization only improves presentation, so an unreadable update keeps its provider shape.
		return event, nil
	}
	input := maps.Clone(agyToolObject(raw["rawInput"]))
	output := agyToolObject(raw["rawOutput"])
	failed := event.ToolError()
	if hosted := agyHostedTool(title, input); hosted != "" {
		name = hosted
	} else if strings.HasPrefix(previous.name, "mcp__"+toolmeta.HostedServerName+"__") {
		name = previous.name
	} else {
		switch kind {
		case "execute":
			name, failed = agyExecute(event, title, input, output)
		case "edit":
			name, input = agyEditPresentation(input, raw, previous.name)
		case "", "other":
			if title == "Run update_steps" {
				if todos, ok := agyTodos(input); ok {
					input["todos"] = todos
					name = "TodoWrite"
				} else if previous.name == "TodoWrite" {
					name = previous.name
				}
			}
		}
	}
	encodedInput, keepProviderShape, err := agyEncodedToolInput(event, name, input)
	if err != nil {
		return AgentEvent{}, err
	}
	if keepProviderShape {
		return event, nil
	}
	event = event.WithTool(name, encodedInput, failed).WithToolKind(kind)
	status := event.ToolStatus()
	if failed && status == string(acpsdk.ToolCallStatusCompleted) {
		status = string(acpsdk.ToolCallStatusFailed)
	}
	return event.WithProviderToolMetadata(event.ParentToolCallID(), name, status), nil
}

func agyEncodedToolInput(
	event AgentEvent,
	name string,
	input map[string]any,
) (json.RawMessage, bool, error) {
	encodedInput := event.ToolInput()
	_, hasServer := input["ServerName"].(string)
	_, hasTool := input["ToolName"].(string)
	if strings.HasPrefix(name, "mcp__"+toolmeta.HostedServerName+"__") ||
		hasServer && hasTool && input["Arguments"] != nil {
		var wire struct {
			Input json.RawMessage `json:"rawInput"`
		}
		if err := json.Unmarshal(event.Raw, &wire); err != nil {
			return nil, true, nil
		}
		return wire.Input, false, nil
	}
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return nil, false, fmt.Errorf("acp: encode agy tool input: %w", err)
		}
		return encoded, false, nil
	}
	return encodedInput, false, nil
}

func agyToolObject(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return object
}

func decodeAgyToolUpdate(data json.RawMessage) (map[string]any, bool) {
	var raw map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil || raw == nil {
		return nil, false
	}
	return raw, true
}

func agyExecute(event AgentEvent, title string, input, output map[string]any) (string, bool) {
	if strings.HasPrefix(title, "MCP Tool ") || title == "Run call_mcp_tool" {
		return event.ToolName(), event.ToolError()
	}
	agyCopyString(input, "command", "CommandLine")
	agyCopyString(input, "cwd", "Cwd")
	failed := event.ToolError() ||
		event.ToolStatus() == string(acpsdk.ToolCallStatusCompleted) && agyNonzeroExit(output)
	return "Bash", failed
}

func (a *activePromptState) agyToolProjection(id string) toolCallProjection {
	if a == nil {
		return toolCallProjection{}
	}
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	return a.seenToolCalls[strings.TrimSpace(id)]
}

func agyHostedTool(title string, input map[string]any) string {
	title = strings.TrimSuffix(strings.TrimSpace(title), "?")
	var candidate string
	for _, prefix := range []string{"Run ", "Running ", "MCP Tool "} {
		if value, ok := strings.CutPrefix(title, prefix); ok {
			candidate = value
			break
		}
	}
	if candidate == "" {
		return ""
	}
	if tool, ok := strings.CutPrefix(candidate, "mcp_"+toolmeta.HostedServerName+"_"); ok {
		candidate = tool
	} else {
		server, ok := input["ServerName"].(string)
		if !ok || server != toolmeta.HostedServerName {
			return ""
		}
		if candidate == "call_mcp_tool" {
			candidate, ok = input["ToolName"].(string)
			if !ok {
				return ""
			}
		}
		if declared, ok := input["ToolName"].(string); ok && declared != "" && declared != candidate {
			return ""
		}
	}
	if !agyHostedToolID(candidate) {
		return ""
	}
	return "mcp__" + toolmeta.HostedServerName + "__" + candidate
}

// AGY attribution affects presentation only. It cannot defer a provider gate.
func agyRoutedPermission(request acpsdk.RequestPermissionRequest) (hostedToolCall, bool) {
	raw, ok := request.ToolCall.RawInput.Value()
	if !ok {
		return hostedToolCall{}, false
	}
	input, ok := decodeAgyToolUpdate(raw)
	if !ok || input["ServerName"] != toolmeta.HostedServerName || input["ToolName"] != toolmeta.RouterToolID {
		return hostedToolCall{}, false
	}
	return newHostedToolCall(toolmeta.RouterToolID, input["Arguments"])
}

func agyHostedToolID(candidate string) bool {
	if !strings.HasPrefix(candidate, "compozy__") || len(candidate) == len("compozy__") {
		return false
	}
	for _, char := range candidate {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') &&
			(char < '0' || char > '9') && char != '_' && char != '-' {
			return false
		}
	}
	return true
}

func agyCopyString(values map[string]any, target string, sources ...string) {
	if _, exists := values[target]; exists {
		return
	}
	for _, source := range sources {
		if value, ok := values[source].(string); ok {
			values[target] = value
			return
		}
	}
}

func agyNonzeroExit(output map[string]any) bool {
	for _, key := range []string{"exit_code", "exitCode"} {
		if number, ok := output[key].(json.Number); ok {
			code, err := number.Float64()
			return err == nil && code != 0
		}
	}
	return false
}

func agyTodos(input map[string]any) ([]map[string]any, bool) {
	steps, ok := input["steps"].([]any)
	if !ok {
		return nil, false
	}
	todos := make([]map[string]any, 0, len(steps))
	for _, value := range steps {
		step, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		title, ok := step["title"].(string)
		if !ok || strings.TrimSpace(title) == "" {
			return nil, false
		}
		status, ok := step["status"].(string)
		if !ok {
			return nil, false
		}
		switch status {
		case "done":
			status = "completed"
		case "pending", "in_progress":
		default:
			return nil, false
		}
		todos = append(todos, map[string]any{contentField: title, "status": status})
	}
	return todos, true
}

func agyEditPresentation(input, raw map[string]any, previousName string) (string, map[string]any) {
	if input != nil {
		return agyEditInput(input, raw, previousName), input
	}
	if content, ok := raw[contentField].([]any); ok {
		for _, value := range content {
			if diff, ok := value.(map[string]any); ok && diff["type"] == "diff" {
				input = make(map[string]any)
				return agyEditInput(input, raw, previousName), input
			}
		}
	}
	// An update with only locations carries no presentation input. A nonempty input here would
	// replace the retained edit arguments, or block the complete arguments that arrive later.
	if previousName == providerNativeToolIDWrite {
		return previousName, nil
	}
	return agyEditToolName, nil
}

func agyEditInput(input, raw map[string]any, previousName string) string {
	agyCopyString(input, "file_path", "Path", "TargetFile")
	agyCopyString(input, "old_string", "Target", "TargetContent")
	agyCopyString(input, "new_string", "Replacement", "ReplacementContent")
	agyCopyString(input, contentField, "Content", "CodeContent")
	locations, ok := raw["locations"].([]any)
	if ok && len(locations) > 0 {
		location := agyToolObject(locations[0])
		if path, ok := location["path"].(string); ok && path != "" {
			input["file_path"] = path
		}
		if line, ok := location["line"].(json.Number); ok {
			input["line"] = line
		}
	}
	content, ok := raw[contentField].([]any)
	if !ok {
		content = nil
	}
	for _, value := range content {
		diff, ok := value.(map[string]any)
		if !ok || diff["type"] != "diff" {
			continue
		}
		if path, ok := diff["path"].(string); ok && path != "" {
			input["file_path"] = path
		}
		if old, ok := diff["oldText"].(string); ok {
			input["old_string"] = old
		} else if diff["oldText"] == nil {
			input["old_string"] = ""
		}
		if next, ok := diff["newText"].(string); ok {
			input["new_string"] = next
		}
		break
	}
	if _, exists := input["new_string"]; exists {
		return agyEditToolName
	}
	if _, exists := input[contentField]; exists || previousName == providerNativeToolIDWrite {
		return providerNativeToolIDWrite
	}
	return agyEditToolName
}
