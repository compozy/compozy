package remotehost

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/remoteproto"
)

func TestVerifyCaller(t *testing.T) {
	t.Parallel()

	t.Run("Should reserve a proof until the last valid second", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		f.now = f.now.Add(-30 * time.Second)
		got := f.verify(t, req, nil)
		if got.Kind != CallerComputer || got.DisplayName != "Work computer" || got.ComputerID != "source" ||
			got.DeviceID != f.principal.DeviceID || got.SessionID != "agent-session" {
			t.Fatalf("caller = %+v", got)
		}
		f.verify(t, req, ErrCallerInvalid)
		f.now = f.now.Add(90 * time.Second)
		f.verify(t, req, ErrCallerInvalid)
		f.now = f.now.Add(time.Second)
		f.verify(t, req, ErrCallerInvalid)
	})

	t.Run("Should admit exactly one concurrent request", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		const attempts = 16
		start := make(chan struct{})
		results := make(chan error, attempts)
		var workers sync.WaitGroup
		for range attempts {
			workers.Go(func() {
				<-start
				_, err := f.target.VerifyCaller(t.Context(), f.principal, req)
				results <- err
			})
		}
		close(start)
		workers.Wait()
		close(results)
		accepted := 0
		for err := range results {
			if err == nil {
				accepted++
			} else if !errors.Is(err, ErrCallerInvalid) {
				t.Fatal(err)
			}
		}
		if accepted != 1 {
			t.Fatalf("accepted %d calls", accepted)
		}
	})

	t.Run("Should reject the nonce from an earlier start before any directory read", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		f.target.callers = newCallerState()
		f.verify(t, req, ErrCallerStale)
		if f.reads != 0 {
			t.Fatal("read the directory for a stale call")
		}
		f.verify(t, f.sign(t), nil)
	})

	t.Run("Should reject outer destination selectors and missing principals before reservation", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		req.HasOuterDestination = true
		f.verify(t, req, ErrRemoteCallerOverride)
		req.HasOuterDestination = false
		if _, err := f.target.VerifyCaller(t.Context(), Principal{}, req); !errors.Is(err, ErrCallerInvalid) {
			t.Fatal(err)
		}
		changed := req
		changed.Input = []byte(`{"text":"other"}`)
		f.verify(t, changed, ErrCallerInvalid)
		f.verify(t, req, nil)
	})

	t.Run("Should refuse a full replay cache until its last valid second ends", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		for i := range maxCallerProofs {
			f.target.callers.seen[strconv.Itoa(i)] = f.now.Unix()
		}
		req := f.sign(t)
		f.verify(t, req, ErrCallerUnavailable)
		if ErrCallerUnavailable.Status != 503 || ErrCallerUnavailable.Details["retryable"] != "true" {
			t.Fatal("expected a retryable failure")
		}
		f.now = f.now.Add(time.Second)
		f.verify(t, req, nil)
	})

	t.Run("Should use a trusted key for one hour during a directory outage", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		f.directoryErr = context.DeadlineExceeded
		f.verify(t, req, ErrCallerUnavailable)
		f.directoryErr = nil
		f.verify(t, req, nil)
		f.directoryErr = context.DeadlineExceeded
		f.now = f.now.Add(time.Hour - time.Second)
		f.verify(t, f.sign(t), nil)
		if f.reads != 2 {
			t.Fatalf("directory reads = %d", f.reads)
		}
		f.now = f.now.Add(time.Second)
		f.verify(t, f.sign(t), ErrCallerUnavailable)
	})

	t.Run("Should refresh once for a rotated key and discard the old key after removal", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		f.verify(t, f.sign(t), nil)
		f.rotate(t, 2)
		f.item.Name = "Renamed"
		if got := f.verify(t, f.sign(t), nil); got.DisplayName != "Renamed" || f.reads != 2 {
			t.Fatalf("name = %q, reads = %d", got.DisplayName, f.reads)
		}
		pending := f.sign(t)
		f.rotate(t, 3)
		f.directoryErr = ErrMissing
		f.verify(t, f.sign(t), ErrCallerInvalid)
		f.verify(t, pending, ErrCallerInvalid)
	})

	t.Run("Should read only twice for an unknown kid on a cold cache", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		f.rotate(t, 2)
		f.verify(t, req, ErrCallerInvalid)
		if f.reads != 2 {
			t.Fatalf("directory reads = %d", f.reads)
		}
	})

	t.Run("Should reject a key from another account", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		f.item.AccountID = "other"
		f.verify(t, f.sign(t), ErrCallerInvalid)
	})

	t.Run("Should reject a proof that expires during the directory read", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.sign(t)
		f.target.opts.AccountComputer = func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
			f.now = f.now.Add(61 * time.Second)
			return f.item, nil
		}
		f.verify(t, req, ErrCallerInvalid)
	})

	t.Run("Should use only the account device name for a signed-in source without a link", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		f.source.store = &stubRemoteStore{}
		f.account.status.InstallationLinked = false
		req := f.sign(t)
		if req.ComputerProof != "" {
			t.Fatal("unexpected proof")
		}
		got := f.verify(t, req, nil)
		if got.Kind != CallerDevice || got.ComputerID != "" || got.DisplayName != "My device" || f.reads != 0 {
			t.Fatalf("caller = %+v", got)
		}
		f.account.devices = nil
		if got := f.verify(t, req, nil); got.DisplayName != "Another device" {
			t.Fatalf("fallback = %q", got.DisplayName)
		}
		req.ComputerProof = "malformed"
		f.verify(t, req, ErrCallerInvalid)
	})

	t.Run("Should fail without a device fallback when a linked source loses its key or identity", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		f.account.secret = ""
		req := f.request(t)
		if token, err := f.source.SignAgentCall(
			t.Context(),
			"target",
			req,
		); token != "" ||
			!errors.Is(err, ErrCallerUnavailable) {
			t.Fatalf("missing key: %v", err)
		}
		f.source.store = &stubRemoteStore{}
		if token, err := f.source.SignAgentCall(
			t.Context(),
			"target",
			req,
		); token != "" ||
			!errors.Is(err, ErrCallerUnavailable) {
			t.Fatalf("missing identity: %v", err)
		}
	})
}

