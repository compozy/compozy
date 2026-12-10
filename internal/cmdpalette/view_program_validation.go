package cmdpalette

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

func validateViewFrame(kind ViewKind, frame ViewFrame) (ViewFrame, error) {
	if err := validateViewFrameBody(frame); err != nil {
		return ViewFrame{}, err
	}
	if kind == ViewKindPanel {
		if err := panelViewPayload(frame); err != nil {
			return ViewFrame{}, err
		}
	} else if frame.Payload != nil && frame.Payload.Panel != nil {
		return ViewFrame{}, viewValidationError("payload.panel", "requires a panel session")
	}
	if frame.Payload != nil && kind != ViewKindPanel {
		payload, err := ValidateViewPayload(kind, *frame.Payload, nil, nil)
		if err != nil {
			return ViewFrame{}, err
		}
		frame.Payload = &payload
	}
	if len(frame.Handlers) == 0 {
		frame.Handlers = nil
	}
	return validateFrameEnvelope(&frame)
}

func validateFrameEnvelope(frame *ViewFrame) (ViewFrame, error) {
	if frame.Resync {
		return ViewFrame{}, viewValidationError("resync", "is set by the host")
	}
	if strings.TrimSpace(frame.ViewSession) == "" {
		return ViewFrame{}, errors.New("cmd palette view: frame view_session is required")
	}
	if strings.TrimSpace(frame.Revision) == "" {
		return ViewFrame{}, errors.New("cmd palette view: frame revision is required")
	}
	validated := cloneViewFrame(*frame)
	if frame.Patch != nil {
		if err := ValidateViewPatch(*frame.Patch); err != nil {
			return ViewFrame{}, err
		}
	}
	seenHandlers := make(map[string]struct{}, len(frame.Handlers))
	for index, handler := range frame.Handlers {
		handler = strings.TrimSpace(handler)
		if handler == "" {
			return ViewFrame{}, fmt.Errorf("cmd palette view: handlers[%d] is required", index)
		}
		if _, exists := seenHandlers[handler]; exists {
			return ViewFrame{}, fmt.Errorf("cmd palette view: handlers[%d] duplicates %q", index, handler)
		}
		seenHandlers[handler] = struct{}{}
		validated.Handlers[index] = handler
	}
	seenEffects := make(map[string]struct{}, len(frame.Effects))
	for index, effect := range frame.Effects {
		effect.ID = strings.TrimSpace(effect.ID)
		if err := validateViewEffect(effect); err != nil {
			return ViewFrame{}, fmt.Errorf("cmd palette view: effects[%d]: %w", index, err)
		}
		if _, exists := seenEffects[effect.ID]; exists {
			return ViewFrame{}, fmt.Errorf("cmd palette view: effects[%d] duplicates %q", index, effect.ID)
		}
		seenEffects[effect.ID] = struct{}{}
		validated.Effects[index] = effect
	}
	return validated, nil
}

func validateViewFrameBody(frame ViewFrame) error {
	if frame.Block != nil {
		return viewValidationError("block", "requires a transcript view")
	}
	if frame.Collection != nil {
		if frame.Payload != nil || frame.Patch != nil {
			return viewValidationError("collection", "cannot accompany a payload or patch")
		}
		return validateViewCollection(frame)
	}
	if (frame.Payload == nil) == (frame.Patch == nil) {
		return errors.New("cmd palette view: frame requires exactly one of payload or patch")
	}
	return nil
}

func validateViewEffect(effect Effect) error {
	if effect.ID == "" {
		return errors.New("id is required")
	}
	members := 0
	for _, set := range []bool{
		effect.Toast != nil,
		effect.Copy != nil,
		effect.OpenURL != nil,
		effect.OpenApp != nil,
		effect.PickFiles != nil,
	} {
		if set {
			members++
		}
	}
	if members != 1 {
		return errors.New("exactly one effect member is required")
	}
	if effect.OpenURL != nil {
		if err := validateHTTPURL(effect.OpenURL.URL); err != nil {
			return err
		}
	}
	return nil
}

func cloneViewFrame(frame ViewFrame) ViewFrame {
	cloned := frame
	cloned.Handlers = slices.Clone(frame.Handlers)

	cloned.Block = cloneTranscriptBlock(frame.Block)
	cloned.Effects = cloneViewEffects(frame.Effects)
	if frame.Payload != nil {
		payload := cloneViewPayload(*frame.Payload)
		payload.Panel = cloneViewPanelTree(frame.Payload.Panel)
		cloned.Payload = &payload
	}
	if frame.Patch != nil {
		patch := *frame.Patch
		patch.Ops = clonePatchOps(frame.Patch.Ops)
		cloned.Patch = &patch
	}
	if frame.Collection != nil {
		cloned.Collection = cloneViewCollection(*frame.Collection)
	}
	return cloned
}
