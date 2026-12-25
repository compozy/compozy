package daemon

import (
	"context"
	"errors"
	"fmt"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensionmcp"
	"github.com/compozy/compozy/internal/store"
)

const extensionRemovalStatusRemoved = "removed"

// removeInstalledExtension holds the package lock across attachment selection and compensation.
func (s *daemonExtensionService) removeInstalledExtension(
	ctx context.Context, name string, actor actorpkg.Context, workspaceID string, permanent bool,
) (contract.ManagedExtensionRemovePayload, error) {
	var item contract.ManagedExtensionRemovePayload
	err := s.lifecycle.withPackageMutation(ctx, []string{name}, func() error {
		var err error
		item, err = s.removeInstalledExtensionLocked(ctx, name, actor, workspaceID, permanent)
		return err
	})
	return item, err
}

// Missing attachments authorize orphan recovery only with explicit operator-global intent.
func (s *daemonExtensionService) removeInstalledExtensionLocked(
	ctx context.Context, name string, actor actorpkg.Context, workspaceID string, permanent bool,
) (contract.ManagedExtensionRemovePayload, error) {
	profileID := actor.ReadScope.ProfileID
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	attachments, err := s.registry.Installations(ctx, name)
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	if permanent {
		if err := s.validatePermanentRemoval(name, len(attachments)); err != nil {
			return contract.ManagedExtensionRemovePayload{}, err
		}
	}
	if len(attachments) == 0 && actor.Scope.Operator && workspaceID == "" {
		return s.removeManagedExtensionLocked(
			ctx, name, actor, extensionpkg.GlobalInstanceKey(name), true, permanent,
		)
	}
	selected, err := s.registry.ResolveInstallation(ctx, name, extensionpkg.InstallationScope{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	if !actor.Scope.Operator && (selected.Scope.ProfileID != profileID ||
		selected.Scope.WorkspaceID != actor.Scope.WorkspaceID) {
		return contract.ManagedExtensionRemovePayload{}, extensionpkg.ErrExtensionWorkspaceDenied
	}
	if err := s.guardDependencyInUse(
		ctx, name, "", &selected.Scope, extensionpkg.DependencyForced(ctx),
	); err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	key := extensionpkg.InstanceKey{
		Name:        name,
		ProfileID:   selected.Scope.ProfileID,
		WorkspaceID: selected.Scope.WorkspaceID,
	}
	if len(attachments) == 1 {
		return s.removeManagedExtensionLocked(ctx, name, actor, key, false, permanent)
	}
	return s.detachInstalledExtension(ctx, name, actor, selected.Scope)
}

// validatePermanentRemoval refuses permanent removal before any state changes, including secret retirement.
// The row must be a bundled built-in. Other installations would make the call a detach, so it is refused
// rather than silently leaving the built-in in place without a tombstone.
func (s *daemonExtensionService) validatePermanentRemoval(name string, attachmentCount int) error {
	info, err := s.registry.Get(name)
	if err != nil {
		return err
	}
	if err := extensionpkg.RequireBuiltinForPermanentRemoval(info); err != nil {
		return err
	}
	if attachmentCount > 1 {
		return fmt.Errorf("daemon: permanently remove %q: %w", name, extensionpkg.ErrExtensionBuiltinAttached)
	}
	return nil
}

// Detaching one scope keeps the shared package and compensates failed publication.
func (s *daemonExtensionService) detachInstalledExtension(
	ctx context.Context, name string, actor actorpkg.Context, scope extensionpkg.InstallationScope,
) (contract.ManagedExtensionRemovePayload, error) {
	info, err := s.registry.Get(name)
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	path, err := extensionpkg.InstalledExtensionDir(info)
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	snapshot, err := s.registry.SnapshotRemovalState(ctx, name)
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	allocations, err := s.snapshotMCPAllocations(
		ctx,
		extensionpkg.GlobalInstanceKey(name),
		extensionMCPPackageAllocations,
	)
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	if err := s.registry.DetachInstallation(ctx, name, scope); err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	if err := s.reloadExtensions(ctx, name); err != nil {
		return contract.ManagedExtensionRemovePayload{}, s.rollbackInstalledDetach(
			ctx,
			name,
			snapshot,
			allocations,
			err,
		)
	}
	if err := s.retireDetachedMCPAllocations(ctx, name, actor, scope.WorkspaceID); err != nil {
		return contract.ManagedExtensionRemovePayload{}, s.rollbackInstalledDetach(
			ctx,
			name,
			snapshot,
			allocations,
			err,
		)
	}
	s.evictExtensionMCPHealth(name, scope.WorkspaceID)
	return contract.ManagedExtensionRemovePayload{Name: name, Path: path, Status: extensionRemovalStatusRemoved},
		s.paletteNotifier.NotifyExtensionChanged(ctx, scope.WorkspaceID, name)
}

// retireDetachedMCPAllocations keeps reservations still reachable through another attachment.
func (s *daemonExtensionService) retireDetachedMCPAllocations(
	ctx context.Context, name string, actor actorpkg.Context, workspaceID string,
) error {
	summary, err := s.extensionRemovalSummary(actor, name, workspaceID)
	if err != nil {
		return err
	}
	if s.mcpAllocations == nil {
		if s.eventWriter == nil {
			return nil
		}
		return s.eventWriter.WriteEventSummary(ctx, summary)
	}
	records, err := s.mcpAllocations.ListAll(ctx)
	if err != nil {
		return err
	}
	var retired []extensionmcp.Target
	for _, record := range records {
		if record.Extension != name {
			continue
		}
		installation, err := s.registry.ResolveInstallation(ctx, name, extensionpkg.InstallationScope{
			ProfileID: record.ProfileID, WorkspaceID: record.WorkspaceID,
		})
		if err != nil && !errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			return err
		}
		if err != nil || installation.Scope.WorkspaceID != record.WorkspaceID {
			retired = append(retired, record.Target)
		}
	}
	return s.mcpAllocations.RetireTargets(ctx, retired, summary)
}

// Attachment restoration precedes runtime publication and MCP allocation restoration.
func (s *daemonExtensionService) rollbackInstalledDetach(
	ctx context.Context, name string, snapshot extensionpkg.RemovalState,
	allocations *extensionMCPAllocationSnapshot, cause error,
) error {
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), extensionLifecycleRollbackTimeout)
	defer cancel()
	if err := s.registry.RestoreRemovalState(rollbackCtx, name, snapshot); err != nil {
		return errors.Join(cause, err)
	}
	if err := s.reloadExtensions(rollbackCtx, name); err != nil {
		return errors.Join(cause, err)
	}
	allocationCtx, cancelAllocation := context.WithTimeout(
		context.WithoutCancel(ctx),
		extensionLifecycleRollbackTimeout,
	)
	defer cancelAllocation()
	return errors.Join(cause, s.rollbackExtensionMCPAllocations(allocationCtx, allocations))
}

// Orphan removal retires all package reservations atomically rather than only the global cell.
func (s *daemonExtensionService) deleteRemovedExtensionMCPAllocations(
	ctx context.Context,
	name string,
	key extensionpkg.InstanceKey,
	orphan bool,
) error {
	if s.mcpAllocations == nil {
		return nil
	}
	if !orphan {
		return s.mcpAllocations.DeleteWorkspace(ctx, name, key.WorkspaceID)
	}
	records, err := s.mcpAllocations.ListAll(ctx)
	if err != nil {
		return err
	}
	var targets []extensionmcp.Target
	for _, record := range records {
		if record.Extension == name {
			targets = append(targets, record.Target)
		}
	}
	return s.mcpAllocations.DeleteTargets(ctx, targets)
}
