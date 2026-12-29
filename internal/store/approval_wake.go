package store

// ApprovalWake holds the immutable result and its current routing decision.
type ApprovalWake struct {
	ID, Origin, Executor, Decision, Note, Execution, Grant string
	SessionID, TurnID, Target, State, WakeSessionID        string
	WorkingDirectory                                       string
	Args, Result, Failure                                  string
	Paused, Edited                                         bool
}

const OperationWakePrefix = "operation:"

func (w ApprovalWake) MessageID() string {
	if w.Origin == "operation" {
		return w.ID
	}
	return "approval:" + w.ID
}
