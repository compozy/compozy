package transcript

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

const (
	UIRoleSystem          = "system"
	UIRoleUser            = "user"
	UIRoleAssistant       = "assistant"
	UIMessagePartTypeFile = "file"

	uiPartText            = "text"
	uiPartReasoning       = "reasoning"
	uiPartDynamicTool     = "dynamic-tool"
	uiPartDataEvent       = "data-compozy-event"
	uiPartDataPermission  = "data-compozy-permission"
	uiEventTypeMCPChanged = "session.mcp_changed"
	uiPartStateStreaming  = "streaming"
	uiPartStateDone       = "done"
	uiToolStateStreaming  = "input-streaming"
	uiToolStateAvailable  = "input-available"
	uiToolStateOutput     = "output-available"
	uiToolStateError      = "output-error"
	uiFallbackToolName    = "tool"
	// uiFallbackToolErrorText matches the web client's fallback for a failure without text.
	uiFallbackToolErrorText = "Tool execution failed"
)

var emptyJSONObject = json.RawMessage(`{}`)

// UIMessage mirrors the AI SDK UIMessage wire shape used by the web client.
type UIMessage struct {
	SentReplies []store.SessionReplySent `json:"sent_replies,omitempty"`
	ID          string                   `json:"id"`
	Role        string                   `json:"role"`
	Metadata    json.RawMessage          `json:"metadata,omitempty"`
	Parts       []UIMessagePart          `json:"parts"`
}

// UIMessagePart mirrors the AI SDK UIMessage part wire shape used by the web client.
type UIMessagePart struct {
	Details              *ToolCardDetails      `json:"details,omitempty"`
	CanonicalToolID      string                `json:"canonicalToolId,omitempty"`
	ToolCategory         string                `json:"toolCategory,omitempty"`
	ToolKind             string                `json:"toolKind,omitempty"`
	MCPServer            string                `json:"mcpServer,omitempty"`
	MCPTool              string                `json:"mcpTool,omitempty"`
	ToolTarget           string                `json:"toolTarget,omitempty"`
	ToolVisibility       string                `json:"toolVisibility,omitempty"`
	ToolOutcome          string                `json:"toolOutcome,omitempty"`
	ToolIdentityStrength uint8                 `json:"toolIdentityStrength,omitempty"`
	ToolPresentation     *ToolPresentationPart `json:"toolPresentation,omitempty"`
	ParentToolCallID     string                `json:"parentToolCallId,omitempty"`
	Type                 string                `json:"type"`
	ID                   string                `json:"id,omitempty"`
	Text                 string                `json:"text,omitempty"`
	MediaType            string                `json:"mediaType,omitempty"`
	URL                  string                `json:"url,omitempty"`
	Filename             string                `json:"filename,omitempty"`
	State                string                `json:"state,omitempty"`
	ToolName             string                `json:"toolName,omitempty"`
	ToolCallID           string                `json:"toolCallId,omitempty"`
	Title                string                `json:"title,omitempty"`
	Input                json.RawMessage       `json:"input,omitempty"`
	RawInput             json.RawMessage       `json:"rawInput,omitempty"`
	Output               json.RawMessage       `json:"output,omitempty"`
	ErrorText            string                `json:"errorText,omitempty"`
	Data                 json.RawMessage       `json:"data,omitempty"`
	Preliminary          bool                  `json:"preliminary,omitzero"`
}

// UITokenUsagePayload mirrors the prompt-stream token usage payload.
type UITokenUsagePayload struct {
	Meta             map[string]any `json:"meta,omitempty"`
	Sequence         *int64         `json:"sequence,omitzero"`
	TurnID           string         `json:"turn_id,omitempty"`
	InputTokens      *int64         `json:"input_tokens,omitzero"`
	OutputTokens     *int64         `json:"output_tokens,omitzero"`
	TotalTokens      *int64         `json:"total_tokens,omitzero"`
	ThoughtTokens    *int64         `json:"thought_tokens,omitzero"`
	CacheReadTokens  *int64         `json:"cache_read_tokens,omitzero"`
	CacheWriteTokens *int64         `json:"cache_write_tokens,omitzero"`
	ContextUsed      *int64         `json:"context_used,omitzero"`
	ContextSize      *int64         `json:"context_size,omitzero"`
	CostAmount       *float64       `json:"cost_amount,omitzero"`
	CostCurrency     *string        `json:"cost_currency,omitzero"`
	Timestamp        string         `json:"timestamp,omitempty"`
}

