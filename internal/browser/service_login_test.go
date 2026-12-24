package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

func loginService(t *testing.T) (*Manager, Actor, Actor, *loginFixture) {
	t.Helper()
	ctx := t.Context()
	a := Actor{
		Kind:          ActorAgent,
		ID:            "agent",
		WorkspaceID:   "ws-browser",
		ProfileID:     "profile",
		RunID:         "run",
		RunGeneration: 1,
	}
	op := Actor{Kind: ActorHuman, ID: "operator", IsOperator: true, ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
	db, err := workspacedb.Open(
		ctx,
		workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: a.WorkspaceID, WorkspaceRoot: t.TempDir()},
	)
	requireOK(t, err)
	f := &loginFixture{}
	f.r.SessionID = a.ID
	m := NewService(&ServiceConfig{
		Database:    func(context.Context, string) (*workspacedb.DB, error) { return db, nil },
		OpenPage:    func(context.Context, headless.Profile) (PageDriver, error) { return &servicePage{}, nil },
		Login:       LoginConfig{Attention: f, Waker: f, ClearAttention: f.FinishLogin},
		IdleTimeout: time.Minute,
	})
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := m.Shutdown(clean); err != nil {
			t.Error(err)
		}
		if err := db.Close(clean); err != nil {
			t.Error(err)
		}
	})
	return m, a, op, f
}

