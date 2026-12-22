package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/workspace"
)

type loginTestSessions struct {
	SessionManager
	wake    monitorWakeManagerStub
	commits []store.SessionAttentionCommit
	browserLoginAttentionPublisher
}

func (s *loginTestSessions) listen(t *testing.T, a browser.Actor) <-chan session.CatalogEvent {
	t.Helper()
	catalog := new(session.Manager)
	events, cancel, err := catalog.SubscribeSessionCatalogEvents(t.Context(), session.CatalogScope{
		ReadScope: store.ReadScope{ProfileID: a.ProfileID}, WorkspaceID: a.WorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	s.browserLoginAttentionPublisher = catalog
	return events
}

type loginTestPage struct{ monitorTestPage }

func (loginTestPage) FenceTakeover(context.Context, uint64) error    { return nil }
func (loginTestPage) SetAgentTurnActive(context.Context, bool) error { return nil }
func (loginTestPage) Runtime() browser.RuntimeKind                   { return browser.RuntimeHeadless }

func (s *loginTestSessions) PublishPendingInteractionCommits(commits []store.SessionAttentionCommit, _ func()) bool {
	s.commits = append(s.commits, commits...)
	return true
}
func (s *loginTestSessions) Status(ctx context.Context, id string) (*session.Info, error) {
	return s.wake.Status(ctx, id)
}
func (s *loginTestSessions) SyntheticWakeAdmitted(ctx context.Context, sid, id string) (bool, error) {
	return s.wake.SyntheticWakeAdmitted(ctx, sid, id)
}

func (s *loginTestSessions) EnqueueSyntheticWake(
	ctx context.Context,
	id string,
	opts session.SyntheticPromptOpts,
) (store.SessionInputQueueEntry, error) {
	return s.wake.EnqueueSyntheticWake(ctx, id, opts)
}

type loginRecoverySessions struct {
	loginTestSessions
	restartSessionManager
	skip      bool
	partial   bool
	resumeErr error
}

func (s *loginRecoverySessions) RecoverCheckpointRewinds(
	context.Context, func(string) bool,
) (*session.CheckpointResumeFilter, error) {
	if s.skip {
		return nil, errors.New("checkpoint journal unavailable")
	}
	if s.partial {
		return session.NewCheckpointResumeFilter("sess-login"), errors.New("one checkout requires recovery")
	}
	return session.NewCheckpointResumeFilter(), nil
}

func (s *loginRecoverySessions) ResumeInterruptedSessions(context.Context, session.CheckpointResumeFilter) error {
	return s.resumeErr
}

func pendingLoginDB(t *testing.T, a browser.Actor) *workspacedb.DB {
	t.Helper()
	ctx := t.Context()
	db, err := workspacedb.Open(ctx, workspacedb.Options{
		HomeDir: t.TempDir(), WorkspaceID: a.WorkspaceID, WorkspaceRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	if err := db.InsertBrowserLoginRequest(ctx, workspacedb.BrowserLoginRequest{
		ID: "blr_pending", ProfileID: a.ProfileID, TabID: "brw_login", SessionID: a.ID,
		RequesterActorKind: string(a.Kind), RequesterActorID: a.ID, Reason: "Confirm sign-in",
		DeliveryMode: "wake", CreatedAt: 1, DeadlineAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	return db
}

func runDeferredLoginRecovery(t *testing.T, state *bootState) error {
	t.Helper()
	ctx := t.Context()
	d := &Daemon{checkpointBootAttempts: 1}
	for _, step := range d.servingBootSteps(ctx, state, &bootCleanup{}, time.Now()) {
		switch step.name {
		case "recoverCheckpointRewinds", "resumeBootInterruptedSessions":
			if err := step.run(); err != nil {
				t.Fatal(err)
			}
		}
	}
	var resumeErr error
	for _, work := range state.signInDeferred {
		resumeErr = errors.Join(resumeErr, work(ctx))
	}
	return resumeErr
}

func TestBrowserLoginBridge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		skip             bool
		partial          bool
		stopReason       store.StopReason
		deleteAfterSweep bool
		resumeErr        error
		want             string
	}{
		{name: "Should deliver only the recovered session wake after a partial resume", partial: true, want: "pending"},
		{
			name:    "Should acknowledge a canceled requester in a blocked checkout",
			partial: true, stopReason: store.StopUserCanceled, want: "acknowledged",
		},
		{
			name:    "Should acknowledge a blocked requester deleted after the first sweep",
			partial: true, stopReason: store.StopShutdown, deleteAfterSweep: true, want: "pending",
		},
		{name: "Should retain a login receipt after a skipped deferred resume", skip: true, want: "pending"},
		{name: "Should retain a login receipt after a failed deferred resume", resumeErr: context.DeadlineExceeded, want: "pending"},
		{name: "Should acknowledge a stopped session only after a successful deferred resume", want: "acknowledged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			a := browser.Actor{
				Kind:        browser.ActorAgent,
				ID:          "sess-login",
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-login",
			}
			db := pendingLoginDB(t, a)
			sessions := &loginRecoverySessions{skip: tc.skip, partial: tc.partial, resumeErr: tc.resumeErr}
			sessions.wake.status = &session.Info{ID: a.ID, State: session.StateStopped, StopReason: tc.stopReason}
			if tc.partial {
				if err := db.InsertBrowserLoginRequest(ctx, workspacedb.BrowserLoginRequest{
					ID: "blr_other", ProfileID: a.ProfileID, TabID: "brw_other", SessionID: "sess-other",
					RequesterActorKind: string(a.Kind), RequesterActorID: "sess-other", Reason: "Complete login",
					DeliveryMode: "inline", CreatedAt: 1, DeadlineAt: 1000,
				}); err != nil {
					t.Fatal(err)
				}
				sessions.wake.statusFn = func(_ context.Context, id string) (*session.Info, error) {
					if id == a.ID {
						return sessions.wake.status, sessions.wake.statusErr
					}
					return &session.Info{ID: id, State: session.StateActive}, nil
				}
			}
			state := &bootState{
				browser: &browserRuntime{}, sessions: sessions, logger: slog.New(slog.DiscardHandler),
				signInDeferred: []func(context.Context) error{func(context.Context) error { return nil }},
			}
			m := browser.NewService(&browser.ServiceConfig{
				Database: func(context.Context, string) (*workspacedb.DB, error) { return db, nil },
				Login: browser.LoginConfig{
					Waker:     browserLoginBridge{state},
					WakeReady: func() bool { return state.browser.sessionRecovery.Load() != nil },
				},
			})
			defer func() {
				if err := m.Shutdown(ctx); err != nil {
					t.Error(err)
				}
			}()
			if err := m.ReconcileWorkspace(
				ctx,
				a,
				func() (map[string]bool, error) { return nil, nil },
				nil,
			); err != nil {
				t.Fatal(err)
			}
			resumeErr := runDeferredLoginRecovery(t, state)
			if !errors.Is(resumeErr, tc.resumeErr) {
				t.Fatalf("Deferred recovery error = %v", resumeErr)
			}
			if err := m.Sweep(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
			row, err := db.GetBrowserLoginRequest(ctx, a.ProfileID, "blr_pending")
			if err != nil {
				t.Fatal(err)
			}
			if row.Status != "interrupted" || row.DeliveryState != tc.want {
				t.Fatalf("Login status = %s, delivery = %s, want %s", row.Status, row.DeliveryState, tc.want)
			}
			if tc.partial {
				if sessions.wake.calls != 1 || sessions.wake.id != "sess-other" {
					t.Fatalf("Unrelated wake calls = %d, destination = %q", sessions.wake.calls, sessions.wake.id)
				}
				if tc.want == "acknowledged" {
					return
				}
				if tc.deleteAfterSweep {
					sessions.wake.status = nil
					sessions.wake.statusErr = session.ErrSessionNotFound
				} else {
					sessions.wake.status = &session.Info{ID: a.ID, State: session.StateActive}
				}
				if err := m.Sweep(ctx, time.Now()); err != nil {
					t.Fatal(err)
				}
				retried, err := db.GetBrowserLoginRequest(ctx, a.ProfileID, "blr_pending")
				if err != nil {
					t.Fatal(err)
				}
				if tc.deleteAfterSweep {
					if retried.DeliveryState != "acknowledged" || sessions.wake.calls != 1 {
						t.Fatalf(
							"Deleted requester delivery = %s, wake calls = %d",
							retried.DeliveryState,
							sessions.wake.calls,
						)
					}
					return
				}
				if retried.DeliveryState != "delivered" || sessions.wake.calls != 2 ||
					sessions.wake.id != a.ID || sessions.wake.opts.MessageID != "browser-login-blr_pending" {
					t.Fatal("The recovered session did not receive its original login wake.")
				}
			}
		})
	}
	t.Run("Should identify a stopped session as a terminal login destination", func(t *testing.T) {
		t.Parallel()
		sessions := &loginTestSessions{wake: monitorWakeManagerStub{status: &session.Info{State: session.StateStopped}}}
		bridge := browserLoginBridge{state: &bootState{sessions: sessions}}
		err := bridge.WakeSession(t.Context(), "stopped", "wake", "Login completed.")
		if !errors.Is(err, browser.ErrLoginSessionEnded) || !errors.Is(err, session.ErrSessionNotActive) {
			t.Fatalf("wake error = %v", err)
		}
	})
	t.Run("Should publish and clear one browser interaction and deduplicate its wake", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		now := time.Now().UTC()
		a := browser.Actor{
			Kind:        browser.ActorAgent,
			ID:          "sess-login",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-login",
		}
		if err := db.InsertWorkspace(
			ctx,
			workspace.Workspace{ID: a.WorkspaceID, Name: "Login", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now},
		); err != nil {
			t.Fatal(err)
		}
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID:          a.ID,
			ProfileID:   a.ProfileID,
			WorkspaceID: a.WorkspaceID,
			AgentName:   "coder",
			Provider:    "mock",
			State: string(
				session.StateActive,
			),
			RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt:     now,
			UpdatedAt:     now,
		}); err != nil {
			t.Fatal(err)
		}
		sessions := &loginTestSessions{
			wake: monitorWakeManagerStub{
				status: &session.Info{
					ID:          a.ID,
					State:       session.StateActive,
					ProfileID:   a.ProfileID,
					WorkspaceID: a.WorkspaceID,
				},
			},
		}
		events := sessions.listen(t, a)
		state := bootState{registry: db, sessions: sessions}
		var cfg browser.ServiceConfig
		state.configureLogin(&cfg)
		r := browser.LoginRequestRecord{
			ID:         "blr_request",
			TabID:      "brw_login",
			SessionID:  a.ID,
			DeadlineAt: now.Add(time.Minute),
			Reason:     "Complete MFA",
		}
		if err := cfg.Login.Attention.NotifyLogin(ctx, a, r); err != nil {
			t.Fatal(err)
		}
		if len(events) != 0 || len(sessions.commits) != 1 ||
			sessions.commits[0].After.PendingClarifyCount != 1 ||
			sessions.commits[0].Interaction.Payload.Resource != "/browser/brw_login" {
			t.Fatal("Missing browser attention target.")
		}
		r.Status = "completed"
		if err := cfg.Login.ClearAttention(ctx, browser.LoginReceipt{Requester: a, LoginRequestRecord: r}); err != nil {
			t.Fatal(err)
		}
		if len(sessions.commits) != 2 || sessions.commits[1].After.PendingClarifyCount != 0 {
			t.Fatal("Login attention did not clear.")
		}
		id := "browser-login-" + r.ID
		if err := cfg.Login.Waker.WakeSession(ctx, a.ID, id, "Login completed."); err != nil {
			t.Fatal(err)
		}
		sessions.wake.admitted = true
		if err := cfg.Login.Waker.WakeSession(ctx, a.ID, id, "Login completed."); err != nil {
			t.Fatal(err)
		}
		if sessions.wake.calls != 1 || sessions.wake.opts.MessageID != id || sessions.wake.id != a.ID {
			t.Fatal("The session received an incorrect wake.")
		}
	})
	t.Run("Should keep a child sign-in when the parent notification fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newDaemonWindowManagerFixture(t)
		child := browser.Actor{
			Kind:        browser.ActorAgent,
			ID:          "child",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: f.workspace.ID,
		}
		now := time.Now().UTC()
		if err := f.database.RegisterSession(ctx, &store.SessionInfo{
			ID: child.ID, WorkspaceID: child.WorkspaceID, ProfileID: child.ProfileID,
			AgentName: "coder", Provider: "mock", State: string(session.StateActive),
			RuntimeStatus: store.SessionRuntimeUnbound, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		for _, cause := range []string{"lookup", "publisher"} {
			var warnings bytes.Buffer
			sessions := &loginTestSessions{}
			events := sessions.listen(t, child)
			sessions.wake.statusFn = func(_ context.Context, id string) (*session.Info, error) {
				info := &session.Info{ID: id, ProfileID: child.ProfileID, WorkspaceID: child.WorkspaceID}
				if id == child.ID {
					info.Lineage = &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: "parent"}
				} else if cause == "lookup" {
					return nil, errors.New("parent store unavailable")
				}
				return info, nil
			}
			state := &bootState{registry: f.database, sessions: sessions,
				logger: slog.New(slog.NewTextHandler(&warnings, &slog.HandlerOptions{Level: slog.LevelWarn}))}
			if cause == "publisher" {
				state.sessions = &struct {
					SessionManager
					browserAttentionPublisher
				}{sessions, sessions}
			}
			bridge := browserLoginBridge{state}
			r := browser.LoginRequestRecord{ID: "blr_" + cause, SessionID: child.ID, TabID: "brw_login",
				Reason: "Confirm sign-in", DeadlineAt: now.Add(time.Minute)}
			if err := bridge.NotifyLogin(ctx, child, r); err != nil {
				t.Fatalf("%s: %v", cause, err)
			}
			if len(sessions.commits) != 1 || sessions.commits[0].Interaction.SessionID != child.ID ||
				sessions.commits[0].After.PendingClarifyCount != 1 || len(events) != 0 || warnings.Len() == 0 {
				t.Fatalf("%s: commits = %+v, events = %d, log = %s", cause, sessions.commits, len(events), &warnings)
			}
			r.Status = "canceled"
			if err := bridge.clear(ctx, browser.LoginReceipt{Requester: child, LoginRequestRecord: r}); err != nil {
				t.Fatal(err)
			}
			if len(sessions.commits) != 2 || sessions.commits[1].After.PendingClarifyCount != 0 {
				t.Fatalf("%s: the child could not clear its sign-in", cause)
			}
		}
	})
	t.Run("Should relay each child sign-in once even if another question already needs attention", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newDaemonWindowManagerFixture(t)
		ws := f.workspace.ID
		const profile = store.DefaultProfileID
		child := browser.Actor{
			Kind:          browser.ActorAgent,
			ID:            "child",
			WorkspaceID:   ws,
			ProfileID:     profile,
			RunID:         "run",
			RunGeneration: 1,
		}
		op := browser.Actor{
			Kind:        browser.ActorHuman,
			ID:          "operator",
			WorkspaceID: ws,
			ProfileID:   profile,
			IsOperator:  true,
		}
		now := time.Now().UTC()
		if err := f.database.RegisterSession(ctx, &store.SessionInfo{
			ID:            child.ID,
			WorkspaceID:   ws,
			ProfileID:     profile,
			AgentName:     "coder",
			Provider:      "mock",
			State:         string(session.StateActive),
			RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt:     now,
			UpdatedAt:     now,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.database.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			SessionID:         child.ID,
			InteractionID:     "existing",
			ProviderRequestID: "existing",
			Kind:              store.PendingInteractionKindClarify,
			Title:             "Existing question",
			CreatedAt:         now,
			Payload:           store.PendingInteractionPayload{Mode: "blocking"},
		}); err != nil {
			t.Fatal(err)
		}
		sessions := &loginTestSessions{}
		events := sessions.listen(t, child)
		requireParentEvent := func() {
			t.Helper()
			select {
			case ev := <-events:
				if ev.Name != session.CatalogEventNameAttention || ev.SessionID != "parent" ||
					ev.Attention == nil || ev.Attention.SessionID != "parent" || ev.Attention.SourceSessionID != child.ID ||
					ev.Attention.Class != session.AttentionNeedsYou || ev.Attention.To != session.BadgeWaitingForInput ||
					ev.ProfileID != profile || ev.WorkspaceID != ws || len(events) != 0 {
					t.Fatalf("parent event = %+v, additional events = %d", ev, len(events))
				}
			default:
				t.Fatal("the sign-in did not reach the parent catalog")
			}
		}
		sessions.wake.statusFn = func(_ context.Context, id string) (*session.Info, error) {
			info := &session.Info{ID: id, ProfileID: profile, WorkspaceID: ws, State: session.StateActive}
			switch id {
			case "parent":
				return info, nil
			case child.ID:
				info.Name = "Research"
				info.PendingClarifyCount = 1
				info.Lineage = &store.SessionLineage{ParentSessionID: "parent", Kind: store.LineageKindSpawn}
				return info, nil
			default:
				return nil, session.ErrSessionNotFound
			}
		}
		state := &bootState{
			sessions:          sessions,
			registry:          f.database,
			workspaceResolver: f.resolver,
			logger:            discardLogger(),
		}
		pool, err := newTerminalDatabasePool(f.homePaths.HomeDir, state)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := pool.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		cfg := browser.ServiceConfig{
			Database: pool.Open,
			Sessions: browserSessionDirectory{state},
			OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return loginTestPage{}, nil },
		}
		state.configureLogin(&cfg)
		remoteCtx, endRemote := context.WithCancel(ctx)
		defer endRemote()
		cfg.Runtime.Remote = func(c context.Context) bool { return c == remoteCtx }
		m := browser.NewService(&cfg)
		defer func() {
			if err := m.Shutdown(ctx); err != nil {
				t.Error(err)
			}
		}()
		tab, err := m.Open(ctx, op, browser.OpenRequest{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := m.RequestLogin(ctx, child, tab.TabID, browser.LoginRequest{Reason: "Confirm sign-in"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.RequestLogin(ctx, child, tab.TabID, browser.LoginRequest{Reason: "Duplicate"}); err == nil {
			t.Fatal("accepted duplicate request")
		}
		requireParentEvent()
		if len(sessions.commits) != 1 ||
			sessions.commits[0].Before.PendingClarifyCount != 1 || sessions.commits[0].After.PendingClarifyCount != 2 {
			t.Fatalf("child interactions = %+v", sessions.commits)
		}
		list := func(a browser.Actor, home string) []browser.PendingLogin {
			t.Helper()
			input, err := json.Marshal(browser.LoginListRequest{SessionID: home})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := m.Execute(ctx, a, "login-list", "", input)
			if err != nil {
				t.Fatal(err)
			}
			return raw.(browser.LoginPage).Requests
		}
		for _, a := range []browser.Actor{op, child} {
			requests := list(a, "parent")
			if len(requests) != 1 || requests[0].ID != r.ID ||
				requests[0].Agent != (browser.AgentRef{SessionID: child.ID, Label: "Research"}) ||
				requests[0].Reason != r.Reason ||
				requests[0].HomeSessionID != "parent" ||
				requests[0].Tab.TabID != tab.TabID ||
				requests[0].Tab.HomeSessionID != "" {
				t.Fatalf("pending requests = %+v", requests)
			}
		}
		device := op
		device.IsOperator = false
		device.ID = "viewer"
		query := browser.LoginListRequest{SessionID: "parent"}
		if _, err := m.ListPendingLogins(ctx, device, query); err == nil {
			t.Fatal("a local caller without operator access read the request")
		}
		remote, err := m.ListPendingLogins(remoteCtx, device, query)
		if err != nil || len(remote.Requests) != 1 || remote.Requests[0].ID != r.ID {
			t.Fatalf("remote request = %+v, %v", remote, err)
		}
		other := child
		other.ID = "other"
		ext := child
		ext.Kind = browser.ActorExtension
		if len(list(other, "parent")) != 0 || len(list(ext, "parent")) != 0 || len(list(op, child.ID)) != 0 ||
			len(list(op, "")) != 0 {
			t.Fatal("request escaped its owner or home")
		}
		app := child
		app.Kind = browser.ActorApp
		app.AppAllowed = true
		if _, err := m.ListPendingLogins(ctx, app, browser.LoginListRequest{SessionID: "parent"}); err == nil {
			t.Fatal("app could list pending requests")
		}
		if _, err := m.ResolveLogin(
			ctx,
			op,
			tab.TabID,
			r.ID,
			browser.LoginResolution{Outcome: "canceled"},
		); err != nil {
			t.Fatal(err)
		}
		if len(list(op, "parent")) != 0 || len(events) != 0 || len(sessions.commits) != 2 ||
			sessions.commits[1].Interaction.SessionID != child.ID || sessions.commits[1].After.PendingClarifyCount != 1 {
			t.Fatal("the answer changed the parent or the unrelated question")
		}
		next, err := m.RequestLogin(ctx, child, tab.TabID, browser.LoginRequest{Reason: "Second sign-in"})
		if err != nil {
			t.Fatal(err)
		}
		requireParentEvent()
		if err := m.Close(ctx, op, tab.TabID); err != nil {
			t.Fatal(err)
		}
		db, err := pool.Open(ctx, ws)
		if err != nil {
			t.Fatal(err)
		}
		row, err := db.GetBrowserLoginRequest(ctx, profile, next.ID)
		if err != nil || row.Status != "tab_closed" || row.CloseReason != string(browser.CloseByUser) ||
			len(list(op, "parent")) != 0 || len(events) != 0 || len(sessions.commits) != 4 ||
			sessions.commits[3].After.PendingClarifyCount != 1 {
			t.Fatalf("closed receipt = %+v, %v, extra notifications = %d", row, err, len(events))
		}
	})
	t.Run("Should isolate grants and revoke them on secret deletion", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		secrets, err := vault.NewService(
			db,
			vault.NewFileKeyProvider(t.TempDir(), func(string) (string, bool) { return "", false }),
		)
		if err != nil {
			t.Fatal(err)
		}
		const ref = "vault:browser/test-pass"
		const origin = "https://example.test"
		put := func(value string) {
			t.Helper()
			if _, err := secrets.PutSecret(ctx, ref, "password", value); err != nil {
				t.Fatal(err)
			}
		}
		put("initial")
		state := bootState{registry: db, providerVault: secrets}
		var cfg browser.ServiceConfig
		state.configureLogin(&cfg)
		a := browser.Actor{
			ID:          "operator",
			Kind:        browser.ActorHuman,
			IsOperator:  true,
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-login",
		}
		if _, err := cfg.Login.Policy.SetVaultPolicy(
			ctx,
			a,
			browser.SetVaultPolicyRequest{Ref: ref, AllowedOrigins: []string{origin}},
		); err != nil {
			t.Fatal(err)
		}
		put("rotated")
		data, err := cfg.Login.Reader.ReadBrowserSecret(ctx, a, ref, origin)
		if err != nil {
			t.Fatal(err)
		}
		defer clear(data)
		if string(data) != "rotated" {
			t.Fatal("Rotation lost the binding.")
		}
		deny := func(actor browser.Actor, host string) {
			t.Helper()
			value, err := cfg.Login.Reader.ReadBrowserSecret(ctx, actor, ref, host)
			if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeSecretOriginMismatch}) || len(value) > 0 {
				t.Fatal("The Vault reader accepted a stale or foreign grant.")
			}
		}
		for _, owner := range []string{"other", "@user"} {
			t.Run("Should apply the shared origin grant to "+owner, func(t *testing.T) {
				peer := a
				peer.WorkspaceID = owner
				value, err := cfg.Login.Reader.ReadBrowserSecret(ctx, peer, ref, origin)
				equal := string(value) == "rotated"
				clear(value)
				if err != nil || !equal {
					t.Fatal("The shared origin grant did not apply to the other owner.")
				}
			})
		}
		foreign := a
		foreign.ProfileID = "other"
		deny(foreign, origin)
		deny(a, "https://other.test")
		if err := secrets.DeleteSecret(ctx, ref); err != nil {
			t.Fatal(err)
		}
		put("replacement")
		deny(a, origin)
		rows, err := cfg.Login.ListPolicies(ctx, a)
		if err != nil || len(rows) != 0 {
			t.Fatalf("Policies after deletion = %d, error = %v", len(rows), err)
		}
	})
}
