package contract

import "time"

// MobileSessionOptionsResponse lists the new-session choices a phone can pick.
type MobileSessionOptionsResponse struct {
	Workspaces []MobileWorkspaceOption `json:"workspaces"`
	Agents     []MobileAgentOption     `json:"agents"`
}

// MobileWorkspaceOption is one registered workspace in the phone picker.
type MobileWorkspaceOption struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// MobileAgentOption is one agent in the phone picker, with the runtime a new session of it starts on.
type MobileAgentOption struct {
	Name            string          `json:"name"`
	DisplayName     string          `json:"display_name"`
	Appearance      map[string]any  `json:"appearance,omitempty"`
	Provider        string          `json:"provider,omitempty"`
	Model           string          `json:"model,omitempty"`
	ReasoningEffort ReasoningEffort `json:"reasoning_effort,omitempty"`
	Default         bool            `json:"default"`
}

// MobileRuntimeOptionsResponse lists the runtimes a phone can select for a session.
type MobileRuntimeOptionsResponse struct {
	Providers []MobileRuntimeProviderOption `json:"providers"`
}

// MobileRuntimeProviderOption is one provider that is ready on the computer. Models is empty when the
// provider manages its own model.
type MobileRuntimeProviderOption struct {
	ID          string                     `json:"id"`
	DisplayName string                     `json:"display_name"`
	Models      []MobileRuntimeModelOption `json:"models"`
}

// MobileRuntimeModelOption is one model with the reasoning efforts and the speeds that it takes.
type MobileRuntimeModelOption struct {
	ID                     string            `json:"id"`
	DisplayName            string            `json:"display_name"`
	ReasoningEfforts       []ReasoningEffort `json:"reasoning_efforts"`
	DefaultReasoningEffort ReasoningEffort   `json:"default_reasoning_effort,omitempty"`
	Speeds                 []Speed           `json:"speeds"`
}

// SessionInteractionOutcomeResponse reports the stored outcome of one interaction.
// Status is pending, orphaned, resolved, timed_out, or canceled.
type SessionInteractionOutcomeResponse struct {
	RequestID  string                     `json:"request_id"`
	Kind       string                     `json:"kind"`
	Status     string                     `json:"status"`
	Request    *PendingInteractionPayload `json:"request,omitempty"`
	Decision   string                     `json:"decision,omitempty"`
	Answer     string                     `json:"answer,omitempty"`
	ResolvedBy string                     `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time                 `json:"resolved_at,omitempty"`
}
