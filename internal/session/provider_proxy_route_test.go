package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type testBoundSessionProviderRoute struct {
	id            string
	acpProviderID string
	apiType       string
	baseURL       string
	headers       map[string]string
}

func newTestBoundProviderRoute(id string, headers map[string]string) acp.BoundProviderRoute {
	return &testBoundSessionProviderRoute{
		id:            strings.TrimSpace(id),
		acpProviderID: "main",
		apiType:       "anthropic",
		baseURL:       "http://127.0.0.1:8317",
		headers:       maps.Clone(headers),
	}
}

func (r *testBoundSessionProviderRoute) Identity() string { return r.id }

func (r *testBoundSessionProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (r *testBoundSessionProviderRoute) Bind(_ context.Context) (acp.PreparedProviderRoute, error) {
	return acp.PreparedProviderRoute{
		Request: acpsdk.UnstableSetProviderRequest{
			ProviderId: acpsdk.UnstableProviderId(r.acpProviderID),
			ApiType:    acpsdk.UnstableLlmProtocol(r.apiType),
			BaseUrl:    r.baseURL,
			Headers:    maps.Clone(r.headers),
		},
	}, nil
}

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

func (r *mutableTestProxyRouter) CheckProviderProxy(
	_ context.Context,
	providerID string,
) authproviders.ProviderProxyCheck {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.err != nil {
		return authproviders.ProviderProxyCheck{Routed: true, Err: r.err}
	}
	if r.routes[providerID] != nil {
		return authproviders.ProviderProxyCheck{Routed: true}
	}
	return authproviders.ProviderProxyCheck{}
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

			// Enable proxy route for the session's provider before turn 2 and verify old process exits
			// BEFORE replacement Start runs session/load.
			firstHandle := sess.processHandle()
			var oldExitedBeforeReload atomic.Bool
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				if sequence == 2 {
					oldExitedBeforeReload.Store(isProcessDone(firstHandle))
				}
				sessionID := opts.ResumeSessionID
				if sessionID == "" {
					sessionID = fmt.Sprintf("acp-%d", sequence)
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, sessionID), nil
			}
			providerID := sess.Info().Provider
			proxyRoute := newTestBoundProviderRoute(
				"proxy-route-v1",
				map[string]string{"X-Api-Key": "sk-ut029-secret"},
			)
			router.SetRoute(providerID, proxyRoute)

			events, err = h.manager.Prompt(testutil.Context(t), sess.ID, "second proxy turn")
			if err != nil {
				t.Fatalf("Prompt(2) error = %v", err)
			}
			drainProxyPromptEvents(events)
			if !oldExitedBeforeReload.Load() {
				t.Fatal("replacement process started before previous process exited")
			}

			if len(h.driver.startCalls) != 2 {
				t.Fatalf("startCalls after route change = %d, want 2", len(h.driver.startCalls))
			}
			secondStart := h.driver.startCalls[1]
			if secondStart.ProviderRouteValue() == nil ||
				secondStart.ProviderRouteValue().Identity() != "proxy-route-v1" {
				t.Fatalf("second Start ProviderRoute = %v, want proxy-route-v1", secondStart.ProviderRouteValue())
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
			if h.driver.startCalls[2].ProviderRouteValue() != nil {
				t.Fatalf(
					"third Start ProviderRoute = %v, want nil (direct)",
					h.driver.startCalls[2].ProviderRouteValue(),
				)
			}
			if got := sess.Info().ProviderRoute; got != ProviderRouteDirect {
				t.Fatalf("ProviderRoute after direct return = %q, want %q", got, ProviderRouteDirect)
			}
		},
	)

	t.Run("Should keep running turn on active route and fail next turn when proxy errors", func(t *testing.T) {
		t.Parallel()
		router := &mutableTestProxyRouter{}
		router.SetRoute("claude", newTestBoundProviderRoute(
			"proxy-route-active-turn",
			map[string]string{"X-Api-Key": "sk-active-turn"},
		))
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

		turnStarted := make(chan struct{})
		releaseTurn := make(chan struct{})
		turnDone := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(releaseTurn) })
		var streamStarted atomic.Bool
		t.Cleanup(func() {
			releaseOnce()
			if streamStarted.Load() {
				<-turnDone
			}
		})
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			stream := make(chan acp.AgentEvent, 2)
			streamStarted.Store(true)
			close(turnStarted)
			go func() {
				defer close(turnDone)
				<-releaseTurn
				stream <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Text:      "completed on active route",
				}
				stream <- acp.AgentEvent{
					Type:      acp.EventTypeDone,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
				}
				close(stream)
			}()
			return stream, nil
		}

		events, err := h.manager.Prompt(testutil.Context(t), sess.ID, "active routed turn")
		if err != nil {
			t.Fatalf("Prompt(active) error = %v", err)
		}
		<-turnStarted
		if got := router.active.Load(); got != 1 {
			t.Fatalf("active routed turns during open stream = %d, want 1", got)
		}

		wantErr := errors.New("provider proxy unreachable")
		router.SetError(wantErr)
		releaseOnce()
		received := collectEvents(t, events)
		var gotMessage, gotDone bool
		for _, event := range received {
			if event.Type == acp.EventTypeAgentMessage && event.Text == "completed on active route" {
				gotMessage = true
			}
			if event.Type == acp.EventTypeDone {
				gotDone = true
			}
		}
		if !gotMessage || !gotDone {
			t.Fatalf("active turn events = %#v, want agent message and done", received)
		}

		if len(h.driver.startCalls) != 1 {
			t.Fatalf("startCalls after active turn finished = %d, want 1", len(h.driver.startCalls))
		}
		if router.active.Load() != 0 || router.releases.Load() != 1 {
			t.Fatalf(
				"active tracking after turn finished: active=%d releases=%d, want 0/1",
				router.active.Load(),
				router.releases.Load(),
			)
		}

		_, err = h.manager.Prompt(testutil.Context(t), sess.ID, "blocked by proxy error")
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), sess.Info().Provider) {
			t.Fatalf("Prompt(next) error = %v, want wrapped %v with provider context", err, wantErr)
		}
	})

	t.Run(
		"Should fail closed without loading ACP session when old process exit is unverified on route change",
		func(t *testing.T) {
			t.Parallel()
			router := &mutableTestProxyRouter{}
			h := newHarness(t, WithProviderProxy(router))

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      "proxy-unverified-exit",
				Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() {
				h.driver.mu.Lock()
				h.driver.stopHook = nil
				h.driver.verifyExitHook = nil
				h.driver.mu.Unlock()
				reportSessionStop(t, h, sess.ID)
			})

			stopErr := errors.New("stop timed out")
			h.driver.mu.Lock()
			h.driver.stopHook = func(*fakeProcess) error { return stopErr }
			h.driver.verifyExitHook = func(*AgentProcess) (bool, error) { return false, nil }
			h.driver.mu.Unlock()

			router.SetRoute(sess.Info().Provider, newTestBoundProviderRoute("proxy-route-unverified", nil))

			_, err = h.manager.Prompt(testutil.Context(t), sess.ID, "blocked by unverified stop")
			if !errors.Is(err, stopErr) {
				t.Fatalf("Prompt() error = %v, want %v despite unverified exit of previous process", err, stopErr)
			}
			if len(h.driver.startCalls) != 1 {
				t.Fatalf(
					"startCalls = %d, want 1 (must not load ACP session while old process is alive)",
					len(h.driver.startCalls),
				)
			}
		},
	)

	t.Run("Should omit provider route before resumed session binds a runtime", func(t *testing.T) {
		t.Parallel()
		router := &mutableTestProxyRouter{}
		router.SetRoute("claude", newTestBoundProviderRoute("proxy-route-resume", nil))
		h := newHarness(t, WithProviderProxy(router))

		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "resume-route-unknown",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := h.manager.Stop(testutil.Context(t), sess.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		// Clear runtime binding while keeping ACPSessionID, matching a loaded/resuming session before bind.
		sess.mu.Lock()
		sess.process = nil
		sess.providerRouteKnown = false
		sess.providerProxyRouteID = ""
		sess.RuntimeStatus = RuntimeStatusBinding
		acpID := sess.ACPSessionID
		sess.mu.Unlock()
		if acpID == "" {
			t.Fatal("expected carried ACPSessionID on stopped session")
		}
		if got := sess.Info().ProviderRoute; got != "" {
			t.Fatalf("ProviderRoute while binding = %q, want empty", got)
		}
		sess.mu.Lock()
		sess.RuntimeStatus = RuntimeStatusUnbound
		sess.mu.Unlock()
		if got := sess.Info().ProviderRoute; got != "" {
			t.Fatalf("ProviderRoute while unbound = %q, want empty", got)
		}
	})

	t.Run(
		"Should keep bound_secret sessions direct across create prompt background and rate limits",
		func(t *testing.T) {
			t.Parallel()
			router := &mutableTestProxyRouter{}
			router.SetRoute("claude", newTestBoundProviderRoute("proxy-route-ignored-by-bound-secret", nil))
			const boundSecretRef = "vault:providers/claude/api_key"
			boundSlots := []compozyconfig.ProviderCredentialSlot{{
				Name:      "api_key",
				TargetEnv: "ANTHROPIC_API_KEY",
				SecretRef: boundSecretRef,
				Required:  true,
			}}
			h := newHarness(
				t,
				WithProviderProxy(router),
				WithProviderSecretResolver(fakeProviderSecretResolver{
					values: map[string]string{boundSecretRef: "test-bound-claude-credential"},
				}),
			)

			resolved, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			boundProvider := resolved.Config.Providers["claude"]
			boundProvider.AuthMode = compozyconfig.ProviderAuthModeBoundSecret
			boundProvider.AuthStatusCmd = ""
			boundProvider.AuthLoginCmd = ""
			boundProvider.AuthACPMethod = ""
			boundProvider.CredentialSlots = boundSlots
			resolved.Config.Providers["claude"] = boundProvider
			h.resolver.upsert(&resolved)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      "bound-secret-direct",
				Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			if got := sess.Info().ProviderRoute; got != ProviderRouteDirect {
				t.Fatalf("Create ProviderRoute = %q, want %q", got, ProviderRouteDirect)
			}
			if h.driver.startCalls[0].ProviderRouteValue() != nil {
				t.Fatalf("Create StartOpts.ProviderRoute = %v, want nil", h.driver.startCalls[0].ProviderRouteValue())
			}

			events, err := h.manager.Prompt(testutil.Context(t), sess.ID, "stay direct")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			drainProxyPromptEvents(events)
			if len(h.driver.startCalls) != 1 {
				t.Fatalf("startCalls after prompt = %d, want 1", len(h.driver.startCalls))
			}

			// Direct rate-limit hold applies to bound_secret even while proxy is routed for claude.
			directRoute := sess.turnProviderRoute("")
			h.manager.holdProviderRoute(directRoute, h.manager.now().Add(10*time.Minute))
			if _, limited := h.manager.sessionProviderLimit(sess); !limited {
				t.Fatal("expected direct rate-limit hold to apply to bound_secret session")
			}

			// Background model launch with bound_secret also stays direct.
			launch := &BackgroundLaunch{
				Agent: compozyconfig.ResolvedAgent{
					Name:            "coder",
					Provider:        "claude",
					Command:         "test-acp-driver",
					Harness:         compozyconfig.ProviderHarnessACP,
					AuthMode:        compozyconfig.ProviderAuthModeBoundSecret,
					CredentialSlots: boundSlots,
				},
				SpawnRole:   SpawnRoleBackground,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: h.workspaceID,
			}
			if _, _, err := h.manager.RunBackgroundModel(testutil.Context(t), launch, "bg prompt"); err != nil {
				t.Fatalf("RunBackgroundModel() error = %v", err)
			}
			bgStart := h.driver.startCalls[len(h.driver.startCalls)-1]
			if bgStart.ProviderRouteValue() != nil {
				t.Fatalf("background bound_secret StartOpts.ProviderRoute = %v, want nil", bgStart.ProviderRouteValue())
			}
		},
	)

	t.Run("Should wake rate-limit waiter and observe updated route under limits lock", func(t *testing.T) {
		t.Parallel()
		router := &mutableTestProxyRouter{}
		h := newHarness(t, WithProviderProxy(router))

		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "rate-limit-proxy-wake",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		directRoute := sess.turnProviderRoute("")
		h.manager.holdProviderRoute(directRoute, h.manager.now().Add(10*time.Minute))
		if !h.manager.awaitProviderReset(sess) {
			t.Fatal("awaitProviderReset() = false while direct route is held, want true")
		}
		isWaitingOnDirect := func() bool {
			h.manager.providerLimits.mu.Lock()
			defer h.manager.providerLimits.mu.Unlock()
			limit := h.manager.providerLimits.routes[directRoute]
			if limit == nil {
				return false
			}
			_, waiting := limit.waiting[sess.ID]
			return waiting
		}
		if !isWaitingOnDirect() {
			t.Fatal("expected session to be registered as waiting on held direct route")
		}

		// Unrelated provider changes must not release waiters on this provider's route.
		h.manager.OnProviderProxyChange("codex")
		if !isWaitingOnDirect() {
			t.Fatal("unrelated provider proxy change released waiter on direct route")
		}

		router.SetRoute(sess.Info().Provider, newTestBoundProviderRoute("proxy-route-wake", nil))
		h.manager.OnProviderProxyChange(sess.Info().Provider)
		if isWaitingOnDirect() {
			t.Fatal("OnProviderProxyChange(provider) did not release waiter from stale direct route")
		}

		if h.manager.awaitProviderReset(sess) {
			t.Fatal("awaitProviderReset() = true after switching to unheld proxy route, want false")
		}
		if err := h.manager.WaitForPromptDrains(testutil.Context(t)); err != nil {
			t.Fatalf("WaitForPromptDrains() error = %v", err)
		}
	})

	t.Run(
		"Should recover auth-failed routed sessions only for matching profile provider and proxy route",
		func(t *testing.T) {
			t.Parallel()
			router := &mutableTestProxyRouter{}
			const activeRouteID = "proxy-route-auth-recovery"
			router.SetRoute("claude", newTestBoundProviderRoute(activeRouteID, nil))
			h := newHarness(t, WithProviderProxy(router))
			h.manager.authRecoveryDelays = nil

			target, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      "routed-auth-recovery",
				Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })

			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				stream := make(chan acp.AgentEvent, 1)
				stream <- authLostEvent(proc, req.TurnID)
				close(stream)
				return stream, nil
			}
			stream, err := h.manager.Prompt(testutil.Context(t), target.ID, "trigger auth failure")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			if err := h.manager.WaitForPromptDrains(testutil.Context(t)); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}

			before := target.runtimeBindingSnapshot()
			info := target.Info()
			if info.Failure == nil || info.Failure.Kind != store.FailureProviderAuth {
				t.Fatalf("target.Info().Failure = %#v, want %q", info.Failure, store.FailureProviderAuth)
			}
			cfg := providerConfigFromResolvedAgent(target.providerRoutingSnapshot())

			// Direct fingerprint, wrong proxy route, wrong profile, and wrong provider must all skip recovery.
			for _, wrong := range []struct{ profile, provider, fp string }{
				{info.ProfileID, info.Provider, authproviders.AuthenticationRouteFingerprint(info.Provider, cfg)},
				{info.ProfileID, info.Provider, authproviders.AuthenticationRouteFingerprintForProxy(info.Provider, cfg, "other-route")},
				{"other-profile", info.Provider, authproviders.AuthenticationRouteFingerprintForProxy(info.Provider, cfg, activeRouteID)},
				{info.ProfileID, "codex", authproviders.AuthenticationRouteFingerprintForProxy("codex", cfg, activeRouteID)},
			} {
				if err := h.manager.RecoverProviderAuthentication(
					testutil.Context(t),
					wrong.profile,
					wrong.provider,
					wrong.fp,
				); err != nil {
					t.Fatal(err)
				}
				if target.processHandle() != before.process {
					t.Fatalf("unrelated recovery (%+v) replaced routed session runtime", wrong)
				}
			}

			// Matching profile, provider, and proxy route fingerprint recovers the routed session.
			wantFP := authproviders.AuthenticationRouteFingerprintForProxy(info.Provider, cfg, activeRouteID)
			if err := h.manager.RecoverProviderAuthentication(
				testutil.Context(t),
				info.ProfileID,
				info.Provider,
				wantFP,
			); err != nil {
				t.Fatal(err)
			}
			after := target.Info()
			if target.processHandle() == before.process || after.RuntimeGeneration <= before.generation {
				t.Fatal("matching routed auth proof did not recover routed session")
			}
			if after.Failure != nil {
				t.Fatalf("recovered session Failure = %#v, want nil", after.Failure)
			}
			if got := target.processHandle().ProviderRouteIdentity(); got != activeRouteID {
				t.Fatalf("recovered process ProviderRouteIdentity = %q, want %q", got, activeRouteID)
			}
			if after.ProviderRoute != ProviderRouteProxy {
				t.Fatalf("recovered ProviderRoute = %q, want %q", after.ProviderRoute, ProviderRouteProxy)
			}
		},
	)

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
		router.SetRoute(sess.Info().Provider, newTestBoundProviderRoute("proxy-route-hold-test", nil))
		if _, limited := h.manager.sessionProviderLimit(sess); limited {
			t.Fatal("direct rate-limit hold must not block proxy route")
		}
	})

	t.Run(
		"Should separate durable quota RouteID from in-memory RuntimeRouteID across client key rotation",
		func(t *testing.T) {
			t.Parallel()
			const (
				durableID = "durable-origin-claude"
				runtimeV1 = "durable-origin-claude:1"
				runtimeV2 = "durable-origin-claude:2"
			)
			router := &mutableTestProxyRouter{}
			router.SetRoute("claude", newTestBoundProviderRoute(runtimeV1, nil))
			pools := newMutableTestProviderPools()
			h := newHarness(t, WithProviderProxy(router), WithProviderPools(pools))

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      "durable-vs-runtime-route",
				Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			providerID := sess.Info().Provider
			pools.Set(providerID, "", ProviderPoolState{
				Status:         ProviderPoolOpen,
				RouteID:        durableID,
				RuntimeRouteID: runtimeV1,
				ResumeSessions: true,
			})

			// The process of the new session starts on runtimeV1 and turn 1 keeps it.
			events1, err := h.manager.Prompt(testutil.Context(t), sess.ID, "bind initial route")
			if err != nil {
				t.Fatalf("Prompt(1) error = %v", err)
			}
			drainProxyPromptEvents(events1)
			if len(h.driver.startCalls) != 1 {
				t.Fatalf("startCalls after turn 1 = %d, want 1", len(h.driver.startCalls))
			}
			if got := sess.processHandle().ProviderRouteIdentity(); got != runtimeV1 {
				t.Fatalf("initial process ProviderRouteIdentity() = %q, want %q", got, runtimeV1)
			}

			// Active turn bound to runtimeV1 matches pool.RuntimeRouteID and keys quota gate by durableID only.
			pools.Set(providerID, "", ProviderPoolState{
				Status:         ProviderPoolWaiting,
				RouteID:        durableID,
				RuntimeRouteID: runtimeV1,
				ResumeSessions: true,
			})
			_, key, ok := h.manager.quotaPoolForActiveTurn(sess, "")
			if !ok {
				t.Fatal("quotaPoolForActiveTurn() = false for matching RuntimeRouteID, want true")
			}
			if key.routeID != durableID {
				t.Fatalf("quotaPoolForActiveTurn key.routeID = %q, want durable %q", key.routeID, durableID)
			}

			// Rotating the client key advances RuntimeRouteID while keeping durableID unchanged:
			// an in-flight turn on runtimeV1 matches no pool, while nextTurnProviderPoolForSession still uses durableID.
			router.SetRoute(providerID, newTestBoundProviderRoute(runtimeV2, nil))
			pools.Set(providerID, "", ProviderPoolState{
				Status:         ProviderPoolWaiting,
				RouteID:        durableID,
				RuntimeRouteID: runtimeV2,
				ResumeSessions: true,
			})
			if _, _, matched := h.manager.quotaPoolForActiveTurn(sess, ""); matched {
				t.Fatal("quotaPoolForActiveTurn() matched stale RuntimeRouteID after key rotation")
			}
			_, nextKey, nextOK := h.manager.nextTurnProviderPoolForSession(sess)
			if !nextOK || nextKey.routeID != durableID {
				t.Fatalf("nextTurnProviderPoolForSession() = (%+v, %v), want routeID=%q", nextKey, nextOK, durableID)
			}

			// Once the pool opens, the next prompt replaces the running process onto runtimeV2.
			pools.Set(providerID, "", ProviderPoolState{
				Status:         ProviderPoolOpen,
				RouteID:        durableID,
				RuntimeRouteID: runtimeV2,
				ResumeSessions: true,
			})
			events2, err := h.manager.Prompt(testutil.Context(t), sess.ID, "rebind after key rotation")
			if err != nil {
				t.Fatalf("Prompt(2) error = %v", err)
			}
			drainProxyPromptEvents(events2)
			if len(h.driver.startCalls) != 2 {
				t.Fatalf("startCalls after RuntimeRouteID change = %d, want 2", len(h.driver.startCalls))
			}
			if got := sess.processHandle().ProviderRouteIdentity(); got != runtimeV2 {
				t.Fatalf("rebound process ProviderRouteIdentity() = %q, want %q", got, runtimeV2)
			}
		},
	)
}

func drainProxyPromptEvents(events <-chan acp.AgentEvent) {
	for range events {
	}
}
