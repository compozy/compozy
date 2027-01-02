//go:build integration

package credential_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

type approvalFixture struct {
	*credential.Engine
	db        *globaldb.GlobalDB
	key       *ecdsa.PrivateKey
	caller    credential.Caller
	phone     credential.Actor
	now       time.Time
	input     credential.RequestInput
	describe  func()
	prompt    string
	readError error
	reads     atomic.Int32
	cross     bool
	kind      string
}

func (f *approvalFixture) Check(context.Context) (credential.SourceInfo, error) {
	return credential.SourceInfo{}, nil
}
func (f *approvalFixture) Items(context.Context) ([]credential.Item, error) { return nil, nil }
func (f *approvalFixture) Describe(context.Context, credential.Ref) (credential.Field, error) {
	if f.describe != nil {
		f.describe()
	}
	return credential.Field{
		ID:   credential.FieldID{VaultID: "vault", ItemID: "item", FieldID: "field"},
		Kind: f.kind,
	}, nil
}
func (f *approvalFixture) Read(context.Context, credential.FieldID) (credential.Secret, error) {
	n := f.reads.Add(1)
	if f.cross && n == 1 {
		f.now = f.now.Add(30 * time.Second)
	}
	return credential.NewSecret("synthetic"), f.readError
}

func newApprovalFixture(t *testing.T) *approvalFixture {
	t.Helper()
	ctx := t.Context()
	paths, err := config.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile, globaldb.WithDaemonUpgradeAuthority(paths))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &approvalFixture{
		db:     db,
		key:    key,
		now:    time.Now().UTC().Truncate(30 * time.Second),
		kind:   "concealed",
		prompt: "input",
		caller: credential.Caller{SessionID: "s", ProfileID: store.DefaultProfileID, WorkspaceID: "ws"},
		phone:  credential.Actor{DeviceID: "phone", Kind: remoteproto.DeviceKindMobile},
		input: credential.RequestInput{
			SessionID: "s",
			Purpose:   "test",
			Fields:    []credential.FieldBinding{{Env: "TOKEN", Ref: "op://vault/item/password"}},
			Use:       credential.Destination{Command: &credential.Command{Command: "deploy", Cwd: t.TempDir()}},
		},
	}
	stamp := store.FormatTimestamp(f.now)
	if _, err := db.DB().
		ExecContext(ctx, `INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES('ws',?,'[]','test',?,?)`, t.TempDir(), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s", "other"} {
		if _, err := db.DB().
			ExecContext(ctx, `INSERT INTO sessions(id,profile_id,agent_name,workspace_id,session_type,state,created_at,updated_at) VALUES(?,?,'coder','ws','user','active',?,?)`, id, store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	f.connect(t, "", "first")
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return f.now }
	if err := db.CredentialTransaction(ctx, clock, func(tx credential.Transaction, at time.Time) error {
		k := credential.Approver{
			Key:        remoteproto.ApprovalKey{KeyID: "key", DeviceID: "phone", PublicKey: der},
			Name:       "Phone",
			Kind:       remoteproto.DeviceKindMobile,
			State:      "pending",
			Generation: 1,
			Subject:    []byte("{}"),
			CreatedAt:  at,
			ExpiresAt:  at.Add(time.Minute),
		}
		if err := tx.Register(k); err != nil {
			return err
		}
		return tx.Activate(k, "operator", "")
	}); err != nil {
		t.Fatal(err)
	}
	f.Engine = credential.New(
		credential.Options{
			Store:      db,
			Clock:      clock,
			Authorized: func(_ context.Context, id remoteproto.DeviceID) bool { return id == "phone" },
			Acquire:    func(context.Context, string, string) (credential.Source, func(), error) { return f, func() {}, nil },
			Prompt: func(context.Context, credential.Caller, string) (credential.Prompt, error) {
				return credential.Prompt{InputRequestID: f.prompt}, nil
			},
		},
	)
	return f
}

