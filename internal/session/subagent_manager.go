package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"sync"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) prepareSubagentSessionDelete(ctx context.Context, child string) (func(bool), error) {
	service, ok := m.subagentService().(*subagentService)
	if !ok || service.childSettlementSuppressed(child) {
		return func(bool) {}, nil
	}
	row, err := service.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return func(bool) {}, nil
	}
	if err != nil {
		return nil, err
	}
	observed := service.observeSettledWorktree(ctx, &row)
	return func(deleted bool) {
		if !deleted {
			return
		}
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		m.logSubagentError("child_session_deleted", child, []string{observed.ID},
			service.onChildSessionDeleted(settleCtx, observed))
	}, nil
}

func (s *subagentService) onChildSessionDeleted(ctx context.Context, before *store.SessionSubagent) error {
	unlock := s.lock(before.ParentSessionID)
	stored, err := s.store.GetSubagent(ctx, before.WorkspaceID, before.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		unlock()
		return nil
	}
	row := &stored
	if err == nil && store.IsSubagentStatusTerminal(row.Status) {
		facts, factsErr := s.persistTerminalWorktreeFacts(ctx, before, row)
		if errors.Is(factsErr, store.ErrSubagentNotFound) {
			unlock()
			return nil
		}
		if factsErr == nil {
			row = facts
		} else {
			err = factsErr
		}
	}
	// Normal child finalization stores a result, including an empty one. Only
	// deletion can interrupt this formerly live row without reading its transcript.
	wasLive := !store.IsSubagentStatusTerminal(before.Status)
	terminalized := wasLive && row.Status == store.SubagentStatusInterrupted && row.Result == nil
	if err == nil && terminalized {
		s.publishTerminal(ctx, row)
	} else if err == nil {
		s.publish(ctx, row)
	}
	// A completed wait result with delivery=none already reached its caller.
	// Pending delivery from a concurrent finalizer may have been held by roster deletion.
	if err == nil && (row.Delivery == store.SubagentDeliveryPending ||
		(terminalized && row.Delivery == store.SubagentDeliveryNone)) {
		err = s.planDelivery(ctx, row)
	}
	if err == nil {
		err = s.settleParent(ctx, before.ParentSessionID)
	}
	unlock()
	if err != nil {
		return err
	}
	return s.OnChildSettled(ctx, before.ParentSessionID)
}

const defaultSubagentFailureLogBytes = 2048

func (m *Manager) logSubagentError(operation, sessionID string, subagentIDs []string, err error) {
	if err == nil {
		return
	}
	limit := m.subagentFailureLogBytes
	if limit <= 0 {
		limit = defaultSubagentFailureLogBytes
	}
	attrs := []slog.Attr{
		slog.String("error", diagnostics.RedactAndBound(err.Error(), limit)),
		slog.String("operation", operation),
		slog.String("session_id", sessionID),
	}
	switch len(subagentIDs) {
	case 0:
	case 1:
		attrs = append(attrs, slog.String("subagent_id", subagentIDs[0]))
	default:
		attrs = append(attrs, slog.Any("subagent_ids", subagentIDs))
	}
	m.logger.LogAttrs(context.Background(), slog.LevelError, "session: subagent transition failed", attrs...)
}

func (m *Manager) publishSubagentLifecycleEdge(ctx context.Context, before, after *Info) {
	service := m.subagentService()
	if service == nil {
		return
	}
	// Terminal transcript queries wait for recorder finalization; stopping and stopped
	// edges are delivered by finalizeStoppedOwned after releasing its finalization receipt.
	if BadgeForInfo(before) != BadgeForInfo(after) &&
		after.State != StateStopped && after.State != StateStopping &&
		after.Lineage != nil && after.Lineage.SpawnRole == store.SubagentSpawnRole {
		m.logSubagentError("child_settled", after.ID, nil, service.OnChildSettled(ctx, after.ID))
	}
	if before != nil && before.Liveness != nil && before.Liveness.Activity != nil &&
		before.Liveness.Activity.TurnID != "" &&
		(after.Liveness == nil || after.Liveness.Activity == nil || after.Liveness.Activity.TurnID == "") {
		m.logSubagentError("parent_turn_settled", after.ID, nil,
			service.OnParentTurnSettled(ctx, after.ID, before.Liveness.Activity.TurnID))
	}
}

