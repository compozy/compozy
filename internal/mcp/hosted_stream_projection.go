package mcp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"time"

	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/tools"
)

type hostedUnversionedProjection struct {
	fence       hostedProjectionFence
	builtAt     time.Time
	response    HostedProjectionResponse
	observation *tools.ProjectionObservation
	run         hostedRunIdentity
	deferral    hostedObservationDeferral
}

type hostedProjectionFence struct {
	registry  *tools.RuntimeRegistry
	epoch     uint64
	redaction [sha256.Size]byte
}

// StreamSnapshot returns the complete stream-cached catalog without changing bind readiness.
func (s *HostedService) StreamSnapshot(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
) (HostedProjectionResponse, error) {
	response, err := s.StreamSnapshotReadOnly(ctx, bindID, peer)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	return cloneHostedProjectionResponse(response), nil
}

// StreamSnapshotReadOnly returns the shared immutable stream snapshot without cloning it.
// Callers must treat the returned slices and maps as read-only.
func (s *HostedService) StreamSnapshotReadOnly(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
) (HostedProjectionResponse, error) {
	record, err := s.recordForBind(ctx, bindID, peer)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	response, err := s.streamProjection(ctx, record)
	return s.listedProjectionForBind(record, response), err
}

// StreamProjection omits unchanged tools and isolates changed views from the shared cache.
func (s *HostedService) StreamProjection(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
	lastDigest string,
) (HostedProjectionResponse, error) {
	response, err := s.streamAcknowledgedProjection(ctx, bindID, peer, lastDigest)
	return hostedStreamProjectionAfter(response, lastDigest), err
}

// StreamProjectionDigest is StreamProjection for a caller that reads the snapshot separately.
func (s *HostedService) StreamProjectionDigest(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
	lastDigest string,
) (HostedProjectionResponse, error) {
	response, err := s.streamAcknowledgedProjection(ctx, bindID, peer, lastDigest)
	return HostedProjectionResponse{Digest: response.Digest}, err
}

func (s *HostedService) streamAcknowledgedProjection(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
	lastDigest string,
) (HostedProjectionResponse, error) {
	record, err := s.recordForBind(ctx, bindID, peer)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	// An eager bind already delivered a complete projection. Its first stream is
	// a receipt, not another cold discovery pass racing the launch deadline.
	if record.eagerTools && s.acknowledgeHostedBind(ctx, record) {
		return HostedProjectionResponse{Digest: lastDigest}, nil
	}
	if err := ctx.Err(); err != nil {
		return HostedProjectionResponse{}, err
	}
	response, err := s.streamProjection(ctx, record)
	if err != nil && ctx.Err() == nil {
		s.mu.Lock()
		s.failHostedProjectionLocked(record)
		s.mu.Unlock()
	} else if err == nil {
		s.acknowledgeHostedBind(ctx, record)
		if err := ctx.Err(); err != nil {
			return HostedProjectionResponse{}, err
		}
	}
	return s.listedProjectionForBind(record, response), err
}

