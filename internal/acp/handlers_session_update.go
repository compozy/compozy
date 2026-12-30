package acp

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

func (p *AgentProcess) translateSessionUpdate(
	notification acpsdk.SessionNotification,
	rawUpdate json.RawMessage,
	active *activePromptState,
) (AgentEvent, error) {
	event := translateSessionUpdate(notification, rawUpdate, active.id())
	if (event.Type != EventTypeToolCall && event.Type != EventTypeToolResult) ||
		!config.IsNativeAgyACPLaunch(p.Command, p.Args) {
		return event, nil
	}
	return normalizeAgyToolCall(event, active.agyToolProjection(event.ToolCallID))
}

func translateSessionUpdate(
	notification acpsdk.SessionNotification,
	rawUpdate json.RawMessage,
	turnID string,
) AgentEvent {
	event := AgentEvent{
		SessionID: string(notification.SessionId),
		TurnID:    turnID,
		Timestamp: timeNowUTC(),
		// wireSessionNotification already owns a copy of the update.
		Raw: rawUpdate,
	}

	var meta acpsdk.Meta
	update := &notification.Update
	switch {
	case update.UserMessageChunk != nil:
		event.Type = EventTypeUserMessage
		event.Text = extractContentText(update.UserMessageChunk.Content)
		meta = update.UserMessageChunk.Meta
	case update.AgentMessageChunk != nil:
		event.Type = EventTypeAgentMessage
		event.Text = extractContentText(update.AgentMessageChunk.Content)
		meta = update.AgentMessageChunk.Meta
	case update.AgentThoughtChunk != nil:
		event.Type = EventTypeThought
		event.Text = extractContentText(update.AgentThoughtChunk.Content)
		meta = update.AgentThoughtChunk.Meta
	case update.ToolCall != nil:
		call := update.ToolCall
		event.Type = EventTypeToolCall
		event.Title = call.Title
		event.ToolCallID = string(call.ToolCallId)
		name := ""
		if call.Name != nil {
			name = *call.Name
		}
		attachToolUpdatePayload(&event, name, call.Kind, call.RawInput, call.Status)
		meta = call.Meta
	case update.ToolCallUpdate != nil:
		translateToolCallUpdate(&event, update.ToolCallUpdate)
		meta, _ = update.ToolCallUpdate.Meta.Value()
	case update.Plan != nil:
		event.Type = EventTypePlan
		meta = update.Plan.Meta
	case update.AvailableCommandsUpdate != nil:
		event.Type = EventTypeAvailableCommands
		event.Title = SystemEventTitleAvailableCommandsUpdate
		event = event.WithAvailableCommands(availableCommandNames(update.AvailableCommandsUpdate.AvailableCommands))
		meta = update.AvailableCommandsUpdate.Meta
	case update.CurrentModeUpdate != nil:
		event.Type = EventTypeSystem
		event.Title = sessionUpdateCurrentMode
		meta = update.CurrentModeUpdate.Meta
	case update.ConfigOptionUpdate != nil:
		event.Type = EventTypeSystem
		event.Title = sessionUpdateConfigOption
		meta = update.ConfigOptionUpdate.Meta
	case update.SessionInfoUpdate != nil:
		event.Type = EventTypeSystem
		meta, _ = update.SessionInfoUpdate.Meta.Value()
	case update.PlanUpdate != nil:
		event.Type = EventTypeSystem
		meta = update.PlanUpdate.Meta
	case update.PlanRemoved != nil:
		event.Type = EventTypeSystem
		meta = update.PlanRemoved.Meta
	default:
		event.Type = EventTypeSystem
	}
	if raw := meta["claudeCode"]; len(raw) > 0 {
		liftClaudeCodeMetadata(&event, raw)
	}
	return event
}

func translateToolCallUpdate(event *AgentEvent, patch *acpsdk.SessionToolCallUpdate) {
	event.ToolCallID = string(patch.ToolCallId)
	event.Title, _ = patch.Title.Value()
	status, _ := patch.Status.Value()
	event.Type = EventTypeToolCall
	if status == acpsdk.ToolCallStatusCompleted || status == acpsdk.ToolCallStatusFailed {
		event.Type = EventTypeToolResult
	}
	name, _ := patch.Name.Value()
	kind, _ := patch.Kind.Value()
	input, _ := patch.RawInput.Value()
	attachToolUpdatePayload(event, name, kind, input, status)
}

func attachToolUpdatePayload(
	event *AgentEvent,
	name string,
	kind acpsdk.ToolKind,
	input json.RawMessage,
	status acpsdk.ToolCallStatus,
) {
	// Projection compares input digests. Normalize key order without rounding provider numbers.
	if len(input) > 0 {
		if ordered, err := jsontext.AppendFormat(nil, input, jsontext.ReorderRawObjects(true)); err == nil {
			input = ordered
		}
	}
	if status != "" || name != "" {
		*event = event.WithProviderToolMetadata(event.ParentToolCallID(), name, string(status))
	}
	*event = event.WithTool(strings.TrimSpace(event.Title), input, status == acpsdk.ToolCallStatusFailed).
		WithToolKind(string(kind))
}

func availableCommandNames(commands []acpsdk.AvailableCommand) []store.SessionAdvertisedCommand {
	result := make([]store.SessionAdvertisedCommand, 0, len(commands))
	for _, command := range commands {
		name := strings.TrimSpace(command.Name)
		if name == "" {
			continue
		}
		next := store.SessionAdvertisedCommand{
			Name:        name,
			Description: strings.TrimSpace(command.Description),
		}
		if command.Input != nil && command.Input.Unstructured != nil {
			next.Input = &store.SessionAdvertisedCommandInput{
				Hint: strings.TrimSpace(command.Input.Unstructured.Hint),
			}
		}
		result = append(result, next)
	}
	return result
}

func liftClaudeCodeMetadata(event *AgentEvent, rawMeta json.RawMessage) {
	var meta struct {
		MCPServer       json.RawMessage `json:"mcpServer"`
		ParentToolUseID string          `json:"parentToolUseId"`
		ToolName        string          `json:"toolName"`
		ToolResponse    json.RawMessage `json:"toolResponse"`
	}
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return
	}
	if meta.ToolName == "" {
		meta.ToolName = event.ProviderToolName()
	}
	*event = event.WithProviderToolMetadata(
		meta.ParentToolUseID,
		meta.ToolName,
		event.ToolStatus(),
	)
	if raw := meta.MCPServer; len(raw) > 0 {
		var server struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		}
		if json.Unmarshal(raw, &server) != nil && json.Unmarshal(raw, &server.Name) != nil {
			server.Name = ""
		}
		if server.Name != "" {
			payload := event.clonePayload()
			payload.providerMCPServer = server.Name
			payload.providerMCPSource = server.Source
			event.payload = payload
		}
	}
	if claudeToolResponseAsync(meta.ToolResponse) {
		*event = event.WithProviderToolAsync()
	}
}

// claudeToolResponseAsync reads the PostToolUse markers claude-agent-acp keeps on
// `toolResponse`: an Agent/Task call that ran in the background reports
// `status: "async_launched"` (with `isAsync: true`) instead of its result.
// Other tools may carry a non-object toolResponse, which is not a marker.
func claudeToolResponseAsync(raw json.RawMessage) bool {
	var markers struct {
		Status  string `json:"status"`
		IsAsync bool   `json:"isAsync"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &markers) != nil {
		return false
	}
	return markers.IsAsync || markers.Status == "async_launched"
}
