package contract

type WorktreesGetParams struct {
	LandingInvocationID string `json:"landing_invocation_id,omitempty"`
	WorkspaceID         string `json:"workspace_id"`
	WorktreeID          string `json:"worktree_id"`
}

type WorktreesGetResult struct {
	ID             string `json:"id"`
	Path           string `json:"path"`
	Branch         string `json:"branch"`
	BaseCommit     string `json:"base_commit"`
	Ahead          int    `json:"ahead"`
	ChangedFiles   int    `json:"changed_files"`
	ExistsOnRemote bool   `json:"exists_on_remote"`
}

type WorktreeLandedIn struct {
	SessionID  string `json:"session_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
}

type WorktreesRemoveParams struct {
	WorkspaceID string            `json:"workspace_id"`
	WorktreeID  string            `json:"worktree_id"`
	LandedIn    *WorktreeLandedIn `json:"landed_in,omitempty"`
}

type WorktreesRemoveResult struct {
	Removed bool `json:"removed"`
}
