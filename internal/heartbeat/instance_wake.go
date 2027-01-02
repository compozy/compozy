package heartbeat

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
)

type InstanceWakeState struct {
	LatestTriageReason                                                             string
	LastReason                                                                     string
	UnattendedTurns                                                                int64
	RotationDueSession                                                             string
	InstanceID, NextWakeAt, LastWakeAt, LastDigest, LastDigestAt, AutomationCursor string
	OccurrenceID, TriageSessionID, OccurrenceStartedAt                             string
	QuietStreak, FailureStreak                                                     int64
	Canceled                                                                       bool
	Deferred                                                                       bool
}
type AdmitRequest struct {
	Day, TimeZone            string
	SourcesAsked             int
	Scheduled                bool
	ExpectedDue              string
	Sources                  []PolledSource
	EventIDs                 []string
	InstanceID, OccurrenceID string
	Now, NextWakeAt          time.Time
	ExpiresAt                time.Time
	ManualCheck              bool
	MaxConcurrent            int
}
type FinishResult struct {
	FollowUps []followups.Item
	Picks     []agentinstance.Pick
	Changed   bool
	Paused    *agentinstance.Instance
}

type FinishRequest struct {
	NoticesPerDay       int
	HasWrites           bool
	Day, TimeZone       string
	Schedule            *agentinstance.PickSchedule
	ObservedReadFailure bool
	FollowUps           []followups.Check
	DigestItemKeys      map[string]bool
	SourceFailure       *agentinstance.ReportInput
	Duration            time.Duration
	agentinstance.ReadAudit
	Preview                                                  bool
	Preferences                                              Preferences
	Scheduled                                                bool
	DeliveryMode                                             string
	Actions                                                  []ActionDecl
	AuthorityDigest, DefinitionDir                           string
	AutoAcceptPerDay, QueueCap                               int
	ToolsStatus                                              string
	HasSources, SourceMore                                   bool
	MinInterval                                              time.Duration
	UnattendedTurnLimit                                      int64
	QuietBackoffCap                                          time.Duration
	FatigueLimit                                             int64
	Interval, MaxInterval                                    time.Duration
	InstanceID, OccurrenceID, Source, Result, Reason, Detail string
	Digest, AutomationCursor                                 string
	DeniedCalls                                              int64
	Now, NextWakeAt, ExpiresAt                               time.Time
	Report                                                   *agentinstance.ReportInput
	// NoSession keeps the bound session ID out of the case history, because it has no session.
	NoSession bool
}
type SkipRequest struct {
	SourcesAsked                            int
	Deferred                                bool
	Sources                                 []PolledSource
	ManualCheck                             bool
	InstanceID, ExpectedDue, Reason, Detail string
	Now, NextWakeAt, ExpiresAt              time.Time
	// EventWakeAt is the earliest time a waiting event may wake the agent. The zero value uses NextWakeAt.
	EventWakeAt time.Time
}
type InstanceWakeStore interface {
	Due(context.Context, time.Time, int) ([]InstanceWakeState, error)
	Inflight(context.Context) ([]InstanceWakeState, error)
	WakeState(context.Context, string) (InstanceWakeState, error)
	Admit(context.Context, AdmitRequest) (bool, error)
	Skip(context.Context, SkipRequest) (bool, error)
	BindTriage(context.Context, string, string, string) (bool, error)
	Finish(context.Context, *FinishRequest) (FinishResult, error)
}
