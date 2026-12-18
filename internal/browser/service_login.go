package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"
)

type LoginConfig struct {
	Attention      AttentionNotifier
	ClearAttention func(context.Context, LoginReceipt) error
	Waker          SessionWaker
	Policy         VaultPolicy
	Reader         VaultReader
	RestoreValue   func(context.Context, ProcessKey, string) ([]byte, error)
	ListPolicies   func(context.Context, Actor) ([]VaultBrowserPolicy, error)
	state          *loginState
}

type loginState struct {
	handoff  LoginHandoff
	mu       sync.Mutex
	pending  map[string]chan struct{}
	scopes   map[loginScope]bool
	profiles map[ProcessKey]*VaultFill
	tabs     map[string]*liveTab
}
type loginScope struct{ profile, workspace string }

func (m *Manager) initLogin() {
	cfg := &m.cfg.Login
	cfg.state = &loginState{
		handoff: LoginHandoff{Store: loginRepository{m}, Tabs: m, Attention: m, Waker: m},
		pending: make(map[string]chan struct{}), scopes: make(map[loginScope]bool),
		profiles: make(map[ProcessKey]*VaultFill), tabs: make(map[string]*liveTab),
	}
}

func (m *Manager) loginTab(a Actor, id string) *liveTab {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[id]
	if t == nil || !t.ready || !t.same(a) {
		return nil
	}
	return t
}

func (t *liveTab) loginPinned() bool { return t.control.Observe().LoginReqID != "" }

func (c *SessionControl) pinLogin(ctx context.Context, r LoginReceipt) error {
	c.mu.Lock()
	if c.state.LoginReqID != "" || c.state.Draining || c.state.DevTools || c.state.Annotating ||
		(c.state.Owner != Unclaimed && !c.owns(r.Requester) && c.owner.Kind != ActorHuman) {
		c.mu.Unlock()
		return denied()
	}
	c.state.LoginReqID = r.ID
	if c.owner.Kind == ActorHuman {
		c.mu.Unlock()
		return nil
	}
	return c.transfer(ctx, Actor{Kind: ActorHuman, ID: "operator", ProfileID: r.Requester.ProfileID, WorkspaceID: r.Requester.WorkspaceID})
}

func (c *SessionControl) finishLogin(ctx context.Context, id string) error {
	c.mu.Lock()
	if c.state.LoginReqID != id {
		c.mu.Unlock()
		return nil
	}
	c.state.LoginReqID = ""
	if c.owner.Kind != ActorHuman || c.state.Draining {
		c.mu.Unlock()
		return nil
	}
	return c.transfer(ctx, Actor{})
}

func (m *Manager) PinLogin(ctx context.Context, r LoginReceipt) error {
	t := m.loginTab(r.Requester, r.TabID)
	if t == nil {
		return missingTab()
	}
	if err := t.control.pinLogin(ctx, r); err != nil {
		return err
	}
	st := m.cfg.Login.state
	st.mu.Lock()
	st.pending[r.ID] = make(chan struct{})
	st.scopes[loginScope{r.Requester.ProfileID, r.Requester.WorkspaceID}] = true
	st.mu.Unlock()
	return t.hub.BroadcastControl()
}

func (m *Manager) NotifyLogin(ctx context.Context, a Actor, r LoginRequestRecord) error {
	if notify := m.cfg.Login.Attention; notify != nil {
		if err := notify.NotifyLogin(ctx, a, r); err != nil {
			return err
		}
	} else if r.SessionID != "" {
		return denied()
	}
	t := m.loginTab(a, r.TabID)
	if t == nil {
		return missingTab()
	}
	if observe := m.cfg.Observe; observe != nil {
		info := t.snapshot()
		req := NavigationRequest{Actor: a, TabID: t.id, URL: t.values.Scrub(info.URL), TopLevel: true}
		if err := observe(ctx, req, info.VaultTainted, "login"); err != nil {
			slog.WarnContext(ctx, "Cannot dispatch the browser login hook.", "request_id", r.ID)
		}
	}
	msg, err := json.Marshal(map[string]any{"type": "login_request", "request_id": r.ID, "tab_id": r.TabID, "reason": r.Reason, "deadline_at": r.DeadlineAt})
	if err != nil {
		return err
	}
	for _, v := range t.hub.Viewers() {
		if v.mode == AttachOperate && v.actor.Kind == ActorHuman {
			err = errors.Join(err, v.window.Control(msg))
		}
	}
	return err
}

