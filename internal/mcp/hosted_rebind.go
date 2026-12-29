package mcp

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

// A Codex app server can start another stdio helper before it closes the first pipe.
// Pin its kernel identity at the first authenticated bind. A PID alone can be reused.
type hostedParent struct {
	pid     int
	started time.Time
}

func hostedProxyParent(pid int) hostedParent {
	child, err := procutil.InspectProcess(pid)
	if err != nil || child.Zombie || child.PPID <= 1 || child.StartedAt.IsZero() {
		return hostedParent{}
	}
	parent, err := procutil.InspectProcess(child.PPID)
	if err != nil || parent.Zombie || parent.StartedAt.IsZero() || parent.StartedAt.After(child.StartedAt) {
		return hostedParent{}
	}
	return hostedParent{pid: parent.PID, started: parent.StartedAt}
}

func (s *HostedService) acceptProxyLocked(launch *hostedLaunchRecord, peer PeerInfo) bool {
	if launch.retired[peer.PID] {
		return false
	}
	parent := s.proxyParent(peer.PID)
	if !launch.everBound {
		// Unsupported systems retain initial startup but cannot authorize a replacement.
		launch.parent = parent
		launch.retired = make(map[int]bool)
		return true
	}
	return parent.pid > 1 && parent == launch.parent
}

// A probe can list tools and then exit. Keep the confirmed proxy until Codex sends a call
// through its replacement or releases the original. Each proxy has its own flight and receipt.
func (s *HostedService) commitProxyCall(record *hostedBindRecord) error {
	s.mu.Lock()
	launch := s.launches[record.sessionID]
	active := s.binds[record.bindID]
	if launch == nil || active == nil || active.validatePeerCredentials(record.peer) != nil {
		s.mu.Unlock()
		return ErrHostedBindNotFound
	}
	if record.runID != active.runID || record.generation != active.generation {
		s.mu.Unlock()
		return ErrHostedRunRequired
	}
	if launch.pendingID != record.bindID {
		s.mu.Unlock()
		return nil
	}
	old := launch.bindID
	s.releaseProxyLocked(launch, old)
	s.mu.Unlock()
	s.releaseProjectionCaches([]string{old})
	return nil
}

func (s *HostedService) releaseProxy(id string, peer *PeerInfo) bool {
	s.mu.Lock()
	record := s.binds[id]
	if record == nil || peer != nil && record.validatePeerCredentials(*peer) != nil {
		s.mu.Unlock()
		return false
	}
	s.releaseProxyLocked(s.launches[record.sessionID], id)
	s.mu.Unlock()
	s.releaseProjectionCaches([]string{id})
	return true
}

func (s *HostedService) releaseProxyLocked(launch *hostedLaunchRecord, id string) {
	record := s.removeBindLocked(id)
	if launch == nil || record == nil {
		return
	}
	if launch.codex {
		launch.retired[record.peer.PID] = true
	}
	if launch.pendingID == id {
		launch.pendingID = ""
		return
	}
	if launch.bindID != id {
		return
	}
	launch.bindID, launch.pendingID = launch.pendingID, ""
	launch.readyBindID = ""
	launch.established = launch.bindID != ""
	if next := s.binds[launch.bindID]; next != nil {
		if next.flight == nil {
			launch.readyBindID = next.bindID
		}
	} else {
		launch.expiresAt = s.now().UTC().Add(s.bindNonceTTL)
	}
	launch.readiness.notify(nil)
	if launch.watch != nil {
		s.watchHostedProxyLocked(launch)
	}
}

func (launch *hostedLaunchRecord) stopWatch() {
	if launch.watch != nil {
		launch.watch.Stop()
		launch.watch = nil
	}
}

// The launch owns its timer. A release allows one reconnect window before the
// transcript reports loss. A killed helper can disappear without a release.
func (s *HostedService) watchHostedProxyLocked(launch *hostedLaunchRecord) {
	if !launch.codex || s.projectionFailed == nil {
		return
	}
	launch.stopWatch()
	var timer *time.Timer
	timer = time.AfterFunc(s.bindNonceTTL, func() {
		s.mu.Lock()
		if s.launches[launch.sessionID] != launch || launch.watch != timer {
			s.mu.Unlock()
			return
		}
		launch.watch = nil
		released := s.reapProxiesLocked(launch)
		ready := launch.readyBindID != ""
		report := !ready && !launch.projectionFailed && !s.now().Before(launch.expiresAt)
		if !report && !launch.projectionFailed {
			s.watchHostedProxyLocked(launch)
		}
		s.mu.Unlock()
		s.releaseProjectionCaches(released)
		if report {
			s.projectionFailed(context.Background(), launch.sessionID)
		}
	})
	launch.watch = timer
}

func (s *HostedService) reapProxiesLocked(launch *hostedLaunchRecord) []string {
	var released []string
	for _, id := range []string{launch.pendingID, launch.bindID} {
		bind := s.binds[id]
		if bind == nil {
			continue
		}
		expired := bind.flight != nil && !s.now().Before(launch.expiresAt)
		if expired || !s.peerAlive(bind.peer.PID) {
			s.releaseProxyLocked(launch, id)
			released = append(released, id)
		}
	}
	return released
}
