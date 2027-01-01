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

func (m *Manager) reserveRestartInput(ctx context.Context, meta *store.SessionMeta) error {
	checkpoint, pending, err := m.pendingRestartCheckpoint(ctx, meta)
	if err != nil || !pending || !m.bootProcessesCheckpoint(meta, checkpoint) {
		return err
	}
	id := meta.ID
	hold := &restartInputHold{}
	hold.timer = time.AfterFunc(restartInputHoldLimit, func() {
		m.restartInputsHeld.CompareAndDelete(id, hold)
	})
	if _, loaded := m.restartInputsHeld.LoadOrStore(id, hold); loaded {
		hold.timer.Stop()
	}
	return nil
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
	rows, err := m.Events(ctx, id, store.EventQuery{Types: []string{restartSkippedEvent, acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 1, Archive: store.EventArchiveUnarchived})
	if err != nil || len(rows) == 0 || rows[0].Type != restartSkippedEvent {
		return "", err
	}
	checkpoint, err := decodeRestartCheckpoint(rows[0])
	if err != nil || checkpoint.Reason != "superseded" {
		return "", err
	}
	return "The daemon restart interrupted an earlier turn. A newer turn started before recovery. Check the previous work before you repeat any action.\n\n", nil
}

func (m *Manager) releaseBootReservations() {
	m.restartInputsHeld.Range(func(key, value any) bool {
		if hold, ok := value.(*restartInputHold); ok && m.restartInputsHeld.CompareAndDelete(key, hold) {
			hold.timer.Stop()
		}
		return true
	})
}
