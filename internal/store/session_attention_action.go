package store

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	pendingActionRiskKey          = "risk"
	pendingActionRiskMaxBytes     = 64
	pendingActionHiddenMaxFields  = 16
	pendingActionHiddenNameMaxLen = 64
	pendingActionMaxBytes         = PendingInteractionPayloadMaxBytes / 2
)

// PendingReach names the place of a combined permission question.
type PendingReach struct {
	Agent string            `json:"agent"`
	Place map[string]string `json:"place"`
}

// PendingActionInput is the public copy of the action that a permission request asks to run.
type PendingActionInput struct {
	Fields map[string]any `json:"fields,omitempty"`
	// Hidden names the fields whose value this copy removes or masks.
	Hidden []string `json:"hidden,omitempty"`
	// Complete is false when this copy does not show the full action. A reader must get the
	// request from the transcript before it offers to allow it.
	Complete bool `json:"complete,omitzero"`
}

// sanitizePendingAction makes the public copy of a permission request. It runs on each write and on
// each read, so it can only change a complete copy to an incomplete one.
func sanitizePendingAction(
	reach *PendingReach,
	input *PendingActionInput,
) (*PendingReach, *PendingActionInput) {
	place, placeComplete := sanitizePendingReach(reach)
	if input == nil {
		if !fitsPendingAction(place, nil) {
			return nil, nil
		}
		return place, nil
	}
	action := sanitizePendingActionInput(input)
	action.Complete = action.Complete && placeComplete
	if fitsPendingAction(place, action) {
		return place, action
	}
	// Keep the risk and the place when the full action is larger than the durable budget.
	action.Complete = false
	risk, hasRisk := action.Fields[pendingActionRiskKey].(string)
	action.Fields = nil
	if hasRisk {
		action.Fields = map[string]any{
			pendingActionRiskKey: diagnostics.RedactAndBound(risk, pendingActionRiskMaxBytes),
		}
	}
	if !fitsPendingAction(place, action) {
		return nil, action
	}
	return place, action
}

func fitsPendingAction(reach *PendingReach, input *PendingActionInput) bool {
	// Measure with the encoder that writes the durable payload. It escapes HTML characters.
	raw, err := json.Marshal(struct {
		Reach *PendingReach       `json:"reach"`
		Input *PendingActionInput `json:"input"`
	}{reach, input})
	return err == nil && len(raw) <= pendingActionMaxBytes
}

func sanitizePendingReach(reach *PendingReach) (*PendingReach, bool) {
	if reach == nil {
		return nil, true
	}
	complete := true
	bound := func(value string) string {
		clean := diagnostics.RedactAndBound(value, PendingInteractionTitleMaxBytes)
		complete = complete && clean == strings.TrimSpace(value)
		return clean
	}
	clean := &PendingReach{Agent: bound(reach.Agent), Place: make(map[string]string)}
	for _, key := range []string{
		"label", "computer_id", "computer_name", "workspace_id", "workspace_name",
		"session_id", "session_title", "profile_id", "all_profiles",
	} {
		if value := reach.Place[key]; value != "" {
			clean.Place[key] = bound(value)
		}
	}
	return clean, complete
}

func sanitizePendingActionInput(input *PendingActionInput) *PendingActionInput {
	clean := &PendingActionInput{
		Fields:   diagnostics.RedactEvidence(input.Fields),
		Complete: input.Complete,
	}
	hidden := slices.Clone(input.Hidden)
	for key, value := range input.Fields {
		name := strings.TrimSpace(key)
		switch name {
		case "env", "credential", "credentials":
			delete(clean.Fields, name)
			hidden = append(hidden, name)
		default:
			if !samePendingActionValue(value, clean.Fields[name]) {
				hidden = append(hidden, name)
			}
		}
	}
	for i, name := range hidden {
		hidden[i] = diagnostics.RedactAndBound(name, pendingActionHiddenNameMaxLen)
	}
	slices.Sort(hidden)
	hidden = slices.Compact(hidden)
	if len(hidden) > 0 {
		clean.Complete = false
		clean.Hidden = hidden[:min(len(hidden), pendingActionHiddenMaxFields)]
	}
	return clean
}

func samePendingActionValue(left, right any) bool {
	before, err := json.Marshal(left)
	if err != nil {
		return false
	}
	after, err := json.Marshal(right)
	return err == nil && bytes.Equal(before, after)
}
