package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
)

// refusedWakeRetryInfix joins the message id of a refused wake and the turn that retries it.
const refusedWakeRetryInfix = ":retry:"

// originalMessageID returns the message id that the sender used.
func (entry *queuedInput) originalMessageID() string {
	return store.OriginalInputMessageID(entry.messageID, entry.restoredTurnID)
}

// refusedBatchOf names the queue rows that a turn carries. A refusal before any output returns the
// followers to the queue behind the wait row of the first message. A dropped follower is in the queue
// already.
func refusedBatchOf(req *promptRequest) *store.SessionInputRefusedBatch {
	if req.queueEntryID == "" {
		return nil
	}
	refused := &store.SessionInputRefusedBatch{HeadID: req.queueEntryID}
	batch := req.batchState()
	if batch == nil {
		return refused
	}
	for _, entry := range withoutDroppedQueuedInputs(batch.entries, batch.dropped) {
		refused.Followers = append(refused.Followers, store.SessionInputRefusedFollower{EntryID: entry.id})
	}
	return refused
}

// refusedBatchWithTurns gives each follower its own next turn, because the refused turn is over.
func (m *Manager) refusedBatchWithTurns(
	refused *store.SessionInputRefusedBatch,
) (*store.SessionInputRefusedBatch, error) {
	restored := refused.Clone()
	if restored == nil {
		return nil, nil
	}
	for index := range restored.Followers {
		turnID, err := m.newPromptTurnID()
		if err != nil {
			return nil, err
		}
		restored.Followers[index].TurnID = turnID
	}
	return restored, nil
}

// refusedTurnOwnsQuotaWait reports whether the refused turn of head has a quota wait row. That row and the
// followers behind it then own every input of the turn. A row gets its turn id at the start of the turn, so
// a message from another session has it only in the store.
func (m *Manager) refusedTurnOwnsQuotaWait(ctx context.Context, target string, head *queuedInput) bool {
	if m.inputQueue == nil {
		return false
	}
	turnID := head.turnID
	if turnID == "" {
		entry, err := m.inputQueue.Get(ctx, target, head.id)
		if err != nil {
			return false
		}
		turnID = entry.TurnID
	}
	if turnID == "" {
		return false
	}
	exists, err := m.inputQueue.HasQuotaWaitForSourceTurn(ctx, target, turnID)
	return err == nil && exists
}

// requeueRefusedWakes returns the wakes of a turn that the provider refused before any work. Their
// rows are already sent, so each wake gets a new row, which waits for the reset. The reset can already be
// over or the session can have another runtime now, and then the wake runs at once. The subagent service
// retries its own wakes. A proposal pick is bound to its row, and the refused turn already closed its case
// attempt, so a new row would do the work outside the case.
func (m *Manager) requeueRefusedWakes(session *Session, target string, head queuedInput) {
	if session.isInternalRole() || head.quotaWait != nil {
		return
	}
	ctx := m.fallbackLifecycleContext()
	if m.refusedTurnOwnsQuotaWait(ctx, target, &head) {
		return
	}
	generation, err := m.currentInputGeneration(ctx, target)
	if err != nil {
		m.sessionLogger(session).WarnContext(ctx, "session: requeue refused wake failed", "error", err)
		return
	}
	for _, entry := range append([]queuedInput{head}, head.batch...) {
		kind := queuedSyntheticKind(entry.syntheticPrompt)
		if entry.sessionGeneration != generation || !wakeWaitsForProviderReset(entry.syntheticPrompt) ||
			kind == subagentWakeKind || kind == acp.PromptSyntheticKindAutomationAct ||
			strings.HasPrefix(entry.messageID, pickMessagePrefix) {
			continue
		}
		if err := m.requeueRefusedWake(ctx, target, entry); err != nil {
			m.sessionLogger(session).WarnContext(ctx,
				"session: requeue refused wake failed", "entry_id", entry.id, "error", err)
		}
	}
	m.startNextQueuedInputPrompt(target)
}

func (m *Manager) requeueRefusedWake(ctx context.Context, target string, entry queuedInput) error {
	if queuedSyntheticKind(entry.syntheticPrompt) == approvalResultKind {
		repo, ok := m.inputQueueStore.(interface {
			RetryRefusedApprovalWake(context.Context, string, string, string) (bool, error)
		})
		if !ok {
			return errors.New("session: approval wake store is unavailable")
		}
		changed, err := repo.RetryRefusedApprovalWake(ctx, target, entry.messageID, entry.id)
		if changed {
			m.NotifyApprovalWake()
		}
		return err
	}
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return err
	}
	// The sent row keeps the message id, because it is the admission ledger of the wake.
	messageID, _, _ := strings.Cut(entry.originalMessageID(), refusedWakeRetryInfix)
	if messageID != "" {
		messageID += refusedWakeRetryInfix + turnID
	}
	_, err = m.inputQueue.EnqueueSynthetic(ctx, inputqueue.InputRequest{
		MessageID: messageID, Priority: entry.priority, SessionID: target, Text: entry.text,
		Generation: entry.sessionGeneration, Runtime: entry.runtime,
	}, turnID, entry.syntheticPrompt, entry.taskRunID)
	return err
}
