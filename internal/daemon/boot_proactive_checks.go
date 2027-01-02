package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func (d *Daemon) bootProactiveChecks(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	provider, ok := state.registry.(instanceRepositoryProvider)
	if !ok {
		return errors.New("daemon: proactive check repositories unavailable")
	}
	catalog := agentCatalogDependency(
		state.agentCatalog,
		agentSidecarCatalogs{soul: state.soulCatalog, heartbeat: state.heartbeatCatalog},
	)
	if catalog == nil {
		return errors.New("daemon: proactive policy resolver unavailable")
	}
	workspaces, ok := state.registry.(checkWorkspaceReader)
	if !ok {
		return errors.New("daemon: proactive workspace reader unavailable")
	}
	cfg, hb := state.cfg.Agents.AlwaysOn, state.cfg.Agents.Heartbeat
	environment := &instanceCheckEnvironment{
		beforeTurn:   state.beforeMovedTurn,
		sourceConfig: hb.Sources, sourceNow: d.now, sourceMaxInterval: hb.MaxInterval,
		instanceDigestCollector: instanceDigestCollector{
			instances: provider.Instances(), sessions: manager, monitors: state.sessionMonitors,
			workspaces: state.workspaceResolver, logger: state.logger,
		},
		definitions: instanceDefinitions{
			workspaces: state.workspaceResolver,
			profiles:   state.profiles,
			agents:     catalog,
			sessions:   manager,
		},
		policies:   catalog,
		hooks:      state.notifier,
		workspaces: workspaces,
	}
	bindNoticePolicy(state, environment, provider)
	if poller, ok := state.extensions.(source.ExtensionPoller); ok {
		environment.sourceExtensions = poller
		state.agentInstances.SourceExtensions = poller
	}
	records := newFollowUpService(state, provider.Instances())
	dispatcher := newInstanceTriageDispatcher(state, provider, manager)
	service, err := heartbeat.NewCheckService(ctx, provider.Instances(), environment, dispatcher, heartbeat.CheckConfig{
		ContentHeld:      contentHeldObserver(state, provider.Instances()),
		FollowUpChanged:  records.Changed,
		FollowUpTools:    state.toolRegistry,
		WakeSnoozes:      proposalWakeSweep(provider.Instances(), manager),
		AutoAcceptPerDay: cfg.AutoAcceptPerDay, QueueCap: state.cfg.Session.BusyInput.QueueCap,
		Sources:             hb.Sources,
		UnattendedTurnLimit: cfg.UnattendedTurnLimit,
		QuietBackoffCap:     hb.QuietBackoffCap,
		FatigueLimit:        hb.FatigueLimit,
		Enabled:             hb.Enabled,
		Interval:            hb.DefaultInterval,
		MinInterval:         hb.MinInterval,
		MaxInterval:         hb.MaxInterval,
		Retention:           hb.WakeEventRetention,
		Timeout:             cfg.TriageTimeout,
		MaxConcurrent:       hb.MaxConcurrentTriage,
		BatchSize:           hb.MaxWakesPerCycle,
		AgentSlotAvailable:  manager.AgentSlotAvailable,
	}, d.now)
	if err != nil {
		return fmt.Errorf("daemon: create proactive checks: %w", err)
	}
	manager.SetPickAdmission(func(sessionID, entryID string) session.PickAdmission {
		return globaldb.PickAdmission{Repo: provider.Instances(), SessionID: sessionID, EntryID: entryID,
			Resolve: environment.ResolveCheck, Limit: state.cfg.Agents.AlwaysOn.AutoAcceptPerDay}
	})
	bindInstanceReportActions(state, environment, provider)

	if err := bindProactiveChecks(ctx, state, service); err != nil {
		return err
	}
	cleanup.add(service.Shutdown)
	startMemoryUpkeep(ctx, state, cleanup, environment, records)
	return d.startRoutineSuggestions(ctx, state, cleanup, manager, provider)
}

// bindNoticePolicy reads the live daily limit and the local day of each agent.
func bindNoticePolicy(state *bootState, environment *instanceCheckEnvironment, provider instanceRepositoryProvider) {
	provider.SetNoticePolicy(func() int { return state.currentConfig().Agents.AlwaysOn.NoticesPerDay },
		func(ctx context.Context, id string) (*time.Location, error) {
			target, err := environment.ResolveCheck(ctx, id)
			if err != nil {
				return nil, err
			}
			return target.Policy.Preferences.DayLocation()
		})
}

