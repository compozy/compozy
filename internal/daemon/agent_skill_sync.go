package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"

	"github.com/compozy/compozy/internal/resources"

	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
)

type agentSkillSourceSyncerDeps struct {
	raw            resources.RawStore
	agentStore     resources.Store[compozyconfig.AgentDef]
	agentCodec     resources.KindCodec[compozyconfig.AgentDef]
	agentProjector resources.TypedProjector[compozyconfig.AgentDef]
	soulStore      resources.Store[soul.ResourceSpec]
	soulCodec      resources.KindCodec[soul.ResourceSpec]
	heartbeatStore resources.Store[heartbeat.ResourceSpec]
	heartbeatCodec resources.KindCodec[heartbeat.ResourceSpec]
	skillStore     resources.Store[skillspkg.SkillResourceSpec]
	skillCodec     resources.KindCodec[skillspkg.SkillResourceSpec]
	skillProjector resources.TypedProjector[skillspkg.SkillResourceSpec]
	mcpStore       resources.Store[compozyconfig.MCPServer]
	mcpCodec       resources.KindCodec[compozyconfig.MCPServer]
	actor          resources.MutationActor
	logger         *slog.Logger
	trigger        func(context.Context, resources.ResourceKind, resources.ReconcileReason) error
	providers      []agentSkillDeclarationProvider
	held           *heldSourceTracker
}

func newAgentSkillSourceSyncer(deps agentSkillSourceSyncerDeps) *agentSkillSourceSyncer {
	if deps.raw == nil || deps.agentStore == nil || deps.agentCodec == nil ||
		deps.soulStore == nil || deps.soulCodec == nil ||
		deps.heartbeatStore == nil || deps.heartbeatCodec == nil ||
		deps.skillStore == nil || deps.skillCodec == nil || deps.mcpStore == nil || deps.mcpCodec == nil {
		return nil
	}
	if deps.logger == nil {
		deps.logger = slog.Default()
	}
	return &agentSkillSourceSyncer{
		raw:            deps.raw,
		agentStore:     deps.agentStore,
		agentCodec:     deps.agentCodec,
		agentProjector: deps.agentProjector,
		soulStore:      deps.soulStore,
		soulCodec:      deps.soulCodec,
		heartbeatStore: deps.heartbeatStore,
		heartbeatCodec: deps.heartbeatCodec,
		skillStore:     deps.skillStore,
		skillCodec:     deps.skillCodec,
		skillProjector: deps.skillProjector,
		mcpStore:       deps.mcpStore,
		mcpCodec:       deps.mcpCodec,
		actor:          deps.actor,
		logger:         deps.logger,
		trigger:        deps.trigger,
		providers:      append([]agentSkillDeclarationProvider(nil), deps.providers...),
		held:           deps.held,
	}
}

func agentSkillSyncActor() resources.MutationActor {
	return resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   skillspkg.ManagedSkillResourceSourceID,
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   skillspkg.ManagedSkillResourceSourceID,
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}
}

func (s *agentSkillSourceSyncer) Sync(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("daemon: agent/skill sync context is required")
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	started := time.Now()
	desired, projectionErr := s.desiredResources(ctx)
	if projectionErr != nil && !isExtensionProjectionError(projectionErr) {
		return projectionErr
	}
	changes, err := s.syncIndexedAgentSkillResources(ctx, desired)
	if err != nil {
		return errors.Join(err, projectionErr)
	}
	if err := s.triggerAgentSkillChanges(ctx, changes); err != nil {
		return errors.Join(err, projectionErr)
	}
	s.logger.InfoContext(
		ctx, "daemon: agents and skills published",
		"duration_ms", time.Since(started).Milliseconds(),
		"agents", len(desired.agents), "skills", len(desired.skills), "held", len(desired.held),
	)
	return projectionErr
}

type agentSkillSyncChanges struct {
	agents     bool
	souls      bool
	heartbeats bool
	skills     bool
	mcpServers bool
}

