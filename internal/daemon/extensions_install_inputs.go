package daemon

import (
	"context"
	"errors"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

// Runs inside the lifecycle instance lock. Staging is already validated; no installed files change before Prepare.
func (s *daemonExtensionService) commitPreparedInstallWithInputs(
	ctx context.Context,
	prepared preparedDaemonExtensionInstall,
	req contract.InstallExtensionRequest,
	actor actorpkg.Context,
	event extensionpkg.LifecycleEvent,
	item *contract.ExtensionPayload,
) error {
	binder := extensionInputBinder{service: s}
	plan, err := binder.Prepare(
		ctx,
		prepared.target.key(prepared.name),
		prepared.target.profile,
		prepared.manifest,
		req.Inputs,
	)
	if err != nil {
		return err
	}
	allocations, err := s.prepareInstallMCPAllocations(ctx, prepared)
	if err != nil {
		return err
	}
	if err := s.commitPreparedInstall(ctx, prepared, actor, event, item, plan, req.Enable); err != nil {
		return errors.Join(err, binder.Rollback(ctx, plan), s.rollbackInstallMCPAllocations(ctx, allocations))
	}
	if req.Enable {
		if err := s.enableInstalledExtension(ctx, prepared, req, actor, item); err != nil {
			return errors.Join(
				s.rollbackFailedInstall(ctx, prepared.name, err, plan),
				s.rollbackInstallMCPAllocations(ctx, allocations),
			)
		}
		return nil
	}
	return nil
}
