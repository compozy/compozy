package loop

import (
	"encoding/json"
	"slices"
)

// RunStartState keeps infrequently used projections off the hot Run value.
type RunStartState struct {
	Admission           *RunAdmission `json:"-"`
	activeHumanCriteria *json.RawMessage
	completion          CompletionState
	forkedFrom          *ForkRef
	forks               []ForkRef
	grantCeiling        string
	pauseReason         string
}

// PauseReasonSnapshot returns the active pause reason recorded on the run.
func (r Run) PauseReasonSnapshot() string {
	if r.RunStartState == nil {
		return ""
	}
	return r.pauseReason
}

// SetPauseReason replaces the active pause reason recorded on the run.
func (r *Run) SetPauseReason(reason string) {
	r.ensureStartState()
	r.pauseReason = reason
}

// GrantCeilingSnapshot returns the workspace-access ceiling the run was authored under.
func (r Run) GrantCeilingSnapshot() string {
	if r.RunStartState == nil {
		return ""
	}
	return r.grantCeiling
}

// SetGrantCeiling replaces the workspace-access ceiling the run was authored under.
func (r *Run) SetGrantCeiling(ceiling string) {
	r.ensureStartState()
	r.grantCeiling = ceiling
}

// SetAdmission attaches one transient watch-admission identity to a start command.
func (r *Run) SetAdmission(identity AdmissionIdentity) {
	if r.RunStartState == nil {
		r.RunStartState = &RunStartState{}
	}
	r.Admission = &RunAdmission{Identity: identity}
}

// CompletionStateSnapshot returns the persisted coverage state.
func (r Run) CompletionStateSnapshot() CompletionState {
	if r.RunStartState == nil {
		return ""
	}
	return r.completion
}

// SetCompletionState replaces the persisted coverage state.
func (r *Run) SetCompletionState(state CompletionState) {
	r.ensureStartState()
	r.completion = state
}

// ForkedFromSnapshot returns a defensive copy of the source lineage.
func (r Run) ForkedFromSnapshot() *ForkRef {
	if r.RunStartState == nil || r.forkedFrom == nil {
		return nil
	}
	return new(*r.forkedFrom)
}

// SetForkedFrom replaces the source lineage.
func (r *Run) SetForkedFrom(source *ForkRef) {
	r.ensureStartState()
	if source == nil {
		r.forkedFrom = nil
		return
	}
	r.forkedFrom = new(*source)
}

// ForksSnapshot returns a defensive copy of child lineage.
func (r Run) ForksSnapshot() []ForkRef {
	if r.RunStartState == nil {
		return nil
	}
	return slices.Clone(r.forks)
}

// SetForks replaces the child-lineage projection.
func (r *Run) SetForks(forks []ForkRef) {
	r.ensureStartState()
	r.forks = slices.Clone(forks)
}

func (r *Run) ensureStartState() {
	if r.RunStartState == nil {
		r.RunStartState = &RunStartState{}
	}
}
