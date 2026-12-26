package cases

type Health struct {
	BackfillComplete bool
	SummaryPending   int64
	// RepairPending and Unrecoverable count cases. One case can be in both.
	RepairPending int64
	Unrecoverable int64
	// KeyConflicts counts the cases that ever had a conflicting key. The record stays after the source is fixed,
	// so it is history and not a warning.
	KeyConflicts int64
	KeyWarnings  []KeyWarning
}

// KeyWarning names a source whose last poll had an invalid or a conflicting case_key.
type KeyWarning struct {
	Code        string
	ProfileName string
	AgentName   string
	SourceID    string
}
