package mcp

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

// HostedProjectionFallbackRefresh bounds how long a projection stream waits without a change
// signal. Some native availability inputs (session and service state) carry no epoch, so streams
// still re-list at this slow cadence; epoch advances rebuild immediately.
const HostedProjectionFallbackRefresh = 3 * time.Second

// hostedUnversionedStreamRefresh bounds how often a stream rebuilds a projection that has no
// authoritative generation while the daemon epoch stays unchanged.
const hostedUnversionedStreamRefresh = HostedProjectionFallbackRefresh

const (
	// No agent reads the tool list between turns, and a run start wakes the stream at once.
	// The daemon authorizes each call, so a late list never permits a revoked tool.
	hostedIdleRefreshFactor = 10
	// An epoch advance wakes every stream together. Each observation leases several connections
	// of the shared read pool inside a short budget, so half the pool stays free for the leases.
	hostedConcurrentObservations = 4
	// The longest wait before a declined observation runs again, in refresh intervals.
	hostedObservationBackoffLimit = 10
	// The oldest verified snapshot that can replace a full build, in refresh intervals.
	hostedVerifiedSnapshotLimit = 20
)

// HostedProjectionChanges carries signals closed when a bound projection may have changed.
// A nil channel never fires.
type HostedProjectionChanges struct {
	Epoch    <-chan struct{}
	Released <-chan struct{}
	// RunStarted closes when the bound session starts a run.
	RunStarted <-chan struct{}
	// Refresh is the fallback re-read interval while no signal fires.
	Refresh time.Duration
}

// StreamRefreshInterval returns the fallback re-read interval of a stream with an active run.
func (s *HostedService) StreamRefreshInterval() time.Duration {
	if s == nil || s.streamRefresh <= 0 {
		return hostedUnversionedStreamRefresh
	}
	return s.streamRefresh
}

// ProjectionChanges captures the current change signals of one bind. Capture them before reading
// a projection so a change racing that read still wakes the stream.
func (s *HostedService) ProjectionChanges(bindID string) HostedProjectionChanges {
	changes := HostedProjectionChanges{Refresh: s.StreamRefreshInterval()}
	if s == nil {
		return changes
	}
	if s.projectionChanges != nil {
		changes.Epoch = s.projectionChanges()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	bind := s.binds[strings.TrimSpace(bindID)]
	if bind == nil {
		// The bind ended before this capture, so its own signal already fired.
		released := make(chan struct{})
		close(released)
		changes.Released = released
		return changes
	}
	changes.Released = bind.released.wait()
	changes.RunStarted = bind.runStarts.wait()
	if bind.runID == "" {
		changes.Refresh *= hostedIdleRefreshFactor
	}
	return changes
}

// observeProjection bounds concurrent observations. The wait for a slot is outside the time
// budget of the observation, which starts when the policy read begins.
func (s *HostedService) observeProjection(
	ctx context.Context, runtime *tools.RuntimeRegistry, scope tools.Scope,
) (tools.ProjectionObservation, error) {
	if s.observationSlots != nil {
		select {
		case s.observationSlots <- struct{}{}:
			defer func() { <-s.observationSlots }()
		case <-ctx.Done():
			return tools.ProjectionObservation{}, ctx.Err()
		}
	}
	return runtime.ObserveProjection(ctx, scope)
}

// verifiedProjection returns the last observed snapshot of a bind when a new read of every input
// matches the observation that the snapshot was built from. Any doubt declines, so the caller builds.
func (s *HostedService) verifiedProjection(
	ctx context.Context, registry tools.Registry, record *hostedBindRecord,
) (HostedProjectionResponse, bool) {
	runtime, ok := registry.(*tools.RuntimeRegistry)
	if !ok || s.projectionEpoch == nil {
		return HostedProjectionResponse{}, false
	}
	fence := s.projectionFence()
	entry := s.projectionCache.unversionedEntry(record.bindID)
	if entry.observation == nil || entry.fence != fence || entry.run != record.runIdentity() ||
		s.now().Before(entry.builtAt) {
		return HostedProjectionResponse{}, false
	}
	observationCtx, _ := runtime.HostedProjectionContext(runtime.FreshReadContext(ctx))
	observation, err := s.observeProjection(observationCtx, runtime, record.scope())
	if err != nil || observation != *entry.observation || s.projectionFence() != fence {
		return HostedProjectionResponse{}, false
	}
	return entry.response, true
}

// hostedObservationDeferral delays the next observation of a bind after transient failures.
type hostedObservationDeferral struct {
	failures int
	retryAt  time.Time
}

// hostedRunIdentity names the run that a kept snapshot served. The snapshot replaces no build of
// another run or generation.
type hostedRunIdentity struct {
	id         string
	generation int64
}

func (r *hostedBindRecord) runIdentity() hostedRunIdentity {
	return hostedRunIdentity{id: r.runID, generation: r.generation}
}

// transientObservationFailure reports a load failure, which says nothing about the inputs.
// Every other failure keeps an immediate rebuild.
func transientObservationFailure(ctx context.Context, err error) bool {
	return ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || store.IsSQLiteBusy(err))
}

// deferredProjection returns the kept snapshot until its next observation is due. A new fence or
// a new run ends the deferral.
func (s *HostedService) deferredProjection(
	record *hostedBindRecord, fence hostedProjectionFence, now time.Time,
) (HostedProjectionResponse, bool) {
	entry := s.projectionCache.unversionedEntry(record.bindID)
	if entry.deferral.failures == 0 || entry.run != record.runIdentity() || entry.fence != fence ||
		!now.Before(entry.deferral.retryAt) || !s.withinVerifiedLimit(&entry, now) {
		return HostedProjectionResponse{}, false
	}
	return entry.response, true
}

// deferVerifiedProjection keeps the last verified snapshot after a transient failure. It reports
// false when that snapshot is too old, or its fence or run changed, so the caller must build.
func (s *HostedService) deferVerifiedProjection(
	record *hostedBindRecord, fence hostedProjectionFence, now time.Time,
) (HostedProjectionResponse, bool) {
	entry := s.projectionCache.unversionedEntry(record.bindID)
	if entry.observation == nil || entry.fence != fence || entry.run != record.runIdentity() ||
		!s.withinVerifiedLimit(&entry, now) {
		return HostedProjectionResponse{}, false
	}
	return entry.response, s.deferProjection(record, &entry)
}

// deferProjection stores snapshot with the next backoff step and reports whether its fence is current.
func (s *HostedService) deferProjection(record *hostedBindRecord, snapshot *hostedUnversionedProjection) bool {
	failures := 1
	previous := s.projectionCache.unversionedEntry(record.bindID)
	if previous.fence == snapshot.fence && previous.run == record.runIdentity() {
		failures += previous.deferral.failures
	}
	next := *snapshot
	next.deferral = hostedObservationDeferral{
		failures: failures, retryAt: s.now().Add(s.observationBackoff(failures)),
	}
	current, _ := s.storeObservedProjection(record, &next)
	return current
}

func (s *HostedService) observationBackoff(failures int) time.Duration {
	factor := 1
	for step := 1; step < failures && factor < hostedObservationBackoffLimit; step++ {
		factor *= 2
	}
	return time.Duration(min(factor, hostedObservationBackoffLimit)) * s.StreamRefreshInterval()
}

func (s *HostedService) withinVerifiedLimit(entry *hostedUnversionedProjection, now time.Time) bool {
	return !now.Before(entry.builtAt) &&
		now.Sub(entry.builtAt) < hostedVerifiedSnapshotLimit*s.StreamRefreshInterval()
}
