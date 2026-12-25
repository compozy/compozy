package transcript

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/toolmeta"
)

func (b *uiMessageBuilder) applyToolCall(decoded *decodedStoredEvent) {
	b.closeActiveStreamPart()
	part, _ := b.ensureToolPart(decoded)
	part.mergeStoredTool(decoded)
	if part.State == uiToolStateOutput || part.State == uiToolStateError {
		if len(part.Input) == 0 || rawMessageIsEmptyObject(part.Input) {
			if input, ready := toolInputFromDecoded(decoded); ready {
				part.Input = input
				b.rememberToolInput(decoded, input)
			}
		} else if merged, changed := mergeFinalEditInput(
			part.Input,
			decoded.parsed.ToolInput,
			decoded.parsed.ToolName,
		); changed {
			part.Input = merged
			b.rememberToolInput(decoded, merged)
		}
		if part.State == uiToolStateError && part.ToolOutcome == string(toolmeta.OutcomeCompleted) {
			part.ToolOutcome = string(toolmeta.OutcomeFailed)
		}
		return
	}
	if input, ready := toolInputFromDecoded(decoded); ready {
		part.State = uiToolStateAvailable
		part.Input = input
		b.rememberToolInput(decoded, input)
		return
	}
	if part.State == "" {
		part.State = uiToolStateStreaming
	}
}

const jsonNullLiteral = "null"

func isNonNullJSON(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != jsonNullLiteral
}

func toolResultPayloadHasOutput(r *ToolResult) bool {
	if r == nil {
		return false
	}
	return r.Stdout != "" || r.Stderr != "" || r.FilePath != "" || r.Content != "" || r.Error != "" ||
		isNonNullJSON(r.StructuredPatch) || isNonNullJSON(r.RawOutput)
}

