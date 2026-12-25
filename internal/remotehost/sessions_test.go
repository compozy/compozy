package remotehost_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/terminal"
)

const testMintURL = "https://compozy-remote" + remotehost.SessionPath
const testReadURL = "https://compozy-remote/api/sessions"

type sessionFixture struct {
	db       *globaldb.GlobalDB
	store    remotehost.Store
	clock    *clockwork.FakeClock
	identity remotehost.Identity
	signer   *remoteproto.Signer
	verifier *remoteproto.JWSVerifier
	sessions *remotehost.Sessions
	keys     map[remoteproto.DeviceID]*ecdsa.PrivateKey
	snapshot remoteproto.SecuritySnapshot
	report   func(remoteproto.ControlType, uint64, any)
	logger   *slog.Logger
}

func newSessionFixture(t *testing.T, approval bool, report func(remoteproto.ControlType, uint64, any)) *sessionFixture {
	t.Helper()
	return newSessionFixtureWithStore(t, approval, report, nil)
}

func newSessionFixtureWithStore(
	t *testing.T,
	approval bool,
	report func(remoteproto.ControlType, uint64, any),
	wrap func(remotehost.Store) remotehost.Store,
) *sessionFixture {
	t.Helper()
	clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
	remoteOK(t, err)
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("close remote host database: %v", err)
		}
	})
	_, key, err := ed25519.GenerateKey(rand.Reader)
	remoteOK(t, err)
	signer, err := remoteproto.NewSigner("fixture", key)
	remoteOK(t, err)
	verifier, err := remoteproto.NewJWSVerifier(remoteproto.CloudIssuer, remoteproto.JWKS{
		Keys: []remoteproto.JWK{signer.PublicJWK()},
	}, nil)
	remoteOK(t, err)
	identity := remotehost.Identity{ComputerID: "cmp_fixture", AccountID: "acc_fixture",
		LinkedAt: clock.Now(), TLSLeafNotAfter: clock.Now().Add(time.Hour)}
	remoteOK(t, db.SaveRemoteIdentity(t.Context(), identity))
	store := remotehost.Store(db)
	if wrap != nil {
		store = wrap(store)
	}
	fixture := &sessionFixture{
		db: db, store: store, clock: clock, identity: identity, signer: signer, verifier: verifier,
		keys: make(map[remoteproto.DeviceID]*ecdsa.PrivateKey), report: report,
		snapshot: remoteproto.SecuritySnapshot{AccountID: identity.AccountID, SecurityEpoch: 7, Linked: true},
	}
	for _, id := range []remoteproto.DeviceID{"dev_admin", "dev_member", "dev_other_admin"} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		remoteOK(t, err)
		jwk, err := remoteproto.NewPublicJWK(key.Public())
		remoteOK(t, err)
		jkt, err := jwk.Thumbprint()
		remoteOK(t, err)
		fixture.keys[id] = key
		admin := id != "dev_member"
		fixture.snapshot.Devices = append(fixture.snapshot.Devices, remoteproto.SnapshotDevice{
			DeviceID: id, JKTs: []string{jkt}, Kind: remoteproto.DeviceKindDesktop, Admin: admin,
			Scopes: remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, admin),
		})
	}
	fixture.restart(t, approval)
	changed, err := fixture.sessions.ApplySnapshot(t.Context(), fixture.snapshot)
	remoteOK(t, err)
	remoteEqual(t, true, changed)
	return fixture
}

func (f *sessionFixture) restart(t *testing.T, approval bool) {
	t.Helper()
	var err error
	f.sessions, err = remotehost.NewSessions(t.Context(), f.store, f.identity, f.verifier, remotehost.SessionOptions{
		Now: f.clock.Now, RequireApproval: approval, Report: f.report, Logger: f.logger,
	})
	remoteOK(t, err)
}

func (f *sessionFixture) lease(t *testing.T, seq uint64) {
	t.Helper()
	f.applyLease(t, seq, "free", remoteproto.RouteDirect, remoteproto.RouteSSH)
}

// hostedLease gives the computer the plan that phones need.
func (f *sessionFixture) hostedLease(t *testing.T, seq uint64) {
	t.Helper()
	f.applyLease(t, seq, "pro", remoteproto.RouteDirect, remoteproto.RouteSSH, remoteproto.RouteCloud)
}

func (f *sessionFixture) applyLease(t *testing.T, seq uint64, plan string, routes ...remoteproto.RouteKind) {
	t.Helper()
	remoteOK(t, f.sessions.ApplyLease(t.Context(), remoteproto.EntitlementLease{
		ComputerID: f.identity.ComputerID, AccountID: f.identity.AccountID, Plan: plan, Sequence: seq,
		AllowedRoutes: routes, SecurityEpoch: f.snapshot.SecurityEpoch,
		ValidUntil: f.clock.Now().Add(remoteproto.LeaseTTL).Unix(),
	}))
}

// applyPhone turns dev_member into a phone.
func (f *sessionFixture) applyPhone(t *testing.T) {
	t.Helper()
	f.snapshot.SecurityEpoch++
	f.snapshot.Devices[1].Kind = remoteproto.DeviceKindMobile
	f.snapshot.Devices[1].Scopes = []remoteproto.Scope{remoteproto.ScopeSessions}
	_, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
	remoteOK(t, err)
}

func (f *sessionFixture) mintInput(
	t *testing.T, id remoteproto.DeviceID, epoch uint64, route remoteproto.RouteKind, kind remotehost.Listener,
	scopes ...remoteproto.Scope,
) remotehost.MintInput {
	t.Helper()
	jwk, err := remoteproto.NewPublicJWK(f.keys[id].Public())
	remoteOK(t, err)
	jkt, err := jwk.Thumbprint()
	remoteOK(t, err)
	now := f.clock.Now()
	grant, err := f.signer.SignGrant(remoteproto.GrantClaims{
		Issuer: remoteproto.CloudIssuer, AccountID: f.identity.AccountID, Audience: f.identity.ComputerID,
		Subject: id, Cnf: remoteproto.Confirmation{JKT: jkt}, JTI: rand.Text(), SecurityEpoch: epoch,
		IssuedAt: now.Unix(), ExpiresAt: now.Add(remoteproto.GrantTTL).Unix(), Route: route, Scopes: scopes,
	})
	remoteOK(t, err)
	proof, err := remoteproto.BuildDPoP(f.keys[id], http.MethodPost, testMintURL, "", now)
	remoteOK(t, err)
	return remotehost.MintInput{Grant: grant, Proof: remotehost.DPoPProof{
		Token: proof, Method: http.MethodPost, URL: testMintURL, Listener: kind,
	}}
}

