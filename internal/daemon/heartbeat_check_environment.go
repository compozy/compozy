package daemon

import (
	"context"
	"log/slog"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type checkWorkspaceReader interface {
	ListWorkspaces(context.Context) ([]workspacepkg.Workspace, error)
}

type instanceCheckEnvironment struct {
	beforeTurn        func(context.Context, string) error
	sourceExtensions  source.ExtensionPoller
	sourceConfig      compozyconfig.HeartbeatSourcesConfig
	sourcePollOnce    sync.Once
	sourcePollSem     chan struct{}
	sourceNow         func() time.Time
	sourceMaxInterval time.Duration
	instanceDigestCollector
	definitions instanceDefinitions
	policies    heartbeat.PolicyResolver
	hooks       *hooksNotifier
	workspaces  checkWorkspaceReader
}

var _ heartbeat.CheckEnvironment = (*instanceCheckEnvironment)(nil)

func (e *instanceCheckEnvironment) ResolveCheck(ctx context.Context, id string) (heartbeat.CheckTarget, error) {
	instance, err := e.instances.Get(ctx, id)
	if err != nil {
		return heartbeat.CheckTarget{}, err
	}
	target := heartbeat.CheckTarget{Instance: instance}
	err = resolveInstanceCheckPolicy(ctx, e.definitions, e.policies, &target)
	if err != nil || target.Gate != "" {
		return target, err
	}
	if target.Scope.WorkspaceID == "" && target.Scope.Unrestricted {
		workspaces, err := e.workspaces.ListWorkspaces(ctx)
		if err != nil {
			return target, err
		}
		for _, workspace := range workspaces {
			if workspace.ArchivedAt == nil && !workspace.RootMissing {
				target.Scope.ReachableWorkspaces = append(target.Scope.ReachableWorkspaces, workspace.ID)
			}
		}
	}
	return target, nil
}

func (e *instanceCheckEnvironment) BeforeCheck(
	ctx context.Context,
	target *heartbeat.CheckTarget,
	source string,
) (string, error) {
	if !target.Preview && target.Instance.OwnerGeneration > 1 && e.beforeTurn != nil {
		if err := e.beforeTurn(ctx, target.Instance.ID); err != nil {
			return "", err
		}
	}
	reason, err := beforeInstanceCheck(ctx, e.hooks, target, source)
	if err != nil || reason != "" {
		return reason, err
	}
	if target.Preview {
		return "", nil
	}
	if err := e.notifyCheckInAuthority(ctx, target); err != nil {
		slog.WarnContext(ctx, "heartbeat.authority.notice_failed", "instance_id", target.Instance.ID, "error", err)
	}
	return "", nil
}

func (e *instanceCheckEnvironment) ReconcileSourcePolicy(ctx context.Context, target *heartbeat.CheckTarget) error {
	return e.instances.ClearRemovedSources(ctx, target.Instance.ID)
}
