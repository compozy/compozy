// Package admission owns the daemon-wide new-work admission boundary.
package admission

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

// State is the closed set of daemon admission states.
type State string

const (
	StateActive   State = "active"
	StateDraining State = "draining"
)

// DrainingCode identifies temporary shutdown and operator drain refusals on public surfaces.
const DrainingCode = "daemon_draining"

// ErrDraining reports that the daemon is temporarily refusing new work.
var ErrDraining = errors.New("daemon is draining; new work admission is closed")

// StartingCode identifies temporary boot admission refusals on public surfaces.
const StartingCode = "daemon_starting"

// ErrStarting reports that recovery has not yet published daemon readiness.
var ErrStarting = errors.New("daemon starting, retry when ready")

// Checker is the read-only admission surface injected into work owners.
type Checker interface {
	Check(context.Context) error
}

// Gate is a concurrency-safe, in-memory daemon admission gate.
type Gate struct {
	mu       sync.Mutex
	draining atomic.Pointer[Lease]
	booting  atomic.Bool
	inFlight atomic.Int64
	load     atomic.Pointer[LoadMonitor]
	signIn   atomic.Pointer[func() error]
}

type bootOwnerKey struct{}

// BeginBoot permits only composition-root recovery until FinishBoot publishes readiness.
// The capability is an in-process context value and cannot be supplied by clients.
func (g *Gate) BeginBoot(ctx context.Context) context.Context {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.replaceLease(nil)
	g.booting.Store(true)
	return context.WithValue(ctx, bootOwnerKey{}, g)
}

var _ Checker = (*Gate)(nil)

// Drain closes the gate and makes it independent of any update in progress.
func (g *Gate) Drain() bool {
	lease, err := g.Acquire("")
	return err == nil && lease.closed
}

var (
	ErrCommitted = errors.New("admission: the restart has committed")
	ErrLeaseLost = errors.New("admission: the drain lease changed")
	ErrInFlight  = errors.New("admission: work admission is in progress")
)

// A lease uses pointer identity so an old owner cannot release a later drain.
type Lease struct {
	gate      *Gate
	owner     string
	closed    bool
	committed bool
	settled   chan struct{}
}

// All changes of owner wake waiters under the same lock as Commit.
func (g *Gate) replaceLease(next *Lease) {
	if current := g.draining.Swap(next); current != nil {
		current.notifyWaiters()
	}
}

func (l *Lease) notifyWaiters() {
	if l.settled != nil {
		close(l.settled)
		l.settled = nil
	}
}

// Wait lets admissions that started before the drain finish before preflight.
// Commit still checks the count again after preflight.
func (l *Lease) Wait(ctx context.Context) error {
	g := l.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.draining.Load() == l {
		if !g.HasInFlight() {
			return ctx.Err()
		}
		if l.settled == nil {
			l.settled = make(chan struct{})
		}
		settled := l.settled
		g.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-settled:
		}
		g.mu.Lock()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return ErrLeaseLost
}

func (g *Gate) Acquire(owner string) (*Lease, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	current := g.draining.Load()
	if current != nil {
		if current.committed {
			return nil, ErrCommitted
		}
		if owner != "" {
			return nil, ErrDraining
		}
	}
	lease := &Lease{gate: g, owner: owner, closed: current == nil}
	g.replaceLease(lease)
	return lease, nil
}

// Commit serializes the last idle read with cancellation and changes of owner.
func (l *Lease) Commit(check func() error) error {
	g := l.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining.Load() != l {
		return ErrLeaseLost
	}
	if l.committed {
		return ErrCommitted
	}
	if g.HasInFlight() {
		return ErrInFlight
	}
	if err := check(); err != nil {
		return err
	}
	l.committed = true
	return nil
}

func (l *Lease) Release() bool {
	g := l.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining.Load() != l {
		return false
	}
	g.replaceLease(nil)
	return true
}

// DrainGeneration identifies one closed admission interval.
type DrainGeneration struct{ marker *Lease }

// DrainGeneration returns the current admission closure identity.
func (g *Gate) DrainGeneration() DrainGeneration {
	return DrainGeneration{marker: g.draining.Load()}
}