type decodedStoredEvent struct {
	sentReply *store.SessionReplySent
	component *componentEvent
	stored    store.SessionEvent
	parsed    event
	agent     acp.AgentEvent
}

type uiMessageBuilder struct {
	sentReplies      []store.SessionReplySent
	logicalID        string
	id               string
	role             string
	turnID           string
	finished         bool
	parts            []UIMessagePart
	activePartType   string
	activePartIndex  int
	activeText       strings.Builder
	textPartSeq      int
	reasoningPartSeq int
	toolIndices      map[string]int
	toolLifecycles   map[string]*uiToolLifecycle
	dataIndices      map[dataPartKey]int
	projectParts     bool
	partChanges      *partChanges
}

type dataPartKey struct{ kind, id string }

type uiToolLifecycle struct {
	input json.RawMessage
}

func uiTokenUsagePayloadFromUsage(usage *acp.TokenUsage) *UITokenUsagePayload {
	if usage == nil {
		return nil
	}

	payload := &UITokenUsagePayload{
		Meta: usage.Meta,

		TurnID:           usage.TurnID,
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		TotalTokens:      usage.TotalTokens,
		ThoughtTokens:    usage.ThoughtTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		ContextUsed:      usage.ContextUsed,
		ContextSize:      usage.ContextSize,
		CostAmount:       usage.CostAmount,
		CostCurrency:     usage.CostCurrency,
	}
	if usage.Sequence > 0 {
		payload.Sequence = new(usage.Sequence)
	}
	if !usage.Timestamp.IsZero() {
		payload.Timestamp = usage.Timestamp.UTC().Format(time.RFC3339Nano)
	}
	return payload
}

func payloadJSONBytes(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	if json.Valid(raw) {
		return acp.CloneRawMessage(raw)
	}
	return rawMessageFromValue(string(raw))
}

// ToUIMessages projects persisted session events into AI SDK UIMessage objects.
func ToUIMessages(events []store.SessionEvent) ([]UIMessage, error) {
	entries, err := ToUIEntries(events)
	if err != nil {
		return nil, err
	}
	return MessagesFromEntries(entries), nil
}

func newUIMessageBuilder(
	id string,
	logicalID string,
	role string,
	toolLifecycles map[string]*uiToolLifecycle,
) *uiMessageBuilder {
	return &uiMessageBuilder{
		logicalID:       logicalID,
		id:              id,
		role:            role,
		activePartIndex: -1,
		toolIndices:     make(map[string]int),
		toolLifecycles:  toolLifecycles,
	}
}

func (b *uiMessageBuilder) build(complete bool) *UIMessage {
	if b == nil || len(b.parts) == 0 {
		return nil
	}

	parts := cloneUIMessageParts(b.parts)
	for index := range parts {
		SetProjectedStreamState(&parts[index], complete)
	}

	message := b.messageHeader()
	message.Parts = parts
	return &message
}

func (b *uiMessageBuilder) messageHeader() UIMessage {
	return UIMessage{
		ID:          b.id,
		Role:        b.role,
		Metadata:    b.continuationMetadata(),
		SentReplies: b.sentReplies,
	}
}

// SetProjectedStreamState applies the entry completion fence to a projected stream part.
func SetProjectedStreamState(part *UIMessagePart, complete bool) {
	switch part.Type {
	case uiPartText, uiPartReasoning:
		if complete {
			part.State = uiPartStateDone
		} else if part.State == "" {
			part.State = uiPartStateStreaming
		}
	}
}

