package mcp

import (
	"context"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type hostedToolsReport struct {
	cancel context.CancelFunc
	commit sync.Mutex
}

const (
	defaultHostedToolsLossGrace     = 2 * time.Second
	defaultHostedToolsReportTimeout = 2 * time.Second
)

func (s *HostedService) watchHostedToolsLocked(launch *hostedLaunchRecord) {
	launch.toolsMissingAt = time.Time{}
	launch.cancelToolsReport()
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
	ctx = store.ContextWithMutationCommitGuard(ctx, func(context.Context) (func(), error) {
		report.commit.Lock()
		s.mu.Lock()
		current := s.launches[launch.sessionID] == launch && launch.toolsReport == report
		s.mu.Unlock()
		if !current {
			report.commit.Unlock()
			return nil, context.Canceled
		}
		return report.commit.Unlock, nil
	})
	return ctx, cancel
}

// lockToolsTransition waits for the current report without delaying other launches.
func (s *HostedService) lockToolsTransition(sessionID string) func() {
	for {
		s.mu.Lock()
		launch := s.launches[sessionID]
		if launch == nil || launch.toolsReport == nil {
			return s.mu.Unlock
		}
		report := launch.toolsReport
		s.mu.Unlock()
		report.commit.Lock()
		s.mu.Lock()
		if s.launches[sessionID] == launch && launch.toolsReport == report {
			return func() {
				s.mu.Unlock()
				report.commit.Unlock()
			}
		}
		s.mu.Unlock()
		report.commit.Unlock()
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
	case bind != nil && bind.ready:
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
