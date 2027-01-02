package contract

import (
	"time"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// SessionPresenceRequest acquires, renews, or releases one operator presence lease.
type SessionPresenceRequest struct {
	Visible bool   `json:"visible"`
	LeaseID string `json:"lease_id,omitempty"`
}

// SessionPresenceResponse identifies a newly acquired presence lease.
type SessionPresenceResponse struct {
	LeaseID string `json:"lease_id"`
}

// SessionWaitRequest starts or resumes one bounded session badge wait.
type SessionWaitRequest struct {
	Until     []string `json:"until,omitempty"`
	TimeoutMS int64    `json:"timeout_ms"`
	Epoch     int64    `json:"epoch,omitzero"`
	ResumeID  string   `json:"resume_id,omitempty"`
}

// SessionWaitResponse reports one bounded wait outcome and its catalog fence.
type SessionWaitResponse struct {
	SessionID string   `json:"session_id"`
	Outcome   string   `json:"outcome"`
	State     string   `json:"state,omitempty"`
	WaitedMS  int64    `json:"waited_ms"`
	Until     []string `json:"until,omitempty"`
	Revision  int64    `json:"revision"`
	ResumeID  string   `json:"resume_id,omitempty"`
}

// PendingInteractionPayload is the sanitized public interaction projection.
type PendingInteractionPayload struct {
	Agent string            `json:"agent,omitempty"`
	Place map[string]string `json:"place,omitempty"`
	// Action holds the public fields of the action that a permission request asks to run.
	Action map[string]any `json:"action,omitempty"`
	// ActionComplete is true only when Action and Resource show the full action. Otherwise a
	// client reads the request from the transcript before it offers to allow it.
	ActionComplete bool `json:"action_complete,omitzero"`
	// ActionHiddenFields names the fields that Action removes or masks.
	ActionHiddenFields []string `json:"action_hidden_fields,omitempty"`
	// Resource names the file or the object of a permission request.
	Resource    string `json:"resource,omitempty"`
	Mode        string `json:"mode,omitempty"`
	ChoicesOnly bool   `json:"choices_only,omitempty"`
	// Multiple marks a question answered with a set of choices.
	Multiple           bool                   `json:"multiple,omitempty"`
	Description        string                 `json:"description,omitempty"`
	Recommended        *int                   `json:"recommended,omitzero"`
	ChoiceDescriptions []string               `json:"choice_descriptions,omitempty"`
	Questions          []toolspkg.ClarifyItem `json:"questions,omitempty"`

	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	SessionID         string     `json:"session_id"`
	InteractionID     string     `json:"interaction_id"`
	Kind              string     `json:"kind"`
	ProviderRequestID string     `json:"provider_request_id"`
	TurnID            string     `json:"turn_id,omitempty"`
	Title             string     `json:"title,omitempty"`
	Choices           []string   `json:"choices,omitempty"`
	Decisions         []string   `json:"decisions,omitempty"`
	ToolID            string     `json:"tool_id,omitempty"`
	Status            string     `json:"status"`
	CreatedAt         time.Time  `json:"created_at"`
	ResolvedAt        *time.Time `json:"resolved_at,omitempty"`
	Resolution        string     `json:"resolution,omitempty"`
	ResolvedBy        string     `json:"resolved_by,omitempty"`
	// Resolver names the agent that decided. It contains only Hidden when the viewer cannot read
	// that agent, and is absent for a person and for an old record.
	Resolver *store.InteractionResolver `json:"resolver,omitempty"`
}

// SessionInteractionsResponse lists restart-durable actionable interactions.
type SessionInteractionsResponse struct {
	Interactions []PendingInteractionPayload `json:"interactions"`
}

// SessionAttentionSummaryPayload carries exact operator-wide attention counts.
type SessionAttentionSummaryPayload struct {
	// An empty list means no session outside the subagent population is working.
	WorkingProfileIDs []string                           `json:"working_profile_ids,omitzero"`
	TerminalApprovals []TerminalApprovalCountPayload     `json:"terminal_approvals,omitempty"`
	NeedsYou          int                                `json:"needs_you"`
	Finished          int                                `json:"finished"`
	ByWorkspace       []WorkspaceAttentionSummaryPayload `json:"by_workspace"`
}

// TerminalApprovalCountPayload is an exact count for one workspace/profile pair, including child sessions.
type TerminalApprovalCountPayload struct {
	WorkspaceID string `json:"workspace_id"`
	ProfileID   string `json:"profile_id"`
	Count       int    `json:"count"`
}

// WorkspaceAttentionSummaryPayload carries exact counts for one workspace.
type WorkspaceAttentionSummaryPayload struct {
	WorkspaceID string `json:"workspace_id"`
	NeedsYou    int    `json:"needs_you"`
	Finished    int    `json:"finished"`
}

// SessionNoticeSeenRequest names one visible notice. Card IDs include the revision.
type SessionNoticeSeenRequest struct {
	NoticeID string `json:"notice_id"`
}
