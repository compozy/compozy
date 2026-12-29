package session

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/compozy/compozy/internal/store"
)

type subagentSubscription struct {
	channel chan SubagentUpdate
	pending map[string]SubagentUpdate
	signal  chan struct{}
	done    chan struct{}
}

func (s *subagentService) SubscribeSubagentUpdates(
	ctx context.Context,
	parent string,
) (<-chan SubagentUpdate, func(), error) {
	return s.subscribeSubagentUpdates(ctx, parent, false)
}

// SubscribeSubagentRosterUpdates includes the current child fields for the session stream.
func (s *subagentService) SubscribeSubagentRosterUpdates(
	ctx context.Context,
	parent string,
) (<-chan SubagentUpdate, func(), error) {
	return s.subscribeSubagentUpdates(ctx, parent, true)
}

func (s *subagentService) subscribeSubagentUpdates(
	ctx context.Context,
	parent string,
	enrichRoster bool,
) (<-chan SubagentUpdate, func(), error) {
	sub := &subagentSubscription{
		channel: make(chan SubagentUpdate),
		pending: make(map[string]SubagentUpdate),
		signal:  make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
	s.mu.Lock()
	if s.subscribers[parent] == nil {
		s.subscribers[parent] = make(map[*subagentSubscription]struct{})
	}
	s.subscribers[parent][sub] = struct{}{}
	s.mu.Unlock()
	cancel := sync.OnceFunc(func() {
		s.mu.Lock()
		delete(s.subscribers[parent], sub)
		if len(s.subscribers[parent]) == 0 {
			delete(s.subscribers, parent)
		}
		close(sub.done)
		s.mu.Unlock()
	})
	s.launch(func() {
		defer close(sub.channel)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.ctx.Done():
				return
			case <-sub.done:
				return
			case <-sub.signal:
			}
			for {
				s.mu.Lock()
				var update SubagentUpdate
				found := false
				for id := range sub.pending {
					update = sub.pending[id]
					delete(sub.pending, id)
					found = true
					break
				}
				s.mu.Unlock()
				if !found {
					break
				}
				if enrichRoster {
					if err := s.enrichSubagentUpdate(ctx, &update); err != nil {
						s.logError(ctx, "enrich_roster_update", err)
						// Reconnect reads a fresh roster snapshot before it sends any updates.
						return
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-s.ctx.Done():
					return
				case <-sub.done:
					return
				case sub.channel <- update:
				}
			}
		}
	})
	return sub.channel, cancel, nil
}

func (s *subagentService) enrichSubagentUpdate(ctx context.Context, update *SubagentUpdate) error {
	if update.Removed {
		return nil
	}
	row := &update.Subagent.SessionSubagent
	if row.Origin == store.SubagentOriginDelegated && row.Status == store.SubagentStatusFailed {
		// A terminal update can arrive after the operator marks its failure as seen.
		current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
		if errors.Is(err, store.ErrSubagentNotFound) {
			update.Removed = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("session: reload failed delegation for roster update: %w", err)
		}
		update.Subagent = presentSubagent(&current)
	}
	fields, err := s.readSubagentChildFields(ctx, &update.Subagent.SessionSubagent)
	if err != nil {
		return fmt.Errorf("session: read child fields for roster update: %w", err)
	}
	update.Subagent.SubagentChildFields = fields
	return nil
}

// SubagentSubscriberCount reports the active update subscribers watching parent.
func (s *subagentService) SubagentSubscriberCount(parent string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subscribers[parent])
}

func (s *subagentService) publish(_ context.Context, row *store.SessionSubagent) {
	s.publishUpdate(row.ParentSessionID, row.ID, &SubagentUpdate{
		ParentSessionID: row.ParentSessionID,
		Subagent:        presentSubagent(row),
	})
}

// publishRemoved tells roster subscribers to drop a deleted row. The update is
// coalesced by subagent id like a row change, so a removal supersedes a pending
// update of the same row.
func (s *subagentService) publishRemoved(parent, id string) {
	s.publishUpdate(parent, id, &SubagentUpdate{
		ParentSessionID: parent,
		Subagent:        Subagent{SessionSubagent: store.SessionSubagent{ID: id, ParentSessionID: parent}},
		Removed:         true,
	})
}

func (s *subagentService) publishUpdate(parent, id string, update *SubagentUpdate) {
	s.mu.Lock()
	for sub := range s.subscribers[parent] {
		sub.pending[id] = *update
		select {
		case sub.signal <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
}

func (s *subagentService) publishTerminal(ctx context.Context, row *store.SessionSubagent) {
	s.publish(ctx, row)
	s.runtime.PublishParent(ctx, row.ParentSessionID)
	s.dispatchSettledHook(row)
}

func (s *subagentService) dispatchSettledHook(row *store.SessionSubagent) {
	if s.settled != nil {
		// The hook pool owns execution timeouts; dispatch return must not cancel queued
		// hooks, so the row is copied out before the goroutine outlives this call.
		settled := *row
		s.launch(func() {
			s.logError(s.ctx, "settled_hook", s.settled.DispatchSubagentSettled(s.ctx, &settled))
		})
	}
}

// deferSettledHookForFacts holds the once-only settled hook of a canceled isolated subagent until its
// final worktree facts are persisted (persistTerminalWorktreeFacts). It defers only while the child is still
// live: the cancel's stop then settles it and the settle edge observes the facts outside the parent lock.
func (s *subagentService) deferSettledHookForFacts(ctx context.Context, row *store.SessionSubagent) bool {
	if s.worktrees == nil || row.Isolation != SubagentIsolationWorktree || row.ChildSessionID == nil ||
		row.WorktreeState().ID == "" || row.WorktreeState().Facts.PRStatus != "" {
		return false
	}
	snap, err := s.runtime.Snapshot(ctx, *row.ChildSessionID)
	if err != nil || snap.Info == nil || snap.Info.State == StateStopped {
		return false
	}
	s.awaitingFacts.Store(row.ID, struct{}{})
	return true
}
