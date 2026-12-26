package contract

import "time"

// AttentionNotificationPayload describes one unread occurrence.
type AttentionNotificationPayload struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	SourceID       string    `json:"source_id"`
	WorkspaceID    string    `json:"workspace_id"`
	WorkspaceLabel string    `json:"workspace_label"`
	Title          string    `json:"title"`
	Detail         string    `json:"detail"`
	OccurredAt     time.Time `json:"occurred_at"`
	Finished       bool      `json:"finished"`
	// DetailSource distinguishes daemon copy from operator or agent text.
	DetailSource string `json:"detail_source,omitempty"`
	// Migration counts let clients translate the description without parsing Detail.
	RetiredHookCount int    `json:"retired_hook_count,omitempty"`
	FloatingToTabs   int    `json:"floating_to_tabs,omitempty"`
	MinimizedToTabs  int    `json:"minimized_to_tabs,omitempty"`
	PinsDropped      int    `json:"pins_dropped,omitempty"`
	Badge            string `json:"badge,omitempty"`
	AgentName        string `json:"agent_name,omitempty"`
	RunID            string `json:"run_id,omitempty"`
	// UnreadFailures counts the failures in a grouped bell row.
	UnreadFailures int `json:"unread_failures,omitempty"`
	// FailureStreak is the count of failed automation runs in a row, on the run that reached the limit.
	FailureStreak int `json:"failure_streak,omitempty"`
	// PausedJob reports that this run paused its automation job.
	PausedJob   bool   `json:"paused_job,omitempty"`
	NodeID      string `json:"node_id,omitempty"`
	ItemIndex   int    `json:"item_index"`
	Generation  int    `json:"generation"`
	LoopName    string `json:"loop_name,omitempty"`
	RequestKind string `json:"request_kind,omitempty"`
	TerminalID  string `json:"terminal_id,omitempty"`
	Redacted    bool   `json:"redacted"`
	// SessionType and InstanceID let a session row name a non-operator origin, as the session
	// payload's type and instance_id do.
	SessionType string                `json:"session_type,omitempty"`
	InstanceID  string                `json:"instance_id,omitempty"`
	MCPAuth     *MCPAuthNoticePayload `json:"mcp_auth,omitempty"`
	// Action and Resource say what an operator notice is about, as the live notice event does.
	Action   string `json:"action,omitempty"`
	Resource string `json:"resource,omitempty"`
}

// AttentionNotificationsResponse carries exact unread counts and a snapshot covering every page.
type AttentionNotificationsResponse struct {
	Snapshot string                         `json:"snapshot"`
	Total    int                            `json:"total"`
	NeedsYou int                            `json:"needs_you"`
	Finished int                            `json:"finished"`
	Items    []AttentionNotificationPayload `json:"items"`
}

// AcknowledgeAttentionRequest acknowledges one snapshot member, or every member when id is omitted.
type AcknowledgeAttentionRequest struct {
	Snapshot string `json:"snapshot"     binding:"required"`
	ID       string `json:"id,omitempty"`
}
