package browser

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
)

// Read creator state in batches. The creator can differ from the anchor or
// the actor that woke the current page.
func (m *Manager) refreshFinishTimes(ctx context.Context, now time.Time, only *SessionScope) error {
	if m.cfg.Sessions == nil {
		return nil
	}
	seq, byScope := m.finishReaders(only)
	var issues error
	for s, pages := range byScope {
		facts, err := m.cfg.Sessions.Describe(ctx, s, slices.Sorted(maps.Keys(pages)))
		if err != nil {
			issues = errors.Join(issues, err)
			continue
		}
		m.mu.Lock()
		for id, tabs := range pages {
			for _, t := range tabs {
				if m.tabs[t.id] == t && t.finishRead == seq {
					t.finishPending = false
					t.refreshFinished(now, facts[id])
				}
			}
		}
		m.mu.Unlock()
	}
	return issues
}

func (m *Manager) finishReaders(only *SessionScope) (uint64, map[SessionScope]map[string][]*liveTab) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.finishSeq++
	seq := m.finishSeq
	byScope := make(map[SessionScope]map[string][]*liveTab)
	for _, t := range m.tabs {
		s := actorScope(t.owner)
		if !t.ready || only != nil && s != *only || t.info.Origin == nil || t.info.Origin.SessionID == "" {
			continue
		}
		if byScope[s] == nil {
			byScope[s] = make(map[string][]*liveTab)
		}
		t.finishRead = seq
		t.finishPending = true
		id := t.info.Origin.SessionID
		byScope[s][id] = append(byScope[s][id], t)
	}
	return seq, byScope
}

func (t *liveTab) refreshFinished(now time.Time, fact SessionFact) {
	switch {
	case fact.Archived:
		t.finishedAt = now
		t.creatorArchived = true
	case !fact.Finished:
		t.finishedAt = time.Time{}
		t.creatorArchived = false
	case t.finishedAt.IsZero() || t.creatorArchived:
		t.finishedAt = now
		t.creatorArchived = false
	}
}

func (t *liveTab) due(now time.Time, cfg LiveConfig) string {
	switch {
	case !t.finishPending && t.creatorArchived:
		return "archive"
	case !t.finishPending && !t.finishedAt.IsZero() && now.Sub(t.finishedAt) >= cfg.FinishedTimeout:
		return sleepFinished
	case cfg.IdleTimeout > 0 && now.Sub(t.activity) >= cfg.IdleTimeout:
		return sleepIdle
	default:
		return ""
	}
}

func (m *Manager) sweepPages(ctx context.Context, now time.Time, only *SessionScope) error {
	issues := m.refreshFinishTimes(ctx, now, only)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range slices.Sorted(maps.Keys(m.tabs)) {
		if err := ctx.Err(); err != nil {
			return errors.Join(issues, err)
		}
		t := m.tabs[id]
		if t == nil || only != nil && actorScope(t.owner) != *only {
			continue
		}
		cause := t.due(now, m.liveConfig())
		if cause == "" || !m.canSleepLocked(t, now) {
			continue
		}
		_, dependent := t.driver.(*popupPage)
		if t.profile.Ephemeral || dependent {
			err := m.closeTabLocked(ctx, t, CloseIdle)
			m.mu.Lock()
			issues = errors.Join(issues, err)
			continue
		}
		issues = errors.Join(issues, m.unloadLocked(ctx, t, cause, now))
	}
	return issues
}
