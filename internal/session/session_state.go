package session

import "github.com/compozy/compozy/internal/store"

// State is the lifecycle state of a managed runtime session.
type State string

const (
	StateStarting State = "starting"
	StateActive   State = "active"
	StateStopping State = "stopping"
	StateStopped  State = "stopped"
	// StateOrphaned marks a catalog row whose session directory is gone.
	// The row is a residual record, not a live session: it has no process and no
	// runtime, cannot be resumed or prompted, and can only be inspected or deleted.
	StateOrphaned State = store.SessionStateOrphaned
)

// IsTerminalState reports whether a session can no longer make progress on its own.
// An orphaned catalog row is terminal: its directory is gone, so it has no process
// and no runtime even though the row remains readable and deletable.
func IsTerminalState(state State) bool {
	return state == StateStopped || state == StateOrphaned
}

// IsLiveState reports whether a session may still run or settle. Every state that
// is not terminal counts as live, so an unknown state is never settled or canceled
// as if its process had exited.
func IsLiveState(state State) bool {
	return !IsTerminalState(state)
}