func TestBrowserServiceLogin(t *testing.T) {
	t.Parallel()
	t.Run("Should keep one scoped receipt and release human control on resolution", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, f := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		req := LoginRequest{Reason: "Complete MFA"}
		r, err := m.RequestLogin(ctx, a, tab.TabID, req)
		requireOK(t, err)
		_, err = m.RequestLogin(ctx, a, tab.TabID, req)
		requireCode(t, err, ErrorCodeLoginRequestPending)
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		current, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if current.Control.LoginReqID != r.ID || !f.attention {
			t.Fatal("The login request lost its pin or attention.")
		}
		body := []byte(`{"request_id":"` + r.ID + `","outcome":"completed"}`)
		_, err = m.executeLogin(ctx, a, "login-resolve", tab.TabID, body)
		requireCode(t, err, ErrorCodeOperatorOnly)
		_, err = m.executeLogin(ctx, op, "login-resolve", tab.TabID, body)
		requireOK(t, err)
		result, err := m.waitLogin(ctx, a, r)
		requireOK(t, err)
		current, err = m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if current.Control.LoginReqID != "" || current.Control.Owner != Unclaimed || f.attention ||
			result.Status != "completed" ||
			result.DeliveryState != "delivered" {
			t.Fatal("The terminal receipt did not release control.")
		}
		stored, err := m.cfg.Login.state.handoff.Get(ctx, a, tab.TabID, r.ID)
		requireOK(t, err)
		if stored.DeliveryState != loginAcknowledged {
			t.Fatal("The agent did not acknowledge the inline result.")
		}
		body = []byte(`{"request_id":"` + r.ID + `"}`)
		foreign := a
		foreign.ProfileID = "other"
		_, err = m.executeLogin(ctx, foreign, "login-get", tab.TabID, body)
		requireCode(t, err, ErrorCodePermissionDenied)
		_, err = m.executeLogin(ctx, a, "login-ack", tab.TabID, body)
		requireOK(t, err)
		requireOK(t, m.recoverLogin(ctx, a))
		if len(f.messages) != 0 {
			t.Fatal("An acknowledged login caused a wake.")
		}
	})
	t.Run("Should deliver the stored close cause to the inline requester", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, f := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		r, err := m.RequestLogin(ctx, a, tab.TabID, LoginRequest{Reason: "Confirm sign-in"})
		requireOK(t, err)
		db, err := m.cfg.Database(ctx, a.WorkspaceID)
		requireOK(t, err)
		_, err = db.CloseBrowserTabLife(ctx, a.ProfileID, tab.TabID, tab.Life, string(CloseByUser))
		requireOK(t, err)
		stored, err := m.cfg.Login.state.handoff.Get(ctx, a, tab.TabID, r.ID)
		requireOK(t, err)
		if stored.Status != "tab_closed" || stored.CloseReason != CloseByUser {
			t.Fatalf("receipt at commit = %+v", stored)
		}
		requireOK(t, m.cfg.Login.state.handoff.TabClosed(ctx, op, tab.TabID))
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		result, err := m.waitLogin(wait, a, r)
		requireOK(t, err)
		if result.Status != "tab_closed" || result.CloseReason != CloseByUser || f.attention || len(f.messages) != 0 {
			t.Fatalf("inline result = %+v, attention = %v, wakes = %v", result, f.attention, f.messages)
		}
	})
	t.Run("Should keep human control when login did not transfer ownership", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		before, err := m.SetControl(ctx, op, tab.TabID, ControlTake)
		requireOK(t, err)
		r, err := m.RequestLogin(ctx, a, tab.TabID, LoginRequest{Reason: "MFA"})
		requireOK(t, err)
		_, err = m.ResolveLogin(ctx, op, tab.TabID, r.ID, LoginResolution{Outcome: "canceled"})
		requireOK(t, err)
		current, err := m.Get(ctx, op, tab.TabID)
		requireOK(t, err)
		if current.Control.Owner != op.OwnerKey() || current.Control.Epoch != before.Epoch ||
			current.Control.LoginReqID != "" {
			t.Fatal("The login changed the human owner.")
		}
	})
	t.Run("Should reconcile windows despite a wake failure and retire a stopped session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, f := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		r, err := m.RequestLogin(ctx, a, tab.TabID, LoginRequest{Reason: "MFA"})
		requireOK(t, err)
		f.wakeErr = context.DeadlineExceeded
		listed := false
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			listed = true
			return map[string]bool{tab.TabID: true}, nil
		}, nil))
		if !listed {
			t.Fatal("Login recovery prevented window reconciliation.")
		}
		f.wakeErr = ErrLoginSessionEnded
		requireOK(t, m.recoverLogin(ctx, a))
		record, err := m.cfg.Login.state.handoff.Get(ctx, a, tab.TabID, r.ID)
		requireOK(t, err)
		if record.DeliveryState != loginAcknowledged {
			t.Fatal("The stopped session still requires a wake.")
		}
	})
	t.Run("Should defer login delivery until session recovery and retry failed wakes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, f := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		r, err := m.RequestLogin(ctx, a, tab.TabID, LoginRequest{Reason: "Confirm sign-in"})
		requireOK(t, err)

		// A session can appear stopped before the daemon restores its owner.
		f.wakeErr = ErrLoginSessionEnded
		ready := false
		restarted := NewService(&ServiceConfig{
			Database: m.cfg.Database,
			Login:    LoginConfig{Waker: f, ClearAttention: f.FinishLogin, WakeReady: func() bool { return ready }},
		})
		defer func() { requireOK(t, restarted.Shutdown(ctx)) }()
		requireOK(t, restarted.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{tab.TabID: true}, nil
		}, nil))
		requireOK(t, restarted.Sweep(ctx, time.Now()))
		h := &restarted.cfg.Login.state.handoff
		record, err := h.Get(ctx, a, tab.TabID, r.ID)
		requireOK(t, err)
		if record.Status != "interrupted" || record.DeliveryState != loginPending || f.attention {
			t.Fatalf("Unexpected login receipt before session recovery: %+v", record)
		}

		ready = true
		f.wakeErr = context.DeadlineExceeded
		if err := restarted.Sweep(ctx, time.Now()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("The sweep did not report the wake failure: %v", err)
		}
		f.wakeErr = nil
		requireOK(t, restarted.Sweep(ctx, time.Now()))
		record, err = h.Get(ctx, a, tab.TabID, r.ID)
		requireOK(t, err)
		if record.DeliveryState != loginDelivered ||
			f.messages["browser-login-"+r.ID] != "Browser login "+r.ID+" interrupted" {
			t.Fatal("The session did not receive the interrupted login result.")
		}
		clear(f.messages)
		requireOK(t, restarted.Sweep(ctx, time.Now()))
		if len(f.messages) != 0 {
			t.Fatal("The next sweep repeated the login wake.")
		}
	})
	t.Run("Should interrupt pending logins and recover unacknowledged sessions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, f := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		r, err := m.RequestLogin(ctx, a, tab.TabID, LoginRequest{Reason: "Confirm sign-in"})
		requireOK(t, err)
		requireOK(t, m.recoverLogin(ctx, a))
		record, err := m.cfg.Login.state.handoff.Get(ctx, a, tab.TabID, r.ID)
		requireOK(t, err)
		if record.Status != "interrupted" || record.DeliveryState != "delivered" ||
			f.messages["browser-login-"+r.ID] == "" ||
			f.attention {
			t.Fatal("Recovery lost the login result.")
		}
	})
	t.Run("Should preserve a non-session result after tab closure", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		raw, err := m.executeLogin(ctx, op, "request-login", tab.TabID, []byte(`{"reason":"MFA"}`))
		requireOK(t, err)
		pending, ok := raw.(LoginResult)
		if !ok || pending.Status != "pending" {
			t.Fatal("The caller did not receive a pending request.")
		}
		requireOK(t, m.Close(ctx, op, tab.TabID))
		raw, err = m.executeLogin(ctx, op, "login-get", tab.TabID, []byte(`{"request_id":"`+pending.ID+`"}`))
		requireOK(t, err)
		terminal, ok := raw.(LoginResult)
		if !ok || terminal.Outcome != "tab_closed" || terminal.CloseReason != CloseByUser {
			t.Fatal("The tab closure lost its receipt.")
		}
	})
}

