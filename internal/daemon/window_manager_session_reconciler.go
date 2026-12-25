package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/windowmanager"
)

type windowManagerSessionReconciler struct {
	registry *windowManagerRegistry
}

var _ session.WindowReconciler = (*windowManagerSessionReconciler)(nil)

func windowManagerSessionReconcilerDependency(
	registry *windowManagerRegistry,
) session.WindowReconciler {
	if registry == nil {
		return nil
	}
	return &windowManagerSessionReconciler{registry: registry}
}

func (r *windowManagerSessionReconciler) ReconcileDeletedSessions(ctx context.Context, sessionIDs []string) error {
	if r == nil || r.registry == nil {
		return errors.New("daemon: window-manager session reconciler is unavailable")
	}
	err := r.registry.reconcilePartitions(ctx, false, func(
		ctx context.Context,
		manager *windowmanager.Manager,
		partition windowmanager.WorkspaceID,
	) error {
		return manager.ReconcileDeletedSessions(ctx, partition, sessionIDs)
	})
	if errors.Is(err, errWindowPartitionsUnavailable) {
		return fmt.Errorf("%w: %w", session.ErrWindowPartitionsUnavailable, err)
	}
	return err
}
