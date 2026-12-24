package daemon

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/windowmanager"
)

type windowManagerSessionReconciler struct {
	registry *windowManagerRegistry
	ready    atomic.Bool
}

var _ session.WindowReconciler = (*windowManagerSessionReconciler)(nil)

var errWindowManagerSessionReconcilerNotReady = errors.New(
	"daemon: window-manager session reconciler is not ready",
)

func windowManagerSessionReconcilerDependency(
	registry *windowManagerRegistry,
) session.WindowReconciler {
	if registry == nil {
		return nil
	}
	return &windowManagerSessionReconciler{registry: registry}
}

func (r *windowManagerSessionReconciler) SetReady() {
	if r != nil {
		r.ready.Store(true)
	}
}

func (r *windowManagerSessionReconciler) ReconcileDeletedSession(
	ctx context.Context,
	_ string,
	_ string,
	sessionID string,
) error {
	if r == nil || r.registry == nil {
		return errors.New("daemon: window-manager session reconciler is unavailable")
	}
	if !r.ready.Load() {
		return errWindowManagerSessionReconcilerNotReady
	}
	err := r.registry.reconcilePartitions(
		ctx,
		false,
		func(manager *windowmanager.Manager, partition windowmanager.WorkspaceID) error {
			return manager.ReconcileDeletedSession(ctx, partition, sessionID)
		},
	)
	if errors.Is(err, errWindowPartitionsUnavailable) {
		return fmt.Errorf("%w: %w", session.ErrWindowPartitionsUnavailable, err)
	}
	return err
}