func (s *HostedService) streamProjection(
	ctx context.Context,
	record *hostedBindRecord,
) (HostedProjectionResponse, error) {
	fence := s.projectionFence()
	now := s.now()
	if cached, ok := s.projectionCache.loadUnversioned(record, fence, now, s.StreamRefreshInterval()); ok {
		return cached, nil
	}
	if kept, ok := s.deferredProjection(record, fence, now); ok {
		return kept, nil
	}
	registry := s.currentRegistry()
	if registry == nil {
		return HostedProjectionResponse{}, ErrHostedRegistryRequired
	}
	runtime, ok := registry.(*tools.RuntimeRegistry)
	if !ok || s.projectionEpoch == nil {
		RecordProjectionObservation(
			ctx,
			telemetry.MCPProjectionHostedStream,
			"", "",
			tools.ErrProjectionObservationUnavailable,
		)
		return s.streamProjectionForGeneration(ctx, record, registry)
	}
	projectionCtx, _ := runtime.HostedProjectionContext(ctx)
	listingCtx, builtAt := s.withProjectionListings(projectionCtx, fence)
	observation, observationErr := s.observeProjection(listingCtx, runtime, record.scope())
	if observationErr != nil {
		return s.streamUnobservedProjection(
			ctx, projectionCtx, listingCtx, runtime, record,
			&hostedUnversionedProjection{fence: fence, builtAt: builtAt}, observationErr,
		)
	}
	cached := s.projectionCache.unversionedEntry(record.bindID)
	response := cached.response
	reused := cached.fence == fence && cached.observation != nil && *cached.observation == observation &&
		!now.Before(cached.builtAt) && s.projectionFence() == fence
	outcome, reason := telemetry.OutcomeProjectionReused, ""
	if !reused {
		outcome = telemetry.OutcomeProjectionRebuilt
		reason = projectionRebuildReason(&cached, fence, observation)
		built, admissionErr, err := s.buildObservedStreamProjection(
			projectionCtx, listingCtx, runtime, record, observation, fence,
		)
		if err != nil || admissionErr != nil {
			RecordProjectionObservation(ctx, telemetry.MCPProjectionHostedStream, "", "", cmp.Or(admissionErr, err))
			if err == nil && transientObservationFailure(ctx, admissionErr) {
				s.deferProjection(record, &hostedUnversionedProjection{fence: fence, builtAt: builtAt, response: built})
			}
			return s.checkStreamProjectionResult(ctx, record, built, err)
		}
		response = built
	}
	if err := ctx.Err(); err != nil {
		return HostedProjectionResponse{}, err
	}
	return s.publishObservedProjection(ctx, record, &hostedUnversionedProjection{
		fence: fence, builtAt: builtAt, response: response, observation: &observation,
	}, outcome, reason)
}

// streamUnobservedProjection answers a read whose observation failed. A transient failure keeps
// the last verified snapshot when it can; every other failure builds at once. The caller passes
// the fence and start time of the build in snapshot.
func (s *HostedService) streamUnobservedProjection(
	ctx, projectionCtx, listingCtx context.Context,
	runtime *tools.RuntimeRegistry,
	record *hostedBindRecord,
	snapshot *hostedUnversionedProjection,
	observationErr error,
) (HostedProjectionResponse, error) {
	RecordProjectionObservation(ctx, telemetry.MCPProjectionHostedStream, "", "", observationErr)
	transient := transientObservationFailure(ctx, observationErr)
	if transient {
		if verified, ok := s.deferVerifiedProjection(record, snapshot.fence, s.now()); ok {
			return s.checkStreamProjectionResult(ctx, record, verified, nil)
		}
	}
	response, err := s.streamProjectionWithoutObservation(projectionCtx, listingCtx, runtime, record, snapshot.fence)
	if transient && err == nil {
		snapshot.response = response
		s.deferProjection(record, snapshot)
	}
	return s.checkStreamProjectionResult(ctx, record, response, err)
}

// publishObservedProjection stores a verified snapshot and records its outcome. A reused snapshot
// whose fence moved during the read is built again.
func (s *HostedService) publishObservedProjection(
	ctx context.Context,
	record *hostedBindRecord,
	snapshot *hostedUnversionedProjection,
	outcome, reason string,
) (HostedProjectionResponse, error) {
	current, owned := s.storeObservedProjection(record, snapshot)
	if !owned {
		return HostedProjectionResponse{}, ErrHostedBindNotFound
	}
	if current {
		RecordProjectionObservation(ctx, telemetry.MCPProjectionHostedStream, outcome, reason, nil)
		return snapshot.response, nil
	}
	RecordProjectionObservation(
		ctx,
		telemetry.MCPProjectionHostedStream,
		"", "",
		tools.ErrProjectionObservationUnstable,
	)
	if outcome != telemetry.OutcomeProjectionReused {
		return snapshot.response, nil
	}
	// Redaction or the epoch moved while the cached snapshot was being reused.
	registry := s.currentRegistry()
	if registry == nil {
		return HostedProjectionResponse{}, ErrHostedRegistryRequired
	}
	return s.streamProjectionForGeneration(ctx, record, registry)
}

