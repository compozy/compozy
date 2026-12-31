package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type managerSubagentRuntime struct{ m *Manager }

var _ subagentRuntime = managerSubagentRuntime{}

func (r managerSubagentRuntime) Snapshot(ctx context.Context, id string) (subagentSnapshot, error) {
	info, err := r.m.StoredStatus(ctx, id)
	if err != nil {
		return subagentSnapshot{}, err
	}
	snap := subagentSnapshot{Info: info}
	r.m.lifecycleMu.Lock()
	snap.Delivering = r.m.worktreeDeliveryFences[info.WorkspaceID+"\x00"+info.WorktreeID]
	r.m.lifecycleMu.Unlock()
	if child, ok := r.m.Get(id); ok {
		snap.Active = info.Liveness != nil && info.Liveness.Activity != nil && info.Liveness.Activity.TurnID != ""
		snap.TurnID = child.CurrentTurnID()
		if proc := child.processHandle(); proc != nil {
			steerCap := proc.steerCapability()
			_, supports := r.m.driver.(AgentSteerer)
			snap.CanSteer = supports &&
				(steerCap == compozyconfig.SteerCapabilityExtension ||
					steerCap == compozyconfig.SteerCapabilityConcurrentPrompt)
		}
	}
	if r.m.inputQueue != nil {
		pending, err := r.m.inputQueue.List(ctx, id)
		if err != nil {
			return subagentSnapshot{}, err
		}
		for i := range pending {
			if quotaEntryAtAttemptLimit(&pending[i]) {
				continue // Only a person can run this message, so the delegate does not wait for it.
			}
			snap.Queued++
			snap.Held = snap.Held || pending[i].Held
			if pending[i].Mode == store.SessionInputQueueModeSteer {
				snap.UserSteer = true
			}
		}
	}
	wait, waiting, err := r.m.QuotaWaitForSession(ctx, id)
	snap.quotaWaitErr = err
	if err == nil && waiting && wait.IsActiveWait() {
		snap.WaitingForQuota = true
		snap.QuotaWaitUntil = cloneTimePtr(wait.Until)
	}
	return snap, nil
}
func (r managerSubagentRuntime) Spawn(ctx context.Context, opts *SpawnOpts) (string, error) {
	child, err := r.m.Spawn(ctx, opts)
	if child == nil {
		return "", err
	}
	return child.ID, err
}
func (r managerSubagentRuntime) Admit(
	ctx context.Context,
	row *store.SessionSubagent,
	text string,
	resume bool,
) error {
	if row.ChildSessionID == nil {
		return errors.New("session: subagent child is missing")
	}
	// Explicit queue mode does not resume retained sessions. Recovery owns the
	// missing first admission, including children accepted before runtime binding.
	if _, active := r.m.Get(*row.ChildSessionID); !active {
		if !resume {
			return ErrSessionNotActive
		}
		if _, err := r.m.Resume(ctx, *row.ChildSessionID); err != nil {
			return err
		}
	}
	parent, err := r.m.StoredStatus(ctx, row.ParentSessionID)
	if err != nil {
		return err
	}
	human := false
	if reader, ok := r.m.promptAdmissionStore.(interface {
		HumanSessionTurn(context.Context, string, string) (bool, error)
	}); ok {
		human, err = reader.HumanSessionTurn(ctx, row.ParentSessionID, row.ParentTurnID)
		if err != nil {
			return err
		}
	}
	origin := &acp.PromptOriginMeta{
		Kind:        acp.PromptOriginKindSession,
		SessionID:   row.ParentSessionID,
		WorkspaceID: parent.WorkspaceID,
		ProfileID:   parent.ProfileID,
		AgentName:   parent.AgentName,
		TitleAtSend: parent.Name,
		Hop:         1,
	}
	result, err := r.m.SendPrompt(
		ctx,
		*row.ChildSessionID,
		SendPromptOpts{
			Message:          text,
			MessageID:        row.ID,
			IdempotencyKey:   row.ID,
			Mode:             BusyInputModeQueue,
			Origin:           origin,
			humanSpawnOrigin: human,
			Caller:           PromptCaller{Kind: LinkProvenanceAgent, ID: row.ParentSessionID},
		},
	)
	if err != nil {
		return err
	}
	if result.Events != nil {
		r.m.startTrackedPromptTask(func() {
			for range result.Events {
				continue
			}
		})
	}
	return nil
}

