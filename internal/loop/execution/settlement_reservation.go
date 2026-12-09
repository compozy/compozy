package execution

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

// SettlementAdmission holds the verified inputs for reserving an in-flight settlement
// across SQLite persistence retries.
type SettlementAdmission struct {
	fence     Fence
	at        time.Time
	principal actor.Identity
}

func (a SettlementAdmission) Key() Key     { return a.fence.Key }
func (a SettlementAdmission) Fence() Fence { return a.fence }
func (a SettlementAdmission) At() time.Time {
	return a.at
}

// Validate enforces fence, expiry, and settlement actor invariants against the loaded lease.
func (a SettlementAdmission) Validate(current Lease) error {
	if err := current.requireFence(a.fence, a.at); err != nil {
		return err
	}
	return current.requireSettlementActor(a.principal)
}

func (current Lease) requireSettlementActor(principal actor.Identity) error {
	if current.Kind == KindCoordinator && current.ClaimedBy.Kind.Normalize() != actor.KindDaemon {
		return ErrPermissionDenied
	}
	if current.Kind.Valid() &&
		current.ClaimedBy.Kind.Normalize() == actor.KindDaemon &&
		(current.ClaimedBy.Kind.Normalize() != principal.Kind.Normalize() ||
			strings.TrimSpace(current.ClaimedBy.Ref) != strings.TrimSpace(principal.Ref)) {
		return ErrPermissionDenied
	}
	return nil
}

// ReserveSettlement retains an executed result while persistence retries use the same admission time.
func (s *Service) ReserveSettlement(
	ctx context.Context,
	fence Fence,
	at time.Time,
	principal actor.Context,
) (func(), error) {
	fence, err := fence.Normalize()
	if err != nil {
		return nil, err
	}
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	if at.IsZero() {
		at = s.now().UTC()
	}
	return s.store.ReserveExecutionSettlement(ctx, SettlementAdmission{
		fence:     fence,
		at:        at.UTC(),
		principal: principal.Actor,
	})
}

func requireSettlementAuthority(principal actor.Context) error {
	if err := principal.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if !principal.Authority.Write || principal.Actor.Kind.Normalize() != actor.KindDaemon {
		return ErrPermissionDenied
	}
	return nil
}

// SettlementTracker coordinates the shared in-process settlement reservation map and
// serializes expired-lease recovery decisions and commits against reservation admission.
type SettlementTracker struct {
	recoveryMu      sync.RWMutex
	mu              sync.Mutex
	reserved        map[string]string
	recoveryVersion atomic.Uint64
}

// Reserve registers one validated lease in the tracker while holding a shared recovery lock so
// expired-lease recovery cannot snapshot reservations or commit a requeue concurrently with
// lease inspection and registration.
func (t *SettlementTracker) Reserve(
	ctx context.Context,
	admission SettlementAdmission,
	readLease func(context.Context, Key) (Lease, error),
) (func(), error) {
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		release, retry, err := t.reserveOnce(ctx, admission, readLease)
		if err != nil {
			return nil, err
		}
		if retry {
			continue
		}
		return release, nil
	}
}

func (t *SettlementTracker) reserveOnce(
	ctx context.Context,
	admission SettlementAdmission,
	readLease func(context.Context, Key) (Lease, error),
) (func(), bool, error) {
	t.recoveryMu.RLock()
	defer t.recoveryMu.RUnlock()

	version := t.recoveryVersion.Load()
	current, err := readLease(ctx, admission.Key())
	if err != nil {
		return nil, false, err
	}
	t.mu.Lock()
	if version != t.recoveryVersion.Load() {
		t.mu.Unlock()
		return nil, true, nil
	}
	if err := admission.Validate(current); err != nil {
		t.mu.Unlock()
		return nil, false, err
	}
	if _, exists := t.reserved[current.ExecutionID]; exists {
		t.mu.Unlock()
		return nil, false, ErrSettlementInProgress
	}
	if t.reserved == nil {
		t.reserved = make(map[string]string)
	}
	t.reserved[current.ExecutionID] = current.ClaimTokenHash
	t.mu.Unlock()
	return sync.OnceFunc(func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.reserved, current.ExecutionID)
	}), false, nil
}

// WithRecoveryLock serializes expired-lease recovery decisions and persistence commits against
// concurrent Reserve admissions. Inside run, SnapshotReserved reflects every reservation
// admitted before recovery started; when run returns nil, the recovery version advances before
// releasing the lock.
func (t *SettlementTracker) WithRecoveryLock(run func(reserved map[string]string) error) error {
	if run == nil {
		return nil
	}
	t.recoveryMu.Lock()
	defer t.recoveryMu.Unlock()
	reserved := t.SnapshotReserved()
	if err := run(reserved); err != nil {
		return err
	}
	t.AdvanceRecoveryVersion()
	return nil
}

// HasActive reports whether executionID is currently reserved for pending settlement under claimHash.
func (t *SettlementTracker) HasActive(executionID string, claimHash string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	stored, ok := t.reserved[strings.TrimSpace(executionID)]
	if !ok {
		return false
	}
	return claimHash == "" || stored == claimHash
}

// SnapshotReserved returns a copy of currently reserved execution IDs -> claim token hashes.
func (t *SettlementTracker) SnapshotReserved() map[string]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.reserved) == 0 {
		return nil
	}
	out := make(map[string]string, len(t.reserved))
	for k, v := range t.reserved {
		out[k] = v
	}
	return out
}

// AdvanceRecoveryVersion bumps the handshake counter after expired-lease recovery commits.
func (t *SettlementTracker) AdvanceRecoveryVersion() {
	t.recoveryVersion.Add(1)
}