func (s *HostedService) buildObservedStreamProjection(
	ctx, listingCtx context.Context, runtime *tools.RuntimeRegistry, record *hostedBindRecord,
	observation tools.ProjectionObservation, fence hostedProjectionFence,
) (HostedProjectionResponse, error, error) {
	scope := record.scope()
	buildCtx, stable := runtime.BeginProjectionBuild(ctx, scope, observation)
	buildCtx = runtime.FreshReadContext(buildCtx)
	buildCtx, complete, err := runtime.PinProjectionInputs(buildCtx, listingCtx, scope)
	if err != nil {
		response, fallbackErr := s.streamProjectionWithoutObservation(ctx, listingCtx, runtime, record, fence)
		return response, err, fallbackErr
	}
	// A bounded response or flight may have been built without observing these inputs.
	response, err := catalogProjectionWithRedactionCheck(buildCtx, runtime, record, buildHostedProjection)
	if err != nil {
		return response, nil, err
	}
	if !complete {
		return response, tools.ErrProjectionObservationUnavailable, nil
	}
	external, err := runtime.ExternalProjectionFingerprint(buildCtx, scope)
	if err != nil {
		return response, err, nil
	}
	if !observation.MatchesExternal(external) {
		return response, tools.ErrProjectionObservationUnstable, nil
	}
	after, err := s.observeProjection(listingCtx, runtime, scope)
	if err != nil {
		return response, err, nil
	}
	if after != observation || !stable() {
		return response, tools.ErrProjectionObservationUnstable, nil
	}
	return response, nil, nil
}

func (s *HostedService) streamProjectionWithoutObservation(
	ctx, listingCtx context.Context, runtime *tools.RuntimeRegistry, record *hostedBindRecord,
	fence hostedProjectionFence,
) (HostedProjectionResponse, error) {
	if !runtime.HasProjectionPolicyObserver() {
		return s.projectionForGeneration(ctx, record, runtime, s.boundedUnversionedProjection)
	}
	build := func(ctx context.Context, _ tools.Registry, record *hostedBindRecord) (HostedProjectionResponse, error) {
		return buildHostedProjection(runtime.FreshReadContext(ctx), runtime, record)
	}
	if !tools.IsHostedCatalogRead(ctx) {
		return projectionWithRedactionCheck(ctx, runtime, record, build)
	}
	if s.projectionFence() == fence {
		response, err := catalogProjectionWithRedactionCheck(
			ctx,
			runtime,
			record,
			func(ctx context.Context, _ tools.Registry, record *hostedBindRecord) (HostedProjectionResponse, error) {
				buildCtx := tools.WithSharedProjectionDescriptors(runtime.FreshReadContext(ctx), listingCtx)
				return buildHostedProjection(buildCtx, runtime, record)
			},
		)
		if err != nil || s.projectionFence() == fence {
			return response, err
		}
	}
	return catalogProjectionWithRedactionCheck(ctx, runtime, record, build)
}

func (s *HostedService) streamProjectionForGeneration(
	ctx context.Context, record *hostedBindRecord, registry tools.Registry,
) (HostedProjectionResponse, error) {
	response, err := s.projectionForGeneration(ctx, record, registry, s.boundedUnversionedProjection)
	return s.checkStreamProjectionResult(ctx, record, response, err)
}

func (s *HostedService) checkStreamProjectionResult(
	ctx context.Context, record *hostedBindRecord, response HostedProjectionResponse, err error,
) (HostedProjectionResponse, error) {
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	if err := ctx.Err(); err != nil {
		return HostedProjectionResponse{}, err
	}
	s.mu.Lock()
	owned := s.ownsBindRecord(record)
	s.mu.Unlock()
	if !owned {
		return HostedProjectionResponse{}, ErrHostedBindNotFound
	}
	return response, nil
}

func (s *HostedService) storeObservedProjection(
	record *hostedBindRecord, snapshot *hostedUnversionedProjection,
) (current, owned bool) {
	// The fence hashes the redaction state, so it stays outside the lock that every bind shares.
	current = s.projectionFence() == snapshot.fence
	s.mu.Lock()
	owned = s.ownsBindRecord(record)
	if owned && current {
		previous := s.projectionCache.unversionedEntry(record.bindID)
		if !previous.builtAt.After(snapshot.builtAt) {
			s.projectionCache.storeUnversioned(record, *snapshot)
		}
	}
	s.mu.Unlock()
	// A secret can register while this read waits for the lock. The caller must not return that snapshot.
	return owned && current && s.projectionFence() == snapshot.fence, owned
}