type callerTestStore struct {
	*stubRemoteStore
	identity Identity
}

func (s *callerTestStore) RemoteIdentity(context.Context) (Identity, error) { return s.identity, nil }

type callerTestAccount struct {
	HostAccount
	status  account.Installation
	secret  string
	devices []remoteproto.AccountDevice
}

func (a *callerTestAccount) Status() account.Installation { return a.status }
func (a *callerTestAccount) Devices(context.Context) ([]remoteproto.AccountDevice, error) {
	return a.devices, nil
}
func (a *callerTestAccount) GetHostSecret(ref string) (string, bool, error) {
	return a.secret, ref == "computer-key" && a.secret != "", nil
}

type callerFixture struct {
	source, target *Host
	account        *callerTestAccount
	principal      Principal
	now            time.Time
	item           remoteproto.AccountComputer
	reads          int
	directoryErr   error
}

func newCallerFixture(t *testing.T) *callerFixture {
	t.Helper()
	f := &callerFixture{
		now: time.Unix(2000, 0),
		principal: Principal{
			SessionID: "remote-session", DeviceID: "device",
			session: Session{ID: "remote-session", DeviceID: "device"},
		},
	}
	device := remoteproto.AccountDevice{ID: f.principal.DeviceID, Name: "My device"}
	f.account = &callerTestAccount{
		status: account.Installation{
			State: account.SignedIn, AccountID: "account", InstallationLinked: true,
			Profile: remoteproto.AccountSummary{Device: device},
		},
		devices: []remoteproto.AccountDevice{device},
	}
	now := func() time.Time { return f.now }
	f.source = &Host{
		account: f.account,
		store: &callerTestStore{identity: Identity{
			AccountID: "account", ComputerID: "source", ComputerKeyRef: "computer-key",
		}},
		opts: HostOptions{Now: now},
	}
	f.target = &Host{
		account: f.account,
		store:   &callerTestStore{identity: Identity{AccountID: "account", ComputerID: "target"}},
		callers: newCallerState(),
		opts:    HostOptions{Now: now, AccountComputer: f.lookup},
	}
	f.rotate(t, 1)
	return f
}

