package browser

import (
	"context"
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

type loginSurfaces struct{ m *Manager }

func (m *Manager) openLogin(ctx context.Context, t *liveTab, restore bool, openerID string) error {
	cfg := &m.cfg.Login
	st := cfg.state
	key := ProcessKey{t.owner.ProfileID, t.owner.WorkspaceID, t.profile.BrowserProfile}
	st.mu.Lock()
	v := st.profiles[key]
	if v == nil {
		v = &VaultFill{Key: key, Policy: cfg.Policy, Reader: cfg.Reader, Surfaces: loginSurfaces{m}}
		st.profiles[key] = v
	}
	t.vault = v
	t.values = &v.Values
	st.tabs[t.id] = t
	st.mu.Unlock()
	if restore {
		q, _, err := m.storage(ctx, t.owner)
		if err != nil {
			return err
		}
		row, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ID: t.id, ProfileID: t.owner.ProfileID})
		if err != nil {
			return err
		}
		if row.ClosedAt.Valid || row.BrowserProfile != key.BrowserProfile {
			return denied()
		}
		if row.VaultTainted != 0 {
			if err := v.Restore(
				ctx,
				t.id,
				json.RawMessage(row.TaintedSecretRefsJson),
				t.info.Runtime == RuntimeDesktop,
			); err != nil {
				return err
			}
			t.info.URL = t.values.Scrub(t.info.URL)
			t.info.Title = t.values.Scrub(t.info.Title)
		}
	}
	if openerID != "" {
		return m.inheritLogin(ctx, openerID, t)
	}
	return nil
}

// A new popup has no database row yet. The first insert must include its taint.
func (m *Manager) inheritLogin(ctx context.Context, openerID string, t *liveTab) error {
	v := t.vault
	v.write.Lock()
	defer v.write.Unlock()
	st := m.cfg.Login.state
	st.mu.Lock()
	opener := st.tabs[openerID]
	st.mu.Unlock()
	if opener == nil || opener.vault != v || opener == t {
		return denied()
	}
	s := v.state(openerID)
	if s.blocked {
		return denied()
	}
	if len(s.refs) == 0 {
		return nil
	}
	if err := v.protect(ctx, t.id, s.refs, false); err != nil {
		return err
	}
	v.set(t.id, s)
	return nil
}

func (t *liveTab) loginInsert(row *sqlcgen.InsertBrowserTabParams) error {
	if t.vault == nil {
		return nil
	}
	state := t.vault.state(t.id)
	if state.blocked {
		return denied()
	}
	if len(state.refs) == 0 {
		return nil
	}
	raw, err := json.Marshal(state.refs)
	if err != nil {
		return err
	}
	row.VaultTainted = 1
	row.TaintedSecretRefsJson = string(raw)
	return nil
}

// Publish a runtime replacement only when its profile switch commits.
func (m *Manager) replaceLogin(t *liveTab) {
	st := m.cfg.Login.state
	st.mu.Lock()
	defer st.mu.Unlock()
	st.tabs[t.id] = t
}

func (m *Manager) dropLogin(t *liveTab) {
	v := t.vault
	if v == nil {
		return
	}
	v.write.Lock()
	defer v.write.Unlock()
	st := m.cfg.Login.state
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.tabs[t.id] != t {
		return
	}
	delete(st.tabs, t.id)
	v.mu.Lock()
	delete(v.tabs, t.id)
	v.mu.Unlock()
	for _, other := range st.tabs {
		if other.vault == v {
			return
		}
	}
	delete(st.profiles, v.Key)
}

func (s loginSurfaces) tab(id string) *liveTab {
	st := s.m.cfg.Login.state
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.tabs[id]
}

func (s loginSurfaces) Protect(ctx context.Context, key ProcessKey, id string) error {
	t := s.tab(id)
	if t == nil || t.vault.Key != key {
		return denied()
	}
	t.mu.Lock()
	t.info.VaultTainted = true
	t.info.URL = t.values.Scrub(t.info.URL)
	t.info.Title = t.values.Scrub(t.info.Title)
	t.mu.Unlock()
	for _, viewer := range t.hub.Viewers() {
		viewer.window.Pause(true)
		if viewer.mode == AttachOperate && viewer.actor.Kind != ActorApp {
			viewer.window.Pause(false)
		}
	}
	return ctx.Err()
}

func (s loginSurfaces) PersistTaint(ctx context.Context, key ProcessKey, id string, refs json.RawMessage) error {
	t := s.tab(id)
	if t == nil || t.vault.Key != key || t.profile.Ephemeral {
		return denied()
	}
	q, _, err := s.m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	n, err := q.TaintBrowserTab(
		ctx,
		sqlcgen.TaintBrowserTabParams{
			ID:                    id,
			ProfileID:             key.ProfileID,
			TaintedSecretRefsJson: string(refs),
			UpdatedAt:             time.Now().UnixMilli(),
		},
	)
	if err != nil {
		return err
	}
	if n != 1 {
		return missingTab()
	}
	return nil
}

func (s loginSurfaces) RestoreValue(ctx context.Context, key ProcessKey, ref string) ([]byte, error) {
	restore := s.m.cfg.Login.RestoreValue
	if restore == nil {
		return nil, denied()
	}
	return restore(ctx, key, ref)
}

func (s loginSurfaces) ReloadTaintedGuest(ctx context.Context, id string) error {
	t := s.tab(id)
	if t == nil {
		return missingTab()
	}
	return t.reloadLogin(ctx)
}

func (t *liveTab) reloadLogin(ctx context.Context) error {
	if t.vault == nil || !t.vault.Tainted(t.id) {
		return nil
	}
	driver, ok := t.driver.(interface{ ReloadTaintedGuest(context.Context) error })
	if !ok {
		return denied()
	}
	return driver.ReloadTaintedGuest(ctx)
}
