package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

func (m *Manager) countPages(a Actor, out *StatusResult) {
	cfg := m.liveConfig()
	profileWide := a.WorkspaceID == "" && a.Kind != ActorApp
	out.Limit = cfg.WorkspaceTabs
	if profileWide {
		out.Limit = cfg.MaxTabs
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tabs {
		if !t.slotDeferred && t.owner.ProfileID == a.ProfileID && (profileWide || t.same(a)) {
			out.Awake++
			if t.ready {
				out.ActiveTabs++
			}
		}
	}
	for id, d := range m.dormant {
		if m.tabs[id] == nil && !d.closing && d.profile == a.ProfileID && (profileWide || d.listed(a)) {
			out.Asleep++
		}
	}
}

// A close removes the tab immediately. Its unloading page still holds a slot
// until the driver confirms the stop or its process exits.
func (m *Manager) capacityLocked(a Actor) error {
	workspace, total := 0, len(m.tabs)
	own := []string{}
	for _, t := range m.tabs {
		if t.slotDeferred {
			total--
			continue
		}
		if !t.same(a) {
			continue
		}
		workspace++
		if ownsOrigin(a, t.info.Origin) {
			own = append(own, t.id)
		}
	}
	for key, u := range m.unloads {
		if m.tabs[key.id] == u.tab {
			continue
		}
		if u.failed {
			select {
			case <-u.processDone:
				delete(m.unloads, key)
				continue
			default:
			}
		}
		total++
		if u.tab.same(a) {
			workspace++
		}
	}
	cfg := m.liveConfig()
	if workspace < cfg.WorkspaceTabs && total < cfg.MaxTabs {
		return nil
	}
	slices.Sort(own)
	err := &Error{Code: ErrorCodeTabLimitReached, OwnTabIDs: own}
	if workspace >= cfg.WorkspaceTabs {
		err.Limit, err.Scope, err.Awake = cfg.WorkspaceTabs, "workspace", &workspace
		err.Message = fmt.Sprintf(
			"%d of %d tabs are awake in this workspace and none can sleep.",
			workspace,
			cfg.WorkspaceTabs,
		)
	} else {
		err.Limit, err.Scope = cfg.MaxTabs, "daemon"
		err.Message = fmt.Sprintf("The daemon has reached its limit of %d awake tabs.", cfg.MaxTabs)
	}
	err.Message += " Close your own tabs with browser_close {\"mine\": true}, then try again."
	return err
}

// The caller enters and leaves with Manager.mu held. A successful stop and
// the next reservation share the same critical section.
func (m *Manager) makeRoomLocked(ctx context.Context, next *liveTab, reuse, restore bool) (*tabMatch, error) {
	attempted := make(map[pageKey]bool)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		current, err := m.reserveLocked(next, reuse, restore)
		if !errors.Is(err, &Error{Code: ErrorCodeTabLimitReached}) {
			return current, err
		}
		now := time.Now()
		victim := m.victimLocked(next, attempted, now)
		if victim == nil {
			return nil, err
		}
		attempted[victim.pageKey()] = true
		if err := m.unloadLocked(ctx, victim, sleepLimit, now); err != nil {
			slog.WarnContext(ctx, "Cannot unload the browser page.", fieldTabID, victim.id, "error", err)
		}
	}
}

func (m *Manager) victimLocked(next *liveTab, attempted map[pageKey]bool, now time.Time) *liveTab {
	var best *liveTab
	for _, t := range m.tabs {
		if !t.same(next.owner) || t.profile.Ephemeral || t.id == next.info.OpenerTabID ||
			attempted[t.pageKey()] || !m.canSleepLocked(t, now) {
			continue
		}
		if _, dependent := t.driver.(*popupPage); dependent {
			continue
		}
		if best == nil || earlierVictim(t, best) {
			best = t
		}
	}
	return best
}

func earlierVictim(t, other *liveTab) bool {
	left, right := t.info.Origin.CreatorKind == ActorAgent, other.info.Origin.CreatorKind == ActorAgent
	if left != right {
		return left
	}
	if !t.activity.Equal(other.activity) {
		return t.activity.Before(other.activity)
	}
	return t.id < other.id
}
