package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHostedServiceBindNonceLifecycle(t *testing.T) {
	t.Parallel()
	// Invariant: served-list receipts are scoped to the live authenticated binding.
	// Owner: hosted service; canonical suite: TestHostedServiceBindNonceLifecycle (UT-039).
	t.Run("Should isolate served receipts from newer catalog revisions and retired binds", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		view := hostedToolView("mcp__echo__ping")
		view.Descriptor.Source = tools.SourceRef{
			Kind:          tools.SourceMCP,
			Owner:         "echo",
			RawServerName: "echo",
			RawToolName:   "ping",
		}
		registry := &hostedRegistryStub{views: []tools.ToolView{view}}
		service := newHostedTestService(t, executable, registry, time.Now)
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-receipt", EagerTools: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-receipt"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := service.ActivationCatalog(t.Context(), "sess-receipt"); err != nil {
			t.Fatalf("initial unbound launch catalog: %v", err)
		}
		peer := hostedTestPeer(executable)
		bound, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-receipt", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ReportServedCatalog(
			t.Context(),
			HostedServedRequest{BindID: bound.BindID, Digest: bound.Catalog.Digest},
			peer,
		); err != nil {
			t.Fatal(err)
		}
		catalog, _, err := service.ActivationCatalog(t.Context(), "sess-receipt")
		if err != nil {
			t.Fatal(err)
		}
		delete(catalog.Servers, "echo")
		delete(catalog.ServerDigests, "echo")
		fresh, _, err := service.ActivationCatalog(t.Context(), "sess-receipt")
		if err != nil || fresh.Servers["echo"] != 1 || fresh.ServerDigests["echo"] != bound.Catalog.Digest {
			t.Fatalf("activation catalog changed through a caller's maps: %+v, err=%v", fresh, err)
		}
		registry.replaceViews(nil)
		current, served, err := service.ActivationCatalog(t.Context(), "sess-receipt")
		if err != nil || served != bound.Catalog.Digest || current.Digest == served {
			t.Fatalf("catalog=%+v served=%s err=%v", current, served, err)
		}
		captured, ok := service.BoundActivationCatalog("sess-receipt")
		if !ok || captured.Digest != bound.Catalog.Digest {
			t.Fatal("bind snapshot advanced before reload")
		}
		service.ReleaseBind(bound.BindID)
		if _, _, err := service.ActivationCatalog(t.Context(), "sess-receipt"); !errors.Is(err, ErrHostedBindNotFound) {
			t.Fatalf("lost proxy catalog = %v", err)
		}
		if err := service.ReportServedCatalog(
			t.Context(),
			HostedServedRequest{BindID: bound.BindID, Digest: current.Digest},
			peer,
		); !errors.Is(
			err,
			ErrHostedBindNotFound,
		) {
			t.Fatalf("retired receipt = %v", err)
		}
	})

	t.Run("Should reuse eager discovery for the initial readiness receipt", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		now := time.Now()
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-eager", EagerTools: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-eager"); err != nil {
			t.Fatal(err)
		}
		peer := hostedTestPeer(executable)
		bound, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-eager", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ToolDigest(t.Context(), "sess-eager"); !errors.Is(err, errHostedBindPending) {
			t.Fatalf("unconfirmed bind returned a comparable catalog: %v", err)
		}
		if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err != nil {
			t.Fatal(err)
		}
		if err := service.WaitForBind(t.Context(), "sess-eager"); err != nil {
			t.Fatal(err)
		}
		if got := registry.listCallCount(); got != 1 {
			t.Fatalf("initial discovery calls = %d, want 1", got)
		}
		initial, err := service.WaitForBindToolDigest(t.Context(), "sess-eager")
		if err != nil {
			t.Fatal(err)
		}
		if digest, ready := service.InitialToolDigest("sess-eager"); !ready || digest != initial {
			t.Fatal("lazy host did not receive the original bind digest")
		}
		registry.mu.Lock()
		registry.err = errors.New("later refresh failed")
		registry.mu.Unlock()
		now = now.Add(HostedProjectionFallbackRefresh + time.Second)
		if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err == nil {
			t.Fatal("refresh unexpectedly succeeded")
		}
		if _, err := service.WaitForBindToolDigest(t.Context(), "sess-eager"); err != nil {
			t.Fatalf("refresh failed an already ready bind: %v", err)
		}
		registry.mu.Lock()
		registry.err = nil
		registry.mu.Unlock()
		later := hostedToolView("mcp__docs__lookup")
		later.Descriptor.Source = tools.SourceRef{
			Kind:          tools.SourceMCP,
			Owner:         "docs",
			RawServerName: "docs",
			RawToolName:   "lookup",
		}
		registry.replaceViews([]tools.ToolView{later})
		now = now.Add(HostedProjectionFallbackRefresh + time.Second)
		current, err := service.ToolDigest(t.Context(), "sess-eager")
		if err != nil || current == initial {
			t.Fatalf("changed projection digest = %q, %v", current, err)
		}
		receipt, err := service.WaitForBindToolDigest(t.Context(), "sess-eager")
		if err != nil || receipt != initial {
			t.Fatal("initial provider tools were replaced by later discovery")
		}
		if digest, ready := service.InitialToolDigest("sess-eager"); !ready || digest != initial {
			t.Fatal("lazy host receipt was overwritten by the changed catalog")
		}
	})

	t.Run("Should reject an unbound launch after its deadline", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		if _, err := service.Launch(
			t.Context(),
			HostedLaunchRequest{SessionID: "sess-unbound", WorkspaceID: "ws-1", AgentName: "claude"},
		); err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-unbound"); err != nil {
			t.Fatal(err)
		}
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if err := service.WaitForBind(canceled, "sess-unbound"); !errors.Is(err, context.Canceled) {
			t.Fatalf("WaitForBind() = %v, want cancellation", err)
		}
		now = now.Add(time.Hour)
		if err := service.WaitForBind(t.Context(), "sess-unbound"); !errors.Is(err, ErrHostedBindTimeout) {
			t.Fatalf("WaitForBind() = %v, want bind timeout", err)
		}
	})

	// Invariant: an expired nonce remains a bind timeout for the runtime awaiting readiness.
	// Owner: hosted service bind lifecycle; canonical suite: TestHostedServiceBindNonceLifecycle.
	t.Run("Should retain the timeout when the proxy attempts to bind after the deadline", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		service := newHostedTestService(t, executable, &hostedRegistryStub{}, func() time.Time { return now })
		const id = "sess-late-bind"
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: id, EagerTools: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Hour)
		request := HostedBindRequest{SessionID: id, Nonce: hostedLaunchNonce(t, launch.Args)}
		peer := hostedTestPeer(executable)
		if _, err := service.Bind(t.Context(), request, peer); !errors.Is(err, ErrHostedNonceExpired) {
			t.Fatalf("late Bind() = %v, want expired nonce", err)
		}
		if _, err := service.Bind(t.Context(), request, peer); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("replayed Bind() = %v, want consumed nonce", err)
		}
		if err := service.WaitForBind(t.Context(), id); !errors.Is(err, ErrHostedBindTimeout) {
			t.Fatalf("WaitForBind() = %v, want bind timeout", err)
		}
	})

	t.Run("Should fail readiness when the full projection fails", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{}
		service := newHostedTestService(t, executable, registry, time.Now)
		peer := hostedTestPeer(executable)
		launch, err := service.Launch(
			t.Context(),
			HostedLaunchRequest{SessionID: "sess-projection-failed", EagerTools: true},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-projection-failed"); err != nil {
			t.Fatal(err)
		}
		registry.mu.Lock()
		upstreamErr := errors.New("private upstream error")
		registry.err = upstreamErr
		registry.mu.Unlock()
		reported := make(chan string, 1)
		service.projectionFailed = func(_ context.Context, sessionID string) { reported <- sessionID }
		if _, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-projection-failed", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		); !errors.Is(err, upstreamErr) {
			t.Fatalf("Bind error = %v, want the injected registry failure", err)
		}
		if err := service.WaitForBind(
			t.Context(),
			"sess-projection-failed",
		); !errors.Is(
			err,
			ErrHostedProjectionFailed,
		) {
			t.Fatalf("readiness = %v, want safe projection failure", err)
		}
		if sessionID := <-reported; sessionID != "sess-projection-failed" {
			t.Fatalf("reported session = %q, want the session without tools", sessionID)
		}
	})

	t.Run("Should not report the build of a released session", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executable := hostedTestExecutable(t, "compozy")
			registry := &hostedRegistryStub{releaseList: make(chan struct{})}
			service := newHostedTestService(t, executable, registry, time.Now)
			service.projectionFailed = func(_ context.Context, sessionID string) {
				t.Errorf("released session %q reported missing tools", sessionID)
			}
			launch, err := service.Launch(
				t.Context(), HostedLaunchRequest{SessionID: "sess-released", EagerTools: true},
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), "sess-released"); err != nil {
				t.Fatal(err)
			}
			request := HostedBindRequest{SessionID: "sess-released", Nonce: hostedLaunchNonce(t, launch.Args)}
			bound := make(chan error, 1)
			go func() { _, err := service.Bind(t.Context(), request, hostedTestPeer(executable)); bound <- err }()
			synctest.Wait()
			service.ReleaseSession(t.Context(), "sess-released")
			if err := <-bound; err == nil {
				t.Fatal("bind of a released session succeeded")
			}
			synctest.Wait()
		})
	})

	for _, action := range []string{"replace", "release", "cancel"} {
		t.Run("Should wake a live bind wait on launch "+action, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				executable := hostedTestExecutable(t, "compozy")
				service := newHostedTestService(t, executable, &hostedRegistryStub{}, time.Now)
				request := HostedLaunchRequest{SessionID: "sess-removed"}
				if _, err := service.Launch(t.Context(), request); err != nil {
					t.Fatal(err)
				}
				if err := service.ArmLaunch(t.Context(), request.SessionID); err != nil {
					t.Fatal(err)
				}
				result := make(chan error, 1)
				go func() { result <- service.WaitForBind(t.Context(), request.SessionID) }()
				synctest.Wait()
				switch action {
				case "replace":
					if _, err := service.Launch(t.Context(), request); err != nil {
						t.Fatal(err)
					}
				case "release":
					service.ReleaseSession(t.Context(), request.SessionID)
				case "cancel":
					service.CancelLaunch(t.Context(), request.SessionID)
				}
				synctest.Wait()
				select {
				case err := <-result:
					if !errors.Is(err, ErrHostedBindNotFound) {
						t.Fatalf("removed launch wait = %v", err)
					}
				default:
					t.Fatal("removed launch kept waiting with a live context")
				}
			})
		})
	}

	t.Run("Should reject a bind whose response was never acknowledged by the proxy", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executable := hostedTestExecutable(t, "compozy")
			service := newHostedTestService(t, executable, &hostedRegistryStub{}, time.Now)
			hostedTestBind(t, service, "sess-undelivered", hostedTestPeer(executable))
			if err := service.WaitForBind(t.Context(), "sess-undelivered"); !errors.Is(err, ErrHostedBindTimeout) {
				t.Fatalf("unacknowledged bind readiness = %v, want timeout", err)
			}
		})
	})

	t.Run("Should wait until the current bind deadline expires", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executable := hostedTestExecutable(t, "compozy")
			service := newHostedTestService(t, executable, &hostedRegistryStub{}, time.Now)
			if _, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-timeout"}); err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			if err := service.ArmLaunch(t.Context(), "sess-timeout"); err != nil {
				t.Fatal(err)
			}
			if err := service.WaitForBind(t.Context(), "sess-timeout"); !errors.Is(err, ErrHostedBindTimeout) {
				t.Fatalf("WaitForBind() = %v, want timeout", err)
			}
			if elapsed := time.Since(started); elapsed < 2*time.Second {
				t.Fatalf("bind wait elapsed = %v, want the full configured window", elapsed)
			}
		})
	})

	t.Run("Should honor a renewed deadline while awaiting the first projection", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executable := hostedTestExecutable(t, "compozy")
			release := make(chan struct{})
			registry := &hostedRegistryStub{releaseList: release}
			service := newHostedTestService(t, executable, registry, time.Now)
			launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-renewed"})
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), "sess-renewed"); err != nil {
				t.Fatal(err)
			}
			request := HostedBindRequest{SessionID: "sess-renewed", Nonce: hostedLaunchNonce(t, launch.Args)}
			bindCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			bound := make(chan error, 1)
			go func() { _, err := service.Bind(bindCtx, request, hostedTestPeer(executable)); bound <- err }()
			synctest.Wait()
			ready := make(chan error, 1)
			go func() { ready <- service.WaitForBind(t.Context(), request.SessionID) }()
			synctest.Wait()
			time.Sleep(time.Second)
			cancel()
			if err := <-bound; !errors.Is(err, context.Canceled) {
				t.Fatalf("initial bind = %v", err)
			}
			synctest.Wait()
			time.Sleep(1500 * time.Millisecond)
			select {
			case err := <-ready:
				t.Fatalf("wait ended before renewed deadline: %v", err)
			default:
			}
			close(release)
			second, err := service.Bind(t.Context(), request, hostedTestPeer(executable))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.StreamProjection(
				t.Context(),
				second.BindID,
				hostedTestPeer(executable),
				second.Digest,
			); err != nil {
				t.Fatal(err)
			}
			if err := <-ready; err != nil {
				t.Fatalf("replacement bind readiness = %v", err)
			}
		})
	})

	// A canceled bootstrap renews admission and confirmation together. The build
	// finishes inside its original two seconds in both cases.
	for _, admission := range []time.Duration{1750 * time.Millisecond, 2500 * time.Millisecond} {
		t.Run("Should confirm a Codex replacement admitted at "+admission.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, req, first, replacement := hostedCodexLaunch(t)
				release := make(chan struct{})
				registry := service.currentRegistry().(*hostedRegistryStub)
				registry.releaseList = release
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan error, 1)
				go func() { _, err := service.Bind(ctx, req, first); done <- err }()
				synctest.Wait()
				<-time.After(time.Second)
				cancel()
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("original bind = %v, want canceled", err)
				}
				close(release)
				synctest.Wait()
				<-time.After(admission - time.Second)
				bound, err := service.Bind(t.Context(), req, replacement)
				if err != nil {
					t.Fatal(err)
				}
				<-time.After(2750*time.Millisecond - admission)
				if _, err := service.StreamProjection(
					t.Context(),
					bound.BindID,
					replacement,
					bound.Digest,
				); err != nil {
					t.Fatal(err)
				}
				if err := service.WaitForBind(t.Context(), req.SessionID); err != nil {
					t.Fatal(err)
				}
				if got := registry.listCallCount(); got != 1 {
					t.Fatalf("projection builds = %d, want one shared build", got)
				}
			})
		})
	}

	// Invariant: a proxy that replaces a lost one gets the bind and its projection, and no proxy takes a live bind.
	// Owner: hosted service bind lifecycle; canonical suite: TestHostedServiceBindNonceLifecycle.
	t.Run("Should give the running build of a lost proxy to its replacement", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executable := hostedTestExecutable(t, "compozy")
			release := make(chan struct{})
			registry := &hostedRegistryStub{
				views:       []tools.ToolView{hostedToolView("compozy__hosted_echo")},
				releaseList: release,
			}
			service := newHostedTestService(t, executable, registry, time.Now)
			launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-replaced"})
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), "sess-replaced"); err != nil {
				t.Fatal(err)
			}
			request := HostedBindRequest{SessionID: "sess-replaced", Nonce: hostedLaunchNonce(t, launch.Args)}
			replacement := hostedTestPeer(executable)
			replacement.PID++
			lostCtx, stopLostProxy := context.WithCancel(t.Context())
			defer stopLostProxy()
			lost := make(chan error, 1)
			go func() { _, err := service.Bind(lostCtx, request, hostedTestPeer(executable)); lost <- err }()
			synctest.Wait()
			if _, err := service.Bind(t.Context(), request, replacement); !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("second proxy during a live request = %v, want invalid nonce", err)
			}
			stopLostProxy()
			if err := <-lost; !errors.Is(err, context.Canceled) {
				t.Fatalf("lost bind = %v, want canceled", err)
			}
			var bound HostedBindResponse
			replaced := make(chan error, 1)
			go func() {
				var err error
				bound, err = service.Bind(t.Context(), request, replacement)
				replaced <- err
			}()
			synctest.Wait()
			close(release)
			if err := <-replaced; err != nil {
				t.Fatalf("replacement bind = %v", err)
			}
			if got := registry.listCallCount(); got != 1 || len(bound.Tools) != 1 {
				t.Fatalf("replacement got %d tools after %d builds, want the first build", len(bound.Tools), got)
			}
			if _, err := service.StreamProjection(t.Context(), bound.BindID, replacement, bound.Digest); err != nil {
				t.Fatal(err)
			}
			if err := service.WaitForBind(t.Context(), "sess-replaced"); err != nil {
				t.Fatalf("replacement readiness = %v", err)
			}
		})
	})

	t.Run("Should distinguish launch refusals without disclosing the reason to the proxy", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		service := newHostedTestService(t, executable, &hostedRegistryStub{}, time.Now)
		peer := hostedTestPeer(executable)
		req := HostedBindRequest{SessionID: "sess-refused", Nonce: "wrong"}
		refused := func(reason string) {
			t.Helper()
			_, err := service.Bind(t.Context(), req, peer)
			if !errors.Is(err, ErrHostedNonceInvalid) || err.Error() != ErrHostedNonceInvalid.Error() ||
				hostedBindFailureReason(err) != reason {
				t.Fatalf(
					"Bind() = %v, reason = %q, want invalid nonce and %q",
					err,
					hostedBindFailureReason(err),
					reason,
				)
			}
		}
		refused("launch_missing")
		server, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: req.SessionID})
		if err != nil {
			t.Fatal(err)
		}
		refused("nonce_mismatch")
		req.Nonce = hostedLaunchNonce(t, server.Args)
		refused("launch_unarmed")
		if err := service.ArmLaunch(t.Context(), req.SessionID); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Bind(t.Context(), req, peer); err != nil {
			t.Fatal(err)
		}
		refused("takeover_refused")
	})

	// Startup siblings have independent builds. The first confirmation owns the session receipt.
	t.Run("Should let a Codex sibling confirm during the initial build", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			service, req, first, second := hostedCodexLaunch(t)
			registry := service.currentRegistry().(*hostedRegistryStub)
			release := make(chan struct{})
			registry.releaseList = release
			var original HostedBindResponse
			done := make(chan error, 1)
			go func() {
				var err error
				original, err = service.Bind(ctx, req, first)
				done <- err
			}()
			synctest.Wait()
			registry.mu.Lock()
			registry.releaseList = nil
			registry.mu.Unlock()
			next, err := service.Bind(ctx, req, second)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.StreamProjection(ctx, next.BindID, second, next.Digest); err != nil {
				t.Fatal(err)
			}
			receipt := HostedServedRequest{BindID: next.BindID, Digest: "sibling"}
			if err := service.ReportServedCatalog(ctx, receipt, second); err != nil {
				t.Fatal(err)
			}
			if err := service.WaitForBind(ctx, req.SessionID); err != nil {
				t.Fatal(err)
			}
			close(release)
			if err := <-done; err != nil || original.BindID == next.BindID {
				t.Fatalf("original bind = %q, error = %v, want independent bind", original.BindID, err)
			}
			if _, err := service.StreamProjection(ctx, original.BindID, first, original.Digest); err != nil {
				t.Fatal(err)
			}
			if got := service.ServedCatalogDigest(req.SessionID); got != receipt.Digest {
				t.Fatalf("late confirmation displaced the first receipt: %q", got)
			}
			service.ReleaseBind(next.BindID)
			if err := service.WaitForBind(ctx, req.SessionID); err != nil {
				t.Fatal(err)
			}
		})
	})

	t.Run("Should keep the initial deadline when another Codex build fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service, req, first, second := hostedCodexLaunch(t)
		now := service.now()
		service.now = func() time.Time { return now }
		original, err := service.Bind(ctx, req, first)
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(service.bindNonceTTL / 2)
		registry := service.currentRegistry().(*hostedRegistryStub)
		registry.err = errors.New("sibling projection failed")
		if _, err := service.Bind(ctx, req, second); !errors.Is(err, registry.err) {
			t.Fatalf("sibling error = %v, want projection failure", err)
		}
		now = now.Add(service.bindNonceTTL / 2)
		if err := service.WaitForBind(ctx, req.SessionID); !errors.Is(err, ErrHostedBindTimeout) {
			t.Fatalf("first bind = %v, want original timeout", err)
		}
		if _, err := service.StreamProjection(
			ctx,
			original.BindID,
			first,
			original.Digest,
		); !errors.Is(
			err,
			ErrHostedBindNotFound,
		) {
			t.Fatalf("late confirmation = %v", err)
		}
	})

	t.Run("Should keep one daemon bind for direct Codex clients", func(t *testing.T) {
		t.Parallel()
		service, req, first, second := hostedCodexLaunch(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		defer service.ReleaseSession(t.Context(), req.SessionID)
		service.launches[req.SessionID].direct = &hostedHTTPServer{ctx: ctx, cancel: cancel}
		service.inspectProcess = func(int) (procutil.ScannedProcess, error) {
			return procutil.ScannedProcess{}, procutil.ErrProcessIdentityGone
		}
		bound, err := service.Bind(ctx, req, first)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.StreamProjection(ctx, bound.BindID, first, bound.Digest); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Bind(ctx, req, second); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("second daemon bind = %v", err)
		}
		if direct, stdio := service.HostedSessionCounts(); direct != 1 || stdio != 0 {
			t.Fatalf("hosted sessions = %d HTTP, %d stdio", direct, stdio)
		}
	})

	// A second Codex proxy may probe the catalog without taking ownership of a healthy connection.
	for _, order := range []string{"call before release", "release before call", "release before bind", "probe exits"} {
		t.Run("Should preserve the active Codex proxy on "+order, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			service, req, first, second := hostedCodexLaunch(t)
			bind := func(peer PeerInfo, receipt string) HostedBindResponse {
				t.Helper()
				bound, err := service.Bind(ctx, req, peer)
				if err != nil || len(bound.Tools) != 1 {
					t.Fatalf("Bind() tools = %d, error = %v", len(bound.Tools), err)
				}
				if _, err := service.StreamProjection(ctx, bound.BindID, peer, bound.Digest); err != nil {
					t.Fatal(err)
				}
				if err := service.ReportServedCatalog(
					ctx,
					HostedServedRequest{BindID: bound.BindID, Digest: receipt},
					peer,
				); err != nil {
					t.Fatal(err)
				}
				return bound
			}
			release := func(id string, peer PeerInfo) {
				t.Helper()
				if err := service.ReleaseBindForPeer(ctx, id, peer); err != nil {
					t.Fatal(err)
				}
			}
			old := bind(first, "first")
			if err := service.WaitForBind(ctx, req.SessionID); err != nil {
				t.Fatal(err)
			}
			if order == "release before bind" {
				release(old.BindID, first)
			}
			next := bind(second, "second")
			if old.BindID == next.BindID {
				t.Fatal("replacement inherited the old bind ID")
			}
			if err := service.BindRun(ctx, req.SessionID, "run", 9); err != nil {
				t.Fatal(err)
			}
			if order == "release before call" {
				release(old.BindID, first)
			}
			if order == "probe exits" {
				release(next.BindID, second)
				old, next, first, second = next, old, second, first
			}
			call := func(id string, peer PeerInfo) error {
				_, err := service.Call(ctx, HostedCallRequest{BindID: id, ToolName: "compozy__hosted_echo"}, peer)
				return err
			}
			if err := call(next.BindID, second); err != nil {
				t.Fatal(err)
			}
			if order == "call before release" {
				if err := call(old.BindID, first); err != nil {
					t.Fatalf("original proxy after sibling call = %v", err)
				}
				if got := service.ServedCatalogDigest(req.SessionID); got != "first" {
					t.Fatalf("sibling call displaced the live receipt: %q", got)
				}
				release(old.BindID, first)
			}
			if err := call(old.BindID, first); !errors.Is(err, ErrHostedBindNotFound) {
				t.Fatalf("retired proxy call = %v", err)
			}
			if err := service.ReleaseBindForPeer(ctx, old.BindID, first); !errors.Is(err, ErrHostedBindNotFound) {
				t.Fatalf("late release = %v", err)
			}
			if _, err := service.Projection(ctx, next.BindID, first); !errors.Is(err, ErrHostedPeerInvalid) {
				t.Fatalf("foreign projection = %v", err)
			}
			if _, err := service.Bind(ctx, req, first); !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("retired proxy replay = %v", err)
			}
			if err := call(next.BindID, second); err != nil {
				t.Fatal(err)
			}
			scope, _ := service.currentRegistry().(*hostedRegistryStub).lastCall(t)
			if scope.RunID != "run" || scope.Generation != 9 {
				t.Fatalf("call scope = %+v", scope)
			}
			want := "second"
			if order == "probe exits" {
				want = "first"
			}
			if got := service.ServedCatalogDigest(req.SessionID); got != want {
				t.Fatalf("served digest = %q, want %q", got, want)
			}
			if got, ok := service.InitialToolDigest(req.SessionID); !ok || got != next.Catalog.Digest {
				t.Fatalf("ready digest = %q, %v", got, ok)
			}
		})
	}

	t.Run("Should keep three Codex proxies callable across later turns", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service, req, first, second := hostedCodexLaunch(t)
		now := service.now()
		service.now = func() time.Time { return now }
		bind := func(peer PeerInfo, receipt string) string {
			t.Helper()
			bound, err := service.Bind(ctx, req, peer)
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(service.bindNonceTTL / 2)
			if _, err := service.StreamProjection(ctx, bound.BindID, peer, bound.Digest); err != nil {
				t.Fatal(err)
			}
			if err := service.ReportServedCatalog(
				ctx,
				HostedServedRequest{BindID: bound.BindID, Digest: receipt},
				peer,
			); err != nil {
				t.Fatal(err)
			}
			return bound.BindID
		}
		third := second
		third.PID++
		peers := []PeerInfo{first, second, third}
		ids := []string{bind(first, "main")}
		now = now.Add(5 * time.Minute)
		ids = append(ids, bind(second, "child"))
		now = now.Add(5 * time.Minute)
		ids = append(ids, bind(third, "refresh"))
		if err := service.BindRun(ctx, req.SessionID, "next", 10); err != nil {
			t.Fatal(err)
		}
		for _, index := range []int{1, 0, 2, 0, 1, 2} {
			_, err := service.Call(
				ctx,
				HostedCallRequest{BindID: ids[index], ToolName: "compozy__hosted_echo"},
				peers[index],
			)
			if err != nil {
				t.Fatalf("proxy %d call = %v", index, err)
			}
		}
		service.ReleaseRun(req.SessionID, "next", 10)
		for i, receipt := range []string{"main", "child", "refresh"} {
			if got := service.ServedCatalogDigest(req.SessionID); got != receipt {
				t.Fatalf("receipt = %q, want %q", got, receipt)
			}
			if _, ready := service.InitialToolDigest(req.SessionID); !ready {
				t.Fatalf("proxy %d lost readiness", i)
			}
			record, err := service.recordForBind(ctx, ids[i], peers[i])
			if err != nil || record.runID != "" || record.lastRunID != "next" {
				t.Fatalf("proxy %d did not release its run: %+v, %v", i, record, err)
			}
			if err := service.ReleaseBindForPeer(ctx, ids[i], peers[i]); err != nil {
				t.Fatal(err)
			}
		}
		now = now.Add(time.Hour)
		third.PID++
		bind(third, "reconnect")
		if got := service.ServedCatalogDigest(req.SessionID); got != "reconnect" {
			t.Fatalf("late reconnect receipt = %q", got)
		}
	})

	t.Run("Should require the captured run only for run-bound Codex calls", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service, req, peer, _ := hostedCodexLaunch(t)
		bound, err := service.Bind(ctx, req, peer)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.BindRun(ctx, req.SessionID, "origin", 1); err != nil {
			t.Fatal(err)
		}
		record, err := service.recordForBind(ctx, bound.BindID, peer)
		if err != nil {
			t.Fatal(err)
		}
		service.ReleaseRun(req.SessionID, "origin", 1)
		call := HostedCallRequest{BindID: bound.BindID, ToolName: tools.ToolIDTerminalList.String()}
		if _, err := service.callRecord(ctx, record, call); !errors.Is(err, ErrHostedRunRequired) {
			t.Fatalf("stale terminal call = %v", err)
		}
		call.ToolName = "compozy__hosted_echo"
		if _, err := service.callRecord(ctx, record, call); err != nil {
			t.Fatalf("run-independent call = %v", err)
		}
		service.ReleaseBind(bound.BindID)
		if _, err := service.callRecord(ctx, record, call); !errors.Is(err, ErrHostedBindNotFound) {
			t.Fatalf("released proxy call = %v", err)
		}
	})

	t.Run("Should expire only the unconfirmed Codex proxy", func(t *testing.T) {
		t.Parallel()
		service, req, first, second := hostedCodexLaunch(t)
		now := service.now()
		service.now = func() time.Time { return now }
		owner, err := service.Bind(t.Context(), req, first)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.StreamProjection(t.Context(), owner.BindID, first, owner.Digest); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Hour)
		pending, err := service.Bind(t.Context(), req, second)
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(service.bindNonceTTL)
		if _, err := service.StreamProjection(
			t.Context(),
			pending.BindID,
			second,
			pending.Digest,
		); !errors.Is(
			err,
			ErrHostedBindNotFound,
		) {
			t.Fatalf("late confirmation = %v", err)
		}
		if _, err := service.Projection(t.Context(), owner.BindID, first); err != nil {
			t.Fatalf("original projection = %v", err)
		}
	})

	t.Run("Should bound concurrent Codex proxies and reuse a released slot", func(t *testing.T) {
		t.Parallel()
		service, req, peer, _ := hostedCodexLaunch(t)
		var id string
		for range maxHostedCodexProxies {
			bound, err := service.Bind(t.Context(), req, peer)
			if err != nil {
				t.Fatal(err)
			}
			id = bound.BindID
			if _, err := service.StreamProjection(t.Context(), id, peer, bound.Digest); err != nil {
				t.Fatal(err)
			}
			peer.PID++
		}
		if _, err := service.Bind(t.Context(), req, peer); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("bind beyond the cap = %v", err)
		}
		service.ReleaseBind(id)
		if _, err := service.Bind(t.Context(), req, peer); err != nil {
			t.Fatalf("bind with a free slot = %v", err)
		}
	})

	for _, action := range []string{
		"idle release", "shutdown", "transient disconnect", "killed process", "death during retry",
	} {
		t.Run("Should check Codex loss after "+action, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, req, first, _ := hostedCodexLaunch(t)
				reported := make(chan string, 2)
				service.projectionFailed = func(_ context.Context, id string) { reported <- id }
				bound, err := service.Bind(t.Context(), req, first)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := service.StreamProjection(t.Context(), bound.BindID, first, bound.Digest); err != nil {
					t.Fatal(err)
				}
				defer service.ReleaseSession(t.Context(), req.SessionID)
				service.bindNonceTTL = time.Second
				var alive atomic.Bool
				alive.Store(action != "killed process")
				service.peerAlive = func(int) bool { return alive.Load() }
				service.TrackProxyStream(bound.BindID, first)()
				switch action {
				case "transient disconnect", "death during retry":
					<-time.After(service.bindNonceTTL)
					synctest.Wait()
					if len(reported) != 0 {
						t.Fatal("reported a live proxy during the retry delay")
					}
					if action == "death during retry" {
						alive.Store(false)
					} else {
						defer service.TrackProxyStream(bound.BindID, first)()
					}
				case "idle release":
					service.ReleaseBind(bound.BindID)
					service.ReleaseSession(t.Context(), req.SessionID)
				case "shutdown":
					service.ReleaseBind(bound.BindID)
					if err := service.StopHostedWatches(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				<-time.After(3 * service.bindNonceTTL)
				synctest.Wait()
				want := 0
				if !alive.Load() {
					want = 1
					if _, ready := service.InitialToolDigest(req.SessionID); ready {
						t.Fatal("dead proxy still owns readiness")
					}
				}
				if len(reported) != want {
					t.Fatalf("notices = %d, want %d", len(reported), want)
				}
				if launch := service.launches[req.SessionID]; launch != nil && launch.watch != nil {
					t.Fatal("disconnect check left a permanent timer")
				}
			})
		})
	}

	t.Run("Should keep an unreadable Codex process but retire a zombie before the parent reaps it", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, req, peer, _ := hostedCodexLaunch(t)
			defer service.ReleaseSession(t.Context(), req.SessionID)
			var reports atomic.Int32
			service.projectionFailed = func(context.Context, string) { reports.Add(1) }
			bound, err := service.Bind(t.Context(), req, peer)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err != nil {
				t.Fatal(err)
			}
			receipt := HostedServedRequest{BindID: bound.BindID, Digest: "served"}
			if err := service.ReportServedCatalog(t.Context(), receipt, peer); err != nil {
				t.Fatal(err)
			}
			// Signal zero succeeds in both cases. The zombie has no usable start time.
			var zombie atomic.Bool
			service.inspectProcess = func(pid int) (procutil.ScannedProcess, error) {
				if !zombie.Load() {
					return procutil.ScannedProcess{}, os.ErrPermission
				}
				return procutil.ScannedProcess{PID: pid, Zombie: true}, nil
			}
			service.TrackProxyStream(bound.BindID, peer)()
			<-time.After(service.bindNonceTTL)
			synctest.Wait()
			_, ready := service.InitialToolDigest(req.SessionID)
			if !ready || service.ServedCatalogDigest(req.SessionID) != receipt.Digest || reports.Load() != 0 {
				t.Fatal("an inspection failure retired a live proxy")
			}
			zombie.Store(true)
			<-time.After(service.bindNonceTTL)
			synctest.Wait()
			_, ready = service.InitialToolDigest(req.SessionID)
			if ready || service.ServedCatalogDigest(req.SessionID) != "" || reports.Load() != 1 {
				t.Fatal("expected the zombie to lose readiness and its receipt, with one loss report")
			}
		})
	})

	t.Run("Should replace a dead Codex proxy before the first tools list", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service, req, first, second := hostedCodexLaunch(t)
		old, err := service.Bind(ctx, req, first)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.StreamProjection(ctx, old.BindID, first, old.Digest); err != nil {
			t.Fatal(err)
		}
		service.peerAlive = func(pid int) bool { return pid == second.PID }
		next, err := service.Bind(ctx, req, second)
		if err != nil {
			t.Fatal(err)
		}
		if _, ready := service.InitialToolDigest(req.SessionID); ready {
			t.Fatal("replacement inherited readiness")
		}
		if _, err := service.StreamProjection(ctx, next.BindID, second, next.Digest); err != nil {
			t.Fatal(err)
		}
		if err := service.ReportServedCatalog(
			ctx,
			HostedServedRequest{BindID: old.BindID, Digest: "old"},
			first,
		); !errors.Is(
			err,
			ErrHostedBindNotFound,
		) {
			t.Fatalf("late receipt = %v", err)
		}
		if err := service.WaitForBind(ctx, req.SessionID); err != nil {
			t.Fatal(err)
		}
		if got := service.ServedCatalogDigest(req.SessionID); got != "" {
			t.Fatalf("unexpected receipt = %q", got)
		}
	})

	t.Run("Should refuse replacements when the first Codex parent was unreadable", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service, req, first, second := hostedCodexLaunch(t)
		inspect := service.inspectProcess
		service.inspectProcess = func(int) (procutil.ScannedProcess, error) {
			return procutil.ScannedProcess{}, os.ErrPermission
		}
		bound, err := service.Bind(ctx, req, first)
		if err != nil {
			t.Fatal(err)
		}
		service.inspectProcess = inspect
		if _, err := service.Bind(ctx, req, second); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("unverified sibling = %v", err)
		}
		if _, err := service.StreamProjection(ctx, bound.BindID, first, bound.Digest); err != nil {
			t.Fatal(err)
		}
		service.ReleaseBind(bound.BindID)
		if _, err := service.Bind(ctx, req, second); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("unverified replacement = %v", err)
		}
	})

	t.Run("Should reject other Codex runtimes before and after release", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		service, req, first, second := hostedCodexLaunch(t)
		bound, err := service.Bind(ctx, req, first)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.StreamProjection(ctx, bound.BindID, first, bound.Digest); err != nil {
			t.Fatal(err)
		}
		child, err := service.inspectProcess(first.PID)
		if err != nil {
			t.Fatal(err)
		}
		original := service.proxyParent(child.PPID, child.StartedAt)
		for _, parent := range []hostedParent{{}, {pid: original.pid + 1, started: original.started},
			{pid: original.pid, started: original.started.Add(time.Second)}} {
			service.inspectProcess = hostedTestInspector(parent, child.StartedAt)
			if _, err := service.Bind(ctx, req, second); !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("Bind(parent=%v) = %v", parent, err)
			}
		}
		service.ReleaseBind(bound.BindID)
		if _, err := service.Bind(ctx, req, second); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("Bind(reused parent PID) = %v", err)
		}
		service.inspectProcess = hostedTestInspector(original, child.StartedAt)
		wrong := req
		wrong.Nonce = "wrong"
		if _, err := service.Bind(ctx, wrong, second); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("Bind(wrong nonce) = %v", err)
		}
		if _, err := service.Launch(ctx, HostedLaunchRequest{SessionID: req.SessionID, Codex: true}); err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(ctx, req.SessionID); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Bind(ctx, req, second); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("Bind(replaced launch) = %v", err)
		}
	})

	t.Run("Should admit a new process that reused a retired Codex PID", func(t *testing.T) {
		t.Parallel()
		service, req, peer, _ := hostedCodexLaunch(t)
		first, err := service.Bind(t.Context(), req, peer)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.StreamProjection(t.Context(), first.BindID, peer, first.Digest); err != nil {
			t.Fatal(err)
		}
		service.ReleaseBind(first.BindID)
		if _, err := service.Bind(t.Context(), req, peer); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("retired proxy replay = %v", err)
		}
		child, err := service.inspectProcess(peer.PID)
		if err != nil {
			t.Fatal(err)
		}
		parent := service.proxyParent(child.PPID, child.StartedAt)
		service.inspectProcess = hostedTestInspector(parent, child.StartedAt.Add(time.Second))
		next, err := service.Bind(t.Context(), req, peer)
		if err != nil || next.BindID == first.BindID {
			t.Fatalf("bind with reused PID = %q, %v", next.BindID, err)
		}
		if _, retained := service.launchRecord(req.SessionID).retired[peer.PID]; retained {
			t.Fatal("the previous process identity was retained after PID reuse")
		}
	})

	t.Run("Should cancel a delayed loss notice when Codex reconnects", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, req, first, second := hostedCodexLaunch(t)
			defer service.ReleaseSession(t.Context(), req.SessionID)
			report := make(chan context.Context)
			resume := make(chan struct{})
			defer close(resume)
			service.projectionFailed = func(ctx context.Context, _ string) {
				report <- ctx
				<-resume
			}
			confirm := func(peer PeerInfo) string {
				t.Helper()
				bound, err := service.Bind(t.Context(), req, peer)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err != nil {
					t.Fatal(err)
				}
				return bound.BindID
			}
			service.ReleaseBind(confirm(first))
			notice := <-report
			confirm(second)
			if !errors.Is(notice.Err(), context.Canceled) {
				t.Fatal("delayed loss callback still owns a healthy launch")
			}
		})
	})

	t.Run("Should join a running Codex loss report at shutdown", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, req, peer, _ := hostedCodexLaunch(t)
			type launchKey struct{}
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), launchKey{}, req.SessionID))
			defer cancel()
			server, err := service.Launch(
				ctx,
				HostedLaunchRequest{SessionID: req.SessionID, Codex: true, EagerTools: true},
			)
			if err != nil {
				t.Fatal(err)
			}
			cancel()
			req.Nonce = hostedLaunchNonce(t, server.Args)
			if err := service.ArmLaunch(t.Context(), req.SessionID); err != nil {
				t.Fatal(err)
			}
			started := make(chan context.Context, 1)
			finish := make(chan struct{})
			service.projectionFailed = func(ctx context.Context, _ string) {
				started <- ctx
				<-finish
			}
			bound, err := service.Bind(t.Context(), req, peer)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err != nil {
				t.Fatal(err)
			}
			service.ReleaseBind(bound.BindID)
			report := <-started
			if report.Value(launchKey{}) != req.SessionID || report.Err() != nil {
				t.Error("loss report did not retain the detached launch context")
			}
			shutdown, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			if err := service.StopHostedWatches(shutdown); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("shutdown with a blocked callback = %v, want deadline exceeded", err)
			}
			if !errors.Is(report.Err(), context.Canceled) {
				t.Error("shutdown did not cancel the report")
			}
			stopped := make(chan error, 1)
			go func() { stopped <- service.StopHostedWatches(t.Context()) }()
			synctest.Wait()
			select {
			case err := <-stopped:
				close(finish)
				t.Fatalf("shutdown returned before the report finished: %v", err)
			default:
			}
			close(finish)
			if err := <-stopped; err != nil {
				t.Fatal(err)
			}
		})
	})

	t.Run("Should report a lost Codex connection only after the reconnect window", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, req, first, _ := hostedCodexLaunch(t)
			reported := make(chan string, 1)
			service.projectionFailed = func(_ context.Context, id string) { reported <- id }
			bound, err := service.Bind(t.Context(), req, first)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.StreamProjection(t.Context(), bound.BindID, first, bound.Digest); err != nil {
				t.Fatal(err)
			}
			service.ReleaseBind(bound.BindID)
			synctest.Wait()
			if len(reported) != 0 {
				t.Fatal("reported loss before reconnect deadline")
			}
			select {
			case id := <-reported:
				if id != req.SessionID {
					t.Fatalf("reported session = %q", id)
				}
			case <-time.After(2 * service.bindNonceTTL):
				t.Fatal("no loss notification")
			}
		})
	})

	t.Run("Should replace a bind that its stopped proxy never confirmed", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		stopped := 0
		service.peerAlive = func(pid int) bool { return pid != stopped }
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-unconfirmed"})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-unconfirmed"); err != nil {
			t.Fatal(err)
		}
		request := HostedBindRequest{SessionID: "sess-unconfirmed", Nonce: hostedLaunchNonce(t, launch.Args)}
		first := hostedTestPeer(executable)
		replacement := first
		replacement.PID++
		bound, err := service.Bind(t.Context(), request, first)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Bind(t.Context(), request, replacement); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("second proxy beside a live one = %v, want invalid nonce", err)
		}
		stopped = first.PID
		if _, _, err := service.ActivationCatalog(t.Context(), "sess-unconfirmed"); !errors.Is(
			err,
			ErrHostedBindNotFound,
		) {
			t.Fatalf("catalog of a stopped proxy = %v, want no bind", err)
		}
		if _, err := service.ToolDigest(t.Context(), "sess-unconfirmed"); !errors.Is(err, ErrHostedBindNotFound) {
			t.Fatalf("tool digest of a stopped proxy = %v, want no bind", err)
		}
		replaced, err := service.Bind(t.Context(), request, replacement)
		if err != nil || replaced.Digest != bound.Digest {
			t.Fatalf("replacement bind = %#v, %v, want the first projection", replaced, err)
		}
		if _, err := service.StreamProjection(t.Context(), bound.BindID, first, bound.Digest); !errors.Is(
			err,
			ErrHostedPeerInvalid,
		) {
			t.Fatalf("stream of the stopped proxy = %v, want an invalid peer", err)
		}
		if _, err := service.StreamProjection(
			t.Context(), replaced.BindID, replacement, replaced.Digest,
		); err != nil {
			t.Fatal(err)
		}
		stopped = replacement.PID
		if _, err := service.Bind(t.Context(), request, first); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("bind after the confirmation = %v, want consumed nonce", err)
		}
	})

	for _, late := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should require projection completion before the deadline late=%t", late),
			func(t *testing.T) {
				t.Parallel()
				now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
				executable := hostedTestExecutable(t, "compozy")
				registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
				if late {
					registry.onListed = func() { now = now.Add(time.Hour) }
				}
				service := newHostedTestService(t, executable, registry, func() time.Time { return now })
				peer := hostedTestPeer(executable)
				bound := hostedTestBind(t, service, "sess-projection-deadline", peer)
				if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err != nil {
					t.Fatal(err)
				}
				// Negotiation may return after the deadline even when projection was on time.
				now = now.Add(time.Hour)
				err := service.WaitForBind(t.Context(), "sess-projection-deadline")
				if late && !errors.Is(err, ErrHostedBindTimeout) {
					t.Fatalf("WaitForBind(late projection) = %v, want timeout", err)
				}
				if !late && err != nil {
					t.Fatalf("WaitForBind(on-time projection) = %v", err)
				}
			},
		)
	}

	t.Run("Should rearm a released proxy without replacing the provider session", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{
			SessionID: "sess-reconnect", ProfileID: "profile-a", WorkspaceID: "ws-1", AgentName: "agy",
		})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-reconnect"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		request := HostedBindRequest{SessionID: "sess-reconnect", Nonce: hostedLaunchNonce(t, launch.Args)}
		peer := hostedTestPeer(executable)
		first, err := service.Bind(t.Context(), request, peer)
		if err != nil {
			t.Fatalf("Bind(first proxy) error = %v", err)
		}
		if _, err := service.StreamProjection(t.Context(), first.BindID, peer, first.Digest); err != nil {
			t.Fatal(err)
		}
		if err := service.WaitForBind(t.Context(), request.SessionID); err != nil {
			t.Fatalf("WaitForBind() = %v", err)
		}
		if err := service.BindRun(t.Context(), request.SessionID, "run-reconnect", 7); err != nil {
			t.Fatalf("BindRun() error = %v", err)
		}
		now = now.Add(time.Hour)
		otherPeer := peer
		otherPeer.PID++
		if err := service.ReleaseBindForPeer(
			t.Context(),
			first.BindID,
			otherPeer,
		); !errors.Is(
			err,
			ErrHostedPeerInvalid,
		) {
			t.Fatalf("ReleaseBindForPeer(other peer) error = %v, want ErrHostedPeerInvalid", err)
		}
		if _, err := service.Bind(t.Context(), request, otherPeer); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("Bind(after unauthorized release) error = %v, want ErrHostedNonceInvalid", err)
		}
		if err := service.ReleaseBindForPeer(t.Context(), first.BindID, peer); err != nil {
			t.Fatalf("ReleaseBindForPeer() error = %v", err)
		}
		peer.PID++
		reconnected, err := service.Bind(t.Context(), request, peer)
		if err != nil {
			t.Fatalf("Bind(restarted proxy) error = %v", err)
		}
		if _, err := service.StreamProjection(t.Context(), reconnected.BindID, peer, reconnected.Digest); err != nil {
			t.Fatal(err)
		}
		if err := service.WaitForBind(t.Context(), request.SessionID); err != nil {
			t.Fatalf("WaitForBind(reconnected) = %v", err)
		}
		if reconnected.BindID == first.BindID || reconnected.Scope.ProfileID != "profile-a" ||
			reconnected.Scope.WorkspaceID != "ws-1" || reconnected.Scope.SessionID != request.SessionID ||
			reconnected.Scope.AgentName != "agy" || reconnected.Scope.RunID != "run-reconnect" ||
			reconnected.Scope.Generation != 7 {
			t.Fatalf("reconnected binding = %#v, want a new bind with the same scope and active run", reconnected)
		}
		if _, err := service.Projection(t.Context(), first.BindID, peer); !errors.Is(err, ErrHostedBindNotFound) {
			t.Fatalf("Projection(released bind) error = %v, want ErrHostedBindNotFound", err)
		}
		service.ReleaseBind(first.BindID)
		if _, err := service.Bind(t.Context(), request, peer); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("Bind(concurrent proxy after stale release) error = %v, want ErrHostedNonceInvalid", err)
		}
		if _, err := service.Projection(t.Context(), reconnected.BindID, peer); err != nil {
			t.Fatalf("Projection(reconnected bind) error = %v", err)
		}
	})

	t.Run("Should expire the reconnect window after an authenticated release", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-reconnect-expired"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-reconnect-expired"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		request := HostedBindRequest{SessionID: "sess-reconnect-expired", Nonce: hostedLaunchNonce(t, launch.Args)}
		peer := hostedTestPeer(executable)
		bind, err := service.Bind(t.Context(), request, peer)
		if err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		now = now.Add(time.Hour)
		if err := service.ReleaseBindForPeer(t.Context(), bind.BindID, peer); err != nil {
			t.Fatalf("ReleaseBindForPeer() error = %v", err)
		}
		now = now.Add(3 * time.Second)
		// A stale release must not reopen the window armed by the authenticated release.
		service.ReleaseBind(bind.BindID)
		if _, err := service.Bind(t.Context(), request, peer); !errors.Is(err, ErrHostedNonceExpired) {
			t.Fatalf("Bind(expired reconnect window) error = %v, want ErrHostedNonceExpired", err)
		}
	})

	t.Run(
		"Should reject concurrent binds and stale or expired launches without leaks",
		func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
			executable := hostedTestExecutable(t, "compozy")
			registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
			service := newHostedTestService(t, executable, registry, func() time.Time { return now })

			launch, err := service.Launch(t.Context(), HostedLaunchRequest{
				SessionID:   "sess-1",
				ProfileID:   "profile-a",
				WorkspaceID: "ws-1",
				AgentName:   "codex",
			})
			if err != nil {
				t.Fatalf("Launch() error = %v", err)
			}
			nonce := hostedLaunchNonce(t, launch.Args)
			peer := hostedTestPeer(executable)
			now = now.Add(time.Minute)
			_, err = service.Bind(t.Context(), HostedBindRequest{SessionID: "sess-1", Nonce: nonce}, peer)
			if !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("Bind(before ArmLaunch) error = %v, want ErrHostedNonceInvalid", err)
			}
			if err = service.ArmLaunch(t.Context(), "sess-1"); err != nil {
				t.Fatalf("ArmLaunch() error = %v", err)
			}

			bind, err := service.Bind(t.Context(), HostedBindRequest{SessionID: "sess-1", Nonce: nonce}, peer)
			if err != nil {
				t.Fatalf("Bind() error = %v", err)
			}
			if bind.Scope.ProfileID != "profile-a" || bind.Scope.SessionID != "sess-1" ||
				bind.Scope.WorkspaceID != "ws-1" || bind.Scope.AgentName != "codex" {
				t.Fatalf("bind scope = %#v, want launch scope", bind.Scope)
			}

			now = now.Add(3 * time.Second)
			restartedPeer := peer
			restartedPeer.PID++
			_, err = service.Bind(
				t.Context(),
				HostedBindRequest{SessionID: "sess-1", Nonce: nonce},
				restartedPeer,
			)
			if !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("Bind(restarted provider with consumed launch) error = %v, want ErrHostedNonceInvalid", err)
			}
			relaunch, err := service.Launch(t.Context(), HostedLaunchRequest{
				SessionID: "sess-1", ProfileID: "profile-a", WorkspaceID: "ws-1", AgentName: "codex",
			})
			if err != nil {
				t.Fatalf("Launch(restarted provider) error = %v", err)
			}
			restartedNonce := hostedLaunchNonce(t, relaunch.Args)
			if err = service.ArmLaunch(t.Context(), "sess-1"); err != nil {
				t.Fatalf("ArmLaunch(restarted provider) error = %v", err)
			}
			restarted, err := service.Bind(
				t.Context(), HostedBindRequest{SessionID: "sess-1", Nonce: restartedNonce}, restartedPeer,
			)
			if err != nil || restarted.BindID == bind.BindID {
				t.Fatalf("Bind(restarted provider) = %#v error=%v, want distinct bind", restarted, err)
			}

			_, err = service.Bind(
				t.Context(),
				HostedBindRequest{SessionID: "sess-1", Nonce: nonce},
				restartedPeer,
			)
			if !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("Bind(stale launch nonce) error = %v, want ErrHostedNonceInvalid", err)
			}

			expiring, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-expired"})
			if err != nil {
				t.Fatalf("Launch(expired) error = %v", err)
			}
			expiredNonce := hostedLaunchNonce(t, expiring.Args)
			now = now.Add(time.Minute)
			if err = service.ArmLaunch(t.Context(), "sess-expired"); err != nil {
				t.Fatalf("ArmLaunch(expired) error = %v", err)
			}
			now = now.Add(3 * time.Second)

			_, err = service.Bind(t.Context(), HostedBindRequest{SessionID: "sess-expired", Nonce: expiredNonce}, peer)
			if !errors.Is(err, ErrHostedNonceExpired) {
				t.Fatalf("expired Bind() error = %v, want ErrHostedNonceExpired", err)
			}
			if strings.Contains(err.Error(), expiredNonce) {
				t.Fatalf("expired Bind() leaked nonce in error: %q", err.Error())
			}

			service.ReleaseBind(restarted.BindID)
			service.ReleaseSession(t.Context(), "sess-1")
			_, err = service.Bind(
				t.Context(),
				HostedBindRequest{SessionID: "sess-1", Nonce: restartedNonce},
				restartedPeer,
			)
			if !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("Bind(after ReleaseSession) error = %v, want ErrHostedNonceInvalid", err)
			}
		},
	)
}