func TestBrowserServiceTaint(t *testing.T) {
	t.Parallel()
	t.Run("Should protect captures and popups before any viewer receives pixels", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		source, err := m.lookup(ctx, op, tab.TabID)
		requireOK(t, err)
		v := source.vault
		v.Values.Register("test value")
		refs := []string{"vault:browser/test"}
		requireOK(t, v.protect(ctx, source.id, refs, true))
		v.set(source.id, vaultTab{refs: refs})
		q, _, err := m.storage(ctx, op)
		requireOK(t, err)
		row, err := q.GetBrowserTab(ctx, op.ProfileID, source.id)
		requireOK(t, err)
		if !row.VaultTainted || row.TaintedSecretRefsJSON != `["vault:browser/test"]` {
			t.Fatal("The database did not retain the secret reference.")
		}
		popup := &liveTab{
			owner:   op,
			id:      "popup",
			profile: source.profile,
			hub:     NewStreamHub(op.ProfileID, op.WorkspaceID, "popup", m.tickets, source.control),
		}
		requireOK(t, m.openLogin(ctx, popup, false, source.id))
		defer m.dropLogin(popup)
		var insert workspacedb.BrowserTab
		requireOK(t, popup.loginInsert(&insert))
		if !insert.VaultTainted || insert.TaintedSecretRefsJSON != row.TaintedSecretRefsJSON ||
			strings.Contains(popup.values.Scrub("test value"), "test value") {
			t.Fatal("The popup lost its protection.")
		}
		requireCode(
			t,
			popup.vault.ValidateEvaluate(popup.id, EvaluateRequest{Expression: "1"}),
			ErrorCodeTabTaintedEvaluateDenied,
		)
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.White)
		var raw bytes.Buffer
		requireOK(t, png.Encode(&raw, img))
		data, err := source.loginCapture(base64.StdEncoding.EncodeToString(raw.Bytes()))
		requireOK(t, err)
		masked, err := png.Decode(bytes.NewReader(data))
		requireOK(t, err)
		if color.RGBAModel.Convert(masked.At(0, 0)) != (color.RGBA{A: 255}) {
			t.Fatal("The capture retained raw pixels.")
		}
		window := wire.NewFrameWindow(nil)
		stream := Stream{tab: source, viewer: &Viewer{mode: AttachRead, actor: op, window: window}, window: window}
		now := time.Now()
		requireOK(t, stream.loginFrame(ctx, now))
		messages, err := window.Next(now)
		requireOK(t, err)
		if len(messages) != 0 {
			t.Fatal("A read-only viewer received a frame.")
		}
	})
	t.Run("Should reject conflicting policy identities and return scoped wire fields", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		_, f, a, req, _ := vaultSetup()
		m := NewService(&ServiceConfig{Login: LoginConfig{Policy: VaultPolicy{Store: f}}})
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		_, err := m.executeLogin(
			ctx,
			a,
			"vault-put",
			req.SecretRef,
			[]byte(`{"ref":"vault:browser/other","allowed_origins":["https://test.invalid"]}`),
		)
		requireCode(t, err, ErrorCodeInvalidRequest)
		out, err := m.executeLogin(
			ctx,
			a,
			"vault-put",
			req.SecretRef,
			[]byte(`{"allowed_origins":["https://test.invalid"]}`),
		)
		requireOK(t, err)
		data, err := json.Marshal(out)
		requireOK(t, err)
		if !bytes.Contains(data, []byte(`"allowed_origins":["https://test.invalid"]`)) || f.reads != 0 {
			t.Fatal("Policy mutation changed the wire contract or read a secret.")
		}
	})
}

