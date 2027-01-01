package session

import (
	"context"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// WithRestartInputTimeout bounds the boot reservation and the subsequent recovery attempt.
func WithRestartInputTimeout(timeout time.Duration) Option {
	return func(m *Manager) { m.restartInputTimeout = timeout }
}

func (m *Manager) restartInputHoldLimit() time.Duration {
	if m.restartInputTimeout > 0 {
		return m.restartInputTimeout
	}
	return 5 * time.Minute
}

type restartInputHold struct {
	timer *time.Timer
}

// bootProcessesCheckpoint is the common policy for boot reservation and recovery.
// An operator stop keeps the checkpoint available for manual recovery.
func (m *Manager) bootProcessesCheckpoint(meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint) bool {
	return !m.restartBoot.paused && !m.restartBoot.stopped(checkpoint.InterruptedAt) &&
		sessionMetaStopReason(meta) == store.StopShutdown && checkpoint.Reason != restartUserStopReason
}

func (m *Manager) reserveRestartInput(id string) {
	hold := &restartInputHold{}
	hold.timer = time.AfterFunc(m.restartInputHoldLimit(), func() {
		m.restartInputsHeld.CompareAndDelete(id, hold)
	})
	if _, loaded := m.restartInputsHeld.LoadOrStore(id, hold); loaded {
		hold.timer.Stop()
	}
}

func (m *Manager) needsPromptAdmission(req *promptRequest) bool {
	if req.hasPromptAdmissionIdentity() {
		return true
	}
	if _, held := m.restartInputsHeld.Load(req.target); !held {
		return false
	}
	req.messageID, req.idempotencyKey = req.turnID, req.turnID
	return true
}

// A queued input cannot retain an expected-turn fence or a command's idle-only contract.
func (req *promptRequest) validateRestartHold(held bool) error {
	if !held {
		return nil
	}
	if req.rejectIfBusy {
		return ErrPromptInProgress
	}
	if req.expectedTurnID != "" {
		return ErrPromptNotInProgress
	}
	return nil
}

func (m *Manager) claimRestartInput(id string) bool {
	value, loaded := m.restartInputsHeld.LoadOrStore(id, true)
	if !loaded {
		return true
	}
	hold, reserved := value.(*restartInputHold)
	if !reserved || !m.restartInputsHeld.CompareAndSwap(id, hold, true) {
		return false
	}
	hold.timer.Stop()
	return true
}

func (m *Manager) finishRestartInput(ctx context.Context, id string, resumed bool) {
	m.restartInputsHeld.Delete(id)
	if m.daemonShuttingDown() {
		return
	}
	if resumed {
		m.dispatchResumedInputs(ctx, id)
	} else if _, live := m.Get(id); live {
		m.startNextQueuedInputPrompt(id)
	}
}

// Only an accepted normal prompt acknowledges a notice. A later failed turn
// or command cannot change the durable acknowledgement.
func (m *Manager) prepareRestartNotice(
	ctx context.Context,
	session *Session,
	input *preparedPromptInput,
) (string, error) {
	// Check once per live session. A concurrent supersession invalidates the
	// result even if it arrives during the query.
	if session.restartNoticeRead.Swap(true) {
		return "", nil
	}
	source, err := m.pendingRestartNotice(ctx, session)
	if err != nil || source != "" {
		session.restartNoticeRead.Store(false)
	}
	if err != nil || source == "" {
		return "", err
	}
	input.message = "The daemon restart interrupted an earlier turn. A newer turn started before recovery. " +
		"Check the previous work before you repeat any action.\n\n" + input.message
	return source, nil
}

func (m *Manager) pendingRestartNotice(ctx context.Context, session *Session) (string, error) {
	session.mu.RLock()
	var consumed string
	if session.restartBoundary != nil {
		consumed = session.restartBoundary.NoticeDeliveredFor
	}
	session.mu.RUnlock()
	if repo := m.interruptions(); repo != nil {
		turn, err := repo.SupersededTurn(ctx, session.ID)
		if err != nil {
			return "", err
		}
		if turn != "" && turn != consumed {
			return turn, nil
		}
	}
	query := store.EventQuery{Type: restartSkippedEvent, Limit: 16, Archive: store.EventArchiveUnarchived}
	for {
		rows, err := m.Events(ctx, session.ID, query)
		if err != nil {
			return "", err
		}
		for _, row := range slices.Backward(rows) {
			if row.TurnID == consumed {
				return "", nil
			}
			checkpoint, err := decodeRestartCheckpoint(row)
			if err != nil {
				return "", err
			}
			if checkpoint.Reason == restartSupersededReason {
				return checkpoint.TurnID, nil
			}
		}
		if len(rows) < query.Limit {
			return "", nil
		}
		query.BeforeSequence = rows[0].Sequence
	}
}

func (m *Manager) consumeRestartNotice(session *Session, turnID, source string) {
	if source == "" {
		return
	}
	session.mu.Lock()
	if session.restartBoundary == nil || session.restartBoundary.TurnID != turnID {
		session.mu.Unlock()
		return
	}
	session.restartBoundary.NoticeDeliveredFor = source
	session.mu.Unlock()
	if err := m.persistSessionMetadataOnly(session); err != nil {
		m.sessionLogger(session).Error("session: cannot save restart notice delivery", "error", err)
	}
}

func (m *Manager) releaseBootReservation(id string) {
	value, _ := m.restartInputsHeld.Load(id)
	if hold, ok := value.(*restartInputHold); ok && m.restartInputsHeld.CompareAndDelete(id, hold) {
		hold.timer.Stop()
	}
}

func (m *Manager) releaseBootReservations() {
	m.restartInputsHeld.Range(func(key, value any) bool {
		if hold, ok := value.(*restartInputHold); ok && m.restartInputsHeld.CompareAndDelete(key, hold) {
			hold.timer.Stop()
		}
		return true
	})
}
