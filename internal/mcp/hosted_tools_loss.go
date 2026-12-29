package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type hostedToolsReport struct {
	cancel             context.CancelFunc
	canceled           <-chan struct{}
	commitDone         chan struct{} // HostedService.mu guards this field and releaseAfterCommit.
	releaseAfterCommit bool
}

const (
	defaultHostedToolsLossGrace     = 2 * time.Second
	defaultHostedToolsReportTimeout = 2 * time.Second
)

// DeferHostedToolsStartup lets startup continue when an optional proxy has not started.
func (s *HostedService) DeferHostedToolsStartup(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	launch := s.launches[sessionID]
	if launch == nil {
		return true
	}
	if launch.everBound {
		return false
	}
	if launch.armed && launch.direct == nil && s.toolsLost != nil {
		launch.watchStartup = true
		s.watchHostedProxyLocked(launch)
	}
	return true
}

// CancelLaunch removes all hosted state for a failed session start.
func (s *HostedService) CancelLaunch(ctx context.Context, sessionID string) {
	s.ReleaseSession(ctx, sessionID)
}

// ReleaseSession removes hosted state for a stopped session. If the caller stops
// waiting during a marker commit, the commit guard releases that launch.
func (s *HostedService) ReleaseSession(ctx context.Context, sessionID string) {
	launch := s.launchRecord(strings.TrimSpace(sessionID))
	if launch == nil {
		return
	}
	unlock := s.lockToolsTransition(ctx, launch.sessionID, launch)
	if unlock == nil {
		s.mu.Lock()
		unlock = s.mu.Unlock
	}
	if s.launches[launch.sessionID] != launch {
		unlock()
		return
	}
	if report := launch.toolsReport; report != nil && report.commitDone != nil {
		report.releaseAfterCommit = true
		unlock()
		return
	}
	revoked := s.revokeLaunchLocked(launch.sessionID)
	unlock()
	s.releaseRevokedLaunch(revoked)
}

// Detach the old credentials under the same lock as the replacement. Only that launch owns these binds.
type revokedHostedLaunch struct {
	direct *hostedHTTPServer
	binds  []*hostedBindRecord
}

func (s *HostedService) revokeLaunchLocked(sessionID string) revokedHostedLaunch {
	var previous revokedHostedLaunch
	if launch := s.launches[sessionID]; launch != nil {
		s.stopWatchLocked(launch)
		launch.revoke()
		previous.direct = launch.direct
		delete(s.launches, sessionID)
	}
	for id, bind := range s.binds {
		if bind != nil && bind.sessionID == sessionID {
			delete(s.binds, id)
			previous.binds = append(previous.binds, bind)
		}
	}
	return previous
}

// The stream and tool handlers can still need the service lock while they exit.
func (s *HostedService) releaseRevokedLaunch(previous revokedHostedLaunch) {
	if previous.direct != nil {
		previous.direct.inflight.Wait()
	}
	ids := make([]string, 0, len(previous.binds))
	for _, record := range previous.binds {
		record.release()
		ids = append(ids, record.bindID)
	}
	s.releaseProjectionCaches(ids)
}

func (s *HostedService) beginToolsReportLocked(launch *hostedLaunchRecord) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(launch.lossBase)
	report := &hostedToolsReport{cancel: cancel, canceled: ctx.Done()}
	launch.toolsReport = report
	// Serialize this report's durable commit with recovery and launch removal.
	ctx = store.ContextWithMutationCommitGuard(ctx, func(ctx context.Context) (func(), error) {
		return s.startToolsReportCommit(ctx, launch, report)
	})
	return ctx, cancel
}

func (s *HostedService) startToolsReportCommit(
	ctx context.Context, launch *hostedLaunchRecord, report *hostedToolsReport,
) (func(), error) {
	unlock := s.lockToolsTransition(ctx, launch.sessionID, launch)
	if unlock == nil {
		return nil, fmt.Errorf("mcp: wait for hosted tools report commit: %w", ctx.Err())
	}
	defer unlock()
	if s.launches[launch.sessionID] != launch || launch.toolsReport != report {
		return nil, context.Canceled
	}
	select {
	case <-report.canceled:
		return nil, context.Canceled
	default:
	}
	report.commitDone = make(chan struct{})
	return func() { s.finishToolsReportCommit(launch, report) }, nil
}

func (s *HostedService) finishToolsReportCommit(launch *hostedLaunchRecord, report *hostedToolsReport) {
	s.mu.Lock()
	var revoked revokedHostedLaunch
	if report.releaseAfterCommit && s.launches[launch.sessionID] == launch {
		revoked = s.revokeLaunchLocked(launch.sessionID)
	}
	close(report.commitDone)
	report.commitDone = nil
	s.mu.Unlock()
	s.releaseRevokedLaunch(revoked)
}

// lockToolsTransition waits for the current report and returns nil if the wait is canceled.
// A non-nil target limits the wait to reports from that launch.
func (s *HostedService) lockToolsTransition(ctx context.Context, sessionID string, target *hostedLaunchRecord) func() {
	for {
		s.mu.Lock()
		launch := s.launches[sessionID]
		if launch == nil || launch.toolsReport == nil || (target != nil && launch != target) {
			return s.mu.Unlock
		}
		committed := launch.toolsReport.commitDone
		if committed == nil {
			return s.mu.Unlock
		}
		s.mu.Unlock()
		select {
		case <-committed:
		case <-ctx.Done():
			return nil
		}
	}
}

// A canceled report can restart loss tracking only after its commit guard releases.
func (s *HostedService) resumeToolsWatch(launch *hostedLaunchRecord, report *hostedToolsReport) {
	unlock := s.lockToolsTransition(context.WithoutCancel(launch.lossBase), launch.sessionID, launch)
	defer unlock()
	if s.launches[launch.sessionID] != launch || launch.toolsReport != report {
		return
	}
	launch.toolsReport = nil
	s.watchHostedProxyLocked(launch)
}

func (s *HostedService) deliverToolsLoss(ctx context.Context, sessionID string) bool {
	var deliver func(context.Context) error
	backoff := s.toolsLossGrace
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, s.toolsReportTimeout)
		var err error
		if deliver == nil {
			deliver, err = s.toolsLost(attempt, sessionID)
		}
		if err == nil && deliver != nil {
			err = deliver(attempt)
		}
		cancel()
		if err == nil {
			return true
		}
		if ctx.Err() == nil && s.logger != nil {
			s.logger.Warn("mcp: record unavailable tools", "session_id", sessionID, "error", err)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
		backoff = min(2*backoff, max(s.toolsLossGrace, s.bindNonceTTL))
	}
	return false
}
