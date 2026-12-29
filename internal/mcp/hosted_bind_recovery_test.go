package mcp

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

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

func TestHostedToolsLossReportRetry(t *testing.T) {
	t.Parallel()
	t.Run("Should retry the same report after the writer becomes available", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, _ := newHostedHandoffFixture(t)
			var prepared int
			var attempts []time.Time
			service.toolsLost = func(context.Context, string) (func(context.Context) error, error) {
				prepared++
				return func(ctx context.Context) error {
					attempts = append(attempts, time.Now())
					if len(attempts) == 1 {
						<-ctx.Done()
						return ctx.Err()
					}
					return nil
				}, nil
			}
			old := bindHostedHandoff(t, service, request, first)
			serveHostedHandoff(t, service, old, first, "old-catalog")
			if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
				t.Fatal(err)
			}
			time.Sleep(4*service.toolsLossGrace + service.toolsReportTimeout)
			synctest.Wait()
			if len(attempts) != 2 || prepared != 1 {
				t.Fatalf(
					"prepared %d reports and made %d attempts, want one report and two attempts",
					prepared,
					len(attempts),
				)
			}
			if got, want := attempts[1].Sub(
				attempts[0],
			), service.toolsReportTimeout+service.toolsLossGrace; got != want {
				t.Fatalf("retry interval = %v, want %v", got, want)
			}
		})
	})
	t.Run("Should start a fresh report only after a replacement expires", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, second := newHostedHandoffFixture(t)
			grace := service.toolsLossGrace
			service.bindNonceTTL = 5 * grace
			var prepared, attempts atomic.Int32
			notices := make(chan string, 2)
			service.toolsLost = func(_ context.Context, id string) (func(context.Context) error, error) {
				prepared.Add(1)
				return func(context.Context) error {
					if attempts.Add(1) == 1 {
						return errors.New("transcript writer unavailable")
					}
					notices <- id
					return nil
				}, nil
			}
			old := bindHostedHandoff(t, service, request, first)
			serveHostedHandoff(t, service, old, first, "old-catalog")
			if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * grace)
			synctest.Wait()
			if got := attempts.Load(); got != 1 {
				t.Fatalf("attempts before replacement = %d, want one", got)
			}

			bindHostedHandoff(t, service, request, second)
			time.Sleep(service.bindNonceTTL - time.Nanosecond)
			synctest.Wait()
			if got := attempts.Load(); got != 1 || len(notices) != 0 {
				t.Fatalf("attempts during replacement = %d, notices = %d, want one prior attempt and no notice",
					got, len(notices))
			}

			time.Sleep(2 * grace)
			synctest.Wait()
			gotPrepared, gotAttempts := prepared.Load(), attempts.Load()
			if gotPrepared != 2 || gotAttempts != 2 || len(notices) != 1 || <-notices != request.SessionID {
				t.Fatalf(
					"reports = %d, attempts = %d, want one fresh report and attempt after expiry",
					gotPrepared,
					gotAttempts,
				)
			}
		})
	})
}

