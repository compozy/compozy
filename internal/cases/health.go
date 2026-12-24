package cases

type Health struct {
	BackfillComplete bool
	SummaryPending   int64
	RepairPending    int64
	Unrecoverable    int64
	KeyConflicts     int64
}
