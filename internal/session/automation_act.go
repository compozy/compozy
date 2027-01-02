package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	receiptDone   = "done"
	receiptDue    = "due"
	receiptQueued = "queued"
)

type automationActStore interface {
	AutomationActInput(context.Context, string) (store.SessionInputQueueEntry, error)
	ActRunForRestart(context.Context, string, string, string) (string, error)
	EnqueueAutomationActInput(
		context.Context, string, string, *store.SessionInputQueueEntry, store.SessionInputQueueInsert,
	) (store.SessionInputQueueEntry, error)
}

func (m *Manager) SetAutomationActAdmission(admit func(context.Context, string, string) error) {
	m.automationActAdmission.Store(&admit)
}

func (m *Manager) admitAutomationAct(ctx context.Context, req *promptRequest) error {
	meta := req.meta.Synthetic
	if meta == nil || meta.Kind != acp.PromptSyntheticKindAutomationAct {
		return nil
	}
	admit := m.automationActAdmission.Load()
	if admit == nil || *admit == nil || meta.WakeEventID == "" || req.messageID != "job:"+meta.WakeEventID ||
		req.turnSource != TurnSourceSynthetic || req.queueEntryID == "" || req.humanIngress {
		return errors.New("session: Act turn requires a queued run and an admission check")
	}
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok {
		return errors.New("session: Act receipt store is unavailable")
	}
	owner, err := repo.AutomationActInput(ctx, meta.WakeEventID)
	// The run can settle while an archived destination still has a queued input.
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return errors.Join(ErrActDeferred, err)
	}
	if owner.ID != req.queueEntryID || owner.TurnID != req.turnID || owner.SessionID != req.target ||
		owner.Status != store.SessionInputQueueStatusDispatching {
		return errors.New("session: Act turn no longer owns the queue entry")
	}
	return (*admit)(ctx, req.target, meta.WakeEventID)
}

func (m *Manager) EnqueueAutomationAct(
	ctx context.Context, sessionID, runID, message string,
) (store.SessionInputQueueEntry, error) {
	return m.enqueueAutomationAct(ctx, sessionID, runID, message, "")
}

func (m *Manager) enqueueAutomationAct(
	ctx context.Context, sessionID, runID, message, interruptedTurn string,
) (store.SessionInputQueueEntry, error) {
	var empty store.SessionInputQueueEntry
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok || m.inputQueue == nil || strings.TrimSpace(runID) == "" {
		return empty, errors.New("session: Act requires a run and a durable input queue")
	}
	opts := SyntheticPromptOpts{
		MessageID: "job:" + runID, Message: message,
		Metadata: acp.PromptSyntheticMeta{
			Kind: acp.PromptSyntheticKindAutomationAct, Reason: "scheduled_job", WakeEventID: runID,
		},
	}
	if interruptedTurn != "" {
		opts.TurnID = "turn-" + restartEventID(interruptedTurn, "continue")
		opts.Metadata.Reason = daemonRestartedReason
	}
	req, err := m.parseSyntheticPromptRequest(ctx, sessionID, opts)
	if err != nil {
		return empty, err
	}
	ctx, release, err := m.guardMove(ctx, req.target, moveMonitorWake)
	if err != nil {
		return empty, err
	}
	defer release()
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return empty, err
	}
	previous, err := repo.AutomationActInput(ctx, runID)
	if err != nil {
		return empty, err
	}
	if interruptedTurn != "" && previous.TurnID == opts.TurnID {
		return previous, nil
	}
	if interruptedTurn == "" {
		state, err := m.syntheticReceiptState(ctx, &previous)
		if err != nil {
			return empty, err
		}
		if state == receiptDone {
			return previous, nil
		}
	}
	insert, err := m.prepareReceiptInput(req, opts.MessageID)
	if err != nil {
		return empty, err
	}
	entry, err := repo.EnqueueAutomationActInput(ctx, runID, interruptedTurn, &previous, insert)
	if err != nil {
		return empty, err
	}
	if entry.Status == store.SessionInputQueueStatusQueued {
		m.startNextQueuedInputPromptWithContext(ctx, entry.SessionID)
	}
	return entry, nil
}

func (m *Manager) prepareReceiptInput(req promptRequest, messageID string) (store.SessionInputQueueInsert, error) {
	insert, err := m.inputQueue.PrepareQueue(inputqueue.InputRequest{
		SessionID: req.target, MessageID: messageID, Text: req.message, Runtime: storeRuntimeSelection(req.runtime),
	})
	if err != nil {
		return insert, err
	}
	metadata, err := json.Marshal(req.meta.Synthetic)
	if err != nil {
		return insert, err
	}
	insert.TurnID = req.turnID
	insert.OwnerKind = store.SessionInputOwnerSynthetic
	insert.SyntheticPrompt = &store.SessionInputSyntheticPrompt{RunID: req.runID, Metadata: metadata}
	return insert, nil
}

func (m *Manager) AutomationActReceipt(ctx context.Context, sessionID, runID string) (string, string, error) {
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok {
		return "", "", errors.New("session: Act receipt store is unavailable")
	}
	// A queued receipt alone cannot prove that its session still exists after restart.
	if _, active := m.Get(sessionID); !active && sessionID != "" {
		if _, err := m.readMetaWithContext(ctx, sessionID); err != nil {
			return "", "", err
		}
	}
	entry, err := repo.AutomationActInput(ctx, runID)
	if err != nil {
		return "", "", err
	}
	state, err := m.syntheticReceiptState(ctx, &entry)
	if err != nil {
		return "", "", err
	}
	if sessionID != "" && entry.Status == store.SessionInputQueueStatusQueued && entry.SessionID != sessionID {
		return receiptDue, entry.TurnID, nil
	}
	if state == receiptDone {
		interrupted, err := m.restartEventExists(ctx, entry.SessionID, entry.TurnID, restartInterruptedEvent)
		if err != nil {
			return "", "", err
		}
		if interrupted {
			state, err = m.interruptedActState(ctx, entry.SessionID, entry.TurnID)
			return state, entry.TurnID, err
		}
	}
	return state, entry.TurnID, nil
}

