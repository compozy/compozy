package windowmanager

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

type terminalRetirementCommand struct{ ids map[string]bool }

func (terminalRetirementCommand) CommandID() CommandID { return CommandWindowNavigate }
func (terminalRetirementCommand) lifecycleRepair()     {}

// ReconcileTerminalWindows removes dead terminal references, including undo and reopen history.
func ReconcileTerminalWindows(snapshot Snapshot, live func(string) bool) (Snapshot, bool) {
	return reconcileWindows(snapshot, func(window Window) bool {
		if window.App != "terminal" || window.Route.Remote() {
			return true
		}
		if window.InstanceKey != nil && !live(*window.InstanceKey) {
			return false
		}
		id, bound := strings.CutPrefix(window.Route.Pathname, "/terminal/")
		return !bound || id == "" || live(id)
	})
}

// RetainTerminals keeps local windows whose terminal survived a daemon restart.
func (m *Manager) RetainTerminals(ctx context.Context, workspaceID WorkspaceID, keep map[string]bool) error {
	return m.reconcileTerminals(ctx, workspaceID, nil, keep)
}

// RetireTerminals removes matching bindings (all when ids is nil) without reversible close entries.
func (m *Manager) RetireTerminals(ctx context.Context, workspaceID WorkspaceID, ids map[string]bool) error {
	return m.reconcileTerminals(ctx, workspaceID, ids, nil)
}

func (m *Manager) reconcileTerminals(ctx context.Context, workspaceID WorkspaceID, ids, keep map[string]bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		snapshot, err := m.Snapshot(ctx, workspaceID)
		if err != nil {
			return err
		}
		if keep != nil {
			ids = map[string]bool{}
			ReconcileTerminalWindows(snapshot, func(id string) bool {
				if !keep[id] {
					ids[id] = true
				}
				return true
			})
		}
		if _, stale := ReconcileTerminalWindows(snapshot, survivingTerminals(ids)); !stale {
			return nil
		}
		_, err = m.Execute(ctx, CommandRequest{
			WorkspaceID: workspaceID, ExpectedRevision: snapshot.Revision,
			Actor: Actor{Kind: systemActorKind, ID: "terminal.retire"}, Origin: "terminal.retire",
			Payload: terminalRetirementCommand{ids: ids},
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrRevisionConflict) {
			return fmt.Errorf("retire terminal windows: %w", err)
		}
	}
}

// survivingTerminals keeps every terminal outside ids. A nil set keeps none.
func survivingTerminals(ids map[string]bool) func(string) bool {
	return func(id string) bool { return ids != nil && !ids[id] }
}

func (r *reducer) retireTerminalWindows(snapshot *Snapshot, ids map[string]bool) bool {
	reconciled, changed := ReconcileTerminalWindows(*snapshot, survivingTerminals(ids))
	if !changed {
		return false
	}
	for id, window := range snapshot.Windows {
		if _, exists := reconciled.Windows[id]; !exists {
			r.changes.window(id)
			r.changes.desktop(window.DesktopID)
		}
	}
	*snapshot = reconciled
	return true
}
