package contract

import (
	"time"

	"github.com/compozy/compozy/internal/followups"
)

const CapabilityFollowUpRequestID = "follow_up_request_id.v1"

type FollowUpsResponse struct {
	FollowUps []followups.Item `json:"follow_ups"`
}
type FollowUpResponse struct {
	FollowUp followups.Item `json:"follow_up"`
}

type AddFollowUpRequest struct {
	RequestID     string     `json:"request_id,omitempty"`
	Expects       string     `json:"expects,omitempty"`
	Title         string     `json:"title"`
	Kind          string     `json:"kind,omitempty"`
	Owner         string     `json:"owner,omitempty"`
	DueAt         *time.Time `json:"due_at,omitempty"`
	DueDateOnly   bool       `json:"due_date_only,omitempty"`
	Timezone      string     `json:"timezone,omitempty"`
	Person        string     `json:"person,omitempty"`
	Subject       string     `json:"subject,omitempty"`
	SourceTool    string     `json:"source_tool,omitempty"`
	SourceAccount string     `json:"source_account,omitempty"`
	SourceRef     string     `json:"source_ref,omitempty"`
}

func (r AddFollowUpRequest) Input(instance string) followups.CreateInput {
	return followups.CreateInput{RequestID: r.RequestID, Expects: r.Expects,
		InstanceID: instance, Title: r.Title, Kind: r.Kind, Owner: r.Owner,
		DueAt: r.DueAt, DueDateOnly: r.DueDateOnly, Timezone: r.Timezone, Person: r.Person, Subject: r.Subject,
		SourceTool: r.SourceTool, SourceAccount: r.SourceAccount, SourceRef: r.SourceRef}
}

type UpdateFollowUpRequest struct {
	Expects      string     `json:"expects,omitempty"`
	State        string     `json:"state,omitempty"`
	DueAt        *time.Time `json:"due_at,omitempty"`
	DueDateOnly  bool       `json:"due_date_only,omitempty"`
	ClearDue     bool       `json:"clear_due,omitempty"`
	Timezone     string     `json:"timezone,omitempty"`
	SnoozedUntil *time.Time `json:"snoozed_until,omitempty"`
	Evidence     string     `json:"evidence,omitempty"`
}

func (r UpdateFollowUpRequest) Input(instance, id string, agent bool) followups.UpdateInput {
	return followups.UpdateInput{
		Expects:      r.Expects,
		InstanceID:   instance,
		ID:           id,
		Agent:        agent,
		State:        r.State,
		DueAt:        r.DueAt,
		DueDateOnly:  r.DueDateOnly,
		ClearDue:     r.ClearDue,
		Timezone:     r.Timezone,
		SnoozedUntil: r.SnoozedUntil,
		Evidence:     r.Evidence,
	}
}
