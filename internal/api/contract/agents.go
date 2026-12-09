package contract

import (
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

// AgentIdentityPayload describes the daemon-authenticated caller identity.
type AgentIdentityPayload struct {
	SessionID string `json:"session_id"`
	AgentName string `json:"agent_name"`
	Provider  string `json:"provider"`
	Model     string `json:"model,omitempty"`
}

// AgentWorkspacePayload is the compact workspace context used by agent endpoints.
type AgentWorkspacePayload struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	RootDir string `json:"root_dir,omitempty"`
}

// SessionLineagePayload exposes safe parent/child lineage metadata for spawned sessions.
type SessionLineagePayload struct {
	ParentSessionID  string                       `json:"parent_session_id,omitempty"`
	RootSessionID    string                       `json:"root_session_id,omitempty"`
	SpawnDepth       int                          `json:"spawn_depth"`
	SpawnRole        string                       `json:"spawn_role,omitempty"`
	Kind             store.LineageKind            `json:"kind,omitempty"`
	OriginMessageID  string                       `json:"origin_message_id,omitempty"`
	OriginAgentName  string                       `json:"origin_agent_name,omitempty"`
	TTLExpiresAt     *time.Time                   `json:"ttl_expires_at,omitempty"`
	AutoStopOnParent bool                         `json:"auto_stop_on_parent"`
	NotifyCreator    bool                         `json:"notify_creator"`
	SpawnBudget      SpawnBudgetPayload           `json:"spawn_budget"`
	PermissionPolicy SpawnPermissionPolicyPayload `json:"permission_policy"`
}

// SpawnBudgetPayload is the transport read model for bounded spawn limits. It reports
// the effective budget the daemon enforces for this session's own governed children;
// unset caps resolve to the daemon defaults.
type SpawnBudgetPayload struct {
	MaxChildren           int   `json:"max_children"`
	MaxDepth              int   `json:"max_depth"`
	TTLSeconds            int64 `json:"ttl_seconds"`
	MaxActivePerWorkspace int   `json:"max_active_per_workspace,omitempty"`
}

// SpawnPermissionPolicyPayload captures concrete permission atoms available to a spawned session.
type SpawnPermissionPolicyPayload struct {
	Tools          []string `json:"tools"`
	Skills         []string `json:"skills"`
	MCPServers     []string `json:"mcp_servers"`
	WorkspacePaths []string `json:"workspace_paths"`
}

// SpawnPermissionRequestPayload is the requested spawn permission narrowing. An absent
// list stays distinct from an empty one: with inherit_permissions it keeps the caller's
// grant, while [] grants nothing.
type SpawnPermissionRequestPayload struct {
	Tools          []string `json:"tools,omitzero"`
	Skills         []string `json:"skills,omitzero"`
	MCPServers     []string `json:"mcp_servers,omitzero"`
	WorkspacePaths []string `json:"workspace_paths,omitzero"`
}

// Policy returns the literal requested atoms as a policy payload.
func (p SpawnPermissionRequestPayload) Policy() SpawnPermissionPolicyPayload {
	return SpawnPermissionPolicyPayload(p)
}

// AgentCapabilityPayload describes one caller capability atom.
type AgentCapabilityPayload struct {
	ID      string `json:"id"`
	Summary string `json:"summary,omitempty"`
	Source  string `json:"source,omitempty"`
}

// AgentLimitsPayload reports safe runtime limits relevant to agent decisions. The spawn
// fields describe the calling session's own effective budget for governed children;
// GovernedSpawnDepth is the depth compared to MaxSpawnDepth, not lineage spawn_depth.
type AgentLimitsPayload struct {
	MaxChildren              int    `json:"max_children"`
	MaxSpawnDepth            int    `json:"max_spawn_depth"`
	MaxActivePerWorkspace    int    `json:"max_active_per_workspace,omitempty"`
	GovernedSpawnDepth       int    `json:"governed_spawn_depth"`
	CanSpawnChildren         bool   `json:"can_spawn_children"`
	SpawnBlockedReason       string `json:"spawn_blocked_reason,omitempty"`
	MaxActiveExecutionLeases int    `json:"max_active_execution_leases"`
	ContextSectionLimit      int    `json:"context_section_limit"`
}

