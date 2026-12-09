package transcript

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
)

// componentPart exposes only the display snapshot. Props and claim state stay in the session DB.
type componentPart struct {
	BlockID     string                 `json:"block_id"`
	Origin      transcriptblock.Origin `json:"origin"`
	ComponentID string                 `json:"component_id"`
	Title       string                 `json:"title"`
	Extension   string                 `json:"extension"`
	ToolCallID  string                 `json:"tool_call_id,omitempty"`
	OpenUIName  string                 `json:"openui_name"`
	FenceIndex  int64                  `json:"fence_index"`
	NodePath    string                 `json:"node_path"`
	Status      string                 `json:"status"`
	ErrorCode   string                 `json:"error_code,omitempty"`
	Live        bool                   `json:"live"`
	Block       json.RawMessage        `json:"block,omitempty"`
}

type componentEvent struct {
	Part     componentPart `json:",inline"`
	TurnID   string        `json:"turn_id"`
	EntryKey string        `json:"entry_key"`
}

func decodeComponentEvent(stored store.SessionEvent) *decodedStoredEvent {
	decoded := &decodedStoredEvent{
		stored: stored,
		parsed: event{ID: stored.ID, Type: stored.Type, TurnID: stored.TurnID, Timestamp: stored.Timestamp},
	}
	var component componentEvent
	if err := jsonv2.Unmarshal([]byte(stored.Content), &component); err == nil && component.Part.BlockID != "" &&
		(component.Part.Status == store.ComponentOK || component.Part.Status == store.ComponentError) {
		component.Part.ToolCallID = redactStructuralString(component.Part.ToolCallID)
		decoded.component = &component
	}
	return decoded
}

func (p *Projector) routeComponent(ctx context.Context, decoded *decodedStoredEvent) (EntryIdentity, bool, error) {
	component := decoded.component
	if component != nil {
		switch component.Part.Origin {
		case transcriptblock.OriginTool:
			if toolID := strings.TrimSpace(component.Part.ToolCallID); toolID != "" {
				return p.resolveTool(ctx, toolID)
			}
			if turnID := strings.TrimSpace(component.TurnID); turnID != "" {
				return p.resolveLatest(ctx, turnID)
			}
		case transcriptblock.OriginAgent:
			if key := strings.TrimSpace(component.EntryKey); key != "" {
				entry, ok, err := p.resolveIdentity(ctx, key)
				return entry, ok && entry.Kind == EntryKindAssistant, err
			}
		}
	}
	return EntryIdentity{}, false, nil
}

func (b *uiMessageBuilder) appendComponentPart(component *componentEvent) {
	if component == nil {
		return
	}
	const partType = "data-compozy-component"
	if _, exists := b.dataIndices[dataPartKey{kind: partType, id: component.Part.BlockID}]; exists {
		return
	}
	payload, err := jsonv2.Marshal(component.Part)
	if err != nil {
		return
	}
	index := b.appendDataPart(partType, component.Part.BlockID, payload)
	if toolIndex, ok := b.toolIndices[component.Part.ToolCallID]; ok {
		b.parts[index].ParentToolCallID = b.parts[toolIndex].ParentToolCallID
	}
}
