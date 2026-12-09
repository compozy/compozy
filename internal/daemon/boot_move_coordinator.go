package daemon

import (
	"context"
	"encoding/json/v2"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/store"
)

func (d *Daemon) bootMoveCoordinator(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	routes, ok := state.registry.(sessionmove.RouteStore)
	manager, managerOK := state.sessions.(*session.Manager)
	if !ok || !managerOK || state.sessionMoves == nil {
		return
	}
	workers := &state.runtimeWorkers
	peer := &sessionmove.Peer{Service: state.sessionMoves, Identity: func() sessionmove.Identity {
		var identity sessionmove.Identity
		if workers.account != nil {
			installation := workers.account.Status()
			if installation.State == account.SignedIn {
				identity.AccountID, identity.Plan = installation.AccountID, installation.Profile.Plan
			}
		}
		if workers.remote != nil {
			host := workers.remote.Status()
			identity.ComputerID, identity.Name = string(host.ComputerID), host.Name
		}
		return identity
	}}
	var bridge sessionmove.Bridge
	if workers.computers != nil {
		bridge = workers.computers
	}
	coordinator := sessionmove.New(ctx, peer, bridge, routes, state.cfg.Session.Move.PhaseTimeout, d.now, state.logger,
		func(ctx context.Context, sessionID string, progress contract.ComputerMoveProgress) {
			if manager.PublishMoveEvent(ctx, sessionID, events.SessionMoveProgress, "", progress) {
				return
			}
			raw, err := json.Marshal(progress)
			if err == nil {
				err = state.registry.WriteEventSummaries(ctx, []store.EventSummary{{
					ID: "move-progress:" + ulid.Make().String(), ProfileID: store.DefaultProfileID,
					Type: events.SessionMoveProgress, Outcome: string(events.OutcomeInfo),
					Summary: "Session move progress", Timestamp: d.now(),
					EventSummaryContentState: &store.EventSummaryContentState{Content: raw},
				}})
			}
			if err != nil {
				state.logger.WarnContext(
					ctx,
					"record controller move progress",
					"move_id",
					progress.MoveID,
					"error",
					err,
				)
			}
		})
	state.moveCoordinator = coordinator
	state.deps.MoveCoordinator = coordinator
	cleanup.add(func(context.Context) error { coordinator.Close(); return nil })
}
