package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

type interruptionStore interface {
	SessionInterruption(context.Context, string, string) (*store.SessionInterruption, error)
	ProjectInterruption(context.Context, store.InterruptionUpdate) error
	UncheckedInterruptions(context.Context) ([]store.SessionInterruption, error)
	SupersededTurn(context.Context, string) (string, error)
}

func (m *Manager) interruptions() interruptionStore {
	if repo, ok := m.inputQueueStore.(interruptionStore); ok {
		return repo
	}
	if repo, ok := m.sessionCatalog.(interruptionStore); ok {
		return repo
	}
	return nil
}

func interruptionID(sessionID, turnID string) string {
	return "int-" + restartEventID(turnID, sessionID)[len("ev_restart_"):]
}

func (m *Manager) interruptionUpdate(
	meta *store.SessionMeta,
	cp store.SessionRestartCheckpoint,
) store.InterruptionUpdate {
	at := cp.InterruptedAt
	if at.IsZero() {
		at = m.now()
	}
	row := store.SessionInterruption{ID: interruptionID(meta.ID, cp.TurnID), SessionID: meta.ID, TurnID: cp.TurnID,
		InterruptedAt: store.FormatTimestamp(at), State: store.InterruptionHeld, Reason: publicRestartReason(cp.Reason)}
	if !m.daemonShuttingDown() {
		row.RestartID = m.restartBoot.id
		if m.restartBoot.stopped(at) {
			row.Reason = store.RestartOperatorStop
		} else if m.restartBoot.paused && row.Reason == "" {
			row.Reason = restartCrashLoopReason
		}
	}
	switch cp.Reason {
	case restartTurnCompletedReason, "completed":
		row.State, row.Reason = store.InterruptionClosed, "completed"
	case restartTurnCanceledReason, restartCanceledReason:
		row.State, row.Reason = store.InterruptionClosed, restartCanceledReason
	case restartSupersededReason:
		row.State, row.Reason = store.InterruptionClosed, restartSupersededReason
	default:
		if row.Reason != "" {
			row.State = store.InterruptionNeedsYou
		}
	}
	return store.InterruptionUpdate{
		SessionInterruption: row,
		SessionState:        meta.State,
		StopReason:          sessionMetaStopReason(meta),
		StopSeq:             meta.StopSeq,
		StopActor:           meta.StopActor,
		StopDetail:          meta.StopDetail,
	}
}

func (m *Manager) projectRestartEvent(
	ctx context.Context,
	meta *store.SessionMeta,
	kind string,
	cp store.SessionRestartCheckpoint,
) error {
	repo := m.interruptions()
	if repo == nil || (kind != restartInterruptedEvent && kind != restartSkippedEvent) {
		return nil
	}
	u := m.interruptionUpdate(meta, cp)
	if kind == restartSkippedEvent {
		row, err := repo.SessionInterruption(ctx, meta.ID, "")
		if err != nil || row == nil || row.TurnID != cp.TurnID {
			return err
		}
		u.QuestionID = row.QuestionID
	}
	if cp.Reason == restartPendingInteractionReason || cp.Reason == restartUserStopReason {
		if err := m.projectRestartQuestion(ctx, &u); err != nil {
			return err
		}
	}
	if err := repo.ProjectInterruption(ctx, u); err != nil {
		return err
	}
	m.publishRestartChange(meta)
	return nil
}

// The event is durable before the catalog transaction. Replay the saved
// decision only while the same turn still waits for its first decision.
func (m *Manager) repairRestartRefusal(ctx context.Context, id, turn string) (bool, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{ID: restartEventID(turn, restartSkippedEvent), Limit: 1})
	if err != nil || len(rows) == 0 {
		return false, err
	}
	repo := m.interruptions()
	if repo == nil {
		return true, nil
	}
	row, err := repo.SessionInterruption(ctx, id, "")
	if err != nil || row == nil || row.TurnID != turn || row.State != store.InterruptionHeld {
		return true, err
	}
	cp, err := decodeRestartCheckpoint(rows[0])
	if err != nil {
		return true, err
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return true, err
	}
	update := m.interruptionUpdate(&meta, cp)
	update.RequireHeld = true
	update.QuestionID = row.QuestionID
	if update.State != store.InterruptionClosed {
		update.State, update.Reason = store.InterruptionNeedsYou, publicRestartReason(cp.Reason)
	}
	if err := repo.ProjectInterruption(ctx, update); err != nil {
		return true, err
	}
	m.publishRestartChange(&meta)
	return true, nil
}