func TestHostedProjectionResponse(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the registry-owned projection order", func(t *testing.T) {
		t.Parallel()

		views := []tools.ToolView{
			hostedToolView("compozy__zeta"),
			hostedToolView("compozy__alpha"),
		}

		projection := hostedProjectionResponse(views, new(hostedProjectionDigestMemo))
		if got, want := hostedToolIDs(
			projection.Tools,
		), []string{
			"compozy__alpha",
			"compozy__zeta",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("projection tools = %#v, want %#v", got, want)
		}
		if got, want := hostedToolIDs(views), []string{"compozy__zeta", "compozy__alpha"}; !slices.Equal(got, want) {
			t.Fatalf("registry-owned views = %#v, want %#v", got, want)
		}
	})

	t.Run("Should reuse only identical snapshots after a fresh listing", func(t *testing.T) {
		t.Parallel()

		view := hostedToolView("mcp__echo__ping")
		view.Descriptor.Source = tools.SourceRef{Kind: tools.SourceMCP, RawServerName: "echo"}
		registry := &hostedRegistryStub{views: []tools.ToolView{view}}
		record := &hostedBindRecord{digestMemo: new(hostedProjectionDigestMemo)}
		read := func() HostedProjectionResponse {
			t.Helper()
			response, err := buildHostedProjection(t.Context(), registry, record)
			if err != nil || len(response.Tools) != 1 {
				t.Fatalf("projection tools=%d, err=%v", len(response.Tools), err)
			}
			requireHostedProjectionDigest(t, response)
			return response
		}
		first := read()
		if again := read(); &again.Tools[0] != &first.Tools[0] {
			t.Fatal("identical listing rebuilt the immutable tool snapshot")
		}
		if got := registry.listCallCount(); got != 2 {
			t.Fatalf("registry listings = %d, want 2", got)
		}
		view.Decision.ApprovalRequired = true
		registry.replaceViews([]tools.ToolView{view})
		changed := read()
		if !changed.Tools[0].Decision.ApprovalRequired || first.Tools[0].Decision.ApprovalRequired ||
			changed.Digest == first.Digest || changed.Catalog.Digest != first.Catalog.Digest {
			t.Fatal("policy change must update the projection alone and preserve the prior snapshot")
		}
		view.Descriptor.Source.RawServerName = "replacement"
		registry.replaceViews([]tools.ToolView{view})
		replaced := read()
		if replaced.Catalog.Servers["replacement"] != 1 || replaced.Catalog.Servers["echo"] != 0 ||
			replaced.Catalog.Digest == changed.Catalog.Digest || changed.Catalog.Servers["echo"] != 1 {
			t.Fatal("source change must replace the advertised catalog without mutating the prior snapshot")
		}
	})

	t.Run("Should reuse sorted snapshots when cloning normalizes empty metadata", func(t *testing.T) {
		t.Parallel()

		memo := new(hostedProjectionDigestMemo)
		views := []tools.ToolView{hostedToolView("compozy__alpha")}
		first := memo.snapshot(views)
		view := &views[0]
		view.Descriptor.Toolsets = []tools.ToolsetID{}
		view.Descriptor.Tags = []string{}
		view.Descriptor.SearchHints = []string{}
		view.Availability.ReasonCodes = []tools.ReasonCode{}
		view.Decision.ReasonCodes = []tools.ReasonCode{}
		again := memo.snapshot(views)
		requireHostedProjectionDigest(t, again)
		if &again.Tools[0] != &first.Tools[0] || again.Digest != first.Digest {
			t.Fatal("canonical empty metadata rebuilt the snapshot")
		}
		if view.Descriptor.Tags == nil || view.Decision.ReasonCodes == nil {
			t.Fatal("normalization mutated the registry listing")
		}

		view.Descriptor.Backend.RequiresCapabilities = []string{}
		changed := memo.snapshot(views)
		requireHostedProjectionDigest(t, changed)
		if changed.Tools[0].Descriptor.Backend.RequiresCapabilities == nil ||
			first.Tools[0].Descriptor.Backend.RequiresCapabilities != nil {
			t.Fatal("snapshot lost the distinction between nil and empty backend capabilities")
		}
	})

	t.Run("Should preserve empty projection encoding and digest", func(t *testing.T) {
		t.Parallel()

		memo := new(hostedProjectionDigestMemo)
		for _, views := range [][]tools.ToolView{nil, {}} {
			projection := hostedProjectionResponse(views, memo)
			if projection.Tools != nil {
				t.Fatalf("empty projection tools = %#v, want nil", projection.Tools)
			}
			requireHostedProjectionDigest(t, projection)
		}
	})

	t.Run("Should isolate digest snapshots from input and output mutations", func(t *testing.T) {
		t.Parallel()

		for _, testCase := range []struct {
			name   string
			output bool
		}{
			{name: "Should isolate backend capabilities supplied by the caller"},
			{name: "Should isolate backend capabilities returned to the caller", output: true},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				memo := new(hostedProjectionDigestMemo)
				views := []tools.ToolView{hostedToolView("compozy__alpha")}
				views[0].Descriptor.Backend.RequiresCapabilities = []string{"files.read"}
				first := hostedProjectionResponse(views, memo)
				if testCase.output {
					views = first.Tools
				}
				views[0].Descriptor.Backend.RequiresCapabilities[0] = "files.write"
				changed := hostedProjectionResponse(views, memo)
				requireHostedProjectionDigest(t, changed)
				if changed.Digest == first.Digest {
					t.Fatal("backend capability mutation retained the previous digest")
				}
			})
		}

		memo := new(hostedProjectionDigestMemo)
		views := []tools.ToolView{hostedToolView("compozy__alpha")}
		first := hostedProjectionResponse(views, memo)
		views[0].Descriptor.DisplayTitle = "Input changed"
		changed := hostedProjectionResponse(views, memo)
		requireHostedProjectionDigest(t, changed)
		if changed.Digest == first.Digest {
			t.Fatal("input mutation retained the previous digest")
		}
		changed.Tools[0].Descriptor.InputSchema = json.RawMessage(`{"type":"array"}`)
		changed.Tools[0].Decision.ReasonCodes = []tools.ReasonCode{tools.ReasonPolicyDenied}
		fromOutput := hostedProjectionResponse(changed.Tools, memo)
		requireHostedProjectionDigest(t, fromOutput)
		if fromOutput.Digest == changed.Digest {
			t.Fatal("output mutation retained the previous digest")
		}
		fromOutput.Tools[0].Descriptor.InputSchema[0] = '!'
		invalid := hostedProjectionResponse(fromOutput.Tools, memo)
		if invalid.Digest != "" {
			t.Fatalf("mutated raw schema digest = %q, want empty", invalid.Digest)
		}
		original := hostedProjectionResponse(first.Tools, memo)
		if original.Digest != first.Digest {
			t.Fatalf("original digest = %q, want %q", original.Digest, first.Digest)
		}
	})

	t.Run("Should return an empty digest for invalid schema JSON and recover after repair", func(t *testing.T) {
		t.Parallel()

		memo := new(hostedProjectionDigestMemo)
		views := []tools.ToolView{hostedToolView("compozy__alpha")}
		valid := hostedProjectionResponse(views, memo)
		for _, schema := range []string{`{"type":`, ``, `{"type":`} {
			views[0].Descriptor.InputSchema = json.RawMessage(schema)
			projection := hostedProjectionResponse(views, memo)
			if schema == "" {
				requireHostedProjectionDigest(t, projection)
			} else if projection.Digest != "" {
				t.Fatalf("invalid schema digest = %q, want empty", projection.Digest)
			}
		}
		repaired := hostedProjectionResponse(valid.Tools, memo)
		if repaired.Digest != valid.Digest {
			t.Fatalf("repaired digest = %q, want %q", repaired.Digest, valid.Digest)
		}
	})

	t.Run("Should keep concurrent digest snapshots isolated", func(t *testing.T) {
		t.Parallel()

		memo := new(hostedProjectionDigestMemo)
		var group sync.WaitGroup
		for _, id := range []tools.ToolID{"compozy__alpha", "compozy__beta"} {
			group.Go(func() {
				views := []tools.ToolView{hostedToolView(id)}
				for range 8 {
					requireHostedProjectionDigest(t, hostedProjectionResponse(views, memo))
				}
			})
		}
		group.Wait()
	})

	cases := []struct {
		name   string
		change func(*tools.ToolView)
	}{
		{name: "Should detect tool identity changes", change: func(v *tools.ToolView) {
			v.Descriptor.ID = "compozy__beta"
		}},
		{name: "Should detect input schema changes with the same declared digest", change: func(v *tools.ToolView) {
			v.Descriptor.InputSchema = json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)
		}},
		{name: "Should detect output schema changes with the same declared digest", change: func(v *tools.ToolView) {
			v.Descriptor.OutputSchema = json.RawMessage(`{"type":"array"}`)
		}},
		{name: "Should detect source and workspace identity changes", change: func(v *tools.ToolView) {
			v.Descriptor.Source.WorkspaceID = "workspace-2"
			v.Descriptor.Source.ResourceVersion = "version-2"
		}},
		{name: "Should detect backend changes", change: func(v *tools.ToolView) {
			v.Descriptor.Backend.NativeName = "changed_handler"
		}},
		{name: "Should detect presentation changes", change: func(v *tools.ToolView) {
			v.Descriptor.FriendlyVerb = "Reading <details>"
		}},
		{name: "Should detect description changes", change: func(v *tools.ToolView) {
			v.Descriptor.Description = "Changed description"
		}},
		{name: "Should detect toolset and search metadata changes", change: func(v *tools.ToolView) {
			v.Descriptor.Toolsets = []tools.ToolsetID{tools.ToolsetIDCatalog}
			v.Descriptor.Tags = []string{"changed"}
			v.Descriptor.SearchHints = []string{"changed hint"}
		}},
		{name: "Should detect declared schema digest changes", change: func(v *tools.ToolView) {
			v.Descriptor.InputSchemaDigest = "changed-input"
			v.Descriptor.OutputSchemaDigest = "changed-output"
		}},
		{name: "Should detect risk and visibility changes", change: func(v *tools.ToolView) {
			v.Descriptor.Visibility = tools.VisibilityOperator
			v.Descriptor.Risk = tools.RiskMutating
			v.Descriptor.ReadOnly = false
			v.Descriptor.Destructive = true
			v.Descriptor.OpenWorld = true
			v.Descriptor.RequiresInteraction = true
			v.Descriptor.ConcurrencySafe = true
			v.Descriptor.SetMaxResultBytes(2048)
		}},
		{name: "Should detect live availability changes", change: func(v *tools.ToolView) {
			v.Availability.Executable = false
			v.Availability.ReasonCodes = []tools.ReasonCode{tools.ReasonBackendUnhealthy}
		}},
		{name: "Should detect live policy changes", change: func(v *tools.ToolView) {
			v.Decision.Callable = false
			v.Decision.ApprovalRequired = true
			v.Decision.SessionPolicyResult = "denied"
			v.Decision.ReasonCodes = []tools.ReasonCode{tools.ReasonPolicyDenied}
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			memo := new(hostedProjectionDigestMemo)
			views := []tools.ToolView{hostedToolView("compozy__alpha")}
			views[0].Descriptor.InputSchemaDigest = "declared-input"
			views[0].Descriptor.OutputSchemaDigest = "declared-output"
			first := hostedProjectionResponse(views, memo)
			requireHostedProjectionDigest(t, first)
			testCase.change(&views[0])
			for range 2 {
				changed := hostedProjectionResponse(views, memo)
				requireHostedProjectionDigest(t, changed)
				if changed.Digest == first.Digest {
					t.Fatal("changed projection retained the previous digest")
				}
			}
		})
	}
}

