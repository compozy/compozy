//go:build integration

package credential_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/credential/onepassword"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/vault"
)

const otherSourceProfile = "01K00000000000000000000091"

type admissionSource struct {
	credential.Source
	beforeList func()
	omit       bool
	closed     bool
}

func (s *admissionSource) Close() { s.closed = true }
func (s *admissionSource) Pin() (credential.Source, func(), error) {
	pin := *s
	return &pin, pin.Close, nil
}
func (s *admissionSource) Check(context.Context) (credential.SourceInfo, error) {
	if s.closed {
		return credential.SourceInfo{}, credential.ErrSourceChanged
	}
	return credential.SourceInfo{Vaults: []credential.Vault{{ID: "vault", Name: "Agents", Items: 1}}}, nil
}
func (s *admissionSource) Items(context.Context) ([]credential.Item, error) {
	if s.beforeList != nil {
		s.beforeList()
	}
	if s.omit {
		return []credential.Item{{VaultID: "other", ItemID: "item"}}, nil
	}
	return []credential.Item{{VaultID: "vault", ItemID: "item"}}, nil
}

type sourceFixture struct {
	*onepassword.Manager
	vault    *vault.Service
	db       *globaldb.GlobalDB
	rejected bool
	next     *admissionSource
}

func newSourceFixture(t *testing.T, db *globaldb.GlobalDB) *sourceFixture {
	t.Helper()
	if db == nil {
		paths, err := config.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		db, err = globaldb.OpenGlobalDB(t.Context(), paths.DatabaseFile, globaldb.WithDaemonUpgradeAuthority(paths))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	_, err := db.DB().ExecContext(t.Context(), `INSERT INTO profiles(id,name,color,icon,state,created_at)
 VALUES (?,'Other','#123456','circle','active','2026-01-01T00:00:00Z')`, otherSourceProfile)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := vault.NewService(db, config.NewVaultKeyProvider(filepath.Dir(db.Path()), os.LookupEnv))
	if err != nil {
		t.Fatal(err)
	}
	f := &sourceFixture{db: db, vault: secrets}
	f.Manager = onepassword.NewManager(
		db,
		secrets,
		func(context.Context, credential.Secret) (onepassword.Client, error) {
			if f.rejected {
				return nil, credential.ErrSourceRejected
			}
			if s := f.next; s != nil {
				f.next = nil
				return s, nil
			}
			return &admissionSource{}, nil
		},
	)
	t.Cleanup(f.Close)
	return f
}

func (f *sourceFixture) engine() *credential.Engine {
	return credential.New(credential.Options{Store: f.db, Acquire: f.Acquire,
		Authorized: func(_ context.Context, id remoteproto.DeviceID) bool { return id != "" }})
}

func (f *sourceFixture) save(t *testing.T, profile string, reset bool) string {
	t.Helper()
	row, _, err := f.Connect(t.Context(), profile, credential.NewSecret("synthetic-"+profile), reset)
	if err != nil || row.Revision == "" {
		t.Fatal("connection failed", err)
	}
	return row.Revision
}

func registration(t *testing.T, e *credential.Engine, actor credential.Actor) credential.ApproverInput {
	t.Helper()
	challenge, _, err := e.Challenge(t.Context(), actor, remoteproto.DeviceKindBrowser)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	raw, err := enc.DecodeString(challenge)
	if err != nil {
		t.Fatal("invalid registration")
	}
	data, err := json.Marshal(map[string]string{
		"type": "webauthn.create", "origin": "http://localhost", "challenge": remoteproto.CredentialDigest(raw),
	})
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("localhost"))
	auth := make([]byte, 71)
	copy(auth, hash[:])
	auth[32], auth[54] = 69, 16
	rand.Read(auth[55:])
	return credential.ApproverInput{
		Name:         "Browser",
		Registration: challenge,
		WebAuthn: &remoteproto.WebAuthnRegistration{
			CredentialID: enc.EncodeToString(auth[55:]), PublicKey: enc.EncodeToString(der), Algorithm: -7,
			ClientDataJSON: enc.EncodeToString(data), AuthenticatorData: enc.EncodeToString(auth),
		},
	}
}

