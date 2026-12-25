package agentinstance

import (
	"context"
	"time"
)

// CheckInCase is a case that a picked proposal of the check-in works on.
type CheckInCase struct {
	ID            string `json:"id"`
	AttemptID     string `json:"attempt_id"`
	ProposalIndex int    `json:"proposal_index"`
	ProposalTitle string `json:"proposal_title"`
}

type CheckInProposalSummary struct {
	Cases        []CheckInCase         `json:"cases,omitempty"`
	Dispositions []ProposalDisposition `json:"dispositions,omitempty"`
	AutoAccepted int64                 `json:"auto_accepted"`
	Waiting      int64                 `json:"waiting"`
}
type CheckIn struct {
	Sources     []CheckInSource
	QuietReason string
	Evidence    string
	CalledModel bool
	ReadAudit
	Proposals    CheckInProposalSummary
	OccurrenceID string
	ToolsStatus  string
	ToolCalls    []CheckInToolCall
	ID           string
	Result       string
	Detail       string
	Reason       string
	CreatedAt    time.Time
}

type CheckInReader interface {
	CountQuietCheckIns(context.Context, string, *time.Time) (int64, error)
	ListCheckIns(context.Context, string, string, int) ([]CheckIn, error)
}
