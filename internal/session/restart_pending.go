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
	// A committed claim belongs to queue recovery, even if the daemon died before dispatch.
	if repo := m.interruptions(); repo != nil {
		row, err := repo.SessionInterruption(ctx, meta.ID, interruptionID(meta.ID, checkpoint.TurnID))
		if err != nil {
			return checkpoint, false, err
		}
		if row != nil {
			// The question owns this turn until an answer, Skip or a new message wins.
			if row.State == store.InterruptionAsking || row.Reason == store.RestartQuestionExpired {
				return checkpoint, false, nil
			}
			switch row.State {
			case store.InterruptionClaimed, store.InterruptionContinued, store.InterruptionClosed:
				return checkpoint, false, nil
			}
		}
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
	return m.qualifyPendingRestart(ctx, meta, checkpoint)
}

func (m *Manager) qualifyPendingRestart(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
) (store.SessionRestartCheckpoint, bool, error) {
	boundary, found, err := m.latestRestartBoundary(ctx, meta)
	if err != nil {
		return checkpoint, false, err
	}
	if found && boundary.TurnID != checkpoint.TurnID {
		checkpoint.Reason = restartSupersededReason
		return checkpoint, false, m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint,
			"A newer turn started before restart recovery.")
	}
	if !found {
		checkpoint.Reason = restartBindingUnknownReason
	}
	terminal, err := m.Events(ctx, meta.ID, store.EventQuery{
		TurnID: checkpoint.TurnID, Type: acp.EventTypeDone, Limit: 1,
	})
	if err != nil {
		return checkpoint, false, err
	}
	if len(terminal) > 0 {
		event, err := transcript.UnmarshalAgentEvent(terminal[0].Content)
		if err != nil {
			return checkpoint, false, err
		}
		if event.PromptStopReason.Valid() && !restartShutdownTerminal(event) {
			checkpoint.Reason = restartTurnCompletedReason
		}
	}
	return checkpoint, m.bootProcessesCheckpoint(meta, checkpoint), nil
}

func (m *Manager) restartOutcomeRecorded(ctx context.Context, sessionID, turnID string) (bool, error) {
	for _, eventType := range []string{restartResumedEvent, restartSkippedEvent} {
		if settled, err := m.restartEventExists(ctx, sessionID, turnID, eventType); err != nil || settled {
			return settled, err
		}
	}
	return false, nil
}
