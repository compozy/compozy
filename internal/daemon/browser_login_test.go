package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/workspace"
)

type loginTestSessions struct {
	SessionManager
	wake    monitorWakeManagerStub
	commits []store.SessionAttentionCommit
}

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

func TestBrowserLoginBridge(t *testing.T) {
	t.Parallel()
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
			wake: monitorWakeManagerStub{status: &session.Info{ID: a.ID, State: session.StateActive}},
		}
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
		if len(sessions.commits) != 1 || sessions.commits[0].After.PendingClarifyCount != 1 ||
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
		foreign := a
		foreign.WorkspaceID = "other"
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
