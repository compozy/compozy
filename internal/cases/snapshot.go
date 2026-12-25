package cases

import "time"

type Snapshot struct {
	Summary  Summary
	Origin   Origin
	Revision int64
	// ObservedAt is the highest write time of the sessions and subagents that can make the summary stale.
	// It is read with the records, so a later write marks the case as dirty again.
	ObservedAt string
	Attempts   []AttemptRecord
	Outcomes   []OutcomeRecord
	Links      []Link
	Gaps       []Gap
	Sightings  []SightingRecord
	Events     []Event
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
	// NotStarted marks a pick or a message that still waits in the queue or never left it. It replaces no work.
	NotStarted bool
	// WorkedAt is when the work began, when that is not StartedAt. The queue can send a later message first.
	WorkedAt    string
	DeletedAt   string
	EndEvidence string
	// SenderSessionID is the session that wrote a message. Sender is set only when that writer is outside
	// the case: an empty SenderSessionID then means the operator.
	SenderSessionID string
	Sender          *Sender
	// HiddenEvidence and HiddenRule keep the entry link of an attempt for the graph counts when the reader
	// loses the link itself, because one of its ends is inaccessible.
	HiddenEvidence string
	HiddenRule     string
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
