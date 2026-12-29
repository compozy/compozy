package remotehost_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
)

func TestRemoteDeviceApprovals(t *testing.T) {
	t.Run("Should consume pending grants and require a fresh grant after a decision", func(t *testing.T) {
		t.Parallel()
		// UT-024. Safety Invariants 3 and 4.
		f := newSessionFixture(t, true, nil)
		f.lease(t, 1)
		input := f.input(t, "dev_member", remoteproto.ScopeSessions)
		_, err := f.sessions.Mint(t.Context(), input)
		failure := remotehost.DescribeError(err)
		remoteEqual(t, "device_pending_approval", failure.Code)
		approvalID := failure.Details["approval_id"]
		remoteContains(t, approvalID, "apr_")
		approvals, err := f.db.RemoteApprovals(t.Context())
		remoteOK(t, err)
		remoteEqual(t, 1, len(approvals))
		_, err = f.sessions.Mint(t.Context(), input)
		remoteErrorIs(t, err, remotehost.ErrGrantReplay)
		f.clock.Advance(remoteproto.ApprovalTTL / 2)
		remoteOK(t, f.sessions.DecideLocal(t.Context(), "dev_member", approvalID, true))
		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)

		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_admin", remoteproto.ScopeSessions))
		remoteEqual(t, "device_pending_approval", remotehost.DescribeError(err).Code)
		remoteOK(t, f.sessions.DecideLocal(t.Context(), "dev_admin", "", false))
		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_admin", remoteproto.ScopeSessions))
		remoteErrorIs(t, err, remotehost.ErrApprovalDenied)
	})
	t.Run("Should deduplicate pending requests and replace an expired request", func(t *testing.T) {
		t.Parallel()
		// UT-013. Safety Invariant 3.
		f := newSessionFixture(t, true, nil)
		f.lease(t, 1)
		inputs := []remotehost.MintInput{
			f.input(t, "dev_member", remoteproto.ScopeSessions),
			f.input(t, "dev_member", remoteproto.ScopeSessions),
		}
		var wait sync.WaitGroup
		var failures [2]error
		for i, input := range inputs {
			wait.Go(func() { _, failures[i] = f.sessions.Mint(t.Context(), input) })
		}
		wait.Wait()
		first, second := remotehost.DescribeError(failures[0]), remotehost.DescribeError(failures[1])
		remoteEqual(t, "device_pending_approval", first.Code)
		remoteEqual(t, first, second)
		approvals, err := f.db.RemoteApprovals(t.Context())
		remoteOK(t, err)
		remoteEqual(t, 1, len(approvals))
		f.clock.Advance(remoteproto.ApprovalTTL)
		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteErrorIs(t, err, remotehost.ErrApprovalExpired)
		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		renewed := remotehost.DescribeError(err)
		remoteEqual(t, "device_pending_approval", renewed.Code)
		if renewed.Details["approval_id"] == first.Details["approval_id"] {
			t.Fatal("expired approval was reused")
		}
	})
	t.Run("Should authenticate an approved admin decision from persisted state after restart", func(t *testing.T) {
		t.Parallel()
		// UT-013. Safety Invariant 25.
		var applied remoteproto.ApprovalApplied
		f := newSessionFixture(t, true, func(kind remoteproto.ControlType, _ uint64, data any) {
			if kind == remoteproto.ControlApprovalApplied {
				applied = data.(remoteproto.ApprovalApplied)
			}
		})
		f.lease(t, 1)
		_, err := f.sessions.Mint(t.Context(), f.input(t, "dev_admin"))
		remoteEqual(t, "device_pending_approval", remotehost.DescribeError(err).Code)
		remoteOK(t, f.sessions.DecideLocal(t.Context(), "dev_admin", "", true))
		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_member"))
		pending := remotehost.DescribeError(err)
		remoteEqual(t, "device_pending_approval", pending.Code)
		claims := remoteproto.ApprovalDecision{
			ApprovalID: pending.Details["approval_id"], ComputerID: f.identity.ComputerID,
			DeviceID: "dev_member", JKT: f.snapshot.Devices[1].JKTs[0], Decision: "approve",
			IssuedAt: f.clock.Now().Unix(), JTI: rand.Text(),
		}
		f.restart(t, true)
		t.Run("Should refuse an unapproved admin key", func(t *testing.T) {
			token, err := remoteproto.SignApprovalDecision(f.keys["dev_other_admin"], claims)
			remoteOK(t, err)
			assertApprovalReport(t, f, token, &applied, "approver_not_eligible")
		})
		t.Run("Should refuse a non-admin signing key", func(t *testing.T) {
			token, err := remoteproto.SignApprovalDecision(f.keys["dev_member"], claims)
			remoteOK(t, err)
			assertApprovalReport(t, f, token, &applied, "approval_signature_invalid")
		})
		t.Run("Should check the signature against the protected key", func(t *testing.T) {
			valid, err := remoteproto.SignApprovalDecision(f.keys["dev_admin"], claims)
			remoteOK(t, err)
			other, err := remoteproto.SignApprovalDecision(f.keys["dev_member"], claims)
			remoteOK(t, err)
			otherInput, _, _ := strings.CutLast(other, ".")
			_, validSignature, _ := strings.CutLast(valid, ".")
			assertApprovalReport(t, f, otherInput+"."+validSignature, &applied, "approval_signature_invalid")
		})
		token, err := remoteproto.SignApprovalDecision(f.keys["dev_admin"], claims)
		remoteOK(t, err)
		assertApprovalReport(t, f, token, &applied, "approved")
		assertApprovalReport(t, f, token, &applied, "approved")
	})
}

