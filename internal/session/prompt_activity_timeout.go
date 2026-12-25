package session

import (
	"context"

	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/transcript"
)

func (s *promptActivitySupervisor) handlePromptDeadline(now time.Time) {
	if s == nil || s.session == nil || s.manager == nil {
		return
	}
	if s.promptDeadlineWarningDelivered() {
		return
	}

	warning, ok := s.promptDeadlineWarningEvent(now)
	if !ok {
		return
	}
	ack := s.preparePromptDeadlineWarning(warning)
	s.recordRuntimeTimeout(now, store.SessionStallReasonPromptDeadlineExceeded)
	s.emitPreparedRuntimeEvent(warning)
	s.waitForPromptDeadlineWarningAck(ack)
	if s.turnEnded() {
		return
	}
	s.cancelPromptAfterRuntimeTimeout()
	s.stopSessionAfterRuntimeTimeout(store.SessionStallReasonPromptDeadlineExceeded)
}

func (s *promptActivitySupervisor) recordRuntimeTimeout(now time.Time, stopDetail string) {
	if s == nil || s.session == nil || s.manager == nil {
		return
	}
	s.session.markRuntimeStalled(stopDetail, now)
	if err := s.manager.persistSessionMetadataOnly(s.session); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime timeout stall failed", "turn_id", s.turnID, "error", err)
	}
	if _, err := s.manager.persistSessionPromptActivity(s.ctx, s.session, now); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime timeout health failed", "turn_id", s.turnID, "error", err)
	}
	s.manager.emitTranscriptMarker(
		s.ctx,
		s.session,
		s.turnID,
		transcript.MarkerPromptTimeout,
		"Runtime activity timed out.",
		map[string]any{runtimeActivityEvidenceStallReason: stopDetail},
	)
}

func (s *promptActivitySupervisor) cancelPromptAfterRuntimeTimeout() {
	if s == nil || s.session == nil || s.manager == nil {
		return
	}
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), s.config.TimeoutCancelGrace)
	_, cancelErr := s.manager.CancelPromptWithCause(cancelCtx, s.session.ID, PromptCancelSyntheticAdmission)
	cancel()
	if cancelErr != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: cancel prompt after runtime timeout failed", "turn_id", s.turnID, "error", cancelErr)
	}
}

func (s *promptActivitySupervisor) stopSessionAfterRuntimeTimeout(stopDetail string) {
	if s == nil || s.session == nil || s.manager == nil {
		return
	}
	timer := time.NewTimer(s.config.TimeoutCancelGrace)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
			goto forceStop
		case <-ticker.C:
			if !s.session.IsPrompting() {
				return
			}
		}
	}

forceStop:
	if s.turnEnded() || !s.session.IsPrompting() {
		return
	}

	stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(s.ctx), s.timeoutStopDeadline())
	defer stopCancel()
	if err := s.manager.StopWithCause(
		stopCtx,
		s.session.ID,
		CauseTimeout,
		stopDetail,
	); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: stop session after runtime timeout failed", "turn_id", s.turnID, "error", err)
	}
}

// turnEnded reports whether the pump finished the turn. It cancels the supervisor only then, and it
// keeps the prompt slot until the supervisor returns, so a wait on IsPrompting cannot see the end.
func (s *promptActivitySupervisor) turnEnded() bool {
	return s.ctx.Err() != nil
}

func (s *promptActivitySupervisor) timeoutStopDeadline() time.Duration {
	if s == nil || s.config.TimeoutCancelGrace <= 0 {
		return compozyconfig.DefaultSessionSupervisionConfig().TimeoutCancelGrace
	}
	if s.config.TimeoutCancelGrace < defaultLifecycleTimeout {
		return defaultLifecycleTimeout
	}
	return s.config.TimeoutCancelGrace
}

func (s *promptActivitySupervisor) touch(now time.Time, kind string, detail string) {
	s.touchWithTool(now, kind, detail, "", "", false)
}
