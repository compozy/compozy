package store

import (
	"errors"
	"time"
)

var ErrStaleInterruption = errors.New("store: the interruption is no longer open")

const (
	RestartItemPending        = "pending"
	RestartItemTurn           = "turn"
	RestartItemQuestion       = "question"
	RestartOperatorStop       = "operator_stop"
	RestartQuestionExpired    = "question_expired"
	RestartPermissionCanceled = "canceled_by_restart"
)

type DaemonRestart struct {
	ID, Kind, Cause                           string
	FromVersion, ToVersion                    string
	StoppedAt, ReadyAt, SettledAt, LastSeenAt time.Time
	LiveTerminals                             int
}

type DaemonRestartItem struct {
	RestartID, Kind, ItemID           string
	SessionID, WorkspaceID, ProfileID string
	Outcome, Reason                   string
	UpdatedAt                         time.Time
}

type RestartCounts struct {
	Continued  int64 `json:"continued"`
	Relaunched int64 `json:"relaunched"`
	Reopened   int64 `json:"reopened"`
	Ended      int64 `json:"ended"`
	NeedsYou   int64 `json:"needs_you"`
	Pending    int64 `json:"pending"`
}

const (
	InterruptionHeld      = "held"
	InterruptionClaimed   = "claimed"
	InterruptionClosed    = "closed"
	InterruptionContinued = "continued"
	InterruptionNeedsYou  = "needs_you"
	InterruptionAsking    = "asking"
	InterruptionUnchecked = "unchecked"
)

// SessionInterruption is the durable projection of one interrupted turn.
type SessionInterruption struct {
	ID            string
	SessionID     string
	TurnID        string
	RestartID     string
	State         string
	Reason        string
	QuestionID    string
	InputID       string
	InterruptedAt string
}

type InterruptionUpdate struct {
	SessionInterruption
	// A saved refusal can repair only a held interruption of the same turn.
	RequireHeld bool
	// Verify the catalog version before replacing an upgrade placeholder.
	UncheckedID                         string
	StopSeq                             int64
	StopReason                          StopReason
	StopActor, StopDetail, SessionState string
}

type InterruptionAdmission struct {
	ID, Actor string
	Prompt    *SessionInputSyntheticPrompt
	Question  *PendingInteractionTransition
}

type RestartNoteTurn struct {
	SessionID, TurnID string
}

type RestartNoteTerminal struct {
	Run                                                 int
	State, Command, Cwd, OutputState, NotRunnableReason string
	Relaunch, RelaunchReason, ReadyJSON                 string
}

func (c *RestartCounts) AddOutcome(outcome string, n int64) {
	switch outcome {
	case InterruptionContinued:
		c.Continued += n
	case "relaunched":
		c.Relaunched += n
	case "reopened":
		c.Reopened += n
	case "ended":
		c.Ended += n
	case InterruptionNeedsYou:
		c.NeedsYou += n
	case RestartItemPending:
		c.Pending += n
	}
}
