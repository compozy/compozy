package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// Delete permanently removes a delegated subagent together with its child
// session, whose transcript and history go away exactly as they do for a
// session deletion. Provider-native rows describe a tool call inside the
// parent's turn: they follow that turn and cannot be removed here.
//
// The child and its roster row share the catalog transaction. Suppress child
// settlement during deletion so the parent does not receive an obsolete result.
func (s *subagentService) Delete(
	ctx context.Context,
	actor SubagentActor,
	workspaceID, id string,
	opts SubagentDeleteOptions,
) (err error) {
	workspace, callerSession, err := s.deleteActorScope(ctx, actor, workspaceID)
	if err != nil {
		return err
	}
	row, err := s.store.GetSubagent(ctx, workspace, id)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return ErrSubagentNotFound
	}
	if err != nil {
		return fmt.Errorf("subagent delete: read %q: %w", id, err)
	}
	if callerSession != "" && row.ParentSessionID != callerSession {
		return ErrSubagentNotFound
	}
	if row.Origin == store.SubagentOriginProviderNative {
		return ErrSubagentNotDeletable
	}
	finishDelivery := s.prepareDeletingDelivery(ctx, &row)
	defer func() { finishDelivery(err != nil) }()
	wakeErr, settleErr, err := s.removeSubagent(ctx, &row, opts)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	s.publishRemoved(row.ParentSessionID, id)
	s.runtime.PublishParent(ctx, row.ParentSessionID)
	// A completion message already composed for this row must not announce a result
	// that can no longer be read; the parent's own settlement runs on the new roster.
	s.logError(ctx, "delete_wake_rewrite", wakeErr)
	s.logError(ctx, "delete_parent_settle", settleErr)
	s.logError(ctx, "delete_parent_propagate", s.OnChildSettled(ctx, row.ParentSessionID))
	return nil
}

type subagentChildDelete struct {
	SubagentDeleteOptions
	workspace string
	id        string
	child     string
}

func (r managerSubagentRuntime) DeleteLinkedChild(ctx context.Context, target subagentChildDelete) (bool, error) {
	linkedStore, ok := r.m.sessionCatalog.(interface {
		DeleteSessionWithSubagent(context.Context, string, string, string) error
	})
	if !ok {
		return false, ErrSessionArchiveUnavailable
	}
	deleteOne := func(ctx context.Context, id string) error {
		opts := sessionDeleteOptions{beforeDelete: target.BeforeDelete}
		if id == target.child {
			opts.deleteCatalog = func(ctx context.Context, child string) error {
				return linkedStore.DeleteSessionWithSubagent(ctx, child, target.workspace, target.id)
			}
		}
		return r.m.deleteSession(ctx, id, opts)
	}
	var err error
	if target.WithChildren {
		_, err = r.m.deleteWithChildren(ctx, target.workspace, target.child, deleteOne)
	} else {
		err = deleteOne(ctx, target.child)
	}
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		// A tree member or a cleanup callback can report a missing session too.
		_, rootErr := r.m.durableSessionInfoForLifecycleTransition(ctx, target.child)
		if errors.Is(rootErr, ErrSessionNotFound) {
			return false, nil
		}
	}
	if target.ContinueCleanup != nil && errors.Is(err, ErrDeleteStopAccepted) {
		r.continueChildDeleteCleanup(ctx, target, err)
	}
	return err == nil, err
}

