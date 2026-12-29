package mcp

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"time"

	"github.com/compozy/compozy/internal/tools"
)

var ErrHostedProjectionFailed = errors.New("mcp: hosted tool projection failed")

var errHostedBindPending = errors.New("mcp: hosted MCP bind is not ready")

// HostedProjectionFailureClass classifies failures without including upstream text or credentials.
func HostedProjectionFailureClass(err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, tools.ErrToolCanceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, tools.ErrToolTimedOut):
		return "deadline_exceeded"
	case errors.Is(err, ErrHostedBindNotFound):
		return "bind_not_found"
	case errors.Is(err, ErrHostedRegistryRequired):
		return "registry_unavailable"
	case errors.Is(err, fs.ErrNotExist):
		return "resource_not_found"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	}
	if _, ok := errors.AsType[net.Error](err); ok {
		return "network_error"
	}
	if _, ok := errors.AsType[*tools.ToolError](err); ok {
		return "tool_registry_error"
	}
	return "backend_error"
}

// WaitForBind confirms the initial projection before the launch window expires.
func (s *HostedService) WaitForBind(ctx context.Context, sessionID string) error {
	_, err := s.WaitForBindToolDigest(ctx, sessionID)
	return err
}

// WaitForBindToolDigest returns the exact initial tools atomically with readiness.
func (s *HostedService) WaitForBindToolDigest(ctx context.Context, sessionID string) (string, error) {
	if err := ctxErr(ctx); err != nil {
		return "", err
	}
	if s == nil || !s.enabled {
		return "", ErrHostedDisabled
	}
	s.mu.Lock()
	launch := s.launches[sessionID]
	if launch == nil || !launch.armed {
		s.mu.Unlock()
		return "", ErrHostedNonceInvalid
	}
	s.mu.Unlock()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		changed := launch.readiness.wait()
		s.mu.Lock()
		digest, remaining, err := s.bindReadinessLocked(launch)
		s.mu.Unlock()
		if err != errHostedBindPending {
			return digest, err
		}
		var untilDeadline <-chan time.Time
		if remaining > 0 {
			timer.Reset(remaining)
			untilDeadline = timer.C
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return "", ctx.Err()
		case <-untilDeadline:
			// Recheck readiness and the deadline; a released bind may renew it.
		}
	}
}

func (s *HostedService) bindReadinessLocked(launch *hostedLaunchRecord) (string, time.Duration, error) {
	if s.launches[launch.sessionID] != launch {
		return "", 0, ErrHostedBindNotFound
	}
	if bind := s.binds[launch.readyBindID]; bind != nil {
		return bind.initialToolDigest, 0, nil
	}
	for _, id := range launch.bindIDs {
		if bind := s.binds[id]; bind != nil && bind.pendingReceipts > 0 {
			// A timely receipt can wait for the marker commit or caller cancellation.
			return "", 0, errHostedBindPending
		}
	}
	if launch.projectionFailed {
		return "", 0, ErrHostedProjectionFailed
	}
	remaining := launch.expiresAt.Sub(s.now().UTC())
	if remaining <= 0 {
		return "", 0, ErrHostedBindTimeout
	}
	return "", remaining, errHostedBindPending
}

// acknowledgeHostedBind confirms receipt of the bootstrap and successful full projection.
func (s *HostedService) acknowledgeHostedBind(ctx context.Context, record *hostedBindRecord) bool {
	s.mu.Lock()
	launch := s.launches[record.sessionID]
	active := s.binds[record.bindID]
	if ctx.Err() != nil || launch == nil || active == nil || active.flight == nil ||
		active.validatePeerCredentials(record.peer) != nil || !s.now().UTC().Before(active.initialDeadline) {
		s.mu.Unlock()
		return false
	}
	if launch.toolsReport == nil || launch.toolsReport.commitDone == nil {
		defer s.mu.Unlock()
		s.confirmHostedBindLocked(launch, active)
		return true
	}
	active.pendingReceipts++
	s.mu.Unlock()

	unlock := s.lockToolsTransition(ctx, record.sessionID, launch)
	if unlock == nil {
		s.mu.Lock()
		unlock = s.mu.Unlock
	}
	defer unlock()
	defer launch.readiness.notify(nil)
	active.pendingReceipts--
	if ctx.Err() != nil || s.launches[record.sessionID] != launch || s.binds[record.bindID] != active ||
		active.flight == nil || active.validatePeerCredentials(record.peer) != nil {
		return false
	}
	s.confirmHostedBindLocked(launch, active)
	return true
}

