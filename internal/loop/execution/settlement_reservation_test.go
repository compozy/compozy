package execution

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/profile"
)

func testSettlementFixture(t *testing.T) (SettlementAdmission, Lease, string) {
	t.Helper()
	rawToken, err := actor.NewClaimToken()
	if err != nil {
		t.Fatalf("NewClaimToken() error = %v", err)
	}
	hash, err := actor.ClaimTokenHash(rawToken)
	if err != nil {
		t.Fatalf("ClaimTokenHash() error = %v", err)
	}
	now := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	key := Key{
		ReadScope:   profile.ScopeSingle("default"),
		WorkspaceID: "ws-1",
		RunID:       "loop-run-1",
		ExecutionID: "exec-1",
	}
	lease := Lease{
		Key:            key,
		Kind:           KindWorker,
		Status:         StatusRunning,
		CellEpoch:      1,
		ClaimedBy:      actor.Ref{Kind: actor.KindDaemon, Ref: "daemon-1"},
		ClaimTokenHash: hash,
		LeaseUntil:     now.Add(time.Minute),
	}
	admission := SettlementAdmission{
		fence: Fence{
			Key:        key,
			ClaimToken: rawToken,
			CellEpoch:  1,
		},
		at:        now,
		principal: actor.Identity{Kind: actor.KindDaemon, Ref: "daemon-1"},
	}
	return admission, lease, hash
}

func TestSettlementTrackerReserveBlocksRecoveryUntilRegistered(t *testing.T) {
	t.Parallel()

	var tracker SettlementTracker
	admission, lease, hash := testSettlementFixture(t)

	readEntered := make(chan struct{})
	allowReadFinish := make(chan struct{})
	reserveDone := make(chan struct {
		release func()
		err     error
	}, 1)

	go func() {
		release, err := tracker.Reserve(t.Context(), admission, func(_ context.Context, _ Key) (Lease, error) {
			close(readEntered)
			<-allowReadFinish
			return lease, nil
		})
		reserveDone <- struct {
			release func()
			err     error
		}{release: release, err: err}
	}()

	<-readEntered

	recoveryEntered := make(chan map[string]string, 1)
	recoveryErr := make(chan error, 1)
	go func() {
		recoveryErr <- tracker.WithRecoveryLock(func(reserved map[string]string) error {
			recoveryEntered <- reserved
			return nil
		})
	}()

	select {
	case <-recoveryEntered:
		t.Fatal("WithRecoveryLock entered before in-flight Reserve completed")
	case <-time.After(40 * time.Millisecond):
	}

	close(allowReadFinish)

	res := <-reserveDone
	if res.err != nil {
		t.Fatalf("Reserve() error = %v", res.err)
	}
	defer res.release()

	reserved := <-recoveryEntered
	if err := <-recoveryErr; err != nil {
		t.Fatalf("WithRecoveryLock() error = %v", err)
	}
	if reserved[lease.ExecutionID] != hash {
		t.Fatalf("recovery snapshot reserved[%q] = %q, want %q", lease.ExecutionID, reserved[lease.ExecutionID], hash)
	}
}

func TestSettlementTrackerRecoveryBlocksReserveUntilCommit(t *testing.T) {
	t.Parallel()

	var tracker SettlementTracker
	admission, lease, _ := testSettlementFixture(t)

	var (
		stateMu sync.Mutex
		current = lease
	)

	recoveryEntered := make(chan struct{})
	allowCommit := make(chan struct{})
	recoveryErr := make(chan error, 1)

	go func() {
		recoveryErr <- tracker.WithRecoveryLock(func(reserved map[string]string) error {
			if len(reserved) != 0 {
				t.Errorf("expected empty reserved snapshot, got %v", reserved)
			}
			close(recoveryEntered)
			<-allowCommit
			stateMu.Lock()
			current.Status = StatusQueued
			current.ClaimTokenHash = ""
			current.LeaseUntil = time.Time{}
			stateMu.Unlock()
			return nil
		})
	}()

	<-recoveryEntered

	readStarted := make(chan struct{}, 1)
	reserveErr := make(chan error, 1)
	go func() {
		_, err := tracker.Reserve(t.Context(), admission, func(_ context.Context, _ Key) (Lease, error) {
			readStarted <- struct{}{}
			stateMu.Lock()
			defer stateMu.Unlock()
			return current, nil
		})
		reserveErr <- err
	}()

	select {
	case <-readStarted:
		t.Fatal("Reserve read lease before WithRecoveryLock committed and released")
	case <-time.After(40 * time.Millisecond):
	}

	close(allowCommit)

	if err := <-recoveryErr; err != nil {
		t.Fatalf("WithRecoveryLock() error = %v", err)
	}
	err := <-reserveErr
	if !errors.Is(err, ErrInvalidClaimToken) {
		t.Fatalf("Reserve() after recovery error = %v, want ErrInvalidClaimToken", err)
	}
	if tracker.HasActive(lease.ExecutionID, "") {
		t.Fatal("recovered execution must not remain reserved in tracker")
	}
}

func TestSettlementTrackerReleaseDoesNotDeadlockDuringRecovery(t *testing.T) {
	t.Parallel()

	var tracker SettlementTracker
	admission, lease, hash := testSettlementFixture(t)

	release, err := tracker.Reserve(t.Context(), admission, func(_ context.Context, _ Key) (Lease, error) {
		return lease, nil
	})
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}

	recoveryEntered := make(chan struct{})
	allowRecoveryFinish := make(chan struct{})
	recoveryErr := make(chan error, 1)

	go func() {
		recoveryErr <- tracker.WithRecoveryLock(func(reserved map[string]string) error {
			if reserved[lease.ExecutionID] != hash {
				t.Errorf("reserved[%q] = %q, want %q", lease.ExecutionID, reserved[lease.ExecutionID], hash)
			}
			close(recoveryEntered)
			<-allowRecoveryFinish
			return nil
		})
	}()

	<-recoveryEntered

	released := make(chan struct{})
	go func() {
		release()
		close(released)
	}()

	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("release() deadlocked while WithRecoveryLock held exclusive lock")
	}

	close(allowRecoveryFinish)
	if err := <-recoveryErr; err != nil {
		t.Fatalf("WithRecoveryLock() error = %v", err)
	}
}
