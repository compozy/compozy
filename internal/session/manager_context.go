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

// retryableLifecycleStoreError accepts a store timeout or a pending stop receipt.
// A permanent cause in the same error prevents a retry here.
func retryableLifecycleStoreError(err error) bool {
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		causes := e.Unwrap()
		for _, cause := range causes {
			if !retryableLifecycleStoreError(cause) {
				return false
			}
		}
		return len(causes) != 0
	case interface{ Unwrap() error }:
		return retryableLifecycleStoreError(e.Unwrap())
	default:
		return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrRecoveryPersistence) ||
			store.IsSQLiteBusy(err)
	}
}
