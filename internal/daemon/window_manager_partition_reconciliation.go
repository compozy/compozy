package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// windowPartitionReconcileTimeout bounds the work on one layout, so a slow layout cannot use the
// time of the layouts after it.
const windowPartitionReconcileTimeout = 5 * time.Second

// errWindowPartitionsUnavailable reports a complete sweep in which only
// unavailable partitions failed.
var errWindowPartitionsUnavailable = errors.New("daemon: desktop partitions are unavailable")

// windowPartitionsUnavailableError matches errWindowPartitionsUnavailable and unwraps only to the
// errors of the layouts, because a transport classifies the failure by every one of its causes.
type windowPartitionsUnavailableError struct{ layouts []error }

func (e *windowPartitionsUnavailableError) Error() string {
	return errWindowPartitionsUnavailable.Error() + ": " + errors.Join(e.layouts...).Error()
}

func (e *windowPartitionsUnavailableError) Is(target error) bool {
	return target == errWindowPartitionsUnavailable
}

func (e *windowPartitionsUnavailableError) Unwrap() []error { return e.layouts }

// partitionKeys lists the stored window-manager keys of each workspace. It can name workspaces that
// are no longer registered.
func (r *windowManagerRegistry) partitionKeys(ctx context.Context) ([]clientstate.PartitionKeys, error) {
	if lister, ok := r.engine.(interface {
		PartitionKeys(context.Context, string) ([]clientstate.PartitionKeys, error)
	}); ok {
		return lister.PartitionKeys(ctx, windowManagerStateDomain)
	}
	workspaces, err := r.workspaces.List(ctx)
	if err != nil {
		return nil, err
	}
	ids := []clientstate.WorkspaceID{
		clientstate.WorkspaceID(windowmanager.GlobalDesktopWorkspaceID),
		clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID),
	}
	for _, workspace := range workspaces {
		ids = append(ids, clientstate.WorkspaceID(workspace.ID))
	}
	partitions := make([]clientstate.PartitionKeys, 0, len(ids))
	for _, id := range ids {
		entries, err := r.engine.List(ctx, id, windowManagerStateDomain)
		if errors.Is(err, clientstate.ErrWorkspaceNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("daemon: list desktop partitions in workspace %q: %w", id, err)
		}
		partition := clientstate.PartitionKeys{WorkspaceID: id}
		for _, entry := range entries {
			partition.Keys = append(partition.Keys, entry.Key)
		}
		partitions = append(partitions, partition)
	}
	return partitions, nil
}

type windowPartitionReconcileFunc func(context.Context, *windowmanager.Manager, windowmanager.WorkspaceID) error

// reconcilePartitions visits every stored layout, also after one of them failed. It stops early only
// when ctx ends or the layout store is closed. With skipFailed it logs the layouts that failed and
// reports success. Without it, the error matches errWindowPartitionsUnavailable when every failed
// layout is unavailable.
func (r *windowManagerRegistry) reconcilePartitions(
	ctx context.Context,
	skipFailed bool,
	reconcile windowPartitionReconcileFunc,
) error {
	partitions, err := r.desktopPartitions(ctx, "")
	if err != nil {
		return err
	}
	var failures []error
	onlyUnavailable := true
	for _, partition := range partitions {
		manager, err := r.For(partition.profileID)
		if errors.Is(err, errWindowManagerProfileDeleted) {
			continue
		}
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		err = reconcileWindowPartition(ctx, manager, windowmanager.WorkspaceID(partition.workspaceID), reconcile)
		if err == nil || errors.Is(err, windowmanager.ErrWorkspaceNotFound) {
			continue
		}
		err = fmt.Errorf("daemon: reconcile profile %q partition %q: %w",
			partition.profileID, partition.workspaceID, err)
		if ctx.Err() != nil || errors.Is(err, windowmanager.ErrClosed) || errors.Is(err, clientstate.ErrClosed) {
			return errors.Join(append(failures, err)...)
		}
		if skipFailed {
			r.logger.WarnContext(ctx, "window_manager.partition_reconciliation_skipped",
				"workspace_id", partition.workspaceID, "profile_id", partition.profileID, "error", err)
			continue
		}
		onlyUnavailable = onlyUnavailable &&
			(errors.Is(err, windowmanager.ErrUnavailable) || workspacepkg.IsRootUnavailable(err))
		failures = append(failures, err)
	}
	if len(failures) > 0 && onlyUnavailable {
		return &windowPartitionsUnavailableError{layouts: failures}
	}
	return errors.Join(failures...)
}

func reconcileWindowPartition(
	ctx context.Context,
	manager *windowmanager.Manager,
	partition windowmanager.WorkspaceID,
	reconcile windowPartitionReconcileFunc,
) error {
	partitionCtx, cancel := context.WithTimeout(ctx, windowPartitionReconcileTimeout)
	defer cancel()
	return reconcile(partitionCtx, manager, partition)
}

func (r *windowManagerRegistry) ReconcileUnregisteredWorkspace(ctx context.Context, workspaceID string) error {
	return r.reconcilePartitions(ctx, false, func(
		ctx context.Context,
		manager *windowmanager.Manager,
		partition windowmanager.WorkspaceID,
	) error {
		return manager.ReconcileUnregisteredWorkspace(ctx, partition, workspaceID)
	})
}

func (r *windowManagerRegistry) ReconcileStaleBindings(ctx context.Context) error {
	return r.reconcilePartitions(ctx, true, func(
		ctx context.Context,
		manager *windowmanager.Manager,
		partition windowmanager.WorkspaceID,
	) error {
		snapshot, err := manager.Snapshot(ctx, partition)
		if err != nil {
			return err
		}
		bindings := map[string]struct{}{}
		collect := func(window windowmanager.Window) {
			routes := append([]windowmanager.RouteIntent{window.Route}, window.NavStack...)
			for _, route := range routes {
				if route.Remote() {
					continue
				}
				var binding string
				if json.Unmarshal(route.Search["workspace"], &binding) == nil && binding != "" &&
					binding != workspaceaccess.UserSelector {
					bindings[binding] = struct{}{}
				}
			}
		}
		for _, window := range snapshot.Windows {
			collect(window)
		}
		for _, entry := range snapshot.ClosedEntries {
			for _, window := range entry.Windows {
				collect(window)
			}
		}
		for _, entries := range [][]windowmanager.HistoryEntry{snapshot.History.Undo, snapshot.History.Redo} {
			for _, entry := range entries {
				for _, state := range []windowmanager.State{entry.Before, entry.After} {
					for _, window := range state.Windows {
						collect(window)
					}
				}
			}
		}
		ids := make([]string, 0, len(bindings))
		for id := range bindings {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			err := r.authorizer.ResolveWorkspace(ctx, windowmanager.WorkspaceID(id))
			if err == nil {
				continue
			}
			if !errors.Is(err, windowmanager.ErrWorkspaceNotFound) {
				return err
			}
			if err := manager.ReconcileUnregisteredWorkspace(ctx, partition, id); err != nil {
				return err
			}
		}
		return nil
	})
}