func requireHostedProjectionDigest(t *testing.T, projection HostedProjectionResponse) {
	t.Helper()

	payload, err := json.Marshal(projection.Tools)
	if err != nil {
		t.Fatalf("json.Marshal(projection.Tools) error = %v", err)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(payload))
	if projection.Digest != want {
		t.Fatalf("projection digest = %q, want canonical JSON SHA256 %q", projection.Digest, want)
	}
}

func TestHostedServiceValidatesPeerAndBinaryFailClosed(t *testing.T) {
	t.Parallel()

	t.Run("Should reject invalid peer metadata without consuming the launch nonce", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		otherExecutable := hostedTestExecutable(t, "other-compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })

		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-1"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-1"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		nonce := hostedLaunchNonce(t, launch.Args)

		_, err = service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-1", Nonce: nonce},
			PeerInfo{Supported: false, PID: 10, UID: os.Getuid(), ExecutablePath: executable},
		)
		if !errors.Is(err, ErrHostedPeerInvalid) {
			t.Fatalf("unsupported peer Bind() error = %v, want ErrHostedPeerInvalid", err)
		}

		_, err = service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-1", Nonce: nonce},
			hostedTestPeer(otherExecutable),
		)
		if !errors.Is(err, ErrHostedBinaryInvalid) {
			t.Fatalf("wrong binary Bind() error = %v, want ErrHostedBinaryInvalid", err)
		}

		if _, err = service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-1", Nonce: nonce},
			hostedTestPeer(executable),
		); err != nil {
			t.Fatalf("Bind(valid after failed validation) error = %v", err)
		}
	})

	t.Run("Should accept the same executable file through an alternate filesystem path", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		alternate := filepath.Join(t.TempDir(), "compozy-hardlink")
		if err := os.Link(executable, alternate); err != nil {
			t.Fatalf("Link(%q, %q) error = %v", executable, alternate, err)
		}
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })

		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-1"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-1"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		nonce := hostedLaunchNonce(t, launch.Args)
		peer := hostedTestPeer(alternate)

		bind, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-1", Nonce: nonce},
			peer,
		)
		if err != nil {
			t.Fatalf("Bind(peer with alternate executable path) error = %v", err)
		}
		if _, err := service.Projection(t.Context(), bind.BindID, peer); err != nil {
			t.Fatalf("Projection(peer with alternate executable path) error = %v", err)
		}
	})
}

type hostedRouterRenderer struct{ request ToolComponentRequest }

func (r *hostedRouterRenderer) RenderForTool(_ context.Context, req ToolComponentRequest) {
	r.request = req
}

