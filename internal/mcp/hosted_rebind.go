package mcp

import (
	"context"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

// Bound simultaneous projections even when a provider repeatedly spawns native subagents.
const maxHostedCodexProxies = 16

// A Codex app server can start another stdio helper before it closes the first pipe.
// Pin its kernel identity at the first authenticated bind. A PID alone can be reused.
type hostedParent struct {
	pid     int
	started time.Time
}

func hostedProxyParent(pid int) (hostedParent, time.Time) {
	child, err := procutil.InspectProcess(pid)
	if err != nil || child.Zombie || child.PPID <= 1 || child.StartedAt.IsZero() {
		return hostedParent{}, time.Time{}
	}
	parent, err := procutil.InspectProcess(child.PPID)
	if err != nil || parent.Zombie || parent.StartedAt.IsZero() || parent.StartedAt.After(child.StartedAt) {
		return hostedParent{}, time.Time{}
	}
	return hostedParent{pid: parent.PID, started: parent.StartedAt}, child.StartedAt
}

func (s *HostedService) acceptProxyLocked(launch *hostedLaunchRecord, pid int) (time.Time, bool) {
	parent, started := s.proxyParent(pid)
	if !launch.everBound {
		// Unsupported systems retain initial startup but cannot authorize a replacement.
		launch.parent = parent
		launch.retired = make(map[int]time.Time)
		return started, true
	}
	if parent.pid <= 1 || parent != launch.parent || started.IsZero() || launch.retired[pid].Equal(started) {
		return time.Time{}, false
	}
	for _, id := range launch.bindIDs {
		active := s.binds[id]
		if active.peer.PID == pid && active.proxyStarted.Equal(started) {
			return time.Time{}, false
		}
	}
	return started, true
}

// Recheck ownership after a possible wait for a resumed run. A call never retires a sibling.
func (s *HostedService) validateProxyCall(record *hostedBindRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.binds[record.bindID]
	if active == nil || active.validatePeerCredentials(record.peer) != nil {
		return ErrHostedBindNotFound
	}
	if record.runID != active.runID || record.generation != active.generation {
		return ErrHostedRunRequired
	}
	return nil
}

func (s *HostedService) releaseProxy(id string, peer *PeerInfo) bool {
	s.mu.Lock()
	record := s.binds[id]
	if record == nil || peer != nil && record.validatePeerCredentials(*peer) != nil {
		s.mu.Unlock()
		return false
	}
	launch := s.launches[record.sessionID]
	s.releaseProxyLocked(launch, id)
	if launch != nil && launch.readyBindID == "" {
		s.watchHostedProxyLocked(launch)
	}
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
		launch.retired[record.peer.PID] = record.proxyStarted
	}
	if index := slices.Index(launch.bindIDs, id); index >= 0 {
		launch.bindIDs = slices.Delete(launch.bindIDs, index, index+1)
	}
	if launch.bindID != id {
		return
	}
	s.selectProxyLocked(launch)
}

// The first confirmed proxy owns readiness, initial digest and served receipt together.
// When it ends, prefer the oldest remaining confirmed proxy. A pending bind only supplies
// a wait deadline until a proxy confirms. A sibling's list or call cannot change the owner.
func (s *HostedService) selectProxyLocked(launch *hostedLaunchRecord) {
	launch.bindID, launch.readyBindID = "", ""
	launch.established = len(launch.bindIDs) > 0
	launch.expiresAt = s.now().UTC().Add(s.bindNonceTTL)
	for _, id := range launch.bindIDs {
		bind := s.binds[id]
		if bind.flight == nil {
			launch.bindID, launch.readyBindID = id, id
			break
		}
		if launch.bindID == "" || bind.initialDeadline.After(launch.expiresAt) {
			launch.bindID = id
			launch.expiresAt = bind.initialDeadline
		}
	}
	launch.readiness.notify(nil)
}

func (s *HostedService) reapProxiesLocked(launch *hostedLaunchRecord) []string {
	var released []string
	for _, id := range launch.bindIDs {
		bind := s.binds[id]
		expired := bind.flight != nil && !s.now().Before(bind.initialDeadline)
		_, started := s.proxyParent(bind.peer.PID)
		reused := !started.IsZero() && !started.Equal(bind.proxyStarted)
		if expired || reused || !s.peerAlive(bind.peer.PID) {
			released = append(released, id)
		}
	}
	for _, id := range released {
		s.releaseProxyLocked(launch, id)
	}
	return released
}

func (s *HostedService) stopWatchLocked(launch *hostedLaunchRecord) {
	if launch.cancelLoss != nil {
		launch.cancelLoss()
		launch.cancelLoss = nil
	}
	if launch.watch != nil {
		// A stopped timer never enters its callback to release the wait group.
		if launch.watch.Stop() {
			s.watchCallbacks.Done()
		}
		launch.watch = nil
	}
}

// StopHostedWatches prevents delayed transcript writes after manager shutdown.
func (s *HostedService) StopHostedWatches() {
	s.mu.Lock()
	s.watchesStopped = true
	for _, launch := range s.launches {
		s.stopWatchLocked(launch)
	}
	s.mu.Unlock()
	s.watchCallbacks.Wait()
}

// TrackProxyStream registers an authenticated stream and returns its close handler.
// A reconnect can reach the daemon before the previous handler returns.
func (s *HostedService) TrackProxyStream(id string, peer PeerInfo) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.binds[id]
	if record == nil || !record.codex || record.validatePeerCredentials(peer) != nil {
		return func() {}
	}
	record.openStreams++
	launch := s.launches[record.sessionID]
	if !s.hasDisconnectedProxyLocked(launch) {
		s.stopWatchLocked(launch)
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.binds[id] != record {
			return
		}
		record.openStreams--
		if record.openStreams == 0 && launch.watch == nil {
			s.watchHostedProxyLocked(launch)
		}
	}
}

// A proxy can die during the retry delay with no open socket to signal its exit.
func (s *HostedService) hasDisconnectedProxyLocked(launch *hostedLaunchRecord) bool {
	return slices.ContainsFunc(launch.bindIDs, func(id string) bool {
		return s.binds[id].openStreams == 0
	})
}

func (s *HostedService) watchHostedProxyLocked(launch *hostedLaunchRecord) {
	if !launch.codex || !launch.everReady || s.projectionFailed == nil || s.watchesStopped {
		return
	}
	s.stopWatchLocked(launch)
	var timer *time.Timer
	s.watchCallbacks.Add(1)
	timer = time.AfterFunc(s.bindNonceTTL, func() {
		defer s.watchCallbacks.Done()
		s.mu.Lock()
		if s.launches[launch.sessionID] != launch || launch.watch != timer {
			s.mu.Unlock()
			return
		}
		launch.watch = nil
		released := s.reapProxiesLocked(launch)
		var loss context.Context
		if !launch.established && !launch.projectionFailed {
			// Reconnection, launch replacement and shutdown cancel this exact loss report.
			loss, launch.cancelLoss = context.WithCancel(launch.lossBase)
			launch.projectionFailed = true
			launch.readiness.notify(nil)
		} else if s.hasDisconnectedProxyLocked(launch) {
			s.watchHostedProxyLocked(launch)
		}
		s.mu.Unlock()
		s.releaseProjectionCaches(released)
		if loss != nil {
			s.projectionFailed(loss, launch.sessionID)
		}
	})
	launch.watch = timer
}
