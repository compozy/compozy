package acp

import (
	"encoding/json"
	"fmt"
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
	event, err := translateSessionUpdate(notification, rawUpdate, active.id())
	if err != nil || (event.Type != EventTypeToolCall && event.Type != EventTypeToolResult) ||
		!config.IsNativeAgyACPLaunch(p.Command, p.Args) {
		return event, err
	}
	return normalizeAgyToolCall(event, active.agyToolProjection(event.ToolCallID))
}

func translateSessionUpdate(
	notification acpsdk.SessionNotification,
	rawUpdate json.RawMessage,
	turnID string,
) (AgentEvent, error) {
	event := AgentEvent{
		SessionID: string(notification.SessionId),
		TurnID:    turnID,
		Timestamp: timeNowUTC(),
		// wireSessionNotification already owns a copy of the update.
		Raw: rawUpdate,
	}

	switch {
	case notification.Update.UserMessageChunk != nil:
		event.Type = EventTypeUserMessage
		event.Text = extractContentText(notification.Update.UserMessageChunk.Content)
	case notification.Update.AgentMessageChunk != nil:
		event.Type = EventTypeAgentMessage
		event.Text = extractContentText(notification.Update.AgentMessageChunk.Content)
		if notification.Update.AgentMessageChunk.Meta == nil {
			return event, nil
		}
	case notification.Update.AgentThoughtChunk != nil:
		event.Type = EventTypeThought
		event.Text = extractContentText(notification.Update.AgentThoughtChunk.Content)
		if notification.Update.AgentThoughtChunk.Meta == nil {
			return event, nil
		}
	case notification.Update.ToolCall != nil:
		toolCall := notification.Update.ToolCall
		event.Type = EventTypeToolCall
		event.Title = toolCall.Title
		event.ToolCallID = string(toolCall.ToolCallId)
		if err := attachToolUpdatePayload(
			&event,
			toolCall.Title,
			&toolCall.Kind,
			toolCall.RawInput,
			&toolCall.Status,
		); err != nil {
			return AgentEvent{}, err
		}
	case notification.Update.ToolCallUpdate != nil:
		update := notification.Update.ToolCallUpdate
		translateToolCallUpdate(&event, update)
		title := ""
		if update.Title != nil {
			title = *update.Title
		}
		if err := attachToolUpdatePayload(&event, title, update.Kind, update.RawInput, update.Status); err != nil {
			return AgentEvent{}, err
		}
	case notification.Update.Plan != nil:
		event.Type = EventTypePlan
	case notification.Update.AvailableCommandsUpdate != nil:
		event.Type = EventTypeAvailableCommands
		event.Title = SystemEventTitleAvailableCommandsUpdate
		event = event.WithAvailableCommands(availableCommandNames(
			notification.Update.AvailableCommandsUpdate.AvailableCommands,
		))
	case notification.Update.CurrentModeUpdate != nil:
		event.Type = EventTypeSystem
		event.Title = sessionUpdateCurrentMode
	case notification.Update.ConfigOptionUpdate != nil:
		event.Type = EventTypeSystem
		event.Title = sessionUpdateConfigOption
	default:
		event.Type = EventTypeSystem
	}

	liftClaudeCodeMetadata(&event)
	return event, nil
}

func attachToolUpdatePayload(
	event *AgentEvent,
	title string,
	kind *acpsdk.ToolKind,
	rawInput any,
	status *acpsdk.ToolCallStatus,
) error {
	toolKind := ""
	if kind != nil {
		toolKind = strings.TrimSpace(string(*kind))
	}
	var input json.RawMessage
	if rawInput != nil {
		encoded, err := json.Marshal(rawInput)
		if err != nil {
			return fmt.Errorf("acp: encode tool raw input: %w", err)
		}
		input = encoded
	}
	if status != nil {
		*event = event.WithProviderToolMetadata(event.ParentToolCallID(), event.ProviderToolName(), string(*status))
	}
	failed := status != nil && *status == acpsdk.ToolCallStatusFailed
	*event = event.WithTool(strings.TrimSpace(title), input, failed).WithToolKind(toolKind)
	return nil
}

func translateToolCallUpdate(event *AgentEvent, update *acpsdk.SessionToolCallUpdate) {
	event.ToolCallID = string(update.ToolCallId)
	if update.Title != nil {
		event.Title = *update.Title
	}
	if update.Status != nil &&
		(*update.Status == acpsdk.ToolCallStatusCompleted || *update.Status == acpsdk.ToolCallStatusFailed) {
		event.Type = EventTypeToolResult
		return
	}
	event.Type = EventTypeToolCall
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

func liftClaudeCodeMetadata(event *AgentEvent) {
	var envelope struct {
		Meta struct {
			ClaudeCode struct {
				MCPServer       json.RawMessage `json:"mcpServer"`
				ParentToolUseID string          `json:"parentToolUseId"`
				ToolName        string          `json:"toolName"`
				ToolResponse    json.RawMessage `json:"toolResponse"`
			} `json:"claudeCode"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(event.Raw, &envelope); err != nil {
		return
	}
	*event = event.WithProviderToolMetadata(
		envelope.Meta.ClaudeCode.ParentToolUseID,
		envelope.Meta.ClaudeCode.ToolName,
		event.ToolStatus(),
	)
	if raw := envelope.Meta.ClaudeCode.MCPServer; len(raw) > 0 {
		var server struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &server) != nil && json.Unmarshal(raw, &server.Name) != nil {
			server.Name = ""
		}
		if server.Name != "" {
			payload := event.clonePayload()
			payload.providerMCPServer = server.Name
			event.payload = payload
		}
	}
	if claudeToolResponseAsync(envelope.Meta.ClaudeCode.ToolResponse) {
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
