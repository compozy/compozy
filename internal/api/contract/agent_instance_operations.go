package contract

import "time"

// ExternalOperation omits raw receipts, account credentials, and tool arguments.
type ExternalOperation struct {
	WorkspaceID string     `json:"workspace_id,omitempty"`
	ID          string     `json:"id"`
	InstanceID  string     `json:"instance_id"`
	SessionID   string     `json:"session_id"`
	ToolID      string     `json:"tool_id"`
	ApprovalID  string     `json:"approval_id,omitempty"`
	State       string     `json:"state"`
	Target      string     `json:"target,omitempty"`
	Content     string     `json:"content,omitempty"`
	ReadTool    string     `json:"read_tool,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	SentAt      *time.Time `json:"sent_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Sent        *bool      `json:"sent,omitempty"`
	ResolvedBy  string     `json:"resolved_by,omitempty"`
}

type AgentInstanceOperationsResponse struct {
	Operations []ExternalOperation `json:"operations"`
}

type ResolveOperationRequest struct {
	Sent *bool `json:"sent"`
}
