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
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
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

type leavePage struct {
	*servicePage
	enabled bool
	leave   string
}

func (p leavePage) Supports(name string) bool { return p.enabled && name == "page_dialogs" }
func (p leavePage) Call(ctx context.Context, sid string, epoch uint64, method string, params, result any) error {
	if method == "Page.handleJavaScriptDialog" && result != nil {
		result.(*dialogResult).Leave = p.leave
	}
	return p.servicePage.Call(ctx, sid, epoch, method, params, result)
}

func TestBrowserServiceLogin(t *testing.T) {
	t.Parallel()
	t.Run("Should retire only the matching expired native sign-in", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		live, err := m.lookup(ctx, op, tab.TabID)
		requireOK(t, err)
		event := func(method, raw string) {
			t.Helper()
			_, err := live.mediaEvent(ctx, CDPEvent{Method: method, Params: json.RawMessage(raw)})
			requireOK(t, err)
		}
		event("Fetch.authRequired", `{"requestId":"old"}`)
		old := live.snapshot().PendingDialog
		event(DesktopAuthEnded, `{"requestId":"old"}`)
		if old == nil || live.snapshot().PendingDialog != nil {
			t.Fatal("The expired sign-in remained open")
		}
		event("Fetch.authRequired", `{"requestId":"next"}`)
		event(DesktopAuthEnded, `{"requestId":"old"}`)
		_, err = live.actDialog(ctx, op, &DialogResponse{DialogID: old.DialogID, DocumentGen: old.DocumentGen})
		requireCode(t, err, ErrorCodeStaleRef)
		if next := live.snapshot().PendingDialog; next == nil || next.DialogID == old.DialogID {
			t.Fatal("The late expiry removed the new sign-in")
		}
	})

	t.Run("Should report a native leave decision only with page dialogs", func(t *testing.T) {
		t.Parallel()
		for _, want := range []string{"", "repeat_action", "continued"} {
			for _, actor := range []Actor{{Kind: ActorHuman, ID: "op", IsOperator: true}, {Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1}} {
				driver := leavePage{servicePage: new(servicePage), enabled: want != "", leave: want}
				tab := &liveTab{driver: driver, control: NewSessionControl(driver), values: new(RedactedValues)}
				tab.info.Runtime = RuntimeDesktop
				tab.hub = NewStreamHub("profile", "workspace", "tab", nil, tab.control)
				tab.info.PendingDialog = &Dialog{Type: "beforeunload", DialogID: "dialog", DocumentGen: 1}
				result, err := tab.actDialog(
					t.Context(),
					actor,
					&DialogResponse{DialogID: "dialog", DocumentGen: 1, Accept: true},
				)
				tab.control.Close()
				requireOK(t, err)
				if result.Leave != want || !result.OK {
					t.Fatal(result)
				}
			}
		}
	})

	t.Run("Should answer one sign-in while navigation owns the mutation queue", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		live, err := m.lookup(ctx, op, tab.TabID)
		requireOK(t, err)
		_, err = live.mediaEvent(
			ctx,
			CDPEvent{
				Method: "Fetch.authRequired",
				Params: json.RawMessage(`{"requestId":"challenge","request":{"url":"https://example.org"}}`),
			},
		)
		requireOK(t, err)
		dialog := live.snapshot().PendingDialog
		if dialog == nil || dialog.Type != "http_auth" {
			t.Fatal("No HTTP dialog.")
		}
		answer := DialogResponse{
			DialogID:    dialog.DialogID,
			DocumentGen: dialog.DocumentGen,
			Accept:      true,
			Username:    "staging",
			Password:    "test-password",
		}
		body, err := json.Marshal(ActRequest{Action: actionDialog, Dialog: &answer, TimeoutMS: 1000})
		requireOK(t, err)
		_, err = m.Execute(ctx, a, opAct, tab.TabID, body)
		requireCode(t, err, ErrorCodeOperatorOnly)
		busy, release := make(chan struct{}), make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- live.control.Mutate(ctx, op, func(work context.Context, _ uint64) error {
				close(busy)
				select {
				case <-release:
					return nil
				case <-work.Done():
					return work.Err()
				}
			})
		}()
		<-busy
		result, err := m.Execute(ctx, op, opAct, tab.TabID, body)
		close(release)
		requireOK(t, <-done)
		requireOK(t, err)
		_, err = m.Execute(ctx, op, opAct, tab.TabID, body)
		requireCode(t, err, ErrorCodeStaleRef)
		snapshot := live.snapshot()
		public, err := json.Marshal([]any{result, snapshot})
		requireOK(t, err)
		if snapshot.PendingDialog != nil || bytes.Contains(public, []byte(answer.Username)) ||
			bytes.Contains(public, []byte(answer.Password)) || live.values.Scrub(answer.Password) != redacted {
			t.Fatal("The sign-in response exposed credentials or left the challenge open.")
		}
		const address = "https://staging.example.org/admin"
		var commit pageEvent
		commit.Frame.ID, commit.Frame.URL = "root", address
		requireOK(t, live.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
		var history pageHistory
		requireOK(t, json.Unmarshal([]byte(`{"entries":[{"id":1,"url":"`+address+`"}]}`), &history))
		live.mu.Lock()
		live.applyHistoryLocked(&history)
		live.mu.Unlock()
		position := live.savedPosition()
		if live.snapshot().URL != address || position == nil || !position.current(address) {
			t.Fatal("The sign-in username changed the committed URL or its saved position.")
		}
	})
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