func TestCredentialAdmission(t *testing.T) {
	t.Parallel()
	local := credential.Actor{DeviceID: credential.LocalDeviceID, LocalOperator: true}
	remote := credential.Actor{DeviceID: "desktop", Kind: remoteproto.DeviceKindDesktop}
	t.Run("Should accept the local key only once and reject an older generation (IT-013)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSourceFixture(t, nil)
		e := f.engine()
		if state, err := e.Context(ctx); err != nil || state.State != credential.AdmissionNever || state.Active != 0 {
			t.Fatal("unexpected admission", err)
		}
		f.save(t, store.DefaultProfileID, false)
		key, err := e.AddApprover(ctx, local, registration(t, e, local))
		if err != nil || key.State != credential.ApproverActive {
			t.Fatal("local key not active", err)
		}
		stale := registration(t, e, remote)
		f.save(t, store.DefaultProfileID, true)
		if _, err := e.AddApprover(ctx, remote, stale); !errors.Is(err, credential.ErrChallengeExpired) {
			t.Fatal("accepted a stale registration", err)
		}
		if state, err := e.Context(
			ctx,
		); err != nil || state.State != "open" || state.Active != 0 ||
			state.Generation != 2 {
			t.Fatal("reset did not reopen admission", err)
		}
	})
}

func TestCredentialFirstConfirmation(t *testing.T) {
	t.Parallel()
	local := credential.Actor{DeviceID: credential.LocalDeviceID, LocalOperator: true}
	remote := credential.Actor{DeviceID: "desktop", Kind: remoteproto.DeviceKindDesktop}
	t.Run(
		"Should serialize local code confirmation and keep admission closed across profiles (IT-013)",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := newSourceFixture(t, nil)
			f.save(t, store.DefaultProfileID, false)
			e := f.engine()
			var pending []credential.Approver
			for _, id := range []remoteproto.DeviceID{"a", "b"} {
				actor := credential.Actor{DeviceID: id, Kind: remoteproto.DeviceKindDesktop}
				k, err := e.AddApprover(ctx, actor, registration(t, e, actor))
				if err != nil || k.State != credential.ApproverPending {
					t.Fatal("remote key state", err)
				}
				pending = append(pending, k)
			}
			confirm := func(engine *credential.Engine, actor credential.Actor, k credential.Approver) error {
				_, err := engine.ConfirmApprover(ctx, actor, k.Key.KeyID, remoteproto.ComparisonCode(k.Subject), nil)
				return err
			}
			if !errors.Is(confirm(e, remote, pending[0]), credential.ErrApproverProofRequired) {
				t.Fatal("remote first confirmation")
			}
			results := make(chan error, 2)
			for _, k := range pending {
				go func() { results <- confirm(e, local, k) }()
			}
			first, second := <-results, <-results
			if (first == nil) == (second == nil) ||
				!errors.Is(errors.Join(first, second), credential.ErrApproverProofRequired) {
				t.Fatal("expected one first device", first, second)
			}
			state, err := e.Context(ctx)
			if err != nil || state.Active != 1 || state.State != "done" {
				t.Fatal("admission after race", err)
			}
			for _, k := range state.Keys {
				if err := e.RemoveApprover(ctx, local, k.Key.KeyID); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.Disconnect(ctx, store.DefaultProfileID); err != nil {
				t.Fatal(err)
			}
			f.save(t, otherSourceProfile, false)
			restarted := f.engine()
			k, err := restarted.AddApprover(ctx, remote, registration(t, restarted, remote))
			if err != nil || !errors.Is(confirm(restarted, local, k), credential.ErrApproverProofRequired) {
				t.Fatal("restarted engine reopened admission", err)
			}
			// This profile has no connection. One reset connects it and opens admission again.
			f.save(t, store.DefaultProfileID, true)
			if state, err := restarted.Context(
				ctx,
			); err != nil || state.Active != 0 ||
				state.State != credential.AdmissionOpen {
				t.Fatal("reset without a connection", err)
			}
		},
	)
}

