package acp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/toolmeta"
)

func (p *AgentProcess) normalizeAgyToolCall(event AgentEvent) (AgentEvent, error) {
	if event.Type != EventTypeToolCall && event.Type != EventTypeToolResult {
		return event, nil
	}
	previous := p.agyToolProjection(event.ToolCallID)
	kind := firstTrimmedNonEmpty(event.ToolKind(), previous.kind)
	title := firstTrimmedNonEmpty(event.Title, previous.title)
	name := firstTrimmedNonEmpty(event.ToolName(), previous.name)
	raw, ok := decodeAgyToolUpdate(event.Raw)
	if !ok {
		// Normalization only improves presentation, so an unreadable update keeps its provider shape.
		return event, nil
	}
	input, _ := raw["rawInput"].(map[string]any)
	input = maps.Clone(input)
	output, _ := raw["rawOutput"].(map[string]any)
	failed := event.ToolError()
	if hosted, arguments := agyHostedTool(title, input); hosted != "" {
		name, input = hosted, arguments
	} else if strings.HasPrefix(previous.name, "mcp__"+toolmeta.HostedServerName+"__") {
		name = previous.name
	} else {
		switch kind {
		case "execute":
			name, failed = agyExecute(event, title, input, output)
		case "edit":
			if input == nil {
				input = make(map[string]any)
			}
			name = agyEditInput(input, raw, previous.name)
			agyEditOutput(input, raw)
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
	encodedInput := event.ToolInput()
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return AgentEvent{}, fmt.Errorf("acp: encode agy tool input: %w", err)
		}
		encodedInput = encoded
	}
	encodedRaw, err := json.Marshal(raw)
	if err != nil {
		return AgentEvent{}, fmt.Errorf("acp: encode agy tool update: %w", err)
	}
	event.Raw = encodedRaw
	event = event.WithTool(name, encodedInput, failed).WithToolKind(kind)
	status := event.ToolStatus()
	if failed && status == "completed" {
		status = "failed"
	}
	return event.WithProviderToolMetadata(event.ParentToolCallID(), name, status), nil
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
	agyCopyString(output, "stdout", "output", "combinedOutput", "combined_output")
	failed := event.ToolError() || event.ToolStatus() == "completed" && agyNonzeroExit(output)
	return "Bash", failed
}

func (p *AgentProcess) agyToolProjection(id string) toolCallProjection {
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active == nil {
		return toolCallProjection{}
	}
	active.sendMu.Lock()
	defer active.sendMu.Unlock()
	return active.seenToolCalls[strings.TrimSpace(id)]
}

func agyHostedTool(title string, input map[string]any) (string, map[string]any) {
	title = strings.TrimSuffix(strings.TrimSpace(title), "?")
	var candidate string
	for _, prefix := range []string{"Run ", "Running ", "MCP Tool "} {
		if value, ok := strings.CutPrefix(title, prefix); ok {
			candidate = value
			break
		}
	}
	if candidate == "" {
		return "", input
	}
	if tool, ok := strings.CutPrefix(candidate, "mcp_"+toolmeta.HostedServerName+"_"); ok {
		candidate = tool
	} else {
		server, _ := input["ServerName"].(string)
		if server != toolmeta.HostedServerName {
			return "", input
		}
		if candidate == "call_mcp_tool" {
			candidate, _ = input["ToolName"].(string)
		}
		if declared, _ := input["ToolName"].(string); declared != "" && declared != candidate {
			return "", input
		}
		if arguments, ok := input["Arguments"].(map[string]any); ok {
			input = arguments
		}
	}
	if !agyHostedToolID(candidate) {
		return "", input
	}
	input = maps.Clone(input)
	delete(input, "toolSummary")
	return "mcp__" + toolmeta.HostedServerName + "__" + candidate, input
}

func agyHostedToolID(candidate string) bool {
	if !strings.HasPrefix(candidate, "compozy__") || len(candidate) == len("compozy__") {
		return false
	}
	for _, char := range candidate {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
			char >= '0' && char <= '9' || char == '_' || char == '-') {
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
		status, _ := step["status"].(string)
		switch status {
		case "done":
			status = "completed"
		case "pending", "in_progress":
		default:
			return nil, false
		}
		todos = append(todos, map[string]any{"content": title, "status": status})
	}
	return todos, true
}

func agyEditInput(input, raw map[string]any, previousName string) string {
	agyCopyString(input, "file_path", "Path", "TargetFile")
	agyCopyString(input, "old_string", "Target", "TargetContent")
	agyCopyString(input, "new_string", "Replacement", "ReplacementContent")
	agyCopyString(input, "content", "Content", "CodeContent")
	locations, _ := raw["locations"].([]any)
	if len(locations) > 0 {
		location, _ := locations[0].(map[string]any)
		if path, ok := location["path"].(string); ok && path != "" {
			input["file_path"] = path
		}
		if line, ok := location["line"].(json.Number); ok {
			input["line"] = line
		}
	}
	content, _ := raw["content"].([]any)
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
		return "Edit"
	}
	if _, exists := input["content"]; exists || previousName == "Write" {
		return "Write"
	}
	return "Edit"
}

func agyEditOutput(input, raw map[string]any) {
	output, ok := raw["rawOutput"].(map[string]any)
	if !ok {
		if raw["rawOutput"] != nil {
			return
		}
		output = make(map[string]any)
	}
	if path, ok := input["file_path"].(string); ok {
		output["file_path"] = path
	}
	if content, ok := input["content"].(string); ok {
		output["content"] = content
	}
	if next, ok := input["new_string"].(string); ok {
		output["structuredPatch"] = []map[string]any{{
			"path": input["file_path"], "oldText": input["old_string"], "newText": next,
		}}
	}
	content, _ := raw["content"].([]any)
	diffs := make([]any, 0, len(content))
	for _, value := range content {
		if diff, ok := value.(map[string]any); ok && diff["type"] == "diff" {
			diffs = append(diffs, diff)
		}
	}
	if len(diffs) > 0 {
		output["structuredPatch"] = diffs
	}
	if len(output) > 0 {
		raw["rawOutput"] = output
	}
}