// ExecutionLeaseSummaryPayload is the safe read projection for Loop execution lease state.
type ExecutionLeaseSummaryPayload struct {
	ExecutionID    string           `json:"execution_id"`
	LoopRunID      string           `json:"loop_run_id"`
	LoopName       string           `json:"loop_name,omitempty"`
	Kind           execution.Kind   `json:"kind"`
	Generation     *int64           `json:"generation,omitempty"`
	NodeID         string           `json:"node_id,omitempty"`
	ItemIndex      *int64           `json:"item_index,omitempty"`
	Attempt        int64            `json:"attempt"`
	MaxAttempts    int64            `json:"max_attempts,omitempty"`
	Status         execution.Status `json:"status"`
	SessionID      string           `json:"session_id,omitempty"`
	WorktreeID     string           `json:"worktree_id,omitempty"`
	ClaimedBy      *actor.Identity  `json:"claimed_by,omitempty"`
	ClaimTokenHash string           `json:"claim_token_hash,omitempty"`
	LeaseUntil     *time.Time       `json:"lease_until,omitempty"`
	HeartbeatAt    *time.Time       `json:"heartbeat_at,omitempty"`
}

// ExecutionContextLimitsPayload reports bounded context budget limits for Loop executions.
type ExecutionContextLimitsPayload struct {
	MaxRuntimeSeconds int64 `json:"max_runtime_seconds"`
	SummaryMaxBytes   int   `json:"summary_max_bytes"`
	ContextMaxBytes   int   `json:"context_max_bytes"`
}

// ExecutionAttemptSummaryPayload summarizes one Loop execution attempt for agent context.
type ExecutionAttemptSummaryPayload struct {
	ID            string           `json:"id"`
	Kind          execution.Kind   `json:"kind"`
	Status        execution.Status `json:"status"`
	Attempt       int64            `json:"attempt"`
	RecoveryCount int64            `json:"recovery_count"`
	MaxAttempts   int64            `json:"max_attempts,omitempty"`
	SessionID     string           `json:"session_id,omitempty"`
	WorktreeID    string           `json:"worktree_id,omitempty"`
	QueuedAt      time.Time        `json:"queued_at"`
	StartedAt     *time.Time       `json:"started_at,omitempty"`
	EndedAt       *time.Time       `json:"ended_at,omitempty"`
	Error         string           `json:"error,omitempty"`
}

// AgentLoopExecutionContextPayload is the bounded active Loop execution section in `/agent/context`.
type AgentLoopExecutionContextPayload struct {
	Available     bool                             `json:"available"`
	ExecutionID   string                           `json:"execution_id,omitempty"`
	LoopRunID     string                           `json:"loop_run_id,omitempty"`
	LoopName      string                           `json:"loop_name,omitempty"`
	Kind          execution.Kind                   `json:"kind,omitempty"`
	Generation    *int64                           `json:"generation,omitempty"`
	NodeID        string                           `json:"node_id,omitempty"`
	ItemIndex     *int64                           `json:"item_index,omitempty"`
	Attempt       int64                            `json:"attempt,omitempty"`
	MaxAttempts   int64                            `json:"max_attempts,omitempty"`
	Status        execution.Status                 `json:"status,omitempty"`
	WorktreeID    string                           `json:"worktree_id,omitempty"`
	Lease         *ExecutionLeaseSummaryPayload    `json:"lease,omitzero"`
	PriorAttempts []ExecutionAttemptSummaryPayload `json:"prior_attempts,omitempty"`
	HandoffError  string                           `json:"handoff_error,omitempty"`
	Limits        *ExecutionContextLimitsPayload   `json:"limits,omitzero"`
}

// AgentContextSectionMetaPayload reports bounding/truncation metadata for context sections.
type AgentContextSectionMetaPayload struct {
	Limit     int  `json:"limit"`
	Returned  int  `json:"returned"`
	Truncated bool `json:"truncated"`
}

// AgentCapabilitySectionPayload is the bounded capability section in `/agent/context`.
type AgentCapabilitySectionPayload struct {
	Section      AgentContextSectionMetaPayload `json:"section"`
	Capabilities []AgentCapabilityPayload       `json:"capabilities"`
}

// AgentContextProvenancePayload describes when and how an agent context was assembled.
type AgentContextProvenancePayload struct {
	GeneratedAt time.Time `json:"generated_at"`
	Source      string    `json:"source"`
}

// AgentClockPayload tells the agent the user's time zone and local time. Other
// context timestamps stay UTC; agents convert them with this zone.
type AgentClockPayload struct {
	Timezone  string `json:"timezone"`
	UTCOffset string `json:"utc_offset"`
	Now       string `json:"now"`
}

