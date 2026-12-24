package swarm

type taskStatus string

const (
	taskOpen     taskStatus = "open"
	taskFinished taskStatus = "finished"
	taskClosed   taskStatus = "closed"
)

// memberRecord holds the stored facts of one member that a rule reads.
type memberRecord struct {
	name            string
	kind            string
	state           string
	assignmentState string
	// doneSummarySeq is the number of the last report. Zero means that no report exists.
	doneSummarySeq int64
}

// joined is false for a member that never started, so its task does not count.
func (m *memberRecord) joined() bool {
	return m.state != stateAdding && m.state != stateAddFailed
}

// taskState is the only reader of the stored assignment state for a display or a count.
// A task of a member that left stays finished when a report exists, also after a mention opened it again.
func taskState(m memberRecord, swarmFinished bool) taskStatus {
	switch {
	case m.assignmentState == stateFinished:
		return taskFinished
	case !swarmFinished && m.state != stateRetired:
		return taskOpen
	case m.doneSummarySeq > 0:
		return taskFinished
	default:
		return taskClosed
	}
}