// continuationMetadata names the turn of an assistant message whose id is not
// that turn: a turn split around a transcript marker continues as `<turn>-N`,
// and its text-only pieces carry no event that names the turn otherwise.
func (b *uiMessageBuilder) continuationMetadata() json.RawMessage {
	if b.role != UIRoleAssistant || b.turnID == "" || b.turnID == b.id {
		return nil
	}
	encoded, err := json.Marshal(struct {
		TurnID string `json:"turn_id"`
	}{TurnID: b.turnID})
	if err != nil {
		return nil
	}
	return encoded
}

func cloneUIMessageParts(parts []UIMessagePart) []UIMessagePart {
	cloned := make([]UIMessagePart, 0, len(parts))
	for _, part := range parts {
		next := part
		if part.ToolPresentation != nil {
			next.ToolPresentation = new(*part.ToolPresentation)
		}
		next.Details = part.Details.Clone()
		next.Input = acp.CloneRawMessage(part.Input)
		next.RawInput = acp.CloneRawMessage(part.RawInput)
		next.Output = acp.CloneRawMessage(part.Output)
		next.Data = acp.CloneRawMessage(part.Data)
		cloned = append(cloned, next)
	}
	return cloned
}

func applyDecodedEvent(builder *uiMessageBuilder, decoded *decodedStoredEvent) {
	if builder.turnID == "" {
		builder.turnID = strings.TrimSpace(decoded.parsed.TurnID)
	}
	if decoded.stored.Type == store.SessionReplySentEvent {
		if decoded.sentReply != nil {
			builder.sentReplies = append(builder.sentReplies, *decoded.sentReply)
		}
		return
	}
	if decoded.stored.Type == store.ComponentBlockEvent {
		builder.upsertComponentPart(decoded.component)
		return
	}
	if decoded.parsed.Type == uiEventTypeMCPChanged {
		builder.appendAuxiliaryDataPart(uiPartDataEvent, "", decoded.dataPayload())
		return
	}
	parentID := decoded.agent.ParentToolCallID()
	if builder.activePartIndex >= 0 && builder.parts[builder.activePartIndex].ParentToolCallID != parentID {
		builder.closeActiveStreamPart()
	}
	start := len(builder.parts)
	defer func() {
		for i := start; i < len(builder.parts); i++ {
			builder.parts[i].ParentToolCallID = parentID
		}
	}()

	switch decoded.parsed.Type {
	case acp.EventTypeAgentMessage:
		builder.appendText(decoded.parsed.Text)
	case acp.EventTypeThought:
		builder.appendReasoning(decoded.parsed.Text)
	case acp.EventTypeToolCall:
		builder.applyToolCall(decoded)
		builder.appendDataPart(uiPartDataEvent, "", decoded.dataPayload())
		builder.appendSubagentPart(decoded)
		builder.appendSessionMessagePart(decoded)
	case acp.EventTypeToolResult:
		builder.applyToolResult(decoded)
		builder.appendSubagentPart(decoded)
		builder.appendSessionMessagePart(decoded)
	case acp.EventTypePermission:
		builder.applyToolDecision(PermissionDecision(decoded.agent))
		builder.appendDataPart(uiPartDataPermission, uiPermissionDataPartID(decoded.agent), decoded.dataPayload())
	case acp.EventTypeError:
		builder.appendDataPart(uiPartDataEvent, "", decoded.dataPayload())
		builder.finished = true
	case acp.EventTypeDone:
		builder.finished = true
	case acp.EventTypeNativeTask:
		// Native task observations drive the subagent row, not transcript parts.
	default:
		builder.appendDataPart(uiPartDataEvent, "", decoded.dataPayload())
	}
}

func (b *uiMessageBuilder) appendText(text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" && b.activePartType != uiPartText {
		return
	}
	b.appendStreamText(b.ensureTextPart(), text)
}

func (b *uiMessageBuilder) appendReasoning(text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" && b.activePartType != uiPartReasoning {
		return
	}
	b.appendStreamText(b.ensureReasoningPart(), text)
}