func TestHostedBindTransitionDuringLossCommit(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the bind when a launch cancels while waiting to commit", func(t *testing.T) {
		t.Parallel()
		service, request, first, _ := newHostedHandoffFixture(t)
		bind := bindHostedHandoff(t, service, request, first)
		unblock := holdHostedLossCommit(t, service, request.SessionID)
		entered := observeHostedTransitionClock(service, time.Now)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := service.Launch(ctx, HostedLaunchRequest{SessionID: request.SessionID})
			result <- err
		}()
		<-entered
		cancel()
		unblock()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled launch = %v", err)
		}
		if _, err := service.Projection(t.Context(), bind.BindID, first); err != nil {
			t.Fatalf("original bind after canceled launch = %v", err)
		}
	})
	t.Run("Should keep a timely acknowledgement delayed by a loss commit", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, second := newHostedHandoffFixture(t)
			old := bindHostedHandoff(t, service, request, first)
			serveHostedHandoff(t, service, old, first, "old-catalog")
			if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
				t.Fatal(err)
			}

			unblock := holdHostedLossCommit(t, service, request.SessionID)
			defer unblock()
			bind := bindHostedHandoff(t, service, request, second)
			deadline := service.binds[bind.BindID].initialDeadline
			receipt := make(chan error, 1)
			go func() {
				_, err := service.StreamProjection(t.Context(), bind.BindID, second, bind.Digest)
				receipt <- err
			}()
			synctest.Wait()
			if _, ready := service.InitialToolDigest(request.SessionID); ready {
				t.Fatal("replacement confirmed before the loss commit completed")
			}
			time.Sleep(time.Until(deadline) + time.Nanosecond)

			waitCtx, cancelWait := context.WithCancel(t.Context())
			defer cancelWait()
			readiness := make(chan error, 1)
			go func() { readiness <- service.WaitForBind(waitCtx, request.SessionID) }()
			synctest.Wait()
			select {
			case err := <-readiness:
				t.Fatalf("readiness finished before the timely receipt settled: %v", err)
			default:
			}
			cancelWait()
			synctest.Wait()
			select {
			case err := <-readiness:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("readiness after cancellation = %v, want caller cancellation", err)
				}
			default:
				t.Fatal("the readiness caller kept waiting after cancellation")
			}

			unblock()
			synctest.Wait()
			select {
			case err := <-receipt:
				if err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatal("the receipt kept waiting after commit")
			}
			if got, ready := service.InitialToolDigest(request.SessionID); !ready || got != bind.Catalog.Digest {
				t.Fatalf("initial digest = %q, ready = %v, want %q", got, ready, bind.Catalog.Digest)
			}
		})
	})
	t.Run("Should time out when a receipt cancels before the loss commit completes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, _ := newHostedHandoffFixture(t)
			bind := bindHostedHandoff(t, service, request, first)
			unblock := holdHostedLossCommit(t, service, request.SessionID)
			defer unblock()
			deadline := service.binds[bind.BindID].initialDeadline
			receiptCtx, cancelReceipt := context.WithCancel(t.Context())
			defer cancelReceipt()
			go func() {
				if _, err := service.StreamProjection(receiptCtx, bind.BindID, first, bind.Digest); !errors.Is(
					err, context.Canceled,
				) {
					t.Errorf("canceled receipt = %v, want context cancellation", err)
				}
			}()
			synctest.Wait()
			time.Sleep(time.Until(deadline) + time.Millisecond)
			readiness := make(chan error, 1)
			go func() { readiness <- service.WaitForBind(t.Context(), request.SessionID) }()
			synctest.Wait()
			select {
			case err := <-readiness:
				t.Fatalf("readiness finished while the receipt was live: %v", err)
			default:
			}
			cancelReceipt()
			synctest.Wait()
			select {
			case err := <-readiness:
				if !errors.Is(err, ErrHostedBindTimeout) {
					t.Fatalf("readiness after receipt cancellation = %v, want bind timeout", err)
				}
			default:
				t.Fatal("the canceled receipt kept readiness pending")
			}
		})
	})
}

func TestHostedReleaseDuringLossCommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{"Should finish a canceled release after the commit", false},
		{"Should keep a new launch when deferred release resumes", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, request, first, _ := newHostedHandoffFixture(t)
				bind := bindHostedHandoff(t, service, request, first)
				old := service.launchRecord(request.SessionID)
				unblock := holdHostedLossCommit(t, service, request.SessionID)
				defer unblock()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				returned := make(chan struct{})
				go func() {
					defer close(returned)
					service.ReleaseSession(ctx, request.SessionID)
				}()
				synctest.Wait()
				select {
				case <-returned:
					t.Fatal("release returned before cancellation or commit")
				default:
				}
				if tc.replace {
					go func() {
						if _, err := service.Launch(
							t.Context(),
							HostedLaunchRequest{SessionID: request.SessionID},
						); err != nil {
							t.Errorf("replacement launch: %v", err)
						}
					}()
					synctest.Wait()
				}
				cancel()
				synctest.Wait()
				select {
				case <-returned:
				default:
					t.Fatal("the canceled cleanup caller kept waiting for the commit")
				}
				if service.launchRecord(request.SessionID) != old {
					t.Fatal("the release retired the launch during a commit")
				}
				unblock()
				synctest.Wait()
				if _, err := service.Projection(
					t.Context(),
					bind.BindID,
					first,
				); !errors.Is(
					err,
					ErrHostedBindNotFound,
				) {
					t.Fatalf("old proxy after release = %v, want no bind", err)
				}
				if got := service.launchRecord(request.SessionID); (got != nil) != tc.replace || got == old {
					t.Fatal("deferred release left the wrong launch")
				}
			})
		})
	}
}

func observeHostedTransitionClock(service *HostedService, now func() time.Time) <-chan struct{} {
	entered := make(chan struct{})
	signal := sync.OnceFunc(func() { close(entered) })
	service.now = func() time.Time {
		at := now()
		signal()
		return at
	}
	return entered
}

func holdHostedLossCommit(t *testing.T, service *HostedService, sessionID string) func() {
	t.Helper()
	service.mu.Lock()
	launch := service.launches[sessionID]
	_, cancel := service.beginToolsReportLocked(launch)
	report := launch.toolsReport
	service.mu.Unlock()
	t.Cleanup(cancel)
	finish, err := service.startToolsReportCommit(t.Context(), launch, report)
	if err != nil {
		t.Fatal(err)
	}
	unblock := sync.OnceFunc(finish)
	t.Cleanup(unblock)
	return unblock
}
