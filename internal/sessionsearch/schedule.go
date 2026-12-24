package sessionsearch

import "time"

const (
	// The marks of one burst join into one read.
	markJoinDelay = 2 * time.Second
	// A long turn gives new finished messages before it settles.
	runningTurnInterval = 30 * time.Second
)

// schedule decides when a changed session is read. The caller gives the time and holds the lock.
type schedule struct {
	join    time.Duration
	running time.Duration
	due     map[string]time.Time
	// unsaved holds marks that the database does not have yet.
	unsaved map[string]struct{}
}

func newSchedule(join, running time.Duration) schedule {
	return schedule{
		join: join, running: running,
		due: make(map[string]time.Time), unsaved: make(map[string]struct{}),
	}
}

// mark plans a read after the join delay. A mark never moves an earlier read to a later time, so
// constant activity cannot hold a session back.
func (s *schedule) mark(sessionID string, now time.Time) {
	s.unsaved[sessionID] = struct{}{}
	s.at(sessionID, now.Add(s.join))
}

// again plans the next read of a session whose turn still runs.
func (s *schedule) again(sessionID string, now time.Time) {
	s.at(sessionID, now.Add(s.running))
}

func (s *schedule) at(sessionID string, due time.Time) {
	if current, ok := s.due[sessionID]; !ok || due.Before(current) {
		s.due[sessionID] = due
	}
}

func (s *schedule) forget(sessionID string) {
	delete(s.due, sessionID)
	delete(s.unsaved, sessionID)
}

// take removes and returns the session that waits longest, when its time came.
func (s *schedule) take(now time.Time) (string, bool) {
	sessionID, due, ok := s.earliest()
	if !ok || due.After(now) {
		return "", false
	}
	delete(s.due, sessionID)
	return sessionID, true
}

// wait returns the time until the next read, and false when no session is marked.
func (s *schedule) wait(now time.Time) (time.Duration, bool) {
	_, due, ok := s.earliest()
	if !ok {
		return 0, false
	}
	return max(0, due.Sub(now)), true
}

func (s *schedule) earliest() (sessionID string, due time.Time, ok bool) {
	for id, at := range s.due {
		if !ok || at.Before(due) || (at.Equal(due) && id < sessionID) {
			sessionID, due, ok = id, at, true
		}
	}
	return sessionID, due, ok
}

func (s *schedule) takeUnsaved() []string {
	if len(s.unsaved) == 0 {
		return nil
	}
	sessionIDs := make([]string, 0, len(s.unsaved))
	for id := range s.unsaved {
		sessionIDs = append(sessionIDs, id)
	}
	clear(s.unsaved)
	return sessionIDs
}