func (s *agentSkillSourceSyncer) syncIndexedAgentSkillResources(
	ctx context.Context,
	desired indexedAgentSkillResources,
) (agentSkillSyncChanges, error) {
	var changes agentSkillSyncChanges
	s.stageAgentTransientSpecs(desired.agents)
	var err error
	changes.agents, err = s.syncAgents(ctx, desired.agents, desired.held)
	if err != nil {
		return agentSkillSyncChanges{}, err
	}
	if err := s.projectAgents(ctx); err != nil {
		return agentSkillSyncChanges{}, err
	}
	changes.souls, err = s.syncSouls(ctx, desired.souls, desired.held)
	if err != nil {
		return agentSkillSyncChanges{}, err
	}
	changes.heartbeats, err = s.syncHeartbeats(ctx, desired.heartbeats, desired.held)
	if err != nil {
		return agentSkillSyncChanges{}, err
	}
	changes.skills, err = s.syncSkills(ctx, desired.skills, desired.held)
	if err != nil {
		return agentSkillSyncChanges{}, err
	}
	if changes.skills {
		if err := s.projectSkills(ctx); err != nil {
			return agentSkillSyncChanges{}, err
		}
	}
	changes.mcpServers, err = s.syncMCPServers(ctx, desired.mcpServers, desired.held)
	if err != nil {
		return agentSkillSyncChanges{}, err
	}
	return changes, nil
}

func (s *agentSkillSourceSyncer) triggerAgentSkillChanges(
	ctx context.Context,
	changes agentSkillSyncChanges,
) error {
	if s.trigger == nil {
		return nil
	}
	for _, change := range []struct {
		changed bool
		kind    resources.ResourceKind
	}{
		{changed: changes.agents, kind: compozyconfig.AgentResourceKind},
		{changed: changes.souls, kind: soul.ResourceKind},
		{changed: changes.heartbeats, kind: heartbeat.ResourceKind},
		{changed: changes.skills, kind: skillspkg.SkillResourceKind},
		{changed: changes.mcpServers, kind: compozyconfig.MCPServerResourceKind},
	} {
		if change.changed {
			if err := s.trigger(ctx, change.kind, resources.ReconcileReasonWrite); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *agentSkillSourceSyncer) projectAgents(ctx context.Context) error {
	if s == nil || s.agentProjector == nil {
		return nil
	}
	records, err := s.agentStore.List(ctx, resourceReconcileActor(), resources.ResourceFilter{})
	if err != nil {
		return fmt.Errorf("daemon: list agent resources for projection: %w", err)
	}
	plan, err := s.agentProjector.Build(ctx, records)
	if err != nil {
		return fmt.Errorf("daemon: build agent resource projection: %w", err)
	}
	if err := s.agentProjector.Apply(ctx, plan); err != nil {
		return fmt.Errorf("daemon: apply agent resource projection: %w", err)
	}
	return nil
}

func (s *agentSkillSourceSyncer) SyncSkills(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("daemon: skill sync context is required")
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	desired, projectionErr := s.desiredResources(ctx)
	if projectionErr != nil && !isExtensionProjectionError(projectionErr) {
		return projectionErr
	}
	skillChanged, err := s.syncSkills(ctx, desired.skills, desired.held)
	if err != nil {
		return err
	}
	if err := s.projectSkills(ctx); err != nil {
		return err
	}
	if skillChanged && s.trigger != nil {
		if err := s.trigger(ctx, skillspkg.SkillResourceKind, resources.ReconcileReasonWrite); err != nil {
			return err
		}
	}
	return projectionErr
}

func (s *agentSkillSourceSyncer) projectSkills(ctx context.Context) error {
	if s == nil || s.skillProjector == nil {
		return nil
	}
	records, err := s.skillStore.List(ctx, resourceReconcileActor(), resources.ResourceFilter{})
	if err != nil {
		return fmt.Errorf("daemon: list skill resources for projection: %w", err)
	}
	plan, err := s.skillProjector.Build(ctx, records)
	if err != nil {
		return fmt.Errorf("daemon: build skill resource projection: %w", err)
	}
	if err := s.skillProjector.Apply(ctx, plan); err != nil {
		return fmt.Errorf("daemon: apply skill resource projection: %w", err)
	}
	return nil
}