func (r managerSubagentRuntime) HasAdmission(ctx context.Context, row *store.SessionSubagent) (bool, error) {
	if row.ChildSessionID == nil {
		return false, nil
	}
	if r.m.inputQueue != nil {
		inputs, err := r.m.inputQueue.List(ctx, *row.ChildSessionID)
		if err != nil {
			return false, err
		}
		for i := range inputs {
			if inputs[i].IdempotencyKey == row.ID {
				return true, nil
			}
		}
	}
	turn, err := r.m.persistedMessageTurn(ctx, *row.ChildSessionID, row.ID)
	return turn != "", err
}

// ReleaseCompleted waits for the exact turn that produced the durable result.
func (r managerSubagentRuntime) ReleaseCompleted(ctx context.Context, id, turn string, generation int64) error {
	if r.m.supervision.IdleReleaseAfter <= 0 || turn == "" {
		return nil
	}
	target, ok := r.m.Get(id)
	if !ok {
		return nil
	}
	target.mu.RLock()
	sameTurn := target.canResumeAfterLocked(turn) && target.RuntimeGeneration == generation
	done := target.currentPromptDone
	guard := idleReleaseGuard{progress: target.supervisionProgressAt, turn: turn, generation: generation}
	target.mu.RUnlock()
	if !sameTurn {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	if done != nil {
		select {
		case <-ctx.Done():
			return fmt.Errorf("session: wait for child %q to complete turn %q before release: %w", id, turn, ctx.Err())
		case <-done:
		}
	}
	target.mu.RLock()
	eligible := target.idleRuntimeReleasableLocked() && target.lastReleasedTurnID == turn
	target.mu.RUnlock()
	if !eligible {
		return nil
	}
	queue, err := r.m.InputQueueSummary(ctx, id)
	if err != nil || queue.PendingInputs != 0 {
		return err
	}
	state := r.m.workSignals.Inspect(ctx, id, r.m.now())
	if supervisionNeedsAttention(state) || runtimeWorkPending(state.WorkSignals, true) {
		return nil
	}
	return r.m.releaseGuardedRuntime(ctx, target, guard)
}

func (r managerSubagentRuntime) Stop(ctx context.Context, id string) error { return r.m.Stop(ctx, id) }

// DeleteSession removes the child session's runtime state and persisted history.
// Deleting a session that is already gone is the outcome the caller wants.
func (r managerSubagentRuntime) DeleteSession(ctx context.Context, id string) error {
	err := r.m.Delete(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	return err
}

func (r managerSubagentRuntime) TerminationBudget() time.Duration {
	return TerminationBudget(r.m.stopConfig)
}
func (r managerSubagentRuntime) NativeTurnEvents(
	ctx context.Context, parentID, turnID string, types []string, afterSequence int64, limit int,
) ([]store.SessionEvent, error) {
	events, err := r.m.Events(ctx, parentID, store.EventQuery{
		Types: types, TurnID: turnID, Limit: limit, Forward: true, AfterSequence: afterSequence,
	})
	slices.SortFunc(events, func(a, b store.SessionEvent) int { return cmp.Compare(a.Sequence, b.Sequence) })
	return events, err
}
func (r managerSubagentRuntime) Result(ctx context.Context, id string) (subagentTurnResult, error) {
	query := store.EventQuery{
		Limit:              200,
		ToolBoundariesOnly: true,
		Types: []string{
			acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry, acp.EventTypeAgentMessage,
			acp.EventTypeToolCall, acp.EventTypeToolResult, acp.EventTypeDone, acp.EventTypeError,
		},
	}
	var turn string
	var events []store.SessionEvent
	for {
		page, err := r.m.Events(ctx, id, query)
		if err != nil {
			return subagentTurnResult{}, err
		}
		finished := len(page) < query.Limit
		for _, event := range slices.Backward(page) {
			if event.TurnID == "" {
				continue
			}
			decoded, err := transcript.UnmarshalAgentEvent(event.Content)
			if err != nil {
				return subagentTurnResult{}, err
			}
			if decoded.ParentToolCallID() != "" {
				continue
			}
			events = append(events, event)
			// Stop receipts can own newer turn IDs than the last prompt. Select
			// the admitted prompt, never a lifecycle-only turn or an older answer.
			if event.Type == acp.EventTypeUserMessage || event.Type == acp.EventTypeSyntheticReentry {
				turn = event.TurnID
				finished = true
				break
			}
		}
		if finished {
			break
		}
		query.BeforeSequence = page[0].Sequence
	}
	// A quota replay answers the admitted prompt in a later turn.
	turn, err := r.m.latestReplayTurn(ctx, id, turn, newestTerminalTurnID(events))
	if err != nil {
		return subagentTurnResult{}, err
	}
	// Only reply boundaries can split a result. Background updates can occur between any two chunks.
	events = slices.DeleteFunc(events, func(event store.SessionEvent) bool {
		if event.TurnID != turn {
			return true
		}
		switch event.Type {
		case acp.EventTypeAgentMessage, acp.EventTypeToolCall, acp.EventTypeToolResult,
			acp.EventTypeDone, acp.EventTypeError:
			return false
		default:
			return true
		}
	})
	result := subagentTurnResult{TurnID: turn}
	completed, err := subagentTurnCompleted(events)
	result.Completed = completed
	if err != nil {
		return subagentTurnResult{}, err
	}
	result.Error = subagentTurnError(events)
	messages, err := transcript.AssembleContext(ctx, events)
	if err != nil {
		return subagentTurnResult{}, err
	}
	for _, message := range slices.Backward(messages) {
		if message.Role == transcript.RoleAssistant && strings.TrimSpace(message.Content) != "" {
			result.Text = message.Content
			break
		}
	}
	return r.withAttemptLimit(ctx, id, result)
}

// newestTerminalTurnID returns the turn of the first terminal event in events, which start with the newest.
func newestTerminalTurnID(events []store.SessionEvent) string {
	for i := range events {
		if events[i].Type == acp.EventTypeDone || events[i].Type == acp.EventTypeError {
			return events[i].TurnID
		}
	}
	return ""
}

// subagentTurnError returns the error that ended the settling turn. A provider failure can leave the
// session itself alive, and the subagent failed with that error (UT-021).
func subagentTurnError(events []store.SessionEvent) string {
	for _, event := range events {
		if event.Type != acp.EventTypeError {
			continue
		}
		if decoded, err := transcript.UnmarshalAgentEvent(event.Content); err == nil {
			return firstTrimmedNonEmpty(decoded.Error, decoded.Text, "turn failed")
		}
		return ""
	}
	return ""
}

func subagentTurnCompleted(events []store.SessionEvent) (bool, error) {
	for _, event := range events {
		if event.Type != acp.EventTypeDone {
			continue
		}
		decoded, err := transcript.UnmarshalAgentEvent(event.Content)
		if err != nil {
			return false, err
		}
		return decoded.PromptStopReason != acp.PromptStopReasonCancelled &&
			decoded.StopReason != string(acp.PromptStopReasonCancelled) &&
			decoded.StopReason != string(store.StopShutdown), nil
	}
	return false, nil
}

func (r managerSubagentRuntime) QueueWake(
	ctx context.Context,
	wake store.SessionSubagentWake,
	rows []store.SessionSubagent,
) (string, error) {
	parent, err := r.m.StoredStatus(ctx, wake.ParentSessionID)
	if err != nil {
		return "", err
	}
	if !subagentParentAcceptsWake(parent) {
		return "", ErrSessionNotActive
	}
	if r.m.inputQueue == nil {
		return "", errors.New("session: subagent wakes require the durable input queue")
	}
	generation, err := r.m.currentInputGeneration(ctx, parent.ID)
	if err != nil {
		return "", err
	}
	id, err := store.NewID("inq")
	if err != nil {
		return "", err
	}
	turn, err := r.m.newPromptTurnID()
	if err != nil {
		return "", err
	}
	metadata, err := json.Marshal(subagentWakeMeta(rows))
	if err != nil {
		return "", err
	}
	entry, _, err := r.m.inputQueueStore.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
		ID:                id,
		SessionID:         parent.ID,
		OwnerKind:         store.SessionInputOwnerSynthetic,
		MessageID:         wake.WakeMessageID,
		Priority:          1,
		TurnID:            turn,
		Mode:              store.SessionInputQueueModeQueue,
		Delivery:          store.SessionInputDeliveryAfterTurn,
		Text:              subagentWakeText(rows),
		SessionGeneration: generation,
		QueueCap:          r.m.busyInput.QueueCap,
		SyntheticPrompt: &store.SessionInputSyntheticPrompt{
			RunID:    wake.WakeMessageID,
			Delivery: store.SessionInputDeliveryAfterTurn,
			Metadata: metadata,
		},
		Now: r.m.now(),
	})
	if err != nil {
		return "", err
	}
	// The caller records the wake's queue identity before a tracked dispatch can call back.
	r.m.startTrackedPromptTask(func() { r.m.startNextQueuedInputPrompt(parent.ID) })
	return entry.ID, nil
}
func (r managerSubagentRuntime) CancelWake(ctx context.Context, wake store.SessionSubagentWake) error {
	if wake.InputEntryID == "" {
		return nil
	}
	_, err := r.m.inputQueue.Cancel(ctx, wake.ParentSessionID, wake.InputEntryID)
	if errors.Is(err, store.ErrSessionInputQueueEntryNotQueued) {
		return nil
	}
	return err
}
func (r managerSubagentRuntime) Steer(ctx context.Context, parent, turn, id, text string) (acp.SteerResult, error) {
	child, ok := r.m.Get(parent)
	if !ok {
		return acp.SteerResult{}, ErrSessionNotFound
	}
	driver, ok := r.m.driver.(AgentSteerer)
	if !ok {
		return acp.SteerResult{Attempt: acp.SteerAttemptUnsupported}, nil
	}
	if child.CurrentTurnID() != turn {
		return acp.SteerResult{}, acp.ErrSteerTurnMismatch
	}
	steerCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	result, err := driver.Steer(steerCtx, child.processHandle(), turn, text, nil)
	if err == nil &&
		(result.Attempt == acp.SteerAttemptInjected || result.Attempt == acp.SteerAttemptPendingInjection) {
		r.m.emitTranscriptMarker(
			ctx,
			child,
			turn,
			transcript.MarkerPromptSteered,
			text,
			map[string]any{"message_id": id, "kind": subagentWakeKind},
		)
	}
	return result, err
}
func (r managerSubagentRuntime) PublishParent(ctx context.Context, parent string) {
	info, err := r.m.StoredStatus(ctx, parent)
	if err != nil {
		r.m.logger.WarnContext(ctx, "subagent.catalog_publish", "parent_session_id", parent, "error", err)
		return
	}
	r.m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, info))
}
func (r managerSubagentRuntime) SettleParent(ctx context.Context, parent string) error {
	if err := r.m.settleSessionAttention(ctx, parent, r.m.now().UTC()); err != nil {
		return err
	}
	r.PublishParent(ctx, parent)
	return nil
}

