package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// childWakeRecoveryParents holds one inspection per parent for a recovery pass.
// Wake delivery still checks current coverage and durable admission.
type childWakeRecoveryParents map[string]childWakeRecoveryParent

type childWakeRecoveryParent struct {
	info          *Info
	registrations map[string]struct{}
	covered       map[string]struct{}
	err           error
}

func (m *Manager) readChildWakeRecoveryParent(
	ctx context.Context,
	id string,
	loadHistory bool,
) childWakeRecoveryParent {
	info, err := m.StoredStatus(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return childWakeRecoveryParent{}
	}
	parent := childWakeRecoveryParent{info: info, err: err}
	if err != nil || info.InstanceID == "" || !loadHistory {
		return parent
	}
	// The event type index selects wake records without walking conversation history.
	rows, err := m.Events(ctx, id, store.EventQuery{
		Types: []string{childWakeRegisteredEvent, childWakeCoveredEvent},
	})
	parent.err = err
	parent.registrations = make(map[string]struct{})
	parent.covered = make(map[string]struct{})
	for _, row := range rows {
		switch row.Type {
		case childWakeRegisteredEvent:
			parent.registrations[row.ID] = struct{}{}
		case childWakeCoveredEvent:
			parent.covered[row.ID] = struct{}{}
		}
	}
	return parent
}

type childWakeEnrollment struct {
	shutdownID string
	eligible   bool
	covered    map[string]struct{}
}

func (m *Manager) recoveryChildWake(
	ctx context.Context, info *Info, parents childWakeRecoveryParents, loadHistory bool,
) (childWakeEnrollment, error) {
	if !childWakeEligible(info) {
		return childWakeEnrollment{}, nil
	}
	id := info.Lineage.ParentSessionID
	parent, found := parents[id]
	if !found {
		parent = m.readChildWakeRecoveryParent(ctx, id, loadHistory)
		parents[id] = parent
		if parent.err != nil {
			m.logger.WarnContext(ctx, "Cannot read parent wake records", "parent_session_id", id, "error", parent.err)
		}
	}
	if parent.err != nil || !childWakeParentMatches(parent.info, info) {
		return childWakeEnrollment{covered: parent.covered}, parent.err
	}
	if parent.registrations == nil {
		// A periodic retry reads only the enrollment of that pending child.
		enrolled, err := m.childWakeRegistered(ctx, id, info.ID)
		if err != nil {
			m.logger.WarnContext(ctx, "Cannot read child wake enrollment", "session_id", info.ID, "error", err)
		}
		return childWakeEnrollment{eligible: enrolled}, err
	}
	_, enrolled := parent.registrations[childWatchEventID(info.ID)]
	return childWakeEnrollment{eligible: enrolled, covered: parent.covered}, nil
}

func (m *Manager) retryChildSettleWakes(ctx context.Context) {
	m.retryChildSettleWakeBatch(ctx, make(childWakeRecoveryParents))
}

func (m *Manager) retryChildSettleWakeBatch(ctx context.Context, parents childWakeRecoveryParents) int {
	count := 0
	m.childWakePending.Range(func(key, _ any) bool {
		if ctx.Err() != nil {
			return false
		}
		id, ok := key.(string)
		if !ok {
			return true
		}
		count++
		info, err := m.StoredStatus(ctx, id)
		switch {
		case errors.Is(err, ErrSessionNotFound):
			m.childWakePending.Delete(id)
		case err != nil:
			m.logger.WarnContext(ctx, "Cannot read child for wake retry", "session_id", id, "error", err)
		default:
			m.retryChildWakeFromBatch(ctx, info, parents)
		}
		return true
	})
	return count
}

func (m *Manager) retryChildWakeFromBatch(ctx context.Context, info *Info, parents childWakeRecoveryParents) {
	enrollment, err := m.recoveryChildWake(ctx, info, parents, false)
	if err != nil {
		return
	}
	if !enrollment.eligible && enrollment.covered != nil {
		// A child can enroll and settle while the batch holds an earlier parent snapshot.
		// Check current enrollment before deleting a pending wake.
		m.retryChildSettleWake(ctx, info)
		return
	}
	m.dispatchPendingChildWake(ctx, info, "", enrollment, nil)
}

func (m *Manager) retryChildSettleWake(ctx context.Context, info *Info) {
	m.retryChildSettleWakeForTurn(ctx, info, "")
}

func (m *Manager) retryChildSettleWakeForTurn(ctx context.Context, info *Info, completedTurnID string) {
	if provenanceWakeCandidate(info) {
		m.childWakePending.Store(info.ID, struct{}{})
	}
	eligible, err := m.automaticChildWake(ctx, info)
	m.dispatchPendingChildWake(ctx, info, completedTurnID, childWakeEnrollment{eligible: eligible}, err)
}

func (m *Manager) dispatchPendingChildWake(
	ctx context.Context, info *Info, turnID string, enrollment childWakeEnrollment, err error,
) {
	if err != nil {
		m.logger.WarnContext(ctx, "session: resolve pending child wake", "session_id", info.ID, "error", err)
		return
	}
	if !enrollment.eligible {
		m.childWakePending.Delete(info.ID)
		return
	}
	badge := BadgeForInfo(info)
	// The operator sees a refusal as needs attention. The parent needs the stopped turn receipt.
	if info.State == StateStopped && info.StopReason == store.StopShutdown &&
		info.Restart != nil && info.Restart.State == RestartStateInterrupted {
		badge = BadgeStopped
	}
	m.dispatchChildWake(ctx, info, badge, settledTurn{id: turnID}, enrollment)
}

func (m *Manager) recoverChildSettleWakes(ctx context.Context, infos []*Info) childWakeRecoveryParents {
	started, count := time.Now(), 0
	mains := make(map[string]bool)
	for _, info := range infos {
		if info != nil && info.InstanceID != "" {
			mains[info.ID] = true
		}
	}
	parents := make(childWakeRecoveryParents)
	for _, info := range infos {
		if ctx.Err() != nil {
			break
		}
		if !childWakeEligible(info) || !mains[info.Lineage.ParentSessionID] {
			continue
		}
		count++
		enrollment, err := m.recoveryChildWake(ctx, info, parents, true)
		if err != nil || enrollment.eligible {
			m.childWakePending.Store(info.ID, struct{}{})
		}
	}
	m.logRestartPhase(ctx, "recoverChildSettleWakes", started, count)
	return parents
}

func (m *Manager) recoverAndRetryChildSettleWakes(ctx context.Context, infos []*Info) {
	parents := m.recoverChildSettleWakes(ctx, infos)
	started := time.Now()
	count := m.retryChildSettleWakeBatch(ctx, parents)
	m.logRestartPhase(ctx, "retryChildSettleWakes", started, count)
}
