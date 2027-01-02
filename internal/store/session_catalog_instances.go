package store

import "time"

// SessionInstanceSignal is the caller's snapshot for one current main.
type SessionInstanceSignal struct {
	InstanceID      string
	ProfileID       string
	WorkspaceID     string
	AgentName       string
	Column          string
	ReportAt        *time.Time
	InteractionKind string `json:"-"`
	// Acknowledgeable reports a cause that an instance acknowledgement clears. Unanswered
	// proposals, skill reviews and pauses stay until the operator acts on them.
	Acknowledgeable bool `json:"-"`
}

type SessionInstanceSignals map[string]SessionInstanceSignal

func (signals SessionInstanceSignals) Match(id, instance, profile, workspace, agent string) *SessionInstanceSignal {
	s, ok := signals[id]
	if !ok || s.InstanceID == "" || instance != "" && s.InstanceID != instance ||
		s.ProfileID != profile || s.WorkspaceID != workspace || s.AgentName != agent {
		return nil
	}
	return &s
}

type SessionInstanceSummary struct {
	MovedToComputerID        string     `json:"moved_to_computer_id,omitempty"`
	MovedToComputerName      string     `json:"moved_to_computer_name,omitempty"`
	InstanceID               string     `json:"instance_id"`
	State                    string     `json:"state"`
	PauseReason              string     `json:"pause_reason"`
	ChecksEnabled            bool       `json:"checks_enabled"`
	NextWakeAt               *time.Time `json:"next_wake_at"`
	ActiveSchedulesCount     int64      `json:"active_schedules_count"`
	PendingProposalsCount    int64      `json:"pending_proposals_count"`
	PendingSkillReviewsCount int64      `json:"pending_skill_reviews_count"`
	UnreadFailuresCount      int64      `json:"unread_failures_count"`
	LastCheckStatus          string     `json:"last_check_status"`
	LastCheckAt              *time.Time `json:"last_check_at"`
	DailyBudgetExceeded      bool       `json:"daily_budget_exceeded"`
}

type SessionInstanceProjection struct {
	MainID  string
	Signal  SessionInstanceSignal
	Summary SessionInstanceSummary
}