func (m *Manager) publishRestartChange(meta *store.SessionMeta) {
	m.publishSessionCatalogEvent(
		sessionCatalogEventFromInfo(
			CatalogEventUpserted,
			&Info{ID: meta.ID, WorkspaceID: meta.WorkspaceID, ProfileID: meta.ProfileID},
		),
	)
}

func (m *Manager) checkedInterruption(ctx context.Context, id string, resume bool) (*store.SessionInterruption, error) {
	repo := m.interruptions()
	if repo == nil {
		return nil, nil
	}
	row, err := repo.SessionInterruption(ctx, id, "")
	if err != nil || row == nil || row.State != store.InterruptionUnchecked {
		return row, err
	}
	if err := m.checkUpgradeInterruption(ctx, repo, row, resume); err != nil {
		return nil, err
	}
	return repo.SessionInterruption(ctx, id, "")
}

// Only the upgrade reads history on demand. The store compares the original stop before replacing the placeholder.
func (m *Manager) checkUpgradeInterruption(
	ctx context.Context,
	repo interruptionStore,
	row *store.SessionInterruption,
	resume bool,
) error {
	meta, err := m.readMetaWithContext(ctx, row.SessionID)
	if err != nil {
		return err
	}
	u := m.interruptionUpdate(&meta, store.SessionRestartCheckpoint{})
	u.UncheckedID = row.ID
	// A concurrent status read cannot classify the stop during provider startup.
	if State(meta.State) == StateStarting {
		return nil
	}
	if State(meta.State) != StateStopped || !isDaemonShutdownStop(u.StopReason, meta.StopActor, meta.StopDetail) {
		return m.releaseUnchecked(ctx, repo, &meta, u)
	}
	cp, found, err := m.interruptedCheckpoint(ctx, &meta, nil)
	if err != nil {
		return err
	}
	if !found {
		return m.releaseUnchecked(ctx, repo, &meta, u)
	}
	if u.StopReason == store.StopUserCanceled {
		cp.Reason = store.RestartOperatorStop
	} else if err := m.restoreUpgradeRefusal(ctx, meta.ID, &cp); err != nil {
		return err
	}
	u = m.interruptionUpdate(&meta, cp)
	u.UncheckedID = row.ID
	// Older releases can identify the question by provider request instead of turn.
	if err := m.projectRestartQuestion(ctx, &u); err != nil {
		return err
	}
	if err := m.qualifyUpgrade(ctx, &meta, cp, &u); err != nil {
		return err
	}
	if err := repo.ProjectInterruption(ctx, u); err != nil {
		return err
	}
	return m.finishInterruptionUpgrade(ctx, repo, &meta, u.ID, resume)
}

func (m *Manager) finishInterruptionUpgrade(
	ctx context.Context, repo interruptionStore, meta *store.SessionMeta, id string, resume bool,
) error {
	current, err := repo.SessionInterruption(ctx, meta.ID, "")
	if err != nil || current == nil || current.ID != id {
		return err
	}
	m.publishRestartChange(meta)
	if !resume || current.State != store.InterruptionHeld || m.restartBoot.at.IsZero() {
		return nil
	}
	if m.deferRestartUpgrade(meta, current.TurnID) {
		return nil
	}
	_, err = m.ResumeInterruptedSession(ctx, meta.ID)
	if errors.Is(err, ErrRestartContinuationSkipped) {
		return nil
	}
	return err
}

func (m *Manager) qualifyUpgrade(
	ctx context.Context,
	meta *store.SessionMeta,
	cp store.SessionRestartCheckpoint,
	u *store.InterruptionUpdate,
) error {
	if u.State != store.InterruptionHeld {
		return nil
	}
	reason, err := m.restartSkipReason(ctx, meta, cp)
	if err != nil {
		return err
	}
	if reason != "" {
		u.State, u.Reason = store.InterruptionNeedsYou, publicRestartReason(reason)
	}
	return nil
}

func (m *Manager) restoreUpgradeRefusal(ctx context.Context, id string, cp *store.SessionRestartCheckpoint) error {
	skipped, err := m.Events(ctx, id, store.EventQuery{TurnID: cp.TurnID, Type: restartSkippedEvent, Limit: 1})
	if err != nil || len(skipped) == 0 {
		return err
	}
	refusal, err := decodeRestartCheckpoint(skipped[0])
	if err != nil {
		return err
	}
	cp.Reason = refusal.Reason
	return nil
}

