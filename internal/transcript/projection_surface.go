package transcript

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

const surfaceTruncatedMarker = "surface truncated"

// projectSurfaceEntry folds every surface message of one surface into a single
// transcript part. The fold is the same one the daemon uses, so a replayed
// surface matches the live one.
func projectSurfaceEntry(events []store.SessionEvent, identity EntryIdentity) (*Entry, error) {
	validator, err := a2ui.NewValidator()
	if err != nil {
		return nil, fmt.Errorf("transcript: prepare surface projection: %w", err)
	}
	surfaceID := strings.TrimPrefix(identity.LogicalID, "surface:")
	if surfaceID == "" {
		return nil, nil
	}
	state := make(map[string]*a2ui.Surface, 1)
	for _, stored := range events {
		var envelope a2ui.Envelope
		if err := json.Unmarshal([]byte(stored.Content), &envelope); err != nil {
			continue
		}
		if envelope.SurfaceID != surfaceID || envelope.Revision < 1 {
			continue
		}
		if current := state[surfaceID]; current != nil && envelope.Revision <= current.Revision {
			continue
		}
		applied, next, err := validator.ApplyStored(state, envelope.Message)
		if err != nil {
			// A message that no longer validates keeps the last valid surface.
			continue
		}
		if applied.Envelope.SurfaceID != surfaceID || applied.Envelope.Revision != envelope.Revision {
			continue
		}
		state = next
	}
	surface := state[surfaceID]
	if surface == nil {
		return nil, nil
	}
	// The entry's event history is a sequence of committed batches, so the last
	// state is the one admission validated as a whole.
	if err := validator.ValidateSurfaceState(surface); err != nil {
		return nil, nil
	}
	payload := surface.Payload()
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("transcript: encode surface payload: %w", err)
	}
	if len(data) > a2ui.MaxSurfaceBytes {
		marker := a2ui.Payload{
			SurfaceID: surface.ID,
			Revision:  surface.Revision,
			CatalogID: surface.CatalogID,
			Deleted:   surface.Deleted,
		}
		data, err = json.Marshal(marker)
		if err != nil {
			return nil, fmt.Errorf("transcript: encode surface marker: %w", err)
		}
		data = append(data[:len(data)-1], []byte(`,"truncated":true,"marker":"`+surfaceTruncatedMarker+`"}`)...)
	}
	redacted, err := a2ui.RedactSurfacePayload(data, redactDisplayString)
	if err != nil {
		return nil, fmt.Errorf("transcript: redact surface payload: %w", err)
	}
	message := UIMessage{
		ID:    fallbackMessageID(identity.MessageID, identity.BaseMessageID),
		Role:  UIRoleSystem,
		Parts: []UIMessagePart{{Type: a2ui.PartType, ID: surfaceID, Data: redacted}},
	}
	return &Entry{
		Message:       message,
		StartSequence: identity.StartSequence,
		Sequence:      identity.UpdatedSequence,
		EventType:     a2ui.SurfaceEventType,
	}, nil
}
