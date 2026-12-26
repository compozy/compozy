package session

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func (s *promptActivitySupervisor) recordWaitingHeartbeat(now time.Time, detail string) {
	if s == nil || s.manager == nil || s.session == nil {
		return
	}
	if now.IsZero() {
		now = s.now()
	}
	processUnhealthy := s.handleUnhealthyProcess(now, true)
	if processUnhealthy {
		return
	}
	s.mu.Lock()
	s.unhealthy = false
	s.unhealthyWarned = false
	s.activity.TurnID = s.turnID
	s.activity.TurnSource = string(s.turnSource)
	s.activity.TurnStartedAt = timePtr(s.startedAt)
	if s.activity.LastActivityAt == nil || s.activity.LastActivityAt.IsZero() {
		startedAt := s.startedAt.UTC()
		s.activity.LastActivityAt = &startedAt
	}
	s.activity.LastActivityKind = runtimeActivityKindAgentWaiting
	s.activity.LastActivityDetail = strings.TrimSpace(detail)
	s.activity.IdleSeconds = store.SessionActivityIdleSeconds(&s.activity, now)
	activity := *store.CloneSessionActivityMeta(&s.activity)
	lastActivityAt := time.Time{}
	if s.activity.LastActivityAt != nil {
		lastActivityAt = s.activity.LastActivityAt.UTC()
	}
	s.mu.Unlock()

	stallState, stallReason := s.session.observeRuntimeActivity(activity, now)
	if err := s.manager.persistSessionMetadataOnly(s.session); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime heartbeat failed", "turn_id", s.turnID, "error", err)
	}
	if _, err := s.manager.persistSessionPromptActivity(s.ctx, s.session, lastActivityAt); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime heartbeat health failed", "turn_id", s.turnID, "error", err)
	}
	if stallState == store.SessionStallStateDetected {
		s.emitRecoveredMarkerIfNeeded(stallReason)
	}
}

func (s *promptActivitySupervisor) touchWithTool(
	now time.Time,
	kind string,
	detail string,
	currentTool string,
	toolCallID string,
	clearTool bool,
) {
	if s == nil || s.manager == nil || s.session == nil {
		return
	}
	if now.IsZero() {
		now = s.now()
	}
	processUnhealthy := s.handleUnhealthyProcess(now, kind == runtimeActivityKindAgentWaiting)
	if processUnhealthy && kind == runtimeActivityKindAgentWaiting {
		return
	}
	s.mu.Lock()
	s.unhealthy = false
	s.unhealthyWarned = false
	s.activity.TurnID = s.turnID
	s.activity.TurnSource = string(s.turnSource)
	s.activity.TurnStartedAt = timePtr(s.startedAt)
	previousKind := s.activity.LastActivityKind
	lastActivityAt := now.UTC()
	s.activity.LastActivityAt = &lastActivityAt
	s.activity.LastActivityKind = strings.TrimSpace(kind)
	s.activity.LastActivityDetail = strings.TrimSpace(detail)
	if clearTool {
		s.activity.CurrentTool = ""
		s.activity.ToolCallID = ""
	}
	if strings.TrimSpace(currentTool) != "" {
		s.activity.CurrentTool = strings.TrimSpace(currentTool)
	}
	if strings.TrimSpace(toolCallID) != "" {
		s.activity.ToolCallID = strings.TrimSpace(toolCallID)
	}
	s.activity.IdleSeconds = 0
	save := s.shouldSaveActivityLocked(now, previousKind, kind, currentTool, toolCallID, clearTool)
	if save {
		s.lastStreamSave = now
	}
	activity := *store.CloneSessionActivityMeta(&s.activity)
	s.mu.Unlock()

	if kind != runtimeActivityKindPromptStarted && kind != runtimeActivityKindAgentWaiting {
		s.manager.recordWorkProgress(s.session, now)
	}
	stallState, stallReason := s.session.observeRuntimeActivity(activity, now)
	if save || stallState == store.SessionStallStateDetected {
		if err := s.manager.persistSessionMetadataOnly(s.session); err != nil {
			s.mu.Lock()
			s.lastStreamSave = time.Time{}
			s.mu.Unlock()
			s.manager.sessionLogger(s.session).
				Warn("session: persist runtime activity failed", "turn_id", s.turnID, "error", err)
		}
	}
	if _, err := s.manager.persistSessionPromptActivity(s.ctx, s.session, lastActivityAt); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime activity health failed", "turn_id", s.turnID, "error", err)
	}
	if stallState == store.SessionStallStateDetected {
		s.emitRecoveredMarkerIfNeeded(stallReason)
	}
}

// Every fragment reaches the event database and live watchdog. Only repeated prose snapshots
// may wait for the next one-second boundary. Tool transitions and terminal states stay durable.
func (s *promptActivitySupervisor) shouldSaveActivityLocked(
	now time.Time, previousKind, kind, currentTool, toolCallID string, clearTool bool,
) bool {
	streaming := kind == acp.EventTypeAgentMessage || kind == acp.EventTypeThought
	return !streaming || previousKind != kind || clearTool || currentTool != "" || toolCallID != "" ||
		s.lastStreamSave.IsZero() || now.Before(s.lastStreamSave) || now.Sub(s.lastStreamSave) >= time.Second
}
