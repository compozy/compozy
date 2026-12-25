// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

type slowEndpointStore struct {
	pings atomic.Int32
	down  atomic.Bool
}

func (s *slowEndpointStore) Ping(ctx context.Context) error {
	s.pings.Add(1)
	select {
	case <-time.After(100 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}
	if s.down.Load() {
		return errors.New("database is down")
	}
	return nil
}

func (s *slowEndpointStore) GatePolicy(context.Context) (remoteproto.GatePolicy, error) {
	return remoteproto.GatePolicy{}, nil
}

func TestCloudReadiness(t *testing.T) {
	t.Parallel()

	t.Run("Should share one database check between the probes of one second", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			database := &slowEndpointStore{}
			var stopping atomic.Bool
			router := NewRouter(database, &SigningKeys{},
				func() bool { return !stopping.Load() }, func() bool { return false }, time.Now)
			probe := func(ctx context.Context) int {
				reply := httptest.NewRecorder()
				router.ServeHTTP(reply, httptest.NewRequestWithContext(ctx, http.MethodGet, "/healthz", http.NoBody))
				return reply.Code
			}

			gone, leave := context.WithCancel(t.Context())
			var probes sync.WaitGroup
			probes.Go(func() { probe(gone) })
			synctest.Wait()
			for range 4 {
				probes.Go(func() {
					if status := probe(t.Context()); status != http.StatusOK {
						t.Errorf("shared probe = %d", status)
					}
				})
			}
			synctest.Wait()
			// The probe that started the check leaves, and the other probes still get the result.
			leave()
			probes.Wait()
			if status := probe(t.Context()); status != http.StatusOK || database.pings.Load() != 1 {
				t.Fatalf("probe in the same second = %d after %d checks", status, database.pings.Load())
			}

			stopping.Store(true)
			if status := probe(t.Context()); status != http.StatusServiceUnavailable {
				t.Fatalf("probe of a replica that is not ready = %d", status)
			}
			stopping.Store(false)

			database.down.Store(true)
			time.Sleep(readinessTTL)
			if status := probe(t.Context()); status != http.StatusServiceUnavailable || database.pings.Load() != 2 {
				t.Fatalf("probe after the database stopped = %d after %d checks", status, database.pings.Load())
			}
		})
	})
}
