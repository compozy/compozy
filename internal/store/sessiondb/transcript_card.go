package sessiondb

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

type projectionPartHeader struct {
	transcript.UIMessagePart
	Card *transcript.ToolCard `json:"card,omitempty"`
}

// Even 512 backslashes can occupy a full blob literal.
func storedToolCard(part transcript.UIMessagePart) *transcript.ToolCard {
	card := transcript.BuildToolCard(part)
	if card != nil && len(card.Input) == 0 && len(part.Input) > 0 {
		encoded, err := json.Marshal(part.Input)
		if err == nil && len(longContentLiterals(string(encoded), anyLiteral)) > 0 {
			card.Input = part.Input
		}
	}
	return card
}

type projectedCards map[int64]*transcript.ToolCard

// Drop references before the hydrator collects hashes, for both full entries and patches.
func prepareToolReferences(
	rows []sqlcgen.ListTranscriptEntryPartsRow,
	mode transcript.DetailMode,
) (projectedCards, error) {
	if mode != transcript.DetailReference {
		return nil, nil
	}
	cards := make(projectedCards)
	var header projectionPartHeader
	for i := range rows {
		row := &rows[i]
		if row.Field == partHeaderField {
			header = projectionPartHeader{}
			if !strings.Contains(row.Content, `"card"`) && !strings.Contains(row.Content, "data-compozy-event") {
				continue
			}
			if err := json.Unmarshal([]byte(row.Content), &header); err != nil {
				return nil, fmt.Errorf("%w: read transcript card: %v", transcript.ErrProjectionCorrupt, err)
			}
			if header.Card != nil && header.Card.Omitted {
				cards[row.PartIndex] = header.Card
			}
			continue
		}
		if row.Field == partDataField && header.Type == "data-compozy-event" {
			row.Content = withoutToolCallRaw(row.Content)
			if !strings.Contains(row.Content, contentMarkerPrefix) {
				row.ContentEncoding = contentInline
			}
			continue
		}
		card := cards[row.PartIndex]
		if card == nil {
			continue
		}
		switch row.Field {
		case partInputField:
			if len(card.Input) == 0 {
				continue
			}
		case partOutputField, partRawInputField, partDataField:
		default:
			continue
		}
		row.Content, row.ContentEncoding = "", contentInline
	}
	return cards, nil
}

func withoutToolCallRaw(data string) string {
	if !strings.Contains(data, acp.EventTypeToolCall) || !strings.Contains(data, `"raw"`) {
		return data
	}
	var event map[string]json.RawMessage
	if json.Unmarshal([]byte(data), &event) != nil || string(event["type"]) != `"tool_call"` {
		return data
	}
	delete(event, "raw")
	encoded, err := json.Marshal(event)
	if err != nil {
		return data
	}
	return string(encoded)
}

func (cards projectedCards) apply(
	parts []transcript.UIMessagePart, rows []sqlcgen.ListTranscriptEntryPartsRow, startSequence int64,
) {
	if cards == nil {
		return
	}
	for i := range parts {
		part := &parts[i]
		if part.Type == "data-compozy-event" {
			if len(cards) == 0 && len(part.Data) > 0 {
				part.Data = json.RawMessage(withoutToolCallRaw(string(part.Data)))
			}
			continue
		}
		card := cards[int64(i)]
		if card == nil {
			// Older entries have no stored card. They still have complete fields at this point.
			card = transcript.BuildToolCard(*part)
		}
		if card == nil {
			continue
		}
		// The assembler checks that each part starts with its header, including in compact patches.
		for len(rows) > 0 && rows[0].PartIndex < int64(i) {
			rows = rows[1:]
		}
		card.UpdatedSequence = toolPartSequence(rows, startSequence)
		card.Apply(part)
	}
}

// Inline snapshots and part headers from before schema 19 have no revision.
// Their entry start stays fixed until a write creates a versioned header.
func toolPartSequence(rows []sqlcgen.ListTranscriptEntryPartsRow, startSequence int64) int64 {
	if len(rows) > 0 && rows[0].UpdatedSequence > 0 {
		return rows[0].UpdatedSequence
	}
	return startSequence
}
