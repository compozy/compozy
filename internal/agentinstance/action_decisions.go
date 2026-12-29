package agentinstance

import (
	"context"
	"errors"
	"time"
)

var ErrDecisionQuery = errors.New("invalid action decision query")

// ActionDecision contains only the redacted explanation of a single call.
type ActionDecision struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	InstanceID  string    `json:"instance_id"`
	ToolID      string    `json:"tool_id"`
	Subject     string    `json:"subject,omitempty"`
	InputDigest string    `json:"-"`
	Verdict     string    `json:"verdict"`
	DecidedBy   string    `json:"decided_by"`
	Risk        string    `json:"risk,omitempty"`
	Reason      string    `json:"reason"`
	Model       string    `json:"model,omitempty"`
	Summary     string    `json:"summary"`
	CreatedAt   time.Time `json:"created_at"`
}

type DecisionQuery struct {
	WithoutQuestion bool
	InstanceID      string
	Since           time.Time
	Cursor          string
	Limit           int
}

type DecisionStore interface {
	ActionDecisions(context.Context, DecisionQuery) ([]ActionDecision, string, error)
	AlwaysAskSubjects(context.Context, string) ([]string, error)
	SetAlwaysAsk(context.Context, string, string, bool) error
}
