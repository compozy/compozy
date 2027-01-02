package daemon

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/telemetry"
	"go.opentelemetry.io/otel/metric"
)

func (d *Daemon) bootInstanceMoves(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	db, ok := state.registry.(*globaldb.GlobalDB)
	w := &state.runtimeWorkers
	if !ok || w.account == nil || w.computers == nil || w.remote == nil ||
		w.cloud == nil {
		return nil
	}
	moves := instancemove.New(ctx, instancemove.Options{
		State: newInstanceMoveState(state, db), Store: db.Instances(), Now: d.now,
		Cloud: remotehost.AgentMoveCloud{Host: w.remote, Client: w.cloud},
		Peer:  instancemove.Client{Bridge: w.computers},
		Local: w.moveComputer,
		Lookup: func(ctx context.Context, id string) (remoteproto.AccountComputer, error) {
			computer, err := w.computers.AccountComputer(ctx, remoteproto.ComputerID(id))
			if errors.Is(err, computers.ErrNotFound) {
				return computer, instancemove.ErrMissing
			}
			return computer, err
		},
		Config: func() instancemove.Config {
			cfg := state.currentConfig().Agents.AlwaysOn.Move
			return instancemove.Config{MaxPayloadBytes: cfg.MaxPayloadBytes, PhaseTimeout: cfg.PhaseTimeout}
		},
		Resolve: d.resolveInstanceMove(state),
		Moved:   d.instanceMovedHook(state),
		Phase: func(ctx context.Context, phase string) {
			counter, err := telemetry.Meter(telemetry.ScopeObserve).
				Int64Counter(telemetry.MetricMovePhases, metric.WithUnit("{phase}"))
			if err == nil {
				counter.Add(ctx, 1, metric.WithAttributes(telemetry.AttrMovePhase.String(phase)))
			}
		},
	})
	w.instanceMoves = moves
	cleanup.add(func(context.Context) error { moves.Close(); return nil })
	// Stop an obsolete generation before the scheduler can dispatch its first job.
	return moves.CompareGenerations(ctx)
}

// Recovery can create a main session. It needs the daemon listeners and the recovered monitors.
func recoverBootInstanceMoves(ctx context.Context, state *bootState) error {
	w := &state.runtimeWorkers
	moves := w.instanceMoves
	if moves == nil {
		return nil
	}
	if err := moves.Recover(ctx); err != nil {
		return err
	}
	moves.Run(w.moveReconnect)
	return nil
}

func (w *daemonRuntimeWorkers) moveComputer() instancemove.Computer {
	host := w.remote.Status()
	local := instancemove.Computer{ID: string(host.ComputerID), Name: host.Name}
	if user := w.account.Status(); user.State == account.SignedIn {
		local.AccountID, local.Plan = user.AccountID, user.Profile.Plan
	}
	return local
}

func (s *bootState) beforeMovedTurn(ctx context.Context, id string) error {
	if moves := s.runtimeWorkers.instanceMoves; moves != nil {
		return moves.BeforeTurn(ctx, id)
	}
	return nil
}

func (d *Daemon) instanceMovedHook(state *bootState) func(context.Context, *instancemove.Transfer) {
	lifecycle := newInstanceLifecycleHooks(state.hookDispatcher,
		instanceDefinitions{workspaces: state.workspaceResolver, profiles: state.profiles})
	return func(ctx context.Context, t *instancemove.Transfer) {
		if state.hookDispatcher == nil {
			return
		}
		_, err := lifecycle.DispatchAgentInstance(ctx, hooks.AgentInstancePayload{
			Event: hooks.HookAgentInstanceMoved, Timestamp: d.now(),
			ProfileID: t.Source.ProfileID, WorkspaceID: t.Source.WorkspaceID,
			AgentName: t.AgentName, State: nativeInstanceStateArchived,
			InstanceID: t.InstanceID, ActionID: t.MoveID, Reason: t.Target.ComputerID,
		})
		if err != nil {
			state.logger.WarnContext(ctx, "Agent move hook failed", "instance_id", t.InstanceID)
		}
	}
}