func (r managerSubagentRuntime) continueChildDeleteCleanup(ctx context.Context, target subagentChildDelete, err error) {
	target.ContinueCleanup(target.child, err)
	if !target.WithChildren {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	descendants, readErr := r.m.Descendants(ctx, target.workspace, target.child)
	if readErr != nil {
		r.m.logSubagentError("read_child_delete_descendants", target.child, []string{target.id}, readErr)
	}
	for _, member := range descendants {
		target.ContinueCleanup(member.ID, err)
	}
}

func (s *subagentService) removeSubagent(
	ctx context.Context, row *store.SessionSubagent, opts SubagentDeleteOptions,
) (error, error, error) {
	target := subagentChildDelete{SubagentDeleteOptions: opts, workspace: row.WorkspaceID, id: row.ID}
	var removed bool
	var err error
	if row.ChildSessionID != nil && row.Isolation != SubagentIsolationWorktree {
		target.child = *row.ChildSessionID
		removed, err = s.deleteChildSession(ctx, target)
		if err != nil {
			return nil, nil, err
		}
	}
	// A caller disconnect cannot interrupt completion after child history goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.stopBudget()+defaultLifecycleTimeout)
	defer cancel()
	for {
		unlock := s.lock(row.ParentSessionID)
		if !removed {
			current, err := s.rereadForDelete(ctx, row)
			if err != nil {
				unlock()
				return nil, nil, err
			}
			if current.Isolation == SubagentIsolationWorktree {
				// The worker needs the parent lock to settle after rollback. Keep
				// its durable ownership record until it has finished that work.
				if done := s.interruptQueuedIsolation(current.ID); done != nil {
					unlock()
					select {
					case <-done:
						continue
					case <-ctx.Done():
						return nil, nil, fmt.Errorf("subagent delete: wait for checkout %q: %w", current.ID, ctx.Err())
					}
				}
				if current.WorktreeState().Cleanup == subagentCheckoutCleanupPending {
					unlock()
					return nil, nil, fmt.Errorf("subagent delete: checkout cleanup is pending for %q", current.ID)
				}
			}
			// A delegation can link its child between the first read and this lock.
			if current.ChildSessionID != nil && *current.ChildSessionID != target.child {
				target.child = *current.ChildSessionID
				unlock()
				removed, err = s.deleteChildSession(ctx, target)
				if err != nil {
					return nil, nil, err
				}
				continue
			}
			err = s.store.DeleteSubagent(ctx, target.workspace, target.id)
			if err != nil {
				unlock()
				return nil, nil, fmt.Errorf("subagent delete: remove row %q: %w", target.id, err)
			}
		}
		if row.FilesJSON != "" || row.RemoteJSON != "" {
			s.clearSubagentArtifacts(ctx, row.ID)
		}
		s.cancelQueuedStart(row.ID)
		wakeErr := s.rewriteDeletedWake(ctx, row.ParentSessionID)
		settleErr := s.settleParent(ctx, row.ParentSessionID)
		unlock()
		return wakeErr, settleErr, nil
	}
}

// A concurrent delete can release the idempotency key before we acquire the parent lock.
func (s *subagentService) rereadForDelete(
	ctx context.Context,
	row *store.SessionSubagent,
) (store.SessionSubagent, error) {
	current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return store.SessionSubagent{}, ErrSubagentNotFound
	}
	if err != nil {
		return store.SessionSubagent{}, fmt.Errorf("subagent delete: reread %q: %w", row.ID, err)
	}
	if !current.CreatedAt.Equal(row.CreatedAt) || current.RequestFingerprint != row.RequestFingerprint {
		return store.SessionSubagent{}, ErrSubagentNotFound
	}
	return current, nil
}

// deleteActorScope resolves who owns the deletion: an operator acts on the
// requested workspace; an agent session may only remove work delegated by itself.
func (s *subagentService) deleteActorScope(
	ctx context.Context,
	actor SubagentActor,
	workspaceID string,
) (string, string, error) {
	switch actor.Kind {
	case SubagentActorOperator:
		return workspaceID, "", nil
	case string(PromptCancelAgent):
		if actor.Caller == nil || actor.Caller.WorkspaceID != workspaceID {
			return "", "", ErrSubagentNotFound
		}
		if err := s.callerSession(ctx, *actor.Caller); err != nil {
			return "", "", err
		}
		return workspaceID, actor.Caller.SessionID, nil
	default:
		return "", "", ErrSubagentNotFound
	}
}