func (f *approvalFixture) connect(t *testing.T, old, id string) {
	t.Helper()
	_, generation, err := f.db.CredentialSource(t.Context(), store.DefaultProfileID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.db.ChangeCredentialSource(
		t.Context(),
		globaldb.CredentialSourceChange{
			ProfileID:        store.DefaultProfileID,
			ExpectedSourceID: old,
			AuthorityID:      "authority",
			Generation:       generation,
			Source: &globaldb.CredentialSource{
				ProfileID:   store.DefaultProfileID,
				SourceID:    id,
				VaultsJSON:  "[]",
				ConnectedAt: f.now,
				CheckedAt:   f.now,
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
}
func (f *approvalFixture) request(t *testing.T) credential.Request {
	t.Helper()
	r, err := f.Request(t.Context(), f.caller, f.input)
	if err != nil || r.RequestID == "" {
		t.Fatal("create request", err)
	}
	return r
}
func (f *approvalFixture) proof(t *testing.T, r credential.Request, scope string) remoteproto.ApprovalProof {
	t.Helper()
	enc := base64.RawURLEncoding
	nonce := make([]byte, 16)
	rand.Read(nonce)
	st := remoteproto.CredentialStatement{
		Version:       1,
		Purpose:       "request",
		SubjectID:     r.RequestID,
		SubjectDigest: r.SubjectDigest,
		AuthorityID:   "authority",
		DeviceID:      "phone",
		KeyID:         "key",
		Scope:         scope,
		IssuedAt:      f.now.Unix(),
		JTI:           enc.EncodeToString(nonce),
	}
	if scope == "session" {
		st.Seconds = 3600
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	input := enc.EncodeToString(
		[]byte(`{"alg":"ES256","typ":"compozy-credential-approval+jwt","kid":"key"}`),
	) + "." + enc.EncodeToString(
		raw,
	)
	sum := sha256.Sum256([]byte(input))
	a, b, err := ecdsa.Sign(rand.Reader, f.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	a.FillBytes(sig[:32])
	b.FillBytes(sig[32:])
	return remoteproto.ApprovalProof{JWS: input + "." + enc.EncodeToString(sig)}
}
func (f *approvalFixture) grant(t *testing.T, scope string) (credential.Use, string) {
	t.Helper()
	ctx := t.Context()
	r := f.request(t)
	approved, err := f.Approve(ctx, f.phone, r.RequestID, f.proof(t, r, scope))
	if err != nil || approved.Grant == nil {
		t.Fatal("approve", err)
	}
	u, _, _, err := f.ResolveUse(
		ctx,
		f.caller,
		f.input.Use,
		[]credential.FieldBinding{{Env: "TOKEN", Ref: "op://v/i/f"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := u.Digest()
	if err != nil || digest != r.UseDigest {
		t.Fatal("reference aliases changed the digest", err)
	}
	return u, approved.Grant.GrantID
}
func (f *approvalFixture) stop(ctx context.Context) error {
	_, err := f.db.DB().ExecContext(ctx, "UPDATE sessions SET state='stopped',stop_reason='user_canceled' WHERE id='s'")
	return err
}
func TestCredentialDecisions(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"operator", "agent"} {
		t.Run("Should wake the agent for a shared request initiated by the "+first, func(t *testing.T) {
			t.Parallel()
			f := newApprovalFixture(t)
			agent := f.input.Use
			operator := credential.SavedCommand(agent.Command)
			f.input.Use = agent
			if first == "operator" {
				f.input.Use = operator
			}
			one := f.request(t)
			if bytes.Contains(one.Subject, []byte(`"requested_by":"operator"`)) != (first == "operator") {
				t.Fatal("wrong requester in the signed subject")
			}
			f.input.Use = operator
			if first == "operator" {
				f.input.Use = agent
			}
			two := f.request(t)
			if one.RequestID != two.RequestID || !bytes.Equal(one.Subject, two.Subject) {
				t.Fatal("the second caller changed the pending request")
			}
			result, err := f.Approve(t.Context(), f.phone, one.RequestID, f.proof(t, one, credential.ScopeSession))
			if err != nil || result.WakeState != credential.WakeDue {
				t.Fatalf("shared request wake = %q, %v", result.WakeState, err)
			}
		})
	}
	t.Run("Should cancel a pending credential at stop commit before process exit", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		r := f.request(t)
		ctx := t.Context()
		if _, err := f.db.DB().ExecContext(ctx, "UPDATE sessions SET state='stopping' WHERE id='s'"); err != nil {
			t.Fatal(err)
		}
		if err := f.Engine.CancelSessionRequests(ctx, "s"); err != nil {
			t.Fatal(err)
		}
		got, err := f.Engine.Read(ctx, r.RequestID, f.caller)
		if err != nil || got.Status != credential.RequestCanceled || got.Reason != "session_ended" {
			t.Fatalf("request=%+v, error=%v", got, err)
		}
	})
	t.Run("Should read committed requests while a decision holds the writer (IT-002)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		r := f.request(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		err := f.db.CredentialTransaction(
			ctx,
			func() time.Time { return f.now },
			func(tx credential.Transaction, _ time.Time) error {
				if _, err := tx.Settle(
					r.RequestID,
					credential.Decision{Status: "denied", Actor: "operator"},
				); err != nil {
					return err
				}
				filter := credential.Filter{Session: "s", Limit: 10}
				rows, _, err := f.List(ctx, filter)
				if err != nil {
					return err
				}
				if len(rows) != 1 || rows[0].RequestID != r.RequestID {
					return errors.New("pending page saw an uncommitted decision")
				}
				if row, err := f.Engine.Read(ctx, r.RequestID, f.caller); err != nil || row.Status != "pending" {
					return fmt.Errorf("read pending request: %s, %v", row.Status, err)
				}
				if _, err := f.Context(ctx); err != nil {
					return err
				}
				if _, err := f.LookupKey(ctx, "key"); err != nil {
					return err
				}
				if _, err := f.Grants(ctx, filter); err != nil {
					return err
				}
				if _, err := f.History(ctx, filter); err != nil {
					return err
				}
				if _, _, err := f.db.CredentialSource(ctx, f.caller.ProfileID); err != nil {
					return err
				}
				if _, _, _, err := f.ResolveUse(ctx, f.caller, f.input.Use, f.input.Fields); err != nil {
					return err
				}
				_, err = f.Sweep(ctx, false, "")
				return err
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if row, err := f.Engine.Read(ctx, r.RequestID, f.caller); err != nil || row.Status != "denied" {
			t.Fatal("missing committed decision", err)
		}
	})
	t.Run("Should commit the decision with the grant and wake and authenticate retries (IT-002)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		ctx := t.Context()
		r := f.request(t)
		p := f.proof(t, r, "once")
		if _, err := f.Approve(
			ctx,
			credential.Actor{DeviceID: "local", LocalOperator: true},
			r.RequestID,
			p,
		); err == nil {
			t.Fatal("phone proof from local operator")
		}
		result, err := f.Approve(ctx, f.phone, r.RequestID, p)
		if err != nil || result.Grant == nil || result.WakeState != "due" {
			t.Fatal("approve", err)
		}
		f.now = f.now.Add(3 * time.Minute)
		retry, err := f.Approve(ctx, f.phone, r.RequestID, p)
		if err != nil || retry.Grant == nil || retry.Grant.GrantID != result.Grant.GrantID {
			t.Fatal("retry", err)
		}
		if _, err := f.Approve(
			ctx,
			f.phone,
			r.RequestID,
			f.proof(t, r, "once"),
		); !errors.Is(
			err,
			credential.ErrAlreadyResolved,
		) {
			t.Fatal("new proof", err)
		}
		attention, err := f.db.GetSessionAttention(ctx, "s")
		if err != nil || attention.PendingCredentialCount != 0 || attention.AttentionRevision != 2 {
			t.Fatal("attention", err)
		}
		wakes, err := f.db.DueCredentialWakes(ctx)
		if err != nil || len(wakes) != 1 || wakes[0].RequestID != r.RequestID {
			t.Fatal("wake", err)
		}
	})
	t.Run("Should settle expired requests before returning detail and list results (IT-002)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		ctx := t.Context()
		first := f.request(t)
		f.input.Use.Command.Args = []string{"other"}
		second := f.request(t)
		f.now = first.ExpiresAt
		row, err := f.Engine.Read(ctx, first.RequestID, f.caller)
		if err != nil || row.Status != "expired" {
			t.Fatal("detail expiry", err)
		}
		rows, recent, err := f.List(ctx, credential.Filter{Session: "s", Limit: 10})
		if err != nil || len(rows) != 0 || len(recent) != 2 {
			t.Fatal("list expiry", err)
		}
		row, err = f.Engine.Read(ctx, second.RequestID, f.caller)
		if err != nil || row.Status != "expired" || row.WakeState != "due" {
			t.Fatal("missing wake", err)
		}
		attention, err := f.db.GetSessionAttention(ctx, "s")
		if err != nil || attention.PendingCredentialCount != 0 || attention.AttentionRevision != 4 {
			t.Fatal("expiry revisions", err)
		}
	})
	t.Run(
		"Should expire an unattended request while another session blocks wake delivery (IT-002)",
		func(t *testing.T) {
			t.Parallel()
			f := newApprovalFixture(t)
			ctx := t.Context()
			pending := f.request(t)
			f.caller.SessionID, f.input.SessionID = "other", "other"
			other := f.request(t)
			if _, err := f.Deny(ctx, f.phone, other.RequestID); err != nil {
				t.Fatal(err)
			}

			var atDeadline atomic.Bool
			committed := make(chan credential.Request, 1)
			worker := credential.New(credential.Options{
				Store: f.db,
				Clock: func() time.Time {
					if atDeadline.Load() {
						return pending.ExpiresAt
					}
					return pending.ExpiresAt.Add(-250 * time.Millisecond)
				},
				AfterCommit: func(_ context.Context, change credential.Change) {
					if change.Request != nil {
						committed <- *change.Request
					}
				},
			})
			started, exited := make(chan struct{}), make(chan struct{})
			worker.EnableWakes(func(ctx context.Context) error {
				close(started)
				<-ctx.Done()
				close(exited)
				return ctx.Err()
			})
			runCtx, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				worker.Run(runCtx)
			}()
			t.Cleanup(func() {
				cancel()
				testutil.Receive(t, "credential worker shutdown", 2*time.Second, done)
				select {
				case <-exited:
				default:
					t.Error("Run returned before the wake worker stopped")
				}
			})
			testutil.Receive(t, "blocked wake delivery", 2*time.Second, started)
			wakes, err := f.db.DueCredentialWakes(ctx)
			if err != nil || len(wakes) != 1 || wakes[0].RequestID != other.RequestID {
				t.Fatal("expected only the denied request before the deadline", err)
			}
			// Only the scheduled timer can start another sweep.
			atDeadline.Store(true)
			r := testutil.Receive(t, "scheduled expiry", 3*time.Second, committed)
			if r.RequestID != pending.RequestID || r.Status != credential.RequestExpired ||
				!r.DecidedAt.Equal(pending.ExpiresAt) {
				t.Fatal("incorrect expiry decision")
			}
			wakes, err = f.db.DueCredentialWakes(ctx)
			if err != nil || len(wakes) != 2 || wakes[1].RequestID != pending.RequestID ||
				wakes[1].Status != credential.RequestExpired {
				t.Fatal("missing durable expiry wake", err)
			}
			attention, err := f.db.GetSessionAttention(ctx, pending.SessionID)
			if err != nil || attention.PendingCredentialCount != 0 || attention.AttentionRevision != 2 {
				t.Fatal("incorrect expiry attention", err)
			}
		},
	)
	t.Run("Should expire unattended requests at the deadline and reject late denial (IT-002)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		ctx := t.Context()
		r := f.request(t)
		f.input.Use.Command.Args = []string{"second"}
		second := f.request(t)
		f.now = r.ExpiresAt.Add(-time.Second)
		next, err := f.Sweep(ctx, false, "")
		if err != nil || !next.Equal(r.ExpiresAt) {
			t.Fatal("early expiry", err)
		}
		f.now = r.ExpiresAt
		late, err := f.Deny(ctx, f.phone, second.RequestID)
		if !errors.Is(err, credential.ErrAlreadyResolved) || late.Status != "expired" {
			t.Fatal("late denial", err)
		}
		if _, err := f.Sweep(ctx, false, ""); err != nil {
			t.Fatal(err)
		}
		wakes, err := f.db.DueCredentialWakes(ctx)
		if err != nil || len(wakes) != 2 || wakes[0].Status != "expired" {
			t.Fatal("unattended expiry", err)
		}
	})
	t.Run("Should record the device of a remote denial", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		denied, err := f.Deny(t.Context(), f.phone, f.request(t).RequestID)
		if err != nil || denied.Status != credential.RequestDenied || denied.DecidedBy != "operator:phone" {
			t.Fatalf("Deny() = %q by %q, %v", denied.Status, denied.DecidedBy, err)
		}
		name, err := f.DeviceName(t.Context(), f.phone.DeviceID)
		if err != nil || name == "" {
			t.Fatalf("DeviceName() = %q, %v", name, err)
		}
	})
	for _, cause := range []string{"stop", "source", "prompt"} {
		t.Run(
			"Should leave no pending request after a concurrent "+cause+" change during Describe (IT-002)",
			func(t *testing.T) {
				t.Parallel()
				f := newApprovalFixture(t)
				ctx := t.Context()
				switch cause {
				case "stop":
					f.describe = func() {
						if err := f.stop(ctx); err != nil {
							t.Fatal(err)
						}
					}
				case "source":
					f.describe = func() { f.connect(t, "first", "second") }
				case "prompt":
					f.input.Use = credential.Destination{TerminalID: "term"}
					f.input.Fields[0].Prompt = true
					f.input.Fields[0].Env = ""
					f.describe = func() { f.prompt = "" }
				}
				r, err := f.Request(ctx, f.caller, f.input)
				if cause == "prompt" && (err != nil || r.Reason != "prompt_closed") || cause != "prompt" && err == nil {
					t.Fatal(cause, err)
				}
				a, err := f.db.GetSessionAttention(ctx, "s")
				if err != nil || a.PendingCredentialCount != 0 {
					t.Fatal("open request", err)
				}
			},
		)
	}
	names := []string{"approve", "deny", "cancel", "expire", "stop"}
	for i, left := range names {
		for _, right := range names[i+1:] {
			t.Run(fmt.Sprintf("Should choose one decision for %s and %s (IT-002)", left, right), func(t *testing.T) {
				t.Parallel()
				f := newApprovalFixture(t)
				ctx := t.Context()
				r := f.request(t)
				if left == "expire" || right == "expire" {
					f.now = r.ExpiresAt
				}
				p := f.proof(t, r, "once")
				attempt := func(name string) error {
					switch name {
					case "approve":
						_, err := f.Approve(ctx, f.phone, r.RequestID, p)
						return err
					case "deny":
						_, err := f.Deny(ctx, f.phone, r.RequestID)
						return err
					case "cancel":
						_, err := f.Cancel(ctx, f.caller, r.RequestID)
						return err
					case "expire":
						_, err := f.Sweep(ctx, false, "")
						return err
					default:
						return f.stop(ctx)
					}
				}
				results := make(chan error, 2)
				for _, name := range []string{left, right} {
					go func() { results <- attempt(name) }()
				}
				for range 2 {
					if err := <-results; err != nil && !errors.Is(err, credential.ErrAlreadyResolved) {
						t.Fatal(err)
					}
				}
				final, err := f.Engine.Read(ctx, r.RequestID, f.caller)
				if err != nil || final.Status == "pending" || (final.Grant != nil) != (final.Status == "approved") {
					t.Fatal("decision", err)
				}
				a, err := f.db.GetSessionAttention(ctx, "s")
				if err != nil || a.PendingCredentialCount != 0 || a.AttentionRevision != 2 {
					t.Fatal("attention", err)
				}
			})
		}
	}
}

type receiptRetryStore struct {
	credential.Store
	failWrite func() error
}

func (s *receiptRetryStore) CredentialTransaction(
	ctx context.Context, clock func() time.Time, fn func(credential.Transaction, time.Time) error,
) error {
	if s.failWrite != nil {
		return s.failWrite()
	}
	return s.Store.CredentialTransaction(ctx, clock, fn)
}

// Pause after the sweep takes its batch and before its receipt write fails.
func (s *receiptRetryStore) pauseSweep(t *testing.T, engine *credential.Engine) func() {
	t.Helper()
	ctx := t.Context()
	started, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s.failWrite = func() error {
		close(started)
		select {
		case <-resume:
			return context.DeadlineExceeded
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var sweepErr error
	go func() {
		defer close(done)
		_, sweepErr = engine.Sweep(ctx, false, "")
	}()
	t.Cleanup(func() { testutil.Receive(t, "receipt sweep shutdown", 5*time.Second, done) })
	testutil.Receive(t, "detached receipt write", 5*time.Second, started)
	return func() {
		t.Helper()
		close(resume)
		testutil.Receive(t, "receipt retry", 5*time.Second, done)
		if sweepErr != nil {
			t.Fatal(sweepErr)
		}
	}
}

func TestCredentialLeases(t *testing.T) {
	t.Parallel()
	t.Run("Should give one caller the claim and return it only for a proven failure (IT-005)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		ctx := t.Context()
		u, _ := f.grant(t, "once")
		f.readError = credential.ErrSourceUnavailable
		if _, err := f.Lease(ctx, u); !errors.Is(err, credential.ErrSourceUnavailable) {
			t.Fatal(err)
		}
		f.readError = nil
		type result struct {
			lease credential.Lease
			err   error
		}
		results := make(chan result, 2)
		for range 2 {
			go func() { l, err := f.Lease(ctx, u); results <- result{l, err} }()
		}
		a, b := <-results, <-results
		if a.err != nil {
			a, b = b, a
		}
		if a.err != nil || !errors.Is(b.err, credential.ErrApprovalRequired) {
			t.Fatal("claim", a.err, b.err)
		}
		if err := a.lease.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if err := a.lease.Finish(ctx, credential.Receipt{Outcome: credential.NotStarted}); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(time.Second)
		l, err := f.Lease(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if err := l.Finish(
			ctx,
			credential.Receipt{Outcome: credential.Delivered, ErrorCode: "observation_failed"},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Lease(ctx, u); !errors.Is(err, credential.ErrApprovalRequired) {
			t.Fatal("reused delivered grant", err)
		}
		history, err := f.History(ctx, credential.Filter{Limit: 10})
		if err != nil || len(history) != 3 || history[0].Result != "delivered" || history[1].Result != "failed" ||
			history[2].Result != "failed" {
			t.Fatal("history", err)
		}
		after, err := f.History(
			ctx,
			credential.Filter{Stamp: history[0].UsedAt.Unix(), Cursor: history[0].UseID, Limit: 10},
		)
		if err != nil || len(after) != 2 || after[0].UseID != history[1].UseID {
			t.Fatal("history cursor", err)
		}
	})
	for _, cause := range []string{"revoke", "expiry", "stop", "replace"} {
		t.Run("Should reject a start after "+cause+" during delivery (IT-005)", func(t *testing.T) {
			t.Parallel()
			f := newApprovalFixture(t)
			ctx := t.Context()
			u, id := f.grant(t, "once")
			l, err := f.Lease(ctx, u)
			if err != nil {
				t.Fatal(err)
			}
			switch cause {
			case "revoke":
				if err := f.Revoke(ctx, f.phone, id); err != nil {
					t.Fatal(err)
				}
			case "expiry":
				f.now = f.now.Add(time.Hour)
			case "stop":
				if err := f.stop(ctx); err != nil {
					t.Fatal(err)
				}
			case "replace":
				f.connect(t, "first", "replacement")
			}
			if err := l.Start(ctx); err == nil || cause == "replace" && !errors.Is(err, credential.ErrSourceChanged) {
				t.Fatal("gate", err)
			}
			rows, err := f.Grants(ctx, credential.Filter{Limit: 2})
			if err != nil || len(rows) != 0 {
				t.Fatal("grant resurrected", err)
			}
			uses, err := f.History(ctx, credential.Filter{Limit: 2})
			if err != nil || len(uses) != 1 || uses[0].Result != "failed" {
				t.Fatal("failed use", err)
			}
		})
	}
	for _, phase := range []string{"reading", "starting", "unknown", "retry"} {
		t.Run("Should recover the correct outcome after "+phase+" (IT-005)", func(t *testing.T) {
			t.Parallel()
			f := newApprovalFixture(t)
			ctx := t.Context()
			u, _ := f.grant(t, "once")
			l, err := f.Lease(ctx, u)
			if err != nil {
				t.Fatal(err)
			}
			if phase != "reading" {
				if err := l.Start(ctx); err != nil {
					t.Fatal(err)
				}
			}
			want := "unknown"
			switch phase {
			case "unknown":
				if err := l.Finish(ctx, credential.Receipt{}); err != nil {
					t.Fatal(err)
				}
			case "retry":
				if _, err := f.db.DB().
					ExecContext(ctx, `CREATE TRIGGER fail_receipt BEFORE UPDATE OF result ON credential_uses BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
				if err := l.Finish(ctx, credential.Receipt{Outcome: credential.Delivered}); err == nil {
					t.Fatal("missing injected failure")
				}
				if _, err := f.db.DB().ExecContext(ctx, "DROP TRIGGER fail_receipt"); err != nil {
					t.Fatal(err)
				}
				if _, err := f.Sweep(ctx, false, ""); err != nil {
					t.Fatal(err)
				}
				want = "delivered"
			default:
				if _, err := f.Sweep(ctx, true, ""); err != nil {
					t.Fatal(err)
				}
				if phase == "reading" {
					want = "failed"
				}
			}
			rows, err := f.History(ctx, credential.Filter{Limit: 2})
			if err != nil || len(rows) != 1 || rows[0].Result != want {
				t.Fatal("receipt", err)
			}
			g, err := f.Grants(ctx, credential.Filter{Limit: 2})
			if err != nil || phase == "reading" && (len(g) != 1 || g[0].State != "active") ||
				phase != "reading" && len(g) != 0 {
				t.Fatal("grant recovery", err)
			}
		})
	}
	for _, tc := range []struct {
		name                 string
		delivery, annotation error
		overlap              bool
	}{
		{"a failed delivery receipt", context.DeadlineExceeded, nil, false},
		{"a failed stdin annotation", nil, context.DeadlineExceeded, false},
		{"an annotation during a failed retry", context.DeadlineExceeded, context.DeadlineExceeded, false},
		{"two overlapping sweeps", context.DeadlineExceeded, context.DeadlineExceeded, true},
	} {
		t.Run("Should record one incomplete stdin use after "+tc.name+" (IT-005)", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := newApprovalFixture(t)
			u, _ := f.grant(t, "session")
			u.Bindings[0].Env, u.Bindings[0].Stdin = "", true
			db := &receiptRetryStore{Store: f.db}
			var events []string
			engine := credential.New(credential.Options{
				AfterCommit: func(_ context.Context, change credential.Change) {
					if change.Use != nil {
						events = append(events, change.Use.UseID)
					}
				},
				Store: db,
				Clock: func() time.Time { return f.now },
				Acquire: func(context.Context, string, string) (credential.Source, func(), error) {
					return f, func() {}, nil
				},
			})
			l, err := engine.Lease(ctx, u)
			if err != nil {
				t.Fatal(err)
			}
			if err := l.Start(ctx); err != nil {
				t.Fatal(err)
			}
			marker, ok := l.(interface {
				MarkStdinIncomplete(context.Context, string) error
			})
			if !ok {
				t.Fatal("lease cannot record a late stdin failure")
			}
			if tc.delivery != nil {
				db.failWrite = func() error { return tc.delivery }
			}
			receipt := credential.Receipt{Outcome: credential.Delivered, TerminalID: "term"}
			if err := l.Finish(ctx, receipt); !errors.Is(err, tc.delivery) {
				t.Fatalf("unexpected receipt result: %v", err)
			}
			annotate := func() {
				t.Helper()
				db.failWrite = nil
				if tc.annotation != nil {
					db.failWrite = func() error { return tc.annotation }
				}
				if err := marker.MarkStdinIncomplete(ctx, "term"); !errors.Is(err, tc.annotation) {
					t.Fatalf("unexpected annotation result: %v", err)
				}
			}
			if tc.overlap {
				failDelivery := db.pauseSweep(t, engine)
				annotate()
				failAnnotation := db.pauseSweep(t, engine)
				failDelivery()
				failAnnotation()
			} else if tc.delivery != nil && tc.annotation != nil {
				// Schedule the writer between the worker's dequeue and the failed retry.
				db.failWrite = func() error {
					annotate()
					return tc.delivery
				}
				if _, err := engine.Sweep(ctx, false, ""); err != nil {
					t.Fatal(err)
				}
			} else {
				annotate()
			}
			db.failWrite = nil
			if _, err := engine.Sweep(ctx, false, ""); err != nil {
				t.Fatal(err)
			}
			rows, err := f.History(ctx, credential.Filter{Limit: 2})
			if err != nil || len(rows) != 1 || rows[0].Result != "delivered" ||
				rows[0].TerminalID != "term" || rows[0].ErrorCode != credential.StdinIncompleteCode {
				t.Fatalf("missing stdin failure on the delivered use: %v", err)
			}
			if len(events) != 1 || events[0] != rows[0].UseID {
				t.Fatalf("expected one event for the stored use, got %d", len(events))
			}
		})
	}
	t.Run("Should refresh a code after read and gate boundaries and limit session access (IT-005)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		ctx := t.Context()
		f.cross = true
		f.kind = "one_time_code"
		u, _ := f.grant(t, "session")
		for i := range 2 {
			l, err := f.Lease(ctx, u)
			if err != nil {
				t.Fatal(err)
			}
			if i == 1 {
				f.now = f.now.Add(30 * time.Second)
			}
			if err := l.Start(ctx); err != nil {
				t.Fatal(err)
			}
			if err := l.Finish(ctx, credential.Receipt{Outcome: credential.Delivered}); err != nil {
				t.Fatal(err)
			}
		}
		if f.reads.Load() != 4 {
			t.Error("stale code was not read again")
		}
		other := u
		other.SessionID = "other"
		if _, err := f.Lease(ctx, other); err == nil {
			t.Error("another session received access")
		}
		u.Bindings[0].Field.FieldID = "another"
		if _, err := f.Lease(ctx, u); err == nil {
			t.Error("another field received access")
		}
		u.Bindings[0].Field.FieldID = "field"
		f.now = f.now.Add(time.Hour)
		if _, err := f.Lease(ctx, u); err == nil {
			t.Error("expired access")
		}
	})
	t.Run("Should admit one request for the last session slot (IT-001)", func(t *testing.T) {
		t.Parallel()
		f := newApprovalFixture(t)
		ctx := t.Context()
		for i := range 4 {
			f.input.Use.Command.Args = []string{fmt.Sprint(i)}
			f.request(t)
		}
		done := make(chan error, 2)
		for _, name := range []string{"a", "b"} {
			go func() {
				input := f.input
				command := *input.Use.Command
				command.Args = []string{name}
				input.Use.Command = &command
				_, err := f.Request(ctx, f.caller, input)
				done <- err
			}()
		}
		a, b := <-done, <-done
		if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), credential.ErrRequestLimit) {
			t.Fatal("fifth slot", a, b)
		}
	})
}
