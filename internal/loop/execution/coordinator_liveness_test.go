package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

type coordinatorLivenessHarness struct {
	t         *testing.T
	store     *inMemoryStore
	clock     *testClock
	actor     actor.Context
	lease     time.Duration
	loopRunID string
	execID    string
	service   *Service
	claim     *Claim
	fence     Fence
	started   Lease
}

func newCoordinatorLivenessHarness(t *testing.T, suffix string) *coordinatorLivenessHarness {
	t.Helper()

	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	h := &coordinatorLivenessHarness{
		t:         t,
		store:     newInMemoryStore(),
		clock:     newTestClock(start),
		actor:     mustDaemonActor(t),
		lease:     90 * time.Millisecond,
		loopRunID: "loop-run-liveness-" + suffix,
		execID:    "exec-coordinator-liveness-" + suffix,
	}
	svc, err := NewService(
		WithStore(h.store),
		WithClock(h.clock.now),
		WithCoordinatorPollMax(5*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	h.service = svc
	res := Reservation{
		Key: Key{
			ReadScope:   actor.ReadScope{ProfileID: "profile-a"},
			WorkspaceID: "ws-1",
			RunID:       h.loopRunID,
			ExecutionID: h.execID,
		},
		Kind:           KindCoordinator,
		Attempt:        1,
		MaxAttempts:    DefaultMaxAttempts,
		Origin:         actor.Origin{Kind: actor.OriginKindDaemon, Ref: "loop"},
		IdempotencyKey: "coordinator:liveness:" + suffix,
		QueuedAt:       start,
	}
	if _, err := svc.Reserve(t.Context(), res, h.actor); err != nil {
		t.Fatalf("Reserve(coordinator) error = %v", err)
	}
	claim, err := svc.Claim(t.Context(), ClaimRequest{
		Key:           res.Key,
		LeaseDuration: h.lease,
		At:            start,
	}, h.actor)
	if err != nil {
		t.Fatalf("Claim(coordinator) error = %v", err)
	}
	fence := Fence{Key: res.Key, ClaimToken: claim.ClaimToken}
	started, err := svc.StartCoordinator(t.Context(), fence, h.actor)
	if err != nil {
		t.Fatalf("StartCoordinator() error = %v", err)
	}
	h.claim = claim
	h.fence = fence
	h.started = started
	return h
}

func TestCoordinatorLivenessShouldHoldTheClaimWhileEvaluating(t *testing.T) {
	t.Parallel()

	t.Run("Should renew the claim past its original lease and expose coordinator identity", func(t *testing.T) {
		t.Parallel()

		h := newCoordinatorLivenessHarness(t, "renew")
		var recoveredInFlight []ExpiredLeaseRecoveryResult
		var gotIdentity CoordinatorIdentity
		var hasIdentity bool
		err := h.service.RunWithCoordinatorLease(
			t.Context(),
			h.fence,
			h.started,
			h.actor,
			func(ctx context.Context) error {
				gotIdentity, hasIdentity = CoordinatorExecution(ctx)
				for range 6 {
					h.clock.advance(h.lease / 3)
					h.store.waitForProgressAt(t, h.clock.now())
				}
				var recErr error
				recoveredInFlight, recErr = h.service.RecoverExpired(ctx, ExpiredLeaseRecovery{
					Now:    h.clock.now(),
					Reason: "worker_crashed",
				}, h.actor)
				return recErr
			},
		)
		if err != nil {
			t.Fatalf("RunWithCoordinatorLease() error = %v", err)
		}
		if !hasIdentity || gotIdentity.ExecutionID != h.execID || gotIdentity.LoopRunID != h.loopRunID ||
			gotIdentity.EvaluationID == "" {
			t.Fatalf("CoordinatorExecution(ctx) = %#v, %t; want valid identity", gotIdentity, hasIdentity)
		}
		if len(recoveredInFlight) != 0 {
			t.Fatalf("expired lease recovery during evaluation = %#v, want none", recoveredInFlight)
		}
		if got := h.store.progressLoopRunIDs(); len(got) < 3 || got[0] != h.loopRunID {
			t.Fatalf("loop progress advances = %#v, want >= 3 for %q", got, h.loopRunID)
		}
	})

	t.Run("Should interrupt the evaluation when the Loop run is canceled", func(t *testing.T) {
		t.Parallel()

		h := newCoordinatorLivenessHarness(t, "interrupt")
		started := make(chan struct{})
		interrupted := make(chan [2]int, 1)
		go func() {
			<-started
			other := h.service.InterruptLoopCoordinatorRuns(h.loopRunID+"-other", "operator request")
			match := h.service.InterruptLoopCoordinatorRuns(h.loopRunID, "operator request")
			interrupted <- [2]int{other, match}
		}()

		err := h.service.RunWithCoordinatorLease(
			t.Context(),
			h.fence,
			h.started,
			h.actor,
			func(ctx context.Context) error {
				close(started)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
					t.Error("interrupted coordinator evaluation did not observe cancellation")
				}
				return nil
			},
		)
		if !errors.Is(err, ErrCoordinatorInterrupted) {
			t.Fatalf("RunWithCoordinatorLease(interrupted) error = %v, want ErrCoordinatorInterrupted", err)
		}
		if got, want := <-interrupted, [2]int{0, 1}; got != want {
			t.Fatalf("InterruptLoopCoordinatorRuns(other, matching) = %v, want %v", got, want)
		}
		if got := h.service.InterruptLoopCoordinatorRuns(h.loopRunID, "again"); got != 0 {
			t.Fatalf("InterruptLoopCoordinatorRuns(after return) = %d, want 0", got)
		}
	})

	t.Run("Should refuse to evaluate a Loop run canceled before registration", func(t *testing.T) {
		t.Parallel()

		h := newCoordinatorLivenessHarness(t, "canceled-before-register")
		h.store.setLoopRunLive(h.loopRunID, false)
		calls := 0
		err := h.service.RunWithCoordinatorLease(
			t.Context(),
			h.fence,
			h.started,
			h.actor,
			func(context.Context) error {
				calls++
				return nil
			},
		)
		if !errors.Is(err, ErrCoordinatorInterrupted) {
			t.Fatalf("RunWithCoordinatorLease(dead loop) error = %v, want ErrCoordinatorInterrupted", err)
		}
		if calls != 0 {
			t.Fatalf("evaluate calls = %d, want 0", calls)
		}
	})

	t.Run("Should cancel a superseded evaluation when its claim expires", func(t *testing.T) {
		t.Parallel()

		h := newCoordinatorLivenessHarness(t, "lost")
		err := h.service.RunWithCoordinatorLease(
			t.Context(),
			h.fence,
			h.started,
			h.actor,
			func(ctx context.Context) error {
				h.clock.advance(h.lease * 2)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
					t.Error("superseded coordinator evaluation was not interrupted")
				}
				return nil
			},
		)
		if !errors.Is(err, errCoordinatorLeaseLost) || !errors.Is(err, ErrLeaseExpired) {
			t.Fatalf("RunWithCoordinatorLease(lost) error = %v, want lost expired lease", err)
		}
	})
}

