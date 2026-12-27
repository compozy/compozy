package transcript

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// EntryFolder is the shared contract of the incremental entry reductions the
// transcript store caches between appends. A folder reduces the events assigned
// to one entry into the folded entry, one appended batch at a time.
type EntryFolder interface {
	// Matches reports whether the folder was started for the same entry identity.
	Matches(identity EntryIdentity) bool
	// LastSequence returns the highest applied event sequence.
	LastSequence() int64
	// Append folds the events whose sequences extend the folder in ascending order.
	Append(events []store.SessionEvent) error
	// Render materializes the folded entry without mutating the folder.
	Render(identity EntryIdentity) (*Entry, error)
}

// SurfaceFold incrementally reduces the durable messages of one surface entry.
//
// The fold keeps the folded surface state and the last applied event sequence,
// so a surface update folds only the messages that arrived since the last one
// instead of re-folding the whole revision history. The folded result is the
// same one the full fold produces, because the fold rules are per message.
type SurfaceFold struct {
	kind         EntryKind
	key          string
	logicalID    string
	messageID    string
	surfaceID    string
	surface      *a2ui.Surface
	validator    *a2ui.Validator
	lastSequence int64
	started      bool
}

// NewSurfaceFold starts an empty fold for one surface entry identity.
func NewSurfaceFold(identity EntryIdentity) (*SurfaceFold, error) {
	if identity.Kind != EntryKindSurface && identity.Kind != "" {
		return nil, fmt.Errorf("transcript: fold requires a surface entry, got %q", identity.Kind)
	}
	surfaceID := strings.TrimPrefix(identity.LogicalID, "surface:")
	if surfaceID == "" {
		return nil, fmt.Errorf("transcript: fold requires a surface id, got %q", identity.LogicalID)
	}
	validator, err := a2ui.NewValidator()
	if err != nil {
		return nil, fmt.Errorf("transcript: prepare surface fold validator: %w", err)
	}
	return &SurfaceFold{
		kind:      identity.Kind,
		key:       strings.TrimSpace(identity.Key),
		logicalID: identity.LogicalID,
		messageID: foldMessageID(identity),
		surfaceID: surfaceID,
		validator: validator,
	}, nil
}

// Matches reports whether the fold was started for the same entry and message identity.
func (f *SurfaceFold) Matches(identity EntryIdentity) bool {
	return f != nil && f.kind == identity.Kind &&
		f.key == strings.TrimSpace(identity.Key) &&
		f.logicalID == identity.LogicalID &&
		f.messageID == foldMessageID(identity)
}

// LastSequence returns the highest applied event sequence.
func (f *SurfaceFold) LastSequence() int64 {
	return f.lastSequence
}

// Append folds the events whose sequences extend the fold in ascending order.
// It rejects the whole batch before mutating the fold when any event would
// reorder the reduction.
func (f *SurfaceFold) Append(events []store.SessionEvent) error {
	sorted := sortedTranscriptEvents(events)
	last := f.lastSequence
	for _, stored := range sorted {
		if stored.Sequence <= last {
			return fmt.Errorf("%w: sequence %d after %d", ErrFoldOutOfOrder, stored.Sequence, last)
		}
		last = stored.Sequence
	}
	f.applySorted(sorted)
	return nil
}

// AppendAll folds every event, in sequence order. It is the full-history path:
// the events may carry no sequence at all, so the fold keeps the last valid
// surface instead of refusing the batch.
func (f *SurfaceFold) AppendAll(events []store.SessionEvent) {
	f.applySorted(sortedTranscriptEvents(events))
}

func (f *SurfaceFold) applySorted(sorted []store.SessionEvent) {
	for _, stored := range sorted {
		f.apply(stored)
		f.lastSequence = max(f.lastSequence, stored.Sequence)
	}
}

// apply folds one durable message into the fold state.
func (f *SurfaceFold) apply(stored store.SessionEvent) {
	var envelope a2ui.Envelope
	if err := json.Unmarshal([]byte(stored.Content), &envelope); err != nil {
		return
	}
	if envelope.SurfaceID != f.surfaceID || envelope.Revision < 1 {
		return
	}
	if f.surface != nil && envelope.Revision <= f.surface.Revision {
		return
	}
	state := map[string]*a2ui.Surface{}
	if f.surface != nil {
		state[f.surfaceID] = f.surface
	}
	applied, next, err := f.validator.ApplyStored(state, envelope.Message)
	if err != nil {
		// A message that no longer validates keeps the last valid surface.
		return
	}
	if applied.Envelope.SurfaceID != f.surfaceID || applied.Envelope.Revision != envelope.Revision {
		return
	}
	f.surface = next[f.surfaceID]
	f.started = true
}

// Render materializes the folded surface entry without mutating the fold.
func (f *SurfaceFold) Render(identity EntryIdentity) (*Entry, error) {
	if !f.started || f.surface == nil {
		return nil, nil
	}
	return f.entry(f.surface, identity)
}

// entry renders one folded surface as a transcript entry.
func (f *SurfaceFold) entry(surface *a2ui.Surface, identity EntryIdentity) (*Entry, error) {
	// The entry's event history is a sequence of committed batches, so the last
	// state is the one admission validated as a whole.
	if err := f.validator.ValidateSurfaceState(surface); err != nil {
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
			Instance:  surface.Instance,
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
		Parts: []UIMessagePart{{Type: a2ui.PartType, ID: surface.ID, Data: redacted}},
	}
	return &Entry{
		Message:       message,
		StartSequence: identity.StartSequence,
		Sequence:      identity.UpdatedSequence,
		EventType:     a2ui.SurfaceEventType,
	}, nil
}
