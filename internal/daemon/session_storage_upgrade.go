package daemon

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

type idleSessionUpgrade struct {
	id, workspaceID string
}

type idleUpgradeManager interface {
	sessionStorageSource
	sessionDatabaseUpgrader
	sessionRewindReader
	sessionRecoveryFailureRecorder
}

func (s *bootState) queueIdleUpgrades(
	infos []*session.Info, outcomes []bootSessionUpgradeOutcome, pending []int, marks *bootSessionWatermarks,
) []int {
	_, hasCatalog := s.registry.(sessionStorageCatalog)
	_, hasWorker := s.sessions.(idleUpgradeManager)
	if marks == nil || !hasCatalog || !hasWorker {
		return pending
	}
	now := time.Now()
	eager := pending[:0]
	for _, index := range pending {
		info := infos[index]
		if !idleUpgradeCandidate(info) || !marks.hasIdleHistory(info.ID, now) {
			eager = append(eager, index)
			continue
		}
		outcomes[index] = bootSessionUpgradeDeferred
		s.idleUpgrades = append(s.idleUpgrades, idleSessionUpgrade{id: info.ID, workspaceID: info.WorkspaceID})
	}
	return eager
}

func idleUpgradeCandidate(info *session.Info) bool {
	if info.State != session.StateStopped || bootSessionRestartCandidate(info) ||
		!store.ValidStopReason(info.StopReason) || info.StopReason == store.StopSessionMove {
		return false
	}
	if info.InstanceID != "" || info.InstanceSummary != nil || info.CatalogInstance != nil ||
		info.ComputerMove != nil || info.ComputerMoveRequest != nil {
		return false
	}
	return !info.PendingPermission && !info.Prompting && info.ActiveTurnID == "" &&
		info.RuntimeRecovery == nil && !info.StopVerificationFailed && info.Failure == nil && !info.VerdictOnly
}

func (w *bootSessionWatermarks) hasIdleHistory(id string, now time.Time) bool {
	stamp, found := w.stamp(id)
	return found && len(stamp.Database) > 0 && stamp.Database[0].Name == store.SessionDatabaseName &&
		stamp.Settled(now)
}

// The worker owns the queue after boot and yields the disk between sessions.
// A shutdown leaves each unfinished history without a proof for the next start.
func (w *sessionStorageWorker) upgradeIdleSessions(ctx context.Context) bool {
	if len(w.idleUpgrades) == 0 {
		return true
	}
	manager, ok := w.sessions.(idleUpgradeManager)
	if !ok {
		return false
	}
	w.savedAt = time.Now()
	defer w.watermarks.save(w.logger)
	for len(w.idleUpgrades) > 0 {
		if ctx.Err() != nil || w.draining() {
			return false
		}
		started := time.Now()
		item := w.idleUpgrades[0]
		err := w.upgradeIdleSession(ctx, manager, item.id)
		if ctx.Err() != nil || errors.Is(err, admission.ErrDraining) {
			return false
		}
		if err != nil {
			w.reportIdleFailure(ctx, manager, item, err)
		}
		w.idleUpgrades = w.idleUpgrades[1:]
		if time.Since(w.savedAt) >= sessionStorageSaveEvery {
			w.watermarks.save(w.logger)
			w.savedAt = time.Now()
		}
		if !pauseFor(ctx, sessionStorageRestRatio*time.Since(started)) {
			return false
		}
	}
	w.idleUpgrades = nil
	if len(w.watermarks.recentSessions()) > 0 && !pauseFor(ctx, w.settleDelay) {
		return false
	}
	return true
}

func (w *sessionStorageWorker) reportIdleFailure(
	ctx context.Context, manager idleUpgradeManager, item idleSessionUpgrade, err error,
) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, sessiondb.ErrSessionDBInUse) || errors.Is(err, session.ErrSessionNotFound) ||
		errors.Is(err, os.ErrNotExist) {
		return
	}
	manager.RecordRecoveryFailure(session.NewRecoveryFailure(item.id, item.workspaceID, err))
	if w.skipped == nil {
		w.skipped = make(map[string]struct{})
	}
	w.skipped[item.id] = struct{}{}
	w.logger.WarnContext(ctx, "daemon: cannot upgrade session history", "session_id", item.id, "error", err)
}

func (w *sessionStorageWorker) upgradeIdleSession(ctx context.Context, manager idleUpgradeManager, id string) error {
	// A writer can change the stamp during an upgrade. Verify the new files once, without chasing live writers.
	for range 2 {
		before, found := w.watermarks.stamp(id)
		if !found {
			return nil
		}
		if err := manager.UpgradeSessionDatabase(ctx, id); err != nil {
			return err
		}
		if before.Meta.Identity == "" {
			return nil
		}
		pending, err := manager.HasPendingRewind(ctx, id)
		after, found := w.watermarks.stamp(id)
		if !found || !before.Equal(after) {
			continue
		}
		proof := bootSessionWatermark{
			Files: before, Verified: true, RewindClear: err == nil && !pending, recent: !before.Settled(time.Now()),
		}
		w.watermarks.mu.Lock()
		w.watermarks.next[id] = proof
		w.watermarks.mu.Unlock()
		return nil
	}
	return nil
}