func (f *sessionFixture) input(
	t *testing.T,
	id remoteproto.DeviceID,
	scopes ...remoteproto.Scope,
) remotehost.MintInput {
	t.Helper()
	return f.mintInput(t, id, f.snapshot.SecurityEpoch, remoteproto.RouteSSH, remotehost.ListenerTunnel, scopes...)
}

func (f *sessionFixture) hostedInput(
	t *testing.T,
	id remoteproto.DeviceID,
	scopes ...remoteproto.Scope,
) remotehost.MintInput {
	t.Helper()
	return f.mintInput(t, id, f.snapshot.SecurityEpoch, remoteproto.RouteCloud, remotehost.ListenerHosted, scopes...)
}

func (f *sessionFixture) authenticate(
	t *testing.T,
	id remoteproto.DeviceID,
	result remotehost.MintResult,
) (remotehost.Principal, error) {
	t.Helper()
	return f.authenticateOn(t, id, result, remotehost.ListenerTunnel)
}

func (f *sessionFixture) authenticateHosted(
	t *testing.T,
	id remoteproto.DeviceID,
	result remotehost.MintResult,
) (remotehost.Principal, error) {
	t.Helper()
	return f.authenticateOn(t, id, result, remotehost.ListenerHosted)
}

func (f *sessionFixture) authenticateOn(
	t *testing.T,
	id remoteproto.DeviceID,
	result remotehost.MintResult,
	listener remotehost.Listener,
) (remotehost.Principal, error) {
	t.Helper()
	proof, err := remoteproto.BuildDPoP(f.keys[id], http.MethodGet, testReadURL, result.Credential, f.clock.Now())
	remoteOK(t, err)
	return f.sessions.Authenticate(t.Context(), result.Credential, remotehost.DPoPProof{
		Token: proof, Method: http.MethodGet, URL: testReadURL, Listener: listener,
	}, f.clock.Now())
}

