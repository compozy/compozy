package mcp

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/tools"
)

// hostedBindFlight builds the first projection of one bind. The work does not end with the request that
// started it: a provider can stop a slow proxy and start another one, and that proxy waits for the same
// projection.
type hostedBindFlight struct {
	// cancel ends the build. The release of the bind calls it.
	cancel context.CancelFunc
	done   chan struct{}
	// request reports the end of the request that waits for this bind. It is nil after the response.
	// HostedService.mu guards it.
	request func() error

	// projection and err do not change after done closes.
	projection HostedProjectionResponse
	err        error
}

func newHostedBindFlight(request func() error, cancel context.CancelFunc) *hostedBindFlight {
	return &hostedBindFlight{cancel: cancel, done: make(chan struct{}), request: request}
}

// runBindFlight builds the projection and reports a failure that leaves a running agent without tools. The bind
// owns this goroutine: the release of the bind cancels it, and it lasts at most until the deadline of the launch.
func (s *HostedService) runBindFlight(ctx context.Context, record *hostedBindRecord) {
	if s.buildBind(ctx, record) || s.projectionFailed == nil {
		return
	}
	s.projectionFailed(context.WithoutCancel(ctx), record.sessionID)
}

// buildBind builds and publishes the projection. It returns false when the build failed for a live launch.
func (s *HostedService) buildBind(ctx context.Context, record *hostedBindRecord) bool {
	flight := record.flight
	defer close(flight.done)
	defer flight.cancel()
	ctx, cancel := context.WithTimeout(ctx, record.initialDeadline.Sub(s.now().UTC()))
	defer cancel()
	projection, err := s.bootstrapProjection(ctx, record)
	if err == nil && !s.publishBind(record, projection) {
		err = ErrHostedBindNotFound
	}
	flight.projection, flight.err = projection, err
	if err == nil {
		return true
	}
	failed := record.eagerTools && s.failHostedProjection(record)
	s.ReleaseBind(record.bindID)
	return !failed
}

// wait returns the projection, or the end of the request that waits for it.
func (f *hostedBindFlight) wait(ctx context.Context) (HostedProjectionResponse, error) {
	select {
	case <-f.done:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		return HostedProjectionResponse{}, err
	}
	return f.projection, f.err
}

func (s *HostedService) publishBind(record *hostedBindRecord, projection HostedProjectionResponse) bool {
	runtime, cached := s.currentRegistry().(*tools.RuntimeRegistry)
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.binds[record.bindID]
	if active == nil {
		return false
	}
	if cached && runtime != nil {
		active.releaseCatalog = runtime.BindHostedCatalog(record.scope())
	}
	active.initialToolDigest = projection.Catalog.Digest
	active.initialCatalog = cloneHostedCatalog(projection.Catalog)
	return true
}

// deliverBind records that peer gets the response. It returns false when another proxy owns the bind.
func (s *HostedService) deliverBind(bindID string, peer PeerInfo) (tools.Scope, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.binds[bindID]
	if active == nil || active.validatePeerCredentials(peer) != nil {
		return tools.Scope{}, false
	}
	if active.flight != nil {
		active.flight.request = nil
	}
	return active.scope(), true
}

// lostBindLocked reports that no proxy uses the bind of launch: the bind was never confirmed, and its
// request or its process ended. Callers hold s.mu.
func (s *HostedService) lostBindLocked(launch *hostedLaunchRecord) bool {
	record := s.binds[launch.bindID]
	if record == nil || record.flight == nil || launch.readyBindID == launch.bindID {
		return false
	}
	if request := record.flight.request; request != nil && request() != nil {
		return true
	}
	return !s.peerAlive(record.peer.PID)
}

// abandonBind gives a replacement proxy a complete window, as the release of a bind does. The build
// continues for that proxy.
func (s *HostedService) abandonBind(bindID string, peer PeerInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.binds[bindID]
	if active == nil || active.validatePeerCredentials(peer) != nil {
		return
	}
	launch := s.launches[active.sessionID]
	if launch == nil || launch.bindID != bindID || launch.readyBindID == bindID {
		return
	}
	launch.expiresAt = s.now().UTC().Add(s.bindNonceTTL)
	// The running build keeps its original timeout. Its replacement can confirm
	// the completed projection throughout the renewed admission window.
	active.initialDeadline = launch.expiresAt
	launch.readiness.notify(nil)
}

// takeOverBindLocked gives a lost bind to the replacement proxy. Callers hold s.mu.
func (s *HostedService) takeOverBindLocked(
	launch *hostedLaunchRecord,
	peer PeerInfo,
	request func() error,
	now, started time.Time,
) (*hostedBindRecord, error) {
	if !launch.expiresAt.After(now) || !s.lostBindLocked(launch) {
		return nil, takeoverRefused
	}
	record := s.binds[launch.bindID]
	if launch.codex && record.peer.PID != peer.PID {
		launch.retired[record.peer.PID] = record.proxyStarted
	}
	record.proxyStarted = started
	record.peer = peer
	record.flight.request = request
	return record.clone(), nil
}
