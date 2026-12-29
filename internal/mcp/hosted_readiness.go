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
		current := s.launches[sessionID] == launch
		ready := current && launch.established && launch.readyBindID == launch.bindID && s.binds[launch.bindID] != nil
		var digest string
		if ready {
			digest = s.binds[launch.bindID].initialToolDigest
		}
		failed := launch.projectionFailed
		remaining := launch.expiresAt.Sub(s.now().UTC())
		s.mu.Unlock()
		if !current {
			return "", ErrHostedBindNotFound
		}
		if failed {
			return "", ErrHostedProjectionFailed
		}
		if ready {
			return digest, nil
		}
		if remaining <= 0 {
			return "", ErrHostedBindTimeout
		}
		timer.Reset(remaining)
		select {
		case <-changed:
		case <-ctx.Done():
			return "", ctx.Err()
		case <-timer.C:
			// Recheck readiness and the deadline; a released bind may renew it.
		}
	}
}

// acknowledgeHostedBind confirms receipt of the bootstrap and successful full projection.
func (s *HostedService) acknowledgeHostedBind(record *hostedBindRecord) bool {
	unlock := s.lockToolsTransition(record.sessionID)
	defer unlock()
	launch := s.launches[record.sessionID]
	if launch == nil || !s.ownsBindRecord(record) {
		return false
	}
	active := s.binds[record.bindID]
	if active.flight == nil || active.validatePeerCredentials(record.peer) != nil {
		return false
	}
	deadline := launch.expiresAt
	if launch.codex {
		deadline = active.initialDeadline
	}
	if !s.now().UTC().Before(deadline) {
		return false
	}
	active.flight = nil
	if launch.readyBindID == "" {
		launch.projectionFailed = false
		launch.everReady = true
		launch.bindID = active.bindID
		launch.readyBindID = active.bindID
		launch.readiness.notify(nil)
	}
	return true
}

// Decide and release under one lock so simultaneous startup failures report exactly once.
func (s *HostedService) releaseFailedBuild(record *hostedBindRecord) bool {
	s.mu.Lock()
	active := s.binds[record.bindID]
	if active == nil || active.flight != record.flight {
		s.mu.Unlock()
		return false
	}
	failed := record.eagerTools && s.failHostedProjectionLocked(record)
	s.releaseAndWatchLocked(active)
	s.mu.Unlock()
	s.releaseProjectionCaches([]string{record.bindID})
	return failed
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