func TestRemoteSessionAdmission(t *testing.T) {
	t.Run("Should intersect scopes and enforce the declared route scope", func(t *testing.T) {
		t.Parallel()
		// UT-021, UT-022. Safety Invariants 4 and 5.
		f := newSessionFixture(t, false, nil)
		f.snapshot.SecurityEpoch++
		f.snapshot.Devices[1].Scopes = []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeFilesR}
		_, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member",
			remoteproto.ScopeSessions, remoteproto.ScopeFilesR, remoteproto.ScopeTerminal))
		remoteOK(t, err)
		principal, err := f.authenticate(t, "dev_member", mint)
		remoteOK(t, err)
		remoteEqual(
			t,
			map[remoteproto.Scope]bool{remoteproto.ScopeSessions: true, remoteproto.ScopeFilesR: true},
			principal.Scopes,
		)
		ctx, release, err := f.sessions.BeginRequest(t.Context(), principal, false)
		remoteOK(t, err)
		defer release()
		router := httpapi.NewRemoteRoutes(func(routes *httpapi.RemoteRoutes) {
			routes.Group("/api/terminals", remoteproto.ScopeTerminal).GET("", func(c *gin.Context) {
				c.Status(http.StatusNoContent)
			})
		})
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/terminals", nil))
		remoteEqual(t, http.StatusForbidden, reply.Code)
		remoteContains(t, reply.Body.String(), `"code":"remote_scope_denied"`)
		remoteContains(t, reply.Body.String(), `"scope":"terminal:operate"`)
	})
	t.Run("Should require Browser read scope on the catalog stream even with a ticket", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		principal, err := f.authenticate(t, "dev_member", mint)
		remoteOK(t, err)
		ctx, release, err := f.sessions.BeginRequest(t.Context(), principal, false)
		remoteOK(t, err)
		defer release()
		var logs strings.Builder
		router := httpapi.NewRemoteOperatorHandler(
			true, httpapi.WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
		)
		for _, extra := range []string{"", "&remote_ticket=private-ticket"} {
			reply := httptest.NewRecorder()
			const path = "/api/browsers/catalog-stream?workspace_id=ws"
			router.ServeHTTP(reply, httptest.NewRequestWithContext(ctx, http.MethodGet, path+extra, nil))
			remoteEqual(t, http.StatusForbidden, reply.Code)
			remoteContains(t, reply.Body.String(), `"code":"remote_scope_denied"`)
			remoteContains(t, reply.Body.String(), `"scope":"browsers:read"`)
		}
		for _, fragment := range []string{
			"level=WARN", "surface=remote", "path=/api/browsers/catalog-stream", "status=403",
			"device_id=dev_member", "device_kind=desktop",
		} {
			remoteContains(t, logs.String(), fragment)
		}
		remoteEqual(t, false, strings.Contains(logs.String(), "private-ticket"))
	})
	t.Run("Should consume a signed grant exactly once", func(t *testing.T) {
		t.Parallel()
		// UT-025. Safety Invariant 3.
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		input := f.input(t, "dev_member", remoteproto.ScopeSessions)
		_, err := f.sessions.Mint(t.Context(), input)
		remoteOK(t, err)
		_, err = f.sessions.Mint(t.Context(), input)
		remoteErrorIs(t, err, remotehost.ErrGrantReplay)
	})
	t.Run("Should log each new sign-in result one time and no credential", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		var output bytes.Buffer
		f.logger = slog.New(slog.NewTextHandler(&output, nil))
		f.restart(t, false)
		_, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		for range 3 {
			_, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
			remoteErrorIs(t, err, remotehost.ErrEntitlement)
		}
		remoteEqual(t, 1, strings.Count(output.String(), "msg=remote.mint"))
		f.lease(t, 1)
		input := f.input(t, "dev_member", remoteproto.ScopeSessions)
		mint, err := f.sessions.Mint(t.Context(), input)
		remoteOK(t, err)
		remoteEqual(t, 2, strings.Count(output.String(), "msg=remote.mint"))
		remoteContains(t, output.String(), "msg=remote.mint device_id=dev_member route=ssh result=ok")
		for _, secret := range []string{mint.Credential, input.Grant, input.Proof.Token} {
			if strings.Contains(output.String(), secret) {
				t.Fatal("the log contains a credential of the sign-in")
			}
		}
	})
	t.Run("Should require an entitlement and match to the arrival listener", func(t *testing.T) {
		t.Parallel()
		// UT-026, UT-027. Safety Invariants 4 and 15.
		f := newSessionFixture(t, false, nil)
		_, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteErrorIs(t, err, remotehost.ErrEntitlement)
		f.lease(t, 1)
		_, err = f.sessions.Mint(
			t.Context(),
			f.mintInput(t, "dev_member", 7, remoteproto.RouteCloud, remotehost.ListenerTunnel),
		)
		remoteErrorIs(t, err, remotehost.ErrRouteMismatch)
		_, err = f.sessions.Mint(
			t.Context(),
			f.mintInput(t, "dev_member", 7, remoteproto.RouteCloud, remotehost.ListenerHosted),
		)
		remoteErrorIs(t, err, remotehost.ErrPlanRequired)
	})
	t.Run("Should admit a phone through the hosted route only", func(t *testing.T) {
		t.Parallel()
		// Business Rule 16. The grants are signed, so the computer itself refuses the other routes.
		f := newSessionFixture(t, false, nil)
		f.applyPhone(t)
		f.hostedLease(t, 1)
		for route, listener := range map[remoteproto.RouteKind]remotehost.Listener{
			remoteproto.RouteSSH:    remotehost.ListenerTunnel,
			remoteproto.RouteDirect: remotehost.ListenerDirect,
		} {
			mint := func(id remoteproto.DeviceID) error {
				_, err := f.sessions.Mint(t.Context(), f.mintInput(
					t, id, f.snapshot.SecurityEpoch, route, listener, remoteproto.ScopeSessions,
				))
				return err
			}
			remoteErrorIs(t, mint("dev_member"), remotehost.ErrRouteNotAllowedForDeviceKind)
			remoteOK(t, mint("dev_admin"))
		}
		_, err := f.sessions.Mint(t.Context(), f.hostedInput(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
	})
	t.Run("Should prove the bound key and expire at sixty minutes", func(t *testing.T) {
		t.Parallel()
		// UT-028, UT-029. Safety Invariants 4 and 18.
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		_, err = f.authenticate(t, "dev_admin", mint)
		remoteErrorIs(t, err, remoteproto.ErrDPoPInvalid)
		f.clock.Advance(remotehost.SessionTTL)
		_, err = f.authenticate(t, "dev_member", mint)
		remoteErrorIs(t, err, remotehost.ErrSessionExpired)
	})
	t.Run("Should close every live stream of the revoked device", func(t *testing.T) {
		t.Parallel()
		// UT-023. Safety Invariants 4 and 10.
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		var streams []context.Context
		var closes []int
		for range 2 {
			principal, err := f.authenticate(t, "dev_member", mint)
			remoteOK(t, err)
			ctx, release, err := f.sessions.BeginRequest(t.Context(), principal, false)
			remoteOK(t, err)
			t.Cleanup(release)
			streams = append(streams, ctx)
			remotehost.OnStreamClose(ctx, func(code int, _ string) { closes = append(closes, code) })
		}
		count, err := f.sessions.RevokeDevice(t.Context(), "dev_member")
		remoteOK(t, err)
		remoteEqual(t, 2, count)
		remoteEqual(t, []int{4503, 4503}, closes)
		for _, stream := range streams {
			remoteErrorIs(t, context.Cause(stream), remotehost.ErrDeviceRevoked)
		}
		_, err = f.authenticate(t, "dev_member", mint)
		remoteErrorIs(t, err, remotehost.ErrDeviceRevoked)
	})
	t.Run("Should admit and refuse requests while a host write waits for storage", func(t *testing.T) {
		t.Parallel()
		var gated *blockingRemoteStore
		f := newSessionFixtureWithStore(t, false, nil, func(base remotehost.Store) remotehost.Store {
			gated = &blockingRemoteStore{Store: base}
			return gated
		})
		f.lease(t, 1)
		admin, err := f.sessions.Mint(t.Context(), f.input(t, "dev_admin", remoteproto.ScopeSessions))
		remoteOK(t, err)
		member, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		revokedCaller, err := f.authenticate(t, "dev_member", member)
		remoteOK(t, err)
		entered, release := make(chan struct{}), make(chan struct{})
		gated.setBeforeWrite(func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
		unblock := sync.OnceFunc(func() { close(release) })
		var wg sync.WaitGroup
		defer wg.Wait()
		defer unblock()
		revokeErr := make(chan error, 1)
		wg.Go(func() {
			_, err := f.sessions.RevokeDevice(t.Context(), "dev_member")
			revokeErr <- err
		})
		<-entered
		// The limit ends a deadlock. A host that waits for the write reaches it.
		limit := time.AfterFunc(10*time.Second, unblock)
		defer limit.Stop()

		principal, err := f.authenticate(t, "dev_admin", admin)
		remoteOK(t, err)
		_, end, err := f.sessions.BeginRequest(t.Context(), principal, false)
		remoteOK(t, err)
		end()
		_, _, err = f.sessions.BeginRequest(t.Context(), revokedCaller, false)
		remoteErrorIs(t, err, remotehost.ErrDeviceRevoked)
		select {
		case <-release:
			t.Fatal("remote requests waited for the host write")
		default:
		}
		unblock()
		remoteOK(t, <-revokeErr)
	})
	t.Run("Should refuse a caller whose session ended after its authentication", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		principal, err := f.authenticate(t, "dev_member", mint)
		remoteOK(t, err)
		remoteOK(t, f.sessions.RevokeSession(t.Context(), mint.SessionID))
		_, _, err = f.sessions.BeginRequest(t.Context(), principal, false)
		remoteErrorIs(t, err, remotehost.ErrDeviceRevoked)
	})
}

func TestRemoteSigningKeyRetirement(t *testing.T) {
	t.Parallel()
	t.Run("Should close existing sessions issued by a retired signing key after restart", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		old := f.signer
		staleGrant := f.input(t, "dev_member", remoteproto.ScopeSessions)
		staleSession, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		_, nextKey, err := ed25519.GenerateKey(rand.Reader)
		remoteOK(t, err)
		next, err := remoteproto.NewSigner("next-cloud-key", nextKey)
		remoteOK(t, err)
		overlap := remoteproto.JWKS{Keys: []remoteproto.JWK{old.PublicJWK(), next.PublicJWK()}}
		remoteOK(t, f.sessions.ApplySigningKeys(t.Context(), f.verifier, overlap))
		f.signer = next
		current, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		f.restart(t, false)
		f.lease(t, 2)
		remoteOK(t, f.sessions.ApplySigningKeys(t.Context(), f.verifier, remoteproto.JWKS{
			Keys: []remoteproto.JWK{next.PublicJWK()}, Retired: []string{old.PublicJWK().Kid},
		}))
		_, err = f.authenticate(t, "dev_member", staleSession)
		remoteErrorIs(t, err, remotehost.ErrDeviceRevoked)
		_, err = f.authenticate(t, "dev_member", current)
		remoteOK(t, err)
		remoteOK(t, f.verifier.ReplaceKeys(overlap))
		_, err = f.sessions.Mint(t.Context(), staleGrant)
		remoteErrorIs(t, err, remoteproto.ErrGrantSignatureInvalid)
	})
}

