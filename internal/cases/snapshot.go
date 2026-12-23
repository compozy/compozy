package cases

import "time"

type Snapshot struct {
	Summary   Summary
	Origin    Origin
	Revision  int64
	Attempts  []AttemptRecord
	Outcomes  []OutcomeRecord
	Links     []Link
	Gaps      []Gap
	Sightings []SightingRecord
	Events    []Event
	// ReadAt is when the records were read. An idle stretch that still goes on is measured up to it.
	ReadAt time.Time
}

type AttemptRecord struct {
	Attempt
	Kind            string
	AgentName       string
	Role            string
	CallerAttemptID string
	CallerSessionID string
	SessionID       string
	ProfileID       string
	WorkspaceID     string
	PriorAttemptID  string
	ReportID        string
	Shared          bool
	Denied          bool
	Deleted         bool
	StallSince      string
	Superseded      bool
	DeletedAt       string
	EndEvidence     string
}

type OutcomeRecord struct {
	Outcome
	ID        string
	SignalID  string
	SignalKey string
	// Retired marks a statement that was replaced or withdrawn. It stays in the events only.
	Retired bool
}

type SightingRecord struct {
	SignalKey string
	At        string
}