func (s *HostedService) confirmHostedBindLocked(launch *hostedLaunchRecord, active *hostedBindRecord) {
	active.flight = nil
	if launch.readyBindID == "" {
		launch.projectionFailed = false
		launch.everReady = true
		launch.bindID = active.bindID
		launch.readyBindID = active.bindID
		launch.readiness.notify(nil)
	}
	launch.toolsMissingAt = time.Time{}
	watch := launch.watch != nil || s.toolsLost != nil
	s.stopWatchLocked(launch)
	if watch && s.hasDisconnectedProxyLocked(launch) {
		s.watchHostedProxyLocked(launch)
	}
}

// Decide and release under one lock so simultaneous startup failures report exactly once.
func (s *HostedService) releaseFailedBuild(record *hostedBindRecord) context.Context {
	s.mu.Lock()
	active := s.binds[record.bindID]
	if active == nil || active.flight != record.flight {
		s.mu.Unlock()
		return nil
	}
	var loss context.Context
	if record.eagerTools && s.failHostedProjectionLocked(record) && s.projectionFailed != nil {
		launch := s.launches[record.sessionID]
		if !launch.watchStartup && !s.watchesStopped {
			loss = launch.lossBase
		}
	}
	s.releaseAndWatchLocked(active)
	s.mu.Unlock()
	s.releaseProjectionCaches([]string{record.bindID})
	return loss
}

// Keep only a safe failure marker because upstream errors may contain credentials.
func (s *HostedService) failHostedProjectionLocked(record *hostedBindRecord) bool {
	launch := s.launches[record.sessionID]
	if launch != nil && launch.codex && (launch.everReady || len(launch.bindIDs) > 1) {
		// A sibling may still confirm. After startup the reconnect window owns loss reports.
		return false
	}
	if launch != nil && launch.bindID == record.bindID &&
		s.ownsBindRecord(record) && launch.readyBindID != record.bindID {
		launch.projectionFailed = true
		launch.readiness.notify(nil)
		return true
	}
	return false
}

// BindStarted reports whether a proxy of the current launch already asked for its tools.
func (s *HostedService) BindStarted(sessionID string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	launch := s.launches[sessionID]
	return launch != nil && launch.everBound
}

// InitialToolDigest reads an established bind without waiting for hosts that connect on first prompt.
func (s *HostedService) InitialToolDigest(sessionID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	launch := s.launches[sessionID]
	if launch == nil || launch.readyBindID == "" || launch.readyBindID != launch.bindID {
		return "", false
	}
	record := s.binds[launch.bindID]
	if record == nil {
		return "", false
	}
	return record.initialToolDigest, true
}

// ToolDigest is an internal turn-boundary check for providers that cache tools.
// It hashes the projected MCP views, never credentials or native tool state.
func (s *HostedService) ToolDigest(ctx context.Context, sessionID string) (string, error) {
	s.mu.Lock()
	launch := s.launches[sessionID]
	var record *hostedBindRecord
	ready := false
	if launch != nil && !s.lostBindLocked(launch) {
		record = s.binds[launch.bindID].clone()
		ready = launch.readyBindID == launch.bindID
	}
	s.mu.Unlock()
	if record == nil {
		return "", ErrHostedBindNotFound
	}
	if !ready {
		return "", errHostedBindPending
	}
	registry := s.currentRegistry()
	if registry == nil {
		return "", ErrHostedRegistryRequired
	}
	projection, err := s.projectionForGeneration(ctx, record, registry, buildHostedProjection)
	if err != nil {
		return "", ErrHostedProjectionFailed
	}
	return projection.Catalog.Digest, nil
}

func hostedExternalToolDigest(views []tools.ToolView) string {
	return tools.AdvertisedCatalogDigest(views)
}
