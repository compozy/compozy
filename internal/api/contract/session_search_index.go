package contract

// SessionSearchIndexState tells how complete the answers of a text search are.
type SessionSearchIndexState string

const (
	// SessionSearchIndexReady has the text of every session.
	SessionSearchIndexReady SessionSearchIndexState = "ready"
	// SessionSearchIndexBuilding serves the sessions that are ready while it reads the others.
	SessionSearchIndexBuilding SessionSearchIndexState = "building"
	// SessionSearchIndexDegraded has no text for one or more sessions.
	SessionSearchIndexDegraded SessionSearchIndexState = "degraded"
	// SessionSearchIndexUnavailable serves no text.
	SessionSearchIndexUnavailable SessionSearchIndexState = "unavailable"
)

// SessionSearchIndexStateValues lists every state for the published schema.
func SessionSearchIndexStateValues() []string {
	return []string{
		string(SessionSearchIndexReady),
		string(SessionSearchIndexBuilding),
		string(SessionSearchIndexDegraded),
		string(SessionSearchIndexUnavailable),
	}
}

// SessionSearchIndexStatus describes the text index of every session on this daemon.
type SessionSearchIndexStatus struct {
	State           SessionSearchIndexState `json:"state"`
	IndexedSessions int64                   `json:"indexed_sessions"`
	TotalSessions   int64                   `json:"total_sessions"`
	FailedSessions  int64                   `json:"failed_sessions"`
	SizeBytes       int64                   `json:"size_bytes"`
	LastErrorCode   string                  `json:"last_error_code"`
}