func TestHostedServiceProjectionAndCallUseRegistryScope(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should carry the executed result contract without a target in the proxy listing [UT-084]",
		func(t *testing.T) {
			t.Parallel()
			executable := hostedTestExecutable(t, "compozy")
			peer := hostedTestPeer(executable)
			target := hostedRuntimeNativeTool("compozy__hosted_views", tools.RiskRead, true)
			target.Descriptor = hostedResultViewDescriptor(t)
			target.Call = func(context.Context, tools.Scope, tools.CallRequest) (tools.ToolResult, error) {
				return tools.ToolResult{Structured: json.RawMessage(`{"record":{"id":"target"}}`)}, nil
			}
			registry := hostedRuntimeRegistry(t, tools.DefaultPolicyInputs(), nil, target)
			service := newHostedTestService(t, executable, registry, time.Now)
			bind := hostedTestBind(t, service, "session", peer)
			bind.Tools = []tools.ToolView{hostedRouterView(t), hostedBuiltinTestView(tools.ToolIDToolList)}
			proxy := newHostedProxyClientStub(bind)
			proxy.block = func(req HostedCallRequest) (HostedCallResponse, error) {
				result, err := service.Call(t.Context(), req, peer)
				if err == nil && (result.EffectiveToolID != target.Descriptor.ID || !result.RequiresStructured) {
					t.Error("missing execution metadata for the compact result")
				}
				return result, err
			}
			session := startHostedBudgetProxy(t, proxy, HostedProxyOptions{Catalog: true}, nil)
			result, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
				Name:      tools.ToolIDToolCall.String(),
				Arguments: map[string]string{"tool_id": target.Descriptor.ID.String()},
			})
			if err != nil || result.IsError || !strings.Contains(fmt.Sprint(result.StructuredContent), "target") {
				t.Fatalf("compact result = %v, %v", result, err)
			}
		},
	)
	t.Run("Should resolve routed terminals and extension turns before dispatch [UT-054]", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		peer := hostedTestPeer(executable)
		registry := &hostedRegistryStub{
			views: []tools.ToolView{
				hostedRouterView(t),
				hostedToolView(tools.ToolIDTerminalExec),
				hostedToolView("ext__fixture__open"),
			},
		}
		service := newHostedTestService(t, executable, registry, time.Now)
		renderer := &hostedRouterRenderer{}
		service.componentRenderer = renderer
		service.activeTurnID = func(context.Context, string, string, int64) string { return "turn" }
		bind := hostedTestBind(t, service, "session", peer)
		if err := service.BindRun(t.Context(), "session", "run", 1); err != nil {
			t.Fatal(err)
		}
		request := HostedCallRequest{
			BindID:   bind.BindID,
			ToolName: tools.ToolIDToolCall.String(),
			Input:    []byte(`{"tool_id":"compozy__terminal_exec"}`),
		}
		proxy := newHostedProxyClientStub(bind)
		proxy.block = func(req HostedCallRequest) (HostedCallResponse, error) {
			return service.Call(t.Context(), req, peer)
		}
		session := startHostedBudgetProxy(t, proxy, HostedProxyOptions{Catalog: true}, nil)
		terminal := &mcpsdk.CallToolParams{Name: request.ToolName, Arguments: request.Input}
		if result, err := session.CallTool(t.Context(), terminal); err != nil || result.IsError {
			t.Fatalf("active terminal = %v, %v", result, err)
		}
		_, call := registry.lastCall(t)
		if call.ToolID != tools.ToolIDTerminalExec || call.RunID != "run" || call.RoutedBy != tools.ToolIDToolCall {
			t.Fatal("wrong terminal target")
		}
		registry.mu.Lock()
		registry.result = tools.ToolResult{
			Structured: []byte(`{}`),
			Component:  &tools.ToolComponentBinding{Extension: "fixture", Component: "panel"},
		}
		registry.mu.Unlock()
		extension := request
		extension.Input = []byte(`{"tool_id":"ext__fixture__open"}`)
		response, err := service.Call(t.Context(), extension, peer)
		if err != nil {
			t.Fatal(err)
		}
		response.AfterResponse(func() {})
		if renderer.request.ToolID != "ext__fixture__open" || renderer.request.TurnID != "turn" {
			t.Fatalf("render = %+v", renderer.request)
		}
		service.ReleaseRun("session", "run", 1)
		if result, err := session.CallTool(t.Context(), terminal); err != nil || !result.IsError {
			t.Fatalf("released terminal = %v, %v", result, err)
		}
		if _, err := service.Call(t.Context(), request, peer); !errors.Is(err, ErrHostedRunRequired) {
			t.Fatalf("released call = %v", err)
		}
	})

	for _, outcome := range []string{"active", "released", "different run", "different generation", "revoked", "canceled", "aborted"} {
		t.Run("Should revalidate the resumed terminal bind "+outcome, func(t *testing.T) {
			t.Parallel()
			executable := hostedTestExecutable(t, "compozy")
			peer := hostedTestPeer(executable)
			registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView(tools.ToolIDTerminalList)}}
			service := newHostedTestService(t, executable, registry, time.Now)
			bind := hostedTestBind(t, service, "session", peer)
			if err := service.BindRun(t.Context(), "session", "origin", 1); err != nil {
				t.Fatal(err)
			}
			if outcome != "active" {
				service.ReleaseRun("session", "origin", 1)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var wantErr error
			service.awaitResume = func(_ context.Context, sessionID, originRun string) (string, int64, bool) {
				if sessionID != "session" || originRun != "origin" {
					t.Fatalf("waiting on %q/%q", sessionID, originRun)
				}
				runID, generation := "successor", int64(2)
				switch outcome {
				case "revoked":
					service.ReleaseBind(bind.BindID)
					wantErr = ErrHostedBindNotFound
				case "canceled":
					cancel()
					wantErr = context.Canceled
				case "different run":
					runID = "replacement"
					wantErr = ErrHostedRunRequired
				case "different generation":
					generation++
					wantErr = ErrHostedRunRequired
				case "aborted":
					wantErr = ErrHostedRunRequired
					return "", 0, true
				}
				if err := service.BindRun(t.Context(), "session", runID, generation); err != nil {
					t.Fatal(err)
				}
				return "successor", 2, true
			}
			_, err := service.Call(
				ctx,
				HostedCallRequest{BindID: bind.BindID, ToolName: tools.ToolIDTerminalList.String()},
				peer,
			)
			if !errors.Is(err, wantErr) {
				t.Fatalf("call error=%v want %v", err, wantErr)
			}
			if wantErr != nil {
				if direct, bootstrap := registry.callCounts(); direct != 0 || bootstrap != 0 {
					t.Fatal("rejected run reached the registry")
				}
				return
			}
			scope, call := registry.lastCall(t)
			if scope.RunID != "successor" || call.RunID != "successor" || scope.Generation != 2 ||
				call.Generation != 2 {
				t.Fatalf("terminal ran in wrong scope %+v, call %+v", scope, call)
			}
		})
	}

	t.Run("Should project sorted tools and call the registry with hosted scope", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{
			views: []tools.ToolView{
				hostedToolView("compozy__zeta"),
				hostedToolView("compozy__alpha"),
			},
			result: tools.ToolResult{Content: []tools.ToolContent{{Type: "text", Text: "ok"}}},
		}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })

		launch, err := service.Launch(t.Context(), HostedLaunchRequest{
			SessionID:   "sess-1",
			WorkspaceID: "ws-1",
			WorktreeID:  "tree-1",
			AgentName:   "codex",
			Automation:  true,
		})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-1"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		peer := hostedTestPeer(executable)
		bind, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-1", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		)
		if err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		if got, want := hostedToolIDs(bind.Tools), []string{
			"compozy__alpha",
			"compozy__zeta",
		}; !slices.Equal(got, want) {
			t.Fatalf("bind tools = %#v, want sorted session projection %#v", got, want)
		}

		projection, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection() error = %v", err)
		}
		if projection.Digest == "" || projection.Digest != bind.Digest {
			t.Fatalf(
				"projection digest = %q, bind digest = %q, want stable non-empty digest",
				projection.Digest,
				bind.Digest,
			)
		}
		_, err = service.Call(t.Context(), HostedCallRequest{
			BindID: bind.BindID, ToolName: tools.ToolIDTerminalOpen.String(),
		}, peer)
		if !errors.Is(err, ErrHostedRunRequired) {
			t.Fatalf("Call(terminal before BindRun) error = %v, want ErrHostedRunRequired", err)
		}
		_, err = service.Call(t.Context(), HostedCallRequest{
			BindID: bind.BindID, ToolName: "compozy__alpha",
		}, peer)
		if err != nil {
			t.Fatalf("Call(session tool before BindRun) error = %v", err)
		}
		preRunScope, preRunCall := registry.lastCall(t)
		if preRunCall.TrustedWorktreeID != "tree-1" {
			t.Fatalf("hosted call lost the launch worktree: %q", preRunCall.TrustedWorktreeID)
		}
		if preRunScope.RunID != "" || preRunScope.Generation != 0 ||
			preRunCall.RunID != "" || preRunCall.Generation != 0 {
			t.Fatalf("session call identity = scope:%#v call:%#v, want no active run", preRunScope, preRunCall)
		}
		if err = service.BindRun(t.Context(), "sess-1", "run-1", 17); err != nil {
			t.Fatalf("BindRun() error = %v", err)
		}

		_, err = service.Call(t.Context(), HostedCallRequest{
			BindID:        bind.BindID,
			ToolName:      "compozy__alpha",
			ToolCallID:    "call-1",
			CorrelationID: "corr-1",
			Input:         json.RawMessage(`{"message":"hello","approval_token":"client-supplied"}`),
		}, peer)
		if err != nil {
			t.Fatalf("Call() error = %v", err)
		}

		scope, call := registry.lastCall(t)
		if scope.SessionID != "sess-1" || scope.WorkspaceID != "ws-1" || scope.AgentName != "codex" ||
			scope.RunID != "run-1" || scope.Generation != 17 || !scope.Automation {
			t.Fatalf("registry call scope = %#v, want hosted launch scope", scope)
		}
		if call.ToolID != "compozy__alpha" || call.ToolCallID != "call-1" || call.CorrelationID != "corr-1" ||
			call.RunID != "run-1" || call.Generation != 17 {
			t.Fatalf("registry call identity = %#v, want hosted call identity", call)
		}
		if call.ApprovalToken != "" {
			t.Fatalf("registry call ApprovalToken = %q, want empty", call.ApprovalToken)
		}
		directCalls, bootstrapCalls := registry.callCounts()
		if directCalls != 0 || bootstrapCalls != 2 {
			t.Fatalf(
				"registry call counts = direct:%d bootstrap:%d, want direct:0 bootstrap:2",
				directCalls,
				bootstrapCalls,
			)
		}
	})

	t.Run("Should bind the bootstrap projection before deferred tools arrive", func(t *testing.T) {
		t.Parallel()

		native := hostedToolView("compozy__task_run_claim_next")
		vendor := hostedToolView("mcp__github__search")
		registry := &hostedRegistryStub{
			views:          []tools.ToolView{vendor, native},
			bootstrapViews: []tools.ToolView{native},
			bootstrapSet:   true,
		}
		executable := hostedTestExecutable(t, "compozy")
		service := newHostedTestService(
			t,
			executable,
			registry,
			func() time.Time { return time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC) },
		)
		peer := hostedTestPeer(executable)
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-bootstrap"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-bootstrap"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		bind, err := service.Bind(
			t.Context(),
			HostedBindRequest{
				SessionID: "sess-bootstrap",
				Nonce:     hostedLaunchNonce(t, launch.Args),
			},
			peer,
		)
		if err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		if got, want := hostedToolIDs(bind.Tools), []string{native.Descriptor.ID.String()}; !slices.Equal(got, want) {
			t.Fatalf("Bind() tools = %#v, want bootstrap tools %#v", got, want)
		}

		projection, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection() error = %v", err)
		}
		if got, want := hostedToolIDs(projection.Tools), []string{
			native.Descriptor.ID.String(),
			vendor.Descriptor.ID.String(),
		}; !slices.Equal(got, want) {
			t.Fatalf("Projection() tools = %#v, want full tools %#v", got, want)
		}
		if projection.Digest == bind.Digest {
			t.Fatalf("Projection() digest = bootstrap digest %q, want deferred update", projection.Digest)
		}
	})
}