func (b *uiMessageBuilder) appendStreamText(index int, text string) {
	if !b.projectParts {
		part := &b.parts[index]
		if part.Text == "" {
			part.Text = text
			return
		}
		// Start buffering on the second chunk. Builder appends preserve earlier snapshots.
		if b.activeText.Len() == 0 {
			b.activeText.Grow(len(part.Text) + len(text))
			b.activeText.WriteString(part.Text) // strings.Builder.WriteString always returns a nil error.
		}
		b.activeText.WriteString(text) // strings.Builder.WriteString always returns a nil error.
		part.Text = b.activeText.String()
	} else if b.partChanges != nil && text != "" {
		b.partForUpdate(index)
		b.partChanges.text[index] = append(b.partChanges.text[index], text)
	}
}

func (b *uiMessageBuilder) ensureTextPart() int {
	if b.activePartType == uiPartText && b.activePartIndex >= 0 {
		return b.activePartIndex
	}
	b.closeActiveStreamPart()
	b.textPartSeq++
	b.parts = append(b.parts, UIMessagePart{
		Type:  uiPartText,
		ID:    fmt.Sprintf("%s-text-%d", b.id, b.textPartSeq),
		State: uiPartStateStreaming,
	})
	b.activePartType = uiPartText
	b.activePartIndex = len(b.parts) - 1
	return b.activePartIndex
}

func (b *uiMessageBuilder) ensureReasoningPart() int {
	if b.activePartType == uiPartReasoning && b.activePartIndex >= 0 {
		return b.activePartIndex
	}
	b.closeActiveStreamPart()
	b.reasoningPartSeq++
	b.parts = append(b.parts, UIMessagePart{
		Type:  uiPartReasoning,
		ID:    fmt.Sprintf("%s-reasoning-%d", b.id, b.reasoningPartSeq),
		State: uiPartStateStreaming,
	})
	b.activePartType = uiPartReasoning
	b.activePartIndex = len(b.parts) - 1
	return b.activePartIndex
}

func (b *uiMessageBuilder) closeActiveStreamPart() {
	if b.activePartIndex < 0 {
		return
	}
	switch b.activePartType {
	case uiPartText, uiPartReasoning:
		b.partForUpdate(b.activePartIndex).State = uiPartStateDone
	}
	b.activeText.Reset()
	b.activePartType = ""
	b.activePartIndex = -1
}

func (b *uiMessageBuilder) appendDataPart(partType string, partID string, payload json.RawMessage) int {
	if len(payload) == 0 {
		return -1
	}
	b.closeActiveStreamPart()
	return b.upsertDataPart(partType, partID, payload)
}

// appendAuxiliaryDataPart appends a background data part without closing the active stream part.
func (b *uiMessageBuilder) appendAuxiliaryDataPart(partType string, partID string, payload json.RawMessage) int {
	if len(payload) == 0 {
		return -1
	}
	return b.upsertDataPart(partType, partID, payload)
}

func (b *uiMessageBuilder) upsertDataPart(partType string, partID string, payload json.RawMessage) int {
	key := dataPartKey{kind: partType, id: partID}
	index := len(b.parts)
	if partID != "" {
		if existing, ok := b.dataIndices[key]; ok {
			b.partForUpdate(existing).Data = acp.CloneRawMessage(payload)
			return existing
		}
		if b.dataIndices == nil {
			b.dataIndices = make(map[dataPartKey]int)
		}
		b.dataIndices[key] = index
	}
	b.parts = append(b.parts, UIMessagePart{
		Type: partType,
		ID:   partID,
		Data: acp.CloneRawMessage(payload),
	})
	return index
}

func uiPermissionDataPartID(event acp.AgentEvent) string {
	if requestID := strings.TrimSpace(event.RequestIDValue()); requestID != "" {
		return requestID
	}
	if turnID := strings.TrimSpace(event.TurnID); turnID != "" {
		if toolCallID := strings.TrimSpace(event.ToolCallID); toolCallID != "" {
			return turnID + ":" + toolCallID
		}
	}
	if toolCallID := strings.TrimSpace(event.ToolCallID); toolCallID != "" {
		return toolCallID
	}
	return ""
}
