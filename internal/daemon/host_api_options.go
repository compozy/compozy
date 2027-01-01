package daemon

import (
	"context"

	"github.com/compozy/compozy/extensions/swarm"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type hostAPISessionAnnotationStore interface {
	CountLiveInstanceChildren(context.Context, string) (int64, error)
	ChildWorktreeOccupied(context.Context, string, string) (bool, error)
	ListSessions(context.Context, store.SessionListQuery) ([]store.SessionInfo, error)
	CompareAndSetSessionAnnotation(context.Context, store.SessionAnnotationUpdate) error
}

type hostAPIChildSessionManager interface {
	ListPage(context.Context, session.ListQuery) (session.ListPage, error)
	ValidateChildRuntime(context.Context, *session.CreateOpts) error
	ChildCeiling(context.Context, string) (*session.InstanceCeiling, error)
	CheckInstanceBudget(context.Context, string) error
	PublishSessionCatalogChanged(context.Context, string)
}

func buildHostAPIOptions(
	deps *extensionManagerDeps,
	capChecker *extensionpkg.CapabilityChecker,
	resourceStore resources.RawStore,
) []extensionpkg.HostAPIOption {
	opts := []extensionpkg.HostAPIOption{
		extensionpkg.WithHostAPIBrowser(func() extensionpkg.HostAPIBrowser {
			if deps.Browser == nil {
				return nil
			}
			return deps.Browser()
		}),
		extensionpkg.WithHostAPIAutomationGetter(deps.Automation),
		extensionpkg.WithHostAPILoopExecutions(deps.LoopExecutions),
		extensionpkg.WithHostAPIModelCatalogService(deps.ModelCatalog),
		extensionpkg.WithHostAPICapabilityChecker(capChecker),
		extensionpkg.WithHostAPIWorkspaceResolver(deps.WorkspaceResolver),
		extensionpkg.WithHostAPIWorkspaceRateScopes(swarm.Name),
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
		extensionpkg.WithHostAPIArchiveProcesses(deps.SessionProcesses),
		extensionpkg.WithHostAPIArchiveCaptureStore(deps.ArchiveCaptures),
		extensionpkg.WithHostAPIHeartbeatWakeEvents(deps.WakeEvents),
		extensionpkg.WithHostAPIClarify(deps.Clarify),
		extensionpkg.WithHostAPIViewService(deps.CmdPalette),
		extensionpkg.WithHostAPIPanelBadges(deps.PanelBadge),
		extensionpkg.WithHostAPIAssets(deps.HomePaths, deps.Registry),
	}
	if manager, ok := deps.Sessions.(hostAPIChildSessionManager); ok && deps.Annotations != nil {
		if deps.Worktrees != nil {
			opts = append(opts, extensionpkg.WithHostAPISessionChildren(deps.Annotations, manager, deps.Worktrees))
		} else {
			opts = append(opts, extensionpkg.WithHostAPISessionChildren(deps.Annotations, manager, nil))
		}
	}
	if deps.ViewPatches != nil {
		opts = append(opts, extensionpkg.WithHostAPIViewPatchPublisher(deps.ViewPatches))
	}
	if deps.LoopRuns != nil {
		opts = append(opts, extensionpkg.WithHostAPILoopRunReader(deps.LoopRuns))
	}
	if deps.WorkspaceResolver != nil {
		gate := newLoopSessionPolicyGate(deps)
		opts = append(opts, extensionpkg.WithHostAPIVerdictRuntimePolicy(
			func(ctx context.Context, create *session.CreateOpts, agentName string) error {
				return gate.apply(ctx, create, agentName, nil)
			},
		))
	}
	if deps.Worktrees != nil {
		opts = append(opts, extensionpkg.WithHostAPIWorktrees(deps.Worktrees, deps.Annotations))
	}
	return opts
}

// newLoopSessionPolicyGate builds the policy gate used by the verdict runtime
// policy.
//
// deps.Profiles is a typed pointer. Assigning a nil manager to the
// ProfileNameResolver interface field would produce a non-nil interface holding
// a nil receiver, so the nil check inside resolveProfileName would pass and the
// verdict policy would dereference a nil store. Only a wired manager becomes a
// resolver; otherwise the gate resolves no profile and a profile-dependent call
// fails with a named error instead of panicking.
func newLoopSessionPolicyGate(deps *extensionManagerDeps) *loopSessionPolicyGate {
	gate := &loopSessionPolicyGate{
		workspaceResolver: deps.WorkspaceResolver,
	}
	if deps.Profiles != nil {
		gate.profileNames = deps.Profiles
	}
	return gate
}
