package contract

import (
	"encoding/json"
	"errors"
	"strings"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

type TerminalActivityState string
type TerminalActivityReason string

func TerminalActivityStateValues() []string {
	return []string{
		string(terminalpkg.ActivityIdle), string(terminalpkg.ActivityBusy), string(terminalpkg.ActivityUnknown),
	}
}

func TerminalActivityReasonValues() []string {
	return []string{
		string(terminalpkg.ReasonForeground),
		string(terminalpkg.ReasonSubprocess),
		string(terminalpkg.ReasonCommand),
		string(
			terminalpkg.ReasonPendingInput,
		),
		string(terminalpkg.ReasonRecording),
		string(terminalpkg.ReasonUnverified),
	}
}

type TerminalActivityResponse struct {
	Activity TerminalActivityPayload `json:"activity"`
}

type TerminalActivityPayload struct {
	State    TerminalActivityState    `json:"state"`
	Reasons  []TerminalActivityReason `json:"reasons"`
	Revision string                   `json:"revision"`
	Cwd      string                   `json:"cwd,omitempty"`
	Command  string                   `json:"command,omitempty"`
}

func TerminalActivityFromDomain(activity terminalpkg.Activity) TerminalActivityPayload {
	reasons := make([]TerminalActivityReason, len(activity.Reasons))
	for i, reason := range activity.Reasons {
		reasons[i] = TerminalActivityReason(reason)
	}
	return TerminalActivityPayload{
		State:    TerminalActivityState(activity.State),
		Reasons:  reasons,
		Revision: activity.Revision,
		Cwd:      activity.Cwd,
		Command:  activity.Command,
	}
}

// A missing revision preserves explicit termination. A supplied null or empty value must never disable the guard.
type TerminalIdleRevision string

func (r *TerminalIdleRevision) UnmarshalJSON(data []byte) error {
	var revision string
	if err := json.Unmarshal(data, &revision); err != nil || strings.TrimSpace(revision) == "" {
		return errors.New("if_idle_revision must be a nonempty string")
	}
	*r = TerminalIdleRevision(revision)
	return nil
}
