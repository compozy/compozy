package core

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/transcript"
)

func (e *PromptStreamEncoder) emitAgentMessage(writer FlushWriter, event acp.AgentEvent) error {
	if err := e.ensureTextStarted(writer, event.ParentToolCallID()); err != nil {
		return err
	}
	return WriteSSE(writer, SSEMessage{
		Data: promptDeltaPayload{Type: "text-delta", ID: e.textBlockID, Delta: event.Text},
	})
}

func (e *PromptStreamEncoder) emitThought(writer FlushWriter, event acp.AgentEvent) error {
	if err := e.ensureReasoningStarted(writer); err != nil {
		return err
	}
	return WriteSSE(writer, SSEMessage{
		Data: promptDeltaPayload{Type: "reasoning-delta", ID: e.reasoningBlockID, Delta: event.Text},
	})
}

func (e *PromptStreamEncoder) emitToolCall(writer FlushWriter, event acp.AgentEvent) error {
	if err := e.closeOpenBlocks(writer); err != nil {
		return err
	}
	toolCallID := e.toolCallID(event)
	if err := e.ensureToolCallStarted(writer, toolCallID, event); err != nil {
		return err
	}
	if err := e.ensureToolInputAvailable(writer, toolCallID, event, false); err != nil {
		return err
	}
	if err := WriteSSE(writer, SSEMessage{
		Data: promptDataEventEnvelope{Type: "data-compozy-event", Data: promptAgentEventPayloadFromEvent(event)},
	}); err != nil {
		return err
	}
	if err := e.emitSubagentPart(writer, event); err != nil {
		return err
	}
	return e.emitSessionMessagePart(writer, event)
}

// emitSubagentPart writes the card the transcript projection derives from this
// event (a provider-native Agent/Task call, a successful delegate result).
func (e *PromptStreamEncoder) emitSubagentPart(writer FlushWriter, event acp.AgentEvent) error {
	payload, ok := e.subagentCard(event)
	if !ok {
		return nil
	}
	payload.Title = promptRedactString(payload.Title)
	return WriteSSE(writer, SSEMessage{
		Data: promptSubagentDataPayload{Type: "data-compozy-subagent", ID: payload.SubagentID, Data: payload},
	})
}

// subagentCard prefers the card the session derived from the persisted event
// (the decoded event no longer holds the tool result) and derives one from the
// event itself only when it arrived without that annotation.
func (e *PromptStreamEncoder) subagentCard(event acp.AgentEvent) (transcript.UISubagentPayload, bool) {
	if card := event.SubagentCard(); len(card) > 0 {
		var payload transcript.UISubagentPayload
		if json.Unmarshal(card, &payload) == nil && payload.SubagentID != "" {
			return payload, true
		}
	}
	content, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		return transcript.UISubagentPayload{}, false
	}
	return transcript.SubagentPartForStoredEvent(store.SessionEvent{
		SessionID: e.sessionID,
		TurnID:    event.TurnID,
		Type:      event.Type,
		Content:   content,
	})
}

func (e *PromptStreamEncoder) emitToolResult(writer FlushWriter, event acp.AgentEvent) error {
	if err := e.closeOpenBlocks(writer); err != nil {
		return err
	}
	toolCallID := e.toolCallID(event)
	if err := e.ensureToolCallStarted(writer, toolCallID, event); err != nil {
		return err
	}
	if err := e.ensureToolInputAvailable(writer, toolCallID, event, true); err != nil {
		return err
	}
	output := promptAgentEventPayloadFromEvent(event)
	if result := event.BrowserToolResult(e.tools[toolCallID].ToolIdentity()); len(result) > 0 {
		output.Raw = result
	} else if len(event.Raw) == 0 {
		// The shared payload uses JSON null for missing data. Omit it from the tool result.
		output.Raw = nil
	}
	if err := WriteSSE(writer, SSEMessage{
		Data: promptToolOutputAvailablePayload{
			Type:             "tool-output-available",
			ToolCallID:       toolCallID,
			Output:           output,
			ProviderMetadata: e.toolMetadata(toolCallID),
		},
	}); err != nil {
		return err
	}
	e.toolCompleted[toolCallID] = struct{}{}
	if err := e.emitSubagentPart(writer, event); err != nil {
		return err
	}
	return e.emitSessionMessagePart(writer, event)
}

