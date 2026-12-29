package mcp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// Invariant: an exited proxy cannot occupy a slot required by a verified replacement.
// Owner: hosted service bind handoff.
func TestHostedBindRecoveryAfterExit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		preferredDies bool
	}{
		{"Should free the confirmed preferred proxy slot before the watcher runs", true},
		{"Should free the overlapping proxy slot before the watcher runs", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			service, request, first, second := newHostedHandoffFixture(t)
			third := second
			third.PID++
			parent := service.proxyParent(t.Context(), first.PID)
			service.proxyParent = func(context.Context, int) hostedProxyParent { return parent }
			old := bindHostedHandoff(t, service, request, first)
			serveHostedHandoff(t, service, old, first, "old-catalog")
			fresh := bindHostedHandoff(t, service, request, second)
			serveHostedHandoff(t, service, fresh, second, "new-catalog")

			dead, survivor := first, second
			deadBind, survivorBind := old, fresh
			if tc.preferredDies {
				dead, survivor = second, first
				deadBind, survivorBind = fresh, old
			}
			service.peerAlive = func(pid int) bool { return pid != dead.PID }
			replacement := bindHostedHandoff(t, service, request, third)
			serveHostedHandoff(t, service, replacement, third, "replacement-catalog")
			callHostedHandoffTool(t, service, survivorBind, survivor)
			callHostedHandoffTool(t, service, replacement, third)
			if _, err := service.Projection(
				t.Context(),
				deadBind.BindID,
				dead,
			); !errors.Is(
				err,
				ErrHostedBindNotFound,
			) {
				t.Fatalf("projection of exited proxy = %v, want no bind", err)
			}
		})
	}
}

func TestHostedProjectionFailureReport(t *testing.T) {
	t.Parallel()
	t.Run("Should cancel the projection failure report when a new launch starts", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, _ := newHostedHandoffFixture(t)
			registry := service.currentRegistry().(*hostedRegistryStub)
			failure := errors.New("test projection failed")
			registry.err = failure
			reports := make(chan context.Context, 1)
			service.projectionFailed = func(ctx context.Context, _ string) {
				reports <- ctx
				<-ctx.Done()
			}
			result := bindHostedHandoffAsync(t, service, request, first)
			var report context.Context
			select {
			case report = <-reports:
			case early := <-result:
				t.Fatalf("bind ended before reporting its projection failure: %v", early.err)
			}
			if _, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: request.SessionID}); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(report.Err(), context.Canceled) {
				t.Fatalf("obsolete projection failure context = %v, want canceled", report.Err())
			}
			if err := (<-result).err; !errors.Is(err, failure) {
				t.Fatalf("bind = %v, want projection failure", err)
			}
		})
	})
}
