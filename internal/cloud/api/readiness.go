// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	readinessTTL     = time.Second
	readinessTimeout = 2 * time.Second
)

// readiness keeps the result of the last database check for one second. The edge asks each replica
// often, so probes that arrive together share one check.
type readiness struct {
	flight singleflight.Group
	mu     sync.Mutex
	at     time.Time
	err    error
}

func (r *readiness) check(ctx context.Context, run func(context.Context) error) error {
	r.mu.Lock()
	fresh, last := !r.at.IsZero() && time.Since(r.at) < readinessTTL, r.err
	r.mu.Unlock()
	if fresh {
		return last
	}
	// The check outlives the probe that started it, because the other probes wait for it.
	result := r.flight.DoChan("", func() (any, error) {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), readinessTimeout)
		defer cancel()
		err := run(work)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.at, r.err = time.Now(), err
		return nil, err
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case done := <-result:
		return done.Err
	}
}

func (r *Router) health(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), readinessTimeout)
	defer cancel()
	if !r.ready() || r.probe.check(ctx, r.checkDatabase) != nil {
		writeUnavailable(w)
		return
	}
	w.Header().Set(cacheControl, noStore)
	if r.instance != "" {
		w.Header().Set("X-Compozy-Cloud-Instance", r.instance)
	}
	if r.deployedAt != "" {
		w.Header().Set("X-Compozy-Cloud-Settings", r.deployedAt)
	}
	if r.revision != "" {
		w.Header().Set("X-Compozy-Cloud-Revision", r.revision)
	}
	WriteJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "ok"})
}

func (r *Router) checkDatabase(ctx context.Context) error {
	if err := r.store.Ping(ctx); err != nil {
		return err
	}
	if r.probeKeys == nil {
		return nil
	}
	return r.probeKeys(ctx)
}