func TestCredentialSourceChanges(t *testing.T) {
	t.Parallel()
	t.Run("Should cancel acquisition and close the late client during shutdown (IT-006)", func(t *testing.T) {
		t.Parallel()
		f := newSourceFixture(t, nil)
		profile := store.DefaultProfileID
		revision := f.save(t, profile, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		entered, unblock, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
		manager := onepassword.NewManager(
			f.db,
			f.vault,
			func(context.Context, credential.Secret) (onepassword.Client, error) {
				close(entered)
				<-unblock
				return &lateSource{admissionSource: &admissionSource{}, closed: closed}, nil
			},
		)
		defer manager.Close()
		done := make(chan error, 1)
		go func() {
			_, release, err := manager.Acquire(ctx, profile, revision)
			if release != nil {
				release()
			}
			done <- err
		}()
		select {
		case <-entered:
		case err := <-done:
			t.Fatal("client did not open", err)
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Error("acquire ignored cancellation", err)
			}
		case <-time.After(time.Second):
			t.Error("acquire blocked shutdown")
		}
		close(unblock)
		select {
		case <-closed:
		case <-time.After(time.Second):
			t.Fatal("late client not closed")
		}
	})
}

func TestCredentialConcurrentReplacement(t *testing.T) {
	t.Parallel()
	for _, reset := range []bool{false, true} {
		name := "disconnect"
		if reset {
			name = "reset"
		}
		t.Run("Should discard a replacement that finishes after "+name+" (IT-006)", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := newSourceFixture(t, nil)
			original := &admissionSource{}
			f.next = original
			old := f.save(t, store.DefaultProfileID, false)
			pin, release, err := f.Acquire(ctx, store.DefaultProfileID, old)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			var want string
			slow := &admissionSource{beforeList: func() {
				if reset {
					want = f.save(t, store.DefaultProfileID, true)
					return
				}
				if _, err := f.Disconnect(ctx, store.DefaultProfileID); err != nil {
					t.Fatal(err)
				}
			}}
			f.next = slow
			_, _, err = f.Connect(ctx, store.DefaultProfileID, credential.NewSecret("synthetic-replacement"), false)
			if !errors.Is(err, credential.ErrSourceChanged) || !slow.closed || !original.closed {
				t.Fatal("stale client", err)
			}
			if _, err := pin.Check(ctx); err != nil {
				t.Fatal("lost a pinned client", err)
			}
			if row, err := f.Status(ctx, store.DefaultProfileID); err != nil || row.Revision != want {
				t.Fatal("stale save", err)
			}
		})
	}
}

