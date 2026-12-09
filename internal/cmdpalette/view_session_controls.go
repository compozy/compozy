package cmdpalette

import "time"

type hiddenViewSession struct {
	timer *time.Timer
}

func (s *viewSession) controlEvent(handler string) string {
	switch handler {
	case ViewEventResync:
		if s.resync {
			return handler
		}
	case ViewEventVisibility:
		if s.resync || s.hiddenTimeout > 0 {
			return handler
		}
	}
	return ""
}

func validViewVisibility(args []any) bool {
	if len(args) != 1 {
		return false
	}
	_, ok := args[0].(bool)
	return ok
}

func (s *Service) applyViewControlEventLocked(session *viewSession, control string, event ViewEvent) {
	switch control {
	case ViewEventResync:
		session.resyncGeneration = event.Generation
	case ViewEventVisibility:
		if visible, ok := event.Args[0].(bool); ok {
			s.setViewVisibilityLocked(session, visible)
		}
	}
}

func (s *Service) setViewVisibilityLocked(session *viewSession, visible bool) {
	if visible {
		if session.hidden != nil {
			session.hidden.timer.Stop()
			session.hidden = nil
		}
		return
	}
	if session.hiddenTimeout <= 0 || session.hidden != nil {
		return
	}
	hidden := &hiddenViewSession{}
	hidden.timer = time.AfterFunc(session.hiddenTimeout, func() {
		s.expireHiddenViewSession(session, hidden)
	})
	session.hidden = hidden
}

func (s *Service) expireHiddenViewSession(session *viewSession, hidden *hiddenViewSession) {
	s.viewSessionMu.Lock()
	if s.viewSessions[session.id] != session || session.hidden != hidden {
		s.viewSessionMu.Unlock()
		return
	}
	delete(s.viewSessions, session.id)
	cancelViewSessionLocked(session)
	s.viewSessionMu.Unlock()
	if err := s.finishViewSessionClose(session, "view_hidden"); err != nil {
		s.logger.Warn("cmd palette hidden view close failed", "view_session", session.id, "error", err)
	}
}