const moveProjectNotFound = "move_project_not_found"

func resolveInstanceMoveSource(ctx context.Context, state *bootState, t *instancemove.Transfer) error {
	instance, err := state.agentInstances.Store.Get(ctx, t.InstanceID)
	if err != nil || instance.ProfileID != t.Source.ProfileID || instance.WorkspaceID != t.Source.WorkspaceID ||
		instance.OwnerGeneration != t.Generation || instance.ArchivedAt != nil || instance.MovedToComputerID != "" {
		return &instancemove.Refusal{Code: instancemove.Lost}
	}
	if instance.PauseReason == "moving" || instance.PauseReason == "arriving" {
		return &instancemove.Refusal{Code: instancemove.InProgress}
	}
	if err := checkMoveAccess(ctx, state.runtimeWorkers.computers, t.Target.ComputerID); err != nil {
		return err
	}
	if t.Source.WorkspaceID == "" {
		return nil
	}
	key, err := moveRepository(ctx, state, t.Source.WorkspaceID)
	t.RepositoryKey = key
	return err
}

func (d *Daemon) resolveInstanceMove(state *bootState) func(context.Context, *instancemove.Transfer) error {
	resolve := d.sessionMoveTargetResolver(state)
	return func(ctx context.Context, t *instancemove.Transfer) error {
		if t.Source.ComputerID == state.runtimeWorkers.moveComputer().ID {
			return resolveInstanceMoveSource(ctx, state, t)
		}
		profile, err := resolveSessionMoveProfile(ctx, state.profiles, t.Target.ProfileID)
		if err != nil {
			return &instancemove.Refusal{Code: "move_profile_unavailable"}
		}
		t.Target.ProfileID = profile
		if t.Source.WorkspaceID == "" && t.Target.WorkspaceID == "" {
			return nil
		}
		missing := &instancemove.Refusal{Code: moveProjectNotFound}
		if t.Source.WorkspaceID == "" || t.RepositoryKey == "" || state.worktrees == nil ||
			state.workspaceResolver == nil {
			return missing
		}
		if t.Target.WorkspaceID != "" {
			key, err := moveRepository(ctx, state, t.Target.WorkspaceID)
			if err != nil || key != t.RepositoryKey {
				return missing
			}
			return nil
		}
		ws, _, err := resolve(ctx, t.RepositoryKey, profile)
		if err != nil {
			return missing
		}
		t.Target.WorkspaceID = ws.ID
		return nil
	}
}

func moveRepository(ctx context.Context, state *bootState, id string) (string, error) {
	missing := &instancemove.Refusal{Code: moveProjectNotFound}
	if state.workspaceResolver == nil || state.worktrees == nil {
		return "", missing
	}
	ws, err := state.workspaceResolver.ResolveRegistration(ctx, id)
	if err != nil || ws.ID != id || ws.ArchivedAt != nil || ws.RootMissing {
		return "", missing
	}
	key, err := state.worktrees.RepositoryKey(ctx, ws.RootDir)
	if err != nil || key == "" {
		return "", missing
	}
	return key, nil
}

func checkMoveAccess(ctx context.Context, registry *computers.Registry, id string) error {
	view, err := registry.Get(ctx, remoteproto.ComputerID(id))
	if view.Status == computers.Incompatible {
		return &instancemove.Refusal{Code: instancemove.Unsupported}
	}
	if err != nil || view.Status != computers.Connected {
		return &instancemove.Refusal{Code: instancemove.Unavailable}
	}
	scopes := []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeSettings, remoteproto.ScopeFilesW}
	for _, scope := range scopes {
		if !slices.Contains(view.Scopes, scope) {
			return &instancemove.Refusal{Code: "move_scope_missing"}
		}
	}
	return nil
}
