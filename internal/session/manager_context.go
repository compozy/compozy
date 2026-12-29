package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) lifecycleCleanupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(m.lifecycleCtx), defaultLifecycleTimeout)
}

// retryLifecycleStoreWrite repeats an idempotent write once with a fresh deadline.
func (m *Manager) retryLifecycleStoreWrite(write func(context.Context) error) error {
	ctx, cancel := m.lifecycleCleanupContext()
	err := write(ctx)
	cancel()
	if !retryableLifecycleStoreError(err) {
		return err
	}
	ctx, cancel = m.lifecycleCleanupContext()
	defer cancel()
	return write(ctx)
}

// retryableLifecycleStoreError needs a transient cause and no permanent cause.
// ErrRecoveryPersistence identifies the stage and can accompany a store error.
func retryableLifecycleStoreError(err error) bool {
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		retryable := false
		for _, cause := range e.Unwrap() {
			if cause == ErrRecoveryPersistence {
				continue
			}
			if !retryableLifecycleStoreError(cause) {
				return false
			}
			retryable = true
		}
		return retryable
	case interface{ Unwrap() error }:
		return retryableLifecycleStoreError(e.Unwrap())
	default:
		return errors.Is(err, context.DeadlineExceeded) || store.IsSQLiteBusy(err)
	}
}