// rewriteDeletedWake drops the deleted row from any queued completion message and
// cancels a batch that no longer carries another result.
func (s *subagentService) rewriteDeletedWake(ctx context.Context, parent string) error {
	wakes, err := s.parentWakes(ctx, parent)
	if err != nil {
		return err
	}
	for _, wake := range wakes {
		if wake.InputEntryID == "" {
			continue
		}
		_, rows, err := s.store.GetWake(ctx, wake.WakeMessageID)
		if err != nil {
			return err
		}
		if err := s.rewriteWake(ctx, wake, rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			if _, err := s.settleWakeRows(ctx, wake.WakeMessageID, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// deleteChildSession removes one child session while suppressing the settlement
// callback its deletion triggers. The parent lock is deliberately not held here:
// OnChildSettled acquires it, so holding it across the session delete would
// deadlock. A session that is already gone counts as deleted.
func (s *subagentService) deleteChildSession(ctx context.Context, target subagentChildDelete) (bool, error) {
	release := s.suppressChildSettlement(target.child)
	removed, err := s.runtime.DeleteLinkedChild(ctx, target)
	release()
	if err != nil {
		// The manager may have stopped the child before failing to stage or commit its
		// history. Replay the settlement the suppression skipped so the retained row
		// does not keep its parent waiting for a stopped child.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		s.logError(ctx, "delete_child_reconcile", s.OnChildSettled(cleanup, target.child))
		return false, fmt.Errorf("subagent delete: remove child session %q: %w", target.child, err)
	}
	return removed, nil
}

// suppressChildSettlement keeps settlement suppressed until every overlapping
// deletion returns, not merely the first one.
func (s *subagentService) suppressChildSettlement(child string) func() {
	s.deletingChildrenMu.Lock()
	if s.deletingChildren == nil {
		s.deletingChildren = make(map[string]int)
	}
	s.deletingChildren[child]++
	s.deletingChildrenMu.Unlock()
	return func() {
		s.deletingChildrenMu.Lock()
		if count := s.deletingChildren[child]; count <= 1 {
			delete(s.deletingChildren, child)
		} else {
			s.deletingChildren[child] = count - 1
		}
		s.deletingChildrenMu.Unlock()
	}
}

// childSettlementSuppressed reports a child whose delete owns its settlement.
func (s *subagentService) childSettlementSuppressed(child string) bool {
	s.deletingChildrenMu.Lock()
	defer s.deletingChildrenMu.Unlock()
	_, suppressed := s.deletingChildren[child]
	return suppressed
}

// suppressDeletingDelivery keeps a retained terminal row from waking its parent
// between child-history deletion and roster removal. Counts cover overlapping deletes.
func (s *subagentService) suppressDeletingDelivery(id string) func() {
	s.deletingChildrenMu.Lock()
	if s.deletingDeliveries == nil {
		s.deletingDeliveries = make(map[string]int)
	}
	s.deletingDeliveries[id]++
	s.deletingChildrenMu.Unlock()
	return func() {
		s.deletingChildrenMu.Lock()
		if s.deletingDeliveries[id] <= 1 {
			delete(s.deletingDeliveries, id)
		} else {
			s.deletingDeliveries[id]--
		}
		s.deletingChildrenMu.Unlock()
	}
}

func (s *subagentService) deletingDelivery(id string) bool {
	s.deletingChildrenMu.Lock()
	defer s.deletingChildrenMu.Unlock()
	return s.deletingDeliveries[id] > 0
}

// prepareDeletingDelivery serializes the delivery guard with wake claims. A failed
// removal reconciles its retained row through the same owner as session deletion.
func (s *subagentService) prepareDeletingDelivery(ctx context.Context, row *store.SessionSubagent) func(bool) {
	unlock := s.lock(row.ParentSessionID)
	release := s.suppressDeletingDelivery(row.ID)
	unlock()
	return func(failed bool) {
		if failed {
			factsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
			current, err := s.store.GetSubagent(factsCtx, row.WorkspaceID, row.ID)
			if err == nil && current.CreatedAt.Equal(row.CreatedAt) &&
				current.WorktreeState().ID == row.WorktreeState().ID {
				// Keep delivery suppressed while observing the retained checkout. Preserve
				// the captured row's identity and live status for deletion reconciliation.
				// The observed checkout replaces the captured row's worktree, so the
				// stored row keeps its own pre-observation facts for the write guard.
				stored := current
				observed := s.observeSettledWorktree(factsCtx, &current)
				row.Worktree = observed.Worktree
				unlockFacts := s.lock(row.ParentSessionID)
				_, err = s.persistTerminalWorktreeFacts(factsCtx, row, &stored)
				unlockFacts()
			}
			if !errors.Is(err, store.ErrSubagentNotFound) {
				s.logError(factsCtx, "delete_worktree_facts", err)
			}
			cancel()
		}
		unlock := s.lock(row.ParentSessionID)
		release()
		unlock()
		if failed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
			defer cancel()
			s.logError(cleanup, "delete_delivery_reconcile", s.onChildSessionDeleted(cleanup, row))
		}
	}
}