const signInAddress = "https://accounts.example.com/login"

// remoteCall marks the context of a remote client.
type remoteCall struct{}

// signInPage is a page with an open sign-in request of an agent. The logins are in a real store.
type signInPage struct {
	m       *Manager
	agent   Actor
	window  Actor
	tab     string
	profile string
	request LoginRequestRecord
	logins  *globaldb.BrowserLogins
	summary *LoginImportSummary

	mu       sync.Mutex
	address  string
	reloads  int
	onReload func()
}

func newSignInPage(t *testing.T, address string, open OpenRequest) *signInPage {
	t.Helper()
	ctx := t.Context()
	m, op, _, _ := runtimeService(t)
	catalog, ok := m.cfg.Runtime.Catalog.(*globaldb.BrowserCatalog)
	if !ok {
		t.Fatal("The runtime fixture has no browser catalog.")
	}
	p := &signInPage{
		m: m, window: op,
		agent: Actor{
			Kind: ActorAgent, ID: "session", RunID: "run", RunGeneration: 1,
			ProfileID: op.ProfileID, WorkspaceID: op.WorkspaceID,
		},
		logins:  &globaldb.BrowserLogins{DB: catalog.DB, ReadDB: catalog.DB},
		summary: &LoginImportSummary{Supported: true, Enabled: true},
	}
	// The request gives the control to the operator. The app window that imports has its own ID.
	p.window.ID = "window-1"
	f := &loginFixture{}
	f.r.SessionID = p.agent.ID
	m.cfg.Login.Attention, m.cfg.Login.Waker = f, f
	m.cfg.Runtime.Remote = func(ctx context.Context) bool { return ctx.Value(remoteCall{}) != nil }
	m.cfg.Runtime.Logins.Store = p.logins
	m.cfg.Runtime.LoginImport = func(context.Context, Actor) (*LoginImportSummary, error) { return p.summary, nil }
	m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return p.driver(), nil }
	if open.BrowserProfile != "" && open.BrowserProfile != profileDefault {
		_, err := m.CreateProfile(ctx, op, CreateProfileRequest{ID: open.BrowserProfile, Name: "Work"})
		requireOK(t, err)
	}
	open.Runtime = RuntimeHeadless
	tab, err := m.Open(ctx, p.agent, open)
	requireOK(t, err)
	p.tab, p.profile = tab.TabID, tab.BrowserProfile
	p.show(t, address)
	p.request, err = m.RequestLogin(ctx, p.agent, p.tab, LoginRequest{Reason: "Sign in"})
	requireOK(t, err)
	return p
}

func (p *signInPage) driver() PageDriver {
	base := &runtimeTestPage{runtime: RuntimeHeadless}
	return mockPage{PageDriver: base, call: func(
		ctx context.Context, sid string, epoch uint64, method string, params, out any,
	) error {
		p.mu.Lock()
		address, onReload := p.address, p.onReload
		if method == "Page.reload" {
			p.reloads++
		}
		p.mu.Unlock()
		if method == "Page.reload" && onReload != nil {
			onReload()
		}
		reply, ok := out.(*evaluateReply)
		if !ok || method != cdpEvaluate {
			return base.Call(ctx, sid, epoch, method, params, out)
		}
		value := any(map[string]string{"url": address, "title": "Sign in"})
		if args, ok := params.(map[string]any); ok && args[fieldExpression] == "document.readyState" {
			value = "complete"
		}
		var err error
		reply.Result.Value, err = json.Marshal(value)
		return err
	}}
}