func bindProactiveChecks(ctx context.Context, state *bootState, service *heartbeat.CheckService) error {
	service.SetPickHandler(func(ctx context.Context, picks []agentinstance.Pick) error {
		return state.agentInstances.AfterPicks(ctx, picks[0].InstanceID, picks)
	})
	service.SetPauseHandler(state.agentInstances.Service.ApplyPause)
	if err := service.Recover(ctx); err != nil {
		if ctx.Err() != nil {
			return errors.Join(err, service.Shutdown(context.WithoutCancel(ctx)))
		}
		// The checks retry on each maintenance tick, so one interrupted check does not stop the daemon.
		state.logger.Error("daemon: proactive check recovery failed; continuing without blocking boot", "error", err)
	}
	state.agentInstances.Checks = service
	state.agentInstances.CheckSettings = service
	bindCheckConfigRecovery(state, service)
	state.setProactiveChecks(service)
	return nil
}

func newInstanceTriageDispatcher(
	state *bootState, provider instanceRepositoryProvider, manager *session.Manager,
) *session.TriageDispatcher {
	return &session.TriageDispatcher{
		Manager:      manager,
		Authority:    provider.Instances(),
		Audit:        provider.Instances(),
		Reports:      provider.InstanceReports(),
		Dispositions: provider.Instances().TriageDispositions,
		MaxProposals: state.cfg.Agents.AlwaysOn.MaxProposals,
		StopTimeout:  state.cfg.Session.Supervision.StopGrace,
	}
}

func bindInstanceReportActions(
	state *bootState,
	environment *instanceCheckEnvironment,
	provider instanceRepositoryProvider,
) {
	state.agentInstances.PickActions = func(ctx context.Context, id string) ([]agentinstance.ActionSnapshot, error) {
		target, err := environment.ResolveCheck(ctx, id)
		if err != nil {
			return nil, err
		}
		hash, err := heartbeat.AuthorityDigest(
			target.Policy.Frontmatter.CheckIns,
			heartbeat.AuthorityActions(target.Policy.Frontmatter.Actions),
			target.ReadOnlyTools,
		)
		if err != nil {
			return nil, err
		}
		dir, err := filepath.EvalSymlinks(target.DefinitionDir)
		if err != nil {
			return nil, err
		}
		approved, err := provider.Instances().ApprovedAuthority(ctx, target.Instance.ProfileID, dir)
		if err != nil {
			return nil, err
		}
		if hash == "" || approved != hash {
			return nil, nil
		}
		actions := make([]agentinstance.ActionSnapshot, 0, len(target.Policy.Frontmatter.Actions))
		for _, a := range target.Policy.Frontmatter.Actions {
			actions = append(
				actions,
				agentinstance.ActionSnapshot{
					ID:           a.ID,
					Title:        a.Title,
					Instructions: a.Instructions,
					AutoAccept:   a.AutoAccept,
				},
			)
		}
		return actions, nil
	}
	state.agentInstances.ProjectReport = func(ctx context.Context, id string, report *agentinstance.Report) error {
		target, err := environment.ResolveCheck(ctx, id)
		if err != nil || target.DefinitionDir == "" {
			return provider.InstanceReports().
				ProjectPicks(ctx, report)
		}
		actions, err := state.agentInstances.PickActions(ctx, id)
		if err != nil {
			return err
		}
		return provider.InstanceReports().
			ProjectPicks(ctx, report, actions...)
	}
}

// currentProactiveChecks reads the service published while boot-time watchers may already run.
func (s *bootState) currentProactiveChecks() *heartbeat.CheckService {
	s.proactiveChecksMu.RLock()
	defer s.proactiveChecksMu.RUnlock()
	return s.runtimeWorkers.proactiveChecks
}

func (s *bootState) setProactiveChecks(service *heartbeat.CheckService) {
	s.proactiveChecksMu.Lock()
	defer s.proactiveChecksMu.Unlock()
	s.runtimeWorkers.proactiveChecks = service
}
