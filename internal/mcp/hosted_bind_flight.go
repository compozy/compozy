package mcp

import (
	"context"
	"errors"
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
	// deadline is fixed when the build starts, even if its admission window renews.
	deadline time.Time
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
	defer close(record.flight.done)
	loss := s.buildBind(ctx, record)
	if loss == nil {
		return
	}
	report, cancel := context.WithTimeout(loss, s.toolsReportTimeout)
	defer cancel()
	s.projectionFailed(report, record.sessionID)
}

// buildBind publishes one projection or returns the context of an initial projection failure.
func (s *HostedService) buildBind(ctx context.Context, record *hostedBindRecord) context.Context {
	flight := record.flight
	defer flight.cancel()
	ctx, cancel := context.WithTimeout(ctx, flight.deadline.Sub(s.now().UTC()))
	defer cancel()
	projection, err := s.bootstrapProjection(ctx, record)
	if cause := ctx.Err(); cause != nil &&
		(err == nil || errors.Is(err, context.Canceled) || errors.Is(err, tools.ErrToolCanceled)) {
		err = cause
	}
	if err == nil && !s.publishBind(record, projection) {
		err = ErrHostedBindNotFound
	}
	flight.projection, flight.err = projection, err
	if err != nil {
		return s.releaseFailedBuild(record)
	}
	return nil
}

// A replacement can share a completed projection or an in-progress build within its budget.
func (f *hostedBindFlight) canTakeOver(now time.Time) bool {
	select {
	case <-f.done:
		return f.err == nil
	default:
		return now.Before(f.deadline)
	}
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
	return s.proxyExited(record)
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
	started time.Time,
) *hostedBindRecord {
	record := s.binds[launch.bindID]
	if launch.codex && record.peer.PID != peer.PID {
		launch.retired[record.peer.PID] = record.proxyStarted
	}
	record.proxyStarted = started
	record.peer = peer
	record.flight.request = request
	return record.clone()
}