// Invariant: a hosted bind builds one isolated projection per logical descriptor generation, including after source-state expiry.
// Owning layer: internal/mcp hosted projection cache.
// Canonical suite: internal/mcp/hosted_test.go.
func TestHostedServiceProjectionGenerationCache(t *testing.T) {
	// Invariant: a cold build must respect request and bind lifetime even when cache admission fails.
	// Owner: hosted projection; canonical suite: TestHostedServiceProjectionGenerationCache.
	for _, scenario := range []struct {
		name            string
		unknown, cancel bool
		want            error
	}{
		{name: "Should reject an unstable stream projection when its bind is released", want: ErrHostedBindNotFound},
		{name: "Should reject an unstable stream projection when its context is canceled", cancel: true, want: context.Canceled},
		{name: "Should reject a stream projection without an observation when its bind is released", unknown: true, want: ErrHostedBindNotFound},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var interrupt func()
			built := false
			resolver := hostedObservationPolicyResolver{
				resolve: func(context.Context, tools.Scope) (tools.PolicyInputs, error) {
					if interrupt != nil {
						built = true
						if scenario.unknown {
							interrupt()
							interrupt = nil
						}
					}
					return tools.DefaultPolicyInputs(), nil
				},
				identity: func(tools.Scope) any {
					if built {
						// The response has been built. Make the final observation differ or fail.
						interrupt()
					}
					return built
				},
				observationUnavailable: scenario.unknown,
			}
			registry, err := tools.NewRegistry(tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			executable := hostedTestExecutable(t, "compozy")
			service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
			service.projectionEpoch = NewProjectionEpoch().Current
			peer := hostedTestPeer(executable)
			const sessionID = "sess-interrupted-projection"
			bind := hostedTestBind(t, service, sessionID, peer)
			interrupt = func() { service.ReleaseBind(bind.BindID) }
			if scenario.cancel {
				interrupt = cancel
			}
			result, err := service.StreamProjection(ctx, bind.BindID, peer, "")
			if !built || !errors.Is(err, scenario.want) || result.Digest != "" {
				t.Errorf("interrupted projection = %v, %v (built=%v), want %v", result, err, built, scenario.want)
			}
			if _, ready := service.InitialToolDigest(sessionID); ready {
				t.Error("interrupted projection acknowledged the bind")
			}
			if !service.projectionCache.unversionedEntry(bind.BindID).builtAt.IsZero() {
				t.Error("interrupted projection was cached")
			}
		})
	}

	// Invariant: a bounded view of one peer cannot be promoted under another peer's fresh input observation.
	// Owner: hosted projection cache; canonical suite: TestHostedServiceProjectionGenerationCache.
	t.Run("Should reject a borrowed response after scoped availability changes within a window", func(t *testing.T) {
		ctx := t.Context()
		source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "echo", RawServerName: "echo", Scope: "user"}
		upstream := newTestMCPHTTPServer(newFakeSDKServer(nil))
		t.Cleanup(upstream.Close)
		auth := &fakeAuthService{
			status:                mcpauth.Status{Status: mcpauth.StatusAuthenticated, TokenPresent: true},
			authorizationToken:    mcpauth.TokenRecord{AccessToken: "fixture-access", TokenType: "Bearer"},
			hasAuthorizationToken: true,
		}
		executor := newTestMCPExecutor(t, authEnabledServer("echo", "http", upstream.URL), withAuthService(auth))
		provider, err := tools.NewMCPProvider(
			tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
				return []tools.SourceRef{source}, nil
			}),
			executor,
			executor,
			tools.WithMCPBackgroundDiscovery(nil, nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.List(ctx, tools.Scope{}); err != nil {
			t.Fatal(err)
		}
		inputs := tools.DefaultPolicyInputs()
		inputs.ExternalDefault = tools.ExternalDefaultEnabled
		inputs.SystemPermissionMode = tools.PermissionModeApproveAll
		resolver := hostedObservationPolicyResolver{
			resolve: func(context.Context, tools.Scope) (tools.PolicyInputs, error) {
				return inputs, nil
			},
		}
		registry, err := tools.NewRegistry(
			tools.WithProviders(provider),
			tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		executable := hostedTestExecutable(t, "compozy")
		peer := hostedTestPeer(executable)
		now := time.Now()
		service, err := NewHostedService(&HostedConfig{
			Enabled: true, ExpectedBinary: executable, Registry: func() tools.Registry { return registry },
			ProjectionEpoch: NewProjectionEpoch().Current, Now: func() time.Time { return now },
		})
		if err != nil {
			t.Fatal(err)
		}
		launch, err := service.Launch(ctx, HostedLaunchRequest{SessionID: "sess-prime", EagerTools: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(ctx, "sess-prime"); err != nil {
			t.Fatal(err)
		}
		first, err := service.Bind(ctx, HostedBindRequest{
			SessionID: "sess-prime", Nonce: hostedLaunchNonce(t, launch.Args),
		}, peer)
		if err != nil || len(first.Tools) != 1 {
			t.Fatalf("initial hosted bind: %d tools, %v", len(first.Tools), err)
		}
		auth.mu.Lock()
		auth.status = mcpauth.Status{Status: mcpauth.StatusNeedsLogin}
		auth.mu.Unlock()

		cold := hostedTestBind(t, service, "sess-cold", peer)
		for window := range 2 {
			result, err := service.StreamSnapshot(ctx, cold.BindID, peer)
			if err != nil || len(result.Tools) != 0 {
				t.Errorf("cold bind in window %d advertised %d unauthorized tools, %v", window, len(result.Tools), err)
			}
			now = now.Add(service.StreamRefreshInterval())
		}
	})

	// Invariant: a cold or slow upstream cannot block a hosted bind; equivalent peers
	// reuse the warmed catalog and a later registered secret is never streamed.
	// Owner: hosted service; canonical suite: TestHostedServiceProjectionGenerationCache.
	t.Run("Should bind eighteen peers from one ready catalog without external discovery", func(t *testing.T) {
		const catalogSize, peers = 1100, 18
		const lateSecret = "catalog-late-secret-f1a72434"
		var listCalls atomic.Int32
		upstream := newFakeSDKServer(nil)
		catalog := syntheticMCPTools(catalogSize)
		catalog[0].Description = lateSecret
		upstream.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
			return func(ctx context.Context, method string, request mcpsdk.Request) (mcpsdk.Result, error) {
				if method != mcpToolsListMethod {
					return next(ctx, method, request)
				}
				listCalls.Add(1)
				return &mcpsdk.ListToolsResult{Tools: catalog}, nil
			}
		})
		server := newTestMCPHTTPServer(upstream)
		t.Cleanup(server.Close)
		executor := newTestMCPExecutor(t, compozyconfig.MCPServer{
			Name: "fixture", Transport: compozyconfig.MCPServerTransportHTTP, URL: server.URL,
		})
		source := tools.SourceRef{
			Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture", RawToolName: "*", Scope: "user",
		}
		epoch := NewProjectionEpoch()
		mcpProvider, err := tools.NewMCPProvider(
			tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
				return []tools.SourceRef{source}, nil
			}),
			executor, nil, tools.WithMCPBackgroundDiscovery(func() { epoch.Advance() }, nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		native, err := tools.NewNativeProvider(tools.BuiltinSource(), hostedRuntimeNativeTool(
			"compozy__catalog_ready", tools.RiskRead, true))
		if err != nil {
			t.Fatal(err)
		}
		counter := &hostedCountingProvider{Provider: native}
		inputs := tools.DefaultPolicyInputs()
		inputs.SystemPermissionMode = tools.PermissionModeApproveAll
		inputs.ExternalDefault = tools.ExternalDefaultEnabled
		registry, err := tools.NewRegistry(
			tools.WithProviders(counter, mcpProvider), tools.WithPolicyInputs(inputs, tools.ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		executable := hostedTestExecutable(t, "compozy")
		service, err := NewHostedService(&HostedConfig{
			Enabled: true, ExpectedBinary: executable, Registry: func() tools.Registry { return registry },
			ProjectionEpoch: epoch.Current, ProjectionChanges: epoch.Changes,
		})
		if err != nil {
			t.Fatal(err)
		}
		peer := hostedTestPeer(executable)
		bind := func(id string) HostedBindResponse {
			t.Helper()
			launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: id, EagerTools: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			bound, err := service.Bind(t.Context(), HostedBindRequest{
				SessionID: id, Nonce: hostedLaunchNonce(t, launch.Args),
			}, peer)
			if err != nil {
				t.Fatal(err)
			}
			return bound
		}
		first := bind("sess-cold")
		if got := listCalls.Load(); got != 0 || len(first.Tools) != 1 {
			t.Fatalf("cold bind = %d tools, %d upstream lists; want native-only, zero lists", len(first.Tools), got)
		}
		if err := mcpProvider.CheckMCPServer(t.Context(), tools.Scope{}, "fixture"); err != nil {
			t.Fatal(err)
		}
		nativeBefore := counter.calls.Load()
		for i := range peers {
			bound := bind(fmt.Sprintf("sess-warm-%d", i))
			if got := len(bound.Tools); got != catalogSize+1 {
				t.Fatalf("bind %d tools = %d, want %d", i, got, catalogSize+1)
			}
		}
		if got := counter.calls.Load() - nativeBefore; got != 1 || listCalls.Load() != 1 {
			t.Fatalf("warm binds used %d builds, %d total upstream lists; want one of each", got, listCalls.Load())
		}
		cleanup := redact.RegisterRequiredSecret(lateSecret)
		defer cleanup()
		projection, err := service.Projection(t.Context(), first.BindID, peer)
		if err != nil || len(projection.Tools) != catalogSize+1 || listCalls.Load() != 1 {
			t.Fatalf("late credential projection has %d tools, %d total upstream lists, error %v",
				len(projection.Tools), listCalls.Load(), err)
		}
		for _, view := range projection.Tools {
			if strings.Contains(view.Descriptor.Description, lateSecret) {
				t.Fatal("projection leaked newly registered material")
			}
		}
	})

	// Invariant: a declined observation shares descriptors across matching binds while current policy and health decide visibility.
	// Owner: hosted projection cache; canonical suite: hosted projection generations.
	t.Run("Should share fallback descriptors and read current policy and health", func(t *testing.T) {
		ctx := t.Context()
		upstream := newTestMCPHTTPServer(newFakeSDKServer(nil))
		t.Cleanup(upstream.Close)
		executor := newTestMCPExecutor(t, compozyconfig.MCPServer{
			Name: "fixture", Transport: compozyconfig.MCPServerTransportHTTP, URL: upstream.URL,
		})
		source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "fixture", RawServerName: "fixture", Scope: "user"}
		var sourceReads int
		provider, err := tools.NewMCPProvider(
			tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
				sourceReads++
				return []tools.SourceRef{source}, nil
			}),
			executor, nil, tools.WithMCPBackgroundDiscovery(nil, nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		listed, err := provider.List(ctx, tools.Scope{})
		if err != nil || len(listed) != 1 {
			t.Fatalf("initial external catalog = %d, %v", len(listed), err)
		}

		const nativeID tools.ToolID = "compozy__fallback_native"
		nativeAvailable := true
		nativeTool := hostedRuntimeNativeTool(nativeID, tools.RiskRead, true)
		nativeTool.Availability = &tools.NativeAvailabilityGroup{
			Shared: true,
			Check: func(context.Context, tools.Scope) tools.Availability {
				if nativeAvailable {
					return tools.Available()
				}
				return tools.Unavailable(tools.ReasonDependencyMissing)
			},
		}
		native, err := tools.NewNativeProvider(tools.BuiltinSource(), nativeTool)
		if err != nil {
			t.Fatal(err)
		}
		allowExternal := true
		resolver := hostedObservationPolicyResolver{
			observationUnavailable: true,
			resolve: func(context.Context, tools.Scope) (tools.PolicyInputs, error) {
				inputs := tools.DefaultPolicyInputs()
				inputs.SystemPermissionMode = tools.PermissionModeApproveAll
				if allowExternal {
					inputs.ExternalDefault = tools.ExternalDefaultEnabled
				}
				return inputs, nil
			},
		}
		registry, err := tools.NewRegistry(
			tools.WithProviders(native, provider), tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		executable := hostedTestExecutable(t, "compozy")
		now := time.Now()
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		epoch := NewProjectionEpoch()
		service.projectionEpoch = epoch.Current
		peer := hostedTestPeer(executable)
		first := hostedTestBind(t, service, "sess-fallback-first", peer)
		second := hostedTestBind(t, service, "sess-fallback-second", peer)
		now = now.Add(service.StreamRefreshInterval())
		sourceReads = 0
		check := func(bindID string, wantTools, wantLists int) {
			t.Helper()
			response, err := service.StreamSnapshot(ctx, bindID, peer)
			if err != nil || len(response.Tools) != wantTools || sourceReads != wantLists {
				t.Fatalf(
					"fallback tools = %v, catalog reads = %d, error = %v",
					hostedToolIDs(response.Tools),
					sourceReads,
					err,
				)
			}
		}
		check(first.BindID, 2, 1)
		allowExternal = false
		check(second.BindID, 1, 1)
		nativeAvailable = false
		check(first.BindID, 0, 1)
		epoch.Advance()
		check(second.BindID, 0, 2)
		releaseUnrelated := redact.RegisterRequiredSecret("mcp-fallback-test-secret-5e88")
		defer releaseUnrelated()
		check(first.BindID, 0, 2)
		releaseMatching := redact.RegisterRequiredSecret("mcp__fixture__echo")
		defer releaseMatching()
		check(first.BindID, 0, 3)
	})

	t.Parallel()
	// Invariant: an idle fallback does not resolve policy, and local changes only rebuild their bind.
	// Owner: hosted projection cache; canonical suite: hosted projection generations.
	t.Run("Should compare bounded observations before resolving stream policy", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		now := time.Now()
		calls := make(map[string]int)
		restrictions := make(map[string]bool)
		available := true
		failDuringBuild, failNextCheck := false, false
		const id tools.ToolID = "compozy__observed_tool"
		native := hostedRuntimeNativeTool(id, tools.RiskRead, true)
		native.Availability = &tools.NativeAvailabilityGroup{
			Check: func(_ context.Context, scope tools.Scope) tools.Availability {
				if scope.SessionID == "affected" {
					fail := failNextCheck || !available
					failNextCheck = false
					if fail {
						return tools.Unavailable(tools.ReasonDependencyMissing)
					}
				}
				return tools.Available()
			},
		}
		provider, err := tools.NewNativeProvider(tools.BuiltinSource(), native)
		if err != nil {
			t.Fatal(err)
		}
		resolver := hostedObservationPolicyResolver{
			resolve: func(_ context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
				calls[scope.SessionID]++
				if failDuringBuild && scope.SessionID == "affected" {
					failNextCheck = true
					failDuringBuild = false
				}
				inputs := tools.DefaultPolicyInputs()
				inputs.Session.Enforced = true
				if !restrictions[scope.SessionID] {
					inputs.Session.Tools = []tools.ToolID{id}
				}
				return inputs, nil
			},
			identity: func(scope tools.Scope) any { return restrictions[scope.SessionID] },
		}
		registry, err := tools.NewRegistry(tools.WithProviders(provider),
			tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		epoch := NewProjectionEpoch()
		service.projectionEpoch = epoch.Current
		peer := hostedTestPeer(executable)
		binds := map[string]string{}
		digests := map[string]string{}
		for _, sessionID := range []string{"affected", "sibling"} {
			launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: sessionID})
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), sessionID); err != nil {
				t.Fatal(err)
			}
			bound, err := service.Bind(t.Context(), HostedBindRequest{
				SessionID: sessionID, Nonce: hostedLaunchNonce(t, launch.Args),
			}, peer)
			if err != nil {
				t.Fatal(err)
			}
			binds[sessionID] = bound.BindID
			initial, err := service.StreamProjection(t.Context(), bound.BindID, peer, "")
			if err != nil || len(initial.Tools) != 1 {
				t.Fatalf("initial %s = %v, %v", sessionID, initial, err)
			}
			digests[sessionID] = initial.Digest
		}
		clear(calls)
		read := func(sessionID string, count int, changed bool) {
			t.Helper()
			result, err := service.StreamProjection(t.Context(), binds[sessionID], peer, digests[sessionID])
			if err != nil || len(result.Tools) != count || (result.Digest != digests[sessionID]) != changed {
				t.Fatalf("projection %s = %v, %v", sessionID, result, err)
			}
			digests[sessionID] = result.Digest
		}
		now = now.Add(service.StreamRefreshInterval())
		read("affected", 0, false)
		read("sibling", 0, false)
		if len(calls) != 0 {
			t.Fatalf("idle fallback resolved policies: %v", calls)
		}

		available = false
		now = now.Add(service.StreamRefreshInterval())
		read("affected", 0, true)
		read("sibling", 0, false)
		if calls["affected"] == 0 || calls["sibling"] != 0 {
			t.Fatalf("availability change resolved policies: %v", calls)
		}

		available = true
		now = now.Add(service.StreamRefreshInterval())
		read("affected", 1, true)
		read("sibling", 0, false)

		restrictions["affected"] = true
		clear(calls)
		now = now.Add(service.StreamRefreshInterval())
		read("affected", 0, true)
		read("sibling", 0, false)
		if calls["affected"] == 0 || calls["sibling"] != 0 {
			t.Fatalf("restriction should rebuild only the affected bind: %v", calls)
		}

		// Invariant: a transient native failure consumed during a build must not survive as a cached result.
		restrictions["affected"] = false
		now = now.Add(service.StreamRefreshInterval())
		read("affected", 1, true)
		epoch.Advance()
		failDuringBuild = true
		read("affected", 0, true)
		// The rejected build leaves this scope cold inside the same listings window.
		read("affected", 1, true)
		now = now.Add(service.StreamRefreshInterval())
		read("affected", 0, false)

		// Invariant: a run start reads the inputs again, also inside the refresh window of the last read.
		available = false
		read("affected", 0, false)
		if err := service.BindRun(t.Context(), "affected", "run-next", 1); err != nil {
			t.Fatal(err)
		}
		read("affected", 0, true)
	})
	// Invariant: a declined observation keeps the verified catalog and retries at growing intervals, and a new
	// epoch or run ends the wait. Owner: hosted projection cache; canonical suite: hosted projection generations.
	t.Run("Should keep the verified catalog and back off while observations miss their budget", func(t *testing.T) {
		t.Parallel()
		fixture := newHostedObservationFixture(t)
		const sessionID = "sess-observation-backoff"
		bind := hostedTestBind(t, fixture.service, sessionID, fixture.peer)
		interval := fixture.service.StreamRefreshInterval()
		read := func(label string, elapsed time.Duration, observations int32, wantBuild bool) {
			t.Helper()
			fixture.now = fixture.now.Add(elapsed)
			fixture.observations.Store(0)
			fixture.resolves.Store(0)
			response, err := fixture.service.StreamSnapshot(t.Context(), bind.BindID, fixture.peer)
			if err != nil || len(response.Tools) != 1 {
				t.Fatalf("%s: tools = %v, error = %v", label, hostedToolIDs(response.Tools), err)
			}
			if got := fixture.observations.Load(); got != observations {
				t.Fatalf("%s: observations = %d, want %d", label, got, observations)
			}
			if built := fixture.resolves.Load() != 0; built != wantBuild {
				t.Fatalf("%s: built = %t, want %t", label, built, wantBuild)
			}
		}
		read("verified build", interval, 2, true)

		fixture.failure = context.DeadlineExceeded
		for tick := 1; tick <= 15; tick++ {
			var want int32
			if slices.Contains([]int{1, 2, 4, 8}, tick) {
				want = 1
			}
			read(fmt.Sprintf("declined tick %d", tick), interval, want, false)
		}
		read("expired verified catalog", 5*interval, 1, true)

		fixture.epoch.Advance()
		read("new epoch", 0, 1, true)
		read("second failure", interval, 1, true)
		read("backoff", interval, 0, false)
		if err := fixture.service.BindRun(t.Context(), sessionID, "run-1", 1); err != nil {
			t.Fatal(err)
		}
		read("new run", 0, 1, true)

		fixture.failure = nil
		read("recovered", interval, 2, true)
		read("unchanged after recovery", interval, 1, false)
	})

	// Invariant: the verified catalog replaces a build only for a load failure of the same registry, run and
	// generation. Owner: hosted projection cache; canonical suite: hosted projection generations.
	t.Run("Should build at once when the verified catalog does not cover the failed observation", func(t *testing.T) {
		t.Parallel()
		const sessionID = "sess-observation-build"
		bindRun := func(runID string, generation int64) func(*testing.T, *hostedObservationFixture) {
			return func(t *testing.T, fixture *hostedObservationFixture) {
				t.Helper()
				if err := fixture.service.BindRun(t.Context(), sessionID, runID, generation); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, tc := range []struct {
			name    string
			failure error
			change  func(*testing.T, *hostedObservationFixture)
			build   bool
		}{
			{name: "Should keep it for a load failure", failure: context.DeadlineExceeded},
			{name: "Should build for another failure", failure: errors.New("unreadable policy"), build: true},
			{
				name: "Should build for a new registry", failure: context.DeadlineExceeded, build: true,
				change: func(t *testing.T, fixture *hostedObservationFixture) {
					t.Helper()
					fixture.registry = fixture.newRegistry(t)
				},
			},
			{
				name: "Should build for a new run", failure: context.DeadlineExceeded, build: true,
				change: bindRun("run-2", 1),
			},
			{
				name: "Should build for a new generation", failure: context.DeadlineExceeded, build: true,
				change: bindRun("run-1", 2),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				fixture := newHostedObservationFixture(t)
				bind := hostedTestBind(t, fixture.service, sessionID, fixture.peer)
				bindRun("run-1", 1)(t, fixture)
				read := func() {
					t.Helper()
					fixture.now = fixture.now.Add(fixture.service.StreamRefreshInterval())
					fixture.resolves.Store(0)
					response, err := fixture.service.StreamSnapshot(t.Context(), bind.BindID, fixture.peer)
					if err != nil || len(response.Tools) != 1 {
						t.Fatalf("tools = %v, error = %v", hostedToolIDs(response.Tools), err)
					}
				}
				read()
				if fixture.resolves.Load() == 0 {
					t.Fatal("the first read did not build the catalog")
				}
				if tc.change != nil {
					tc.change(t, fixture)
				}
				fixture.failure = tc.failure
				read()
				if built := fixture.resolves.Load() != 0; built != tc.build {
					t.Fatalf("built = %t, want %t", built, tc.build)
				}
			})
		}
	})

	// Invariant: a list refresh reuses the verified catalog only while a new read of its inputs matches.
	// Owner: hosted projection cache; canonical suite: hosted projection generations.
	t.Run("Should refresh a list without a build only while its inputs match", func(t *testing.T) {
		t.Parallel()
		const sessionID = "sess-observation-refresh"
		fixture := newHostedObservationFixture(t)
		bind := hostedTestBind(t, fixture.service, sessionID, fixture.peer)
		fixture.now = fixture.now.Add(fixture.service.StreamRefreshInterval())
		streamed, err := fixture.service.StreamSnapshot(t.Context(), bind.BindID, fixture.peer)
		if err != nil {
			t.Fatal(err)
		}
		refresh := func(label string, wantBuild bool) {
			t.Helper()
			fixture.observations.Store(0)
			fixture.resolves.Store(0)
			response, err := fixture.service.RefreshProjectionReadOnly(t.Context(), bind.BindID, fixture.peer, "")
			if err != nil || len(response.Tools) != 1 || response.Digest != streamed.Digest {
				t.Fatalf("%s: tools = %v, error = %v", label, hostedToolIDs(response.Tools), err)
			}
			if built := fixture.resolves.Load() != 0; built != wantBuild {
				t.Fatalf("%s: built = %t, want %t", label, built, wantBuild)
			}
			if !wantBuild && fixture.observations.Load() == 0 {
				t.Fatalf("%s: the refresh did not read the inputs", label)
			}
		}
		refresh("matching inputs", false)
		fixture.failure = errors.New("unreadable policy")
		refresh("unreadable inputs", true)
		fixture.failure = nil
		if err := fixture.service.BindRun(t.Context(), sessionID, "run-1", 1); err != nil {
			t.Fatal(err)
		}
		refresh("new run", true)
		fixture.service.ReleaseRun(sessionID, "run-1", 1)
		refresh("run of the verified catalog", false)
		fixture.epoch.Advance()
		refresh("new epoch", true)
	})

	// Invariant: streams that wake together cannot take every read connection for their observations.
	// Owner: hosted projection streams; canonical suite: hosted projection generations.
	t.Run("Should bound the observations that run at the same time", func(t *testing.T) {
		t.Parallel()
		fixture := newHostedObservationFixture(t)
		binds := make([]string, 3*hostedConcurrentObservations)
		for i := range binds {
			binds[i] = hostedTestBind(t, fixture.service, fmt.Sprintf("sess-concurrent-%d", i), fixture.peer).BindID
		}
		fixture.now = fixture.now.Add(fixture.service.StreamRefreshInterval())
		release := make(chan struct{})
		entered := make(chan struct{}, 4*len(binds))
		fixture.block = func() {
			entered <- struct{}{}
			<-release
		}
		results := make(chan error, len(binds))
		for _, bindID := range binds {
			go func() {
				_, err := fixture.service.StreamSnapshot(t.Context(), bindID, fixture.peer)
				results <- err
			}()
		}
		for range hostedConcurrentObservations {
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("observations did not start")
			}
		}
		select {
		case <-entered:
			t.Error("an observation started above the limit")
		case <-time.After(50 * time.Millisecond):
		}
		close(release)
		for range binds {
			if err := <-results; err != nil {
				t.Errorf("StreamSnapshot() error = %v", err)
			}
		}
	})

	// Invariant: secret changes preserve safe hosted reads without caching a projection built across revisions.
	// Owner: hosted projection; canonical suite: hosted projection generations.
	for _, tc := range []struct {
		name      string
		eager     bool
		versioned bool
	}{
		{name: "Should preserve a deferred bind during redaction changes without a known generation"},
		{name: "Should preserve an eager bind during redaction changes without a known generation", eager: true},
		{name: "Should preserve a deferred bind during redaction changes with a known generation", versioned: true},
		{name: "Should preserve an eager bind during redaction changes with a known generation", eager: true, versioned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := fmt.Sprintf("synthetic-metadata-redaction-%t-%t", tc.eager, tc.versioned)
			release := redact.RegisterRequiredSecret(fixture)
			t.Cleanup(func() { release() })
			safe := hostedToolView("mcp__echo__safe")
			safe.Descriptor.Source = tools.SourceRef{Kind: tools.SourceMCP, Owner: "echo", RawServerName: "echo"}
			unsafe := hostedToolView("mcp__echo__unsafe")
			unsafe.Descriptor.Source = safe.Descriptor.Source
			unsafe.Descriptor.Description = fixture
			registry := hostedRedactionRegistry{&hostedRegistryStub{
				views: []tools.ToolView{safe, unsafe},
				onListed: func() {
					release()
					release = redact.RegisterRequiredSecret(fixture)
				},
			}}
			executable := hostedTestExecutable(t, "compozy")
			var generation HostedProjectionGeneration
			if tc.versioned {
				generation = func(context.Context, tools.Scope) (string, bool) {
					return fmt.Sprintf("%x", redact.SecretFingerprint()), true
				}
			}
			service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, generation)
			epoch := NewProjectionEpoch()
			service.projectionEpoch = epoch.Current
			peer := hostedTestPeer(executable)
			const id = "sess-redaction-change"
			launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: id, EagerTools: tc.eager})
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			bind, err := service.Bind(t.Context(), HostedBindRequest{
				SessionID: id, Nonce: hostedLaunchNonce(t, launch.Args),
			}, peer)
			if err != nil || !slices.Equal(hostedToolIDs(bind.Tools), []string{"mcp__echo__safe"}) {
				t.Fatalf("bind tools = %v, error = %v", hostedToolIDs(bind.Tools), err)
			}
			projection, err := service.StreamSnapshot(t.Context(), bind.BindID, peer)
			if err != nil || projection.Digest != bind.Digest || projection.Catalog.Servers["echo"] != 1 {
				t.Fatalf("stream did not retain the safe projection: %v", err)
			}
			if count := service.projectionCacheSize(); count != 0 {
				t.Fatalf("cached %d projections from changing redaction inputs", count)
			}
		})
	}

	// Invariant: streamed catalog reads under redaction churn preserve safe tools.
	// Owner: hosted projection publication; canonical suite: hosted projection generations.
	t.Run("Should retain safe hosted tools when redaction keeps changing", func(t *testing.T) {
		t.Parallel()
		const secret = "hosted-catalog-churn-sensitive-1781"
		safe := hostedToolView("mcp__echo__safe")
		safe.Descriptor.Source = tools.SourceRef{Kind: tools.SourceMCP, Owner: "echo", RawServerName: "echo"}
		unsafe := hostedToolView("mcp__echo__unsafe")
		unsafe.Descriptor.Source = safe.Descriptor.Source
		unsafe.Descriptor.Description = secret
		t.Cleanup(redact.RegisterRequiredSecret(secret))
		registry := hostedRedactionRegistry{&hostedRegistryStub{}}
		count := 0
		response, err := catalogProjectionWithRedactionCheck(
			t.Context(),
			registry,
			&hostedBindRecord{},
			func(context.Context, tools.Registry, *hostedBindRecord) (HostedProjectionResponse, error) {
				count++
				t.Cleanup(redact.RegisterRequiredSecret(fmt.Sprintf("hosted-catalog-unrelated-1781-%d", count)))
				return hostedProjectionResponse([]tools.ToolView{safe, unsafe}, nil), nil
			},
		)
		if err != nil || !slices.Equal(hostedToolIDs(response.Tools), []string{"mcp__echo__safe"}) {
			t.Fatalf("hosted tools after redaction churn = %v, error = %v", hostedToolIDs(response.Tools), err)
		}
	})

	// Invariant: a redaction change renews hosted metadata without rediscovering an unchanged listing.
	// Owner: hosted projection cache; canonical suite: hosted projection generations.
	for _, tc := range []struct {
		name      string
		versioned bool
	}{
		{name: "Should refresh authoritative metadata when a value must be redacted", versioned: true},
		{name: "Should refresh shared stream metadata when a value must be redacted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			label := fmt.Sprintf("hosted-projection-late-redaction-%t", tc.versioned)
			schema := json.RawMessage(`{"type":"object"}`)
			server := newFakeSDKServerWithSchemas(nil, schema, nil, "Hosted "+label, "", nil)
			var lists atomic.Int32
			server.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
				return func(ctx context.Context, method string, request mcpsdk.Request) (mcpsdk.Result, error) {
					if method == mcpToolsListMethod {
						lists.Add(1)
					}
					return next(ctx, method, request)
				}
			})
			remote := newTestMCPHTTPServer(server)
			t.Cleanup(remote.Close)
			executor := newTestMCPExecutor(t, compozyconfig.MCPServer{
				Name: "echo", Transport: compozyconfig.MCPServerTransportHTTP, URL: remote.URL,
			}, withToolListFloor(time.Minute))
			source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "echo", RawServerName: "echo", Scope: "user"}
			provider, err := tools.NewMCPProvider(
				tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
					return []tools.SourceRef{source}, nil
				}),
				executor, nil,
			)
			if err != nil {
				t.Fatal(err)
			}
			policy := tools.DefaultPolicyInputs()
			policy.ExternalDefault = tools.ExternalDefaultEnabled
			policy.SystemPermissionMode = tools.PermissionModeApproveAll
			registry, err := tools.NewRegistry(
				tools.WithProviders(provider),
				tools.WithPolicyInputs(policy, tools.ToolsetCatalog{}),
				tools.WithProjectionGeneration(func(context.Context, tools.Scope) (string, bool) {
					return "stable-policy", true
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			executable := hostedTestExecutable(t, "compozy")
			var generation HostedProjectionGeneration
			if tc.versioned {
				generation = registry.ProjectionGeneration
			}
			service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, generation)
			epoch := NewProjectionEpoch()
			service.projectionEpoch = epoch.Current
			peer := hostedTestPeer(executable)
			bind := hostedTestBind(t, service, "sess-redaction-change", peer)
			project := func(lastDigest string) (HostedProjectionResponse, error) {
				if tc.versioned {
					return service.Projection(t.Context(), bind.BindID, peer)
				}
				return service.StreamProjection(t.Context(), bind.BindID, peer, lastDigest)
			}
			initial, err := project("")
			if err != nil || len(initial.Tools) != 1 ||
				!strings.Contains(initial.Tools[0].Descriptor.Description, label) {
				t.Fatalf("initial hosted projection did not expose the unclassified fixture: %v", err)
			}
			warm, err := project("")
			if err != nil || warm.Digest != initial.Digest {
				t.Fatalf("unchanged hosted projection did not retain its digest: %v", err)
			}
			baseline := lists.Load()
			if baseline != 1 {
				t.Fatalf("initial tools/list calls = %d, want 1", baseline)
			}

			t.Cleanup(redact.RegisterRequiredSecret(label))
			current, err := project(initial.Digest)
			if err != nil || current.Digest == initial.Digest || len(current.Tools) != 1 ||
				strings.Contains(current.Tools[0].Descriptor.Description, label) {
				t.Fatalf("hosted projection did not publish the redacted tool: %v", err)
			}
			if got := lists.Load(); got != baseline {
				t.Fatalf("tools/list calls = %d, want cached listing count %d", got, baseline)
			}
		})
	}
	// Invariant: expiry with a refresh path retains hosted/proxy tools; sign-in required withdraws them.
	// Owner: hosted projection and proxy reconciliation; canonical suite: projection generation cache.
	t.Run(
		"Should retain refreshable tools through transient failure and withdraw rejected credentials",
		func(t *testing.T) {
			t.Parallel()
			remote := newTestMCPHTTPServer(newFakeSDKServer(nil))
			t.Cleanup(remote.Close)
			auth := &fakeAuthService{
				status:                mcpauth.Status{Status: mcpauth.StatusAuthenticated, TokenPresent: true},
				authorizationToken:    mcpauth.TokenRecord{AccessToken: "fixture-access", TokenType: "Bearer"},
				hasAuthorizationToken: true,
			}
			executor := newTestMCPExecutor(t, authEnabledServer("echo", "http", remote.URL), withAuthService(auth))
			source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "echo", RawServerName: "echo", Scope: "user"}
			provider, err := tools.NewMCPProvider(
				tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
					return []tools.SourceRef{source}, nil
				}),
				executor,
				executor,
			)
			if err != nil {
				t.Fatal(err)
			}
			policy := tools.DefaultPolicyInputs()
			policy.ExternalDefault = tools.ExternalDefaultEnabled
			policy.SystemPermissionMode = tools.PermissionModeApproveAll
			registry, err := tools.NewRegistry(
				tools.WithProviders(provider),
				tools.WithPolicyInputs(policy, tools.ToolsetCatalog{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			executable := hostedTestExecutable(t, "compozy")
			service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
			epoch := NewProjectionEpoch()
			service.projectionEpoch = epoch.Current
			peer := hostedTestPeer(executable)
			launch, err := service.Launch(
				t.Context(),
				HostedLaunchRequest{SessionID: "sess-refreshable", EagerTools: true},
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), "sess-refreshable"); err != nil {
				t.Fatal(err)
			}
			bound, err := service.Bind(t.Context(), HostedBindRequest{
				SessionID: "sess-refreshable", Nonce: hostedLaunchNonce(t, launch.Args),
			}, peer)
			if err != nil {
				t.Fatal(err)
			}
			if len(bound.Tools) != 1 {
				t.Fatalf("initial tools = %d", len(bound.Tools))
			}
			if _, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest); err != nil {
				t.Fatal(err)
			}
			proxy := newHostedProxyTestServer()
			client := &hostedProxyClientStub{}
			registered := reconcileHostedTools(proxy, client, bound.BindID, nil, bound.Tools)
			auth.mu.Lock()
			auth.status = mcpauth.Status{Status: mcpauth.StatusExpired, TokenPresent: true, Refreshable: true}
			auth.refreshErr = errors.New("temporary OAuth network failure")
			auth.mu.Unlock()
			epoch.Advance()
			retained, err := service.StreamProjection(t.Context(), bound.BindID, peer, "")
			if err != nil || retained.Catalog.Digest != bound.Catalog.Digest || len(retained.Tools) != 1 {
				t.Fatalf("refreshable projection = %+v, %v", retained, err)
			}
			registered = reconcileHostedTools(proxy, client, bound.BindID, registered, retained.Tools)
			if len(listHostedProxyTools(t, proxy)) != 1 {
				t.Fatal("proxy withdrew a refreshable tool")
			}
			auth.mu.Lock()
			auth.status = mcpauth.Status{Status: mcpauth.StatusNeedsLogin}
			auth.mu.Unlock()
			epoch.Advance()
			withdrawn, err := service.StreamProjection(t.Context(), bound.BindID, peer, "")
			if err != nil || len(withdrawn.Tools) != 0 || withdrawn.Digest == bound.Digest {
				t.Fatalf("rejected projection = %+v, %v", withdrawn, err)
			}
			reconcileHostedTools(proxy, client, bound.BindID, registered, withdrawn.Tools)
			if len(listHostedProxyTools(t, proxy)) != 0 {
				t.Fatal("proxy retained a tool that needs sign-in")
			}
		},
	)

	t.Run("Should not cache a deferred bootstrap as a complete catalog generation", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		native, err := tools.NewNativeProvider(
			tools.BuiltinSource(),
			hostedRuntimeNativeTool("compozy__late", tools.RiskRead, true),
		)
		if err != nil {
			t.Fatal(err)
		}
		registry, err := tools.NewRegistry(
			tools.WithProviders(hostedDeferredProvider{native}),
			tools.WithProjectionGeneration(func(context.Context, tools.Scope) (string, bool) { return "stable", true }),
		)
		if err != nil {
			t.Fatal(err)
		}
		service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, registry.ProjectionGeneration)
		peer := hostedTestPeer(executable)
		bound := hostedTestBind(t, service, "sess-deferred-catalog", peer)
		if len(bound.Tools) != 0 {
			t.Fatal("bootstrap unexpectedly discovered deferred tools")
		}
		projection, err := service.StreamProjection(t.Context(), bound.BindID, peer, bound.Digest)
		if err != nil || !slices.Equal(hostedToolIDs(projection.Tools), []string{"compozy__late"}) {
			t.Fatalf("complete projection = %+v, %v", projection, err)
		}
	})

	for _, streams := range []int{1, 16} {
		t.Run(fmt.Sprintf("Should list providers once per epoch for %d concurrent peers", streams), func(t *testing.T) {
			t.Parallel()
			executable := hostedTestExecutable(t, "compozy")
			native, err := tools.NewNativeProvider(tools.BuiltinSource(), hostedRuntimeNativeTool(
				"compozy__alpha", tools.RiskRead, true))
			if err != nil {
				t.Fatal(err)
			}
			provider := &hostedCountingProvider{Provider: native}
			var registry *tools.RuntimeRegistry
			resolver := hostedPolicyResolver(func(ctx context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
				inputs := tools.DefaultPolicyInputs()
				scope.SessionID, scope.AgentName = "", ""
				views, resolveErr := registry.PolicyProjection(ctx, scope, inputs)
				for _, view := range views {
					inputs.Session.Tools = append(inputs.Session.Tools, view.Descriptor.ID)
				}
				inputs.Session.Enforced = true
				return inputs, resolveErr
			})
			registry, err = tools.NewRegistry(tools.WithProviders(provider),
				tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
			epoch := NewProjectionEpoch()
			service.projectionEpoch = epoch.Current
			current := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
			service.now = func() time.Time { return current }
			binds := make([]HostedBindResponse, streams)
			peers := make([]PeerInfo, streams)
			for i := range streams {
				peers[i] = hostedTestPeer(executable)
				peers[i].PID += i
				binds[i] = hostedTestBind(t, service, fmt.Sprintf("sess-shared-%d", i), peers[i])
			}
			baseline := provider.calls.Load()
			for change := range 3 {
				epoch.Advance()
				var wg sync.WaitGroup
				for i := range streams {
					wg.Go(func() {
						response, err := service.StreamProjection(t.Context(), binds[i].BindID, peers[i], "")
						if err != nil || !slices.Equal(hostedToolIDs(response.Tools), []string{"compozy__alpha"}) {
							t.Errorf("peer %d response = %#v, error = %v", i, response, err)
							return
						}
						response.Tools[0].Descriptor.InputSchema[0] = '!'
						snapshot, err := service.StreamSnapshot(t.Context(), binds[i].BindID, peers[i])
						if err != nil || snapshot.Digest != response.Digest || len(snapshot.Tools) != 1 ||
							!json.Valid(snapshot.Tools[0].Descriptor.InputSchema) {
							t.Errorf("peer %d stream snapshot lost cached catalog: %#v, %v", i, snapshot, err)
							return
						}
						snapshot.Tools[0].Descriptor.InputSchema[0] = '!'
						unchanged, err := service.StreamProjection(
							t.Context(),
							binds[i].BindID,
							peers[i],
							response.Digest,
						)
						if err != nil || unchanged.Tools != nil || unchanged.Digest != response.Digest {
							t.Errorf("unchanged peer %d response = %#v, error = %v", i, unchanged, err)
						}
					})
				}
				wg.Wait()
				probe := streams - 1
				release := redact.RegisterRequiredSecret(fmt.Sprintf("unrelated-listing-secret-%d-%d", streams, change))
				t.Cleanup(release)
				cached, err := service.StreamProjection(t.Context(), binds[probe].BindID, peers[probe], "")
				release()
				if err != nil || len(cached.Tools) != 1 || !json.Valid(cached.Tools[0].Descriptor.InputSchema) {
					t.Fatalf("cached peer response = %#v, error = %v", cached, err)
				}
				if got := provider.calls.Load() - baseline; got != int64(change+1) {
					t.Fatalf("provider listings = %d, want %d independent of stream count", got, change+1)
				}
			}
			current = current.Add(service.StreamRefreshInterval())
			fresh, err := service.StreamProjection(t.Context(), binds[0].BindID, peers[0], "")
			if err != nil || !json.Valid(fresh.Tools[0].Descriptor.InputSchema) {
				t.Fatalf("refresh = %#v, %v", fresh, err)
			}
			if got := provider.calls.Load() - baseline; got != 4 {
				t.Fatalf("refresh listings = %d, want 4", got)
			}
			wrongPeer := peers[0]
			wrongPeer.PID += streams + 1
			if _, err := service.StreamProjection(
				t.Context(),
				binds[0].BindID,
				wrongPeer,
				"",
			); !errors.Is(
				err,
				ErrHostedPeerInvalid,
			) {
				t.Fatalf("foreign peer error = %v", err)
			}
			service.ReleaseBind(binds[0].BindID)
			if _, err := service.StreamProjection(
				t.Context(),
				binds[0].BindID,
				peers[0],
				"",
			); !errors.Is(
				err,
				ErrHostedBindNotFound,
			) {
				t.Fatalf("released peer error = %v", err)
			}
		})
	}

	t.Run("Should isolate peer policies and session dependent availability", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		alpha := hostedRuntimeNativeTool("compozy__alpha", tools.RiskRead, true)
		beta := hostedRuntimeNativeTool("compozy__beta", tools.RiskRead, true)
		beta.Availability = &tools.NativeAvailabilityGroup{
			Check: func(_ context.Context, scope tools.Scope) tools.Availability {
				if scope.SessionID == "sess-unavailable" {
					return tools.Unavailable(tools.ReasonDependencyMissing)
				}
				return tools.Available()
			},
		}
		native, err := tools.NewNativeProvider(tools.BuiltinSource(), alpha, beta)
		if err != nil {
			t.Fatal(err)
		}
		var restricted atomic.Bool
		resolver := hostedPolicyResolver(func(_ context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
			inputs := tools.DefaultPolicyInputs()
			if scope.SessionID == "sess-restricted" || restricted.Load() {
				inputs.Session = tools.SessionToolPolicy{Enforced: true, Tools: []tools.ToolID{"compozy__alpha"}}
			}
			if scope.SessionID == "sess-agent" {
				patterns, err := tools.ParseToolPatterns([]string{"compozy__alpha"})
				if err != nil {
					return tools.PolicyInputs{}, err
				}
				inputs.Agent.Tools = patterns
			}
			if scope.SessionID == "sess-empty-agent" {
				inputs.Agent.Enforced = true
			}
			return inputs, nil
		})
		registry, err := tools.NewRegistry(
			tools.WithProviders(native),
			tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
		peer := hostedTestPeer(executable)
		full := hostedTestBind(t, service, "sess-full", peer)
		limited := hostedTestBind(t, service, "sess-restricted", peer)
		unavailable := hostedTestBind(t, service, "sess-unavailable", peer)
		agent := hostedTestBind(t, service, "sess-agent", peer)
		emptyAgent := hostedTestBind(t, service, "sess-empty-agent", peer)
		for _, tc := range []struct {
			bind string
			want []string
		}{
			{full.BindID, []string{"compozy__alpha", "compozy__beta"}},
			{limited.BindID, []string{"compozy__alpha"}},
			{unavailable.BindID, []string{"compozy__alpha"}},
			{agent.BindID, []string{"compozy__alpha"}},
			{emptyAgent.BindID, nil},
			{full.BindID, []string{"compozy__alpha", "compozy__beta"}},
		} {
			response, err := service.StreamProjection(t.Context(), tc.bind, peer, "")
			if err != nil || !slices.Equal(hostedToolIDs(response.Tools), tc.want) {
				t.Fatalf("projection = %#v, error = %v, want %v", response, err, tc.want)
			}
		}
		restricted.Store(true)
		response, err := service.StreamProjection(t.Context(), full.BindID, peer, "")
		if err != nil || !slices.Equal(hostedToolIDs(response.Tools), []string{"compozy__alpha"}) {
			t.Fatalf("policy refresh = %#v, error = %v", response, err)
		}
	})

	t.Run("Should keep profile and workspace views isolated across shared streams", func(t *testing.T) {
		t.Parallel()
		executable := hostedTestExecutable(t, "compozy")
		native, err := tools.NewNativeProvider(
			tools.BuiltinSource(),
			hostedRuntimeNativeTool("compozy__alpha", tools.RiskRead, true),
		)
		if err != nil {
			t.Fatal(err)
		}
		provider := &hostedCountingProvider{
			Provider: native,
			decorate: func(views []tools.Descriptor, scope tools.Scope) {
				views[0].Description = scope.ProfileID + "/" + scope.WorkspaceID
			},
		}
		registry, err := tools.NewRegistry(tools.WithProviders(provider))
		if err != nil {
			t.Fatal(err)
		}
		service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
		peer := hostedTestPeer(executable)
		for _, scope := range []struct{ profile, workspace string }{{"a", "a"}, {"b", "a"}, {"a", "b"}} {
			sessionID := "sess-" + scope.profile + "-" + scope.workspace
			launch, err := service.Launch(
				t.Context(),
				HostedLaunchRequest{SessionID: sessionID, ProfileID: scope.profile, WorkspaceID: scope.workspace},
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ArmLaunch(t.Context(), sessionID); err != nil {
				t.Fatal(err)
			}
			bind, err := service.Bind(
				t.Context(),
				HostedBindRequest{SessionID: sessionID, Nonce: hostedLaunchNonce(t, launch.Args)},
				peer,
			)
			if err != nil {
				t.Fatal(err)
			}
			response, err := service.StreamProjection(t.Context(), bind.BindID, peer, "")
			if err != nil || len(response.Tools) != 1 ||
				response.Tools[0].Descriptor.Description != scope.profile+"/"+scope.workspace {
				t.Fatalf("scoped projection = %#v, error = %v", response, err)
			}
		}
	})

	t.Run("Should discover each provider scope once per refresh window across peer policies", func(t *testing.T) {
		t.Parallel()
		// Invariant: stream rebuilds of peers in one provider scope list that provider once per
		// epoch and refresh window, while each peer keeps its own policy filtering.
		f := newHostedListingShareFixture(t)
		wake := func(description string) {
			t.Helper()
			f.wake(t, f.full, description)
			f.wake(t, f.restricted, description)
			f.wake(t, f.other, description)
		}
		wake("revision 0")
		if calls := f.listings(); calls != 2 {
			t.Fatalf("first wake listed %d times, want one per provider scope", calls)
		}
		f.revision.Store(1)
		f.advance(f.service.StreamRefreshInterval() / 2)
		wake("revision 0")
		if calls := f.listings(); calls != 2 {
			t.Fatalf("wakes inside the refresh window listed %d times, want 2", calls)
		}
		f.advance(f.service.StreamRefreshInterval())
		wake("revision 1")
		if calls := f.listings(); calls != 4 {
			t.Fatalf("wakes after the refresh window listed %d times, want 4", calls)
		}
		f.revision.Store(2)
		f.epoch.Advance()
		wake("revision 2")
		if calls := f.listings(); calls != 6 {
			t.Fatalf("wakes after an epoch advance listed %d times, want 6", calls)
		}
	})

	t.Run("Should expire a projection built late in a listing window with that window", func(t *testing.T) {
		t.Parallel()
		// Invariant: a projection built from a shared listing is never served past the listing's
		// refresh window, so upstream changes without an epoch advance surface within one window.
		f := newHostedListingShareFixture(t)
		refresh := f.service.StreamRefreshInterval()
		f.wake(t, f.full, "revision 0")
		f.advance(refresh * 5 / 6)
		f.wake(t, f.restricted, "revision 0")
		if calls := f.listings(); calls != 1 {
			t.Fatalf("late build listed %d times, want it to reuse the window's listing", calls)
		}
		f.revision.Store(1)
		f.advance(refresh / 3)
		f.wake(t, f.restricted, "revision 1")
		f.wake(t, f.full, "revision 1")
		if calls := f.listings(); calls != 2 {
			t.Fatalf("wakes after the listing window listed %d times, want one rotation", calls)
		}
	})

	// Invariant: a new listing window cannot inherit or extend a shared flight from an older window.
	// Owner: hosted shared projections; canonical suite: hosted projection generations.
	t.Run("Should keep a shared flight within its original listing window", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newHostedListingShareFixture(t)
			follower := f.bind(t, "sess-follower", "ws-shared")
			started, resume := make(chan struct{}), make(chan struct{})
			f.provider.decorate = func(views []tools.Descriptor, scope tools.Scope) {
				views[0].Description = fmt.Sprint("revision ", f.revision.Load())
				if scope.SessionID == "sess-full" {
					close(started)
					<-resume
				}
			}
			type projectionResult struct {
				response HostedProjectionResponse
				err      error
			}
			read := func(bindID string, done chan<- projectionResult) {
				response, err := f.service.StreamProjection(t.Context(), bindID, f.peer, "")
				done <- projectionResult{response, err}
			}
			leaderDone := make(chan projectionResult, 1)
			go read(f.full, leaderDone)
			<-started
			f.revision.Store(1)
			f.advance(f.service.StreamRefreshInterval())
			followerDone := make(chan projectionResult, 1)
			go read(follower, followerDone)
			synctest.Wait()
			close(resume)
			if leader := <-leaderDone; leader.err != nil {
				t.Fatal(leader.err)
			}
			current := <-followerDone
			if current.err != nil || len(current.response.Tools) != 2 ||
				current.response.Tools[0].Descriptor.Description != "revision 1" {
				t.Fatalf("projection in the new listing window = %#v, %v", current.response, current.err)
			}
			f.wake(t, follower, "revision 1")
		})
	})

	for _, cached := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should revalidate a consuming peer after its policy changes with cached=%t", cached),
			func(t *testing.T) {
				t.Parallel()
				executable := hostedTestExecutable(t, "compozy")
				native, err := tools.NewNativeProvider(tools.BuiltinSource(),
					hostedRuntimeNativeTool("compozy__alpha", tools.RiskRead, true),
					hostedRuntimeNativeTool("compozy__beta", tools.RiskRead, true))
				if err != nil {
					t.Fatal(err)
				}
				classified, resume := make(chan struct{}), make(chan struct{})
				var restricted, classifiedOnce, armed atomic.Bool
				resolver := hostedPolicyResolver(
					func(ctx context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
						inputs := tools.DefaultPolicyInputs()
						if scope.SessionID != "sess-changing" {
							return inputs, nil
						}
						if restricted.Load() {
							inputs.Session = tools.SessionToolPolicy{
								Enforced: true,
								Tools:    []tools.ToolID{"compozy__alpha"},
							}
						}
						if armed.Load() && classifiedOnce.CompareAndSwap(false, true) {
							close(classified)
							select {
							case <-resume:
							case <-ctx.Done():
								return tools.PolicyInputs{}, ctx.Err()
							}
						}
						return inputs, nil
					},
				)
				provider := &hostedCountingProvider{Provider: native}
				registry, err := tools.NewRegistry(tools.WithProviders(provider),
					tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}))
				if err != nil {
					t.Fatal(err)
				}
				service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
				peer := hostedTestPeer(executable)
				leader := hostedTestBind(t, service, "sess-stable", peer)
				follower := hostedTestBind(t, service, "sess-changing", peer)
				armed.Store(true)
				started := make(chan struct{})
				var first atomic.Bool
				provider.beforeList = func(ctx context.Context) error {
					if cached || !first.CompareAndSwap(false, true) {
						return nil
					}
					close(started)
					select {
					case <-resume:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				leaderDone := make(chan error, 1)
				go func() { _, err := service.StreamProjection(t.Context(), leader.BindID, peer, ""); leaderDone <- err }()
				if cached {
					if err := <-leaderDone; err != nil {
						t.Fatal(err)
					}
				} else {
					<-started
				}
				followerDone := make(chan error, 1)
				go func() {
					response, err := service.StreamProjection(t.Context(), follower.BindID, peer, "")
					if err == nil && !slices.Equal(hostedToolIDs(response.Tools), []string{"compozy__alpha"}) {
						err = fmt.Errorf("consumer received stale tools: %v", hostedToolIDs(response.Tools))
					}
					followerDone <- err
				}()
				<-classified
				restricted.Store(true)
				close(resume)
				if err := <-followerDone; err != nil {
					t.Fatal(err)
				}
				if !cached {
					if err := <-leaderDone; err != nil {
						t.Fatal(err)
					}
				}
			},
		)
	}

	for _, action := range []string{"cancel", "release", "advance epoch"} {
		t.Run("Should preserve other peers when a shared builder must "+action, func(t *testing.T) {
			t.Parallel()
			executable := hostedTestExecutable(t, "compozy")
			native, err := tools.NewNativeProvider(
				tools.BuiltinSource(),
				hostedRuntimeNativeTool("compozy__alpha", tools.RiskRead, true),
			)
			if err != nil {
				t.Fatal(err)
			}
			provider := &hostedCountingProvider{Provider: native}
			registry, err := tools.NewRegistry(tools.WithProviders(provider))
			if err != nil {
				t.Fatal(err)
			}
			service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
			epoch := NewProjectionEpoch()
			service.projectionEpoch = epoch.Current
			peer := hostedTestPeer(executable)
			leader := hostedTestBind(t, service, "sess-flight-leader", peer)
			follower := hostedTestBind(t, service, "sess-flight-follower", peer)
			started, resume := make(chan struct{}), make(chan struct{})
			var first atomic.Bool
			provider.beforeList = func(ctx context.Context) error {
				if !first.CompareAndSwap(false, true) {
					return nil
				}
				close(started)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-resume:
					return nil
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			finished := make(chan error, 1)
			go func() { _, err := service.StreamProjection(ctx, leader.BindID, peer, ""); finished <- err }()
			select {
			case <-started:
			case <-t.Context().Done():
				t.Fatal("builder did not start")
			}
			followerDone := make(chan error, 1)
			go func() {
				response, err := service.StreamProjection(t.Context(), follower.BindID, peer, "")
				if err == nil && !slices.Equal(hostedToolIDs(response.Tools), []string{"compozy__alpha"}) {
					err = fmt.Errorf("unexpected follower tools: %v", hostedToolIDs(response.Tools))
				}
				followerDone <- err
			}()
			switch action {
			case "cancel":
				cancel()
			case "release":
				service.ReleaseBind(leader.BindID)
			case "advance epoch":
				epoch.Advance()
			}
			close(resume)
			leaderErr := <-finished
			if action == "cancel" && !errors.Is(leaderErr, context.Canceled) {
				t.Fatalf("leader error = %v", leaderErr)
			}
			if action == "release" && !errors.Is(leaderErr, ErrHostedBindNotFound) {
				t.Fatalf("leader error = %v", leaderErr)
			}
			if action == "advance epoch" && leaderErr != nil {
				t.Fatal(leaderErr)
			}
			if err := <-followerDone; err != nil {
				t.Fatalf("follower: %v", err)
			}
			before := provider.calls.Load()
			if _, err := service.StreamProjection(t.Context(), follower.BindID, peer, ""); err != nil {
				t.Fatal(err)
			}
			if provider.calls.Load() != before {
				t.Fatal("surviving peer did not reuse the stable build")
			}
		})
	}

	for _, versioned := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should omit unchanged stream tools and deliver changed tools with versioned=%t", versioned),
			func(t *testing.T) {
				t.Parallel()

				executable := hostedTestExecutable(t, "compozy")
				registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
				var generation atomic.Uint64
				generation.Store(1)
				service := newHostedTestServiceWithProjectionGeneration(t, executable, registry,
					func(context.Context, tools.Scope) (string, bool) {
						return fmt.Sprint(generation.Load()), versioned
					},
				)
				service.projectionEpoch = generation.Load
				peer := hostedTestPeer(executable)
				bind := hostedTestBind(t, service, "sess-stream-digest", peer)
				first, err := service.StreamProjection(t.Context(), bind.BindID, peer, "")
				if err != nil || len(first.Tools) != 1 {
					t.Fatalf("initial projection = %#v, error = %v", first, err)
				}
				unchanged, err := service.StreamProjection(t.Context(), bind.BindID, peer, first.Digest)
				if err != nil || unchanged.Digest != first.Digest || unchanged.Tools != nil {
					t.Fatalf("unchanged projection = %#v, error = %v", unchanged, err)
				}
				registry.replaceViews([]tools.ToolView{hostedToolView("compozy__beta")})
				generation.Add(1)
				changed, err := service.StreamProjection(t.Context(), bind.BindID, peer, first.Digest)
				if err != nil || changed.Digest == first.Digest ||
					!slices.Equal(hostedToolIDs(changed.Tools), []string{"compozy__beta"}) {
					t.Fatalf("changed projection = %#v, error = %v", changed, err)
				}
				changed.Tools[0].Descriptor.Description = "caller mutation"
				fresh, err := service.Projection(t.Context(), bind.BindID, peer)
				if err != nil || len(fresh.Tools) != 1 || fresh.Tools[0].Descriptor.Description == "caller mutation" {
					t.Fatalf("isolated one-shot projection = %#v, error = %v", fresh, err)
				}
			},
		)
	}

	t.Run("Should retain the bootstrap projection until its generation advances", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		required := hostedToolView("mcp__local__echo_environment")
		registry := &hostedRegistryStub{
			bootstrapViews: []tools.ToolView{required},
			bootstrapSet:   true,
		}
		var generation atomic.Uint64
		generation.Store(1)
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) {
				return fmt.Sprint(generation.Load()), true
			},
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-bootstrap-generation", peer)
		if got, want := hostedToolIDs(bind.Tools), []string{required.Descriptor.ID.String()}; !slices.Equal(got, want) {
			t.Fatalf("Bind() tools = %#v, want bootstrap tools %#v", got, want)
		}

		projection, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(stable generation) error = %v", err)
		}
		if got, want := hostedToolIDs(
			projection.Tools,
		), []string{
			required.Descriptor.ID.String(),
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("Projection(stable generation) tools = %#v, want bootstrap tools %#v", got, want)
		}
		if got := registry.listCallCount(); got != 0 {
			t.Fatalf("registry List calls = %d, want 0 while bootstrap generation is stable", got)
		}

		generation.Add(1)
		changed, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(changed generation) error = %v", err)
		}
		if got := hostedToolIDs(changed.Tools); len(got) != 0 {
			t.Fatalf("Projection(changed generation) tools = %#v, want authoritative empty projection", got)
		}
		if got, want := registry.listCallCount(), 1; got != want {
			t.Fatalf("registry List calls = %d, want %d after generation advance", got, want)
		}
	})

	t.Run("Should rebuild a hosted projection when descriptors change after source expiry", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		source := tools.SourceRef{
			Kind:          tools.SourceMCP,
			Owner:         "fixture",
			RawServerName: "fixture",
			Scope:         "global",
		}
		alpha := []tools.MCPToolDescriptor{{ID: "mcp__fixture__alpha"}}
		beta := []tools.MCPToolDescriptor{{ID: "mcp__fixture__beta"}}
		executor := &CallExecutor{toolCache: mcpToolListCache{
			projectionStates: make(map[string]mcpToolProjectionState),
		}}
		now := time.Now()
		if err := recordTestToolProjection(executor,
			mcpProjectionSourceKey(source, "", ""),
			"",
			alpha,
			time.Minute,
			now,
		); err != nil {
			t.Fatalf("recordToolProjection(alpha) error = %v", err)
		}
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(ctx context.Context, _ tools.Scope) (string, bool) {
				return executor.ProjectionGeneration(ctx, []tools.SourceRef{source})
			},
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-expired-generation", peer)
		baselineCalls := registry.listCallCount()

		if _, err := service.Projection(t.Context(), bind.BindID, peer); err != nil {
			t.Fatalf("Projection(alpha) error = %v", err)
		}
		if err := recordTestToolProjection(executor,
			mcpProjectionSourceKey(source, "", ""),
			"",
			alpha,
			time.Millisecond,
			now.Add(-time.Second),
		); err != nil {
			t.Fatalf("recordToolProjection(expire alpha) error = %v", err)
		}
		registry.replaceViews([]tools.ToolView{hostedToolView("compozy__beta")})
		if err := recordTestToolProjection(executor,
			mcpProjectionSourceKey(source, "", ""),
			"",
			beta,
			time.Minute,
			time.Now(),
		); err != nil {
			t.Fatalf("recordToolProjection(beta) error = %v", err)
		}

		projection, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(beta) error = %v", err)
		}
		if got, want := hostedToolIDs(projection.Tools), []string{"compozy__beta"}; !slices.Equal(got, want) {
			t.Fatalf("Projection(beta) tools = %#v, want %#v", got, want)
		}
		if got, want := registry.listCallCount(), baselineCalls+1; got != want {
			t.Fatalf("registry List calls = %d, want %d after descriptor generation changed", got, want)
		}
	})

	t.Run("Should build once per bind and authoritative generation", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{
			views: []tools.ToolView{hostedToolView("compozy__alpha")},
		}
		var generation atomic.Uint64
		generation.Store(1)
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) {
				return fmt.Sprint(generation.Load()), true
			},
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-generation-cache", peer)
		baselineCalls := registry.listCallCount()

		first, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(first) error = %v", err)
		}
		second, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(second) error = %v", err)
		}
		if got, want := registry.listCallCount(), baselineCalls; got != want {
			t.Fatalf("registry List calls = %d, want %d for unchanged generation", got, want)
		}

		wantSchema := string(second.Tools[0].Descriptor.InputSchema)
		first.Tools[0].Descriptor.InputSchema[0] = '['
		first.Tools[0].Decision.ReasonCodes = append(
			first.Tools[0].Decision.ReasonCodes,
			tools.ReasonPolicyDenied,
		)
		if string(second.Tools[0].Descriptor.InputSchema) != wantSchema {
			t.Fatalf(
				"cached schema = %s after caller mutation, want isolated %s",
				second.Tools[0].Descriptor.InputSchema,
				wantSchema,
			)
		}
		if slices.Contains(second.Tools[0].Decision.ReasonCodes, tools.ReasonPolicyDenied) {
			t.Fatalf("cached decision reasons leaked caller mutation: %#v", second.Tools[0].Decision.ReasonCodes)
		}

		registry.replaceViews([]tools.ToolView{hostedToolView("compozy__beta")})
		generation.Add(1)
		changed, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(changed generation) error = %v", err)
		}
		if got, want := hostedToolIDs(changed.Tools), []string{"compozy__beta"}; !slices.Equal(got, want) {
			t.Fatalf("changed projection tools = %#v, want %#v", got, want)
		}
		if got, want := registry.listCallCount(), baselineCalls+1; got != want {
			t.Fatalf("registry List calls = %d, want %d after generation advance", got, want)
		}
	})

	t.Run("Should coalesce concurrent cold misses into one registry list", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		ctx := testContext(t)
		generationReached := make(chan struct{}, 2)
		releaseGeneration := make(chan struct{})
		listStarted := make(chan struct{}, 1)
		releaseList := make(chan struct{})
		releaseGenerationOnce := sync.OnceFunc(func() { close(releaseGeneration) })
		releaseListOnce := sync.OnceFunc(func() { close(releaseList) })
		t.Cleanup(func() {
			releaseGenerationOnce()
			releaseListOnce()
		})
		var gateGeneration atomic.Bool
		var generation atomic.Uint64
		generation.Store(1)
		registry := &hostedRegistryStub{
			views: []tools.ToolView{hostedToolView("compozy__alpha")},
		}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(ctx context.Context, _ tools.Scope) (string, bool) {
				if gateGeneration.Load() {
					generationReached <- struct{}{}
					select {
					case <-releaseGeneration:
					case <-ctx.Done():
					}
				}
				return fmt.Sprint(generation.Load()), true
			},
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-concurrent-generation", peer)
		baselineCalls := registry.listCallCount()
		registry.listStarted = listStarted
		registry.releaseList = releaseList
		generation.Add(1)
		gateGeneration.Store(true)

		type projectionResult struct {
			response HostedProjectionResponse
			err      error
		}
		results := make(chan projectionResult, 2)
		for range 2 {
			go func() {
				response, err := service.Projection(ctx, bind.BindID, peer)
				results <- projectionResult{response: response, err: err}
			}()
		}
		for range 2 {
			select {
			case <-generationReached:
			case <-ctx.Done():
				t.Fatalf("concurrent projection did not reach generation lookup: %v", ctx.Err())
			}
		}
		t.Cleanup(redact.RegisterRequiredSecret("unrelated-secret-during-authoritative-projection"))
		releaseGenerationOnce()
		select {
		case <-listStarted:
		case <-ctx.Done():
			t.Fatalf("projection did not begin the registry list: %v", ctx.Err())
		}
		releaseListOnce()

		for range 2 {
			select {
			case result := <-results:
				if result.err != nil {
					t.Fatalf("Projection() error = %v", result.err)
				}
				got := hostedToolIDs(result.response.Tools)
				want := []string{"compozy__alpha"}
				if !slices.Equal(got, want) {
					t.Fatalf("Projection() tools = %#v, want %#v", got, want)
				}
			case <-ctx.Done():
				t.Fatalf("concurrent projection did not return: %v", ctx.Err())
			}
		}
		if got, want := registry.listCallCount(), baselineCalls+1; got != want {
			t.Fatalf("registry List calls = %d, want %d for one concurrent cold miss", got, want)
		}
	})

	t.Run("Should recompute when the generation is not authoritative", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) { return "", false },
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-unknown-generation", peer)
		baselineCalls := registry.listCallCount()

		for range 2 {
			if _, err := service.Projection(t.Context(), bind.BindID, peer); err != nil {
				t.Fatalf("Projection() error = %v", err)
			}
		}
		if got, want := registry.listCallCount(), baselineCalls+2; got != want {
			t.Fatalf("registry List calls = %d, want %d for unknown generation", got, want)
		}
		changedView := hostedToolView("compozy__alpha")
		changedView.Descriptor.InputSchema = json.RawMessage(`{"type":"object"}`)
		changedView.Availability.Executable = false
		changedView.Decision.Callable = false
		registry.replaceViews([]tools.ToolView{changedView})
		changed, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(changed without generation) error = %v", err)
		}
		requireHostedProjectionDigest(t, changed)
		if changed.Digest == bind.Digest || changed.Tools[0].Availability.Executable ||
			changed.Tools[0].Decision.Callable {
			t.Fatal("projection retained stale schema, availability, or policy without an authoritative generation")
		}
		if got, want := registry.listCallCount(), baselineCalls+3; got != want {
			t.Fatalf("registry List calls = %d, want %d after live changes", got, want)
		}
	})

	t.Run("Should bound unversioned stream rebuilds by refresh interval and daemon epoch", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		var generationLookups atomic.Int64
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) {
				generationLookups.Add(1)
				return "", false
			},
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-unversioned-stream", peer)
		current := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
		var epoch atomic.Uint64
		epoch.Store(1)
		service.now = func() time.Time { return current }
		service.projectionEpoch = epoch.Load
		baselineCalls := registry.listCallCount()
		baselineLookups := generationLookups.Load()
		stream := func(label string) HostedProjectionResponse {
			t.Helper()
			response, err := service.StreamProjection(t.Context(), bind.BindID, peer, "")
			if err != nil {
				t.Fatalf("StreamProjection(%s) error = %v", label, err)
			}
			snapshot, err := service.StreamSnapshot(t.Context(), bind.BindID, peer)
			if err != nil || snapshot.Digest != response.Digest ||
				!slices.Equal(hostedToolIDs(snapshot.Tools), hostedToolIDs(response.Tools)) {
				t.Fatalf("StreamSnapshot(%s) diverged from stream: %#v, %v", label, snapshot, err)
			}
			return response
		}

		stream("cold")
		for range 5 {
			stream("within refresh")
		}
		if got, want := registry.listCallCount(), baselineCalls+1; got != want {
			t.Fatalf("registry List calls = %d, want %d within one refresh interval", got, want)
		}
		if got, want := generationLookups.Load(), baselineLookups+1; got != want {
			t.Fatalf("generation lookups = %d, want %d within one refresh interval", got, want)
		}

		registry.replaceViews([]tools.ToolView{hostedToolView("compozy__beta")})
		epoch.Add(1)
		if got := hostedToolIDs(stream("epoch advance").Tools); !slices.Equal(got, []string{"compozy__beta"}) {
			t.Fatalf("StreamProjection(epoch advance) tools = %#v, want immediate rebuild", got)
		}

		registry.replaceViews([]tools.ToolView{hostedToolView("compozy__gamma")})
		current = current.Add(hostedUnversionedStreamRefresh)
		if got := hostedToolIDs(stream("refresh elapsed").Tools); !slices.Equal(got, []string{"compozy__gamma"}) {
			t.Fatalf("StreamProjection(refresh elapsed) tools = %#v, want live availability", got)
		}
		if got, want := registry.listCallCount(), baselineCalls+3; got != want {
			t.Fatalf("registry List calls = %d, want %d after epoch and refresh rebuilds", got, want)
		}
		if _, err := service.Projection(t.Context(), bind.BindID, peer); err != nil {
			t.Fatalf("Projection() error = %v", err)
		}
		if got, want := registry.listCallCount(), baselineCalls+4; got != want {
			t.Fatalf("registry List calls = %d, want %d: one-shot Projection must stay fresh", got, want)
		}
	})

	t.Run("Should rebuild an unversioned stream projection invalidated during its build", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) { return "", false },
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-unversioned-race", peer)
		var epoch atomic.Uint64
		epoch.Store(1)
		service.projectionEpoch = epoch.Load
		invalidate := sync.OnceFunc(func() {
			registry.replaceViews([]tools.ToolView{hostedToolView("compozy__beta")})
			epoch.Add(1)
		})
		registry.mu.Lock()
		registry.onListed = invalidate
		registry.mu.Unlock()

		for _, label := range []string{"invalidated build", "cached rebuild"} {
			response, err := service.StreamProjection(t.Context(), bind.BindID, peer, "")
			if err != nil {
				t.Fatalf("StreamProjection(%s) error = %v", label, err)
			}
			if got := hostedToolIDs(response.Tools); !slices.Equal(got, []string{"compozy__beta"}) {
				t.Fatalf("StreamProjection(%s) tools = %#v, want views listed after the epoch advance", label, got)
			}
		}
	})

	t.Run("Should hand one-shot readers private copies of shared cached snapshots", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) { return "stable", true },
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-cache-alias", peer)
		first, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(first) error = %v", err)
		}
		baselineCalls := registry.listCallCount()
		first.Tools[0].Descriptor.InputSchema[0] = '!'
		first.Tools[0].Descriptor.Tags = append(first.Tools[0].Descriptor.Tags, "mutated")
		first.Tools[0].Availability.ReasonCodes = append(
			first.Tools[0].Availability.ReasonCodes,
			tools.ReasonPolicyDenied,
		)

		second, err := service.Projection(t.Context(), bind.BindID, peer)
		if err != nil {
			t.Fatalf("Projection(cache hit) error = %v", err)
		}
		streamed, err := service.StreamProjection(t.Context(), bind.BindID, peer, "")
		if err != nil {
			t.Fatalf("StreamProjection(cache hit) error = %v", err)
		}
		if got := registry.listCallCount(); got != baselineCalls {
			t.Fatalf("registry List calls = %d, want %d: reads must hit the generation cache", got, baselineCalls)
		}
		pristine := hostedToolView("compozy__alpha")
		for label, response := range map[string]HostedProjectionResponse{"projection": second, "stream": streamed} {
			if response.Digest != first.Digest || len(response.Tools) != 1 ||
				!json.Valid(response.Tools[0].Descriptor.InputSchema) ||
				!slices.Equal(response.Tools[0].Descriptor.Tags, pristine.Descriptor.Tags) ||
				len(response.Tools[0].Availability.ReasonCodes) != 0 {
				t.Fatalf("%s cache hit = %#v, want the snapshot unaffected by caller mutation", label, response)
			}
		}
	})

	t.Run("Should signal projection waiters on epoch advance and bind release only", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) { return "", false },
		)
		epoch := NewProjectionEpoch()
		service.projectionEpoch = epoch.Current
		service.projectionChanges = epoch.Changes
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-change-signal", peer)
		sibling := hostedTestBind(t, service, "sess-change-signal-sibling", peer)

		changes := service.ProjectionChanges(bind.BindID)
		for range 3 {
			if _, err := service.StreamProjection(t.Context(), bind.BindID, peer, ""); err != nil {
				t.Fatalf("StreamProjection() error = %v", err)
			}
		}
		requireHostedSignalOpen(t, changes.Epoch, "epoch before advance")
		requireHostedSignalOpen(t, changes.Released, "release before release")

		before := epoch.Current()
		if got := epoch.Advance(); got != before+1 {
			t.Fatalf("Advance() = %d, want %d", got, before+1)
		}
		requireHostedSignalClosed(t, changes.Epoch, "epoch after advance")
		rearmed := service.ProjectionChanges(bind.BindID)
		requireHostedSignalOpen(t, rearmed.Epoch, "re-armed epoch")

		other := service.ProjectionChanges(sibling.BindID)
		service.ReleaseBind(bind.BindID)
		requireHostedSignalClosed(t, rearmed.Released, "release after release")
		requireHostedSignalClosed(t, service.ProjectionChanges(bind.BindID).Released, "release captured too late")
		requireHostedSignalOpen(t, other.Released, "sibling release")
	})

	// Invariant: only a stream with an active run re-reads at the short interval, and a run start wakes it.
	// Owner: hosted projection streams; canonical suite: hosted projection generations.
	t.Run("Should wait longer between runs and wake the stream when a run starts", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
		peer := hostedTestPeer(executable)
		const sessionID = "sess-run-cadence"
		bind := hostedTestBind(t, service, sessionID, peer)
		sibling := hostedTestBind(t, service, "sess-run-cadence-sibling", peer)
		active, idle := service.StreamRefreshInterval(), 10*service.StreamRefreshInterval()
		read := func(label string, want time.Duration) HostedProjectionChanges {
			t.Helper()
			changes := service.ProjectionChanges(bind.BindID)
			if changes.Refresh != want {
				t.Fatalf("%s refresh = %s, want %s", label, changes.Refresh, want)
			}
			requireHostedSignalOpen(t, changes.RunStarted, label+" run start")
			return changes
		}

		waiting := read("before the first run", idle)
		other := service.ProjectionChanges(sibling.BindID)
		if err := service.BindRun(t.Context(), sessionID, "run-1", 1); err != nil {
			t.Fatal(err)
		}
		requireHostedSignalClosed(t, waiting.RunStarted, "first run start")
		requireHostedSignalOpen(t, other.RunStarted, "sibling run start")

		running := read("during the run", active)
		if err := service.BindRun(t.Context(), sessionID, "run-1", 2); err != nil {
			t.Fatal(err)
		}
		requireHostedSignalOpen(t, running.RunStarted, "same run with a new generation")
		service.ReleaseRun(sessionID, "run-1", 2)
		waiting = read("after the run", idle)
		if err := service.BindRun(t.Context(), sessionID, "run-2", 3); err != nil {
			t.Fatal(err)
		}
		requireHostedSignalClosed(t, waiting.RunStarted, "second run start")
	})

	t.Run("Should discard a released bind cache entry", func(t *testing.T) {
		t.Parallel()

		executable := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__alpha")}}
		service := newHostedTestServiceWithProjectionGeneration(
			t,
			executable,
			registry,
			func(context.Context, tools.Scope) (string, bool) { return "1", true },
		)
		peer := hostedTestPeer(executable)
		bind := hostedTestBind(t, service, "sess-release-cache", peer)
		if _, err := service.Projection(t.Context(), bind.BindID, peer); err != nil {
			t.Fatalf("Projection() error = %v", err)
		}
		if err := service.ReleaseBindForPeer(t.Context(), bind.BindID, peer); err != nil {
			t.Fatalf("ReleaseBindForPeer() error = %v", err)
		}
		if got := service.projectionCacheSize(); got != 0 {
			t.Fatalf("projection cache entries = %d, want 0 after release", got)
		}
	})
}