func TestRemoteSessionEpochAdmission(t *testing.T) {
	t.Run("Should require a newer signed lease after restart", func(t *testing.T) {
		t.Parallel()
		// Lease sequence after restart (Invariant 6). An accepted sequence cannot authorize a second lifetime.
		f := newSessionFixture(t, false, nil)
		lease := remoteproto.EntitlementLease{
			ComputerID: f.identity.ComputerID, AccountID: f.identity.AccountID, Plan: "free", Sequence: 2,
			AllowedRoutes: []remoteproto.RouteKind{remoteproto.RouteDirect},
			ValidUntil:    f.clock.Now().Add(remoteproto.LeaseTTL).Unix(), SecurityEpoch: f.snapshot.SecurityEpoch,
		}
		signed, err := f.signer.SignLease(lease)
		remoteOK(t, err)
		verified, err := f.verifier.VerifyLease(t.Context(), signed, f.clock.Now())
		remoteOK(t, err)
		remoteOK(t, f.sessions.ApplyLease(t.Context(), verified))
		f.restart(t, false)

		remoteOK(t, f.sessions.ApplyLease(t.Context(), verified))
		if _, active := f.sessions.Entitlement(); active {
			t.Fatal("replayed signed lease enabled the restarted host")
		}
		f.lease(t, lease.Sequence+1)
		if current, active := f.sessions.Entitlement(); !active || current.Sequence != lease.Sequence+1 {
			t.Fatalf("new lease did not enable the restarted host: %+v", current)
		}
	})
	t.Run("Should hold a future grant until its snapshot arrives", func(t *testing.T) {
		t.Parallel()
		// UT-109. Safety Invariant 22.
		requests := make(chan remoteproto.SnapshotRequest, 2)
		f := newSessionFixture(t, false, func(kind remoteproto.ControlType, _ uint64, data any) {
			if kind == remoteproto.ControlSnapshotRequest {
				requests <- data.(remoteproto.SnapshotRequest)
			}
		})
		f.lease(t, 1)
		input := f.mintInput(
			t,
			"dev_member",
			8,
			remoteproto.RouteSSH,
			remotehost.ListenerTunnel,
			remoteproto.ScopeSessions,
		)
		result := make(chan error, 1)
		var worker sync.WaitGroup
		worker.Go(func() {
			_, err := f.sessions.Mint(t.Context(), input)
			result <- err
		})
		defer worker.Wait()
		select {
		case request := <-requests:
			remoteEqual(t, uint64(7), request.AppliedEpoch)
		case <-time.After(time.Second):
			t.Fatal("snapshot request was not reported")
		}
		select {
		case err := <-result:
			t.Fatalf("mint ended before its snapshot: %v", err)
		default:
		}
		f.snapshot.SecurityEpoch++
		_, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		remoteOK(t, <-result)
	})
	t.Run("Should return pending without consuming the grant at the epoch deadline", func(t *testing.T) {
		t.Parallel()
		// UT-109. Safety Invariants 3 and 22.
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		input := f.mintInput(
			t,
			"dev_member",
			8,
			remoteproto.RouteSSH,
			remotehost.ListenerTunnel,
			remoteproto.ScopeSessions,
		)
		grant, err := f.verifier.VerifyGrant(t.Context(), input.Grant, f.clock.Now())
		remoteOK(t, err)
		_, err = f.sessions.Mint(t.Context(), input)
		remoteErrorIs(t, err, remotehost.ErrSnapshotPending)
		used, err := f.db.RemoteGrantUsed(t.Context(), grant.JTI)
		remoteOK(t, err)
		remoteEqual(t, false, used)
		f.snapshot.SecurityEpoch++
		_, err = f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		_, err = f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
	})
}

func remoteOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func remoteErrorIs(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func remoteEqual(t *testing.T, want, got any) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("value mismatch (-want +got):\n%s", diff)
	}
}

func remoteContains(t *testing.T, got, text string) {
	t.Helper()
	if !strings.Contains(got, text) {
		t.Fatalf("%q does not contain %q", got, text)
	}
}

func TestTerminalTunnelPrincipalAdmission(t *testing.T) {
	f := newSessionFixture(t, false, nil)
	f.lease(t, 1)
	mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeTerminal))
	remoteOK(t, err)
	principal, err := f.authenticate(t, "dev_member", mint)
	remoteOK(t, err)
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{TransportName: "httpapi", Terminal: &terminal.Service{}})
	router := gin.New()
	router.GET("/stream", handlers.StreamTerminal)
	for _, tc := range []struct {
		name         string
		browser      bool
		host, origin string
		want         int
	}{
		{"browser matching origin", true, "example.test", "https://example.test", http.StatusUpgradeRequired},
		{"browser no origin", true, "compozy-remote", "", http.StatusForbidden},
		{"browser tunnel matching origin", true, "compozy-remote", "https://compozy-remote", http.StatusUpgradeRequired},
		{"browser foreign origin", true, "example.test", "https://other.test", http.StatusForbidden},
		{"native tunnel no origin", false, "compozy-remote", "", http.StatusUpgradeRequired},
		{"native other host no origin", false, "example.test", "", http.StatusForbidden},
		{"native tunnel matching origin", false, "compozy-remote", "https://compozy-remote", http.StatusUpgradeRequired},
		{"native tunnel foreign origin", false, "compozy-remote", "https://other.test", http.StatusForbidden},
		{"native other host matching origin", false, "example.test", "https://example.test", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := principal
			p.Browser = tc.browser
			ctx, release, err := f.sessions.BeginRequest(t.Context(), p, false)
			remoteOK(t, err)
			defer release()
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/stream", http.NoBody)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

// UT-135. A journaled device grant must still match the host's current security state.
func TestRemoteSessionMoveGrant(t *testing.T) {
	for _, tc := range []struct {
		name   string
		revoke bool
	}{
		{name: "Should refuse a revoked device even after restart", revoke: true},
		{name: "Should refuse a device that lost terminal scope even after restart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newSessionFixture(t, false, nil)
			scopes := []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeTerminal, remoteproto.ScopeFilesW}
			ctx := t.Context()
			remoteEqual(t, true, f.sessions.AllowsMoveGrant(ctx, f.identity.AccountID, "dev_member", scopes))
			f.snapshot.SecurityEpoch++
			if tc.revoke {
				f.snapshot.Devices = append(f.snapshot.Devices[:1], f.snapshot.Devices[2:]...)
			} else {
				f.snapshot.Devices[1].Scopes = []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeFilesW}
			}
			_, err := f.sessions.ApplySnapshot(ctx, f.snapshot)
			remoteOK(t, err)
			remoteEqual(t, false, f.sessions.AllowsMoveGrant(ctx, f.identity.AccountID, "dev_member", scopes))
			f.restart(t, false)
			remoteEqual(t, false, f.sessions.AllowsMoveGrant(ctx, f.identity.AccountID, "dev_member", scopes))
		})
	}
}