func (r managerSubagentRuntime) WakeInput(
	ctx context.Context, wake store.SessionSubagentWake,
) (store.SessionInputQueueEntry, error) {
	if wake.InputEntryID == "" {
		return store.SessionInputQueueEntry{}, nil
	}
	entry, err := r.m.inputQueue.Get(ctx, wake.ParentSessionID, wake.InputEntryID)
	if errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		return store.SessionInputQueueEntry{}, nil
	}
	return entry, err
}

func (r managerSubagentRuntime) WakeTurnCompleted(ctx context.Context, parent, turn string) (bool, error) {
	if turn == "" {
		return false, nil
	}
	events, err := r.m.Events(ctx, parent, store.EventQuery{
		TurnID: turn, Type: acp.EventTypeDone, TopLevelOnly: true, Limit: 1,
	})
	if err != nil {
		return false, err
	}
	return subagentTurnCompleted(events)
}

func (r managerSubagentRuntime) ResumeChild(ctx context.Context, row *store.SessionSubagent) error {
	resumed, err := r.m.ResumeInterruptedSession(ctx, *row.ChildSessionID)
	if err == nil && !resumed {
		return ErrRestartContinuationSkipped
	}
	return err
}

func (r managerSubagentRuntime) EffectiveMCPAuthority(
	ctx context.Context,
	id string,
) (store.SessionPermissionPolicy, error) {
	return r.m.EffectiveMCPAuthority(ctx, id)
}
