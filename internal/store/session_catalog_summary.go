package store

import (
	"context"
	"time"
)

// SessionStatusSummary contains exact counts across the selected durable population.
type SessionStatusSummary struct {
	Total    int
	Active   int
	ByStatus map[string]int
	ByBadge  map[string]int
}

// SessionStatusRow is the narrow ownership and attention projection keyed by session ID.
type SessionStatusRow struct {
	WaitingForQuota          bool
	RestartPhase             string
	StopReason               StopReason
	StopActor, StopDetail    string
	SuppressRestartAttention bool
	ProfileID                string
	WorkspaceID              string
	Attention                SessionAttention
}

// SessionStatusRowsReader reads the ownership/attention fields needed for metadata counts.
type SessionStatusRowsReader interface {
	SessionStatusRows(context.Context, ReadScope) (map[string]*SessionStatusRow, error)
}

// SessionFailureSummary contains exact visible failure counts and at most ten recent failures. A
// cancellation is a choice of the user, so the counts include it and Recent does not.
type SessionFailureSummary struct {
	Total  int
	ByKind map[FailureKind]int
	Recent []SessionInfo
}

// SessionFailureCount counts the failures of one kind in a time window.
type SessionFailureCount struct {
	Kind   FailureKind
	Count  int
	LastAt time.Time
}

// SessionUse records the last activity of the sessions of one agent and provider.
type SessionUse struct {
	AgentName string
	Provider  string
	LastAt    time.Time
}

type SessionFailureSummaryReader interface {
	SessionFailureSummary(context.Context, ReadScope) (SessionFailureSummary, error)
	// SessionFailuresSince counts the failures from the given time, in the order of their kinds.
	SessionFailuresSince(context.Context, ReadScope, time.Time) ([]SessionFailureCount, error)
	// SessionUseSince lists the agents and providers with session activity from the given time.
	SessionUseSince(context.Context, ReadScope, time.Time) ([]SessionUse, error)
}
