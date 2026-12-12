package store

import "context"

// SessionStatusSummary contains exact counts across the selected durable population.
type SessionStatusSummary struct {
	Total    int
	Active   int
	ByStatus map[string]int
	ByBadge  map[string]int
}

// SessionStatusRow is the narrow ownership and attention projection keyed by session ID.
type SessionStatusRow struct {
	ProfileID   string
	WorkspaceID string
	Attention   SessionAttention
}

// SessionStatusRowsReader reads the ownership/attention fields needed for metadata counts.
type SessionStatusRowsReader interface {
	SessionStatusRows(context.Context, ReadScope) (map[string]*SessionStatusRow, error)
}

// SessionFailureSummary contains exact visible failure counts and at most ten recent failures.
type SessionFailureSummary struct {
	Total  int
	ByKind map[FailureKind]int
	Recent []SessionInfo
}

type SessionFailureSummaryReader interface {
	SessionFailureSummary(context.Context, ReadScope) (SessionFailureSummary, error)
}
