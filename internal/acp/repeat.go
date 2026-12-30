package acp

import (
	"encoding/json"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/toolmeta"
)

// RepeatGate returns true if a permission request must be refused.
type RepeatGate func(ProviderRepeatCall) bool

type ProviderRepeatCall struct {
	TurnID, CallID, ToolID                       string
	Input, Result                                json.RawMessage
	Permission, Pending, Completed, Failed, Wait bool
}

// Repeat checks need the native name of a wait even when the provider
// classifies it as a generic read. Keep permission identities unchanged.
func repeatWait(payload providerNativeToolUpdatePayload, id string) bool {
	payload.Kind = ""
	name := payload.toolID(id)
	switch strings.ToLower(name) {
	case "taskoutput", "bashoutput", "wait_agent", "wait":
		return true
	}
	return false
}

func (p *AgentProcess) denyRepeatedCall(turnID string, request acpsdk.RequestPermissionRequest) bool {
	if p.permissions.repeatGate == nil || turnID == "" {
		return false
	}
	if _, hosted := p.hostedToolCall(request); hosted {
		return false
	}
	tool, ok, err := decodeProviderNativePermissionRequest(request)
	if !ok || err != nil {
		return false
	}
	name, _ := request.ToolCall.Name.Value()
	meta, _ := request.ToolCall.Meta.Value()
	payload := providerNativeToolUpdatePayload{Name: name, Meta: meta}
	return p.permissions.repeatGate(ProviderRepeatCall{
		TurnID: turnID, CallID: string(request.ToolCall.ToolCallId),
		ToolID: tool.ToolID, Wait: repeatWait(payload, tool.ToolID), Input: tool.Input, Permission: true,
	})
}

func (p *AgentProcess) rejectRepeatedCall(
	turnID, requestID string, request acpsdk.RequestPermissionRequest,
) acpsdk.RequestPermissionResponse {
	outcome, decision := acpsdk.NewRequestPermissionOutcomeCancelled(), decisionCanceled
	for _, option := range request.Options {
		if option.Kind == acpsdk.PermissionOptionKindRejectOnce {
			outcome, decision = acpsdk.NewRequestPermissionOutcomeSelected(option.OptionId), decisionRejectOnce
			break
		}
	}
	resource, title := permissionRequestDisplay(request)
	p.emitPermissionEvent(
		string(request.SessionId),
		turnID,
		requestID,
		title,
		string(request.ToolCall.ToolCallId),
		resource,
		decision,
		"repeated_without_progress",
		buildPermissionEventRaw(requestID, decision, request),
	)
	return acpsdk.RequestPermissionResponse{Outcome: outcome}
}

func (p *AgentProcess) observeRepeatedCall(event AgentEvent) {
	if p.permissions.repeatGate == nil || event.TurnID == "" || event.ToolCallID == "" ||
		(event.Type != EventTypeToolCall && event.Type != EventTypeToolResult) || p.executionPolicy == ExecutionPolicyTriage {
		return
	}
	// The registry already counts the final input and result of hosted calls.
	if event.ProviderMCPServer() == toolmeta.HostedServerName ||
		strings.HasPrefix(event.ProviderToolName(), "mcp__"+toolmeta.HostedServerName+"__") {
		return
	}
	if _, hosted := p.hostedAnnounced.lookup(event.ToolCallID); hosted {
		return
	}
	if _, hosted := codexHostedToolCall(event.ToolInput()); hosted {
		return
	}
	var payload providerNativeToolUpdatePayload
	var id string
	var input json.RawMessage
	if json.Unmarshal(event.Raw, &payload) == nil {
		input = payload.ToolInput
		id = payload.toolID(event.Title)
	}
	if len(input) == 0 {
		input = event.ToolInput()
	}
	status := acpsdk.ToolCallStatus(event.ToolStatus())
	call := ProviderRepeatCall{
		TurnID: event.TurnID,
		CallID: event.ToolCallID,
		ToolID: id, Wait: repeatWait(payload, id),
		Input:   input,
		Pending: status == acpsdk.ToolCallStatusPending,
		Failed:  event.ToolError() || status == acpsdk.ToolCallStatusFailed,
		Completed: event.Type == EventTypeToolResult || status == acpsdk.ToolCallStatusCompleted ||
			status == acpsdk.ToolCallStatusFailed,
	}
	if call.Completed {
		call.Result = providerRepeatResult(event)
	}
	p.permissions.repeatGate(call)
}

// Ignore transport fields such as toolCallId and timestamps when comparing results.
func providerRepeatResult(event AgentEvent) json.RawMessage {
	var payload struct {
		RawOutput, Content json.RawMessage
		Meta               struct {
			ClaudeCode struct{ ToolResponse json.RawMessage }
		} `json:"_meta"`
	}
	if json.Unmarshal(event.Raw, &payload) == nil {
		for _, result := range []json.RawMessage{payload.RawOutput, payload.Meta.ClaudeCode.ToolResponse, payload.Content} {
			if len(result) > 0 && string(result) != "null" {
				return result
			}
		}
	}
	raw, err := json.Marshal([]string{event.Text, event.Error, event.ToolErrorDetail()})
	if err != nil {
		return nil
	}
	return raw
}
