package session

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

const (
	defaultReadOnlyQueryStoreTTL           = 30 * time.Second
	defaultReadOnlyQueryStoreSweepInterval = defaultReadOnlyQueryStoreTTL / 2
)

type queryStoreRuntime struct {
	pool          *sessiondb.ReadOnlyPool
	logger        *slog.Logger
	sweepInterval time.Duration
	startOnce     sync.Once
	stopOnce      sync.Once
	cancel        context.CancelFunc
	done          chan struct{}
}

func newDefaultQueryStoreRuntime(logger *slog.Logger) *queryStoreRuntime {
	pool := sessiondb.NewReadOnlyPool(sessiondb.ReadOnlyPoolConfig{
		TTL: defaultReadOnlyQueryStoreTTL,
		Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
			return sessiondb.OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
		},
	})
	if logger == nil {
		logger = slog.Default()
	}
	return &queryStoreRuntime{
		pool:          pool,
		logger:        logger,
		sweepInterval: defaultReadOnlyQueryStoreSweepInterval,
	}
}

func (r *queryStoreRuntime) Open(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
) (EventReadCloser, error) {
	if r == nil || r.pool == nil {
		return nil, errors.New("session: query store runtime is required")
	}
	return r.pool.Open(ctx, owner, path)
}

func (r *queryStoreRuntime) Quiesce(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
) (func(), error) {
	if r == nil || r.pool == nil {
		return func() {}, nil
	}
	return r.pool.Quiesce(ctx, owner, path)
}

func (r *queryStoreRuntime) Start(ctx context.Context) error {
	if r == nil || r.pool == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("session: start query store context is required")
	}
	r.startOnce.Do(func() {
		r.done = make(chan struct{})
		runtimeCtx, cancel := context.WithCancel(ctx)
		r.cancel = cancel
		go r.sweep(runtimeCtx)
	})
	return nil
}

func (r *queryStoreRuntime) Shutdown(ctx context.Context) error {
	if r == nil || r.pool == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("session: shutdown query store context is required")
	}
	r.stopOnce.Do(func() {
		if r.cancel != nil {
			r.cancel()
		}
	})
	if r.done != nil {
		select {
		case <-r.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return r.pool.Close(ctx)
}

func (r *queryStoreRuntime) sweep(ctx context.Context) {
	defer close(r.done)
	ticker := time.NewTicker(r.sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := profiling.Operation(
				context.WithoutCancel(ctx),
				"session.query.sweep",
				r.pool.CloseExpired,
			); err != nil {
				r.logger.WarnContext(ctx, "session: sweep read-only query store pool", "error", err)
			}
		}
	}
}

func (m *Manager) ensureQueryStoreRuntime() error {
	if m.openQueryStore != nil {
		return nil
	}
	runtime := newDefaultQueryStoreRuntime(m.logger)
	m.queryStoreRuntime = runtime
	m.openQueryStore = runtime.Open
	return runtime.Start(m.lifecycleCtx)
}

func (m *Manager) shutdownQueryStoreRuntime(ctx context.Context) error {
	if m == nil || m.queryStoreRuntime == nil {
		return nil
	}
	return m.queryStoreRuntime.Shutdown(ctx)
}