// AgentMePayload is the compact caller state returned by `/agent/me`.
type AgentMePayload struct {
	Self                  AgentIdentityPayload           `json:"self"`
	Workspace             AgentWorkspacePayload          `json:"workspace"`
	Session               AgentSessionPayload            `json:"session"`
	Capabilities          []AgentCapabilityPayload       `json:"capabilities"`
	ActiveExecutionLeases []ExecutionLeaseSummaryPayload `json:"active_execution_leases"`
	Limits                AgentLimitsPayload             `json:"limits"`
}

// AgentContextPayload is the stable bounded situation payload returned by `/agent/context`.
type AgentContextPayload struct {
	Soul                  AgentSoulSectionPayload          `json:"soul"`
	Self                  AgentIdentityPayload             `json:"self"`
	Workspace             AgentWorkspacePayload            `json:"workspace"`
	Session               AgentSessionPayload              `json:"session"`
	LoopExecution         AgentLoopExecutionContextPayload `json:"loop_execution"`
	ActiveExecutionLeases []ExecutionLeaseSummaryPayload   `json:"active_execution_leases,omitempty"`
	Capabilities          AgentCapabilitySectionPayload    `json:"capabilities"`
	Limits                AgentLimitsPayload               `json:"limits"`
	Provenance            AgentContextProvenancePayload    `json:"provenance"`
	Clock                 *AgentClockPayload               `json:"clock,omitempty"`
}

// AgentSpawnRequest asks the daemon to create a narrowed child session.
type AgentSpawnRequest struct {
	AgentName        string                        `json:"agent_name"`
	Provider         string                        `json:"provider,omitempty"`
	Model            string                        `json:"model,omitempty"`
	ReasoningEffort  ReasoningEffort               `json:"reasoning_effort,omitempty"`
	Speed            Speed                         `json:"speed,omitempty"`
	ACPOptions       []AgentACPOptionSelection     `json:"acp_options,omitempty"`
	Name             string                        `json:"name,omitempty"`
	Workspace        string                        `json:"workspace,omitempty"`
	PromptOverlay    string                        `json:"prompt_overlay,omitempty"`
	SpawnRole        string                        `json:"spawn_role"`
	TTLSeconds       int64                         `json:"ttl_seconds"`
	AutoStopOnParent bool                          `json:"auto_stop_on_parent"`
	NotifyCreator    *bool                         `json:"notify_creator,omitzero"`
	Permissions      SpawnPermissionRequestPayload `json:"permissions"`
	// InheritPermissions starts from the caller's grant; permission lists that are
	// present replace only their own category.
	InheritPermissions bool `json:"inherit_permissions,omitempty"`
	// Toolsets selects caller-granted tools by toolset ID.
	Toolsets []string `json:"toolsets,omitempty"`
	// Worktree binds an existing ready worktree of the child workspace.
	Worktree string `json:"worktree,omitempty"`
	// NewWorktree creates and binds a managed worktree; exclusive with Worktree.
	NewWorktree *SpawnNewWorktreeRequest `json:"new_worktree,omitzero"`
	// Prompt is the child's first prompt, sent from the caller with notify_on_complete.
	Prompt         string `json:"prompt,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// SpawnNewWorktreeRequest names the managed worktree created for a spawned child.
type SpawnNewWorktreeRequest struct {
	Name    string `json:"name,omitempty"`
	BaseRef string `json:"base_ref,omitempty"`
	Branch  string `json:"branch,omitempty"`
}

// SpawnWorktreePayload identifies the worktree bound to a spawned child.
type SpawnWorktreePayload struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Branch  string `json:"branch"`
	Path    string `json:"path"`
	BaseSHA string `json:"base_sha,omitempty"`
	Created bool   `json:"created"`
}

// SpawnPromptPayload reports the admitted first prompt of a spawned child.
type SpawnPromptPayload struct {
	MessageID       string `json:"message_id"`
	Status          string `json:"status"`
	ReplyWatchID    string `json:"reply_watch_id,omitempty"`
	ReplyWatchState string `json:"reply_watch_state,omitempty"`
	// Error explains a first prompt that failed after the child was created; the child
	// stays live, so retry with session_prompt instead of spawning again.
	Error string `json:"error,omitempty"`
}

// AgentSpawnPayload is the safe spawn response projection.
type AgentSpawnPayload struct {
	Session     SessionPayload               `json:"session"`
	Lineage     SessionLineagePayload        `json:"lineage"`
	Permissions SpawnPermissionPolicyPayload `json:"permissions"`
	Worktree    *SpawnWorktreePayload        `json:"worktree,omitzero"`
	Prompt      *SpawnPromptPayload          `json:"prompt,omitzero"`
}