func TestHostedServiceProjectionMatchesRegistrySessionProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should mirror callable session projection and keep operator denial diagnostics", func(t *testing.T) {
		t.Parallel()

		readID := tools.ToolIDToolInfo
		mutateID := tools.ToolIDLoopCancel
		registry := hostedRuntimeRegistry(t, tools.PolicyInputs{
			SystemPermissionMode: tools.PermissionModeApproveReads,
			ApprovalAvailable:    false,
		}, nil, hostedRuntimeNativeTool(readID, tools.RiskRead, true), hostedRuntimeNativeTool(
			mutateID,
			tools.RiskMutating,
			false,
		))
		executable := hostedTestExecutable(t, "compozy")
		service := newHostedTestService(
			t,
			executable,
			registry,
			func() time.Time { return time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC) },
		)
		peer := hostedTestPeer(executable)
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{
			SessionID:   "sess-1",
			WorkspaceID: "ws-1",
			AgentName:   "codex",
		})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-1"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		bind, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-1", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		)
		if err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		scope := tools.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "codex"}
		sessionProjection, err := registry.SessionProjection(t.Context(), scope)
		if err != nil {
			t.Fatalf("SessionProjection() error = %v", err)
		}
		if got, want := hostedToolIDs(bind.Tools), hostedToolIDs(sessionProjection); !slices.Equal(got, want) {
			t.Fatalf("hosted bind tools = %#v, want registry session projection %#v", got, want)
		}
		if got := hostedToolIDs(bind.Tools); slices.Contains(got, mutateID.String()) {
			t.Fatalf("hosted projection exposed approval-unreachable tool: %#v", got)
		}

		operatorProjection, err := registry.OperatorProjection(t.Context(), scope)
		if err != nil {
			t.Fatalf("OperatorProjection() error = %v", err)
		}
		mutating := hostedViewByID(operatorProjection, mutateID)
		if mutating == nil ||
			!slices.Contains(mutating.Decision.ReasonCodes, tools.ReasonApprovalRequired) ||
			!slices.Contains(mutating.Decision.ReasonCodes, tools.ReasonApprovalUnreachable) {
			t.Fatalf("operator mutating view = %#v, want denial diagnostics", mutating)
		}
	})
}