// Resume calls OnParentResumed, so the delivery task must run outside the parent lock.
func (m *Manager) dispatchSubagentWake(parent *Info) {
	if parent.State == StateStopped && parent.StopReason == store.StopShutdown {
		if m.daemonShuttingDown() || m.restartBoot.paused || m.restartBoot.stopped(parent.UpdatedAt) {
			return
		}
		// Delegated recovery runs before the boot pool publishes checkout exclusions.
		// Leave the queued wake for that pool until its filter is available.
		filter := m.actRestartFilter.Load()
		if filter == nil {
			return
		}
		ctx, cancel := context.WithTimeout(filter.WithContext(m.fallbackLifecycleContext()), m.restartInputHoldLimit())
		defer cancel()
		if RestartResumeBlocked(ctx, parent.ID) || m.restartAncestorBlocked(ctx, parent.Lineage) ||
			m.checkNewWorkAdmission(ctx) != nil {
			return
		}
		if err := m.ResumeIdleSessionAfterRestart(ctx, parent.ID); err != nil && !errors.Is(err, ErrPromptInProgress) {
			m.logger.WarnContext(ctx, "session: cannot resume parent for subagent wake",
				"parent_session_id", parent.ID, "error", err)
		}
	}
	m.startNextQueuedInputPrompt(parent.ID)
}

// dispatchResumedInputs runs after a resume publishes its completed start, so a wake
// parked during that start joins the queue before the kick.
func (m *Manager) dispatchResumedInputs(ctx context.Context, id string) {
	if service := m.subagentService(); service != nil {
		m.logSubagentError("parent_resumed", id, nil, service.OnParentResumed(ctx, id))
	}
	m.startNextQueuedInputPromptWithContext(ctx, id)
}

func (m *Manager) publishSubagentActivity(ctx context.Context, child *Session, event acp.AgentEvent) {
	if event.Type != acp.EventTypeToolCall && event.Type != acp.EventTypeThought {
		return
	}
	info := child.Info()
	if info.Lineage == nil || info.Lineage.SpawnRole != store.SubagentSpawnRole {
		return
	}
	if service := m.subagentService(); service != nil {
		progress := event.Title
		if progress == "" {
			progress = event.Text
		}
		service.OnChildActivity(ctx, child.ID, progress)
	}
}
func (m *Manager) publishSubagentWakeCanceled(ctx context.Context, entry *store.SessionInputQueueEntry) {
	if entry.SyntheticPrompt == nil {
		return
	}
	var meta acp.PromptSyntheticMeta
	if err := json.Unmarshal(entry.SyntheticPrompt.Metadata, &meta); err != nil {
		m.logSubagentError("decode_wake_metadata", entry.SessionID, nil, err)
		return
	}
	if meta.Kind == subagentWakeKind {
		if service := m.subagentService(); service != nil {
			m.logSubagentError("wake_canceled", entry.SessionID, meta.SubagentIDs,
				service.OnWakeCanceled(ctx, entry.SessionID, entry.MessageID))
		}
	}
}

// drainSubagentInputEvents also reports a turn that the provider refused for a limit before any work.
func (m *Manager) drainSubagentInputEvents(events <-chan acp.AgentEvent) (canceled, failed, limited bool) {
	var progress promptRecoveryState
	for event := range events {
		progress.observeDelivered(event.Type)
		if event.Type == acp.EventTypeError {
			failed = true
			_, limited = providerLimitReset(event)
		}
		if event.PromptStopReason == acp.PromptStopReasonCancelled {
			canceled = true
		}
	}
	return canceled, failed && !canceled, limited && !canceled && !progress.workObserved
}

type subagentDispatchLockKey struct{}
type subagentDispatchLock struct {
	service *subagentService
	parent  string
}

func (m *Manager) lockSubagentInputDispatch(
	ctx context.Context,
	entry *store.SessionInputQueueEntry,
) (context.Context, func()) {
	service, ok := m.subagentService().(*subagentService)
	if !ok || entry.SyntheticPrompt == nil {
		return ctx, func() {}
	}
	var meta acp.PromptSyntheticMeta
	if json.Unmarshal(entry.SyntheticPrompt.Metadata, &meta) != nil || meta.Kind != subagentWakeKind {
		return ctx, func() {}
	}
	unlock := sync.OnceFunc(service.lock(entry.SessionID))
	return context.WithValue(
		ctx,
		subagentDispatchLockKey{},
		subagentDispatchLock{service: service, parent: entry.SessionID},
	), unlock
}
func (s *subagentService) lockWakeDispatch(ctx context.Context, parent string) func() {
	held, ok := ctx.Value(subagentDispatchLockKey{}).(subagentDispatchLock)
	if ok && held.service == s && held.parent == parent {
		return func() {}
	}
	return s.lock(parent)
}
