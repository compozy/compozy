package agentinstance

import (
	"context"
	"errors"
	"time"
)

type ProposalDispositionState string

const (
	ProposalDispositionDismissed ProposalDispositionState = "dismissed"
	ProposalDispositionSnoozed   ProposalDispositionState = "snoozed"
	ProposalDismissalWindow                               = 7 * 24 * time.Hour
	ProposalSnoozeLimit                                   = 90 * 24 * time.Hour
)

var (
	ErrProposalPickOperatorOnly = errors.New("proposal_pick_operator_only")
	ErrDispositionOperatorOnly  = errors.New("proposal_disposition_operator_only")
	ErrAlreadyDismissed         = errors.New("proposal_already_dismissed")
	ErrNotActionProposal        = errors.New("report_not_action_proposal")
	ErrNotDispositionTracked    = errors.New("report_not_disposition_tracked")
	ErrInvalidSnoozeTime        = errors.New("invalid_snooze_time")
)

type ProposalDisposition struct {
	InstanceID    string                   `json:"instance_id"`
	ReportID      string                   `json:"report_id"`
	ProposalIndex int                      `json:"proposal_index"`
	State         ProposalDispositionState `json:"state"`
	SnoozedUntil  *time.Time               `json:"snoozed_until,omitempty"`
	Actor         string                   `json:"actor"`
	UpdatedAt     time.Time                `json:"updated_at"`
}

type ProposalDispositionRequest struct {
	InstanceID, ReportID, Actor string
	ProposalIndex               int
	State                       ProposalDispositionState
	SnoozedUntil                *time.Time
}

type ProposalDispositionStore interface {
	SetProposalDisposition(context.Context, ProposalDispositionRequest) (ProposalDisposition, error)
	ClearProposalSnooze(ctx context.Context, instanceID, reportID string, proposalIndex int) (bool, error)
	ListProposalDispositions(ctx context.Context, reportID string) ([]ProposalDisposition, error)
	ListRecentDismissedProposals(
		ctx context.Context,
		instanceID string,
		since time.Time,
		limit int,
	) ([]DismissedProposalContext, error)
	WakeExpiredProposalSnoozes(ctx context.Context, now time.Time, limit int) ([]string, error)
}

// DismissedProposalContext contains only the proposal data that a later check needs.
type DismissedProposalContext struct {
	ReportID      string     `json:"report_id"`
	ProposalIndex int        `json:"proposal_index"`
	Title         string     `json:"title"`
	ItemKeys      []string   `json:"item_keys"`
	UpdatedAt     time.Time  `json:"updated_at"`
	SnoozedUntil  *time.Time `json:"snoozed_until,omitempty"`
}

type TriageDispositions struct {
	Dismissed []DismissedProposalContext `json:"dismissed_proposals"`
	Snoozed   []DismissedProposalContext `json:"snoozed_proposals"`
}
