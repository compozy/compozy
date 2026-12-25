package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

func (s *daemonExtensionService) Dev(
	ctx context.Context,
	req contract.DevLinkExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if err := s.checkReady(); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := validateExtensionWriteActor(actor); err != nil {
		return contract.ExtensionPayload{}, err
	}
	workspaceID, err := s.developmentWorkspaceID(ctx, actor)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	runtime, err := s.devRuntime()
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	generation, err := runtime.InspectDevelopmentGeneration(ctx, workspaceID, req.OriginPath, req.GenerationHash)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	key := extensionpkg.InstanceKey{Name: generation.Name, WorkspaceID: workspaceID}
	var item contract.ExtensionPayload
	profile, err := s.extensionReadProfile(ctx, actor)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	err = s.lifecycle.withInstance(ctx, key, func() error {
		return s.linkDevelopmentExtension(ctx, runtime, key, generation, actor, profile, &item)
	})
	return item, err
}

func (s *daemonExtensionService) linkDevelopmentExtension(
	ctx context.Context,
	runtime extensionDevRuntime,
	key extensionpkg.InstanceKey,
	generation extensionpkg.DevelopmentGeneration,
	actor actorpkg.Context,
	profile extensionpkg.ProfileLens,
	item *contract.ExtensionPayload,
) error {
	snapshot, err := s.snapshotDevLink(key)
	if err != nil {
		return err
	}
	allocations, err := s.snapshotMCPAllocations(ctx, key, extensionMCPWorkspaceAllocations)
	if err != nil {
		return err
	}
	_, err = runtime.StageDevelopmentLink(ctx, key, generation.OriginPath, generation.GenerationHash)
	if err != nil {
		return err
	}
	extension, err := runtime.ActivateDevelopmentLink(ctx, key)
	if err != nil {
		return s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	if err := s.syncExtensionConsumers(ctx, key.Name); err != nil {
		return s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	*item, err = s.payloadFromExtension(ctx, extension, profile)
	if err != nil {
		return s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	events := make([]extensionpkg.LifecycleEvent, 0, 2)
	events = append(events, extensionpkg.LifecycleEvent{
		Type: eventspkg.ExtensionDevLinked, ExtensionName: item.Name,
		WorkspaceID: item.WorkspaceID, ExtensionGeneration: item.GenerationHash,
	})
	if err := s.recordCanonicalExtensionLifecycleEvents(ctx, actor, events...); err != nil {
		return s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	return nil
}

func (s *daemonExtensionService) ReloadDev(
	ctx context.Context,
	name string,
	req contract.ReloadExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if err := s.checkReady(); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := validateExtensionWriteActor(actor); err != nil {
		return contract.ExtensionPayload{}, err
	}
	workspaceID, err := s.developmentWorkspaceID(ctx, actor)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	runtime, err := s.devRuntime()
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	key := extensionpkg.InstanceKey{Name: name, WorkspaceID: workspaceID}
	var item contract.ExtensionPayload
	err = s.lifecycle.withInstance(ctx, key, func() error {
		var reloadErr error
		item, reloadErr = s.reloadDevLocked(ctx, runtime, key, req, actor)
		return reloadErr
	})
	return item, err
}

func (s *daemonExtensionService) reloadDevLocked(
	ctx context.Context,
	runtime extensionDevRuntime,
	key extensionpkg.InstanceKey,
	req contract.ReloadExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	snapshot, err := s.snapshotDevLink(key)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	if snapshot == nil {
		return contract.ExtensionPayload{}, fmt.Errorf("%w: %s", extensionpkg.ErrExtensionNotDevLinked, key.Name)
	}
	generation, err := s.inspectDevReloadCandidate(ctx, runtime, key, snapshot, req)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	return s.applyDevReload(ctx, runtime, key, snapshot, generation, actor)
}

func (s *daemonExtensionService) inspectDevReloadCandidate(
	ctx context.Context,
	runtime extensionDevRuntime,
	key extensionpkg.InstanceKey,
	snapshot *extensionpkg.DevLink,
	req contract.ReloadExtensionRequest,
) (extensionpkg.DevelopmentGeneration, error) {
	generation, err := runtime.InspectDevelopmentGeneration(
		ctx,
		key.WorkspaceID,
		snapshot.OriginPath,
		req.GenerationHash,
	)
	if err != nil {
		return extensionpkg.DevelopmentGeneration{}, err
	}
	if generation.Name != strings.TrimSpace(key.Name) {
		return extensionpkg.DevelopmentGeneration{}, fmt.Errorf(
			"%w: generation manifest name %q does not match %q",
			extensionpkg.ErrExtensionGenerationInvalid,
			generation.Name,
			strings.TrimSpace(key.Name),
		)
	}
	return generation, nil
}

func (s *daemonExtensionService) applyDevReload(
	ctx context.Context,
	runtime extensionDevRuntime,
	key extensionpkg.InstanceKey,
	snapshot *extensionpkg.DevLink,
	generation extensionpkg.DevelopmentGeneration,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	allocations, err := s.snapshotMCPAllocations(ctx, key, extensionMCPWorkspaceAllocations)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	ext, err := runtime.ReloadExtension(ctx, key, generation.GenerationHash)
	if err != nil {
		eventErr := s.recordCanonicalExtensionLifecycleEvent(ctx, actor, extensionpkg.LifecycleEvent{
			Type: eventspkg.ExtensionReloadFailed, ExtensionName: key.Name,
			WorkspaceID: key.WorkspaceID, ExtensionGeneration: generation.GenerationHash,
		})
		return contract.ExtensionPayload{}, errors.Join(err, eventErr)
	}
	if err := s.syncExtensionConsumers(ctx, key.Name); err != nil {
		return contract.ExtensionPayload{}, s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	profile, err := s.extensionReadProfile(ctx, actor)
	if err != nil {
		return contract.ExtensionPayload{}, s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	item, err := s.payloadFromExtension(ctx, ext, profile)
	if err != nil {
		return contract.ExtensionPayload{}, s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	if err := s.recordDevReloadEvents(ctx, actor, key, item.GenerationHash); err != nil {
		return contract.ExtensionPayload{}, s.rollbackDevLifecycle(ctx, runtime, key, snapshot, allocations, err)
	}
	s.evictExtensionMCPHealth(key.Name, key.WorkspaceID)
	return item, nil
}

func (s *daemonExtensionService) recordDevReloadEvents(
	ctx context.Context,
	actor actorpkg.Context,
	key extensionpkg.InstanceKey,
	generationHash string,
) error {
	events := make([]extensionpkg.LifecycleEvent, 0, 2)
	events = append(events, extensionpkg.LifecycleEvent{
		Type: eventspkg.ExtensionReloadCompleted, ExtensionName: key.Name,
		WorkspaceID: key.WorkspaceID, ExtensionGeneration: generationHash,
	})
	return s.recordCanonicalExtensionLifecycleEvents(ctx, actor, events...)
}

func (s *daemonExtensionService) ExtensionLogs(
	ctx context.Context,
	name string,
	after int64,
	streamEpoch string,
	actor actorpkg.Context,
) (contract.ExtensionLogsResponse, error) {
	if err := s.checkReady(); err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	if err := ctx.Err(); err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	if err := actor.Validate(); err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	if !actor.Authority.Read {
		return contract.ExtensionLogsResponse{}, actorpkg.ErrPermissionDenied
	}
	workspaceID, err := s.scopedDevelopmentWorkspaceID(ctx, actor)
	if err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	profile, err := s.extensionReadProfile(ctx, actor)
	if err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	if !actor.Scope.Operator && workspaceID == "" {
		return contract.ExtensionLogsResponse{}, extensionpkg.ErrExtensionWorkspaceDenied
	}
	runtime, err := s.devRuntime()
	if err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	cursor := extensionpkg.ExtensionLogCursor{Sequence: after, StreamEpoch: strings.TrimSpace(streamEpoch)}
	snapshot, err := runtime.Logs(extensionpkg.ProfileInstanceKey(name, profile.ID, workspaceID), cursor)
	if errors.Is(err, extensionpkg.ErrExtensionNotDevLinked) && workspaceID != "" && actor.Scope.Operator {
		// Global and bundled runtimes share stderr across workspaces in the profile.
		// Only an operator can read that stream when there is no workspace-owned instance.
		snapshot, err = runtime.Logs(extensionpkg.ProfileInstanceKey(name, profile.ID, ""), cursor)
	}
	if err != nil {
		return contract.ExtensionLogsResponse{}, err
	}
	payloads := make([]contract.ExtensionLogPayload, 0, len(snapshot.Entries))
	for _, entry := range snapshot.Entries {
		payloads = append(payloads, contract.ExtensionLogPayload{
			Sequence:       entry.Sequence,
			Timestamp:      entry.Timestamp,
			Message:        entry.Message,
			GenerationHash: entry.GenerationHash,
			StreamEpoch:    entry.StreamEpoch,
		})
	}
	return contract.ExtensionLogsResponse{Logs: payloads, StreamEpoch: snapshot.StreamEpoch}, nil
}

func (s *daemonExtensionService) ListScoped(
	ctx context.Context,
	actor actorpkg.Context,
) ([]contract.ExtensionPayload, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := actor.Validate(); err != nil {
		return nil, err
	}
	if !actor.Authority.Read {
		return nil, actorpkg.ErrPermissionDenied
	}
	runtime, err := s.devRuntime()
	if err != nil {
		return nil, err
	}
	workspaceID, err := s.scopedDevelopmentWorkspaceID(ctx, actor)
	if err != nil {
		return nil, err
	}
	profile, err := s.extensionReadProfile(ctx, actor)
	if err != nil {
		return nil, err
	}
	infos := runtime.ListForWorkspace(workspaceID)
	items := make([]contract.ExtensionPayload, 0, len(infos))
	for infoIndex := range infos {
		key := extensionpkg.InstanceKey{
			Name:        infos[infoIndex].Name,
			WorkspaceID: workspaceID,
		}
		ext, getErr := s.projectExtensionReadProfile(ctx, runtime, key, profile)
		if errors.Is(getErr, extensionpkg.ErrExtensionNotFound) {
			continue
		}
		if getErr != nil {
			return nil, getErr
		}
		item, payloadErr := s.payloadFromExtension(ctx, ext, profile)
		if payloadErr != nil {
			return nil, payloadErr
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *daemonExtensionService) StatusScoped(
	ctx context.Context,
	name string,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if err := ctx.Err(); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := actor.Validate(); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if !actor.Authority.Read {
		return contract.ExtensionPayload{}, actorpkg.ErrPermissionDenied
	}
	runtime, err := s.devRuntime()
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	workspaceID, err := s.scopedDevelopmentWorkspaceID(ctx, actor)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	profile, err := s.extensionReadProfile(ctx, actor)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	ext, err := s.projectExtensionReadProfile(ctx, runtime, extensionpkg.InstanceKey{
		Name:        name,
		WorkspaceID: workspaceID,
	}, profile)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	return s.payloadFromExtension(ctx, ext, profile)
}

func (s *daemonExtensionService) devRuntime() (extensionDevRuntime, error) {
	runtime, ok := s.runtime.(extensionDevRuntime)
	if !ok || runtime == nil {
		return nil, errors.New("daemon: extension development runtime is unavailable")
	}
	return runtime, nil
}

func (s *daemonExtensionService) developmentWorkspaceID(
	ctx context.Context,
	actor actorpkg.Context,
) (string, error) {
	workspaceID, err := s.scopedDevelopmentWorkspaceID(ctx, actor)
	if err != nil {
		return "", err
	}
	if workspaceID == "" {
		return "", errors.New("daemon: a trusted workspace scope is required")
	}
	return workspaceID, nil
}

func (s *daemonExtensionService) scopedDevelopmentWorkspaceID(
	ctx context.Context,
	actor actorpkg.Context,
) (string, error) {
	workspaceRef := strings.TrimSpace(actor.Scope.WorkspaceID)
	if workspaceRef == "" {
		return "", nil
	}
	if s.workspaceResolver == nil {
		return "", errors.New("daemon: workspace resolver is required for workspace-scoped extensions")
	}
	resolved, err := s.workspaceResolver.Resolve(ctx, workspaceRef)
	if err != nil {
		return "", fmt.Errorf("daemon: resolve extension workspace %q: %w", workspaceRef, err)
	}
	workspaceID := strings.TrimSpace(resolved.ID)
	if workspaceID == "" {
		return "", fmt.Errorf("daemon: resolved extension workspace %q has no stable registration ID", workspaceRef)
	}
	return workspaceID, nil
}