func (e *PromptStreamEncoder) emitUnresolvedToolResults(writer FlushWriter, event acp.AgentEvent) error {
	toolCallIDs := make([]string, 0, len(e.toolStarted))
	for toolCallID := range e.toolStarted {
		if _, completed := e.toolCompleted[toolCallID]; !completed {
			toolCallIDs = append(toolCallIDs, toolCallID)
		}
	}
	slices.Sort(toolCallIDs)
	for _, toolCallID := range toolCallIDs {
		errorText := "Tool call ended before returning a result."
		raw, err := json.Marshal(map[string]string{"error": errorText})
		if err != nil {
			return err
		}
		synthetic := acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			TurnID:     event.TurnID,
			Timestamp:  event.Timestamp,
			ToolCallID: toolCallID,
			Title:      e.toolNameByID(toolCallID),
			Error:      errorText,
			Raw:        raw,
		}
		outcome := toolmeta.ToolOutcome(e.tools[toolCallID].ToolOutcome)
		if outcome == "" {
			outcome = toolmeta.OutcomeFailed
			if event.PromptStopReason == acp.PromptStopReasonCancelled || event.StopReason == "canceled" ||
				event.StopReason == string(acp.PromptStopReasonCancelled) {
				outcome = toolmeta.OutcomeCanceled
			}
		}
		synthetic = synthetic.WithToolIdentity(
			toolmeta.ToolIdentity{Outcome: outcome, Visibility: toolmeta.VisibilityVisible},
			nil,
		)
		if err := e.emitToolResult(writer, synthetic); err != nil {
			return err
		}
	}
	return nil
}

func (e *PromptStreamEncoder) emitPermission(writer FlushWriter, event acp.AgentEvent) error {
	if err := e.closeOpenBlocks(writer); err != nil {
		return err
	}
	decision := transcript.PermissionDecision(event)
	if decision.Outcome != "" {
		part, ok := e.tools[decision.CallID]
		if !ok {
			part, ok = e.seeds[decision.CallID]
		}
		if ok && part.ToolOutcome == "" {
			part.MergeToolIdentity(toolmeta.ToolIdentity{Outcome: decision.Outcome}, nil)
			e.tools[decision.CallID] = part
			delete(e.seeds, decision.CallID)
			if _, started := e.toolStarted[decision.CallID]; !started {
				if err := e.ensureToolCallStarted(
					writer,
					decision.CallID,
					acp.AgentEvent{ToolCallID: decision.CallID},
				); err != nil {
					return err
				}
			}
		}
	}
	return WriteSSE(writer, SSEMessage{
		Data: promptDataEventEnvelope{
			Type: "data-compozy-permission",
			ID:   promptPermissionDataPartID(event),
			Data: promptAgentEventPayloadFromEvent(event),
		},
	})
}

func (e *PromptStreamEncoder) emitError(writer FlushWriter, event acp.AgentEvent) error {
	if event.ProviderError != nil {
		if err := e.emitGenericEvent(writer, event); err != nil {
			return err
		}
	}
	if err := e.closeOpenBlocks(writer); err != nil {
		return err
	}
	if err := WriteSSE(writer, SSEMessage{
		Data: promptErrorPayload{
			Type:      promptStreamErrorKey,
			ErrorText: e.errorText(event),
			Failure:   SessionFailurePayloadFromStore(event.Failure),
		},
	}); err != nil {
		return err
	}
	return e.finish(writer, event)
}

func (e *PromptStreamEncoder) emitGenericEvent(writer FlushWriter, event acp.AgentEvent) error {
	if err := e.closeOpenBlocks(writer); err != nil {
		return err
	}
	return WriteSSE(writer, SSEMessage{Data: promptDataEventEnvelope{
		Type: "data-compozy-event", Data: promptAgentEventPayloadFromEvent(event),
	}})
}

func (e *PromptStreamEncoder) toolCallID(event acp.AgentEvent) string {
	toolCallID := strings.TrimSpace(event.ToolCallID)
	if toolCallID == "" {
		return e.messageID + "-tool"
	}
	return toolCallID
}

func (e *PromptStreamEncoder) ensureToolCallStarted(
	writer FlushWriter,
	toolCallID string,
	event acp.AgentEvent,
) error {
	e.mergeTool(toolCallID, event)
	if _, ok := e.toolStarted[toolCallID]; ok {
		return nil
	}
	e.toolStarted[toolCallID] = struct{}{}
	return WriteSSE(writer, SSEMessage{
		Data: promptToolInputStartPayload{
			Type:             "tool-input-start",
			ToolCallID:       toolCallID,
			ToolName:         e.toolNameByID(toolCallID),
			ProviderMetadata: e.toolMetadata(toolCallID),
		},
	})
}

func (e *PromptStreamEncoder) ensureToolInputAvailable(
	writer FlushWriter,
	toolCallID string,
	event acp.AgentEvent,
	force bool,
) error {
	if _, ok := e.toolInputsReady[toolCallID]; ok {
		return nil
	}

	input, ok := promptNormalizedToolInput(event)
	if !ok || !promptToolInputReady(input) {
		if !force {
			return nil
		}
		if _, ok := e.toolInputPending[toolCallID]; ok {
			return nil
		}
		e.toolInputPending[toolCallID] = struct{}{}
		input = map[string]any{}
	} else {
		delete(e.toolInputPending, toolCallID)
		e.toolInputsReady[toolCallID] = struct{}{}
	}

	return WriteSSE(writer, SSEMessage{
		Data: promptToolInputAvailablePayload{
			Type:             "tool-input-available",
			ToolCallID:       toolCallID,
			ToolName:         e.toolNameByID(toolCallID),
			Input:            input,
			ProviderMetadata: e.toolMetadata(toolCallID),
		},
	})
}