func (m *Manager) syntheticReceiptState(ctx context.Context, entry *store.SessionInputQueueEntry) (string, error) {
	switch entry.Status {
	case store.SessionInputQueueStatusSent:
		return receiptDone, nil
	case store.SessionInputQueueStatusQueued, store.SessionInputQueueStatusDispatching:
		return receiptQueued, nil
	case store.SessionInputQueueStatusFailed:
		if entry.FailureSummary != store.SessionInputStaleDispatchSummary {
			return receiptDue, nil
		}
	case store.SessionInputQueueStatusCanceled:
		if entry.DispatchStartedAt == nil {
			return receiptDue, nil
		}
	case "":
		if entry.TurnID == "" {
			return receiptDue, nil
		}
	default:
		return "", errors.New("session: unknown receipt status")
	}
	// A restart can lose the sent update after the input event has committed.
	events, err := m.Events(ctx, entry.SessionID, store.EventQuery{
		Type: acp.EventTypeSyntheticReentry, TurnID: entry.TurnID, Limit: 1, Forward: true,
	})
	if err != nil {
		return "", err
	}
	if len(events) > 0 {
		input, err := transcript.UnmarshalAgentEvent(events[0].Content)
		if err != nil {
			return "", err
		}
		if input.MessageIDValue() == entry.MessageID {
			return receiptDone, nil
		}
	}
	return receiptDue, nil
}

func (m *Manager) resumeAutomationAct(ctx context.Context, sessionID, turnID string) (SendPromptResult, bool, error) {
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok {
		return SendPromptResult{}, false, nil
	}
	runID, err := repo.ActRunForRestart(ctx, sessionID, turnID, "turn-"+restartEventID(turnID, "continue"))
	if err != nil || runID == "" {
		return SendPromptResult{}, false, err
	}
	entry, err := m.enqueueAutomationAct(ctx, sessionID, runID, restartContinueMessage, turnID)
	if err != nil {
		return SendPromptResult{}, true, err
	}
	return SendPromptResult{Status: store.SessionPromptResultStatusQueued, Mode: BusyInputModeQueue,
		Delivery: store.SessionInputDeliveryAfterTurn, MessageID: entry.MessageID, QueueEntryID: entry.ID}, true, nil
}

func (m *Manager) CancelQueuedAct(ctx context.Context, sessionID, runID, turnID string) (bool, error) {
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok {
		return false, nil
	}
	entry, err := repo.AutomationActInput(ctx, runID)
	if err != nil {
		return false, err
	}
	if entry.SessionID != sessionID || entry.TurnID != turnID || entry.Status != store.SessionInputQueueStatusQueued {
		return false, nil
	}
	_, err = m.CancelQueuedPrompt(ctx, sessionID, entry.ID)
	if errors.Is(err, store.ErrSessionInputQueueEntryNotQueued) {
		return false, nil
	}
	return err == nil, err
}

// A reset can delay a turn only if the complete ledger shows no work.
func providerRefusedBeforeWork(events []store.SessionEvent) bool {
	var progress promptRecoveryState
	limited := false
	for _, event := range events {
		progress.observeDelivered(event.Type)
		if progress.workObserved {
			return false
		}
		if event.Type == acp.EventTypeError {
			decoded, err := transcript.UnmarshalAgentEvent(event.Content)
			if err != nil {
				return false
			}
			_, limited = providerLimitReset(decoded)
		}
	}
	return limited
}

// RequeueRefusedAct transfers the original message to a new turn under the receipt fence.
func (m *Manager) RequeueRefusedAct(ctx context.Context, sessionID, runID, turnID string) error {
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok || m.inputQueue == nil {
		return ErrActDeferred
	}
	previous, err := repo.AutomationActInput(ctx, runID)
	if err != nil || previous.SessionID != sessionID || previous.TurnID != turnID {
		return err
	}
	if previous.Status == store.SessionInputQueueStatusDispatching {
		return ErrActDeferred
	}
	if previous.SyntheticPrompt == nil || previous.MessageID != "job:"+runID {
		return errors.New("session: invalid Act receipt")
	}
	var meta acp.PromptSyntheticMeta
	if err := json.Unmarshal(previous.SyntheticPrompt.Metadata, &meta); err != nil {
		return err
	}
	opts := SyntheticPromptOpts{MessageID: previous.MessageID, Message: previous.Text, Metadata: meta}
	req, err := m.parseSyntheticPromptRequest(ctx, sessionID, opts)
	if err != nil {
		return err
	}
	ctx, release, err := m.guardMove(ctx, req.target, moveMonitorWake)
	if err != nil {
		return err
	}
	defer release()
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return err
	}
	insert, err := m.prepareReceiptInput(req, previous.MessageID)
	if err != nil {
		return err
	}
	entry, err := repo.EnqueueAutomationActInput(ctx, runID, turnID, &previous, insert)
	if err != nil {
		return err
	}
	m.startNextQueuedInputPromptWithContext(ctx, entry.SessionID)
	return nil
}
