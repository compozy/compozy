package session

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/testutil"
)

type mutableTestProxyRouter struct {
	mu       sync.RWMutex
	routes   map[string]acp.ProviderRoute
	err      error
	owners   map[string]string
	active   atomic.Int32
	peak     atomic.Int32
	releases atomic.Int32
}

func (r *mutableTestProxyRouter) SetRoute(providerID string, route acp.ProviderRoute) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.routes == nil {
		r.routes = make(map[string]acp.ProviderRoute)
	}
	if route == nil {
		delete(r.routes, providerID)
		return
	}
	r.routes[providerID] = route
}

func (r *mutableTestProxyRouter) SetError(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

func (r *mutableTestProxyRouter) Route(_ context.Context, providerID string) (acp.ProviderRoute, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.err != nil {
		return nil, r.err
	}
	return r.routes[providerID], nil
}

func (r *mutableTestProxyRouter) ActiveRouteIdentity(providerID string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if route := r.routes[providerID]; route != nil {
		return route.Identity()
	}
	return ""
}

func (r *mutableTestProxyRouter) ModelOwners() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.owners
}

func (r *mutableTestProxyRouter) Active() func() {
	current := r.active.Add(1)
	for {
		peak := r.peak.Load()
		if current <= peak || r.peak.CompareAndSwap(peak, current) {
			break
		}
	}
	return sync.OnceFunc(func() {
		r.active.Add(-1)
		r.releases.Add(1)
	})
}