func (m *Manager) interruptedCheckpoint(
	ctx context.Context,
	meta *store.SessionMeta,
	row *store.SessionInterruption,
) (store.SessionRestartCheckpoint, bool, error) {
	rows, err := m.Events(
		ctx,
		meta.ID,
		store.EventQuery{Type: restartInterruptedEvent, Limit: 1, Archive: store.EventArchiveUnarchived},
	)
	if err != nil || len(rows) == 0 {
		return store.SessionRestartCheckpoint{}, false, err
	}
	cp, err := decodeRestartCheckpoint(rows[0])
	if err != nil || row != nil && cp.TurnID != row.TurnID {
		return cp, false, err
	}
	resumed, err := m.restartEventExists(ctx, meta.ID, cp.TurnID, restartResumedEvent)
	if err != nil || resumed {
		return cp, false, err
	}
	canceled, err := restartTurnCanceled(ctx, m, meta.ID, cp.TurnID)
	if err != nil || canceled {
		return cp, false, err
	}
	retry, err := m.unrecordedRestartDispatch(ctx, meta, row, rows[0].Sequence)
	if err != nil {
		return cp, false, err
	}
	cp, _, err = m.qualifyPendingRestart(ctx, meta, cp, retry)
	return cp, cp.Reason != restartTurnCompletedReason && cp.Reason != restartSupersededReason, err
}

func (m *Manager) RunInterruptionUpgrade(ctx context.Context) error {
	repo := m.interruptions()
	if repo == nil {
		return nil
	}
	for ctx.Err() == nil {
		rows, err := repo.UncheckedInterruptions(ctx)
		if err != nil || len(rows) == 0 {
			return err
		}
		var failures []error
		for i := range rows {
			if err := m.checkUpgradeInterruption(ctx, repo, &rows[i], true); err != nil {
				failures = append(failures, fmt.Errorf("session: check interruption %s: %w", rows[i].ID, err))
			}
		}
		if len(failures) > 0 {
			return errors.Join(failures...)
		}
		if len(rows) < 50 {
			return nil
		}
		next, err := repo.SessionInterruption(ctx, rows[0].SessionID, "")
		if err != nil || next != nil && next.State == store.InterruptionUnchecked {
			return err
		}
	}
	return ctx.Err()
}

func (m *Manager) readRestartProjection(ctx context.Context, info *Info) error {
	row, err := m.checkedInterruption(ctx, info.ID, true)
	if err != nil {
		return err
	}
	info.Restart = restartProjection(info, row)
	return nil
}

// The queue has marked this input sent. Read the original checkpoint, since the
// live session now carries the boundary of the new turn.
func (m *Manager) recordRestartDispatch(active *Session, id, inputID string) {
	meta := active.Meta()
	m.publishRestartChange(&meta)
	ctx := m.fallbackLifecycleContext()
	if err := m.recordContinuedTurn(ctx, &meta, id, inputID); err != nil {
		m.sessionLogger(active).Warn("session: record restart continuation", "error", err)
	}
}

func (m *Manager) recordContinuedTurn(ctx context.Context, meta *store.SessionMeta, id, inputID string) error {
	repo := m.interruptions()
	if repo == nil {
		return nil
	}
	row, err := repo.SessionInterruption(ctx, meta.ID, id)
	if err != nil || row == nil || row.State != store.InterruptionContinued || row.InputID != inputID {
		return err
	}
	rows, err := m.Events(
		ctx,
		meta.ID,
		store.EventQuery{ID: restartEventID(row.TurnID, restartInterruptedEvent), Limit: 1},
	)
	if err != nil || len(rows) == 0 {
		return err
	}
	cp, err := decodeRestartCheckpoint(rows[0])
	if err != nil {
		return err
	}
	return m.appendRestartEvent(ctx, meta, restartResumedEvent, cp, "Resumed after CompozyOS restart.")
}

func (m *Manager) releaseUnchecked(
	ctx context.Context, repo interruptionStore, meta *store.SessionMeta, update store.InterruptionUpdate,
) error {
	if err := repo.ProjectInterruption(ctx, update); err != nil {
		return err
	}
	current, err := repo.SessionInterruption(ctx, meta.ID, "")
	if err != nil || current != nil {
		return err
	}
	m.publishRestartChange(meta)
	info := m.sessionInfoFromMeta(ctx, meta)
	if err := m.hydrateSessionInfoAttention(ctx, info); err != nil {
		return err
	}
	m.publishWaitBadgeEdge(info, BadgeForInfo(info))
	return nil
}