func assertApprovalReport(
	t *testing.T,
	f *sessionFixture,
	token string,
	report *remoteproto.ApprovalApplied,
	want string,
) {
	t.Helper()
	*report = remoteproto.ApprovalApplied{}
	remoteOK(t, f.sessions.ApplyApproval(context.WithoutCancel(t.Context()), token))
	remoteEqual(t, want, report.Result)
	remoteContains(t, report.ApprovalID, "apr_")
}

func signCredentialTestProof(t *testing.T, key *ecdsa.PrivateKey, header, body any) string {
	t.Helper()
	enc := base64.RawURLEncoding
	head, err := json.Marshal(header)
	remoteOK(t, err)
	claims, err := json.Marshal(body)
	remoteOK(t, err)
	input := enc.EncodeToString(head) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(input))
	a, b, err := ecdsa.Sign(rand.Reader, key, sum[:])
	remoteOK(t, err)
	sig := make([]byte, 64)
	a.FillBytes(sig[:32])
	b.FillBytes(sig[32:])
	return input + "." + enc.EncodeToString(sig)
}
func credentialWebInput(t *testing.T, registration, rp, origin string) credential.ApproverInput {
	t.Helper()
	enc := base64.RawURLEncoding
	raw, err := enc.DecodeString(registration)
	remoteOK(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	remoteOK(t, err)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	remoteOK(t, err)
	client, err := json.Marshal(
		map[string]string{"type": "webauthn.create", "challenge": remoteproto.CredentialDigest(raw), "origin": origin},
	)
	remoteOK(t, err)
	auth := make([]byte, 71)
	hash := sha256.Sum256([]byte(rp))
	copy(auth, hash[:])
	auth[32] = 69
	auth[54] = 16
	rand.Read(auth[55:])
	return credential.ApproverInput{
		Name:         "App",
		Registration: registration,
		WebAuthn: &remoteproto.WebAuthnRegistration{
			PublicKey:         enc.EncodeToString(der),
			Algorithm:         -7,
			CredentialID:      enc.EncodeToString(auth[55:]),
			AuthenticatorData: enc.EncodeToString(auth),
			ClientDataJSON:    enc.EncodeToString(client),
		},
	}
}
func TestCredentialApprovers(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should bind phone, desktop and browser admission to the current device and link (IT-003)",
		func(t *testing.T) {
			t.Parallel()
			f := newSessionFixture(t, false, nil)
			f.applyPhone(t)
			f.hostedLease(t, 1)
			ctx := t.Context()
			_, err := f.db.ChangeCredentialSource(
				ctx,
				globaldb.CredentialSourceChange{
					ProfileID:   store.DefaultProfileID,
					AuthorityID: "authority",
					Source: &globaldb.CredentialSource{
						ProfileID:   store.DefaultProfileID,
						SourceID:    "first",
						VaultsJSON:  "[]",
						ConnectedAt: f.clock.Now(),
						CheckedAt:   f.clock.Now(),
					},
				},
			)
			remoteOK(t, err)
			engine := credential.New(
				credential.Options{
					Store:      f.db,
					Clock:      f.clock.Now,
					Authorized: func(_ context.Context, id remoteproto.DeviceID) bool { return f.sessions.CredentialDeviceAllowed(id) },
					HostedName: func() string { return "test.example" },
				},
			)
			local := credential.Actor{DeviceID: "local", LocalOperator: true}
			phone := credential.Actor{DeviceID: "dev_member", Kind: remoteproto.DeviceKindMobile}
			desktop := credential.Actor{DeviceID: "dev_admin", Kind: remoteproto.DeviceKindDesktop}
			router := gin.New()
			core.RegisterCredentialRoutes(
				router.Group("/api"),
				core.NewBaseHandlers(&core.BaseHandlerConfig{Credentials: engine, TransportName: "httpapi"}),
			)
			for _, tc := range []struct {
				actor  credential.Actor
				hosted bool
			}{{phone, true}, {desktop, true}, {desktop, false}} {
				id := tc.actor.DeviceID
				var principal remotehost.Principal
				if tc.hosted {
					mint, err := f.sessions.Mint(ctx, f.hostedInput(t, id, remoteproto.ScopeSessions))
					remoteOK(t, err)
					principal, err = f.authenticateHosted(t, id, mint)
					remoteOK(t, err)
				} else {
					mint, err := f.sessions.Mint(ctx, f.input(t, id, remoteproto.ScopeSessions))
					remoteOK(t, err)
					principal, err = f.authenticate(t, id, mint)
					remoteOK(t, err)
				}
				call, release, err := f.sessions.BeginRequest(ctx, principal, false)
				remoteOK(t, err)
				rec := httptest.NewRecorder()
				router.ServeHTTP(
					rec,
					httptest.NewRequestWithContext(call, "GET", "/api/credentials/signing-context", nil),
				)
				release()
				var result contract.CredentialSigningContextResponse
				remoteOK(t, json.Unmarshal(rec.Body.Bytes(), &result))
				if rec.Code != 200 || result.DeviceID != string(id) || result.Admission != "open" ||
					result.AuthorityID != "authority" {
					t.Error("signing context", rec.Code)
				}
			}
			enc := base64.RawURLEncoding
			nonce := func() string { var n [16]byte; rand.Read(n[:]); return enc.EncodeToString(n[:]) }
			registration, _, err := engine.Challenge(ctx, phone, phone.Kind)
			remoteOK(t, err)
			raw, err := enc.DecodeString(registration)
			remoteOK(t, err)
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			remoteOK(t, err)
			jwk, err := remoteproto.NewPublicJWK(&key.PublicKey)
			remoteOK(t, err)
			token := signCredentialTestProof(
				t,
				key,
				map[string]any{"alg": "ES256", "typ": "compozy-approval-key+jwt", "jwk": jwk},
				map[string]any{
					"v":                   1,
					"registration_digest": remoteproto.CredentialDigest(raw),
					"iat":                 f.clock.Now().Unix(),
					"jti":                 nonce(),
				},
			)
			in := credential.ApproverInput{Name: "Phone", Registration: registration, JWS: token}
			pending, err := engine.AddApprover(ctx, phone, in)
			remoteOK(t, err)
			if _, err := engine.AddApprover(ctx, phone, in); err == nil {
				t.Fatal("registration reused")
			}
			phoneKey, err := engine.ConfirmApprover(
				ctx,
				local,
				pending.Key.KeyID,
				remoteproto.ComparisonCode(pending.Subject),
				nil,
			)
			remoteOK(t, err)
			if phoneKey.State != "active" {
				t.Fatal("first admission")
			}
			add := func(actor credential.Actor, kind remoteproto.DeviceKind, rp, origin string) credential.Approver {
				t.Helper()
				reg, _, err := engine.Challenge(ctx, actor, kind)
				remoteOK(t, err)
				k, err := engine.AddApprover(ctx, actor, credentialWebInput(t, reg, rp, origin))
				remoteOK(t, err)
				if k.State != "pending" {
					t.Fatal("second key activated without proof")
				}
				return k
			}
			confirm := func(k credential.Approver) {
				t.Helper()
				code := remoteproto.ComparisonCode(k.Subject)
				if _, err := engine.ConfirmApprover(ctx, local, k.Key.KeyID, code, nil); err == nil {
					t.Error("code alone reused admission")
				}
				st := remoteproto.CredentialStatement{
					Version:       1,
					Purpose:       "device",
					AuthorityID:   "authority",
					DeviceID:      phone.DeviceID,
					SubjectID:     k.Key.KeyID,
					SubjectDigest: remoteproto.CredentialDigest(k.Subject),
					IssuedAt:      f.clock.Now().Unix(),
					JTI:           nonce(),
					KeyID:         phoneKey.Key.KeyID,
				}
				proof := remoteproto.ApprovalProof{
					JWS: signCredentialTestProof(
						t,
						key,
						map[string]string{"alg": "ES256", "typ": "compozy-credential-approval+jwt", "kid": st.KeyID},
						st,
					),
				}
				if _, err := engine.ConfirmApprover(ctx, desktop, k.Key.KeyID, code, &proof); err == nil {
					t.Error("proof from another device")
				}
				active, err := engine.ConfirmApprover(ctx, phone, k.Key.KeyID, code, &proof)
				remoteOK(t, err)
				if active.State != "active" {
					t.Error("missing activation")
				}
			}
			app := add(local, remoteproto.DeviceKindDesktop, "localhost", "http://localhost:8123")
			confirm(app)
			browser := add(local, remoteproto.DeviceKindBrowser, "localhost", "http://localhost:8123")
			confirm(browser)
			confirm(add(local, remoteproto.DeviceKindDesktop, "localhost", "http://localhost:8124"))
			old, err := engine.LookupKey(ctx, app.Key.KeyID)
			remoteOK(t, err)
			if old.State != "revoked" {
				t.Fatal("old port retained")
			}
			confirm(add(desktop, remoteproto.DeviceKindDesktop, "localhost", "https://localhost:9000"))
			hosted := add(desktop, remoteproto.DeviceKindBrowser, "test.example", "https://test.example")
			confirm(hosted)
			remoteOK(t, engine.RemoveApprover(ctx, local, hosted.Key.KeyID))
			pending = add(desktop, remoteproto.DeviceKindBrowser, "test.example", "https://test.example")
			f.clock.Advance(10 * time.Minute)
			if _, err := engine.ConfirmApprover(
				ctx,
				local,
				pending.Key.KeyID,
				remoteproto.ComparisonCode(pending.Subject),
				nil,
			); err == nil {
				t.Fatal("expired registration")
			}
			add(desktop, remoteproto.DeviceKindBrowser, "test.example", "https://test.example")
			f.snapshot.SecurityEpoch++
			f.snapshot.Devices[1].DeviceID = "dev_new_link"
			_, err = f.sessions.ApplySnapshot(ctx, f.snapshot)
			remoteOK(t, err)
			signing, err := engine.Context(ctx)
			remoteOK(t, err)
			if signing.Active != 3 || signing.State != "done" {
				t.Error("lost device or wrong slot count", signing.Active)
			}
			if _, _, err := engine.Challenge(ctx, phone, phone.Kind); err == nil {
				t.Error("old link accepted")
			}
		},
	)
}
