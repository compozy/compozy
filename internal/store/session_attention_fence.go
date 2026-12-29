package store

import "errors"

// ErrSessionAttentionChanged rejects a dismissal whose observed occurrence was replaced.
var ErrSessionAttentionChanged = errors.New("store: session attention changed")

// AttentionTarget captures the ownership and occurrence of a batch member.
type AttentionTarget struct {
	ID, WorkspaceID, ProfileID         string
	AttentionRevision, BlockerRevision int64
	SupervisionCutoff                  uint64
}

// SessionAttentionFence identifies the failure, turn and blocker revisions the caller saw.
type SessionAttentionFence struct {
	Owner                   *AttentionTarget
	DelegationFailureUnseen bool
	BlockerRevision         int64
	AcknowledgeBlockers     bool
	FailureIdentity         string
	AttentionRevision       int64
	EndedEarlyTurnID        string
}

// Fence returns the occurrence fence of this attention projection.
func (a SessionAttention) Fence() SessionAttentionFence {
	return SessionAttentionFence{
		BlockerRevision:         a.BlockerRevision,
		FailureIdentity:         a.FailureIdentity,
		AttentionRevision:       a.AttentionRevision,
		EndedEarlyTurnID:        a.EndedEarlyTurnID,
		DelegationFailureUnseen: a.DelegationFailureUnseen,
	}
}