func (m *Manager) FinishLogin(ctx context.Context, r LoginReceipt) error {
	cfg := &m.cfg.Login
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var err error
	if t := m.loginTab(r.Requester, r.TabID); t != nil && t.control.Observe().LoginReqID == r.ID {
		if r.Status == "completed" && !t.profile.Ephemeral {
			err = m.saveRuntime(clean, t, time.Time{})
		}
		err = errors.Join(err, t.control.finishLogin(clean, r.ID), t.hub.BroadcastControl())
	}
	if cfg.ClearAttention != nil {
		err = errors.Join(err, cfg.ClearAttention(clean, r))
	}
	st := cfg.state
	st.mu.Lock()
	if ch := st.pending[r.ID]; ch != nil {
		delete(st.pending, r.ID)
		close(ch)
	}
	st.mu.Unlock()
	return err
}

func (m *Manager) WakeSession(ctx context.Context, sid, id, msg string) error {
	if m.cfg.Login.Waker == nil {
		return denied()
	}
	return m.cfg.Login.Waker.WakeSession(ctx, sid, id, msg)
}

func (m *Manager) recoverLogin(ctx context.Context, a Actor) error {
	st := m.cfg.Login.state
	err := st.handoff.Recover(ctx, a)
	if err != nil {
		st.mu.Lock()
		st.scopes[loginScope{a.ProfileID, a.WorkspaceID}] = true
		st.mu.Unlock()
	}
	return err
}

func (m *Manager) sweepLogin(ctx context.Context) error {
	st := m.cfg.Login.state
	st.mu.Lock()
	scopes := st.scopes
	st.scopes = make(map[loginScope]bool)
	st.mu.Unlock()
	var result error
	for scope := range scopes {
		a := Actor{Kind: ActorSystem, ID: "daemon", ProfileID: scope.profile, WorkspaceID: scope.workspace}
		err := st.handoff.Sweep(ctx, a)
		result = errors.Join(result, err)
		st.mu.Lock()
		if err != nil || len(st.pending) > 0 {
			st.scopes[scope] = true
		}
		st.mu.Unlock()
	}
	return result
}

func (m *Manager) closeLogin(ctx context.Context, t *liveTab, mark bool) error {
	defer m.dropLogin(t)
	if !mark || !t.loginPinned() {
		return nil
	}
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return m.cfg.Login.state.handoff.TabClosed(clean, t.owner, t.id)
}

func (m *Manager) RequestLogin(ctx context.Context, a Actor, id string, r LoginRequest) (LoginRequestRecord, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return LoginRequestRecord{}, err
	}
	r.Reason = t.values.Scrub(r.Reason)
	r.ExpectedURLPattern = t.values.Scrub(r.ExpectedURLPattern)
	return m.cfg.Login.state.handoff.RequestLogin(ctx, a, id, r)
}

func (m *Manager) ResolveLogin(ctx context.Context, a Actor, tab, id string, res LoginResolution) (LoginRequestRecord, error) {
	if err := m.authorize(ctx, a); err != nil {
		return LoginRequestRecord{}, err
	}
	h := &m.cfg.Login.state.handoff
	result, err := h.ResolveLogin(ctx, a, tab, id, res)
	// A concurrent resolver can win after the original agent run ends.
	// Read its receipt with the authenticated human identity.
	if result.ID == "" && a.Kind == ActorHuman && errors.Is(err, denied()) {
		if current, readErr := h.Get(ctx, a, tab, id); readErr == nil && current.Status != "pending" {
			return current, nil
		}
	}
	return result, err
}

func (m *Manager) waitLogin(ctx context.Context, a Actor, r LoginRequestRecord) (result LoginRequestRecord, err error) {
	st := m.cfg.Login.state
	defer func() {
		if err == nil {
			return
		}
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		err = errors.Join(err, st.handoff.Disconnected(clean, a, a.ID))
	}()
	st.mu.Lock()
	done := st.pending[r.ID]
	st.mu.Unlock()
	if done != nil {
		deadline := time.NewTimer(time.Until(r.DeadlineAt))
		defer deadline.Stop()
		select {
		case <-done:
		case <-deadline.C:
			if err := st.handoff.Sweep(ctx, a); err != nil {
				return r, err
			}
		case <-ctx.Done():
			return r, ctx.Err()
		}
	}
	return st.handoff.Receive(ctx, a, r.TabID, r.ID)
}
