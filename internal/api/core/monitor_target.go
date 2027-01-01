package core

import (
	"context"
	"errors"
	"fmt"
	"slices"

	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type monitorStatusReader interface {
	monitorSessionReader
	InputQueueSummary(context.Context, string) (session.InputQueueSummary, error)
}

// settledTargetChecks is how many times a settled target's queue is read, each one after a state read.
const settledTargetChecks = 2

// ReadMonitorTarget keeps a target with queued input from reading as settled: between two turns its
// badge is idle or done for a moment, but its next turn is already committed. An input stays pending
// until its turn is active, so a turn that starts between reads shows in the next state read, and the
// last queue read catches an input that arrived after the previous one.
func ReadMonitorTarget(
	ctx context.Context,
	manager monitorStatusReader,
	target string,
	spec monitorpkg.Spec,
) monitorpkg.TargetStatus {
	return readMonitorTarget(ctx, manager, target, spec, false)
}

func readMonitorTarget(
	ctx context.Context,
	manager monitorStatusReader,
	target string,
	spec monitorpkg.Spec,
	device bool,
) monitorpkg.TargetStatus {
	status := monitorpkg.TargetStatus{SessionID: target, State: monitorpkg.TargetStateUnknown}
	// Wrappers can route Status to a different manager.
	readStatus := manager.Status
	if direct, ok := manager.(*session.Manager); ok {
		readStatus = direct.StoredStatusWithoutInstance
	}
	for check := 1; ; check++ {
		info, err := readStatus(ctx, target)
		if err != nil || info == nil {
			status.State = unreadableTargetState(err)
			return status
		}
		sameScope := info.WorkspaceID == spec.WorkspaceID && info.ProfileID == spec.ProfileID
		if !watchableTarget(info, target, spec, sameScope, device) {
			return monitorpkg.TargetStatus{SessionID: target, State: monitorpkg.TargetStateUnknown}
		}
		status.Name = info.Name
		if !sameScope {
			// A native monitor authorized this target explicitly; only its name is cross-scope.
			status.Name = redact.CrossScopeString(status.Name)
		}
		status.State, status.TurnFailed = monitorTargetState(info)
		if device || slices.Contains(spec.States, monitorpkg.TargetStateNextIdle) {
			status.SettledRevision = info.LastSettledRevision
		}
		if !device {
			status.OccurrenceID = MonitorAttentionOccurrence(info, session.Badge(status.State))
		}
		if !settledBadgeState(status.State) && !status.TurnFailed {
			return status
		}
		queue, err := manager.InputQueueSummary(ctx, target)
		switch {
		case err != nil:
			status.State = monitorpkg.TargetStateUnknown
			return status
		case queue.RunnableInputs() > 0:
			status.State, status.TurnFailed = string(session.BadgeRunning), false
			return status
		case check == settledTargetChecks:
			return status
		}
	}
}

// watchableTarget tells if the reader can see the state of a target.
func watchableTarget(info *session.Info, target string, spec monitorpkg.Spec, sameScope, device bool) bool {
	if device {
		return info.Type != session.SessionTypeTriage && info.ID == target
	}
	// A Loop wait has no stored target ownership, so it stays inside its run's workspace and
	// profile: a foreign state could settle the wait and reveal work this scope cannot read.
	// An unknown state never satisfies a condition, so the authored expiry decides.
	return sameScope || len(spec.TargetScopes) > 0
}

// unreadableTargetState separates a target that no longer exists from a read that failed.
func unreadableTargetState(err error) string {
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) ||
		errors.Is(err, store.ErrSessionSuperseded) {
		return monitorpkg.TargetStateGone
	}
	return monitorpkg.TargetStateUnknown
}

func settledBadgeState(state string) bool {
	return state == monitorpkg.TargetStateIdle || state == monitorpkg.TargetStateDone
}

// monitorTargetState folds a stopped session to a final state: its badge can still describe why it
// stopped, such as pending authentication, but a stopped session cannot make progress on its own.
// A session the daemon stopped and did not resume is reported apart, because its work did not end.
// A live session whose last turn failed reports failed, and turnFailed is true.
func monitorTargetState(info *session.Info) (state string, turnFailed bool) {
	badge := session.BadgeForInfo(info)
	if session.TurnFailedAttention(info, badge) {
		return monitorpkg.TargetStateFailed, true
	}
	if info.RestartPending() && badge == session.BadgeIdle {
		return string(session.BadgeWaiting), false
	}
	if info.Restart != nil && info.Restart.State == session.RestartStateInterrupted && badge != session.BadgeFailed &&
		badge != session.BadgeWaitingForInput {
		return monitorpkg.TargetStateInterrupted, false
	}
	if info.State == session.StateStopped && badge != session.BadgeFailed && info.Restart == nil &&
		badge != session.BadgeIdle &&
		badge != session.BadgeDone {
		return monitorpkg.TargetStateStopped, false
	}
	if info.State != session.StateStopped || badge != session.BadgeStopped {
		return string(badge), false
	}
	return monitorpkg.TargetStateStopped, false
}

func MonitorAttentionOccurrence(info *session.Info, badge session.Badge) string {
	settled := badge == session.BadgeIdle || badge == session.BadgeDone ||
		(badge == session.BadgeFailed && session.TurnFailedAttention(info, session.BadgeForInfo(info)))
	if info != nil && settled && info.LastSettledRevision > 0 {
		return fmt.Sprintf("%d:settled:%d", info.TranscriptEpoch, info.LastSettledRevision)
	}
	if session.EndedEarlyAttention(info, badge) {
		return fmt.Sprintf("%d:ended-early:%s", info.TranscriptEpoch, info.EndedEarlyTurnID)
	}
	if info != nil && badge == session.BadgeNeedsAttention && info.AttentionRevision > 0 {
		return fmt.Sprintf("%d:attention:%d", info.TranscriptEpoch, info.AttentionRevision)
	}
	return ""
}