func TestCoordinatorHeartbeatStepShouldKeepRetriesInsideTheLease(t *testing.T) {
	t.Parallel()

	lease := DefaultLeaseDuration
	interval := coordinatorHeartbeatInterval(lease)
	tests := []struct {
		name      string
		err       error
		wantDelay time.Duration
		wantStop  bool
	}{
		{name: "Should wait one interval after healthy renewal", wantDelay: interval},
		{
			name:      "Should retry transient store error inside lease",
			err:       errors.New("store: database is locked"),
			wantDelay: coordinatorHeartbeatRetryInterval(interval),
		},
		{
			name:     "Should stop on invalid claim token",
			err:      fmt.Errorf("%w: mismatch", ErrInvalidClaimToken),
			wantStop: true,
		},
		{
			name:     "Should stop on expired lease",
			err:      fmt.Errorf("%w: expired", ErrLeaseExpired),
			wantStop: true,
		},
		{
			name:     "Should stop on invalid status transition",
			err:      fmt.Errorf("%w: not running", ErrInvalidStatusTransition),
			wantStop: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			delay, stop := coordinatorHeartbeatStep(interval, tt.err)
			if stop != tt.wantStop || delay != tt.wantDelay {
				t.Fatalf("coordinatorHeartbeatStep(%v) = (%s, %t), want (%s, %t)",
					tt.err, delay, stop, tt.wantDelay, tt.wantStop)
			}
		})
	}
	if elapsed := interval + 2*coordinatorHeartbeatRetryInterval(interval); elapsed >= lease {
		t.Fatalf("two retries finish after %s, want before %s lease expiry", elapsed, lease)
	}
}

