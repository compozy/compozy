package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type hostedToolsReport struct {
	cancel             context.CancelFunc
	commitDone         chan struct{} // HostedService.mu guards this field and releaseAfterCommit.
	releaseAfterCommit bool
}

const (
	defaultHostedToolsLossGrace     = 2 * time.Second
	defaultHostedToolsReportTimeout = 2 * time.Second
)

// WatchHostedToolsStartup observes an optional bind through its initial window.
func (s *HostedService) WatchHostedToolsStartup(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	launch := s.launches[sessionID]
	if launch == nil || !launch.armed || launch.toolsReport != nil || launch.failureReported {
		return
	}
	s.startHostedToolsWatchLocked(launch)
}

func (s *HostedService) watchHostedToolsLocked(launch *hostedLaunchRecord) {
	launch.toolsMissingAt = time.Time{}
	launch.cancelToolsReport()
	s.startHostedToolsWatchLocked(launch)
}

func (s *HostedService) startHostedToolsWatchLocked(launch *hostedLaunchRecord) {
	if s.toolsLost == nil || launch.toolsWatch != nil {
		return
	}
	launch.toolsWatch = time.AfterFunc(s.toolsLossGrace, func() { s.checkHostedTools(launch) })
}

func (launch *hostedLaunchRecord) stopToolsWatch() {
	launch.cancelToolsReport()
	if launch.toolsWatch != nil {
		launch.toolsWatch.Stop()
		launch.toolsWatch = nil
	}
}

func (launch *hostedLaunchRecord) cancelToolsReport() {
	if launch.toolsReport != nil {
		launch.toolsReport.cancel()
		launch.toolsReport = nil
	}
}

func (s *HostedService) beginToolsReportLocked(launch *hostedLaunchRecord) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	report := &hostedToolsReport{cancel: cancel}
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
	report.commitDone = make(chan struct{})
	return func() { s.finishToolsReportCommit(launch, report) }, nil
}

func (s *HostedService) finishToolsReportCommit(launch *hostedLaunchRecord, report *hostedToolsReport) {
	s.mu.Lock()
	var released []string
	if report.releaseAfterCommit {
		released = s.removeHostedLaunchLocked(launch)
	}
	close(report.commitDone)
	report.commitDone = nil
	s.mu.Unlock()
	s.releaseProjectionCaches(released)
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

func (s *HostedService) checkHostedTools(launch *hostedLaunchRecord) {
	s.mu.Lock()
	if s.launches[launch.sessionID] != launch {
		s.mu.Unlock()
		return
	}
	released := s.detachExitedBindsLocked(launch, false)
	bind := s.preferredBindLocked(launch)
	now := s.now().UTC()
	lost := false
	switch {
	case bind != nil && (bind.ready || !bind.projectionFailed && now.Before(bind.initialDeadline)),
		s.hasPendingBindReceiptLocked(launch),
		!launch.everBound && now.Before(launch.expiresAt):
		launch.toolsMissingAt = time.Time{}
	case launch.toolsMissingAt.IsZero():
		launch.toolsMissingAt = now
	default:
		lost = now.Sub(launch.toolsMissingAt) >= s.toolsLossGrace
	}
	var reportCtx context.Context
	var cancel context.CancelFunc
	if lost {
		launch.toolsWatch = nil
		reportCtx, cancel = s.beginToolsReportLocked(launch)
	} else {
		launch.toolsWatch.Reset(s.toolsLossGrace)
	}
	s.mu.Unlock()
	s.releaseProjectionCaches(released)
	if lost {
		defer cancel()
		s.deliverToolsLoss(reportCtx, launch.sessionID)
	}
}

func (s *HostedService) deliverToolsLoss(ctx context.Context, sessionID string) {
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
			return
		}
		if ctx.Err() == nil && s.logger != nil {
			s.logger.Warn("mcp: record unavailable tools", "session_id", sessionID, "error", err)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(2*backoff, max(s.toolsLossGrace, s.bindNonceTTL))
	}
}
