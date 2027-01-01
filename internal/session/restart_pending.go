package session

import (
	"context"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) pendingRestartCheckpoint(
	ctx context.Context, meta *store.SessionMeta,
) (store.SessionRestartCheckpoint, bool, error) {
	if sessionMetaStopReason(meta) != store.StopShutdown || restartFilter(ctx).restartSettled(meta.ID) {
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
	quotaOwned, err := m.hasQuotaWaitForSourceTurn(ctx, meta.ID, checkpoint.TurnID)
	if err != nil {
		return store.SessionRestartCheckpoint{}, false, err
	}
	if quotaOwned {
		return store.SessionRestartCheckpoint{}, false, nil
	}
	settled, err := m.restartTurnSettled(ctx, meta.ID, checkpoint.TurnID)
	if err != nil || settled {
		return store.SessionRestartCheckpoint{}, false, err
	}
	boundary, found, err := m.latestRestartBoundary(ctx, meta)
	if err != nil {
		return checkpoint, false, err
	}
	if !found || boundary.TurnID != checkpoint.TurnID {
		checkpoint.Reason = "superseded"
		return checkpoint, false, m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint, "A newer turn started before restart recovery.")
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
			checkpoint.Reason = "turn_completed"
		}
	}
	return checkpoint, m.bootProcessesCheckpoint(meta, checkpoint), nil
}

// restartTurnSettled reports whether an earlier boot continued or skipped the turn, or the user canceled it.
func (m *Manager) restartTurnSettled(ctx context.Context, sessionID, turnID string) (bool, error) {
	for _, eventType := range []string{restartResumedEvent, restartSkippedEvent} {
		if settled, err := m.restartEventExists(ctx, sessionID, turnID, eventType); err != nil || settled {
			return settled, err
		}
	}
	return m.restartTurnCanceled(ctx, sessionID, turnID)
}