func TestCoordinatorInFlightRegistryShouldKeepReplacementsReachable(t *testing.T) {
	t.Parallel()

	t.Run("Should retire only older superseded attempts", func(t *testing.T) {
		t.Parallel()

		svc := &Service{}
		oldLease := Lease{Key: Key{ExecutionID: "same-exec", RunID: "same-loop"}, ClaimTokenHash: "old-hash"}
		oldCtx, oldCancel := context.WithCancelCause(t.Context())
		defer oldCancel(nil)
		oldKey, unregisterOld := svc.registerInFlightCoordinator(oldLease, oldCancel)
		defer unregisterOld()

		newLease := oldLease
		newLease.ClaimTokenHash = "new-hash"
		newCtx, newCancel := context.WithCancelCause(t.Context())
		defer newCancel(nil)
		newKey, unregisterNew := svc.registerInFlightCoordinator(newLease, newCancel)
		defer unregisterNew()

		if err := svc.retireSupersededCoordinators(t.Context(), oldKey, oldLease); err != nil {
			t.Fatal(err)
		}
		if newCtx.Err() != nil {
			t.Fatal("late old evaluation interrupted its replacement")
		}
		joined := make(chan struct{})
		go func() {
			<-oldCtx.Done()
			unregisterOld()
			close(joined)
		}()
		if err := svc.retireSupersededCoordinators(t.Context(), newKey, newLease); err != nil {
			t.Fatal(err)
		}
		<-joined
		if !errors.Is(context.Cause(oldCtx), ErrInvalidClaimToken) || newCtx.Err() != nil {
			t.Fatalf("causes = old %v, new %v", context.Cause(oldCtx), context.Cause(newCtx))
		}
	})

	t.Run("Should keep replacement reachable after superseded unregisters", func(t *testing.T) {
		t.Parallel()

		svc := &Service{}
		lease := Lease{Key: Key{ExecutionID: "exec-reg", RunID: "loop-reg"}}
		var oldCause, newCause error
		_, unregisterOld := svc.registerInFlightCoordinator(lease, func(c error) { oldCause = c })
		_, unregisterNew := svc.registerInFlightCoordinator(lease, func(c error) { newCause = c })
		unregisterOld()
		if got := svc.InterruptLoopCoordinatorRuns(lease.RunID, "operator cancel"); got != 1 {
			t.Fatalf("InterruptLoopCoordinatorRuns = %d, want 1", got)
		}
		if !errors.Is(newCause, ErrCoordinatorInterrupted) || oldCause != nil {
			t.Fatalf("causes = old %v, new %v", oldCause, newCause)
		}
		unregisterNew()
	})
}

func TestCoordinatorFirstHeartbeatAndOutcome(t *testing.T) {
	t.Parallel()

	t.Run("Should discard clean run error when heartbeat recorded lease loss", func(t *testing.T) {
		t.Parallel()

		leaseErr := fmt.Errorf("%w: %w", errCoordinatorLeaseLost, ErrLeaseExpired)
		if err := coordinatorEvaluationOutcome(nil, nil, leaseErr); !errors.Is(err, errCoordinatorLeaseLost) {
			t.Fatalf("coordinatorEvaluationOutcome(heartbeat loss) = %v, want lease loss", err)
		}
		interrupted := fmt.Errorf("%w: canceled", ErrCoordinatorInterrupted)
		both := coordinatorEvaluationOutcome(nil, interrupted, leaseErr)
		if !errors.Is(both, ErrCoordinatorInterrupted) || !errors.Is(both, errCoordinatorLeaseLost) {
			t.Fatalf("coordinatorEvaluationOutcome(both) = %v, want both causes", both)
		}
	})

	t.Run("Should respect remaining lease on first heartbeat", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		interval := coordinatorHeartbeatInterval(DefaultLeaseDuration)
		if got := coordinatorFirstHeartbeatDelay(interval, now.Add(20*time.Second), now); got != 20*time.Second/3 {
			t.Fatalf("coordinatorFirstHeartbeatDelay(20s remaining) = %s, want %s", got, 20*time.Second/3)
		}
		if got := coordinatorFirstHeartbeatDelay(interval, now.Add(-time.Minute), now); got != time.Millisecond {
			t.Fatalf("coordinatorFirstHeartbeatDelay(expired) = %s, want 1ms", got)
		}
	})
}
