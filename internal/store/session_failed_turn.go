package store

import "strings"

// failedTurnPrefix marks an EndedEarlyTurnID whose turn failed. The failed turn and the early stop share one
// column, so one fence, one dismissal and one badge rank cover both causes.
const failedTurnPrefix = "failed:"

// FailedTurnMark returns the EndedEarlyTurnID value of a failed turn.
func FailedTurnMark(turnID string) string {
	return failedTurnPrefix + strings.TrimSpace(turnID)
}

// FailedTurnID returns the turn that a mark reports as failed.
func FailedTurnID(mark string) (string, bool) {
	return strings.CutPrefix(strings.TrimSpace(mark), failedTurnPrefix)
}
