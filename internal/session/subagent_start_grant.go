package session

import (
	"context"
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

func newSubagentStartGrant(
	parent *Session,
	original *Info,
	resolved *store.SessionPermissionPolicy,
) *subagentStartGrant {
	ceiling := store.NormalizeSessionLineage(original.ID, original.Lineage).PermissionPolicy.Thaw()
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
	return parent.isPromptingLocked() &&
		(parent.currentTurnID == "" || parent.currentPromptCancelTurn != parent.currentTurnID) &&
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

// Register before any checkout mutation. Deletion holds the same parent lock
// while it either joins the owner or removes a reservation that has no owner.
func (s *subagentService) bindQueuedIsolation(start *subagentStart, cancel context.CancelFunc) bool {
	defer s.lock(start.row.ParentSessionID)()
	s.mu.Lock()
	defer s.mu.Unlock()
	flight := s.flights[start.row.ID]
	if flight == nil || flight.grant != start.opts.queuedGrant || flight.grant.revoked.Load() {
		return false
	}
	flight.cancelIsolation = cancel
	return true
}

// A pending request keeps its place until deletion commits. A worker that
// already owns the checkout must stop and finish compensation before deletion.
func (s *subagentService) interruptQueuedIsolation(id string) <-chan struct{} {
	s.mu.Lock()
	flight := s.flights[id]
	if flight == nil || flight.cancelIsolation == nil {
		s.mu.Unlock()
		return nil
	}
	flight.grant.revoked.Store(true)
	cancel := flight.cancelIsolation
	s.mu.Unlock()
	cancel()
	return flight.done
}

func (s *subagentService) cancelQueuedStart(id string) {
	if s.interruptQueuedIsolation(id) != nil {
		return
	}
	s.mu.Lock()
	delete(s.fallbacks, id)
	flight := s.flights[id]
	if flight == nil || flight.grant == nil {
		s.mu.Unlock()
		return
	}
	flight.grant.revoked.Store(true)
	s.mu.Unlock()
	s.starts.remove(id)
}
