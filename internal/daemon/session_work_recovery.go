package daemon

import (
	"context"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
)

const supervisedSilenceReason = "supervised_silence"

// installSupervisedWorkRecovery passes verified session identity to the execution service.
func installSupervisedWorkRecovery(state *bootState, executions *execution.Service) {
	if state == nil || executions == nil {
		return
	}
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return
	}
	manager.SetSupervisedWorkRecovery(func(ctx context.Context, info *session.Info, eventID string) error {
		if info == nil {
			return nil
		}
		principal, err := actorpkg.DeriveDaemonContext("session-supervision", supervisedSilenceReason)
		if err != nil {
			return err
		}
		reason := supervisedSilenceReason
		if trimmed := strings.TrimSpace(eventID); trimmed != "" {
			reason = supervisedSilenceReason + ":" + trimmed
		}
		_, err = executions.ReleaseSession(ctx, execution.SessionRelease{
			ReadScope:   actorpkg.ReadScope{ProfileID: info.ProfileID},
			WorkspaceID: info.WorkspaceID,
			SessionID:   info.ID,
			Reason:      reason,
		}, principal)
		return err
	})
}

// installBootSupervisedWorkRecovery makes execution lease release available before pending stop receipts replay.
func (d *Daemon) installBootSupervisedWorkRecovery(state *bootState) error {
	store, ok := loopRuntimeStoreForBoot(state)
	if !ok {
		return nil
	}
	options := []execution.Option{execution.WithStore(store)}
	if d.now != nil {
		options = append(options, execution.WithClock(d.now))
	}
	executions, err := execution.NewService(options...)
	if err != nil {
		return err
	}
	installSupervisedWorkRecovery(state, executions)
	return nil
}