func hostedStreamProjectionAfter(response HostedProjectionResponse, lastDigest string) HostedProjectionResponse {
	if lastDigest != "" && response.Digest == lastDigest {
		return HostedProjectionResponse{Digest: response.Digest}
	}
	return cloneHostedProjectionResponse(response)
}

func (s *HostedService) boundedUnversionedProjection(
	ctx context.Context,
	registry tools.Registry,
	record *hostedBindRecord,
) (HostedProjectionResponse, error) {
	if runtime, ok := registry.(*tools.RuntimeRegistry); ok {
		response, shared, err := s.sharedStreamProjection(ctx, runtime, record)
		if shared || err != nil {
			return response, err
		}
	}
	fence := s.projectionFence()
	if cached, ok := s.projectionCache.loadUnversioned(record, fence, s.now(), s.StreamRefreshInterval()); ok {
		return cached, nil
	}
	var response HostedProjectionResponse
	var builtAt time.Time
	for attempt := 0; ; attempt++ {
		var listingCtx context.Context
		var err error
		listingCtx, builtAt = s.withProjectionListings(ctx, fence)
		response, err = buildHostedProjection(listingCtx, registry, record)
		if err != nil {
			return HostedProjectionResponse{}, err
		}
		after := s.projectionFence()
		if after == fence {
			break
		}
		if attempt+1 >= hostedProjectionGenerationRetries {
			// Keep the fresher build but leave it uncached so the next read rebuilds.
			return response, nil
		}
		fence = after
	}
	s.mu.Lock()
	if s.ownsBindRecord(record) {
		s.projectionCache.storeUnversioned(record, hostedUnversionedProjection{
			fence: fence, builtAt: builtAt, response: response,
		})
	}
	s.mu.Unlock()
	return response, nil
}

func (s *HostedService) projectionFence() hostedProjectionFence {
	registry := s.currentRegistry()
	fence := hostedProjectionFence{redaction: projectionRedactionRevision(registry)}
	if runtime, ok := registry.(*tools.RuntimeRegistry); ok {
		fence.registry = runtime
	}
	if s.projectionEpoch != nil {
		fence.epoch = s.projectionEpoch()
	}
	return fence
}

// ownsBindRecord reports whether record is still the active bind; callers hold s.mu. The bind id is random,
// and a replacement proxy can take the bind over during a build.
func (s *HostedService) ownsBindRecord(record *hostedBindRecord) bool {
	active := s.binds[record.bindID]
	return active != nil && active.sessionID == record.sessionID
}

// releaseProjectionCaches drops the snapshots of released binds. Snapshots shared by visibility class
// still serve the other binds, so only the release of the last bind drops them.
func (s *HostedService) releaseProjectionCaches(bindIDs []string) {
	if len(bindIDs) == 0 {
		return
	}
	for _, bindID := range bindIDs {
		s.projectionCache.remove(bindID)
	}
	s.mu.Lock()
	idle := len(s.binds) == 0
	s.mu.Unlock()
	if idle {
		s.sharedProjections.clear()
		s.projectionListings.clear()
	}
}

// loadUnversioned returns the shared snapshot built for the same bind, fence and run inside the
// refresh window. A run start reads the inputs again, because its wake replaces the next poll.
func (c *hostedProjectionCache) loadUnversioned(
	record *hostedBindRecord,
	fence hostedProjectionFence,
	now time.Time,
	refresh time.Duration,
) (HostedProjectionResponse, bool) {
	entry := c.unversionedEntry(record.bindID)
	if entry.builtAt.IsZero() || entry.fence != fence || entry.run != record.runIdentity() ||
		now.Sub(entry.builtAt) >= refresh || now.Before(entry.builtAt) {
		return HostedProjectionResponse{}, false
	}
	return entry.response, true
}

func (c *hostedProjectionCache) unversionedEntry(bindID string) hostedUnversionedProjection {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.unversioned[bindID]
}

// storeUnversioned keeps entry for the run that record served when its read began.
func (c *hostedProjectionCache) storeUnversioned(record *hostedBindRecord, entry hostedUnversionedProjection) {
	entry.run = record.runIdentity()
	c.mu.Lock()
	c.unversioned[record.bindID] = entry
	c.mu.Unlock()
}