func TestSessionProviderProxyRouteTransitionsAndHolds(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should replace process before next turn on route change without mutating launch fingerprint",
		func(t *testing.T) {
			t.Parallel()
			router := &mutableTestProxyRouter{}
			h := newHarness(t, WithProviderProxy(router))

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      "proxy-transition",
				Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			initialFingerprint := sess.providerRoutingSnapshot().LaunchFingerprint()
			if got := sess.Info().ProviderRoute; got != ProviderRouteDirect {
				t.Fatalf("initial ProviderRoute = %q, want %q", got, ProviderRouteDirect)
			}

			// Turn 1 runs direct.
			events, err := h.manager.Prompt(testutil.Context(t), sess.ID, "first direct turn")
			if err != nil {
				t.Fatalf("Prompt(1) error = %v", err)
			}
			drainProxyPromptEvents(events)
			if len(h.driver.startCalls) != 1 {
				t.Fatalf("startCalls after turn 1 = %d, want 1", len(h.driver.startCalls))
			}

			// Enable proxy route for the session's provider before turn 2.
			providerID := sess.Info().Provider
			proxyRoute := acp.NewProviderRoute(
				"proxy-route-v1",
				"main",
				"anthropic",
				"http://127.0.0.1:8317",
				map[string]string{"X-Api-Key": "sk-ut029-secret"},
			)
			router.SetRoute(providerID, proxyRoute)

			events, err = h.manager.Prompt(testutil.Context(t), sess.ID, "second proxy turn")
			if err != nil {
				t.Fatalf("Prompt(2) error = %v", err)
			}
			drainProxyPromptEvents(events)

			if len(h.driver.startCalls) != 2 {
				t.Fatalf("startCalls after route change = %d, want 2", len(h.driver.startCalls))
			}
			secondStart := h.driver.startCalls[1]
			if secondStart.ProviderRoute == nil || secondStart.ProviderRoute.Identity() != "proxy-route-v1" {
				t.Fatalf("second Start ProviderRoute = %v, want proxy-route-v1", secondStart.ProviderRoute)
			}
			// Session continuity is requested via session/load on the new process.
			if secondStart.ResumeSessionID != "acp-1" {
				t.Fatalf("second Start ResumeSessionID = %q, want %q", secondStart.ResumeSessionID, "acp-1")
			}
			if got := sess.Info().ProviderRoute; got != ProviderRouteProxy {
				t.Fatalf("ProviderRoute after switch = %q, want %q", got, ProviderRouteProxy)
			}
			// LaunchFingerprint stays unchanged across route transitions.
			if got := sess.providerRoutingSnapshot().LaunchFingerprint(); got != initialFingerprint {
				t.Fatalf("LaunchFingerprint changed across route transition: %q != %q", got, initialFingerprint)
			}
			// Active routed turn tracking acquired and released cleanly.
			if router.peak.Load() < 1 || router.active.Load() != 0 || router.releases.Load() < 1 {
				t.Fatalf(
					"active tracking peak=%d active=%d releases=%d",
					router.peak.Load(),
					router.active.Load(),
					router.releases.Load(),
				)
			}

			// Turn 3 with same route reuses the proxy process (no new start).
			events, err = h.manager.Prompt(testutil.Context(t), sess.ID, "third proxy turn")
			if err != nil {
				t.Fatalf("Prompt(3) error = %v", err)
			}
			drainProxyPromptEvents(events)
			if len(h.driver.startCalls) != 2 {
				t.Fatalf("startCalls after same-route turn = %d, want 2", len(h.driver.startCalls))
			}

			// Switch back to direct before turn 4.
			router.SetRoute(providerID, nil)
			events, err = h.manager.Prompt(testutil.Context(t), sess.ID, "fourth direct turn")
			if err != nil {
				t.Fatalf("Prompt(4) error = %v", err)
			}
			drainProxyPromptEvents(events)
			if len(h.driver.startCalls) != 3 {
				t.Fatalf("startCalls after switching back to direct = %d, want 3", len(h.driver.startCalls))
			}
			if h.driver.startCalls[2].ProviderRoute != nil {
				t.Fatalf("third Start ProviderRoute = %v, want nil (direct)", h.driver.startCalls[2].ProviderRoute)
			}
			if got := sess.Info().ProviderRoute; got != ProviderRouteDirect {
				t.Fatalf("ProviderRoute after direct return = %q, want %q", got, ProviderRouteDirect)
			}
		},
	)

	t.Run("Should keep running turn on active route and fail next turn when proxy errors", func(t *testing.T) {
		t.Parallel()
		router := &mutableTestProxyRouter{}
		h := newHarness(t, WithProviderProxy(router))

		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "proxy-error-no-fallback",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		wantErr := errors.New("provider proxy unreachable")
		router.SetError(wantErr)

		_, err = h.manager.Prompt(testutil.Context(t), sess.ID, "blocked by proxy error")
		if !errors.Is(err, wantErr) {
			t.Fatalf("Prompt() error = %v, want %v", err, wantErr)
		}
	})

	t.Run("Should separate direct and proxy rate-limit holds", func(t *testing.T) {
		t.Parallel()
		router := &mutableTestProxyRouter{}
		h := newHarness(t, WithProviderProxy(router))

		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "separate-holds",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		// Hold the direct route.
		directRoute := sess.turnProviderRoute("")
		if directRoute.proxyRoute != "" {
			t.Fatalf("directRoute.proxyRoute = %q, want empty", directRoute.proxyRoute)
		}
		h.manager.holdProviderRoute(directRoute, h.manager.now().Add(10*time.Minute))

		if _, limited := h.manager.sessionProviderLimit(sess); !limited {
			t.Fatal("expected direct route to be rate-limit held")
		}

		// Enable proxy route: direct hold must NOT block the proxy route.
		router.SetRoute(sess.Info().Provider, acp.NewProviderRoute(
			"proxy-route-hold-test",
			"main",
			"anthropic",
			"http://127.0.0.1:8317",
			nil,
		))
		if _, limited := h.manager.sessionProviderLimit(sess); limited {
			t.Fatal("direct rate-limit hold must not block proxy route")
		}
	})
}

func drainProxyPromptEvents(events <-chan acp.AgentEvent) {
	for range events {
	}
}
