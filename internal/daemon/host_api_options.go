package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/core"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
)

func buildHostAPIOptions(
	deps *extensionManagerDeps,
	capChecker *extensionpkg.CapabilityChecker,
	resourceStore resources.RawStore,
) []extensionpkg.HostAPIOption {
	opts := []extensionpkg.HostAPIOption{
		extensionpkg.WithHostAPIAutomationGetter(deps.Automation),
		extensionpkg.WithHostAPITaskManager(deps.Tasks),
		extensionpkg.WithHostAPITaskCatalogFilterMapper(core.ApplyTaskLoopCatalogFilters),
		extensionpkg.WithHostAPIModelCatalogService(deps.ModelCatalog),
		extensionpkg.WithHostAPICapabilityChecker(capChecker),
		extensionpkg.WithHostAPIWorkspaceResolver(deps.WorkspaceResolver),
		extensionpkg.WithHostAPIProfileReader(deps.Profiles),
		extensionpkg.WithHostAPIResourceStore(resourceStore),
		extensionpkg.WithHostAPIResourceCodecRegistry(deps.ResourceCodecs),
		extensionpkg.WithHostAPIResourceTrigger(deps.ResourceTrigger),
		extensionpkg.WithHostAPISoulAuthoring(deps.SoulAuthoring),
		extensionpkg.WithHostAPISoulRefresher(deps.SoulRefresher),
		extensionpkg.WithHostAPIHeartbeatAuthoring(deps.HeartbeatAuthor),
		extensionpkg.WithHostAPIHeartbeatStatus(deps.HeartbeatStatus),
		extensionpkg.WithHostAPIHeartbeatWake(deps.HeartbeatWake),
		extensionpkg.WithHostAPISessionHealth(deps.SessionHealth),
		extensionpkg.WithHostAPIHeartbeatWakeEvents(deps.WakeEvents),
		extensionpkg.WithHostAPIClarify(deps.Clarify),
		extensionpkg.WithHostAPIViewService(deps.CmdPalette),
	}
	if deps.ViewPatches != nil {
		opts = append(opts, extensionpkg.WithHostAPIViewPatchPublisher(deps.ViewPatches))
	}
	if deps.LoopRuns != nil {
		opts = append(opts, extensionpkg.WithHostAPILoopRunReader(deps.LoopRuns))
	}
	if deps.WorkspaceResolver != nil {
		gate := &loopSessionPolicyGate{
			profileNames:      deps.Profiles,
			workspaceResolver: deps.WorkspaceResolver,
		}
		opts = append(opts, extensionpkg.WithHostAPIVerdictRuntimePolicy(
			func(ctx context.Context, create *session.CreateOpts, agentName string) error {
				return gate.apply(ctx, create, agentName, nil)
			},
		))
	}
	return opts
}
