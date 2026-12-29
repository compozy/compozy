package contract

import (
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// SessionsResponse wraps the shared session list payload.
type SessionsResponse struct {
	Sessions []SessionPayload `json:"sessions"`
}

// SessionResponse wraps one shared session payload.
type SessionResponse struct {
	Session    SessionPayload         `json:"session"`
	ComputerID remoteproto.ComputerID `json:"computer_id,omitempty"`
}

// SessionAttachResponse wraps one explicit session attach lease.
type SessionAttachResponse struct {
	Session SessionPayload       `json:"session"`
	Attach  SessionAttachPayload `json:"attach"`
}

// SessionRecapResponse wraps one deterministic session recap.
type SessionRecapResponse struct {
	Recap RecapPayload `json:"recap"`
}

// SessionUsageResponse wraps the aggregated token-usage summary for one session.
type SessionUsageResponse struct {
	Usage SessionUsagePayload `json:"usage"`
}

// SessionEventsResponse wraps the shared session events payload.
type SessionEventsResponse struct {
	Events []SessionEventPayload `json:"events"`
}

// SessionHistoryResponse wraps the shared grouped turn history payload.
type SessionHistoryResponse struct {
	History []TurnHistoryPayload `json:"history"`
}

// SessionRepairResponse wraps the repair report for one session.
type SessionRepairResponse struct {
	Repair SessionRepairPayload `json:"repair"`
}

// SendPromptResultResponse wraps non-streaming busy-input prompt outcomes.
type SendPromptResultResponse struct {
	Prompt SendPromptResultPayload `json:"prompt"`
}

// SessionApprovalResponse wraps the approve-session success payload.
type SessionApprovalResponse struct {
	Outcome          string `json:"outcome"`
	InteractionID    string `json:"interaction_id,omitempty"`
	RequestID        string `json:"request_id"`
	Decision         string `json:"decision"`
	ResolvedDecision string `json:"resolved_decision,omitempty"`
	// ResolvedBy names the actor whose answer won, such as device:<id> or operator.
	ResolvedBy string     `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// AgentsResponse wraps the shared agent list payload.
type AgentsResponse struct {
	Agents []AgentPayload `json:"agents"`
}

// AgentResponse wraps one shared agent payload.
type AgentResponse struct {
	// WarningCodes pairs each warning with its code by index. An empty code keeps the original text.
	WarningCodes []string     `json:"warning_codes,omitempty"`
	Warnings     []string     `json:"warnings,omitempty"`
	Agent        AgentPayload `json:"agent"`
}

// AgentMeResponse wraps the resolved caller payload.
type AgentMeResponse struct {
	Me AgentMePayload `json:"me"`
}

// AgentContextResponse wraps the bounded caller situation payload.
type AgentContextResponse struct {
	Context AgentContextPayload `json:"context"`
}

// AgentSpawnResponse wraps a safe spawn result.
type AgentSpawnResponse struct {
	Spawn AgentSpawnPayload `json:"spawn"`
}

// JobsResponse wraps the shared automation job list payload.
type JobsResponse struct {
	Jobs []JobPayload             `json:"jobs"`
	Page CountedCursorPagePayload `json:"page"`
}

// JobResponse wraps one shared automation job payload.
type JobResponse struct {
	Job JobPayload `json:"job"`
}

// AutomationSuggestionsResponse wraps an exact-workspace suggestion list.
type AutomationSuggestionsResponse struct {
	Suggestions []AutomationSuggestionPayload `json:"suggestions"`
}

// AutomationSuggestionResponse wraps one resolved automation suggestion.
type AutomationSuggestionResponse struct {
	Suggestion AutomationSuggestionPayload `json:"suggestion"`
}

// AutomationSuggestionAcceptanceResponse wraps an accepted suggestion and its Job.
type AutomationSuggestionAcceptanceResponse struct {
	Suggestion AutomationSuggestionPayload `json:"suggestion"`
	Job        JobPayload                  `json:"job"`
}

// TriggersResponse wraps the shared automation trigger list payload.
type TriggersResponse struct {
	Triggers []TriggerPayload         `json:"triggers"`
	Page     CountedCursorPagePayload `json:"page"`
}

// TriggerResponse wraps one shared automation trigger payload.
type TriggerResponse struct {
	Trigger TriggerPayload `json:"trigger"`
}

// RunsResponse wraps the shared automation run list payload.
type RunsResponse struct {
	Page *CursorPagePayload `json:"page,omitempty"`
	Runs []RunPayload       `json:"runs"`
}

// RunResponse wraps one shared automation run payload.
type RunResponse struct {
	Run RunPayload `json:"run"`
}

// ObserveOverviewResponse wraps the shared home overview payload.
type ObserveOverviewResponse struct {
	Overview ObserveOverviewPayload `json:"overview"`
}

// WebhookDeliveryResponse wraps the shared webhook delivery result payload.
type WebhookDeliveryResponse struct {
	Result WebhookDeliveryPayload `json:"result"`
}

// HookCatalogResponse wraps the resolved hook catalog payload.
type HookCatalogResponse struct {
	Hooks []HookCatalogPayload `json:"hooks"`
}

// HookRunsResponse wraps the hook run history payload.
type HookRunsResponse struct {
	Runs []HookRunPayload `json:"runs"`
}

// HookEventsResponse wraps the hook taxonomy payload.
type HookEventsResponse struct {
	Events []HookEventPayload `json:"events"`
}

// LogsListResponse is one page of the runtime logs. A truncated page has more matching rows: read them
// with the same filters and before_seq = next_before_seq, or after_seq = next_after_seq for a page that
// used after_seq.
type LogsListResponse struct {
	Events        []LogEventPayload `json:"events"`
	Truncated     bool              `json:"truncated"`
	NextBeforeSeq int64             `json:"next_before_seq,omitzero"`
	NextAfterSeq  int64             `json:"next_after_seq,omitzero"`
}

// WorkspacesResponse wraps the shared workspace list payload.
type WorkspacesResponse struct {
	Workspaces []WorkspacePayload `json:"workspaces"`
}

// WorkspaceResponse wraps one shared workspace payload.
type WorkspaceResponse struct {
	Workspace WorkspacePayload `json:"workspace"`
}

// SkillsResponse wraps the shared skill list payload.
type SkillsResponse struct {
	Skills []SkillPayload `json:"skills"`
}

// SkillResponse wraps one shared skill payload.
type SkillResponse struct {
	Skill SkillPayload `json:"skill"`
}

// SkillShadowsResponse wraps the resolver shadow evidence for one skill name.
type SkillShadowsResponse struct {
	Name    string                    `json:"name"`
	Winner  SkillShadowEntryPayload   `json:"winner"`
	Shadows []SkillShadowEntryPayload `json:"shadows"`
}

// ExtensionsResponse wraps the extension list payload.
type ExtensionsResponse struct {
	Extensions []ExtensionPayload `json:"extensions"`
}

// ExtensionEnableError reports an activation failure after a successful install.
type ExtensionEnableError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// ExtensionResponse wraps one extension payload.
type ExtensionResponse struct {
	Extension ExtensionPayload `json:"extension"`
}

// InstallExtensionResponse includes the outcome of the optional enable step.
type InstallExtensionResponse struct {
	EnableError *ExtensionEnableError `json:"enable_error,omitzero"`
	Extension   ExtensionPayload      `json:"extension"`
	// DependenciesInstalled lists the dependencies a consented install added or enabled. Experimental.
	DependenciesInstalled []string `json:"dependencies_installed,omitempty"`
}

// ExtensionLogsResponse wraps a bounded snapshot of redacted extension logs.
type ExtensionLogsResponse struct {
	Logs        []ExtensionLogPayload `json:"logs"`
	StreamEpoch string                `json:"stream_epoch"`
}

// ExtensionCommandsResponse wraps the storage-free contributed-command projection.
type ExtensionCommandsResponse struct {
	Commands []ExtensionCommandPayload      `json:"commands"`
	Groups   []ExtensionCommandGroupPayload `json:"groups"`
}

// ExtensionProvenanceResponse wraps one installed extension provenance record.
type ExtensionProvenanceResponse struct {
	Provenance ExtensionProvenancePayload `json:"provenance"`
}

// ExtensionUpdateResponse wraps one marketplace extension update result.
type ExtensionUpdateResponse struct {
	Update ManagedExtensionUpdatePayload `json:"update"`
}

// ExtensionUpdateBatchResponse wraps per-item extension update outcomes.
type ExtensionUpdateBatchResponse struct {
	Updates []ManagedExtensionUpdatePayload `json:"updates"`
}

// ExtensionRemoveResponse wraps one removed extension result.
type ExtensionRemoveResponse struct {
	Extension ManagedExtensionRemovePayload `json:"extension"`
}

// ManagedExtensionUpdatePayload describes one daemon-owned extension update.
type ManagedExtensionUpdatePayload struct {
	Name           string           `json:"name"`
	Slug           string           `json:"slug"`
	Registry       string           `json:"registry"`
	CurrentVersion string           `json:"current_version,omitempty"`
	LatestVersion  string           `json:"latest_version,omitempty"`
	Path           string           `json:"path"`
	Status         string           `json:"status"`
	Warnings       []DiagnosticItem `json:"warnings,omitempty"`
	Error          *DiagnosticItem  `json:"error,omitzero"`
}

// ManagedExtensionRemovePayload describes one daemon-owned extension removal. Permanent and
// TombstonedAt are additive: a non-permanent removal reports false and an empty timestamp.
type ManagedExtensionRemovePayload struct {
	Name           string           `json:"name"`
	Path           string           `json:"path"`
	DataPath       string           `json:"data_path,omitempty"`
	QuarantinePath string           `json:"quarantine_path,omitempty"`
	Status         string           `json:"status"`
	Warnings       []DiagnosticItem `json:"warnings,omitempty"`
	Permanent      bool             `json:"permanent"`
	TombstonedAt   string           `json:"tombstoned_at"`
}

// ExtensionRestorePayload describes one built-in extension restored at its bundled version.
type ExtensionRestorePayload struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Source  string `json:"source"`
	Version string `json:"version"`
	Enabled bool   `json:"enabled"`
	Path    string `json:"path"`
}

// ExtensionRemovedBuiltinPayload describes one built-in extension that is permanently removed and can be restored.
type ExtensionRemovedBuiltinPayload struct {
	Name      string `json:"name"`
	RemovedAt string `json:"removed_at"`
	RemovedBy string `json:"removed_by"`
}

// ExtensionRemovedBuiltinsResponse wraps the permanently removed built-in listing. An empty listing is `[]`.
type ExtensionRemovedBuiltinsResponse struct {
	Removed []ExtensionRemovedBuiltinPayload `json:"removed"`
}

// ResourcesResponse wraps the shared desired-state resource list payload.
type ResourcesResponse struct {
	Records []ResourceRecordPayload `json:"records"`
}

// ResourceResponse wraps one desired-state resource payload.
type ResourceResponse struct {
	Record ResourceRecordPayload `json:"record"`
}
