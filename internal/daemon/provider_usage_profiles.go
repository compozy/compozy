package daemon

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerusage"
)

func (r *providerUsageRuntime) startProfileWorker(logger *slog.Logger) {
	ctx, cancel := context.WithCancel(r.ctx)
	r.profileCancel = cancel
	r.profileEvents = make(chan profile.Event, 1)
	r.profileDone = make(chan struct{})
	proxyWake := make(chan struct{}, 1)
	var proxyMu sync.Mutex
	proxyProviders := map[string]struct{}{}
	var unsubProxy func()
	if r.proxy != nil {
		unsubProxy = r.proxy.Subscribe(func(providerID string) {
			proxyMu.Lock()
			if providerID != "" {
				proxyProviders[providerID] = struct{}{}
			}
			proxyMu.Unlock()
			select {
			case proxyWake <- struct{}{}:
			default:
			}
		})
	}
	go func() {
		defer close(r.profileDone)
		if unsubProxy != nil {
			defer unsubProxy()
		}
		if r.proxy != nil {
			done := make(chan struct{})
			go func() { defer close(done); r.proxy.Run(ctx) }()
			defer func() { <-done }()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-proxyWake:
				if ctx.Err() != nil {
					return
				}
				proxyMu.Lock()
				ids := make([]string, 0, len(proxyProviders))
				for id := range proxyProviders {
					ids = append(ids, id)
				}
				clear(proxyProviders)
				proxyMu.Unlock()
				r.NotifyCollectorSourceChanged(ctx, providerusage.ProviderProxyCollectorID, ids...)
			case event := <-r.profileEvents:
				if ctx.Err() != nil {
					return
				}
				if err := r.syncProfiles(ctx); err != nil && ctx.Err() == nil && logger != nil {
					logger.Warn("profile lifecycle event recording failed", "event", event.Name,
						"operation_id", event.OperationID, "operation", "provider_usage", "error", err)
				}
			}
		}
	}()
}

func (r *providerUsageRuntime) NotifyProxyChanged(ctx context.Context) {
	r.NotifyCollectorSourceChanged(ctx, providerusage.ProviderProxyCollectorID)
}

func (r *providerUsageRuntime) requestProfileSync(event profile.Event) {
	select {
	case r.profileEvents <- event:
	default:
	}
}

func (r *providerUsageRuntime) Shutdown(ctx context.Context) error {
	var joinErr error
	if r.profileCancel != nil {
		r.profileCancel()
		select {
		case <-r.profileDone:
		case <-ctx.Done():
			joinErr = ctx.Err()
		}
	}
	return errors.Join(joinErr, r.Manager.Shutdown(ctx))
}