// Track counts work from before its admission check through its durable or runtime handoff.
func Track(checker Checker) func() {
	if gate, ok := checker.(*Gate); ok && gate != nil {
		gate.mu.Lock()
		gate.inFlight.Add(1)
		gate.mu.Unlock()
		return func() {
			if gate.inFlight.Add(-1) == 0 && gate.draining.Load() != nil {
				gate.mu.Lock()
				if lease := gate.draining.Load(); lease != nil {
					lease.notifyWaiters()
				}
				gate.mu.Unlock()
			}
		}
	}
	return func() {}
}

// HasInFlight reports whether work is still preparing or settling under this gate.
func (g *Gate) HasInFlight() bool {
	return g.inFlight.Load() != 0
}

// Undrain opens the gate and reports whether this call changed the state.
func (g *Gate) Undrain() bool {
	changed, err := g.UndrainFor("")
	return err == nil && changed
}

func (g *Gate) UndrainFor(owner string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	drain := g.draining.Load()
	if drain == nil || owner != "" && drain.owner != owner {
		return false, nil
	}
	if drain.committed {
		return false, ErrCommitted
	}
	g.replaceLease(nil)
	return true, nil
}

// FinishBoot publishes composition-root readiness independently of public drain control.
func (g *Gate) FinishBoot() {
	if g != nil {
		g.booting.Store(false)
	}
}

// LoadSnapshot reads the same host sample for background admission and delegated starts.
func (g *Gate) LoadSnapshot() LoadSnapshot {
	if g == nil {
		return LoadSnapshot{}
	}
	return g.load.Load().Snapshot()
}

// SetLoadMonitor attaches host-load-aware admission for background work; nil detaches it.
func (g *Gate) SetLoadMonitor(monitor *LoadMonitor) {
	if g == nil {
		return
	}
	g.load.Store(monitor)
}

func (g *Gate) SetSignInCheck(check func() error) {
	if check == nil {
		g.signIn.Store(nil)
		return
	}
	g.signIn.Store(&check)
}

func (g *Gate) CheckSignIn() error {
	if g != nil {
		if check := g.signIn.Load(); check != nil {
			return (*check)()
		}
	}
	return nil
}

// State returns the current admission state.
func (g *Gate) State() State {
	if g != nil && (g.draining.Load() != nil || g.booting.Load()) {
		return StateDraining
	}
	return StateActive
}

// Check admits active daemons and rejects new work while draining. Background
// work (see WithBackgroundWork) first waits, bounded, for host CPU pressure to clear.
func (g *Gate) Check(ctx context.Context) error {
	if ctx == nil {
		return errors.New("admission: context is required")
	}
	if err := g.checkState(ctx); err != nil {
		return err
	}
	if g == nil || !IsBackgroundWork(ctx) {
		return nil
	}
	monitor := g.load.Load()
	if monitor == nil {
		return nil
	}
	if err := monitor.Wait(ctx); err != nil {
		return err
	}
	return g.checkState(ctx)
}

func (g *Gate) checkState(ctx context.Context) error {
	if err := g.CheckRuntime(ctx); err != nil {
		return err
	}
	return g.CheckSignIn()
}

// CheckRuntime reports lifecycle admission for runtime management requests.
func (g *Gate) CheckRuntime(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g == nil {
		return nil
	}
	booting := g.booting.Load()
	if booting && ctx.Value(bootOwnerKey{}) == g {
		return nil
	}
	if g.draining.Load() != nil {
		return ErrDraining
	}
	if booting {
		return ErrStarting
	}
	return nil
}

// CheckRuntime admits already accepted work through the gate's lifecycle checks.
func CheckRuntime(ctx context.Context, checker Checker) error {
	if gate, ok := checker.(*Gate); ok {
		return gate.CheckRuntime(ctx)
	}
	if checker != nil {
		return checker.Check(ctx)
	}
	return ctx.Err()
}

// ChangeOwner serializes a durable answer with Commit. A stale answer leaves admission unchanged.
func (g *Gate) ChangeOwner(owner string, change func() error) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	current := g.draining.Load()
	owned := current != nil && owner != "" && current.owner == owner
	if owned && current.committed {
		return false, ErrCommitted
	}
	if err := change(); err != nil {
		return false, err
	}
	if owned {
		g.replaceLease(nil)
	}
	return owned, nil
}
