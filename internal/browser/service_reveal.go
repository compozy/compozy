package browser

import (
	"context"
	"log/slog"
	"time"
)

func (m *Manager) Reveal(ctx context.Context, a Actor, event RevealEvent) error {
	if a.Kind != ActorAgent {
		return denied()
	}
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	m.mu.Lock()
	t := m.tabs[event.TabID]
	if t == nil || !t.ready || !t.same(a) || m.closed || m.removing[a.WorkspaceID] != "" {
		m.mu.Unlock()
		return missingTab()
	}
	home := t.snapshot().HomeSessionID
	m.mu.Unlock()
	if event.HomeSessionID != "" && home != event.HomeSessionID {
		return missingTab()
	}
	if home != "" && m.cfg.Sessions != nil {
		scope := SessionScope{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		facts, err := m.cfg.Sessions.Describe(ctx, scope, []string{home})
		if err != nil {
			return err
		}
		if fact, ok := facts[home]; !ok || fact.Archived {
			return missingTab()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.tabs[t.id] != t || !t.ready || m.closed || m.removing[a.WorkspaceID] != "" ||
		t.snapshot().HomeSessionID != home {
		return missingTab()
	}
	age := event.TurnAge
	if !a.TurnStartedAt.IsZero() {
		age = time.Since(a.TurnStartedAt)
	}
	m.publishReveal(RevealEvent{
		ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID, TabID: t.id, HomeSessionID: home,
		TurnAge: max(0, age), ExpiresIn: 10 * time.Second,
	})
	slog.DebugContext(ctx, "browser.reveal.emitted", fieldTabID, t.id, "workspace_id", a.WorkspaceID)
	return nil
}

func (t *liveTab) publishActivity(immediate bool) {
	m := t.manager
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tabs[t.id] != t || !t.ready || m.closed {
		return
	}
	event := CatalogEvent{
		Kind:          "upserted",
		ProfileID:     t.owner.ProfileID,
		WorkspaceID:   t.owner.WorkspaceID,
		TabID:         t.id,
		HomeSessionID: t.snapshot().HomeSessionID,
	}
	if immediate {
		m.publishCatalogNow(event)
	} else {
		m.publishCatalog(event)
	}
}
