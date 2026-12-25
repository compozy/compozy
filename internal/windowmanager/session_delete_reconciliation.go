package windowmanager

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// sessionDeletionCommand is deliberately private: session deletion is a
// lifecycle reconciliation, not a client-facing window-manager command.
type sessionDeletionCommand struct {
	sessionIDs map[string]bool
}

func (sessionDeletionCommand) CommandID() CommandID { return CommandWindowNavigate }
func (sessionDeletionCommand) lifecycleRepair()     {}

// ReconcileDeletedSessions retargets open windows to Sessions and clears reopenable entries for all
// deleted sessions in one commit. A layout that refers to none of them stays unchanged.
func (m *Manager) ReconcileDeletedSessions(
	ctx context.Context,
	workspaceID WorkspaceID,
	sessionIDs []string,
) error {
	if m == nil {
		return errors.New("window manager is required")
	}
	if ctx == nil {
		return errors.New("window manager session reconciliation context is required")
	}
	targets := make(map[string]bool, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		if target := strings.TrimSpace(sessionID); target != "" {
			targets[target] = true
		}
	}
	if len(targets) == 0 {
		return fmt.Errorf("window manager session reconciliation id is required: %w", ErrInvalidCommand)
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		snapshot, err := m.Snapshot(ctx, workspaceID)
		if err != nil {
			return fmt.Errorf("load workspace %q for deleted sessions: %w", workspaceID, err)
		}
		if !snapshotReferencesSessions(snapshot, targets) {
			return nil
		}
		_, err = m.Execute(ctx, CommandRequest{
			WorkspaceID:      workspaceID,
			ExpectedRevision: snapshot.Revision,
			Actor:            Actor{Kind: systemActorKind, ID: "session.delete"},
			Origin:           "session.delete",
			Payload:          sessionDeletionCommand{sessionIDs: targets},
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrRevisionConflict) {
			return fmt.Errorf("reconcile deleted sessions in workspace %q: %w", workspaceID, err)
		}
	}
}