func (p *signInPage) show(t *testing.T, address string) {
	t.Helper()
	live, err := p.m.lookup(t.Context(), p.window, p.tab)
	requireOK(t, err)
	p.mu.Lock()
	p.address = address
	p.mu.Unlock()
	live.mu.Lock()
	live.info.URL = address
	live.mu.Unlock()
}

func (p *signInPage) duringReload(run func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onReload = run
}

func (p *signInPage) reloadCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reloads
}

func (p *signInPage) read(ctx context.Context, t *testing.T, a Actor) LoginResult {
	t.Helper()
	raw, err := p.m.executeLogin(ctx, a, "login-get", p.tab, []byte(`{"request_id":"`+p.request.ID+`"}`))
	requireOK(t, err)
	result, ok := raw.(LoginResult)
	if !ok {
		t.Fatalf("The request has the type %T.", raw)
	}
	return result
}

// putLogin stores what one jar has for the site of the request.
func (p *signInPage) putLogin(
	t *testing.T, browserProfile string, runtime LoginRuntime, status LoginSiteStatus, record bool,
) {
	t.Helper()
	const site = "example.com"
	err := p.logins.UpdateLogins(t.Context(), p.agent.ProfileID, []string{browserProfile}, func(
		state browserdata.LoginState,
	) (browserdata.LoginUpdate, error) {
		writes := browserdata.LoginWrites{
			Generation: state.Profiles[browserProfile].Generation,
			PutSites: []browserdata.LoginSite{{
				BrowserProfile: browserProfile, Runtime: runtime, Site: site, Status: status,
			}},
		}
		if record {
			writes.PutRecords = []browserdata.LoginRecordWrite{{
				Site: site, Revision: "r1", Sealed: []byte("sealed"), Fingerprint: []byte("state"),
			}}
		}
		return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{browserProfile: writes}}, nil
	})
	requireOK(t, err)
}

func (p *signInPage) cancel(t *testing.T) {
	t.Helper()
	_, err := p.m.ResolveLogin(t.Context(), p.window, p.tab, p.request.ID, LoginResolution{Outcome: "canceled"})
	requireOK(t, err)
}