func TestCredentialReset(t *testing.T) {
	t.Parallel()
	t.Run("Should retain only matching vault and item IDs and reset all profiles (IT-006, IT-013)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		a := newApprovalFixture(t)
		f := newSourceFixture(t, a.db)
		f.save(t, otherSourceProfile, false)
		other := otherApprovalFixture(t, a)
		_, secondGrant := other.grant(t, credential.ScopeOnce)
		other.input.Use.Command.Command = "other command"
		secondRequest := other.request(t)
		_, grant := a.grant(t, credential.ScopeOnce)
		a.input.Use.Command.Command = "another"
		pending := a.request(t)
		revision := f.save(t, store.DefaultProfileID, false)
		assertSourceAccess(t, a, grant, pending.RequestID, true)
		f.rejected = true
		_, _, err := f.Connect(
			ctx,
			store.DefaultProfileID,
			credential.NewSecret("synthetic-"+store.DefaultProfileID),
			true,
		)
		if !errors.Is(err, credential.ErrSourceRejected) {
			t.Fatal("reset with rejected account", err)
		}
		f.rejected = false
		if s, err := f.Status(ctx, store.DefaultProfileID); err != nil || s.Revision != revision {
			t.Fatal("rejected reset changed source")
		}
		if s, err := a.Context(ctx); err != nil || s.Active != 1 || s.State != "done" {
			t.Fatal("rejected reset changed admission")
		}
		assertSourceAccess(t, a, grant, pending.RequestID, true)
		assertSourceAccess(t, other, secondGrant, secondRequest.RequestID, true)
		// The old service account can be lost too, so a reset takes another valid token.
		reset, _, err := f.Connect(ctx, store.DefaultProfileID, credential.NewSecret("different"), true)
		if err != nil || reset.LastReadAt.IsZero() || !reset.LastReadAt.Equal(reset.CheckedAt) {
			t.Fatal("reset did not return its successful read time", err)
		}
		saved, err := f.Status(ctx, store.DefaultProfileID)
		if err != nil || !saved.LastReadAt.Equal(reset.LastReadAt) {
			t.Fatal("reset did not persist its successful read time", err)
		}
		if token, err := f.vault.ResolveCredentialToken(
			ctx,
			store.DefaultProfileID,
		); err != nil ||
			token != "different" {
			t.Fatal("reset did not save its token", err)
		}
		assertSourceAccess(t, other, secondGrant, secondRequest.RequestID, false)
		assertSourceAccess(t, a, grant, pending.RequestID, false)
		if s, err := a.Context(ctx); err != nil || s.Active != 0 || s.State != "open" {
			t.Fatal("reset retained a device")
		}
		if s, err := f.Status(ctx, otherSourceProfile); err != nil || s.Revision != "" {
			t.Fatal("reset retained another source")
		}
		if _, err := f.vault.ResolveCredentialToken(ctx, otherSourceProfile); !errors.Is(err, vault.ErrSecretNotFound) {
			t.Fatal("reset retained another token")
		}
	})
}

func TestCredentialReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should end access when only the item ID matches (IT-006)", func(t *testing.T) {
		t.Parallel()
		a := newApprovalFixture(t)
		f := newSourceFixture(t, a.db)
		_, grant := a.grant(t, credential.ScopeOnce)
		a.input.Use.Command.Command = "another"
		pending := a.request(t)
		f.next = &admissionSource{omit: true}
		f.save(t, store.DefaultProfileID, false)
		assertSourceAccess(t, a, grant, pending.RequestID, false)
	})
}

func otherApprovalFixture(t *testing.T, a *approvalFixture) *approvalFixture {
	t.Helper()
	const id = "other-profile"
	stamp := store.FormatTimestamp(a.now)
	if _, err := a.db.DB().ExecContext(t.Context(),
		`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,session_type,state,created_at,updated_at)
 VALUES(?,?,'coder','ws','user','active',?,?)`, id, otherSourceProfile, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	other := &approvalFixture{
		Engine: a.Engine,
		db:     a.db,
		key:    a.key,
		phone:  a.phone,
		now:    a.now,
		input:  a.input,
		caller: a.caller,
	}
	other.caller.ProfileID = otherSourceProfile
	other.input.SessionID = id
	other.caller.SessionID = other.input.SessionID
	command := *a.input.Use.Command
	other.input.Use.Command = &command
	return other
}

func assertSourceAccess(t *testing.T, a *approvalFixture, grant, request string, active bool) {
	t.Helper()
	rows, err := a.Grants(t.Context(), credential.Filter{Profile: a.caller.ProfileID, Limit: 10})
	if err != nil || active && (len(rows) != 1 || rows[0].GrantID != grant) || !active && len(rows) != 0 {
		t.Fatal("incorrect grant retention", err)
	}
	row, err := a.Engine.Read(t.Context(), request, a.caller)
	want := credential.RequestPending
	if !active {
		want = credential.RequestCanceled
	}
	if err != nil || row.Status != want {
		t.Fatal("incorrect request retention", err)
	}
}

type lateSource struct {
	*admissionSource
	closed chan struct{}
}

func (s *lateSource) Close() { close(s.closed) }