func rawToolOutputPresent(data json.RawMessage) bool {
	if len(data) == 0 {
		return false
	}
	var raw struct {
		Output  json.RawMessage `json:"rawOutput"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return false
	}
	if isNonNullJSON(raw.Output) {
		return true
	}
	content := strings.TrimSpace(string(raw.Content))
	return content != "" && content != jsonNullLiteral && content != "[]"
}

func (d *decodedStoredEvent) hasToolResultOutput() bool {
	if d == nil {
		return false
	}
	if d.parsed.ToolError || strings.TrimSpace(d.parsed.Text) != "" || strings.TrimSpace(d.agent.Error) != "" {
		return true
	}
	return toolResultPayloadHasOutput(d.parsed.ToolResult) || rawToolOutputPresent(d.agent.Raw)
}

func (b *uiMessageBuilder) applyToolResult(decoded *decodedStoredEvent) {
	b.closeActiveStreamPart()
	part, existed := b.ensureToolPart(decoded)
	part.mergeStoredTool(decoded)
	input := part.Input
	if len(input) == 0 {
		if next, ok := b.rememberedToolInput(decoded); ok {
			input = next
		} else if next, ready := toolInputFromDecoded(decoded); ready {
			input = next
			b.rememberToolInput(decoded, next)
		} else {
			input = acp.CloneRawMessage(emptyJSONObject)
		}
	}

	if merged, changed := mergeFinalEditInput(input, decoded.parsed.ToolInput, decoded.parsed.ToolName); changed {
		input = merged
		b.rememberToolInput(decoded, input)
	}
	part.Input = input

	if (part.State == uiToolStateOutput || part.State == uiToolStateError) && !decoded.hasToolResultOutput() {
		if part.State == uiToolStateError && part.ToolOutcome == string(toolmeta.OutcomeCompleted) {
			part.ToolOutcome = string(toolmeta.OutcomeFailed)
		}
		return
	}

	if decoded.parsed.ToolError {
		part.State = uiToolStateError
		part.ErrorText = firstNonEmpty(
			toolResultErrorText(decoded.parsed.ToolResult),
			decoded.agent.Error,
			decoded.parsed.Text,
			uiFallbackToolErrorText,
		)
	} else {
		part.State = uiToolStateOutput
		part.ErrorText = ""
	}
	part.Output = decoded.toolResultDataPayload()

	if !existed {
		part.RawInput = nil
	}
}

func (b *uiMessageBuilder) rememberToolInput(decoded *decodedStoredEvent, input json.RawMessage) {
	if b == nil || len(input) == 0 || rawMessageIsEmptyObject(input) {
		return
	}
	key := toolLifecycleKey(decoded.parsed)
	if key == "" {
		return
	}
	if b.toolLifecycles == nil {
		b.toolLifecycles = make(map[string]*uiToolLifecycle)
	}
	lifecycle := b.toolLifecycles[key]
	if lifecycle == nil {
		lifecycle = &uiToolLifecycle{}
		b.toolLifecycles[key] = lifecycle
	}
	lifecycle.input = acp.CloneRawMessage(input)
}

func (b *uiMessageBuilder) rememberedToolInput(decoded *decodedStoredEvent) (json.RawMessage, bool) {
	if b == nil || len(b.toolLifecycles) == 0 {
		return nil, false
	}
	key := toolLifecycleKey(decoded.parsed)
	if key == "" {
		return nil, false
	}
	lifecycle := b.toolLifecycles[key]
	if lifecycle == nil || len(lifecycle.input) == 0 {
		return nil, false
	}
	return acp.CloneRawMessage(lifecycle.input), true
}

func toolResultErrorText(result *ToolResult) string {
	if result == nil {
		return ""
	}
	return firstNonEmpty(result.Error, result.Stderr, result.Content, result.Stdout)
}

func (b *uiMessageBuilder) ensureToolPart(decoded *decodedStoredEvent) (*UIMessagePart, bool) {
	key := toolLifecycleKey(decoded.parsed)
	if key == "" {
		key = fallbackMessageID(decoded.stored.ID, assistantMessageID(decoded), "tool")
	}
	if index, ok := b.toolIndices[key]; ok {
		part := b.partForUpdate(index)
		if decoded.agent.ParentToolCallID() != "" {
			part.ParentToolCallID = decoded.agent.ParentToolCallID()
		}
		if part.Type == uiPartDynamicTool && strings.TrimSpace(decoded.parsed.ToolName) != "" {
			part.Type = toolPartType(decoded.parsed.ToolName)
			part.ToolName = ""
		}
		if part.Title == "" {
			part.Title = strings.TrimSpace(decoded.agent.Title)
		}
		return part, true
	}

	part := UIMessagePart{
		Type:       toolPartKind(decoded.parsed.ToolName),
		ToolCallID: key,
		Title:      strings.TrimSpace(decoded.agent.Title),
	}
	if part.Type == uiPartDynamicTool {
		// The AI SDK requires toolName on dynamic-tool parts; one part without it
		// fails validation of the whole transcript in the client.
		part.ToolName = uiFallbackToolName
	}
	b.parts = append(b.parts, part)
	index := len(b.parts) - 1
	b.toolIndices[key] = index
	return &b.parts[index], false
}

func toolPartKind(toolName string) string {
	if strings.TrimSpace(toolName) == "" {
		return uiPartDynamicTool
	}
	return toolPartType(toolName)
}

func toolPartType(toolName string) string {
	return "tool-" + strings.TrimSpace(toolName)
}

// ToolPresentationPart contains the immutable presentation recorded for a call.
type ToolPresentationPart struct {
	Source  string `json:"source"`
	Label   string `json:"label,omitempty"`
	Preview string `json:"preview,omitempty"`
}

// ToolIdentity returns the display facts without the provider payload.
func (part UIMessagePart) ToolIdentity() toolmeta.ToolIdentity {
	return toolmeta.ToolIdentity{
		CanonicalToolID: part.CanonicalToolID, Category: toolmeta.ToolCategory(part.ToolCategory),
		ToolKind: part.ToolKind, MCPServer: part.MCPServer, MCPTool: part.MCPTool, Target: part.ToolTarget,
		Visibility: toolmeta.ToolVisibility(part.ToolVisibility), Outcome: toolmeta.ToolOutcome(part.ToolOutcome),
		Strength: part.ToolIdentityStrength,
	}
}

// MergeToolIdentity applies the same ranking to materialized parts and prompt frames.
func (part *UIMessagePart) MergeToolIdentity(next toolmeta.ToolIdentity, snapshot *toolmeta.ToolPresentationSnapshot) {
	prev := part.ToolIdentity()
	merged := toolmeta.MergeIdentity(prev, next)
	if next.Strength > prev.Strength {
		part.ToolPresentation = nil
	}
	if snapshot != nil && next.Strength >= prev.Strength {
		presentation := ToolPresentationPart{
			Source:  string(snapshot.Source),
			Label:   snapshot.Label,
			Preview: snapshot.Preview,
		}
		if prior := part.ToolPresentation; prior != nil {
			presentation.Source = cmp.Or(prior.Source, presentation.Source)
			presentation.Label = cmp.Or(prior.Label, presentation.Label)
			presentation.Preview = cmp.Or(prior.Preview, presentation.Preview)
		}
		part.ToolPresentation = &presentation
	}
	part.CanonicalToolID, part.ToolCategory, part.ToolKind = merged.CanonicalToolID, string(
		merged.Category,
	), merged.ToolKind
	part.MCPServer, part.MCPTool, part.ToolTarget = merged.MCPServer, merged.MCPTool, merged.Target
	part.ToolVisibility, part.ToolOutcome = string(merged.Visibility), string(merged.Outcome)
	part.ToolIdentityStrength = merged.Strength
}

func (part *UIMessagePart) mergeStoredTool(decoded *decodedStoredEvent) {
	event := decoded.agent
	id := event.ToolIdentity()
	if !event.ToolIdentityEnriched() {
		facts := toolmeta.IdentityInput{
			ToolName: decoded.parsed.ToolName, ToolKind: event.ToolKind(),
			ProviderToolName: event.ProviderToolName(), Title: event.Title,
			RawInput: decoded.parsed.ToolInput, ToolError: decoded.parsed.ToolError,
			IsResult: decoded.parsed.Type == acp.EventTypeToolResult,
		}
		if result := decoded.parsed.ToolResult; result != nil {
			facts.RawResult = result.RawOutput
		}
		id = toolmeta.InferCanonicalIdentity(facts)
	}
	if decoded.parsed.Type == acp.EventTypeToolResult && id.Outcome == "" {
		id.Outcome = toolmeta.ExtractHostedResultOutcome(nil, decoded.parsed.ToolError)
	}
	// Keep the provider spelling. Only a stronger name can replace a provisional label,
	// unless a terminal result refines a prose title to the exact provider/canonical tool name.
	name := strings.TrimSpace(decoded.parsed.ToolName)
	currentName := strings.TrimPrefix(part.Type, "tool-")
	replaceProvisional := id.Strength > part.ToolIdentityStrength && part.ToolIdentityStrength < 3
	refineToCanonical := decoded.parsed.Type == acp.EventTypeToolResult &&
		id.Strength >= 2 &&
		strings.ContainsAny(currentName, " \t\n") &&
		!strings.ContainsAny(name, " \t\n") &&
		(strings.EqualFold(name, part.CanonicalToolID) || strings.EqualFold(name, event.ProviderToolName()))
	if name != "" && (replaceProvisional || refineToCanonical) {
		part.Type, part.ToolName = toolPartType(name), ""
		if title := strings.TrimSpace(event.Title); title != "" {
			part.Title = title
		} else if replaceProvisional {
			part.Title = name
		}
	}
	part.MergeToolIdentity(id, event.ToolPresentation())
}

// ToolDecision links a terminal permission to one provider call.
type ToolDecision struct {
	CallID  string
	Outcome toolmeta.ToolOutcome
}

// PermissionDecision prefers the proven provider link over a hosted approval UUID.
func PermissionDecision(event acp.AgentEvent) ToolDecision {
	return ToolDecision{
		CallID:  cmp.Or(strings.TrimSpace(event.ProviderToolCallID()), strings.TrimSpace(event.ToolCallID)),
		Outcome: toolmeta.PermissionOutcome(event.Decision, event.ResolvedByValue(), event.OriginalDenialActor()),
	}
}

func (b *uiMessageBuilder) applyToolDecision(decision ToolDecision) {
	index, ok := b.toolIndices[decision.CallID]
	if !ok || decision.Outcome == "" || b.parts[index].ToolOutcome != "" {
		return
	}
	part := b.partForUpdate(index)
	part.MergeToolIdentity(toolmeta.ToolIdentity{Outcome: decision.Outcome}, nil)
}
