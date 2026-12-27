package browser

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

type LoginConfig struct {
	Attention      AttentionNotifier
	ClearAttention func(context.Context, LoginReceipt) error
	Waker          SessionWaker
	WakeReady      func() bool
	Policy         VaultPolicy
	Reader         VaultReader
	RestoreValue   func(context.Context, ProcessKey, string) ([]byte, error)
	ListPolicies   func(context.Context, Actor) ([]VaultBrowserPolicy, error)
	state          *loginState
}

type loginState struct {
	handoff  LoginHandoff
	mu       sync.Mutex
	pending  map[string]pendingLogin
	scopes   map[loginScope]bool
	profiles map[ProcessKey]*VaultFill
	tabs     map[string]*liveTab
}
type loginScope struct{ profile, workspace string }

// pendingLogin lives in memory, because a restart interrupts each open request.
type pendingLogin struct {
	done chan struct{}
	// site is the site of the page when the agent made the request.
	site string
	// signedIn has the site of the page at each Done signing in. A failed attempt keeps it for the repeat.
	signedIn []string
	// imported says that an import of this request stored the login of the site.
	imported bool
}

func (m *Manager) initLogin() {
	cfg := &m.cfg.Login
	cfg.state = &loginState{
		handoff: LoginHandoff{
			Store:     loginRepository{m},
			Tabs:      m,
			Attention: m,
			Waker:     m,
			retryWake: m.scheduleLoginSweep,
		},
		pending:  make(map[string]pendingLogin),
		scopes:   make(map[loginScope]bool),
		profiles: make(map[ProcessKey]*VaultFill),
		tabs:     make(map[string]*liveTab),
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

func (t *liveTab) pinLogin(ctx context.Context, r LoginReceipt) error {
	// Reserve the sign-in and native close in the same lock order. A new sign-in
	// cannot start after the desktop has permission to destroy this document.
	t.mu.Lock()
	if request := t.media.closeRequest; request != nil && request.windowClose {
		t.mu.Unlock()
		return denied()
	}
	c := t.control
	c.mu.Lock()
	t.mu.Unlock()
	if c.state.LoginReqID != "" || c.state.Draining || c.state.DevTools || c.state.Annotating ||
		(c.state.Owner != Unclaimed && !c.owns(r.Requester) && c.owner.Kind != ActorHuman) {
		c.mu.Unlock()
		return denied()
	}
	c.state.LoginReqID = r.ID
	t.loginEpoch = 0
	if c.owner.Kind == ActorHuman {
		c.mu.Unlock()
		return nil
	}
	t.loginEpoch = c.state.Epoch + 1
	return c.transfer(
		ctx,
		Actor{Kind: ActorHuman, ID: "operator", ProfileID: r.Requester.ProfileID, WorkspaceID: r.Requester.WorkspaceID},
	)
}

func (t *liveTab) finishLogin(ctx context.Context, id string) error {
	c := t.control
	c.mu.Lock()
	if c.state.LoginReqID != id {
		c.mu.Unlock()
		return nil
	}
	c.state.LoginReqID = ""
	if t.loginEpoch != c.state.Epoch || c.owner.Kind != ActorHuman || c.state.Draining {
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
	site := loginSite(t.snapshot().URL)
	if err := t.pinLogin(ctx, r); err != nil {
		return err
	}
	st := m.cfg.Login.state
	st.mu.Lock()
	st.pending[r.ID] = pendingLogin{done: make(chan struct{}), site: site}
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
	m.publishCatalogNow(catalogUpsert(a, t.id, t.snapshot().HomeSessionID))
	t.observe("login", "", 0)
	msg, err := json.Marshal(
		map[string]any{
			fieldType:     "login_request",
			"request_id":  r.ID,
			fieldTabID:    r.TabID,
			"reason":      r.Reason,
			"deadline_at": r.DeadlineAt,
		},
	)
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
		if r.Status == loginCompleted && !t.profile.Ephemeral {
			scope := Actor{
				Kind:        ActorSystem,
				ID:          daemonID,
				ProfileID:   r.Requester.ProfileID,
				WorkspaceID: r.Requester.WorkspaceID,
			}
			// KeepSignIn took the site out of the import, so the checkpoint can take the login of the operator.
			err = m.CheckpointTab(clean, scope, t.id)
		}
		err = errors.Join(err, t.finishLogin(clean, r.ID), t.hub.BroadcastControl())
		m.publishCatalogNow(catalogUpsert(r.Requester, t.id, t.snapshot().HomeSessionID))
	}
	if cfg.ClearAttention != nil {
		err = errors.Join(err, cfg.ClearAttention(clean, r))
	}
	st := cfg.state
	st.mu.Lock()
	if pending, ok := st.pending[r.ID]; ok {
		delete(st.pending, r.ID)
		close(pending.done)
	}
	st.mu.Unlock()
	return err
}

func (m *Manager) WakeSession(ctx context.Context, sid, id, msg string) error {
	if ready := m.cfg.Login.WakeReady; ready != nil && !ready() {
		return ErrLoginSessionPending
	}
	if m.cfg.Login.Waker == nil {
		return denied()
	}
	return m.cfg.Login.Waker.WakeSession(ctx, sid, id, msg)
}

func (m *Manager) scheduleLoginSweep(a Actor) {
	st := m.cfg.Login.state
	st.mu.Lock()
	st.scopes[loginScope{a.ProfileID, a.WorkspaceID}] = true
	st.mu.Unlock()
}

func (m *Manager) recoverLogin(ctx context.Context, a Actor) error {
	err := m.cfg.Login.state.handoff.Recover(ctx, a)
	if err != nil {
		m.scheduleLoginSweep(a)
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
		a := Actor{Kind: ActorSystem, ID: daemonID, ProfileID: scope.profile, WorkspaceID: scope.workspace}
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
	if !mark || t.control == nil || !t.loginPinned() {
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

func (m *Manager) ResolveLogin(
	ctx context.Context,
	a Actor,
	tab, id string,
	res LoginResolution,
) (LoginRequestRecord, error) {
	if err := m.authorize(ctx, a); err != nil {
		return LoginRequestRecord{}, err
	}
	return m.cfg.Login.state.handoff.ResolveLogin(ctx, a, tab, id, res)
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
	done := st.pending[r.ID].done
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
	result, err = st.handoff.Receive(ctx, a, r.TabID, r.ID)
	if err != nil {
		return result, err
	}
	return result, st.handoff.Ack(ctx, a, r.TabID, r.ID)
}
