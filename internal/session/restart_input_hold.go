package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// The boot reservation precedes the exclusive resume claim. A deferred sign-in
// must not prevent manual input indefinitely.
const restartInputHoldLimit = 5 * time.Minute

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
	hold.timer = time.AfterFunc(restartInputHoldLimit, func() {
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

// A later turn can win before boot repair observes the old checkpoint.
// The skipped event survives another restart. A subsequent turn consumes the notice.
func (m *Manager) restartNotice(ctx context.Context, id string) (string, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{
		Type: restartSkippedEvent, Limit: 1, Archive: store.EventArchiveUnarchived,
	})
	if err != nil || len(rows) == 0 {
		return "", err
	}
	checkpoint, err := decodeRestartCheckpoint(rows[0])
	if err != nil || checkpoint.Reason != restartSupersededReason {
		return "", err
	}
	later, err := m.Events(ctx, id, store.EventQuery{
		Types:         []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry},
		SequenceFloor: rows[0].Sequence, Limit: 1, Archive: store.EventArchiveUnarchived,
	})
	if err != nil {
		return "", err
	}
	if len(later) > 0 {
		done, err := m.Events(ctx, id, store.EventQuery{Type: acp.EventTypeDone, TurnID: later[0].TurnID, Limit: 1})
		if err != nil || len(done) > 0 {
			return "", err
		}
	}
	return "The daemon restart interrupted an earlier turn. A newer turn started before recovery. " +
		"Check the previous work before you repeat any action.\n\n", nil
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
