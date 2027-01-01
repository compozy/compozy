package session

import (
	"context"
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
	return sessionMetaStopReason(meta) == store.StopShutdown && checkpoint.Reason != "daemon_stopped_by_user"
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

// Only an accepted normal prompt acknowledges a notice. A later failed turn
// or command cannot change the durable acknowledgement.
func (m *Manager) prepareRestartNotice(
	ctx context.Context,
	session *Session,
	input *preparedPromptInput,
) (string, error) {
	rows, err := m.Events(
		ctx,
		session.ID,
		store.EventQuery{Type: restartSkippedEvent, Limit: 1, Archive: store.EventArchiveUnarchived},
	)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	session.mu.RLock()
	consumed := session.restartBoundary != nil && session.restartBoundary.NoticeDeliveredFor == rows[0].TurnID
	session.mu.RUnlock()
	if consumed {
		return "", nil
	}
	checkpoint, err := decodeRestartCheckpoint(rows[0])
	if err != nil || checkpoint.Reason != restartSupersededReason {
		return "", err
	}
	input.message = "The daemon restart interrupted an earlier turn. A newer turn started before recovery. " +
		"Check the previous work before you repeat any action.\n\n" + input.message
	return checkpoint.TurnID, nil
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
