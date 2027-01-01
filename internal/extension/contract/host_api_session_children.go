package contract

import apicontract "github.com/compozy/compozy/internal/api/contract"

type SessionsChildCreateParams struct {
	InvocationID string                                     `json:"invocation_id"`
	Agent        string                                     `json:"agent"`
	Name         string                                     `json:"name,omitempty"`
	Runtime      *apicontract.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	Worktree     *SessionChildWorktree                      `json:"worktree,omitempty"`
	// LandingWorktreeID selects the managed base for a new checkout or the shared checkout itself.
	LandingWorktreeID string `json:"landing_worktree_id,omitempty"`
	// WorktreeID binds the child to a checkout that this extension created. It excludes Worktree.
	WorktreeID    string                               `json:"worktree_id,omitempty"`
	Annotation    apicontract.SessionAnnotationPayload `json:"annotation"`
	GrantOwnTools bool                                 `json:"grant_own_tools,omitempty"`
}

type SessionChildWorktree struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Branch string `json:"branch"`
	Base   string `json:"base"`
}

type SessionsChildCreateResult struct {
	SessionID           string                    `json:"session_id"`
	Created             bool                      `json:"created"`
	ParentSessionID     string                    `json:"parent_session_id"`
	Worktree            *SessionChildWorktreeInfo `json:"worktree,omitempty"`
	UncommittedInCaller int                       `json:"uncommitted_in_caller"`
	Grant               string                    `json:"grant,omitempty"`
}

type SessionChildWorktreeInfo struct {
	ID         string `json:"id"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	BaseCommit string `json:"base_commit"`
}

type SessionsAnnotateParams struct {
	RequiredChildTools   []string                              `json:"required_child_tools,omitempty"`
	RequireChildEligible bool                                  `json:"require_child_eligible,omitempty"`
	InvocationID         string                                `json:"invocation_id"`
	WorkspaceID          string                                `json:"workspace_id,omitempty"`
	SessionID            string                                `json:"session_id,omitempty"`
	Annotation           *apicontract.SessionAnnotationPayload `json:"annotation,omitempty"`
	Clear                bool                                  `json:"clear,omitempty"`
	ExpectKey            *string                               `json:"expect_key"                       typescript:"nullable"`
}

type SessionsAnnotateResult struct {
	SessionID  string                                `json:"session_id"`
	Annotation *apicontract.SessionAnnotationPayload `json:"annotation" typescript:"nullable"`
}

type SessionAnnotationFilter struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key,omitempty"`
}

type SessionsAnnotatedListResult struct {
	Sessions   []AnnotatedSessionSummary `json:"sessions"`
	Complete   bool                      `json:"complete"`
	NextCursor string                    `json:"next_cursor,omitempty"`
}

type AnnotatedSessionSummary struct {
	InstanceTeam *apicontract.AgentInstanceTeam `json:"instance_team,omitempty"`
	SessionSummary
	Annotation         apicontract.SessionAnnotationPayload `json:"annotation"`
	Activity           string                               `json:"activity"`
	Archived           bool                                 `json:"archived"`
	Later              bool                                 `json:"later,omitempty"`
	Released           bool                                 `json:"released"`
	Pending            SessionAnnotationPending             `json:"pending"`
	CreatedByExtension bool                                 `json:"created_by_extension,omitempty"`
	ParentSessionID    string                               `json:"parent_session_id,omitempty"`
	WorktreeID         string                               `json:"worktree_id,omitempty"`
	// AttentionSeen excludes cleared live turn failures. They leave no persistent failure record.
	AttentionSeen         bool   `json:"attention_seen,omitempty"`
	AttentionAcknowledged bool   `json:"attention_acknowledged,omitempty"`
	LastProviderError     string `json:"last_provider_error,omitempty"`
}

type SessionAnnotationPending struct {
	Credentials int `json:"credentials,omitempty"`
	Questions   int `json:"questions"`
	Approvals   int `json:"approvals"`
}