func (e *PromptStreamEncoder) errorText(event acp.AgentEvent) string {
	errorText := strings.TrimSpace(event.Error)
	if errorText == "" {
		errorText = strings.TrimSpace(event.Text)
	}
	return errorText
}

// SeedUnresolvedTools retains only active metadata. A seed emits no frames until its call resumes.
func (e *PromptStreamEncoder) SeedUnresolvedTools(parts []transcript.UIMessagePart) {
	e.seeds = make(map[string]transcript.UIMessagePart)
	for _, part := range parts {
		if part.ToolCallID == "" || part.ToolOutcome != "" ||
			(part.State != "input-streaming" && part.State != "input-available") {
			continue
		}
		part.Input, part.Output, part.RawInput, part.Data = nil, nil, nil, nil
		e.seeds[part.ToolCallID] = part
	}
}

func (e *PromptStreamEncoder) mergeTool(callID string, event acp.AgentEvent) {
	name := e.toolName(event)
	id := promptToolIdentity(name, event)
	part := e.tools[callID]
	if seed, ok := e.seeds[callID]; ok {
		delete(e.seeds, callID)
		input, ready := promptNormalizedToolInput(event)
		if event.Type == acp.EventTypeToolResult || name == "" && (!ready || !promptToolInputReady(input)) {
			part = seed
		}
	}
	if e.toolNames[callID] == "" && strings.HasPrefix(part.Type, "tool-") {
		e.toolNames[callID] = strings.TrimPrefix(part.Type, "tool-")
	}
	if name != "" && (e.toolNames[callID] == "" || id.Strength > part.ToolIdentityStrength) {
		e.toolNames[callID] = name
	}
	if parent := event.ParentToolCallID(); parent != "" {
		part.ParentToolCallID = parent
	}
	if event.Type == acp.EventTypeToolResult && id.Outcome == "" {
		id.Outcome = toolmeta.ExtractHostedResultOutcome(event.Raw, event.ToolError() || event.Error != "")
	}
	part.MergeToolIdentity(id, event.ToolPresentation())
	e.tools[callID] = part
}

func promptToolIdentity(name string, event acp.AgentEvent) toolmeta.ToolIdentity {
	// ACP can copy a display title into tool_name. Let the provider facts identify the Browser call.
	canonical := toolmeta.NormalizeHostedToolName(name)
	if name == strings.TrimSpace(event.Title) && event.ProviderToolName() == "" &&
		strings.HasPrefix(canonical, "compozy__browser_") &&
		(!event.ToolIdentityEnriched() || event.ToolIdentity().CanonicalToolID == canonical) {
		name = ""
	} else if event.ToolIdentityEnriched() {
		return event.ToolIdentity()
	}
	input := event.ToolInput()
	if len(input) == 0 {
		if value, ok := promptNormalizedToolInput(event); ok {
			if encoded, err := json.Marshal(value); err == nil {
				input = encoded
			}
		}
	}
	facts := toolmeta.IdentityInput{
		ToolName: name, ProviderToolName: event.ProviderToolName(), Title: event.Title,
		ToolKind: event.ToolKind(), RawInput: input, ToolError: event.ToolError() || event.Error != "",
		IsResult: event.Type == acp.EventTypeToolResult,
	}
	if facts.IsResult {
		facts.RawResult = event.Raw
	}
	inferred := toolmeta.InferCanonicalIdentity(facts)
	if event.ToolIdentityEnriched() && inferred.CanonicalToolID == canonical {
		id := event.ToolIdentity()
		id.Strength = min(id.Strength, inferred.Strength)
		return id
	}
	return inferred
}

func (e *PromptStreamEncoder) toolMetadata(callID string) *promptProviderMetadata {
	part := e.tools[callID]
	return &promptProviderMetadata{Compozy: promptCompozyPartMetadata{
		ParentToolCallID: part.ParentToolCallID, CanonicalToolID: part.CanonicalToolID,
		ToolCategory: part.ToolCategory, ToolKind: part.ToolKind, MCPServer: part.MCPServer, MCPTool: part.MCPTool,
		ToolTarget: part.ToolTarget, ToolVisibility: part.ToolVisibility, ToolOutcome: part.ToolOutcome,
		ToolIdentityStrength: part.ToolIdentityStrength, ToolPresentation: part.ToolPresentation,
	}}
}
