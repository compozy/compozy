// Package admission owns the daemon-wide new-work admission boundary.
package admission

import (
	"context"
	"errors"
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
	draining atomic.Pointer[string]
	booting  atomic.Bool
	inFlight atomic.Int64
	load     atomic.Pointer[LoadMonitor]
	signIn   atomic.Pointer[func() error]
}

type bootOwnerKey struct{}

// BeginBoot permits only composition-root recovery until FinishBoot publishes readiness.
// The capability is an in-process context value and cannot be supplied by clients.
func (g *Gate) BeginBoot(ctx context.Context) context.Context {
	g.draining.Store(nil)
	g.booting.Store(true)
	return context.WithValue(ctx, bootOwnerKey{}, g)
}

var _ Checker = (*Gate)(nil)

// Drain closes the gate and makes it independent of any update in progress.
func (g *Gate) Drain() bool {
	return g.DrainFor("")
}

// DrainFor closes an open gate for owner. An empty owner claims the drain for the operator.
func (g *Gate) DrainFor(owner string) bool {
	if g == nil {
		return false
	}
	if owner == "" {
		return g.draining.Swap(new("")) == nil
	}
	return g.draining.CompareAndSwap(nil, new(owner))
}

// DrainGeneration identifies one closed admission interval.
type DrainGeneration struct{ marker *string }

// DrainGeneration returns the current admission closure identity.
func (g *Gate) DrainGeneration() DrainGeneration {
	return DrainGeneration{marker: g.draining.Load()}
}

// Track counts work from before its admission check through its durable or runtime handoff.
func Track(checker Checker) func() {
	if gate, ok := checker.(*Gate); ok && gate != nil {
		gate.inFlight.Add(1)
		return func() { gate.inFlight.Add(-1) }
	}
	return func() {}
}

// HasInFlight reports whether work is still preparing or settling under this gate.
func (g *Gate) HasInFlight() bool {
	return g.inFlight.Load() != 0
}

// Undrain opens the gate and reports whether this call changed the state.
func (g *Gate) Undrain() bool {
	return g.UndrainFor("")
}

// UndrainFor reopens the gate when owner still owns it. An empty owner forces it open.
func (g *Gate) UndrainFor(owner string) bool {
	if g == nil {
		return false
	}
	if owner == "" {
		return g.draining.Swap(nil) != nil
	}
	drain := g.draining.Load()
	return drain != nil && *drain == owner && g.draining.CompareAndSwap(drain, nil)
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
