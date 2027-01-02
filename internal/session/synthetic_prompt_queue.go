package session

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
)

// syntheticPromptWaitMaxInterval also bounds how late a canceled or injected wake closes its stream,
// except while the wake waits for a provider reset.
const syntheticPromptWaitMaxInterval = 250 * time.Millisecond

func (m *Manager) enqueueDurableSyntheticPrompt(
	ctx context.Context,
	session *Session,
	req promptRequest,
	opts SyntheticPromptOpts,
) (store.SessionInputQueueEntry, error) {
	generation, err := m.currentInputGeneration(ctx, session.ID)
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	metadata, err := json.Marshal(req.meta.Synthetic)
	if err != nil {
		return store.SessionInputQueueEntry{}, fmt.Errorf("session: encode synthetic input: %w", err)
	}
	return m.inputQueue.EnqueueSynthetic(ctx, inputqueue.InputRequest{
		MessageID: opts.MessageID, Priority: opts.Priority, Runtime: storeRuntimeSelection(req.runtime),
		SessionID: session.ID, Text: req.message, TargetTurnID: session.CurrentTurnID(), Generation: generation,
		Coalesce: opts.Coalesce,
	}, req.turnID, &store.SessionInputSyntheticPrompt{
		RunID: req.runID, Metadata: metadata, Delivery: string(req.delivery), CoalesceKey: opts.CoalesceKey,
	}, req.meta.Synthetic.TaskRunID)
}

// This observer owns only delivery completion. Durable rows and the common pump
// own admission and execution, including when this caller or daemon disappears.
// A promoted wake completes its admission stream after confirmed injection into the live turn.
func (m *Manager) waitSyntheticPromptPersistence(session *Session, admitted *store.SessionInputQueueEntry) bool {
	ctx := m.fallbackLifecycleContext()
	// A wake can wait for minutes behind a long turn, so the reads slow down to four each second. They
	// slow down more while the provider refuses the session until its reset time.
	interval := promptDeliveryCatchUpInterval
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		entry, err := m.inputQueue.Get(ctx, session.ID, admitted.ID)
		if err != nil {
			m.sessionLogger(session).
				WarnContext(ctx, "session: observe synthetic input failed", "entry_id", admitted.ID, "error", err)
			return false
		}
		switch entry.Status {
		case store.SessionInputQueueStatusFailed, store.SessionInputQueueStatusCanceled:
			return false
		case store.SessionInputQueueStatusSent:
			if entry.SteerDelivery == store.SteerDeliveryPendingInjection {
				break
			}
			if entry.SteerDelivery == store.SteerDeliveryInjected && entry.TurnID != admitted.TurnID {
				return true
			}
			if session.CurrentTurnID() != admitted.TurnID {
				return false
			}
		}
		if session.currentState() != StateActive {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			interval = min(2*interval, m.wakeReadInterval(session))
			timer.Reset(interval)
		}
	}
}

// syntheticPromptMeta decodes a row's wake metadata. A row carrying several wakes names their count and a
// neutral reason, so the transcript does not attribute every outcome to the first monitor or child.
func syntheticPromptMeta(prompt *store.SessionInputSyntheticPrompt) (*acp.PromptSyntheticMeta, error) {
	var meta *acp.PromptSyntheticMeta
	if err := json.Unmarshal(prompt.Metadata, &meta); err != nil {
		return nil, err
	}
	wakes := prompt.CoalescedWakes()
	switch {
	case wakes <= 1 || meta == nil:
	case prompt.CoalesceKey == SpawnWakeCoalesceKey:
		meta.Kind, meta.Reason = acp.PromptSyntheticKindSessionChild, "children_coalesced"
		meta.Summary = fmt.Sprintf("%d child sessions", wakes)
		meta.ChildSessionID, meta.ChildAgentName, meta.Badge = "", "", ""
	default:
		meta.Summary, meta.Reason = fmt.Sprintf("%d monitors", wakes), "monitor_coalesced"
	}
	return meta, nil
}

// pendingCoalescedWakes counts the merged wakes that a queue reader sees. A row with one child result still
// reads as an ordinary wake of that child.
func pendingCoalescedWakes(prompt *store.SessionInputSyntheticPrompt) int {
	wakes := prompt.CoalescedWakes()
	if wakes == 1 && prompt.CoalesceKey == SpawnWakeCoalesceKey {
		return 0
	}
	return wakes
}

func queuedSyntheticKind(prompt *store.SessionInputSyntheticPrompt) string {
	if prompt == nil {
		return ""
	}
	meta, err := syntheticPromptMeta(prompt)
	if err != nil {
		return ""
	}
	return meta.InputKind()
}
