package mcp

import (
	"context"
	"time"
)

// Allow an ordinary proxy restart to reconnect before reporting the loss.
const hostedToolsLossGrace = 2 * time.Second

func (s *HostedService) watchHostedToolsLocked(launch *hostedLaunchRecord) {
	launch.toolsMissingAt = time.Time{}
	if s.toolsLost == nil || launch.toolsWatch != nil {
		return
	}
	launch.toolsWatch = time.AfterFunc(hostedToolsLossGrace, func() { s.checkHostedTools(launch) })
}

func (launch *hostedLaunchRecord) stopToolsWatch() {
	if launch.toolsWatch != nil {
		launch.toolsWatch.Stop()
		launch.toolsWatch = nil
	}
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
		lost = now.Sub(launch.toolsMissingAt) >= hostedToolsLossGrace
	}
	if lost {
		launch.toolsWatch = nil
	} else {
		launch.toolsWatch.Reset(hostedToolsLossGrace)
	}
	s.mu.Unlock()
	s.releaseProjectionCaches(released)
	if lost {
		ctx, cancel := context.WithTimeout(context.Background(), hostedToolsLossGrace)
		defer cancel()
		s.toolsLost(ctx, launch.sessionID)
	}
}
