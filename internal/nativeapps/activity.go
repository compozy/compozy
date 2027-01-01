package nativeapps

import (
	"cmp"
	"slices"
	"time"
)

const activityIdle = 15 * time.Second

// SetActivityObserver installs a nonblocking catalog wake. The receiver reads status separately.
func (s *Service) SetActivityObserver(notify func(string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notify = notify
	if notify == nil {
		s.clearActivityLocked()
	} else {
		s.refreshActivityLocked()
	}
}

func (s *Service) changedLocked(sessionID string) {
	if s.notify != nil {
		s.notify(sessionID)
	}
}

func (s *Service) clearActivityLocked() {
	if s.activityTimer != nil {
		s.activityTimer.Stop()
		s.activityTimer = nil
	}
	if s.active != nil {
		s.changedLocked(s.active.SessionID)
		s.active = nil
	}
}

// PromptRunChanged keeps the stop notice until the next run, even if that run never uses an app.
func (s *Service) PromptRunChanged(sessionID, runID string, active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[sessionID]
	if !ok || active && run.id == runID || !active && run.id != runID {
		return
	}
	s.retireLocked(sessionID, !active && run.stopped)
}

func (s *Service) retireLocked(id string, keepStop bool) {
	if s.active != nil && s.active.SessionID == id {
		s.clearActivityLocked()
	}
	if s.latest != nil && s.latest.scope.SessionID == id {
		s.latest = nil
	}
	if !keepStop {
		if s.runs[id].stopped {
			s.changedLocked(id)
		}
		delete(s.runs, id)
	}
}

func (s *Service) beginActivityLocked(a Scope, op string, in Input, apps []App) {
	if a.Operator || s.stoppedLocked(a) || !isWrite(op) && op != OpSnapshot {
		return
	}
	next := Activity{AgentName: a.AgentName, SessionID: a.SessionID, WorkspaceID: a.WorkspaceID,
		AppID: in.AppID, Waiting: time.Since(s.lastInput) < s.config().OperatorQuiet}
	for _, app := range apps {
		if app.AppID == in.AppID {
			next.DisplayName = app.DisplayName
			break
		}
	}
	if s.active != nil && s.active.SessionID != next.SessionID {
		s.clearActivityLocked()
	}
	if s.active == nil || *s.active != next {
		s.active = &next
		s.changedLocked(a.SessionID)
	}
	// An exchange can take longer than the idle interval. Start the interval when the driver replies.
	s.activityUntil = time.Time{}
	s.refreshActivityLocked()
}

func (s *Service) finishActivityLocked(a Scope) {
	if !a.Operator && s.active != nil && s.active.SessionID == a.SessionID && s.currentRunLocked(a) {
		s.activityUntil = time.Now().Add(activityIdle)
		s.refreshActivityLocked()
	}
}

func (s *Service) refreshActivityLocked() {
	if s.active == nil {
		return
	}
	if s.activityTimer != nil {
		s.activityTimer.Stop()
		s.activityTimer = nil
	}
	next := s.activityUntil
	now := time.Now()
	if !next.IsZero() && !now.Before(next) {
		s.clearActivityLocked()
		return
	}
	quiet := s.lastInput.Add(s.config().OperatorQuiet)
	waiting := now.Before(quiet)
	if waiting != s.active.Waiting {
		s.active.Waiting = waiting
		s.changedLocked(s.active.SessionID)
	}
	if waiting && (next.IsZero() || quiet.Before(next)) {
		next = quiet
	}
	if !next.IsZero() && s.notify != nil {
		s.activityTimer = time.AfterFunc(next.Sub(now), func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.refreshActivityLocked()
		})
	}
}

func (s *Service) operatorStatusLocked(profile string, status *Status) {
	if s.active != nil && s.runs[s.active.SessionID].profileID == profile {
		if !s.activityUntil.IsZero() && !time.Now().Before(s.activityUntil) {
			s.clearActivityLocked()
		} else {
			item := *s.active
			item.Waiting = time.Since(s.lastInput) < s.config().OperatorQuiet
			status.Active = &item
		}
	}
	status.Stopped = []StoppedRun{}
	for _, run := range s.runs {
		if run.stopped && run.profileID == profile {
			status.Stopped = append(status.Stopped, run.owner)
		}
	}
	slices.SortFunc(status.Stopped, func(a, b StoppedRun) int { return cmp.Compare(a.SessionID, b.SessionID) })
}
