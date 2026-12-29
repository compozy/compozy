package mcp

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type hostedToolsReport struct {
	cancel context.CancelFunc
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
	ctx, cancel := context.WithTimeout(context.Background(), s.toolsReportTimeout)
	report := &hostedToolsReport{cancel: cancel}
	launch.toolsReport = report
	// Hold the launch lock only during the durable commit. Recovery cannot invalidate an authorized commit.
	ctx = store.ContextWithMutationCommitGuard(ctx, func(context.Context) (func(), error) {
		s.mu.Lock()
		if s.launches[launch.sessionID] != launch || launch.toolsReport != report {
			s.mu.Unlock()
			return nil, context.Canceled
		}
		return s.mu.Unlock, nil
	})
	return ctx, cancel
}

func (s *HostedService) checkHostedTools(launch *hostedLaunchRecord) {
	s.mu.Lock()
	if s.launches[launch.sessionID] != launch {
		s.mu.Unlock()
		return
	}
	var released []string
	for _, id := range [...]string{launch.bindID, launch.overlapBindID} {
		if record := s.binds[id]; record != nil && !s.peerAlive(record.peer.PID) {
			s.detachBindLocked(record)
			released = append(released, id)
		}
	}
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
		if reportCtx.Err() == nil {
			s.toolsLost(reportCtx, launch.sessionID)
		}
	}
}
