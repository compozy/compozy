package transcript

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// projectSurfaceRefEntry folds every reference to one hosted child surface into
// a single transcript part. The parent stores identity and revision only; the
// child session remains the only owner of the surface content.
func projectSurfaceRefEntry(events []store.SessionEvent, identity EntryIdentity) (*Entry, error) {
	latest := a2ui.SurfaceRef{}
	found := false
	for _, stored := range events {
		var ref a2ui.SurfaceRef
		if err := json.Unmarshal([]byte(stored.Content), &ref); err != nil {
			continue
		}
		if strings.TrimSpace(ref.ChildSessionID) == "" || strings.TrimSpace(ref.SurfaceID) == "" ||
			ref.Revision < 1 {
			continue
		}
		if found && ref.Revision < latest.Revision {
			continue
		}
		latest = ref
		found = true
	}
	if !found || latest.Deleted {
		return nil, nil
	}
	data, err := json.Marshal(latest)
	if err != nil {
		return nil, fmt.Errorf("transcript: encode surface reference: %w", err)
	}
	redacted, err := a2ui.RedactSurfacePayload(data, redactDisplayString)
	if err != nil {
		return nil, fmt.Errorf("transcript: redact surface reference: %w", err)
	}
	message := UIMessage{
		ID:   fallbackMessageID(identity.MessageID, identity.BaseMessageID, identity.LogicalID),
		Role: UIRoleSystem,
		Parts: []UIMessagePart{{
			Type: a2ui.PartTypeRef,
			ID:   latest.ChildSessionID + "/" + latest.SurfaceID,
			Data: redacted,
		}},
	}
	return &Entry{
		Message:       message,
		StartSequence: identity.StartSequence,
		Sequence:      identity.UpdatedSequence,
		EventType:     a2ui.SurfaceRefEventType,
	}, nil
}