type blockingRemoteStore struct {
	remotehost.Store
	mu          sync.Mutex
	beforeWrite func(context.Context) error
}

func (s *blockingRemoteStore) setBeforeWrite(fn func(context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beforeWrite = fn
}

func (s *blockingRemoteStore) WriteRemote(
	ctx context.Context,
	run func(context.Context, remotehost.Tx) error,
) error {
	s.mu.Lock()
	hook := s.beforeWrite
	s.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return err
		}
	}
	return s.Store.WriteRemote(ctx, run)
}

func (f *sessionFixture) beginMutation(
	t *testing.T,
	id remoteproto.DeviceID,
	scopes ...remoteproto.Scope,
) context.Context {
	t.Helper()
	mint, err := f.sessions.Mint(t.Context(), f.input(t, id, scopes...))
	remoteOK(t, err)
	principal, err := f.authenticate(t, id, mint)
	remoteOK(t, err)
	ctx, release, err := f.sessions.BeginRequest(t.Context(), principal, true)
	remoteOK(t, err)
	t.Cleanup(release)
	return ctx
}

func (f *sessionFixture) commitSweep(ctx context.Context) error {
	return f.db.WriteRemote(ctx, func(ctx context.Context, tx remotehost.Tx) error {
		return tx.Sweep(ctx, f.clock.Now())
	})
}

func remoteControlMsg(
	t *testing.T,
	kind remoteproto.ControlType,
	epoch uint64,
	payload any,
) remoteproto.ControlMessage {
	t.Helper()
	var data []byte
	if payload != nil {
		var err error
		data, err = json.Marshal(payload)
		remoteOK(t, err)
	}
	return remoteproto.ControlMessage{Type: kind, SecurityEpoch: epoch, Data: data}
}

func TestRemoteSessionCommitValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should allow an authorized mutation after an unrelated scope change advances the epoch", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		adminCtx := f.beginMutation(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions)

		changed, request, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlScopesChanged,
			f.snapshot.SecurityEpoch+1,
			remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
			},
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)
		remoteEqual(t, (*remoteproto.SnapshotRequest)(nil), request)
		remoteEqual(t, f.snapshot.SecurityEpoch+1, f.sessions.Snapshot().SecurityEpoch)

		remoteOK(t, f.commitSweep(adminCtx))
		remoteOK(t, f.sessions.Reconfigure(
			adminCtx,
			false,
			[]remoteproto.Scope{remoteproto.ScopeAdmin, remoteproto.ScopeSessions},
		))
	})

	t.Run(
		"Should allow an authorized mutation during an in-flight unrelated snapshot reconciliation",
		func(t *testing.T) {
			t.Parallel()
			var gated *blockingRemoteStore
			f := newSessionFixtureWithStore(t, false, nil, func(base remotehost.Store) remotehost.Store {
				gated = &blockingRemoteStore{Store: base}
				return gated
			})
			f.lease(t, 1)
			adminCtx := f.beginMutation(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions)
			memberCtx := f.beginMutation(t, "dev_member", remoteproto.ScopeSessions, remoteproto.ScopeTerminal)

			entered := make(chan struct{})
			release := make(chan struct{})
			var enterOnce, releaseOnce sync.Once
			unblock := func() {
				gated.setBeforeWrite(nil)
				releaseOnce.Do(func() { close(release) })
			}
			gated.setBeforeWrite(func(ctx context.Context) error {
				enterOnce.Do(func() { close(entered) })
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})

			msg := remoteControlMsg(
				t,
				remoteproto.ControlScopesChanged,
				f.snapshot.SecurityEpoch+1,
				remoteproto.ScopesChanged{
					DeviceID: "dev_member",
					Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
				},
			)
			applyErr := make(chan error, 1)
			var wg sync.WaitGroup
			defer wg.Wait()
			defer unblock()
			wg.Go(func() {
				changed, request, err := f.sessions.ApplyIncremental(t.Context(), msg)
				if err == nil && (!changed || request != nil) {
					err = errors.New("incremental scope change did not apply")
				}
				applyErr <- err
			})

			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("snapshot reconciliation did not pause at write boundary")
			}

			remoteOK(t, f.commitSweep(adminCtx))
			remoteErrorIs(t, context.Cause(memberCtx), remotehost.ErrDeviceRevoked)
			remoteErrorIs(t, f.commitSweep(memberCtx), context.Canceled)
			remoteErrorIs(t, f.commitSweep(context.WithoutCancel(memberCtx)), remotehost.ErrDeviceRevoked)

			reconfigureErr := make(chan error, 1)
			wg.Go(func() {
				reconfigureErr <- f.sessions.Reconfigure(
					adminCtx,
					false,
					[]remoteproto.Scope{remoteproto.ScopeAdmin, remoteproto.ScopeSessions},
				)
			})

			unblock()
			remoteOK(t, <-applyErr)
			remoteOK(t, <-reconfigureErr)
			remoteEqual(t, f.snapshot.SecurityEpoch+1, f.sessions.Snapshot().SecurityEpoch)
		},
	)

	t.Run("Should fail closed when snapshot reconciliation fails before recovering", func(t *testing.T) {
		t.Parallel()
		var gated *blockingRemoteStore
		f := newSessionFixtureWithStore(t, false, nil, func(base remotehost.Store) remotehost.Store {
			gated = &blockingRemoteStore{Store: base}
			return gated
		})
		f.lease(t, 1)
		adminCtx := f.beginMutation(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions)
		memberCtx := f.beginMutation(t, "dev_member", remoteproto.ScopeSessions, remoteproto.ScopeTerminal)

		writeErr := errors.New("injected snapshot write failure")
		gated.setBeforeWrite(func(context.Context) error { return writeErr })
		_, _, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlScopesChanged,
			f.snapshot.SecurityEpoch+1,
			remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
			},
		))
		remoteErrorIs(t, err, writeErr)

		remoteErrorIs(t, context.Cause(memberCtx), remotehost.ErrDeviceRevoked)
		remoteErrorIs(t, f.commitSweep(memberCtx), context.Canceled)
		remoteErrorIs(t, f.commitSweep(context.WithoutCancel(memberCtx)), remotehost.ErrDeviceRevoked)
		remoteErrorIs(t, f.commitSweep(adminCtx), remotehost.ErrSnapshotPending)

		gated.setBeforeWrite(nil)
		f.snapshot.SecurityEpoch++
		f.snapshot.Devices[1].Scopes = []remoteproto.Scope{remoteproto.ScopeSessions}
		changed, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		remoteEqual(t, true, changed)
		remoteOK(t, f.commitSweep(adminCtx))
	})

	t.Run("Should reject a commit when the caller device is revoked in an advancing epoch", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		memberCtx := f.beginMutation(t, "dev_member", remoteproto.ScopeSessions)

		changed, _, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlRevokeDevice,
			f.snapshot.SecurityEpoch+1,
			remoteproto.RevokeDevice{DeviceID: "dev_member"},
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)

		remoteErrorIs(t, context.Cause(memberCtx), remotehost.ErrDeviceRevoked)
		remoteErrorIs(t, f.commitSweep(memberCtx), context.Canceled)
		remoteErrorIs(t, f.commitSweep(context.WithoutCancel(memberCtx)), remotehost.ErrDeviceRevoked)
	})

	t.Run("Should reject a commit when the caller loses a held scope in an advancing epoch", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		memberCtx := f.beginMutation(t, "dev_member", remoteproto.ScopeSessions, remoteproto.ScopeTerminal)

		changed, _, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlScopesChanged,
			f.snapshot.SecurityEpoch+1,
			remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
			},
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)

		remoteErrorIs(t, context.Cause(memberCtx), remotehost.ErrDeviceRevoked)
		remoteErrorIs(t, f.commitSweep(memberCtx), context.Canceled)
		remoteErrorIs(t, f.commitSweep(context.WithoutCancel(memberCtx)), remotehost.ErrDeviceRevoked)
	})

	t.Run("Should reject a commit when the computer is unlinked in an advancing epoch", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		adminCtx := f.beginMutation(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions)

		changed, _, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlUnlink,
			f.snapshot.SecurityEpoch+1,
			nil,
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)

		remoteErrorIs(t, context.Cause(adminCtx), remotehost.ErrDeviceRevoked)
		remoteErrorIs(t, f.commitSweep(adminCtx), context.Canceled)
		remoteErrorIs(t, f.commitSweep(context.WithoutCancel(adminCtx)), remotehost.ErrDeviceRevoked)
	})

	t.Run("Should reject a commit when an admin loses admin privilege before policy reconfigure", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		otherAdminCtx := f.beginMutation(t, "dev_other_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions)

		f.snapshot.SecurityEpoch++
		f.snapshot.Devices[2].Admin = false
		changed, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		remoteEqual(t, true, changed)

		remoteErrorIs(t, f.sessions.Reconfigure(otherAdminCtx, true, nil), remotehost.ErrDeviceRevoked)
		remoteErrorIs(
			t,
			f.sessions.Reconfigure(context.WithoutCancel(otherAdminCtx), true, nil),
			remotehost.ErrDeviceRevoked,
		)
		remoteErrorIs(t, context.Cause(otherAdminCtx), remotehost.ErrDeviceRevoked)
	})

	t.Run("Should reject a locally revoked device while allowing unrelated mutations", func(t *testing.T) {
		t.Parallel()
		var gated *blockingRemoteStore
		f := newSessionFixtureWithStore(t, false, nil, func(base remotehost.Store) remotehost.Store {
			gated = &blockingRemoteStore{Store: base}
			return gated
		})
		f.lease(t, 1)
		adminCtx := f.beginMutation(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions)
		memberCtx := f.beginMutation(t, "dev_member", remoteproto.ScopeSessions)

		entered := make(chan struct{})
		release := make(chan struct{})
		var enterOnce, releaseOnce sync.Once
		unblock := func() {
			gated.setBeforeWrite(nil)
			releaseOnce.Do(func() { close(release) })
		}
		gated.setBeforeWrite(func(ctx context.Context) error {
			enterOnce.Do(func() { close(entered) })
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})

		revokeErr := make(chan error, 1)
		var wg sync.WaitGroup
		defer wg.Wait()
		defer unblock()
		wg.Go(func() {
			count, err := f.sessions.RevokeDevice(t.Context(), "dev_member")
			if err == nil && count != 1 {
				err = errors.New("expected one revoked member request")
			}
			revokeErr <- err
		})

		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("local device revocation did not pause at write boundary")
		}

		remoteErrorIs(t, context.Cause(memberCtx), remotehost.ErrDeviceRevoked)
		remoteErrorIs(t, f.commitSweep(memberCtx), context.Canceled)
		remoteErrorIs(t, f.commitSweep(context.WithoutCancel(memberCtx)), remotehost.ErrDeviceRevoked)
		remoteOK(t, f.commitSweep(adminCtx))

		unblock()
		remoteOK(t, <-revokeErr)
	})

	t.Run("Should allow detached post-release commits until the caller device is revoked", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(
			t.Context(),
			f.input(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions),
		)
		remoteOK(t, err)
		principal, err := f.authenticate(t, "dev_admin", mint)
		remoteOK(t, err)
		reqCtx, release, err := f.sessions.BeginRequest(t.Context(), principal, true)
		remoteOK(t, err)
		detachedCtx := context.WithoutCancel(reqCtx)
		release()

		remoteOK(t, f.commitSweep(detachedCtx))

		changed, _, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlScopesChanged,
			f.snapshot.SecurityEpoch+1,
			remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
			},
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)
		remoteOK(t, f.commitSweep(detachedCtx))

		_, err = f.sessions.RevokeDevice(t.Context(), "dev_admin")
		remoteOK(t, err)
		remoteErrorIs(t, f.commitSweep(detachedCtx), remotehost.ErrDeviceRevoked)
	})

	t.Run("Should keep a detached post-release commit rejected after scope drop and restoration", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)
		mint, err := f.sessions.Mint(
			t.Context(),
			f.input(t, "dev_member", remoteproto.ScopeSessions, remoteproto.ScopeTerminal),
		)
		remoteOK(t, err)
		principal, err := f.authenticate(t, "dev_member", mint)
		remoteOK(t, err)
		reqCtx, release, err := f.sessions.BeginRequest(t.Context(), principal, true)
		remoteOK(t, err)
		detachedCtx := context.WithoutCancel(reqCtx)
		release()

		remoteOK(t, f.commitSweep(detachedCtx))

		changed, _, err := f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlScopesChanged,
			f.snapshot.SecurityEpoch+1,
			remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
			},
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)
		remoteErrorIs(t, f.commitSweep(detachedCtx), remotehost.ErrDeviceRevoked)

		changed, _, err = f.sessions.ApplyIncremental(t.Context(), remoteControlMsg(
			t,
			remoteproto.ControlScopesChanged,
			f.snapshot.SecurityEpoch+2,
			remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeTerminal},
			},
		))
		remoteOK(t, err)
		remoteEqual(t, true, changed)
		remoteErrorIs(t, f.commitSweep(detachedCtx), remotehost.ErrDeviceRevoked)

		f.snapshot.SecurityEpoch += 2
		freshCtx := f.beginMutation(t, "dev_member", remoteproto.ScopeSessions, remoteproto.ScopeTerminal)
		remoteOK(t, f.commitSweep(freshCtx))
	})

	t.Run("Should reject a detached post-release commit after session or bulk revocation", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		f.lease(t, 1)

		adminMint, err := f.sessions.Mint(
			t.Context(),
			f.input(t, "dev_admin", remoteproto.ScopeAdmin, remoteproto.ScopeSessions),
		)
		remoteOK(t, err)
		adminPrincipal, err := f.authenticate(t, "dev_admin", adminMint)
		remoteOK(t, err)
		adminReqCtx, releaseAdmin, err := f.sessions.BeginRequest(t.Context(), adminPrincipal, true)
		remoteOK(t, err)
		detachedAdmin := context.WithoutCancel(adminReqCtx)
		releaseAdmin()

		memberMint, err := f.sessions.Mint(
			t.Context(),
			f.input(t, "dev_member", remoteproto.ScopeSessions),
		)
		remoteOK(t, err)
		memberPrincipal, err := f.authenticate(t, "dev_member", memberMint)
		remoteOK(t, err)
		memberReqCtx, releaseMember, err := f.sessions.BeginRequest(t.Context(), memberPrincipal, true)
		remoteOK(t, err)
		detachedMember := context.WithoutCancel(memberReqCtx)
		releaseMember()

		remoteOK(t, f.sessions.RevokeSession(t.Context(), memberMint.SessionID))
		remoteErrorIs(t, f.commitSweep(detachedMember), remotehost.ErrDeviceRevoked)
		remoteOK(t, f.commitSweep(detachedAdmin))

		remoteOK(t, f.sessions.RevokeAll(t.Context(), ""))
		remoteErrorIs(t, f.commitSweep(detachedAdmin), remotehost.ErrDeviceRevoked)
	})
}