func TestHostedServiceCallUsesRegistryApprovalBridge(t *testing.T) {
	t.Parallel()

	t.Run("Should request daemon-mediated approval without accepting hosted approval tokens", func(t *testing.T) {
		t.Parallel()

		mutateID := tools.ToolIDLoopCancel
		bridge := &hostedApprovalBridge{}
		registry := hostedRuntimeRegistry(t, tools.PolicyInputs{
			SystemPermissionMode: tools.PermissionModeDenyAll,
			ApprovalAvailable:    true,
		}, bridge, hostedRuntimeNativeTool(mutateID, tools.RiskMutating, false))
		executable := hostedTestExecutable(t, "compozy")
		service := newHostedTestService(
			t,
			executable,
			registry,
			func() time.Time { return time.Date(2026, 4, 30, 12, 30, 0, 0, time.UTC) },
		)
		service.activeTurnID = func(_ context.Context, session, run string, generation int64) string {
			if session != "sess-approval" || run != "run-approval" || generation != 19 {
				t.Fatalf("unexpected approval origin = %q, %q, %d", session, run, generation)
			}
			return "turn-approval"
		}
		peer := hostedTestPeer(executable)
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{
			SessionID:   "sess-approval",
			WorkspaceID: "ws-approval",
			AgentName:   "codex",
		})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-approval"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		bind, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-approval", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		)
		if err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		if !slices.Contains(hostedToolIDs(bind.Tools), mutateID.String()) {
			t.Fatalf("bind tools = %#v, want approval-mediated tool", hostedToolIDs(bind.Tools))
		}
		if err = service.BindRun(t.Context(), "sess-approval", "run-approval", 19); err != nil {
			t.Fatalf("BindRun() error = %v", err)
		}

		_, err = service.Call(t.Context(), HostedCallRequest{
			BindID:   bind.BindID,
			ToolName: mutateID.String(),
			Input:    json.RawMessage(`{"approval_token":"client-supplied","message":"run"}`),
		}, peer)
		if err != nil {
			t.Fatalf("Call(approval mediated) error = %v", err)
		}
		scope, call, view := bridge.last(t)
		if scope.SessionID != "sess-approval" || scope.WorkspaceID != "ws-approval" || scope.AgentName != "codex" ||
			scope.RunID != "run-approval" || scope.Generation != 19 {
			t.Fatalf("approval scope = %#v, want hosted session scope", scope)
		}
		if call.ToolID != mutateID || call.ApprovalToken != "" ||
			call.TurnID != "turn-approval" || call.RunID != "run-approval" || call.Generation != 19 {
			t.Fatalf("approval call = %#v, want hosted call without approval token", call)
		}
		if view == nil || view.Descriptor.ID != mutateID || !view.Decision.ApprovalRequired {
			t.Fatalf("approval view = %#v, want approval-required tool view", view)
		}
	})
}

func TestHostedServiceReleaseAndFailureBranches(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
	executable := hostedTestExecutable(t, "compozy")
	registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
	peer := hostedTestPeer(executable)

	t.Run("Should reject disabled service and invalid construction", func(t *testing.T) {
		t.Parallel()

		disabled, err := NewHostedService(&HostedConfig{ExpectedBinary: executable})
		if err != nil {
			t.Fatalf("NewHostedService(disabled) error = %v", err)
		}
		if _, err := disabled.Launch(
			t.Context(),
			HostedLaunchRequest{SessionID: "sess-disabled"},
		); !errors.Is(
			err,
			ErrHostedDisabled,
		) {
			t.Fatalf("Launch(disabled) error = %v, want ErrHostedDisabled", err)
		}
		for _, limit := range []int{-1, maxHostedCodexProxies + 1} {
			if _, err := NewHostedService(
				&HostedConfig{ExpectedBinary: executable, MaxCodexProxies: limit},
			); err == nil || !strings.Contains(err.Error(), "MaxCodexProxies must be between 0 and 16") {
				t.Fatalf("proxy limit %d returned %v, want the proxy limit validation error", limit, err)
			}
		}
		limited, err := NewHostedService(&HostedConfig{ExpectedBinary: executable, MaxCodexProxies: 2})
		if err != nil || limited.maxCodexProxies != 2 {
			t.Fatalf("expected a limit of two proxies, got error %v", err)
		}
		if _, err := NewHostedService(&HostedConfig{Enabled: true}); err == nil {
			t.Fatal("NewHostedService(blank expected binary) error = nil, want error")
		}
	})

	t.Run("Should cancel unbound launch records", func(t *testing.T) {
		t.Parallel()

		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-cancel"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		nonce := hostedLaunchNonce(t, launch.Args)
		service.CancelLaunch(t.Context(), "sess-cancel")
		_, err = service.Bind(t.Context(), HostedBindRequest{SessionID: "sess-cancel", Nonce: nonce}, peer)
		if !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("Bind(after CancelLaunch) error = %v, want ErrHostedNonceInvalid", err)
		}
	})

	t.Run("Should discard an unarmed launch when arming fails", func(t *testing.T) {
		t.Parallel()

		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		if _, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-arm-failed"}); err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err := service.WaitForBind(t.Context(), "sess-arm-failed"); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("WaitForBind(unarmed) = %v, want ErrHostedNonceInvalid", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := service.ArmLaunch(ctx, "sess-arm-failed"); !errors.Is(err, context.Canceled) {
			t.Fatalf("ArmLaunch(canceled) error = %v, want context.Canceled", err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-arm-failed"); !errors.Is(err, ErrHostedNonceInvalid) {
			t.Fatalf("ArmLaunch(after failed arm) error = %v, want ErrHostedNonceInvalid", err)
		}
	})

	t.Run("Should preserve an armed launch when a repeat arm fails", func(t *testing.T) {
		t.Parallel()

		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-arm-preserved"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err := service.ArmLaunch(t.Context(), "sess-arm-preserved"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := service.ArmLaunch(ctx, "sess-arm-preserved"); !errors.Is(err, context.Canceled) {
			t.Fatalf("ArmLaunch(canceled repeat) error = %v, want context.Canceled", err)
		}
		if _, err := service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-arm-preserved", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		); err != nil {
			t.Fatalf("Bind(after canceled repeat arm) error = %v", err)
		}
	})

	t.Run("Should release bind and session records", func(t *testing.T) {
		t.Parallel()

		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		first := hostedTestBind(t, service, "sess-release-bind", peer)
		otherPeer := peer
		otherPeer.PID = 54321
		if err := service.ReleaseBindForPeer(
			t.Context(),
			first.BindID,
			otherPeer,
		); !errors.Is(
			err,
			ErrHostedPeerInvalid,
		) {
			t.Fatalf("ReleaseBindForPeer(other peer) error = %v, want ErrHostedPeerInvalid", err)
		}
		if _, err := service.Projection(t.Context(), first.BindID, peer); err != nil {
			t.Fatalf("Projection(after rejected ReleaseBindForPeer) error = %v", err)
		}
		if err := service.ReleaseBindForPeer(t.Context(), first.BindID, peer); err != nil {
			t.Fatalf("ReleaseBindForPeer(owner) error = %v", err)
		}
		if _, err := service.Projection(t.Context(), first.BindID, peer); !errors.Is(err, ErrHostedBindNotFound) {
			t.Fatalf("Projection(after ReleaseBind) error = %v, want ErrHostedBindNotFound", err)
		}

		second := hostedTestBind(t, service, "sess-release-session", peer)
		service.ReleaseSession(t.Context(), "sess-release-session")
		if _, err := service.Projection(t.Context(), second.BindID, peer); !errors.Is(err, ErrHostedBindNotFound) {
			t.Fatalf("Projection(after ReleaseSession) error = %v, want ErrHostedBindNotFound", err)
		}
	})

	t.Run("Should fail closed when registry is unavailable", func(t *testing.T) {
		t.Parallel()

		service := newHostedTestService(t, executable, nil, func() time.Time { return now })
		launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: "sess-no-registry"})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		if err = service.ArmLaunch(t.Context(), "sess-no-registry"); err != nil {
			t.Fatalf("ArmLaunch() error = %v", err)
		}
		_, err = service.Bind(
			t.Context(),
			HostedBindRequest{SessionID: "sess-no-registry", Nonce: hostedLaunchNonce(t, launch.Args)},
			peer,
		)
		if !errors.Is(err, ErrHostedRegistryRequired) {
			t.Fatalf("Bind(no registry) error = %v, want ErrHostedRegistryRequired", err)
		}
	})

	t.Run("Should reject missing bind and invalid tool names", func(t *testing.T) {
		t.Parallel()

		service := newHostedTestService(t, executable, registry, func() time.Time { return now })
		if _, err := service.Projection(t.Context(), "", peer); !errors.Is(err, ErrHostedBindRequired) {
			t.Fatalf("Projection(blank bind) error = %v, want ErrHostedBindRequired", err)
		}
		bind := hostedTestBind(t, service, "sess-invalid-call", peer)
		if _, err := service.Call(t.Context(), HostedCallRequest{
			BindID:   bind.BindID,
			ToolName: "not valid",
		}, peer); err == nil {
			t.Fatal("Call(invalid tool name) error = nil, want validation error")
		}
	})

	t.Run("Should default empty call input to object", func(t *testing.T) {
		t.Parallel()

		localRegistry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
		service := newHostedTestService(t, executable, localRegistry, func() time.Time { return now })
		bind := hostedTestBind(t, service, "sess-empty-input", peer)
		if err := service.BindRun(t.Context(), "sess-empty-input", "run-empty-input", 23); err != nil {
			t.Fatalf("BindRun() error = %v", err)
		}
		if _, err := service.Call(t.Context(), HostedCallRequest{
			BindID:   bind.BindID,
			ToolName: "compozy__hosted_echo",
		}, peer); err != nil {
			t.Fatalf("Call(empty input) error = %v", err)
		}
		_, call := localRegistry.lastCall(t)
		if string(call.Input) != `{}` {
			t.Fatalf("Call input = %s, want {}", call.Input)
		}
	})
}

