package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/situation"
)

func (d *Daemon) buildSituationContext(state *bootState) *situation.Service {
	return situation.NewService(situation.Deps{
		Creator: func(ctx context.Context, info *session.Info) *contract.SessionStartedBy {
			return core.AgentSessionCreator(ctx, info, state.accessPolicy)
		},
		ContextUsage: instanceContextObservation(state),
		CompactionBoundary: func(ctx context.Context, id string) (*int64, error) {
			reader, ok := state.sessions.(interface {
				CompletedCompactionBoundary(context.Context, string) (*int64, error)
			})
			if !ok {
				return nil, nil
			}
			return reader.CompletedCompactionBoundary(ctx, id)
		},
		Subagents: func() situation.SubagentProvider {
			provider, ok := state.registry.(situation.SubagentProvider)
			if !ok {
				return nil
			}
			return provider
		},
		Now:      d.now,
		Timezone: state.userTimezone,
		WorkspaceResolverFunc: func() situation.WorkspaceResolver {
			return state.workspaceResolver
		},
		AgentResolverFunc: func() situation.AgentResolver {
			return agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
				soul:      state.soulCatalog,
				heartbeat: state.heartbeatCatalog,
			})
		},
		SkillRegistryFunc: func() situation.SkillRegistry {
			if state.skillsRegistry == nil {
				return nil
			}
			return state.skillsRegistry
		},
		ExecutionStoreFunc: func() situation.ExecutionStore {
			if store, ok := state.registry.(situation.ExecutionStore); ok {
				return store
			}
			return nil
		},
		SoulSnapshotsFunc: func() situation.SoulSnapshotStore {
			return soulSnapshotStoreDependency(state.registry)
		},
		SpawnAllowanceFunc: func() situation.SpawnAllowanceResolver {
			resolver, ok := state.sessions.(situation.SpawnAllowanceResolver)
			if !ok {
				return nil
			}
			return resolver
		},
		SpawnMaxChildren: state.cfg.Session.Spawn.MaxChildren,
	})
}