// Invariant: a phone stays admitted only while the control link confirmed access in the last
// five minutes; pings and current snapshots advance the confirmation, a restart clears it, and
// a desktop ignores it (Safety Invariant 7).
// Owning layer: remotehost Sessions admission (freshness gate).
func TestRemoteSessionFreshness(t *testing.T) {
	t.Parallel()

	phoneFixture := func(t *testing.T) (*sessionFixture, remotehost.MintResult) {
		t.Helper()
		f := newSessionFixture(t, false, nil)
		f.applyPhone(t)
		f.hostedLease(t, 1)
		mint, err := f.sessions.Mint(t.Context(), f.hostedInput(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)
		return f, mint
	}

	t.Run("Should admit a phone at 4 min 59 s and refuse it at 5 min 1 s", func(t *testing.T) {
		t.Parallel()
		// UT-012.
		f, mint := phoneFixture(t)
		principal, err := f.authenticateHosted(t, "dev_member", mint)
		remoteOK(t, err)
		remoteEqual(t, remoteproto.DeviceKindMobile, principal.Kind)
		f.clock.Advance(4*time.Minute + 59*time.Second)
		_, err = f.authenticateHosted(t, "dev_member", mint)
		remoteOK(t, err)
		f.clock.Advance(2 * time.Second)
		_, err = f.authenticateHosted(t, "dev_member", mint)
		remoteErrorIs(t, err, remotehost.ErrAccessUnconfirmed)
		_, err = f.sessions.Mint(t.Context(), f.hostedInput(t, "dev_member", remoteproto.ScopeSessions))
		remoteErrorIs(t, err, remotehost.ErrAccessUnconfirmed)
	})

	t.Run("Should advance the confirmation on a ping with no snapshot change", func(t *testing.T) {
		t.Parallel()
		// UT-012.
		f, mint := phoneFixture(t)
		epoch := f.sessions.Snapshot().SecurityEpoch
		f.clock.Advance(4 * time.Minute)
		f.sessions.ConfirmAccess()
		f.clock.Advance(4 * time.Minute)
		_, err := f.authenticateHosted(t, "dev_member", mint)
		remoteOK(t, err)
		remoteEqual(t, epoch, f.sessions.Snapshot().SecurityEpoch)
	})

	t.Run("Should advance the confirmation on an equal-epoch reconnect", func(t *testing.T) {
		t.Parallel()
		// UT-012.
		f, mint := phoneFixture(t)
		f.clock.Advance(5*time.Minute + time.Second)
		_, err := f.authenticateHosted(t, "dev_member", mint)
		remoteErrorIs(t, err, remotehost.ErrAccessUnconfirmed)
		changed, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		remoteEqual(t, false, changed)
		_, err = f.authenticateHosted(t, "dev_member", mint)
		remoteOK(t, err)
	})

	t.Run("Should clear the confirmation on restart until the link is ready", func(t *testing.T) {
		t.Parallel()
		// UT-012.
		f, _ := phoneFixture(t)
		remoteEqual(t, false, f.sessions.AccessConfirmedAt().IsZero())
		f.restart(t, false)
		remoteEqual(t, true, f.sessions.AccessConfirmedAt().IsZero())
		_, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		remoteEqual(t, f.clock.Now(), f.sessions.AccessConfirmedAt())
	})

	t.Run("Should report a local revoke over a stale confirmation", func(t *testing.T) {
		t.Parallel()
		// UT-012.
		f, mint := phoneFixture(t)
		_, err := f.sessions.RevokeDevice(t.Context(), "dev_member")
		remoteOK(t, err)
		f.clock.Advance(5*time.Minute + time.Second)
		_, err = f.authenticateHosted(t, "dev_member", mint)
		remoteErrorIs(t, err, remotehost.ErrDeviceRevoked)
	})

	t.Run("Should admit a desktop at any confirmation age", func(t *testing.T) {
		t.Parallel()
		// UT-012.
		f, _ := phoneFixture(t)
		mint, err := f.sessions.Mint(t.Context(), f.input(t, "dev_admin", remoteproto.ScopeSessions))
		remoteOK(t, err)
		f.clock.Advance(10 * time.Minute)
		principal, err := f.authenticate(t, "dev_admin", mint)
		remoteOK(t, err)
		remoteEqual(t, remoteproto.DeviceKindDesktop, principal.Kind)
	})
}

// Invariant: a computer that stored a snapshot without device kinds takes them from the snapshot of
// the same epoch, keeps them across a restart and a newer epoch without kinds, and never widens
// access (Safety Invariant 3).
// Owning layer: remotehost Sessions security state.
func TestRemoteSessionDeviceKindUpgrade(t *testing.T) {
	t.Parallel()

	t.Run("Should take the missing kinds at the applied epoch and keep them after a restart", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		setKinds := func(kinds ...remoteproto.DeviceKind) {
			for i, kind := range kinds {
				f.snapshot.Devices[i].Kind = kind
			}
		}
		apply := func(snapshot remoteproto.SecuritySnapshot, want bool) {
			t.Helper()
			changed, err := f.sessions.ApplySnapshot(t.Context(), snapshot)
			remoteOK(t, err)
			remoteEqual(t, want, changed)
		}
		kind := func(id remoteproto.DeviceID, mint remotehost.MintResult) remoteproto.DeviceKind {
			t.Helper()
			principal, err := f.authenticate(t, id, mint)
			remoteOK(t, err)
			return principal.Kind
		}
		f.lease(t, 1)
		desktop, err := f.sessions.Mint(t.Context(), f.input(t, "dev_admin", remoteproto.ScopeSessions))
		remoteOK(t, err)
		phone, err := f.sessions.Mint(t.Context(), f.input(t, "dev_member", remoteproto.ScopeSessions))
		remoteOK(t, err)

		// A released computer stored this snapshot without kinds. Until the link is ready, no device
		// has a lease, and a device with no kind stays a phone.
		f.snapshot.SecurityEpoch++
		setKinds("", "", "")
		remoteOK(t, f.db.WriteRemote(t.Context(), func(ctx context.Context, tx remotehost.Tx) error {
			return tx.SaveSnapshot(ctx, f.snapshot, f.clock.Now())
		}))
		f.restart(t, false)
		_, err = f.authenticate(t, "dev_admin", desktop)
		remoteErrorIs(t, err, remotehost.ErrEntitlement)
		f.lease(t, 2)
		_, err = f.authenticate(t, "dev_admin", desktop)
		remoteErrorIs(t, err, remotehost.ErrAccessUnconfirmed)
		apply(f.snapshot, false)
		remoteEqual(t, remoteproto.DeviceKindMobile, kind("dev_admin", desktop))
		principal, err := f.authenticate(t, "dev_admin", desktop)
		remoteOK(t, err)
		live, release, err := f.sessions.BeginRequest(t.Context(), principal, true)
		remoteOK(t, err)
		t.Cleanup(release)

		setKinds(remoteproto.DeviceKindDesktop, remoteproto.DeviceKindMobile, remoteproto.DeviceKindDesktop)
		older := f.snapshot
		older.SecurityEpoch--
		apply(older, false)
		remoteEqual(t, remoteproto.DeviceKindMobile, kind("dev_admin", desktop))
		same := f.snapshot
		same.Devices = append(slices.Clone(f.snapshot.Devices), remoteproto.SnapshotDevice{
			DeviceID: "dev_new",
			Kind:     remoteproto.DeviceKindDesktop,
			Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
		})
		apply(same, true)
		remoteEqual(t, f.snapshot, f.sessions.Snapshot())
		remoteEqual(t, remoteproto.DeviceKindDesktop, kind("dev_admin", desktop))
		remoteEqual(t, remoteproto.DeviceKindMobile, kind("dev_member", phone))
		remoteOK(t, context.Cause(live))
		remoteOK(t, f.commitSweep(live))

		f.restart(t, false)
		remoteEqual(t, f.snapshot, f.sessions.Snapshot())
		f.lease(t, 3)
		remoteEqual(t, remoteproto.DeviceKindDesktop, kind("dev_admin", desktop))
		_, err = f.authenticate(t, "dev_member", phone)
		remoteErrorIs(t, err, remotehost.ErrAccessUnconfirmed)
	})

	t.Run("Should keep the stored kinds when a newer epoch has none", func(t *testing.T) {
		t.Parallel()
		f := newSessionFixture(t, false, nil)
		admin, member, unknown := f.snapshot.Devices[0], f.snapshot.Devices[1], f.snapshot.Devices[2]
		member.Kind = remoteproto.DeviceKindMobile
		apply := func(devices ...remoteproto.SnapshotDevice) {
			t.Helper()
			f.snapshot.SecurityEpoch++
			f.snapshot.Devices = devices
			changed, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
			remoteOK(t, err)
			remoteEqual(t, true, changed)
		}
		apply(admin, member)
		f.restart(t, false)

		kindless := []remoteproto.SnapshotDevice{admin, member, unknown}
		for i := range kindless {
			kindless[i].Kind = ""
		}
		kindless[0].Admin = false
		apply(kindless...)
		want := f.snapshot
		want.Devices = slices.Clone(kindless)
		want.Devices[0].Kind, want.Devices[1].Kind = remoteproto.DeviceKindDesktop, remoteproto.DeviceKindMobile
		remoteEqual(t, want, f.sessions.Snapshot())
		f.hostedLease(t, 1)
		for id, kind := range map[remoteproto.DeviceID]remoteproto.DeviceKind{
			"dev_admin":       remoteproto.DeviceKindDesktop,
			"dev_member":      remoteproto.DeviceKindMobile,
			"dev_other_admin": remoteproto.DeviceKindMobile,
		} {
			mint, err := f.sessions.Mint(t.Context(), f.hostedInput(t, id, remoteproto.ScopeSessions))
			remoteOK(t, err)
			principal, err := f.authenticateHosted(t, id, mint)
			remoteOK(t, err)
			remoteEqual(t, kind, principal.Kind)
		}
		f.restart(t, false)
		remoteEqual(t, want, f.sessions.Snapshot())
	})
}
