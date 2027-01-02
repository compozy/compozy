package store

import "time"

// SessionRestartCheckpoint binds recovery to the policy and route accepted at dispatch.
type SessionRestartCheckpoint struct {
	InterruptedAt      time.Time                `json:"interrupted_at,omitzero"`
	TurnID             string                   `json:"turn_id"`
	Runtime            *SessionRuntimeSelection `json:"runtime,omitzero"`
	MaxAttempts        int                      `json:"max_attempts,omitzero"`
	Window             time.Duration            `json:"window,omitzero,format:nano"`
	RuntimeRevision    int64                    `json:"runtime_revision,omitempty"`
	Delivery           string                   `json:"delivery,omitempty"`
	PolicyDigest       string                   `json:"policy_digest,omitempty"`
	Route              *SessionAcceptedRoute    `json:"route,omitzero"`
	Permissions        string                   `json:"permissions,omitempty"`
	WorktreeID         string                   `json:"worktree_id,omitempty"`
	CWD                string                   `json:"cwd,omitempty"`
	Reason             string                   `json:"reason,omitempty"`
	NoticeDeliveredFor string                   `json:"notice_delivered_for,omitempty"`
}

// CloneSessionRestartCheckpoint isolates a persisted recovery snapshot from later routing changes.
func CloneSessionRestartCheckpoint(checkpoint *SessionRestartCheckpoint) *SessionRestartCheckpoint {
	if checkpoint == nil {
		return nil
	}
	cloned := *checkpoint
	cloned.Route = CloneSessionAcceptedRoute(checkpoint.Route)
	cloned.Runtime = CloneSessionRuntimeSelection(checkpoint.Runtime)
	return &cloned
}