func (f *callerFixture) lookup(_ context.Context, id remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
	f.reads++
	if id != f.item.ID {
		return remoteproto.AccountComputer{}, ErrMissing
	}
	return f.item, f.directoryErr
}

func (f *callerFixture) rotate(t *testing.T, version byte) {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	seed[0] = version
	f.account.secret = base64.RawStdEncoding.EncodeToString(seed)
	jwk, err := remoteproto.NewPublicJWK(ed25519.NewKeyFromSeed(seed).Public())
	if err != nil {
		t.Fatal(err)
	}
	kid, err := jwk.Thumbprint()
	if err != nil {
		t.Fatal(err)
	}
	f.item = remoteproto.AccountComputer{
		ID: "source", AccountID: "account", Name: "Work computer", SigningJWK: &jwk, SigningKID: kid,
	}
}

func (f *callerFixture) request(t *testing.T) CallerRequest {
	t.Helper()
	reach := f.target.AgentReach()
	if reach.Protocol != remoteproto.AgentReachProtocol || reach.Nonce == "" {
		t.Fatalf("capability = %+v", reach)
	}
	raw, err := json.Marshal(remoteproto.RemoteCaller{
		Nonce: reach.Nonce, SessionID: "agent-session", AgentName: "Sent name",
		Title: "Sent title", ProfileID: "profile", WorkspaceID: "workspace",
		Ceiling: remoteproto.CallerCeiling{Level: "auto", Approvals: "none"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return CallerRequest{ToolID: "compozy__session_prompt", RemoteCaller: raw, Input: []byte(`{"text":"hello"}`)}
}

func (f *callerFixture) sign(t *testing.T) CallerRequest {
	t.Helper()
	req := f.request(t)
	token, err := f.source.SignAgentCall(t.Context(), "target", req)
	if err != nil {
		t.Fatal(err)
	}
	req.ComputerProof = token
	return req
}

func (f *callerFixture) verify(t *testing.T, req CallerRequest, want error) VerifiedCaller {
	t.Helper()
	got, err := f.target.VerifyCaller(t.Context(), f.principal, req)
	if !errors.Is(err, want) {
		t.Fatalf("VerifyCaller = %v, want %v", err, want)
	}
	return got
}

func TestReplyRequestOwner(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{remoteproto.ReplyPollToolID, remoteproto.ReplyFindToolID, remoteproto.ReplyAckToolID} {
		t.Run("Should bind both owners and consume a proof once for "+tool, func(t *testing.T) {
			t.Parallel()
			f := newCallerFixture(t)
			req := f.reply(t, tool)
			token, err := f.source.SignReplyRequest(t.Context(), "target", req, CallerComputer)
			if err != nil || token == "" {
				t.Fatalf("sign = %v", err)
			}
			req.ComputerProof = token
			f.verifyReply(t, req, "cmp:source", nil)
			f.verifyReply(t, req, "", ErrCallerInvalid)
			req.ComputerProof = ""
			token, err = f.source.SignReplyRequest(t.Context(), "target", req, CallerDevice)
			if err != nil || token != "" {
				t.Fatalf("device proof present = %v, %v", token != "", err)
			}
			f.verifyReply(t, req, "dev:device", nil)
		})
	}

	t.Run("Should keep the first identity when the key disappears or the source unlinks", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.reply(t, remoteproto.ReplyFindToolID)
		f.account.secret = ""
		if _, err := f.source.SignReplyRequest(
			t.Context(),
			"target",
			req,
			CallerComputer,
		); !errors.Is(
			err,
			ErrCallerUnavailable,
		) {
			t.Fatalf("missing key = %v", err)
		}
		f.source.store = &stubRemoteStore{}
		f.account.status.InstallationLinked = false
		if _, err := f.source.SignReplyRequest(
			t.Context(),
			"target",
			req,
			CallerComputer,
		); !errors.Is(
			err,
			ErrCallerUnavailable,
		) {
			t.Fatalf("missing link = %v", err)
		}
		if token, err := f.source.SignReplyRequest(
			t.Context(),
			"target",
			req,
			CallerDevice,
		); token != "" ||
			err != nil {
			t.Fatalf("device identity = %v", err)
		}
		if _, err := f.source.SignReplyRequest(t.Context(), "target", req, ""); !errors.Is(err, ErrCallerInvalid) {
			t.Fatalf("unset identity = %v", err)
		}
	})

	t.Run("Should refuse another operation or changed bytes without consuming the original proof", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.reply(t, remoteproto.ReplyPollToolID)
		token, err := f.source.SignReplyRequest(t.Context(), "target", req, CallerComputer)
		if err != nil {
			t.Fatal(err)
		}
		req.ComputerProof = token
		changed := req
		changed.ToolID = remoteproto.ReplyAckToolID
		f.verifyReply(t, changed, "", ErrCallerInvalid)
		changed = req
		changed.Input = append([]byte("{ "), req.Input[1:]...)
		f.verifyReply(t, changed, "", ErrCallerInvalid)
		changed = req
		changed.RemoteCaller = f.request(t).RemoteCaller
		f.verifyReply(t, changed, "", ErrRemoteCallerOverride)
		f.verifyReply(t, req, "cmp:source", nil)
	})

	t.Run("Should refuse stale requests for both owners and reject a missing principal", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.reply(t, remoteproto.ReplyAckToolID)
		owner, err := f.target.VerifyReplyRequest(t.Context(), Principal{}, req)
		if owner != "" || !errors.Is(err, ErrCallerInvalid) {
			t.Fatalf("missing principal = %q, %v", owner, err)
		}
		token, err := f.source.SignReplyRequest(t.Context(), "target", req, CallerComputer)
		if err != nil {
			t.Fatal(err)
		}
		f.target.callers = newCallerState()
		f.verifyReply(t, req, "", ErrCallerStale)
		req.ComputerProof = token
		f.verifyReply(t, req, "", ErrCallerStale)
	})

	t.Run("Should share the replay reservation with a regular agent call", func(t *testing.T) {
		t.Parallel()
		f := newCallerFixture(t)
		req := f.reply(t, remoteproto.ReplyPollToolID)
		token, err := f.source.SignReplyRequest(t.Context(), "target", req, CallerComputer)
		if err != nil {
			t.Fatal(err)
		}
		req.ComputerProof = token
		f.verifyReply(t, req, "cmp:source", nil)
		parsed, err := remoteproto.ParseAgentCall(token, remoteproto.AgentCallBinding{
			AccountID: "account", TargetComputerID: "target", DeviceID: "device",
			CallDigest: remoteproto.AgentCallDigest(req.ToolID, nil, req.Input),
		}, f.now)
		if err != nil {
			t.Fatal(err)
		}
		proof, err := parsed.Verify(*f.item.SigningJWK, f.now)
		if err != nil {
			t.Fatal(err)
		}
		call := f.request(t)
		proof.CallDigest = remoteproto.AgentCallDigest(call.ToolID, call.RemoteCaller, call.Input)
		key, err := loadSigningKey(f.account, "computer-key", false)
		if err != nil {
			t.Fatal(err)
		}
		defer clear(key)
		call.ComputerProof, err = remoteproto.SignAgentCall(key, proof)
		if err != nil {
			t.Fatal(err)
		}
		f.verify(t, call, ErrCallerInvalid)
	})
}

func (f *callerFixture) reply(t *testing.T, toolID string) CallerRequest {
	t.Helper()
	return CallerRequest{
		ToolID: toolID,
		Input:  []byte(`{"nonce":"` + f.target.AgentReach().Nonce + `","watch_id":"watch"}`),
	}
}

func (f *callerFixture) verifyReply(t *testing.T, req CallerRequest, want string, wantErr error) {
	t.Helper()
	got, err := f.target.VerifyReplyRequest(t.Context(), f.principal, req)
	if got != want || !errors.Is(err, wantErr) {
		t.Fatalf("reply owner = %q, %v, want %q, %v", got, err, want, wantErr)
	}
}
