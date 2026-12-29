package acp

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"time"
)

// ingestEventBytes charges an event's retained variable payload, including a
// structured native task observation whose prose lives outside Text and Raw.
func ingestEventBytes(event AgentEvent) int {
	size := len(event.Text) + len(event.Raw) + len(event.Title) + len(event.Error) + 256
	if event.payload != nil {
		size += event.payload.nativeTask.payloadBytes()
	}
	return size
}

// Keep provider extensions as JSON so large identifiers never pass through float64.
type ingestTextFrame struct {
	Content struct {
		Type  string         `json:"type"`
		Text  *string        `json:"text"`
		Extra jsontext.Value `json:",embed"`
	} `json:"content"`
	Extra jsontext.Value `json:",embed"`
}

func decodeIngestTextFrame(event *AgentEvent) *ingestTextFrame {
	var frame ingestTextFrame
	if err := jsonv2.Unmarshal(event.Raw, &frame); err != nil || frame.Content.Type != textContentType ||
		frame.Content.Text == nil || *frame.Content.Text != event.Text {
		return nil
	}
	*frame.Content.Text = ""
	return &frame
}

func equivalentFrameFields(left, right *jsontext.Value) bool {
	if bytes.Equal(*left, *right) {
		return true
	}
	if len(*left) == 0 || len(*right) == 0 {
		return false
	}
	// Only differing wire forms need object-key ordering.
	order := jsontext.ReorderRawObjects(true)
	return left.Format(order) == nil && right.Format(order) == nil && bytes.Equal(*left, *right)
}

func (entry *ingestEntry) matchingFrame(next *AgentEvent) (*ingestTextFrame, bool) {
	frame := entry.frame
	if frame == nil && len(entry.event.Raw) == 0 {
		return nil, len(next.Raw) == 0
	}
	if len(next.Raw) == 0 {
		return nil, false
	}
	if frame == nil {
		frame = decodeIngestTextFrame(&entry.event)
	}
	incoming := decodeIngestTextFrame(next)
	return frame, frame != nil && incoming != nil && equivalentFrameFields(&frame.Extra, &incoming.Extra) &&
		equivalentFrameFields(&frame.Content.Extra, &incoming.Content.Extra)
}

// The consumer often drains the first chunk before the second one arrives.
func (entry *ingestEntry) mergeText(next *AgentEvent) bool {
	size := len(entry.event.Text) + entry.text.Len()
	if size+len(next.Text) > maxIngestTextBytes || !equivalentIngestText(&entry.event, next) {
		return false
	}
	frame, ok := entry.matchingFrame(next)
	if !ok {
		return false
	}
	if next.Text == "" {
		return true
	}
	if entry.text.Len() == 0 {
		entry.text.Grow(size + len(next.Text))
		entry.text.WriteString(entry.event.Text)
		entry.event.Text = ""
		entry.frame = frame
		entry.event.Raw = nil
	}
	entry.text.WriteString(next.Text)
	return true
}

func equivalentIngestText(left, right *AgentEvent) bool {
	if left.Type != right.Type || left.SessionID != right.SessionID || left.TurnID != right.TurnID ||
		left.Title != right.Title || left.ToolCallID != right.ToolCallID || left.Error != right.Error ||
		left.StopReason != right.StopReason || left.PromptStopReason != right.PromptStopReason ||
		left.Action != right.Action || left.Resource != right.Resource || left.Decision != right.Decision {
		return false
	}
	return identicalIngestMetadata(left, right) || equivalentIngestMetadata(*left, *right)
}

func identicalIngestMetadata(left, right *AgentEvent) bool {
	return left.EventCorrelation == right.EventCorrelation && left.payload == right.payload &&
		left.Failure == right.Failure && left.ProviderError == right.ProviderError &&
		left.Synthetic == right.Synthetic && left.Usage == right.Usage && left.Compaction == right.Compaction &&
		left.Runtime == right.Runtime
}

func equivalentIngestMetadata(left, right AgentEvent) bool {
	left.Text, right.Text = "", ""
	left.Raw, right.Raw = nil, nil
	left.Timestamp, right.Timestamp = time.Time{}, time.Time{}
	// Only distinct metadata allocations need a recursive comparison.
	return reflect.DeepEqual(left, right)
}

func materializeIngestText(entry *ingestEntry) (AgentEvent, error) {
	event := entry.event
	if entry.text.Len() == 0 {
		return event, nil
	}
	event.Text = entry.text.String()
	if entry.frame == nil {
		return event, nil
	}
	*entry.frame.Content.Text = event.Text
	encoded, err := jsonv2.Marshal(entry.frame)
	if err != nil {
		return AgentEvent{}, fmt.Errorf("acp: encode admitted text content: %w", err)
	}
	event.Raw = encoded
	return event, nil
}