func hostedTestInspector(parent hostedParent, started time.Time) func(int) (procutil.ScannedProcess, error) {
	return func(pid int) (procutil.ScannedProcess, error) {
		if pid == parent.pid {
			return procutil.ScannedProcess{PID: pid, StartedAt: parent.started}, nil
		}
		return procutil.ScannedProcess{PID: pid, PPID: parent.pid, StartedAt: started}, nil
	}
}

func hostedCodexLaunch(t *testing.T) (*HostedService, HostedBindRequest, PeerInfo, PeerInfo) {
	t.Helper()
	executable := hostedTestExecutable(t, "compozy")
	registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView("compozy__hosted_echo")}}
	service := newHostedTestService(t, executable, registry, time.Now)
	service.inspectProcess = hostedTestInspector(hostedParent{pid: 42, started: time.Unix(100, 0)}, time.Unix(101, 0))
	req := HostedBindRequest{SessionID: "sess-codex"}
	server, err := service.Launch(
		t.Context(),
		HostedLaunchRequest{SessionID: req.SessionID, EagerTools: true, Codex: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Nonce = hostedLaunchNonce(t, server.Args)
	if err := service.ArmLaunch(t.Context(), req.SessionID); err != nil {
		t.Fatal(err)
	}
	first := hostedTestPeer(executable)
	second := first
	second.PID++
	return service, req, first, second
}

func newHostedTestService(
	t *testing.T,
	executable string,
	registry tools.Registry,
	now func() time.Time,
) *HostedService {
	t.Helper()

	counter := byte(1)
	service, err := NewHostedService(&HostedConfig{
		Enabled:        true,
		BindNonceTTL:   2 * time.Second,
		ExpectedBinary: executable,
		Registry: func() tools.Registry {
			return registry
		},
		Now: now,
		NonceReader: func(dst []byte) error {
			for i := range dst {
				dst[i] = counter
				counter++
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewHostedService() error = %v", err)
	}
	// The peers of these tests have no real process.
	service.peerAlive = func(int) bool { return true }
	return service
}

func newHostedTestServiceWithProjectionGeneration(
	t *testing.T,
	executable string,
	registry tools.Registry,
	generation HostedProjectionGeneration,
) *HostedService {
	t.Helper()

	service, err := NewHostedService(&HostedConfig{
		Enabled:              true,
		ExpectedBinary:       executable,
		Registry:             func() tools.Registry { return registry },
		ProjectionGeneration: generation,
	})
	if err != nil {
		t.Fatalf("NewHostedService() error = %v", err)
	}
	// The peers of these tests have no real process.
	service.peerAlive = func(int) bool { return true }
	return service
}

func hostedTestBind(
	t *testing.T,
	service *HostedService,
	sessionID string,
	peer PeerInfo,
) HostedBindResponse {
	t.Helper()

	launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: sessionID})
	if err != nil {
		t.Fatalf("Launch(%q) error = %v", sessionID, err)
	}
	if err := service.ArmLaunch(t.Context(), sessionID); err != nil {
		t.Fatalf("ArmLaunch(%q) error = %v", sessionID, err)
	}
	bind, err := service.Bind(
		t.Context(),
		HostedBindRequest{SessionID: sessionID, Nonce: hostedLaunchNonce(t, launch.Args)},
		peer,
	)
	if err != nil {
		t.Fatalf("Bind(%q) error = %v", sessionID, err)
	}
	return bind
}

func hostedTestExecutable(t *testing.T, name string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q) error = %v", path, err)
	}
	return resolved
}

func hostedTestPeer(executable string) PeerInfo {
	return PeerInfo{
		Supported:      true,
		PID:            12345,
		UID:            os.Getuid(),
		ExecutablePath: executable,
	}
}

func hostedLaunchNonce(t *testing.T, args []string) string {
	t.Helper()

	for i := range args {
		if args[i] == "--bind-nonce" && i+1 < len(args) {
			return args[i+1]
		}
	}
	t.Fatalf("launch args = %#v, want --bind-nonce", args)
	return ""
}

func hostedToolIDs(views []tools.ToolView) []string {
	ids := make([]string, 0, len(views))
	for i := range views {
		ids = append(ids, views[i].Descriptor.ID.String())
	}
	return ids
}

func requireHostedSignalOpen(t *testing.T, signal <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-signal:
		t.Fatalf("%s signal closed, want open", label)
	default:
	}
}

func requireHostedSignalClosed(t *testing.T, signal <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-signal:
	default:
		t.Fatalf("%s signal open, want closed", label)
	}
}

func hostedToolView(id tools.ToolID) tools.ToolView {
	return tools.ToolView{
		Descriptor: tools.Descriptor{
			ID:               id,
			Backend:          tools.BackendRef{Kind: tools.BackendNativeGo, NativeName: id.String()},
			ToolPresentation: tools.NewToolPresentation("Hosted "+id.String(), "", ""),
			Description:      "Hosted test tool",
			InputSchema: json.RawMessage(
				`{"type":"object","properties":{"message":{"type":"string"}},"additionalProperties":false}`,
			),
			OutputSchema: json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}}}`),
			Source:       tools.SourceRef{Kind: tools.SourceBuiltin, Owner: "daemon"},
			Visibility:   tools.VisibilityModel,
			Risk:         tools.RiskRead,
			ReadOnly:     true,
		},
		Availability: tools.Availability{
			Registered: true,
			Enabled:    true,
			Available:  true,
			Authorized: true,
			Executable: true,
		},
		Decision: tools.EffectiveToolDecision{
			VisibleToOperator:    true,
			VisibleToSession:     true,
			Callable:             true,
			RegistryPolicyResult: "allowed",
		},
	}
}

func hostedRuntimeRegistry(
	t *testing.T,
	inputs tools.PolicyInputs,
	bridge tools.ApprovalBridge,
	nativeTools ...tools.NativeTool,
) *tools.RuntimeRegistry {
	t.Helper()

	provider, err := tools.NewNativeProvider(tools.BuiltinSource(), nativeTools...)
	if err != nil {
		t.Fatalf("NewNativeProvider() error = %v", err)
	}
	options := []tools.RegistryOption{
		tools.WithProviders(provider),
		tools.WithPolicyInputs(inputs, tools.ToolsetCatalog{}),
	}
	if bridge != nil {
		options = append(options, tools.WithApprovalBridge(bridge))
	}
	registry, err := tools.NewRegistry(options...)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

func hostedRuntimeNativeTool(id tools.ToolID, risk tools.RiskClass, readOnly bool) tools.NativeTool {
	return tools.NativeTool{
		Descriptor: tools.Descriptor{
			ID:               id,
			Backend:          tools.BackendRef{Kind: tools.BackendNativeGo, NativeName: id.String()},
			ToolPresentation: tools.NewToolPresentation("Hosted "+id.String(), "", ""),
			Description:      "Hosted runtime test tool",
			InputSchema:      json.RawMessage(`{"type":"object"}`),
			OutputSchema:     json.RawMessage(`{"type":"object"}`),
			Source:           tools.BuiltinSource(),
			Visibility:       tools.VisibilityModel,
			Risk:             risk,
			ReadOnly:         readOnly,
			Destructive:      risk == tools.RiskDestructive,
			OpenWorld:        risk == tools.RiskOpenWorld,
			ConcurrencySafe:  readOnly,
		},
		Call: func(context.Context, tools.Scope, tools.CallRequest) (tools.ToolResult, error) {
			return tools.ToolResult{
				Content: []tools.ToolContent{{Type: "text", Text: "ok"}},
				Preview: "ok",
			}, nil
		},
	}
}

func hostedViewByID(views []tools.ToolView, id tools.ToolID) *tools.ToolView {
	for i := range views {
		if views[i].Descriptor.ID == id {
			return &views[i]
		}
	}
	return nil
}

type hostedApprovalBridge struct {
	mu      sync.Mutex
	records []hostedApprovalRecord
}

type hostedApprovalRecord struct {
	scope tools.Scope
	call  *tools.CallRequest
	view  *tools.ToolView
}

var _ tools.ApprovalBridge = (*hostedApprovalBridge)(nil)

func (b *hostedApprovalBridge) RequestToolApproval(
	_ context.Context,
	scope tools.Scope,
	call *tools.CallRequest,
	view *tools.ToolView,
) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	record := hostedApprovalRecord{scope: scope}
	if call != nil {
		record.call = new(*call)
	}
	if view != nil {
		record.view = new(*view)
	}
	b.records = append(b.records, record)
	return nil
}

func (b *hostedApprovalBridge) last(t *testing.T) (tools.Scope, tools.CallRequest, *tools.ToolView) {
	t.Helper()

	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.records) == 0 {
		t.Fatal("approval bridge was not called")
	}
	record := b.records[len(b.records)-1]
	if record.call == nil {
		t.Fatal("last approval bridge call did not include a tool call")
	}
	return record.scope, *record.call, record.view
}

type hostedRegistryStub struct {
	mu             sync.Mutex
	views          []tools.ToolView
	bootstrapViews []tools.ToolView
	bootstrapSet   bool
	scopes         []tools.Scope
	calls          []tools.CallRequest
	result         tools.ToolResult
	err            error
	directCalls    int
	bootstrapCalls int
	listCalls      int
	listStarted    chan<- struct{}
	releaseList    <-chan struct{}
	// onListed runs after List captured its views, simulating an invalidation during a build.
	onListed func()
}

type hostedRedactionRegistry struct{ *hostedRegistryStub }

func (hostedRedactionRegistry) ProjectionRedactionRevision() [sha256.Size]byte {
	return redact.SecretFingerprint()
}

var _ tools.Registry = (*hostedRegistryStub)(nil)

func (r *hostedRegistryStub) List(ctx context.Context, scope tools.Scope) ([]tools.ToolView, error) {
	r.mu.Lock()
	r.listCalls++
	r.scopes = append(r.scopes, scope)
	listStarted := r.listStarted
	releaseList := r.releaseList
	if r.err != nil {
		r.mu.Unlock()
		return nil, r.err
	}
	out := make([]tools.ToolView, len(r.views))
	copy(out, r.views)
	onListed := r.onListed
	r.mu.Unlock()
	if onListed != nil {
		onListed()
	}
	if listStarted != nil {
		select {
		case listStarted <- struct{}{}:
		default:
		}
	}
	if releaseList != nil {
		select {
		case <-releaseList:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return out, nil
}

func (r *hostedRegistryStub) listCallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listCalls
}

func (r *hostedRegistryStub) replaceViews(views []tools.ToolView) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.views = cloneToolViews(views)
}

func (r *hostedRegistryStub) BootstrapSessionProjection(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.ToolView, error) {
	if !r.bootstrapSet {
		return r.List(ctx, scope)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scopes = append(r.scopes, scope)
	if r.err != nil {
		return nil, r.err
	}
	return append([]tools.ToolView(nil), r.bootstrapViews...), nil
}

func (r *hostedRegistryStub) Search(
	ctx context.Context,
	scope tools.Scope,
	_ tools.SearchQuery,
) ([]tools.ToolView, error) {
	return r.List(ctx, scope)
}

func (r *hostedRegistryStub) Get(ctx context.Context, scope tools.Scope, id tools.ToolID) (tools.ToolView, error) {
	views, err := r.List(ctx, scope)
	if err != nil {
		return tools.ToolView{}, err
	}
	for i := range views {
		if views[i].Descriptor.ID == id {
			return views[i], nil
		}
	}
	return tools.ToolView{}, tools.ErrToolNotFound
}

func (r *hostedRegistryStub) Call(
	_ context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.directCalls++
	return r.callLocked(scope, req)
}

func (r *hostedRegistryStub) BootstrapSessionCall(
	_ context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bootstrapCalls++
	return r.callLocked(scope, req)
}

func (r *hostedRegistryStub) callLocked(
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	r.scopes = append(r.scopes, scope)
	r.calls = append(r.calls, req)
	if r.err != nil {
		return tools.ToolResult{}, r.err
	}
	if len(r.result.Content) > 0 || len(r.result.Structured) > 0 || r.result.Preview != "" {
		return r.result, nil
	}
	return tools.ToolResult{Content: []tools.ToolContent{{Type: "text", Text: "ok"}}}, nil
}

func (r *hostedRegistryStub) callCounts() (direct int, bootstrap int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.directCalls, r.bootstrapCalls
}

func (r *hostedRegistryStub) lastCall(t *testing.T) (tools.Scope, tools.CallRequest) {
	t.Helper()

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.calls) == 0 {
		t.Fatal("registry Call was not invoked")
	}
	return r.scopes[len(r.scopes)-1], r.calls[len(r.calls)-1]
}

// hostedListingShareFixture binds two policy classes in one workspace and one peer in another,
// over a counting provider whose descriptions report the current upstream revision.
type hostedListingShareFixture struct {
	service                 *HostedService
	provider                *hostedCountingProvider
	epoch                   *ProjectionEpoch
	revision                atomic.Int64
	clock                   atomic.Int64
	peer                    PeerInfo
	full, restricted, other string
	bound                   int64
}

func newHostedListingShareFixture(t *testing.T) *hostedListingShareFixture {
	t.Helper()
	executable := hostedTestExecutable(t, "compozy")
	native, err := tools.NewNativeProvider(tools.BuiltinSource(),
		hostedRuntimeNativeTool("compozy__alpha", tools.RiskRead, true),
		hostedRuntimeNativeTool("compozy__beta", tools.RiskRead, true))
	if err != nil {
		t.Fatal(err)
	}
	f := &hostedListingShareFixture{epoch: NewProjectionEpoch(), peer: hostedTestPeer(executable)}
	f.provider = &hostedCountingProvider{
		Provider: native,
		decorate: func(views []tools.Descriptor, _ tools.Scope) {
			views[0].Description = fmt.Sprint("revision ", f.revision.Load())
		},
	}
	resolver := hostedPolicyResolver(func(_ context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
		inputs := tools.DefaultPolicyInputs()
		if scope.SessionID == "sess-restricted" {
			inputs.Session = tools.SessionToolPolicy{Enforced: true, Tools: []tools.ToolID{"compozy__alpha"}}
		}
		return inputs, nil
	})
	registry, err := tools.NewRegistry(tools.WithProviders(f.provider),
		tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}))
	if err != nil {
		t.Fatal(err)
	}
	f.service = newHostedTestServiceWithProjectionGeneration(t, executable, registry, nil)
	f.service.projectionEpoch = f.epoch.Current
	f.service.now = func() time.Time { return time.Unix(0, f.clock.Load()) }
	f.full = f.bind(t, "sess-full", "ws-shared")
	f.restricted = f.bind(t, "sess-restricted", "ws-shared")
	f.other = f.bind(t, "sess-other", "ws-other")
	f.bound = f.provider.calls.Load()
	return f
}

func (f *hostedListingShareFixture) bind(t *testing.T, sessionID string, workspaceID string) string {
	t.Helper()
	launch, err := f.service.Launch(t.Context(), HostedLaunchRequest{SessionID: sessionID, WorkspaceID: workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.ArmLaunch(t.Context(), sessionID); err != nil {
		t.Fatal(err)
	}
	bind, err := f.service.Bind(t.Context(),
		HostedBindRequest{SessionID: sessionID, Nonce: hostedLaunchNonce(t, launch.Args)}, f.peer)
	if err != nil {
		t.Fatal(err)
	}
	return bind.BindID
}

// wake reads one stream projection and checks the peer's policy filtering and listed revision.
func (f *hostedListingShareFixture) wake(t *testing.T, bindID string, description string) {
	t.Helper()
	want := []string{"compozy__alpha", "compozy__beta"}
	if bindID == f.restricted {
		want = want[:1]
	}
	response, err := f.service.StreamProjection(t.Context(), bindID, f.peer, "")
	if err != nil || !slices.Equal(hostedToolIDs(response.Tools), want) ||
		response.Tools[0].Descriptor.Description != description {
		t.Fatalf("projection = %#v, error = %v, want %v with %q", response, err, want, description)
	}
}

func (f *hostedListingShareFixture) advance(d time.Duration) { f.clock.Add(int64(d)) }

// listings counts provider listings made by stream wakes, excluding bind-time bootstrap.
func (f *hostedListingShareFixture) listings() int64 { return f.provider.calls.Load() - f.bound }

type hostedCountingProvider struct {
	tools.Provider
	calls      atomic.Int64
	beforeList func(context.Context) error
	decorate   func([]tools.Descriptor, tools.Scope)
}

func (p *hostedCountingProvider) List(ctx context.Context, scope tools.Scope) ([]tools.Descriptor, error) {
	p.calls.Add(1)
	if p.beforeList != nil {
		if err := p.beforeList(ctx); err != nil {
			return nil, err
		}
	}
	views, err := p.Provider.List(ctx, scope)
	if err == nil && p.decorate != nil {
		p.decorate(views, scope)
	}
	return views, err
}

func (p *hostedCountingProvider) ProjectionScope(scope tools.Scope) tools.Scope {
	return tools.Scope{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
}

type hostedObservationPolicyResolver struct {
	resolve                hostedPolicyResolver
	identity               func(tools.Scope) any
	observationUnavailable bool
	observe                func() error
}

func (r hostedObservationPolicyResolver) Resolve(ctx context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
	return r.resolve(ctx, scope)
}

func (r hostedObservationPolicyResolver) ProjectionPolicyIdentity(_ context.Context, scope tools.Scope) (any, error) {
	if r.observationUnavailable {
		return nil, tools.ErrProjectionObservationUnavailable
	}
	if r.observe != nil {
		if err := r.observe(); err != nil {
			return nil, err
		}
	}
	if r.identity == nil {
		return nil, nil
	}
	return r.identity(scope), nil
}

// hostedObservationFixture serves one native tool and controls the policy observation of each stream.
type hostedObservationFixture struct {
	service      *HostedService
	registry     *tools.RuntimeRegistry
	epoch        *ProjectionEpoch
	peer         PeerInfo
	now          time.Time
	block        func()
	failure      error
	observations atomic.Int32
	resolves     atomic.Int32
}

func newHostedObservationFixture(t *testing.T) *hostedObservationFixture {
	t.Helper()
	executable := hostedTestExecutable(t, "compozy")
	fixture := &hostedObservationFixture{
		epoch: NewProjectionEpoch(), peer: hostedTestPeer(executable), now: time.Now(),
	}
	fixture.registry = fixture.newRegistry(t)
	fixture.service = newHostedTestServiceWithProjectionGeneration(t, executable, fixture.registry, nil)
	fixture.service.registry = func() tools.Registry { return fixture.registry }
	fixture.service.now = func() time.Time { return fixture.now }
	fixture.service.projectionEpoch = fixture.epoch.Current
	return fixture
}

func (f *hostedObservationFixture) newRegistry(t *testing.T) *tools.RuntimeRegistry {
	t.Helper()
	provider, err := tools.NewNativeProvider(
		tools.BuiltinSource(), hostedRuntimeNativeTool("compozy__observed_tool", tools.RiskRead, true),
	)
	if err != nil {
		t.Fatal(err)
	}
	resolver := hostedObservationPolicyResolver{
		resolve: func(context.Context, tools.Scope) (tools.PolicyInputs, error) {
			f.resolves.Add(1)
			return tools.DefaultPolicyInputs(), nil
		},
		observe: func() error {
			f.observations.Add(1)
			if f.block != nil {
				f.block()
			}
			if f.failure != nil {
				return fmt.Errorf("read policy: %w", f.failure)
			}
			return nil
		},
	}
	registry, err := tools.NewRegistry(
		tools.WithProviders(provider), tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

type hostedPolicyResolver func(context.Context, tools.Scope) (tools.PolicyInputs, error)

func (r hostedPolicyResolver) Resolve(ctx context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
	return r(ctx, scope)
}

type hostedDeferredProvider struct{ *tools.NativeProvider }

func (hostedDeferredProvider) DeferInitialDiscovery() bool { return true }

// Invariant: external tool identity and schemas determine the digest; order, health and native tools do not.
// Owner: advertised catalog; canonical suite: hosted catalog tests (UT-026/UT-027/UT-028).
func TestHostedAdvertisedCatalogDigest(t *testing.T) {
	t.Parallel()
	t.Run("Should publish the same digest for a server alone and beside other sources", func(t *testing.T) {
		t.Parallel()
		first := hostedToolView("mcp__catalog__first")
		first.Descriptor.Source = tools.SourceRef{Kind: tools.SourceMCP, Owner: "owner", RawServerName: "catalog"}
		second := first
		second.Descriptor.ID = "mcp__catalog__second"
		extension := hostedToolView("ext__notes__ping")
		extension.Descriptor.Source = tools.SourceRef{Kind: tools.SourceExtension, Owner: "notes"}
		pair := []tools.ToolView{first, second}
		single := tools.NewAdvertisedCatalog(pair)
		mixed := tools.NewAdvertisedCatalog(
			[]tools.ToolView{second, extension, first, hostedToolView("compozy__tool_list")},
		)
		want := tools.AdvertisedCatalogDigest(pair)
		if single.Digest != want || single.ServerDigests["catalog"] != want || mixed.ServerDigests["catalog"] != want {
			t.Fatal("the server digest does not match its advertised tools")
		}
		if len(mixed.Servers) != 2 || mixed.Servers["catalog"] != 2 || mixed.Servers["notes"] != 1 ||
			mixed.ServerDigests["notes"] != tools.AdvertisedCatalogDigest([]tools.ToolView{extension}) {
			t.Fatalf("unexpected server counts or digests: %+v", mixed)
		}
	})
	t.Run("Should name the native tools that differ between two catalogs", func(t *testing.T) {
		t.Parallel()
		kept, edited := hostedToolView("compozy__kept"), hostedToolView("compozy__edited")
		before := tools.NewAdvertisedCatalog([]tools.ToolView{kept, edited, hostedToolView("compozy__old")})
		edited.Descriptor.InputSchemaDigest = "edited"
		after := tools.NewAdvertisedCatalog([]tools.ToolView{hostedToolView("compozy__new"), edited, kept})
		added, removed, changed := tools.NativeToolChanges(before.NativeTools, after.NativeTools)
		if !slices.Equal(added, []string{"compozy__new"}) || !slices.Equal(removed, []string{"compozy__old"}) ||
			!slices.Equal(changed, []string{"compozy__edited"}) {
			t.Fatalf("added = %v, removed = %v, changed = %v", added, removed, changed)
		}
	})
	t.Run("Should normalize fifty sources and include extension schemas", func(t *testing.T) {
		t.Parallel()
		views := make([]tools.ToolView, 0, 51)
		for i := range 50 {
			view := hostedToolView(tools.ToolID(fmt.Sprintf("mcp__server%d__echo", i)))
			view.Descriptor.Source = tools.SourceRef{
				Kind:          tools.SourceMCP,
				Owner:         fmt.Sprintf("server%d", i),
				RawServerName: fmt.Sprintf("server%d", i),
				RawToolName:   "echo",
			}
			views = append(views, view)
		}
		bound := hostedExternalToolDigest(views)
		views[0].Descriptor.Source.ResourceVersion = "rediscovered-revision"
		views[0].Availability = tools.Unavailable(tools.ReasonBackendUnhealthy)
		if hostedExternalToolDigest(views) != bound {
			t.Fatal("discovery revision or health changed the advertised views")
		}
		slices.Reverse(views)
		if hostedExternalToolDigest(views) != bound {
			t.Fatal("source ordering changed digest")
		}
		views = append(views, hostedToolView("compozy__tool_list"))
		if hostedExternalToolDigest(views) != bound {
			t.Fatal("native tool changed digest")
		}
		dynamic := hostedToolView("dynamic__ignored")
		dynamic.Descriptor.Source = tools.SourceRef{Kind: tools.SourceDynamic, Owner: "runtime"}
		views = append(views, dynamic)
		if hostedExternalToolDigest(views) != bound {
			t.Fatal("dynamic tool changed digest")
		}
		ext := hostedToolView("ext__notes__ping")
		ext.Descriptor.Source = tools.SourceRef{Kind: tools.SourceExtension, Owner: "notes"}
		views = append(views, ext)
		withExtension := hostedExternalToolDigest(views)
		if withExtension == bound {
			t.Fatal("extension omitted from digest")
		}
		views[len(views)-1].Descriptor.InputSchemaDigest = "changed-schema"
		if hostedExternalToolDigest(views) == withExtension {
			t.Fatal("schema omitted from digest")
		}
		views = views[:len(views)-1]
		if hostedExternalToolDigest(views) != bound {
			t.Fatal("enable then disable did not restore bound catalog")
		}
	})
}
