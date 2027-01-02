package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const restartSupersededReason = "superseded"

func (m *Manager) recordCanceledRestart(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
) error {
	checkpoint.Reason = restartTurnCanceledReason
	return m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint, "Turn canceled.")
}

func (m *Manager) pendingRestartCheckpoint(
	ctx context.Context, meta *store.SessionMeta,
) (store.SessionRestartCheckpoint, bool, error) {
	checkpoint, pending, err := m.unsettledRestartCheckpoint(ctx, meta)
	return checkpoint, pending && m.bootProcessesCheckpoint(meta, checkpoint), err
}

// A boot pause defers dispatch. It does not settle the interrupted turn.
func (m *Manager) unsettledRestartCheckpoint(
	ctx context.Context, meta *store.SessionMeta,
) (store.SessionRestartCheckpoint, bool, error) {
	if restartFilter(ctx).restartSettled(meta.ID) {
		return store.SessionRestartCheckpoint{}, false, nil
	}
	rows, err := m.Events(ctx, meta.ID, store.EventQuery{Type: restartInterruptedEvent, Limit: 1,
		Archive: store.EventArchiveUnarchived})
	if err != nil || len(rows) == 0 {
		return store.SessionRestartCheckpoint{}, false, err
	}
	checkpoint, err := decodeRestartCheckpoint(rows[0])
	if err != nil {
		return store.SessionRestartCheckpoint{}, false, err
	}
	settled, err := m.restartOutcomeRecorded(ctx, meta.ID, checkpoint.TurnID)
	if err != nil || settled {
		return checkpoint, false, err
	}
	canceled, err := restartTurnCanceled(ctx, m, meta.ID, checkpoint.TurnID)
	if err != nil {
		return checkpoint, false, err
	}
	if canceled {
		return checkpoint, false, m.recordCanceledRestart(ctx, meta, checkpoint)
	}
	quotaOwned, err := m.hasQuotaWaitForSourceTurn(ctx, meta.ID, checkpoint.TurnID)
	if err != nil || quotaOwned {
		return checkpoint, false, err
	}
	return m.qualifyPendingRestart(ctx, meta, checkpoint, nil)
}

func (m *Manager) qualifyPendingRestart(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
	retry *store.SessionInterruption,
) (store.SessionRestartCheckpoint, bool, error) {
	boundary, found, err := m.latestRestartBoundary(ctx, meta)
	if err != nil {
		return checkpoint, false, err
	}
	if found && boundary.TurnID != checkpoint.TurnID && retry == nil {
		checkpoint.Reason = restartSupersededReason
		return checkpoint, false, m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint,
			"A newer turn started before restart recovery.")
	}
	if !found && retry == nil {
		checkpoint.Reason = restartBindingUnknownReason
	}
	completed, err := m.restartCompletedWithoutQuestion(ctx, meta.ID, checkpoint, retry)
	if err != nil {
		return checkpoint, false, err
	}
	if completed {
		checkpoint.Reason = restartTurnCompletedReason
		return checkpoint, false, m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint,
			"The turn finished before restart recovery.")
	}
	return checkpoint, true, nil
}

func (m *Manager) restartCompletedWithoutQuestion(
	ctx context.Context, id string, checkpoint store.SessionRestartCheckpoint, retry *store.SessionInterruption,
) (bool, error) {
	terminal, err := m.Events(ctx, id, store.EventQuery{
		TurnID: checkpoint.TurnID, Type: acp.EventTypeDone, Limit: 1,
	})
	if err != nil || len(terminal) == 0 {
		return false, err
	}
	event, err := transcript.UnmarshalAgentEvent(terminal[0].Content)
	if err != nil || !event.PromptStopReason.Valid() || restartShutdownTerminal(event) {
		return false, err
	}
	if checkpoint.Reason != restartPendingInteractionReason || m.attentionStore == nil {
		return true, nil
	}
	// A provider can finish after a tool disconnect. The open question still owns its turn.
	// The admission transaction resolves the question before the provider receives the answer.
	if retry != nil && retry.QuestionID != "" {
		question, err := m.interactionForResolution(ctx, id, store.PendingInteractionKindClarify, retry.QuestionID)
		if err != nil {
			return false, err
		}
		if savedRestartResolution(retry, &question) {
			return false, nil
		}
	}
	pending, err := m.PendingInteractions(ctx, id, nil)
	if err != nil {
		return false, err
	}
	return restartBlockingQuestion(pending, checkpoint.TurnID) == "", nil
}

func (m *Manager) restartOutcomeRecorded(ctx context.Context, sessionID, turnID string) (bool, error) {
	// A committed claim belongs to queue recovery, even if the daemon died before dispatch.
	if repo := m.interruptions(); repo != nil {
		row, err := repo.SessionInterruption(ctx, sessionID, interruptionID(sessionID, turnID))
		if err != nil {
			return false, err
		}
		if row != nil {
			// Only Continue can recover an expired question. Preserve its original reason across boots.
			if row.Reason == store.RestartQuestionExpired || row.Reason == restartDispatchFailed {
				return true, nil
			}
			switch row.State {
			case store.InterruptionClaimed, store.InterruptionContinued, store.InterruptionClosed:
				return true, nil
			}
		}
	}
	if settled, err := m.restartEventExists(ctx, sessionID, turnID, restartResumedEvent); err != nil || settled {
		return settled, err
	}
	return m.repairRestartRefusal(ctx, sessionID, turnID)
}
