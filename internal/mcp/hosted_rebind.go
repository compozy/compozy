package mcp

import (
	"context"
	"errors"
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

func (s *HostedService) proxyParent(pid int, childStarted time.Time) hostedParent {
	if pid <= 1 || childStarted.IsZero() {
		return hostedParent{}
	}
	parent, err := s.inspectProcess(pid)
	if err != nil || parent.Zombie || parent.StartedAt.IsZero() || parent.StartedAt.After(childStarted) {
		return hostedParent{}
	}
	return hostedParent{pid: parent.PID, started: parent.StartedAt}
}

// A zombie still answers signal zero. Only a confirmed exit or PID reuse
// overrides that signal. An unreadable identity alone does not end a bind.
func (s *HostedService) proxyExited(bind *hostedBindRecord) bool {
	if !s.peerAlive(bind.peer.PID) {
		return true
	}
	if !bind.codex {
		return false
	}
	return s.identityExited(bind.peer.PID, bind.proxyStarted)
}

func (s *HostedService) identityExited(pid int, started time.Time) bool {
	child, err := s.inspectProcess(pid)
	if err != nil {
		return errors.Is(err, procutil.ErrProcessIdentityGone)
	}
	return child.Zombie || !started.IsZero() && !child.StartedAt.IsZero() && !child.StartedAt.Equal(started)
}

func (s *HostedService) acceptProxyLocked(launch *hostedLaunchRecord, pid int) (time.Time, bool) {
	child, err := s.inspectProcess(pid)
	if errors.Is(err, procutil.ErrProcessIdentityGone) || err == nil && child.Zombie {
		return time.Time{}, false
	}
	var parent hostedParent
	var started time.Time
	if err == nil {
		started = child.StartedAt
		parent = s.proxyParent(child.PPID, started)
	}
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
	// Keep replay protection for live or unreadable processes. Bound inspection work per admission.
	budget := maxHostedCodexProxies
	for retiredPID, retiredStart := range launch.retired {
		if s.identityExited(retiredPID, retiredStart) {
			delete(launch.retired, retiredPID)
		}
		budget--
		if budget == 0 {
			break
		}
	}
	return started, true
}

// Recheck ownership after a possible wait for a resumed run. A call never retires a sibling.
func (s *HostedService) validateProxyCall(record *hostedBindRecord, requiresRun bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.binds[record.bindID]
	if active == nil || active.validatePeerCredentials(record.peer) != nil {
		return ErrHostedBindNotFound
	}
	if requiresRun && (record.runID != active.runID || record.generation != active.generation) {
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
	s.releaseAndWatchLocked(record)
	s.mu.Unlock()
	s.releaseProjectionCaches([]string{id})
	return true
}

func (s *HostedService) releaseAndWatchLocked(record *hostedBindRecord) {
	launch := s.launches[record.sessionID]
	s.releaseProxyLocked(launch, record.bindID)
	if launch != nil && launch.readyBindID == "" {
		s.watchHostedProxyLocked(launch)
	}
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
		expired := bind.flight != nil && bind.pendingReceipts == 0 && !s.now().Before(bind.initialDeadline)
		if expired || s.proxyExited(bind) {
			released = append(released, id)
		}
	}
	for _, id := range released {
		s.releaseProxyLocked(launch, id)
	}
	return released
}

func (s *HostedService) stopWatchLocked(launch *hostedLaunchRecord) {
	if report := launch.toolsReport; report != nil {
		report.cancel()
		if report.commitDone == nil {
			launch.toolsReport = nil
		}
	}
	if launch.cancelLoss != nil {
		launch.cancelLoss()
		launch.cancelLoss = nil
	}
	if launch.watch != nil {
		// A stopped timer never enters its callback to signal completion.
		if launch.watch.Stop() {
			s.finishWatchLocked()
		}
		launch.watch = nil
	}
}

func (s *HostedService) finishWatchLocked() {
	s.watchCallbacks--
	if s.watchCallbacks == 0 && s.watchesDrained != nil {
		close(s.watchesDrained)
		s.watchesDrained = nil
	}
}

// StopHostedWatches cancels reports and joins callbacks within the shutdown budget.
// A later call can resume the wait after a timeout.
func (s *HostedService) StopHostedWatches(ctx context.Context) error {
	s.mu.Lock()
	s.watchesStopped = true
	for _, launch := range s.launches {
		launch.cancelLossBase()
		s.stopWatchLocked(launch)
	}
	if s.watchCallbacks == 0 {
		s.mu.Unlock()
		return nil
	}
	if s.watchesDrained == nil {
		s.watchesDrained = make(chan struct{})
	}
	done := s.watchesDrained
	s.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TrackProxyStream registers an authenticated stream and returns its close handler.
// A reconnect can reach the daemon before the previous handler returns.
func (s *HostedService) TrackProxyStream(id string, peer PeerInfo) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.binds[id]
	if record == nil || record.validatePeerCredentials(peer) != nil ||
		(!record.codex && s.toolsLost == nil) {
		return func() {}
	}
	record.openStreams++
	launch := s.launches[record.sessionID]
	if launch.readyBindID != "" && !s.hasDisconnectedProxyLocked(launch) {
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
	durable := s.toolsLost != nil
	if s.watchesStopped || launch.direct != nil || launch.watch != nil || launch.toolsReport != nil ||
		(!launch.everReady && !launch.watchStartup) || (!durable && (!launch.codex || s.projectionFailed == nil)) {
		return
	}
	delay := s.bindNonceTTL
	if durable {
		delay = s.toolsLossGrace
	}
	var timer *time.Timer
	s.watchCallbacks++
	timer = time.AfterFunc(delay, func() {
		s.mu.Lock()
		s.checkHostedProxyLocked(launch, timer)
	})
	launch.watch = timer
}

func (s *HostedService) checkHostedProxyLocked(launch *hostedLaunchRecord, timer *time.Timer) {
	defer func() {
		s.mu.Lock()
		s.finishWatchLocked()
		s.mu.Unlock()
	}()
	if s.launches[launch.sessionID] != launch || launch.watch != timer {
		s.mu.Unlock()
		return
	}
	launch.watch = nil
	released := s.reapProxiesLocked(launch)
	deliver := s.checkProxyLossLocked(launch)
	s.mu.Unlock()
	s.releaseProjectionCaches(released)
	if deliver != nil {
		deliver()
	}
}

// The bind list contains only live, unexpired proxies and timely receipts after reapProxiesLocked.
func (s *HostedService) checkProxyLossLocked(launch *hostedLaunchRecord) func() {
	if s.toolsLost == nil {
		if !launch.established && !launch.projectionFailed {
			loss, cancel := context.WithCancel(launch.lossBase)
			launch.cancelLoss = cancel
			launch.projectionFailed = true
			launch.readiness.notify(nil)
			return func() {
				defer cancel()
				s.projectionFailed(loss, launch.sessionID)
			}
		}
		if s.hasDisconnectedProxyLocked(launch) {
			s.watchHostedProxyLocked(launch)
		}
		return nil
	}
	now := s.now().UTC()
	switch {
	case launch.established || (!launch.everReady && launch.expiresAt.After(now)):
		launch.toolsMissingAt = time.Time{}
		if launch.readyBindID == "" || s.hasDisconnectedProxyLocked(launch) {
			s.watchHostedProxyLocked(launch)
		}
	case launch.toolsMissingAt.IsZero():
		launch.toolsMissingAt = now
		s.watchHostedProxyLocked(launch)
	case now.Sub(launch.toolsMissingAt) < s.toolsLossGrace:
		s.watchHostedProxyLocked(launch)
	default:
		loss, cancel := s.beginToolsReportLocked(launch)
		report := launch.toolsReport
		return func() {
			defer cancel()
			if !s.deliverToolsLoss(loss, launch.sessionID) {
				s.resumeToolsWatch(launch, report)
			}
		}
	}
	return nil
}
