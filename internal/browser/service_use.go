package browser

import (
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// Manager.mu protects use counters and timer ownership. A new action can
// supersede a pending expiry even after its timer callback starts.
type agentActivity struct {
	calls, waits int
	tail         *time.Timer
}

func (t *liveTab) useLocked() AgentUse {
	var out AgentUse
	for _, id := range slices.Sorted(maps.Keys(t.agents)) {
		use := t.agents[id]
		ref := AgentRef{SessionID: id}
		if use.waits > 0 {
			out.Waiting = append(out.Waiting, ref)
		}
		if use.calls > 0 || use.tail != nil {
			out.Acting = append(out.Acting, ref)
		}
	}
	return out
}

// A nil release means that native close already owns this page. New agent
// work cannot protect a document after the desktop can destroy it.
func (m *Manager) trackUse(a Actor, id, op string, raw []byte) func() {
	var wait WaitRequest
	waiting := op == opWait && json.Unmarshal(raw, &wait) == nil && wait.ControlAvailable
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[id]
	if t == nil || !t.ready || !t.same(a) {
		return func() {}
	}
	if t.windowCloseCommitted() {
		return nil
	}
	if t.agents == nil {
		t.agents = make(map[string]*agentActivity)
	}
	activity := t.agents[a.ID]
	if activity == nil {
		activity = &agentActivity{}
		t.agents[a.ID] = activity
	}
	wasActing := activity.calls > 0 || activity.tail != nil
	if activity.tail != nil {
		activity.tail.Stop()
		activity.tail = nil
	}
	if waiting {
		activity.waits++
	} else {
		activity.calls++
	}
	if waiting || !wasActing {
		m.publishCatalog(catalogUpsert(a, id, t.info.HomeSessionID))
	}
	return func() { m.finishUse(t, a, activity, waiting) }
}

func (m *Manager) finishUse(t *liveTab, a Actor, activity *agentActivity, waiting bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tabs[t.id] != t || t.agents[a.ID] != activity {
		return
	}
	if waiting {
		activity.waits--
		if activity.waits == 0 && activity.calls == 0 && activity.tail == nil {
			delete(t.agents, a.ID)
		}
		m.publishCatalog(catalogUpsert(a, t.id, t.info.HomeSessionID))
		return
	}
	activity.calls--
	if activity.calls != 0 {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(3*time.Second, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.tabs[t.id] != t || activity.tail != timer || t.agents[a.ID] != activity {
			return
		}
		activity.tail = nil
		if activity.waits == 0 {
			delete(t.agents, a.ID)
		}
		m.publishCatalogNow(catalogUpsert(a, t.id, t.info.HomeSessionID))
	})
	activity.tail = timer
}

func (t *liveTab) stopActivity() {
	if t.manager == nil {
		return
	}
	t.manager.mu.Lock()
	defer t.manager.mu.Unlock()
	for _, activity := range t.agents {
		if activity.tail != nil {
			activity.tail.Stop()
		}
	}
	t.agents = nil
}
