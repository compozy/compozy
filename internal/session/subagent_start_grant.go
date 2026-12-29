package session

import (
	"sync/atomic"

	"github.com/compozy/compozy/internal/store"
)

// A queued start can survive normal turn completion only within the same authorized runtime.
type subagentStartGrant struct {
	parent                       *Session
	generation                   int64
	workspace, profile, worktree string
	ceiling                      store.SessionPermissionPolicy
	revoked                      atomic.Bool
}

func newSubagentStartGrant(parent *Session, original *Info, resolved *store.SessionPermissionPolicy) *subagentStartGrant {
	ceiling := store.NormalizeSessionLineage(original.ID, original.Lineage).PermissionPolicy
	if resolved != nil {
		ceiling = *resolved
	}
	return &subagentStartGrant{
		parent: parent, generation: original.RuntimeGeneration, workspace: original.WorkspaceID,
		profile: original.ProfileID, worktree: original.WorktreeID,
		ceiling: store.NormalizeSessionPermissionPolicy(ceiling),
	}
}

func (parent *Session) permitsSubagentStart(opts *SpawnOpts) bool {
	parent.mu.RLock()
	defer parent.mu.RUnlock()
	if grant := opts.queuedGrant; grant != nil {
		return parent == grant.parent && !grant.revoked.Load() && parent.State == StateActive &&
			parent.RuntimeGeneration == grant.generation && parent.ProfileID == grant.profile &&
			parent.WorkspaceID == grant.workspace && parent.WorktreeID == grant.worktree &&
			opts.ParentTurnID != "" && parent.currentPromptCancelTurn != opts.ParentTurnID
	}
	return parent.isPromptingLocked() && (parent.currentTurnID == "" || parent.currentPromptCancelTurn != parent.currentTurnID) &&
		(opts.ParentTurnID == "" || parent.currentTurnID == opts.ParentTurnID)
}

func (opts *SpawnOpts) validateSpawnAuthority(parent, child store.SessionPermissionPolicy) error {
	if err := ValidatePermissionSubset(parent, child); err != nil {
		return err
	}
	if grant := opts.queuedGrant; grant != nil {
		if !grant.parent.permitsSubagentStart(opts) {
			return ErrSubagentParentNotActive
		}
		return ValidatePermissionSubset(grant.ceiling, child)
	}
	return nil
}

func (s *subagentService) hasQueuedStart(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	flight := s.flights[id]
	return flight != nil && flight.grant != nil
}

func (s *subagentService) cancelQueuedStart(id string) {
	s.mu.Lock()
	if flight := s.flights[id]; flight != nil && flight.grant != nil {
		flight.grant.revoked.Store(true)
	}
	s.mu.Unlock()
	s.starts.remove(id)
}