func TestSignInWithLoginImport(t *testing.T) {
	t.Parallel()
	t.Run("Should reload the page and complete the request once after the login arrives", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		p := newSignInPage(t, signInAddress, OpenRequest{})
		page, err := p.m.ListPendingLogins(ctx, p.window, LoginListRequest{SessionID: p.agent.ID})
		requireOK(t, err)
		if len(page.Requests) != 1 || page.Requests[0].LoginImport != LoginImportAvailable {
			t.Fatalf("pending requests = %+v", page.Requests)
		}
		target, err := p.m.LoginImportTarget(ctx, p.window, p.tab, p.request.ID)
		requireOK(t, err)
		if target != (LoginImportTarget{BrowserProfile: p.profile, Site: "example.com"}) {
			t.Fatalf("target = %+v", target)
		}
		if err := p.m.CompleteLoginImport(ctx, p.window, p.tab, p.request.ID); err == nil {
			t.Fatal("The request completed before its browser had the login.")
		}
		if got := p.read(ctx, t, p.window); got.Status != loginPending || p.reloadCount() != 0 {
			t.Fatalf("request without a login = %+v, reloads = %d", got, p.reloadCount())
		}
		p.putLogin(t, p.profile, browserdata.LoginRuntimeHeadless, browserdata.LoginSiteImported, true)
		for range 2 {
			requireOK(t, p.m.CompleteLoginImport(ctx, p.window, p.tab, p.request.ID))
		}
		got := p.read(ctx, t, p.window)
		if got.Status != loginCompleted || got.CompletedBy != LoginCompletedByImport ||
			got.LoginImport != LoginImportUnavailable || p.reloadCount() != 1 {
			t.Fatalf("completed request = %+v, reloads = %d", got, p.reloadCount())
		}
		result, err := p.m.waitLogin(ctx, p.agent, p.request)
		requireOK(t, err)
		tab, err := p.m.Get(ctx, p.window, p.tab)
		requireOK(t, err)
		if result.Status != loginCompleted || tab.Control.LoginReqID != "" || tab.Control.Owner != Unclaimed {
			t.Fatalf("agent result = %+v, control = %+v", result, tab.Control)
		}
	})
	t.Run("Should give a named browser profile as the only target", func(t *testing.T) {
		t.Parallel()
		p := newSignInPage(t, signInAddress, OpenRequest{BrowserProfile: "work"})
		target, err := p.m.LoginImportTarget(t.Context(), p.window, p.tab, p.request.ID)
		requireOK(t, err)
		if target != (LoginImportTarget{BrowserProfile: "work", Site: "example.com"}) {
			t.Fatalf("target = %+v", target)
		}
	})
	t.Run("Should tell only the local operator about the import", func(t *testing.T) {
		t.Parallel()
		p := newSignInPage(t, signInAddress, OpenRequest{})
		remote := context.WithValue(t.Context(), remoteCall{}, true)
		device := p.window
		device.IsOperator = false
		callers := []struct {
			ctx   context.Context
			actor Actor
		}{{t.Context(), p.agent}, {t.Context(), device}, {remote, p.window}}
		for _, caller := range callers {
			_, err := p.m.LoginImportTarget(caller.ctx, caller.actor, p.tab, p.request.ID)
			requireCode(t, err, ErrorCodeOperatorOnly)
			err = p.m.CompleteLoginImport(caller.ctx, caller.actor, p.tab, p.request.ID)
			requireCode(t, err, ErrorCodeOperatorOnly)
		}
		page, err := p.m.ListPendingLogins(remote, p.window, LoginListRequest{SessionID: p.agent.ID})
		requireOK(t, err)
		if len(page.Requests) != 1 || page.Requests[0].LoginImport != "" {
			t.Fatalf("remote requests = %+v", page.Requests)
		}
		p.putLogin(t, p.profile, browserdata.LoginRuntimeHeadless, browserdata.LoginSiteImported, true)
		requireOK(t, p.m.CompleteLoginImport(t.Context(), p.window, p.tab, p.request.ID))
		for _, caller := range callers {
			got := p.read(caller.ctx, t, caller.actor)
			if got.Outcome != loginCompleted || got.LoginImport != "" || got.CompletedBy != "" {
				t.Fatalf("result of another caller = %+v", got)
			}
		}
	})
	for _, tc := range []struct {
		name    string
		open    OpenRequest
		address string
		runtime LoginRuntime
		status  LoginSiteStatus
		record  bool
		summary *LoginImportSummary
		want    LoginImportAvailability
	}{
		{name: "Should offer an import for a site with no login", want: LoginImportAvailable},
		{
			name:   "Should offer an import for a login that did not arrive",
			status: browserdata.LoginSiteWaiting, record: true, want: LoginImportAvailable,
		},
		{
			name:   "Should offer an import that replaces the login of the operator",
			status: browserdata.LoginSiteKept, record: true, want: LoginImportAvailable,
		},
		{
			name:   "Should offer an import for a site that left the sync",
			status: browserdata.LoginSiteExcluded, want: LoginImportAvailable,
		},
		{
			name:   "Should offer an import for a login with no record",
			status: browserdata.LoginSiteImported, want: LoginImportAvailable,
		},
		{
			// Agents has only a headless jar. Default has both.
			name: "Should ignore the login of the other jar", open: OpenRequest{BrowserProfile: profileDefault},
			runtime: browserdata.LoginRuntimeDesktop, status: browserdata.LoginSiteImported, record: true,
			want: LoginImportAvailable,
		},
		{
			name:   "Should not offer an import that the page already has",
			status: browserdata.LoginSiteImported, record: true, want: LoginImportImported,
		},
		{
			name:   "Should not offer an import while the login arrives",
			status: browserdata.LoginSiteApplying, record: true, want: LoginImportImported,
		},
		{
			name: "Should not offer an import in an Incognito tab",
			open: OpenRequest{Ephemeral: true}, want: LoginImportUnavailable,
		},
		{
			name:    "Should not offer an import for a page with no site",
			address: blankURL, want: LoginImportUnavailable,
		},
		{
			name:    "Should not offer an unsupported import",
			summary: &LoginImportSummary{Enabled: true}, want: LoginImportUnavailable,
		},
		{
			name:    "Should not offer a disabled import",
			summary: &LoginImportSummary{Supported: true}, want: LoginImportUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			address, runtime := tc.address, tc.runtime
			if address == "" {
				address = signInAddress
			}
			if runtime == "" {
				runtime = browserdata.LoginRuntimeHeadless
			}
			p := newSignInPage(t, address, tc.open)
			if tc.summary != nil {
				p.summary = tc.summary
			}
			if tc.status != "" {
				p.putLogin(t, p.profile, runtime, tc.status, tc.record)
			}
			if got := p.read(t.Context(), t, p.window); got.LoginImport != tc.want {
				t.Fatalf("login_import = %q, want %q", got.LoginImport, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name     string
		change   func(*testing.T, *signInPage)
		target   ErrorCode
		complete ErrorCode
		status   string
		reloads  int
	}{
		{
			name:   "Should follow the page to another host of its site",
			change: func(t *testing.T, p *signInPage) { p.show(t, "https://www.example.com/") },
			status: loginCompleted, reloads: 1,
		},
		{
			name:   "Should keep the request open after the page moved to a different site",
			change: func(t *testing.T, p *signInPage) { p.show(t, "https://example.org/login") },
			target: ErrorCodeInvalidRequest, complete: ErrorCodeInvalidRequest, status: loginPending,
		},
		{
			name:   "Should keep the outcome of a request that ended before the reload",
			change: func(t *testing.T, p *signInPage) { p.cancel(t) },
			target: ErrorCodeInvalidRequest, status: "canceled",
		},
		{
			name:   "Should keep the outcome of a request that ended during the reload",
			change: func(t *testing.T, p *signInPage) { p.duringReload(func() { p.cancel(t) }) },
			status: "canceled", reloads: 1,
		},
		{
			name: "Should let the deadline win",
			change: func(_ *testing.T, p *signInPage) {
				p.m.cfg.Login.state.handoff.Now = func() time.Time { return p.request.DeadlineAt }
			},
			target: ErrorCodeInvalidRequest, status: "timed_out", reloads: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			p := newSignInPage(t, signInAddress, OpenRequest{})
			p.putLogin(t, p.profile, browserdata.LoginRuntimeHeadless, browserdata.LoginSiteImported, true)
			tc.change(t, p)
			check := func(err error, code ErrorCode) {
				t.Helper()
				if code == "" {
					requireOK(t, err)
					return
				}
				requireCode(t, err, code)
				if strings.Contains(err.Error(), "example") {
					t.Fatalf("The error names the site: %v", err)
				}
			}
			_, err := p.m.LoginImportTarget(ctx, p.window, p.tab, p.request.ID)
			check(err, tc.target)
			check(p.m.CompleteLoginImport(ctx, p.window, p.tab, p.request.ID), tc.complete)
			if got := p.read(ctx, t, p.window); got.Status != tc.status || p.reloadCount() != tc.reloads {
				t.Fatalf("request = %+v, reloads = %d", got, p.reloadCount())
			}
		})
	}
	t.Run("Should reject a request of another tab or another CompozyOS profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		p := newSignInPage(t, signInAddress, OpenRequest{})
		p.putLogin(t, p.profile, browserdata.LoginRuntimeHeadless, browserdata.LoginSiteImported, true)
		other, err := p.m.Open(ctx, p.agent, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		stranger := p.window
		stranger.ProfileID = "beta"
		for _, tc := range []struct {
			actor Actor
			tab   string
		}{{p.window, other.TabID}, {stranger, p.tab}} {
			_, err := p.m.LoginImportTarget(ctx, tc.actor, tc.tab, p.request.ID)
			requireCode(t, err, ErrorCodePermissionDenied)
			requireCode(
				t,
				p.m.CompleteLoginImport(ctx, tc.actor, tc.tab, p.request.ID),
				ErrorCodePermissionDenied,
			)
		}
		if got := p.read(ctx, t, p.window); got.Status != loginPending || p.reloadCount() != 0 {
			t.Fatalf("request = %+v, reloads = %d", got, p.reloadCount())
		}
	})
}
