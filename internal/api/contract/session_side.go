package contract

import (
	"time"

	"github.com/compozy/compozy/internal/session"
)

type SideRuntimeOverrideInput struct {
	Provider        string                    `json:"provider,omitempty"`
	Model           string                    `json:"model,omitempty"`
	ReasoningEffort ReasoningEffort           `json:"reasoning_effort,omitempty"`
	Speed           Speed                     `json:"speed,omitempty"`
	ACPOptions      []AgentACPOptionSelection `json:"acp_options,omitempty"`
}

func (r *SideRuntimeOverrideInput) SessionRuntime() *session.SideRuntimeOverride {
	if r == nil {
		return nil
	}
	payload := PromptRuntimeSelectionPayload(*r)
	return new(session.SideRuntimeOverride(*PromptRuntimeSelectionFromPayload(&payload)))
}

type OpenSessionSideRequest struct {
	Message        string                    `json:"message,omitempty"`
	AgentName      string                    `json:"agent_name,omitempty"`
	Runtime        *SideRuntimeOverrideInput `json:"runtime,omitempty"`
	Attachments    []string                  `json:"attachments,omitempty"`
	Name           string                    `json:"name,omitempty"`
	IdempotencyKey string                    `json:"idempotency_key"`
}

type SessionSideItemPayload struct {
	OwnedSubagentCount     int                     `json:"owned_subagent_count"`
	DeleteFamilyRevision   string                  `json:"delete_family_revision"`
	SubagentSummary        *SubagentSummaryPayload `json:"subagent_summary,omitempty"`
	AgentName              string                  `json:"agent_name"`
	Badge                  string                  `json:"badge"`
	HasFailure             bool                    `json:"has_failure"`
	LastReplyRevision      int64                   `json:"last_reply_revision"`
	ID                     string                  `json:"id"`
	Name                   string                  `json:"name"`
	State                  string                  `json:"state"`
	Prompting              bool                    `json:"prompting"`
	PendingPermissionCount int                     `json:"pending_permission_count"`
	PendingClarifyCount    int                     `json:"pending_clarify_count"`
	ArchivedAt             *time.Time              `json:"archived_at"`
	CreatedAt              time.Time               `json:"created_at"`
	UpdatedAt              time.Time               `json:"updated_at"`
}

type SessionSidesResponse struct {
	Sides []SessionSideItemPayload `json:"sides"`
}

type SessionSideCommandResult struct {
	SessionID            string `json:"session_id"`
	Seed                 string `json:"seed"`
	SourceTurnInProgress bool   `json:"source_turn_in_progress"`
}

type PromoteSessionSideResponse struct {
	Session               SessionPayload `json:"session"`
	FormerParentSessionID string         `json:"former_parent_session_id"`
}
type DeleteSideFamilyResponse struct {
	DeletedSessionID      string   `json:"deleted_session_id"`
	DeletedSubagentIDs    []string `json:"deleted_subagent_ids"`
	DeletedPredecessorIDs []string `json:"deleted_predecessor_ids"`
}
type DeleteSideFamilyPartialErrorPayload struct {
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Phase      string   `json:"phase"`
	DeletedIDs []string `json:"deleted_ids"`
	FailedID   string   `json:"failed_id"`
}
