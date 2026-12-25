package hooks

import "strings"

type WorktreeContext struct {
	ProfileID     string `json:"profile_id,omitempty"`
	WorktreeID    string `json:"worktree_id"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceRoot string `json:"workspace_root,omitempty"`
	Name          string `json:"name"`
	Branch        string `json:"branch"`
	Path          string `json:"path"`
	Origin        string `json:"origin"`
	RunID         string `json:"run_id,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (c WorktreeContext) HookProfileID() string { return strings.TrimSpace(c.ProfileID) }

type WorktreeRisk struct {
	ChangedFiles    int  `json:"changed_files"`
	Insertions      int  `json:"insertions"`
	Deletions       int  `json:"deletions"`
	UnpushedCommits int  `json:"unpushed_commits"`
	ExistsOnRemote  bool `json:"exists_on_remote"`
}

type WorktreePreCreatePayload struct {
	PayloadBase
	WorktreeContext
	Denied     bool   `json:"denied,omitempty"`
	DenyReason string `json:"deny_reason,omitempty"`
}

type WorktreePreRemovePayload struct {
	PayloadBase
	Worktree WorktreeContext `json:"worktree"`
	Force    bool            `json:"force"`
	Risk     WorktreeRisk    `json:"risk"`
	// Discovered is true when Git lists the checkout but CompozyOS has no record of it. The profile of the
	// worktree is then the one that requested the removal.
	Discovered bool   `json:"discovered,omitempty"`
	Denied     bool   `json:"denied,omitempty"`
	DenyReason string `json:"deny_reason,omitempty"`
}

// HookProfileID returns the owner of the worktree used to isolate profile-scoped declarations.
func (p WorktreePreRemovePayload) HookProfileID() string { return p.Worktree.HookProfileID() }

type WorktreeObservationPayload struct {
	PayloadBase
	WorktreeContext
}

type WorktreeControlPatch struct {
	ControlPatch
}

type WorktreeObservationPatch struct{}
