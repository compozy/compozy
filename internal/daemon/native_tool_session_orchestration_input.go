package daemon

import (
	"github.com/compozy/compozy/internal/api/contract"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeSessionTargetInput struct {
	SessionID string `json:"session_id"`
}

type nativeSessionWaitInput struct {
	SessionID string   `json:"session_id"`
	Until     []string `json:"until"`
	TimeoutMS int64    `json:"timeout_ms"`
}

type nativeSessionSpawnInput struct {
	AgentName        string                             `json:"agent_name"`
	Provider         string                             `json:"provider"`
	Model            string                             `json:"model"`
	ReasoningEffort  string                             `json:"reasoning_effort"`
	Speed            string                             `json:"speed"`
	ACPOptions       []contract.AgentACPOptionSelection `json:"acp_options"`
	Name             string                             `json:"name"`
	Workspace        string                             `json:"workspace"`
	PromptOverlay    string                             `json:"prompt_overlay"`
	SpawnRole        string                             `json:"spawn_role"`
	TTLSeconds       int64                              `json:"ttl_seconds"`
	AutoStopOnParent *bool                              `json:"auto_stop_on_parent"`
	NotifyCreator    *bool                              `json:"notify_creator"`
	Tools            []string                           `json:"tools"`
	Skills           []string                           `json:"skills"`
	MCPServers       []string                           `json:"mcp_servers"`
	WorkspacePaths   []string                           `json:"workspace_paths"`
	// InheritPermissions keeps the caller's grant for each omitted permission list.
	InheritPermissions bool                              `json:"inherit_permissions"`
	Toolsets           []string                          `json:"toolsets"`
	Worktree           string                            `json:"worktree"`
	NewWorktree        *contract.SpawnNewWorktreeRequest `json:"new_worktree"`
	Prompt             string                            `json:"prompt"`

	IdempotencyKey string `json:"idempotency_key"`
}

type nativeSessionApproveInput struct {
	ApprovalID string `json:"approval_id"`
	SessionID  string `json:"session_id"`
	RequestID  string `json:"request_id"`
	Decision   string `json:"decision"`
}

type nativeSessionClarifyAnswerInput struct {
	Cancel    bool                                `json:"cancel"`
	Answers   []toolspkg.ClarifyItemAnswerRequest `json:"answers"`
	SessionID string                              `json:"session_id"`
	RequestID string                              `json:"request_id"`
	Choice    *int                                `json:"choice"`
	Text      string                              `json:"text"`
}
